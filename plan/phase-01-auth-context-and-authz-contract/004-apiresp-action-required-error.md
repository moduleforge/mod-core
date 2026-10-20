# Apiresp Action Required Error

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Add a shared action-required **error** to `api/apiresp`. A service or an `Authorizer` returns it
(or wraps it), and `apiresp.WriteError` renders it as the action-required envelope
(`{"action":{code,message,path,data?}}`) with the action code's bound status, the same way
`WriteActionRequired` renders it today. This folds mod-core followup `Uure` into the plan
(execution-order contradiction C9, resolved).

Today `apiresp` has the action-required **writer** (`ActionCode`, `ActionBody`, `ActionEnvelope`,
`WriteActionRequired`, from the earlier `apiresp-action-required` plan) but no **error value**. A
step-up refusal raised deep inside a service, for example by mod-users' `Authorizer` inside
mod-repos, mod-workflows or mod-authz, has no way to reach `WriteError` as an action. Each module
renders it by hand or it reaches the client as a plain 409, 403 or 500. Consumers of the new error:

- **mod-authz** (phase 14, decision A20, risk 4): its `ErrStepUpRequired` becomes a value built
  with this type, with action `users.step_up_required` (409), instead of a mod-authz-local
  `WriteActionRequired` rendering.
- **mod-users** (phase 6 tasks `005-sessions-and-auth-routes` and `007-self-service-and-principals`,
  phase 8; decisions U8, U14, constraint U-X13): every step-up refusal returns or wraps it,
  including self-service `AUTH_SELF_SERVICE_MAX_AUTH_AGE` refusals and the engine's assurance gate
  (`op.min_acr`, `op.max_auth_age`).
- Indirectly, **mod-repos** (R11) and **mod-workflows** (risk 5): a step-up raised by the engine in
  their services now renders as the action through their existing `WriteError` calls.

Suggested role: `developer-go`. No standard skill covers it. Confined to `api/apiresp` and
`AGENTS.md`. It does not depend on tasks 001 to 003 and may run in parallel with 001 and 002
(`apiresp` reads only `opctx.RequestID`, which task 002 leaves unchanged). It merges before task
003, which closes the phase and runs its full validation.

## Requirements

1. **Error type and constructor**, in a new file `api/apiresp/action_error.go`, with exactly these
   names, because other projects plan against them (section 7.9 of
   [the API surface](../notes/mod-core-api-surface.md)):

   ```go
   // ActionRequiredError is an error that WriteError renders as the
   // action-required envelope with the action code's bound status.
   type ActionRequiredError struct {
       // unexported: action ActionCode; message, path string; data any
   }
   func ActionRequired(action ActionCode, message, path string, data any) error
   func (e *ActionRequiredError) Error() string     // "action required: " + action.Code; never sent to clients
   func (e *ActionRequiredError) Unwrap() error     // the error sentinel bound to the status; see 2
   func (e *ActionRequiredError) Action() ActionCode
   ```

   - The fields are unexported, so `ActionRequired` is the only way to build a usable value.
   - `ActionRequired` applies the same `isAppRelativePath` guard as `WriteActionRequired` and
     **panics** when `path` is not application-relative. The bug then surfaces where the error is
     built, not where it is written, and keeps the package's existing open-redirect convention.
   - The `message` and `data` caller obligations are those of `WriteActionRequired` (message safe
     to show; data minimal, non-sensitive, no internal identifiers or tokens). State them in the
     doc comment.
   - The value is safe to hold in a package-level `var` and to return from many requests: it is
     immutable after construction. mod-authz declares
     `var ErrStepUpRequired = apiresp.ActionRequired(...)` and callers match it with `errors.Is`
     (pointer identity) or with `errors.As` against `*apiresp.ActionRequiredError`.
2. **`Unwrap` keeps status-consistent classification.** `Unwrap` returns `ErrConflict` for a 409
   action, `ErrForbidden` for a 403 action, and nil for any other status (503 included). A caller
   that branches on `errors.Is(err, apiresp.ErrConflict)` therefore still sees a step-up refusal as
   a conflict, which is the property mod-authz A20 relied on when it wrapped `ErrConflict`. The
   status set itself stays unvalidated, as `ActionCode`'s doc comment already says.
3. **`WriteError` renders it** (`api/apiresp/writer.go`):
   - Before `classify`, `WriteError` checks `errors.As(err, &are)` for `*ActionRequiredError`. On a
     match it calls `WriteActionRequired(w, r, are.action, are.message, are.path, are.data)` and
     returns. The envelope is the `action` envelope, never the `error` envelope, and the status is
     `action.Status` verbatim (503 included), exactly as `WriteActionRequired` writes it.
   - This holds when the error is wrapped (`fmt.Errorf("...: %w", err)`), and the outermost
     action-required error wins when several are wrapped.
   - A zero-value `*ActionRequiredError` (empty code, not built by `ActionRequired`) is a
     programmer error. `WriteError` renders it as `internal_error` (500) and logs it through
     `logServerError`, rather than panicking in the writer.
   - Nothing else in `WriteError` changes: sentinels, field details and the 5xx logging behave as
     before.
4. **Documentation** in the code:
   - `action.go`: the `WriteActionRequired` doc comment says it is also reached through
     `WriteError` for an `ActionRequiredError`, and that it remains the only place that builds and
     writes an `ActionEnvelope`.
   - `errors.go` package comment: name the third outcome (action-required) and the error that
     carries it.
   - `action_error.go`: doc comments on every exported name, with a short example of a module
     declaring its step-up error from its own registered `ActionCode`.
