# Make Retry-After Seconds Conversion Overflow-Safe

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task fixes finding rzLQ: the conversion of a `time.Duration` rate-limit hint into the whole-second `Retry-After` header value can overflow for durations near `math.MaxInt64`. The work targets the plan branch `plan/auth-host-hardening-decisions` and lands through the ordinary per-task loop.

## Requirements

1. `retryAfterSeconds` rounds a positive duration up to whole seconds without overflow for any positive `time.Duration`, including values within one second of `math.MaxInt64` (for example, `secs := d / time.Second; if d%time.Second != 0 { secs++ }`).
2. Existing behavior is unchanged: the minimum is 1, 1500ms gives 2, 100ms gives 1, 30s gives 30; zero and negative hints still produce no header.
3. No change to the exported API (`ErrRateLimited`, `RateLimited`) or to `WriteError`'s header-setting conditions.

## Validation

1. A unit test in `api/apiresp/ratelimited_test.go` asserts that `RateLimited(time.Duration(math.MaxInt64))` yields a `Retry-After` equal to `strconv.FormatInt(math.MaxInt64/int64(time.Second)+1, 10)`, and the existing `Retry-After` tests still pass.
2. `cd api && go build ./... && go vet ./apiresp/... && gofmt -l apiresp` prints nothing, and `go test ./apiresp/...` passes (unit tests only; never Postgres on :5433).

## References

- Finding rzLQ, a finding in this plan's `plan/findings.yaml`.

## Status

Outcome: succeeded (2026-12-03). `retryAfterSeconds` in `api/apiresp/ratelimited.go` now uses `d / time.Second` plus a remainder increment. A MaxInt64 case was added to `api/apiresp/ratelimited_test.go`. Build, vet, gofmt and `go test ./apiresp/...` pass.
