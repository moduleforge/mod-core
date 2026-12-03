# Plan Summary: auth-host-hardening-decisions

## What was planned and why

This is the mod-core slice (second in dependency order). It adds the reserved core error code `rate_limited` to the shared `apiresp` package so mod-users can return it from its rate-limited authorize, handoff and token routes. The design-doc row for the code, and the Go sentinel name `ErrRateLimited`, are added by the docs-mf-standards slice (first in order) to `docs/mf-standards/architecture/api-response-design.md`; mod-core consumes that standard through its submodule and does not edit it.

In scope: the sentinel, the 429 status mapping and safe public message in `WriteError`, an optional `Retry-After` header, unit tests, and every place mod-core enumerates reserved codes (AGENTS.md, README.md, `api/openapi.fragment.yaml`, GUI code comments, architecture docs). Out of scope: any rate-limiting logic itself (mod-users owns it), pin bumps of this module in consumers (the manager runs the repo's own pin targets), and the standards submodule content.

Wire contract decisions (the implementer applies these; they follow the existing `Conflict` / `Unprocessable` patterns in `api/apiresp`):

- `ErrRateLimited = errors.New("rate_limited")` in `errors.go`; `classify` maps it to `("rate_limited", 429)`; `publicMessage` returns a fixed safe summary ("too many requests; try again later").
- `RateLimited(retryAfter time.Duration) error` builder in a new `ratelimited.go`, mirroring `conflict.go`: the returned error satisfies `errors.Is(err, ErrRateLimited)` and carries the hint. `WriteError` sets `Retry-After` to whole seconds (rounded up, minimum 1) only when the hint is positive; a plain `ErrRateLimited` (or a zero/negative hint) writes 429 with no `Retry-After`. The header is set before the body is written. No change to `WriteJSON` or to the signature of any existing function.
- `service.ErrRateLimited` alias in `api/service/errors.go`, matching the existing aliases.

Phases:

1. Phase 2, `rate-limited-code`:
   - [001 apiresp-rate-limited](./phase-02-rate-limited-code/001-apiresp-rate-limited.md): code, mapping, Retry-After, tests. Parallel-eligible with 002.
   - [002 document-rate-limited](./phase-02-rate-limited-code/002-document-rate-limited.md): AGENTS.md, README.md, openapi fragment, GUI comments and test. Parallel-eligible with 001.
2. Phase 3, `doc-updates`: [001 update-architecture-docs](./phase-03-doc-updates/001-update-architecture-docs.md), after phase 2.

Success criteria: `go test ./...` (unit, no integration tag, never Postgres on :5433) passes in `api/`; the GUI tests pass; the banned-phrase grep is clean over added durable text.

## What shipped

### Phase 02 — Rate-Limited Core Error Code

1. **Add rate_limited Sentinel, 429 Mapping, and Retry-After** (`001-apiresp-rate-limited.md`, tier `sonnet-med`) — Added ErrRateLimited, RateLimited(retryAfter) and the 429 mapping. WriteError sets Retry-After in whole seconds, rounded up with a minimum of 1, only for rate_limited with a positive hint. Added the service alias and the unit tests. No surprises.
   Commit `2c87853`, merged at `5a5c4ac`.

2. **Document rate_limited in Module Docs, OpenAPI Fragment, and GUI Notes** (`002-document-rate-limited.md`, tier `sonnet-low`) — Documented rate_limited (429, optional Retry-After) in AGENTS.md, the OpenAPI fragment, and the GUI type and hook comments. Added one useApiError test confirming that a rate_limited error toasts and yields no field or banner error. Routing logic is unchanged.
   Commit `419d84f`, merged at `928531d`.

### Phase 03 — Documentation Updates

1. **Update Architecture Docs** (`001-update-architecture-docs.md`, tier `sonnet-high`) — Added rate_limited to the reserved-code list in docs/architecture/display-name-http.md; all other reviewed docs were already consistent or not applicable.
   Commit `61af409`, merged at `a89db24084b7f21d05340992cd4dae7550e85a83`.

### Phase 04 — Remediation Round 1

1. **Make Retry-After Seconds Conversion Overflow-Safe** (`001-overflow-safe-retry-after-seconds.md`, tier `sonnet-low`) — Fixed the overflow in retryAfterSeconds and added a MaxInt64 regression case. Exported API and header conditions are unchanged.
   Commit `ee8ade2`, merged at `8004a0f2cdbf3e441fdb22cf01a9bbec910e43bd`.

## Key decisions

_No `## Why this shape` section is recorded in `plan/overview.md`, so this plan's cross-task rationale was never written down. Per-task outcomes are under "What shipped" above._

## Findings

- **`hUpQ`** — **retryAfterSeconds computes (d + time.Second…** — dismissed — 2026-12-03 — reason: Duplicate of rzLQ: both describe the same overflow in retryAfterSeconds
  at api/apiresp/ratelimited.go:48-54 (int64((d + time.Second - 1) /
  time.Second) wraps negative for d within 1s of math.MaxInt64, so the
  minimum-1 clamp yields Retry-After: 1) and recommend the same fix.
  rzLQ is kept (it carries type:security, which may not be dismissed as a
  duplicate) and is dispositioned fix; its remediation spec covers this
  correctness concern in full.

- **`Xg33`** — **Unverifiable links into docs/mf-standards** — dismissed — 2026-12-03 — reason: Not actionable: the finding reports no broken link, only that link
  targets under docs/mf-standards could not be checked because the
  submodule is uninitialized in this plan worktree (git submodule status
  shows "-2854009c docs/mf-standards"; the directory is empty). No change
  to tracked content can resolve an unverifiable check. The README.md and
  docs/architecture links it names were not touched by this plan's
  phase 2 (task 002 left README.md and docs/architecture unchanged), and
  the plan forbids editing the submodule. Re-running the link check in a
  checkout with the submodule initialized is an environment step, noted
  in flagged_for_manager.

- **`rzLQ`** — **retryAfterSeconds computes (d + time.Second…** — dismissed — 2026-12-03 — reason: Already fixed: api/apiresp/ratelimited.go:48-57 now computes secs := int64(d / time.Second) and increments on a nonzero remainder, so it no longer adds (time.Second - 1) and cannot overflow. api/apiresp/ratelimited_test.go:78 covers time.Duration(math.MaxInt64) and expects MaxInt64/1e9+1. Landed in commit ee8ade2, merged via 8004a0f; both are ancestors of the plan branch HEAD (git merge-base --is-ancestor). The gate's security lens confirmed the fix is correct.

- **`noBh`** — **Cap very large Retry-After values** — promoted — ref: `noBh` — 2026-12-03

## Remediation

- Rounds used: 1 across all gates (resolved max_rounds: 4 per gate).
- Remediation tasks added: 1 (resolved max_tasks_per_remediation_round per round: 25).
- Remediation phases:
  - `remediation-01` — 1 task(s)
- Security review required: yes (at least one remediation phase carries `security_review: required`).

## Final Task State

# TODO

## Purpose and scope

Tracking document for the active plan.

## Tasks

### Phase 02 — Rate-Limited Core Error Code

- [x] [001-apiresp-rate-limited.md](./phase-02-rate-limited-code/001-apiresp-rate-limited.md) — tier `sonnet-med` · branch `plan/auth-host-hardening-decisions-02-001` · commit `2c87853` · merge `5a5c4ac`
- [x] [002-document-rate-limited.md](./phase-02-rate-limited-code/002-document-rate-limited.md) — tier `sonnet-low` · branch `plan/auth-host-hardening-decisions-02-002` · commit `419d84f` · merge `928531d`

### Phase 03 — Documentation Updates

- [x] [001-update-architecture-docs.md](./phase-03-doc-updates/001-update-architecture-docs.md) — tier `sonnet-high` · branch `plan/auth-host-hardening-decisions-03-001` · commit `61af409` · merge `a89db24084b7f21d05340992cd4dae7550e85a83`

### Phase 04 — Remediation Round 1

- [x] [001-overflow-safe-retry-after-seconds.md](./phase-04-remediation-01/001-overflow-safe-retry-after-seconds.md) — tier `sonnet-low` · branch `plan/auth-host-hardening-decisions-04-001` · commit `ee8ade2` · merge `8004a0f2cdbf3e441fdb22cf01a9bbec910e43bd`
