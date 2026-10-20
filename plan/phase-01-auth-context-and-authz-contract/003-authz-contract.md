# Authz Contract

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Fix the authorization contract every `Authorizer` implementation (mod-users' production
authorizer, the `authztest` stand-ins, decorators) codes against: the documented arms of
`Authorize`, the new owner-scoped type capability `AuthorizeTypeIn` with its fail-closed helper,
and an anonymous-aware 401 gate. Suggested role: `developer-go` (with `architect-backend` for the
contract documentation). No standard skill covers it.

Depends on task 002 (`opctx.AuthContext` must exist) and on task 004
(`004-apiresp-action-required-error`), which is ordered before this task so that this task closes
the phase and its validation covers both. Later phases call `AuthorizeTypeIn` from
service create paths; the generator arms that implement owned scope and the own arm in SQL are
phase 3 (`access-function-generator`), not this task.

## Requirements

1. **`Authorizer` documentation** in `api/authz/authz.go`: keep `Authorize(ctx, op, target *int64)`
   and its signature; document that the effective actor is `opctx.ProfileID` and that a conforming
   implementation evaluates, in order: the wildcard arm (operator actors only), entity and
   type-entity grants (scope `entity`), owned-scope grants, and the own arm
   (`owner_id = profile_own_subject(actor)` and the operation's `ownership_confers`); `impersonate`
   is never conferred by ownership. Also document that a conforming implementation trusts the
   installed `AuthContext` and applies only the operation-level assurance gate (decision D23), and
   returns an assurance refusal as the shared action-required error built with
   `apiresp.ActionRequired` (API surface 7.9, decision D29) so that `WriteError` renders it as an
   action. Remove all sudo and `assume` wording from the package. Keep `TypeAuthorizer` /
   `AuthorizeType` unchanged in behavior.
2. **`OwnerScopedTypeAuthorizer` and `AuthorizeTypeIn`**, exactly as fixed in section 7.2 of
   [the API surface](../notes/mod-core-api-surface.md):
   - `type OwnerScopedTypeAuthorizer interface { AuthorizeTypeIn(ctx, operation string, typeID int64, ownerID int64) error }`.
   - `func AuthorizeTypeIn(ctx, az Authorizer, operation string, typeID int64, ownerID *int64) error`:
     `ownerID == nil` delegates to `AuthorizeType`; fails closed with `apiresp.ErrForbidden` for a
     nil `az` (including a typed-nil held in the interface, matching how `AuthorizeType` treats
     it), `typeID <= 0`, or `*ownerID <= 0`; an `az` implementing the capability is called with
     `*ownerID`; an `az` without it falls back to `AuthorizeType` (never to `Authorize` with a
     non-nil target) — decision D18.
   - Document the conforming semantics on the interface: wildcard; type-entity grant on the exact
     type; owned-scope grant with `target_id = ownerID` and `target_type_id` NULL, equal to
     `typeID`, or (with `include_subtypes`) an ancestor of `typeID`; the own arm when
     `ownerID = profile_own_subject(actor)` and the operation's `ownership_confers`.
3. **Anonymous-aware 401** (decision D8): `RequireAuthenticated` returns
   `apiresp.ErrUnauthenticated` when there is no `AuthContext` **or** the `AuthContext` has
   `Anonymous` set; `RequireAuth` inherits it. Update both doc comments (`middleware.go`) to state
   the rule and that it is a behavior change: the anonymous actor no longer passes the 401 gate.
4. **Tests**:
   - `api/authz/authz_test.go`: `AuthorizeTypeIn` table tests covering nil `ownerID` delegation,
     each fail-closed input (nil az, typed-nil az, `typeID <= 0`, `*ownerID <= 0`), dispatch to a
     capable authorizer with the dereferenced owner, fallback to `AuthorizeType` for an authorizer
     without the capability (asserting `Authorize` is never called with a non-nil target), and
     error propagation; `RequireAuthenticated` for no context, a normal `AuthContext`, an
     impersonating `AuthContext`, a system-actor context, and an `Anonymous` one.
   - `api/authz/middleware_test.go`: 401 for no context and for an anonymous context; pass-through
     otherwise.
   - `api/httpapi/require_auth_mount_test.go`: an anonymous `AuthContext` is answered 401 on gated
     routes and peer (ungated) routes are unaffected. If `api/apiresp/ordertest` lacks an identity
     for an anonymous `AuthContext`, add one (for example `AnonymousActor`) and report the name.
5. **Stand-in authorizers** in `api/internal/authztest/authztest.go`: no generator or grant-table
   column changes here (phase 3 owns those). Add an `AuthorizeTypeIn` implementation to the
   stand-in only if a test in this task needs it; otherwise leave the stand-in to phase 3 and say
   so in the report.
6. **Sudo wording outside `authz`**: update the comments in `api/httpapi/router.go` (401 gate) and
   `api/entity/authorize_resolve.go` that describe sudo-aware behavior, so they describe the
   `AuthContext` and anonymous rule.
7. **`AGENTS.md`** (decision D16): rewrite the `authz/` row (`AuthorizeTypeIn` and its fail-closed
   fallback, the four documented arms, anonymous-aware `RequireAuthenticated`/`RequireAuth`, no
   sudo wording) and remove the "sudo-aware" phrasing from the `httpapi/` row's route-order text.
8. Any change to a name or signature fixed in section 7.2 must be recorded in this task document
   and flagged in the structured report, because other projects plan against it.

## Validation

- `grep -rn -i 'sudo' api --include='*.go'` and
  `grep -rn -i -E '"assume"|assume(d)? identity' api --include='*.go'` return no matches
  (excluding `worktrees/`); any remaining hit is justified in the report. (Unrelated uses of the
  English word "assume", such as in `api/internal/fieldcrypto`, are not in scope.)
- `grep -n -i 'sudo' AGENTS.md` returns no matches.
- `go doc ./authz` (from `api/`) shows `OwnerScopedTypeAuthorizer` and `AuthorizeTypeIn` with the
  section 7.2 signatures.
- `make build`, `make test`, and `cd api && make lint` pass; `cd model && make verify` passes
  (unchanged schema, confirms the phase-end gate).
- The integration suites pass using the throwaway-Postgres recipe in `AGENTS.md` ("Integration
  tests (throwaway Postgres)"), including `api/service` and `api/httpapi` type-level authorization
  suites — this is the phase-end check that mod-core is green.
- Manual review: every fail-closed branch of `AuthorizeTypeIn` returns `apiresp.ErrForbidden` and
  has a test.

## Metadata

architectural_impact: true

## Assumptions

- Task 002 has landed: `opctx.AuthContext`, `opctx.ProfileID` and `opctx.Auth` exist, and
  `RequireAuthenticated` already reads `opctx.ProfileID`.
- Task 004 has landed: `apiresp.ActionRequired` and `*apiresp.ActionRequiredError` exist.
- The production `Authorizer` and its `AuthorizeTypeIn` live in mod-users; mod-core only defines
  the contract and the helper.

## References

- [Mod-core API surface](../notes/mod-core-api-surface.md), sections 7.1 and 7.2 — the binding
  `opctx` and `authz` contract.
- [Decisions and resolutions](../notes/decisions-and-resolutions.md), D7, D8, D16, D18, D23 and
  D29.
- [Work packages](../notes/work-packages.md), package 3 of this phase.
- `docs/architecture/identity-model.md`, "Authorization engine" and "Impersonation".
- `docs/architecture/type-level-authorization.md` and
  `docs/mf-standards/architecture/http-error-precedence.md` — existing `AuthorizeType` and 401
  contracts; their prose is updated in the doc-updates phase, not here.

## Checkpoint hints

- After `AuthorizeTypeIn`, the interface and their tests in `api/authz/authz.go`.
- After the anonymous-aware `RequireAuthenticated`/`RequireAuth` and their tests, including
  `require_auth_mount_test.go`.
- After the comment sweep and the `AGENTS.md` rows.

## Status

- Outcome: succeeded (2026-10-20).
- Validation: sudo/assume greps clean for `api/*.go` and `AGENTS.md`; `go doc ./authz` shows the 7.2 signatures; `make build`, `make test`, `cd api && make lint`, `cd model && make verify` pass; integration suites (throwaway Postgres, all packages) pass.
- Files: `api/authz/authz.go`, `api/authz/middleware.go`, `api/authz/authz_test.go`, `api/authz/middleware_test.go`, `api/apiresp/ordertest/ordertest.go`, `api/apiresp/ordertest/ordertest_test.go`, `api/httpapi/router.go`, `api/httpapi/require_auth_mount_test.go`, `api/entity/authorize_resolve.go`, `AGENTS.md`.
- Section 7.2 names and signatures are unchanged. `ordertest.AnonymousActor` added (an `Identity` installing an `AuthContext` with `Anonymous: true`); the existing `ordertest.Anonymous` still installs nothing.
- Decision: `AuthorizeTypeIn` detects a typed-nil `az` (reflect on pointer/map/slice/func/chan) and returns `ErrForbidden`, as requirement 2 states; `AuthorizeType` itself is unchanged and still does not detect typed-nil (it may panic, which also fails closed). The nil-`ownerID` delegation path goes through `AuthorizeType`, so typed-nil there keeps `AuthorizeType` behavior.
- Stand-in `api/internal/authztest` left unchanged (no test here needs `AuthorizeTypeIn`); phase 3 owns it.
