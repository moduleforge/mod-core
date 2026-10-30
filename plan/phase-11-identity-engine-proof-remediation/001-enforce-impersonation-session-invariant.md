# Enforce The Impersonation Session Invariant

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task resolves mod-core project followup `bRvr` (in mod-core's `plan/followups.yaml`). The
`opctx.AuthContext` invariant "`ImpersonatorPrincipalID != 0` implies `SessionID != 0`" is stated
only in comments today: `AuthContext` is a plain struct and `WithAuthContext` does not validate,
so host code could build an impersonating context without a session, and an Authorizer that
exempts sessionless contexts from the operation-level assurance gate would then skip that gate for
an administrator acting as someone else.

The user's decision: **enforce the invariant in code, unless `SessionID` is already enforced
upstream; in that case, document where it is enforced and add an inline context comment.** You
must check upstream first and choose accordingly (requirement 1).

Suggested role: developer-go. No standard skill covers the upstream check; the code change follows
the ordinary implement-task flow. This is the first task of the phase. Tasks run one at a time in
this phase, because tasks 001 and 006 both edit `api/opctx/opctx.go` and `api/authz/authz.go`.
Task 006 adds the explicit system-actor marker; do not add it here.

## Requirements

1. **Upstream check, before any edit.** Find every production (non-test) place that builds an
   `opctx.AuthContext` with a non-zero `ImpersonatorPrincipalID`, in mod-core and in the sibling
   plan worktrees under `/Users/zane/playground/moduleforge/*/worktrees/plan/identity-model-impl`
   (read-only). Start with mod-users' authenticator
   (`api/internal/auth/authenticator.go`, where the impersonator is read from the session row) and
   grep every sibling for `ImpersonatorPrincipalID:` and `.ImpersonatorPrincipalID =` in `*.go`
   files outside `_test.go`. "Enforced upstream" means **every** such producer derives the
   impersonator from the same session row whose id it puts in `SessionID`, so a non-zero
   impersonator without a session cannot be produced. Record each producer with file:line and your
   verdict in the task Status and the report.
2. **If the invariant is not enforced upstream (any producer can violate it), enforce it in
   mod-core code**, fail closed and without panics on request paths:
   - Preferred shape: a validation method on `AuthContext` (for example
     `func (ac AuthContext) Validate() error`, or an unexported helper) that reports an
     impersonating context with `SessionID == 0` as invalid, and `authz.RequireAuthenticated`
     returning `apiresp.ErrUnauthenticated` for an invalid context, so `authz.RequireAuth` answers
     401. Valid contexts (including valid impersonating, system-actor and anonymous contexts) must
     behave exactly as today.
   - Do not silently normalize a violating context (for example by clearing the impersonator):
     that would misattribute audit records. Do not panic in `WithAuthContext`.
   - You may choose another enforcement point if you justify it in the report, provided a
     violating context can pass no mod-core gate and no valid context changes behaviour.
   - If the `api/internal/authztest` stand-ins model an assurance exemption for sessionless
     contexts, they must not exempt a violating impersonating context.
3. **If the invariant is enforced upstream**, make no behavioural change. Instead state in the
   `AuthContext.ImpersonatorPrincipalID` and `SessionID` field comments, and in the "Trust and
   assurance" paragraph of the `Authorizer` doc (`api/authz/authz.go`), that the host's
   authentication middleware derives impersonation from the session row, so the invariant holds
   by construction, and add an inline comment at `WithAuthContext` saying it does not validate and
   why. Name no plan, phase or task in these comments.
4. Either way, keep `AGENTS.md`'s `opctx/` and `authz/` rows and any architecture doc that states
   the invariant (grep `docs/` for `ImpersonatorPrincipalID` and "impersonat") consistent with the
   outcome.
5. **Tests** (code path only): table-driven unit tests for the validation and for
   `RequireAuthenticated` (violating impersonating context gives `ErrUnauthenticated`; a valid
   impersonating context with a session passes; the existing anonymous, zero-profile and
   system-actor cases are unchanged), and a `RequireAuth` middleware test that answers 401 for a
   violating context.
6. **Downstream.** `opctx` and `authz` are imported by every module: mod-users, mod-authz,
   mod-audit, mod-billing, mod-tokens, mod-workflows, mod-tasks, mod-repos, app-mfmanager, and
   (outside this plan) mod-tags, mod-contacts, mod-notifications. This task must not break their
   builds: keep every existing exported name and signature; additions only. If the code path makes
   `RequireAuthenticated` stricter, grep the sibling plan worktrees' tests for impersonating
   contexts built without a `SessionID` and file each hit as a finding (requirement 8); do not
   edit siblings.
7. **Working rules.**
   - Work only in your task worktree. Never run `scripts/link-siblings.sh` (in any repository) and
     never run a bare `make preflight` at a repository root in a plan or task worktree: both repoint
     shared sibling links. The sub-project `make build` targets' own tool checks are fine.
   - Run integration tests only against a throwaway Postgres container you start and remove
     yourself (the recipe in `AGENTS.md`, "Integration tests (throwaway Postgres)"). Never use
     `make dev.start` or the shared `users-module-postgres` container. Remove your container even
     when tests fail.
8. **Findings.** File any out-of-scope issue you discover (including sibling-owned ones, naming the
   sibling repository and file in the text) with `followups_add`, `plan_slug: identity-model-impl`,
   `phase_slug: identity-engine-proof-remediation`, and a `type:` tag. Never edit any
   `followups.yaml` and never remove a followup. In the report, list `bRvr` as resolved by this task
   so the manager can close it.

## Validation

1. The report and the task Status contain the upstream producer table (file:line, derives from the
   session row yes or no) and the chosen path (code or docs).
2. Code path: the new unit and middleware tests fail before the change and pass after it.
   Docs path: `git diff` shows comment and doc changes only (no `.go` logic change).
3. From the task worktree root: `make build` and `make test` pass; `cd api && make lint` passes;
   `cd model && make verify` passes.
4. The integration suites pass against a throwaway Postgres (the `AGENTS.md` recipe), and
   `docker ps -a` shows no container of yours left behind.
5. `git diff --stat` (excluding `plan/`) touches only `api/opctx/`, `api/authz/`, possibly
   `api/internal/authztest/` and `api/apiresp/ordertest/`, `AGENTS.md` and `docs/`.
6. No sibling repository has uncommitted changes from this task
   (`git -C <sibling plan worktree> status --porcelain` unchanged).

## References

- `bRvr`: mod-core project followup (the finding text, including the four options the evaluator
  listed; the user chose code enforcement unless upstream already enforces).
- `api/opctx/opctx.go`: `AuthContext`, `WithAuthContext`, `WithSystemActor`.
- `api/authz/authz.go`: the `Authorizer` "Trust and assurance" paragraph and
  `RequireAuthenticated`.
- [Remediation round 1 task](../phase-06-remediation-01/001-harden-authz-auth-context-gates.md) and
  [remediation round 2 task](../phase-07-remediation-02/001-conform-impersonating-fixtures-to-session-invariant.md):
  how the invariant was documented and the fixtures conformed.
- mod-users plan worktree: `/Users/zane/playground/moduleforge/mod-users/worktrees/plan/identity-model-impl`
  (read-only).

## Status

Outcome: succeeded (docs path), 2026-10-30. Followup `bRvr` is resolved by this task.

Chosen path: **docs** (invariant is enforced upstream; no `.go` logic change).

Upstream producers of a non-zero `ImpersonatorPrincipalID` (non-test `*.go`, all sibling plan worktrees plus mod-core; main checkouts of repos without a plan worktree have none):

| Producer (file:line) | Derives impersonator from the same session row as SessionID |
|---|---|
| mod-users `api/internal/auth/authenticator.go:333-338` (`poolLiveness`, scans `session_liveness`; `session_id := v_session.id` and `impersonator_principal_id` are OUT columns of the same `mod_users.session_liveness` row, baseline migration 0100) | yes |
| mod-users `api/internal/auth/authenticator.go:224` (`Identity` literal from that row; the only non-test `Identity{` construction) | yes |
| mod-users `api/internal/auth/identity.go:49` (`Identity.AuthContext()`, copies both fields from the same Identity) | yes |
| mod-users `api/internal/auth/authenticator.go:395` (`checkAppGate` candidate context, copies both from the Identity) | yes |
| mod-core `api/apiresp/ordertest/ordertest.go:95` (test-support fixture `Impersonating`; hard-codes `SessionID: 1`) | n/a: fixture, always sets a session |
| mod-audit `api/service/observer.go:102` (reads the context into an audit row; produces no AuthContext) | n/a: consumer |

The credential-liveness branch never reads an impersonator, so credential contexts carry none. Verdict: enforced upstream; every production producer derives both fields from one session row.

Changes (comments and docs only): `api/opctx/opctx.go` (field comments, `WithAuthContext` doc comment saying it does not validate and why), `api/authz/authz.go` ("Trust and assurance" paragraph), `AGENTS.md` (`authz/` and `opctx/` rows), `docs/architecture/type-level-authorization.md`.

Validation: `make build`, `make test`, `cd api && make lint`, `cd model && make verify` passed; integration suites passed against a throwaway Postgres container, removed afterwards (`docker ps -a` shows none left). No sibling edited. Logs under `.flow/validation-logs/`.
