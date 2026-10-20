package apiresp_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/moduleforge/core-api/apiresp"
)

var (
	codeForbidden   = apiresp.ActionCode{Code: "users.email_unverified", Status: http.StatusForbidden}
	codeConflict    = apiresp.ActionCode{Code: "users.step_up_required", Status: http.StatusConflict}
	codeUnavailable = apiresp.ActionCode{Code: "users.oidc_not_confirmed", Status: http.StatusServiceUnavailable}

	errStepUp = apiresp.ActionRequired(codeConflict, "Confirm your identity.", "/step-up", nil)
)

func TestWriteError_ActionRequired(t *testing.T) {
	cases := []struct {
		name     string
		action   apiresp.ActionCode
		data     any
		wantData bool
	}{
		{"403 without data", codeForbidden, nil, false},
		{"403 with data", codeForbidden, map[string]any{"k": "v"}, true},
		{"409 without data", codeConflict, nil, false},
		{"409 with data", codeConflict, map[string]any{"k": "v"}, true},
		{"503 without data", codeUnavailable, nil, false},
		{"503 with data", codeUnavailable, map[string]any{"k": "v"}, true},
	}
	wraps := map[string]func(error) error{
		"direct": func(e error) error { return e },
		"wrapped twice": func(e error) error {
			return fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", e))
		},
	}
	for _, tc := range cases {
		for wn, wrap := range wraps {
			t.Run(tc.name+"/"+wn, func(t *testing.T) {
				err := wrap(apiresp.ActionRequired(tc.action, "msg", "/p?x=1", tc.data))
				rec := httptest.NewRecorder()
				apiresp.WriteError(rec, httptest.NewRequest(http.MethodGet, "/x", nil), err)

				if rec.Code != tc.action.Status {
					t.Fatalf("status: want %d, got %d", tc.action.Status, rec.Code)
				}
				var top map[string]json.RawMessage
				if e := json.Unmarshal(rec.Body.Bytes(), &top); e != nil {
					t.Fatalf("decode: %v", e)
				}
				if _, ok := top["error"]; ok {
					t.Fatalf("unexpected error member: %s", rec.Body.String())
				}
				var env actionEnvelope
				if e := json.Unmarshal(rec.Body.Bytes(), &env); e != nil || env.Action == nil {
					t.Fatalf("missing action envelope: %s", rec.Body.String())
				}
				if env.Action["code"] != tc.action.Code || env.Action["message"] != "msg" || env.Action["path"] != "/p?x=1" {
					t.Fatalf("action body: %v", env.Action)
				}
				if _, ok := env.Action["data"]; ok != tc.wantData {
					t.Fatalf("data present: want %v, got %v", tc.wantData, ok)
				}
			})
		}
	}
}

func TestWriteError_ActionRequired_OutermostWins(t *testing.T) {
	inner := apiresp.ActionRequired(codeForbidden, "inner", "/inner", nil)
	outer := apiresp.ActionRequired(codeConflict, "outer", "/outer", nil)
	err := fmt.Errorf("x: %w", errors.Join(outer, inner))
	rec := httptest.NewRecorder()
	apiresp.WriteError(rec, httptest.NewRequest(http.MethodGet, "/x", nil), err)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status: want 409, got %d", rec.Code)
	}
	var env actionEnvelope
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	if env.Action["code"] != codeConflict.Code {
		t.Fatalf("want outermost action, got %v", env.Action)
	}
}

func TestActionRequiredError_Classification(t *testing.T) {
	forbidden := apiresp.ActionRequired(codeForbidden, "m", "/p", nil)
	conflict := apiresp.ActionRequired(codeConflict, "m", "/p", nil)
	unavailable := apiresp.ActionRequired(codeUnavailable, "m", "/p", nil)

	if !errors.Is(conflict, apiresp.ErrConflict) || errors.Is(conflict, apiresp.ErrForbidden) {
		t.Fatal("409 action must match ErrConflict only")
	}
	if !errors.Is(forbidden, apiresp.ErrForbidden) || errors.Is(forbidden, apiresp.ErrConflict) {
		t.Fatal("403 action must match ErrForbidden only")
	}
	if errors.Is(unavailable, apiresp.ErrConflict) || errors.Is(unavailable, apiresp.ErrForbidden) {
		t.Fatal("503 action must match neither sentinel")
	}

	if !errors.Is(fmt.Errorf("w: %w", errStepUp), errStepUp) {
		t.Fatal("errors.Is must match a package-level value by identity")
	}
	if errors.Is(conflict, errStepUp) {
		t.Fatal("distinct values must not match")
	}

	var are *apiresp.ActionRequiredError
	if !errors.As(fmt.Errorf("w: %w", errStepUp), &are) {
		t.Fatal("errors.As must recover *ActionRequiredError")
	}
	if are.Action() != codeConflict {
		t.Fatalf("Action(): got %+v", are.Action())
	}
	if got, want := are.Error(), "action required: users.step_up_required"; got != want {
		t.Fatalf("Error(): want %q, got %q", want, got)
	}
}

func TestActionRequired_PathGuard(t *testing.T) {
	cases := []struct {
		name      string
		path      string
		wantPanic bool
	}{
		{"absolute http URL", "http://evil.example/x", true},
		{"protocol-relative authority", "//evil.example/x", true},
		{"javascript scheme", "javascript:alert(1)", true},
		{"empty path", "", true},
		{"backslash host confusion (leading slash-backslash)", "/\\evil.example/x", true},
		{"backslash host confusion (double backslash)", "\\\\evil.example/x", true},
		{"backslash host confusion (backslash-slash)", "\\/evil.example/x", true},
		{"triple-slash authority collapsing", "///evil.example", true},
		{"quadruple-slash authority collapsing", "////evil.example", true},
		{"ordinary relative path", "/verify-email", false},
		{"relative path with query", "/step-up?return=%2Fself%2Fidentities", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotPanic := false
			func() {
				defer func() {
					if recover() != nil {
						gotPanic = true
					}
				}()
				_ = apiresp.ActionRequired(codeConflict, "m", tc.path, nil)
			}()
			if gotPanic != tc.wantPanic {
				t.Fatalf("panic: want %v, got %v (path=%q)", tc.wantPanic, gotPanic, tc.path)
			}
		})
	}
}

func TestWriteError_ZeroValueActionRequired(t *testing.T) {
	cases := map[string]error{
		"zero value":   &apiresp.ActionRequiredError{},
		"wrapped zero": fmt.Errorf("x: %w", &apiresp.ActionRequiredError{}),
		"typed nil":    (*apiresp.ActionRequiredError)(nil),
	}
	for name, err := range cases {
		t.Run(name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			apiresp.WriteError(rec, httptest.NewRequest(http.MethodGet, "/x", nil), err)
			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status: want 500, got %d", rec.Code)
			}
			var env struct {
				Error map[string]any `json:"error"`
			}
			if e := json.Unmarshal(rec.Body.Bytes(), &env); e != nil || env.Error["code"] != "internal_error" {
				t.Fatalf("want internal_error envelope, got %s", rec.Body.String())
			}
		})
	}
}
