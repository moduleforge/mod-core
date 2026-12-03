package apiresp_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/moduleforge/core-api/apiresp"
)

func writeRL(t *testing.T, err error) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	apiresp.WriteError(rec, httptest.NewRequest(http.MethodGet, "/x", nil), err)
	return rec
}

func assertRLEnvelope(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status: want 429, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type: want application/json, got %q", ct)
	}
	var env map[string]map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	e := env["error"]
	if e == nil {
		t.Fatal("missing error object")
	}
	if e["code"] != "rate_limited" {
		t.Fatalf("code: got %v", e["code"])
	}
	if m, _ := e["message"].(string); m == "" {
		t.Fatal("empty message")
	}
	if _, ok := e["details"]; ok {
		t.Fatal("unexpected details")
	}
}

func TestRateLimited_BareAndWrappedSentinel(t *testing.T) {
	for name, err := range map[string]error{
		"bare":    apiresp.ErrRateLimited,
		"wrapped": fmt.Errorf("x: %w", apiresp.ErrRateLimited),
	} {
		t.Run(name, func(t *testing.T) {
			rec := writeRL(t, err)
			assertRLEnvelope(t, rec)
			if v := rec.Header().Get("Retry-After"); v != "" {
				t.Fatalf("Retry-After: want none, got %q", v)
			}
		})
	}
}

func TestRateLimited_RetryAfterHeader(t *testing.T) {
	cases := []struct {
		name string
		d    time.Duration
		want string
	}{
		{"whole seconds", 30 * time.Second, "30"},
		{"fractional rounds up", 1500 * time.Millisecond, "2"},
		{"sub-second rounds to one", 100 * time.Millisecond, "1"},
		{"zero", 0, ""},
		{"negative", -5 * time.Second, ""},
		{"max duration does not overflow", time.Duration(math.MaxInt64), strconv.FormatInt(math.MaxInt64/int64(time.Second)+1, 10)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := writeRL(t, apiresp.RateLimited(tc.d))
			assertRLEnvelope(t, rec)
			if got := rec.Header().Get("Retry-After"); got != tc.want {
				t.Fatalf("Retry-After: want %q, got %q", tc.want, got)
			}
		})
	}
}

func TestRateLimited_WrappedKeepsHeaderAndHidesText(t *testing.T) {
	err := fmt.Errorf("secret-marker-123: %w", apiresp.RateLimited(30*time.Second))
	rec := writeRL(t, err)
	assertRLEnvelope(t, rec)
	if got := rec.Header().Get("Retry-After"); got != "30" {
		t.Fatalf("Retry-After: want 30, got %q", got)
	}
	if strings.Contains(rec.Body.String(), "secret-marker-123") {
		t.Fatalf("body leaked wrapped text: %s", rec.Body.String())
	}
}

func TestRateLimited_IsSentinel(t *testing.T) {
	if !errors.Is(apiresp.RateLimited(time.Second), apiresp.ErrRateLimited) {
		t.Fatal("errors.Is(RateLimited, ErrRateLimited) should hold")
	}
}

func TestWriteError_NoRetryAfterForOtherCodes(t *testing.T) {
	rec := writeRL(t, apiresp.ErrConflict)
	if v := rec.Header().Get("Retry-After"); v != "" {
		t.Fatalf("Retry-After: want none, got %q", v)
	}
}
