package apiresp

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/moduleforge/core-api/opctx"
)

// WriteJSON encodes v as the top-level JSON body and writes status to w.
// It does not wrap v in any envelope — use it for bare success responses.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError maps err to the canonical status and nested error envelope,
// and writes it to w. It recognizes the sentinel errors declared in this
// package — and any error that wraps them, via errors.Is — attaches any
// field-level details err carries (see InvalidInput), logs 5xx responses
// server-side with request context, and never leaks err's raw text to the
// client on a 5xx.
//
// An error that is, or wraps, an *ActionRequiredError is not an error
// outcome: WriteError renders it as the action-required envelope through
// WriteActionRequired, with the action code's bound status, before any
// sentinel classification. The outermost such error wins. A zero-value
// *ActionRequiredError (not built by ActionRequired) is a programmer error
// and is rendered as internal_error (500).
//
// An error that is, or wraps, ErrRateLimited maps to 429 rate_limited. When
// it was built by RateLimited with a positive hint, WriteError also sets a
// Retry-After header in whole seconds, rounded up, with a minimum of 1.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	var are *ActionRequiredError
	if errors.As(err, &are) {
		if are != nil && are.action.Code != "" {
			WriteActionRequired(w, r, are.action, are.message, are.path, are.data)
			return
		}
		logServerError(r.Context(), err)
		WriteJSON(w, http.StatusInternalServerError, Envelope{Error: ErrorBody{
			Code: "internal_error", Message: publicMessage(err, "internal_error"),
		}})
		return
	}
	code, status := classify(err)
	env := Envelope{Error: ErrorBody{Code: code, Message: publicMessage(err, code)}}
	if fe, ok := fieldErrors(err); ok {
		env.Error.Details = fe
	}
	if status >= 500 {
		logServerError(r.Context(), err)
	}
	if code == "rate_limited" {
		if d := retryAfterHint(err); d > 0 {
			w.Header().Set("Retry-After", strconv.FormatInt(retryAfterSeconds(d), 10))
		}
	}
	WriteJSON(w, status, env)
}

// classify maps err to its reserved error.code and HTTP status via
// errors.Is against the sentinel set. Any error that does not match a
// known sentinel maps to ("internal_error", 500) — the default per the
// design doc's sentinel-to-status table.
func classify(err error) (code string, status int) {
	switch {
	case errors.Is(err, ErrUnauthenticated):
		return "unauthenticated", http.StatusUnauthorized
	case errors.Is(err, ErrForbidden):
		return "forbidden", http.StatusForbidden
	case errors.Is(err, ErrNotFound):
		return "not_found", http.StatusNotFound
	case errors.Is(err, ErrInvalidInput):
		return "invalid_input", http.StatusBadRequest
	case errors.Is(err, ErrConflict):
		return "conflict", http.StatusConflict
	case errors.Is(err, ErrUnprocessable):
		return "unprocessable_entity", http.StatusUnprocessableEntity
	case errors.Is(err, ErrRateLimited):
		return "rate_limited", http.StatusTooManyRequests
	default:
		return "internal_error", http.StatusInternalServerError
	}
}

// publicMessage returns the message safe to surface in the response body
// for the given error and its mapped code. For internal_error (5xx) it is
// always a fixed generic string — err's raw text is never returned to the
// client; it is only logged server-side by WriteError via logServerError.
// For the mapped 4xx sentinels it returns a safe, per-code default summary.
func publicMessage(err error, code string) string {
	switch code {
	case "unauthenticated":
		return "authentication is required"
	case "forbidden":
		return "you do not have access to this resource"
	case "not_found":
		return "the requested resource was not found"
	case "invalid_input":
		return "one or more fields are invalid"
	case "conflict":
		return "the request conflicts with the current state"
	case "unprocessable_entity":
		return "the request references a value that is not valid"
	case "rate_limited":
		return "too many requests; retry later"
	default:
		// internal_error, or any future unmapped code: never echo err here.
		return "an internal error occurred"
	}
}

// logServerError logs a 5xx failure server-side with request context. It
// includes the request ID from opctx when one is available on ctx — opctx
// is set by HTTP middleware, so a request handled without that middleware
// (e.g. some test paths) simply logs without it.
//
// TODO: opctx has no dependency on apiresp today, so this one-way import is
// not a cycle; if that ever changes, this accessor needs to move to a
// location both packages can reach.
func logServerError(ctx context.Context, err error) {
	if reqID := opctx.RequestID(ctx); reqID != "" {
		slog.ErrorContext(ctx, "request failed", "err", err, "request_id", reqID)
		return
	}
	slog.ErrorContext(ctx, "request failed", "err", err)
}
