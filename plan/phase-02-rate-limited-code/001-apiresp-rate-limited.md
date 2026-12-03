# Add rate_limited Sentinel, 429 Mapping, and Retry-After

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Add the reserved core error code `rate_limited` to `api/apiresp` so any ModuleForge handler can answer HTTP 429 through `WriteError`, with an optional `Retry-After` header. Scope is the Go package, its service-layer alias and unit tests. Docs are a separate task.

## Requirements

Work in `api/` (Go module `github.com/moduleforge/core-api`). Read `api/apiresp/errors.go`, `writer.go`, `conflict.go`, `unprocessable.go` and their tests first; follow those patterns.

1. `api/apiresp/errors.go`: add `ErrRateLimited = errors.New("rate_limited")` with a doc comment stating reserved code `rate_limited`, status 429. Update the package/var comments if they enumerate codes.
2. `api/apiresp/writer.go`: in `classify` add `errors.Is(err, ErrRateLimited)` returning `"rate_limited", http.StatusTooManyRequests`; in `publicMessage` add a fixed safe message for `rate_limited` (never echo err text). Update the `WriteError` doc comment.
3. New `api/apiresp/ratelimited.go`: `RateLimited(retryAfter time.Duration) error` returning an unexported error type whose `Unwrap` returns `ErrRateLimited` and whose `Error()` returns the sentinel text (same shape as `conflictError`). Provide an unexported accessor so `WriteError` can recover the hint via `errors.As` (works when wrapped). In `WriteError`, when the classified code is `rate_limited` and a positive hint is present, set `Retry-After` to the hint in whole seconds rounded up (minimum 1) before `WriteJSON`. No header when the error is the bare sentinel or the hint is <= 0. Do not set the header for other codes. Keep exported API to exactly `ErrRateLimited` and `RateLimited`.
4. `api/service/errors.go`: add `var ErrRateLimited = apiresp.ErrRateLimited` with a comment, matching the existing aliases.
5. Tests (new `api/apiresp/ratelimited_test.go` and an added row in `apiresp_test.go`'s `TestWriteError_SentinelMapping`): bare sentinel maps to 429, code `rate_limited`, non-empty message, no details, no `Retry-After`; wrapped sentinel (`fmt.Errorf("x: %w", ...)`) maps the same; `RateLimited(30*time.Second)` yields `Retry-After: 30`; sub-second and fractional hints round up (e.g. 1500ms gives `2`, 100ms gives `1`); zero and negative hints give no header; a wrapped `RateLimited` error still sets the header; the raw wrapped text (e.g. a secret marker) never appears in the body; `errors.Is(RateLimited(...), ErrRateLimited)` holds; `Content-Type` stays `application/json`.
6. Do not run integration tests or touch Postgres on :5433. No new scripts or Makefile targets. Do not edit `docs/mf-standards/` (a submodule).

## Validation

- `cd api && go build ./... && go vet ./apiresp/... ./service/...` is clean.
- `cd api && go test ./apiresp/... ./service/...` passes, including the new tests.
- `cd api && gofmt -l apiresp service` prints nothing.
- Grep confirms `rate_limited` appears in `errors.go`, `writer.go` and the tests only within the apiresp/service packages.

## Metadata

architectural_impact: true

## Status

Outcome: succeeded (2026-12-03). Build, vet, gofmt and `go test ./apiresp/... ./service/...` are clean. Changed: `api/apiresp/errors.go`, `api/apiresp/writer.go`, `api/apiresp/ratelimited.go`, `api/apiresp/ratelimited_test.go`, `api/apiresp/apiresp_test.go`, `api/service/errors.go`.
