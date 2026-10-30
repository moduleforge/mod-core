# System Actor Marker And Authorizer Contract Text

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task resolves the mod-core part of followups `j75L` and `qvSR` (both filed in **mod-users'**
project followups, `/Users/zane/playground/moduleforge/mod-users`, against mod-core).

- `j75L`: `opctx.AuthContext` carries no explicit system-actor marker, so consumers infer trust
  from absent fields. mod-users' `gated()` treats every non-anonymous context with
  `SessionID == 0` and `CredentialID == 0` as a trusted system actor and skips both the assurance
  gate and the owning-party gate, yet mod-users itself builds sessionless contexts for real users.
  mod-core must provide an explicit marker so consumers can fail closed on sessionless contexts
  that are not system actors.
- `qvSR`: the `Authorizer` contract text (`api/authz/authz.go`, the "Trust and assurance"
  paragraph, and `OwnerScopedTypeAuthorizer`'s doc) and the `AuthContext.ImpersonatorPrincipalID`
  comment (`api/opctx/opctx.go`) say a conforming implementation applies only the operation-level
  assurance gate and lists only the four arms. mod-users' engine also enforces the owning party's
  policy in its prelude. The contract should describe such implementation-level owning-party
  gating, so a 403 for a wildcard or grant holder is not read as a contract violation.

Related: `WZTj` (mod-users project followup, origin mod-billing) asks for a general,
migration-order-safe system-actor seeding path. **Decision: out of scope for this task; it stays a
followup.** It asks for a composer-facing declaration mechanism (manifest or library) and names
mod-users' hard-coded seed as the gap; mod-core already provides `core_ensure_system_actor`
(EXECUTE restricted) and `service.SystemActorProfileID`. Your only obligation is requirement 7.

Suggested role: developer-go. Runs after task 005 (the list-side row filter hook), whose contract
this text must describe, and after task 001 (same files).

## Requirements

1. **Explicit marker.** Add an explicit system-actor marker to `opctx.AuthContext`, for example a
   `SystemActor bool` field, set by `opctx.WithSystemActor` and by nothing else in mod-core, and an
   accessor such as `func IsSystemActor(ctx context.Context) bool` that is true only when ctx
   carries an AuthContext with the marker set, `Anonymous` false and a positive `ProfileID`.
   Document that the marker asserts authority without authentication and is for trusted code only,
   and that a context without a session, a credential or the marker is **not** a trusted context.
   Additive only: `WithSystemActor`'s signature does not change, and no existing field changes
   meaning. Choose names that read well next to `Anonymous`; justify any deviation.
2. **Marker vs. impersonation.** A context cannot be both a system actor and impersonating or
   anonymous. State this in the doc, and make the accessor (and task 001's validation, if task 001
   added one) treat such a combination as not a system actor (fail closed).
3. **Contract text (`qvSR`).** Rewrite, in `api/authz/authz.go`:
   - the "Trust and assurance" paragraph of the `Authorizer` doc: the assurance exemption applies
     only to contexts carrying the explicit system-actor marker and to the anonymous context; a
     sessionless, credential-less context without the marker is not exempt; and a conforming
     implementation may apply implementation-level gates in its prelude, before the arms, such as
     refusing (`apiresp.ErrForbidden`) an actor outside the target's owning party whose session or
     credential does not meet that party's policy. Describe this generically (owning-party policy),
     without naming mod-users' columns or functions;
   - the parity obligation: an implementation that adds such a gate must apply the same predicate
     on the list side through the generator's row-filter hook (task 005), or list and single-row
     checks disagree;
   - `OwnerScopedTypeAuthorizer`'s doc: its four arms are evaluated subject to the same
     implementation-level prelude gates;
   - the `AuthContext.ImpersonatorPrincipalID` and `SessionID` comments in `api/opctx/opctx.go`,
     which say "only trusted system-actor contexts and the anonymous context skip it": refer to the
     explicit marker.
   Keep whatever task 001 established about the impersonation session invariant.
4. **Task 005 binding.** If task 005 introduced a binding of request authentication inputs for the
   generated access functions, extend it with the system-actor marker so a module's row predicate
   can tell a trusted system context apart from a missing binding, and document it there.
5. **mod-core call sites and stand-ins.** Every place in mod-core that builds a system context
   uses `WithSystemActor` (grep non-test `AuthContext{` literals). If the `api/internal/authztest`
   stand-ins or `api/apiresp/ordertest` identities model the exemption, key it on the marker.
   Update `ordertest`'s system-actor identity, if any, to carry the marker.
6. **Tests.** Unit tests: `WithSystemActor` sets the marker; `IsSystemActor` is false for no
   context, the zero AuthContext, an anonymous context, a sessionless user context built with
   `WithAuthContext`, an impersonating context, and a context with the marker but a non-positive
   `ProfileID`; true for a `WithSystemActor` context. `RequireAuthenticated` behaviour is unchanged
   for every existing case.
7. **`WZTj` note.** In the report, state whether `core_ensure_system_actor` plus
   `service.SystemActorProfileID` already satisfy `WZTj`'s points (a) and (b) for a module seeding
   its own system actor in its own migration, and what remains, so the manager can annotate or
   retarget `WZTj`. Do not implement anything for it.
8. **Docs.** Update `AGENTS.md`'s `opctx/` and `authz/` rows and
   `docs/architecture/type-level-authorization.md` ("Trusted system-actor contexts and the
   anonymous context skip both checks", and any related text) to the marker-based rule and the
   prelude-gate allowance. Write current behaviour only, with no plan, phase, task or finding names.
9. **Downstream.** `opctx` and `authz` are imported by every module: mod-users, mod-authz,
   mod-audit, mod-billing, mod-tokens, mod-workflows, mod-tasks, mod-repos, app-mfmanager (and
   outside this plan mod-tags, mod-contacts, mod-notifications). This task must not break their
   builds: additions only. Grep the sibling plan worktrees for unkeyed `opctx.AuthContext{...}`
   literals (an added field breaks them) and for production code that builds a system context with
   `WithAuthContext` instead of `WithSystemActor` (it would not carry the marker). Report each hit;
   file the second kind as a finding naming the sibling file, since such contexts will lose trust
   once consumers key on the marker. Adopting the marker in mod-users' `gated()` is mod-users' work,
   out of scope here.
10. **Working rules.**
    - Work only in your task worktree. Never run `scripts/link-siblings.sh` (in any repository)
      and never run a bare `make preflight` at a repository root in a plan or task worktree: both
      repoint shared sibling links. The sub-project `make build` targets' own tool checks are fine.
    - Run integration tests only against a throwaway Postgres container you start and remove
      yourself (the `AGENTS.md` recipe, "Integration tests (throwaway Postgres)"). Never use
      `make dev.start` or the shared `users-module-postgres` container. Remove your container even
      when tests fail.
    - Never edit mod-users or any other sibling.
11. **Findings.** File any out-of-scope issue (including sibling-owned ones, naming the sibling
    repository and file in the text) with `followups_add`, `plan_slug: identity-model-impl`,
    `phase_slug: identity-engine-proof-remediation`, and a `type:` tag. Never edit any
    `followups.yaml` and never remove a followup. In the report, state that the mod-core parts of
    `j75L` and `qvSR` are resolved; both live in mod-users' store, so the manager decides whether
    `j75L` stays open for mod-users' adoption of the marker.

## Validation

1. The new unit tests pass; `IsSystemActor` (or your named equivalent) and the marker are covered
   for every case in requirement 6.
2. `rg -n "only trusted system-actor contexts" api/ docs/ AGENTS.md` shows only text that names
   the explicit marker.
3. From the task worktree root: `make build` and `make test` pass; `cd api && make lint` passes;
   `cd model && make verify` passes.
4. The full integration suite passes against a throwaway Postgres (the `AGENTS.md` recipe), and no
   container of yours is left running.
5. **mod-users still builds against the changed mod-core**, without editing mod-users. Record
   `git -C /Users/zane/playground/moduleforge/mod-users/worktrees/plan/identity-model-impl status --porcelain`
   before and after; it must be unchanged.
   - Against this task's change (before merge): write a scratch `go.work` in your scratch directory
     (never inside mod-users) with a `go` directive no lower than mod-users' `api/go.mod`,
     `use /Users/zane/playground/moduleforge/mod-users/worktrees/plan/identity-model-impl/api`, and
     the unversioned replaces `replace github.com/moduleforge/core-api => <your task worktree>/api`
     and `replace github.com/moduleforge/core-model => <your task worktree>/model`. In mod-users'
     `api/` directory run `GOWORK=<scratch>/go.work go build ./...`,
     `GOWORK=<scratch>/go.work go vet ./...` and `GOWORK=<scratch>/go.work go vet -tags=integration ./...`.
     All must pass, or fail identically on an unchanged checkout (record that baseline first).
   - Against the plan state: in the mod-users plan worktree run
     `MODULEFORGE_SIBLINGS_DIR=/Users/zane/playground/.flow/siblings/mod-users make build.api`. It
     must pass (it builds against mod-core's plan worktree; the phase gate repeats it after merge).
6. `git diff --stat` (excluding `plan/`) touches only `api/opctx/`, `api/authz/` (including
   `api/authz/setup/` for requirement 4), `api/internal/authztest/`, `api/apiresp/ordertest/`,
   `AGENTS.md` and `docs/`.
7. The report has the downstream grep results (requirement 9) and the `WZTj` note (requirement 7).

## References

- `j75L`, `qvSR`, `WZTj`: mod-users project followups (`project_root`
  `/Users/zane/playground/moduleforge/mod-users`).
- `api/opctx/opctx.go`, `api/authz/authz.go`.
- [Task 005 of this phase](./005-list-side-row-filter-hook.md): the row-filter hook and any
  authentication-input binding.
- [Task 001 of this phase](./001-enforce-impersonation-session-invariant.md): the impersonation
  session invariant outcome.
- mod-users (read-only): `api/internal/authz/authz.go` (`gated`, `authorizePrelude`).
- `docs/architecture/type-level-authorization.md`: the trusted-context rule.

## Status

Outcome: succeeded (2026-10-30).

- Added `AuthContext.SystemActor`, `opctx.IsSystemActor` (marker set, `Anonymous` false, `ImpersonatorPrincipalID` 0, positive `ProfileID`); `WithSystemActor` sets the marker (`api/opctx/opctx.go`, tests in `api/opctx/opctx_test.go`).
- Rewrote the `Authorizer` "Trust and assurance" text, added "Implementation-level gates" with the list-side parity obligation, and extended `OwnerScopedTypeAuthorizer`'s doc (`api/authz/authz.go`).
- Row-filter binding: `setup.BindAuthInputs` now also binds `opctx.IsSystemActor(ctx)`; the predicate gains a sixth argument `p_system_actor BOOLEAN` (NULL unbound, false/true bound). Golden file, `api/authz/setup/row_filter*.go`, `setup.go` doc, `api/internal/authztest/authztest.go` stand-in and tests updated.
- Docs: `AGENTS.md`, `docs/architecture/type-level-authorization.md`, `docs/architecture/identity-model.md`.
- Validation: unit tests, `make build`, `make test`, `api` lint, `model` verify, full integration suite (throwaway Postgres, removed), mod-users scratch-GOWORK build/vet/vet-integration and plan-state `make build.api` all passed; mod-users `git status --porcelain` unchanged (empty).
- Decisions: see structured report.