5. **Tests** in a new `api/apiresp/action_error_test.go` (table-driven, `httptest`):
   - `WriteError(ActionRequired(...))` writes the action envelope with the bound status for 403,
     409 and 503 actions, with `data` present and omitted, and never writes an `error` member.
   - A wrapped action-required error (`fmt.Errorf("x: %w", ...)`, two levels) renders the same.
   - `errors.Is(err, apiresp.ErrConflict)` holds for a 409 action, `errors.Is(err,
     apiresp.ErrForbidden)` for a 403 action, and neither for a 503 action. `errors.Is` against a
     package-level `ActionRequired` value matches by identity, and `errors.As` recovers the type and
     its `Action()`.
   - `ActionRequired` panics for each path the `WriteActionRequired` guard rejects (reuse that
     test's rejection cases) and does not panic for an accepted path.
   - A zero-value `*ActionRequiredError` passed to `WriteError` yields 500 `internal_error` without
     panicking.
   - The existing `WriteError` and `WriteActionRequired` tests pass unchanged.
6. **`AGENTS.md`** (decision D16): the `apiresp/` row currently omits the action-required writer
   entirely. Add `ActionCode`, `WriteActionRequired` (the third response writer, with its
   application-relative `path` guard) and `ActionRequired(...)` / `*ActionRequiredError` (the
   error `WriteError` renders as the action envelope; 403 and 409 actions unwrap to `ErrForbidden`
   and `ErrConflict`). Also list `Conflict(...)`, which the row omits too.
7. **No edit to `docs/mf-standards`** (decision D28). Its `api-response-design.md`, section
   "Go-layer ownership", describes `WriteActionRequired` as the only action-required path and says
   `WriteError` never emits the action envelope. Report the exact proposed followup for
   docs-mf-standards (target project, title of at most 45 characters, tags, text) under
   `requests_for_manager`, so the standard records that `WriteError` delegates an
   `ActionRequiredError` to `WriteActionRequired`.
8. Any change to a name, signature or the `Unwrap` rule fixed above must be recorded in this task
   document and flagged in the structured report, because mod-authz and mod-users plan against it.

## Validation

- `go doc ./apiresp ActionRequired` and `go doc ./apiresp ActionRequiredError` (from `api/`) show
  the names and signatures in requirement 1.
- `grep -n "ActionRequiredError" api/apiresp/writer.go` shows the check placed before `classify`.
- `cd api && go test ./apiresp/...` passes, including the new tests and the unchanged existing
  ones.
- `make build`, `make test` and `cd api && make lint` pass.
- `grep -n "WriteActionRequired\|ActionRequired(" AGENTS.md` shows the updated `apiresp/` row.
- `git diff --stat` touches only `api/apiresp/` and `AGENTS.md` (and this task's own report
  files), and nothing under `docs/mf-standards`.

## Metadata

architectural_impact: true

## Assumptions

- `api/apiresp/action.go` (the `WriteActionRequired` writer and its `isAppRelativePath` guard) is
  as the `apiresp-action-required` plan left it (`plan/plan-summary-apiresp-action-required.md`).
- mod-core registers no action code of its own. Action codes stay per-module (`ActionCode`'s
  ownership boundary). mod-users' `users.step_up_required` (409) lives in mod-users'
  `api/internal/useraction` package. mod-authz cannot import that internal package, so it declares
  its own `apiresp.ActionCode{Code: "users.step_up_required", Status: http.StatusConflict}` value,
  as its API surface already plans.
- Existence masking: `entity.AuthorizeResolve` returns an `Authorize` error unchanged for an
  existing target and `ErrForbidden` for a masked miss. This task does not change that. A
  risk recorded in [the execution order](../notes/execution-order.md) (C9) concerns where mod-users'
  engine evaluates its assurance gate; report anything you observe but do not change
  `AuthorizeResolve`.

## References

- [Mod-core API surface](../notes/mod-core-api-surface.md), section 7.9: the binding `apiresp`
  names.
- [Execution order](../notes/execution-order.md): contradiction C9 and deadline O16.
- [Decisions and resolutions](../notes/decisions-and-resolutions.md): D16, D28 and D29.
- `api/apiresp/action.go`, `writer.go`, `errors.go`, `invalidinput.go` and `conflict.go`: the
  existing writer, the error-to-envelope mapping, and the constructor pattern to mirror.
- `docs/mf-standards/architecture/api-response-design.md`, sections "Action-required responses"
  and "Go-layer ownership": the envelope and status rules (read only).
- mod-authz plan, `plan/notes/decisions-and-resolutions.md` A20 and risk 4, and
  `plan/notes/mod-authz-api-surface.md` section 4.3: the consumer's step-up error.
- mod-users plan, `plan/notes/decisions-and-resolutions.md` U8 and U14, and
  `plan/notes/mod-users-api-surface.md` section 6.2: the engine's assurance gate.

## Checkpoint hints

- After `action_error.go` and its tests.
- After the `WriteError` change and its tests.
- After the doc comments and the `AGENTS.md` row.

## Status

- Outcome: succeeded (2026-10-20).
- Validation: `go doc` shows the requirement 1 names and signatures; `ActionRequiredError` is checked in `api/apiresp/writer.go` before `classify`; `cd api && go test ./apiresp/...`, `make build`, `make test` and `cd api && make lint` pass; `AGENTS.md` `apiresp/` row updated; diff touches only `api/apiresp/` and `AGENTS.md`.
- Affected files: `api/apiresp/action_error.go`, `api/apiresp/action_error_test.go`, `api/apiresp/writer.go`, `api/apiresp/action.go`, `api/apiresp/errors.go`, `AGENTS.md`.
- No name, signature or `Unwrap` rule changed from requirement 1/2. A typed-nil `*ActionRequiredError` is treated like a zero value (500 `internal_error`); its methods are nil-safe.
