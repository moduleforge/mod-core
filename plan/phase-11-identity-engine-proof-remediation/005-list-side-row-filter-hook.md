# Module-Supplied Row Filter Hook For Generated Access Functions

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task resolves followup `Ddx9` (security, high; filed in **mod-users'** project followups,
`/Users/zane/playground/moduleforge/mod-users`, against mod-core). It restores list/single-row
parity for owning-party policy.

mod-users' single-row Authorizer refuses an acting profile outside the target's owning party
whose session or credential does not meet that party's `credential_rule` / `min_acr`
(mod-users `api/internal/authz/authz.go`, `authorizePrelude` -> `checkPartyPolicy` ->
`mod_users.session_meets_party_policy(p_session_id, p_credential_id, p_profile_id, p_party_id)` in
mod-users `model/migrations/sql/0100_baseline.sql`). The list side cannot do the same:
`GrantTableGenerator.GenerateForResource` (`api/authz/setup/grant_table.go`) emits
`accessible_<slug>_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])`, which has no session
or credential input, so the wildcard, entity, type-entity, owned-scope and own arms admit rows the
single-row check refuses. mod-users cannot change the generated SQL.

The fix is a **module-agnostic hook** in mod-core through which a module supplies the row
predicate. mod-core must not learn party policy, `credential_rule`, `min_acr` or any mod-users
name. The design below is preferred; you may choose another mechanism if you justify it in the
report, as long as mod-core stays module-agnostic and every requirement holds.

Suggested roles: developer-go with developer-sql; architecture judgement needed. Tier opus-high.
Runs after task 004 and before task 006, which builds on this hook (the system-actor marker and the
Authorizer contract text).

## Requirements

1. **Opt-in hook, unchanged default.** With no hook configured, `GenerateForResource`,
   `GenerateFuncs` and `ApplyFuncs` produce byte-identical output to today, keep the
   `accessible_<slug>_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])` signature, and every
   existing golden/text test passes unchanged. Existing call sites
   (`NewGrantTableGenerator()`, `&setup.GrantTableGenerator{}`) keep compiling and behaving the
   same.
2. **Every arm passes through the filter.** When a hook is configured, no arm (wildcard, entity
   grant, type-entity instance form, owned-scope, own) can admit a row the predicate rejects. The
   simplest way is to apply the predicate once over the UNION's result rather than per arm; either
   way, a test must prove each arm is filtered.
3. **Predicate contract (preferred design).** A module supplies a schema-qualified SQL function
   name, for example through a functional option on the generator
   (`NewGrantTableGenerator(setup.WithRowFilter("mod_users.access_row_permitted"))` or a field on
   `GrantTableGenerator`). mod-core defines the function's argument list and documents it; the
   module defines the function. The arguments are mod-core concepts only: the acting profile
   (`p_actor_entity_id`), the candidate row's `entities.id` and `owner_id`, and the request's
   authentication inputs from `opctx.AuthContext` (at least `SessionID` and `CredentialID`).
   The predicate returns BOOLEAN; NULL counts as false (fail closed).
4. **How request authentication reaches the predicate.** Choose one and justify it:
   - **(a) Explicit parameters.** When a hook is configured, the generated function takes
     additional authentication parameters (for example `p_session_id BIGINT`,
     `p_credential_id BIGINT`). This is explicit and fails loudly when a caller omits them, but it
     changes the function signature, which every list query in every composed module calls; a
     signature change also needs a `DROP FUNCTION` of the old signature, because
     `CREATE OR REPLACE` cannot change an argument list and an overload would make two-argument
     calls ambiguous.
   - **(b) A mod-core-owned, transaction-scoped binding.** The signature stays unchanged; mod-core
     exports a Go helper that writes the `opctx.AuthContext` inputs as transaction-local settings
     (`set_config('<mod-core-owned name>', value, true)`) on the caller's transaction, and the
     generated call passes them to the predicate. The predicate receives NULL when no binding was
     made, and the module's predicate decides (it must be able to tell "no binding" apart from a
     trusted system context; task 006 adds the system-actor marker, so leave room to bind it).
     This keeps every call site and app-mfmanager's rewriter unchanged, but works only inside a
     transaction and fails closed, silently, for callers that never bind.
   Whichever you choose, document it in the generator and package doc comments, including the
   failure mode when a caller supplies no authentication inputs.
5. **Injection safety and qualification.** The function name is validated against a strict
   pattern (schema-qualified lower_snake_case identifiers only) and rejected otherwise, like the
   existing slug guard. It is never treated as a canonical name: `ApplyFuncs`' qualification step
   must leave it as written, and the canonical-name lists must not grow because of it. Read
   app-mfmanager's managed-mode rewriter (`api/pgownership/accessfuncs.go` in
   `/Users/zane/playground/moduleforge/app-mfmanager/worktrees/plan/identity-model-impl`,
   read-only) and confirm it tolerates the extra schema-qualified call (and, for design (a), the new
   signature). If it would fail closed, file a finding against app-mfmanager rather than editing it.
6. **Cost.** The predicate runs per candidate row. State the expected cost in the doc comment and
   keep the generated SQL such that a module can supply an inlinable `LANGUAGE sql STABLE`
   predicate.
7. **Tests.**
   - Generated-code tests (`api/authz/setup/setup_test.go` or a new file): output with no hook is
     unchanged; output with a hook contains the predicate call exactly once per function (or once
     per arm, if you filter per arm) with the documented argument order; an invalid function name
     is rejected; the qualification step leaves the hook name as written.
   - Integration tests against a throwaway Postgres: install a test-only predicate (for example one
     that rejects rows owned by a marked party unless a given session id is supplied) and assert
     that each of the five SELECTs is filtered, that rows the predicate accepts are unchanged, and
     that the missing-authentication case behaves as documented.
   - **Conformance test.** Extend the `api/internal/authztest` stand-in single-row authorizer
     (`EntitySemantic.Authorize`) so it can apply the same module predicate, and extend the parity
     suite (`api/authz/setup/grant_table_symmetry_integration_test.go`) so list and single-row
     answers agree with the hook configured, across all arms. If a reusable conformance helper that
     modules can call against their own predicate is cheap, export it (for example in a test-support
     package) and document it; otherwise say why not.
8. **Docs.** Update the `GrantTableGenerator` and `setup` package doc comments, `AGENTS.md`'s
   `authz/setup` row, and `docs/architecture/type-level-authorization.md` (or the architecture doc
   that describes the access functions) with the hook contract: what the module supplies, the
   argument list, fail-closed semantics, and the parity obligation (a module that adds an
   implementation-level gate to single-row `Authorize` must supply the same predicate on the list
   side). Do not update the `Authorizer` contract text in `api/authz/authz.go`; task 006 does that.
9. **Downstream.** `api/authz/setup` is used by mod-users, mod-authz, mod-workflows, mod-tasks,
   mod-repos, app-mfmanager (and outside this plan mod-tags, app-mfgit, app-mftodo), and every
   module's list queries call the generated functions. This task must not break their builds or
   change their behaviour when they do not configure the hook. Additions only; no exported name
   or signature may change incompatibly. Adopting the hook in mod-users is mod-users' work and is
   out of scope here: describe in the report what mod-users must do to adopt it.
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
    `followups.yaml` and never remove a followup. In the report, state whether `Ddx9`'s mod-core
    part is resolved; `Ddx9` lives in mod-users' store, so the manager decides whether it stays
    open for mod-users' adoption.

## Validation

1. With no hook, generated output is byte-identical to the pre-change output (a golden test proves
   it), and all existing setup tests pass unchanged.
2. The new generated-code, integration and conformance tests pass, and each per-arm filter test
   fails if the filter is removed from that arm (check by temporarily removing it, then restore).
3. From the task worktree root: `make build` and `make test` pass; `cd api && make lint` passes;
   `cd model && make verify` passes.
4. The full integration suite passes against a throwaway Postgres (the `AGENTS.md` recipe), and no
   container of yours is left running.
5. **mod-users still builds against the changed mod-core**, without editing mod-users. Record
   `git -C /Users/zane/playground/moduleforge/mod-users/worktrees/plan/identity-model-impl status --porcelain`
   before and after; it must be unchanged.
   - Against this task's change (before merge): mod-users resolves mod-core through a sibling link
     to mod-core's **plan** worktree, which does not contain your unmerged change. Write a scratch
     `go.work` in your scratch directory (never inside mod-users) with a `go` directive no lower
     than mod-users' `api/go.mod`, `use /Users/zane/playground/moduleforge/mod-users/worktrees/plan/identity-model-impl/api`,
     and the unversioned replaces `replace github.com/moduleforge/core-api => <your task worktree>/api`
     and `replace github.com/moduleforge/core-model => <your task worktree>/model` (a `go.work`
     replace overrides the module's own `go.mod` replace). Then, in
     mod-users' `api/` directory, run `GOWORK=<scratch>/go.work go build ./...` and
     `GOWORK=<scratch>/go.work go vet ./...` and `GOWORK=<scratch>/go.work go vet -tags=integration ./...`
     (the vet runs compile the test files too). All must pass, or fail identically before your
     change (run them against an unchanged checkout first to get the baseline).
   - Against the plan state: in the mod-users plan worktree run
     `MODULEFORGE_SIBLINGS_DIR=/Users/zane/playground/.flow/siblings/mod-users make build.api`. It
     must pass (it builds against mod-core's plan worktree; the phase gate repeats it after merge).
   - Repeat the scratch-`go.work` build and vet for app-mfmanager's `api/` module (it embeds the
     generator text), with the same rules.
6. The report states the chosen authentication-input design and why, the app-mfmanager rewriter
   check result, and what mod-users must do to adopt the hook.

## References

- `Ddx9`: mod-users project followup (`project_root` `/Users/zane/playground/moduleforge/mod-users`).
- `api/authz/setup/grant_table.go`, `api/authz/setup/setup.go`, `api/authz/setup/qualify.go`:
  the generator, `GenerateFuncs`, `ApplyFuncs` and the canonical-name qualification.
- `api/internal/authztest/authztest.go`: `EntitySemantic.Authorize`, the single-row stand-in.
- `api/authz/setup/grant_table_symmetry_integration_test.go`: the existing list/single-row parity
  suite.
- mod-users (read-only): `api/internal/authz/authz.go` (`authorizePrelude`, `checkPartyPolicy`)
  and `model/migrations/sql/0100_baseline.sql` (`mod_users.session_meets_party_policy`).
- [Access function generator phase](../phases/access-function-generator.md): why the signature
  was kept unchanged and the app-mfmanager rewriter coupling.

## Status

- **Outcome:** succeeded (2026-10-30).
- **Design:** a decorator, `setup.NewRowFilterGenerator(inner, "schema.function")`, instead of an
  option on `GrantTableGenerator`. It wraps any generator's body as a derived table, joins
  `entities` for `owner_id` and filters once over the deduplicated union, so it also covers arms a
  decorating generator appends (mod-repos' `CompositeAccessFuncGenerator` appends a UNION arm after
  the `GrantTableGenerator` body, and an option inside `GrantTableGenerator` would leave that arm
  unfiltered). `NewGrantTableGenerator()`'s signature is untouched.
- **Authentication inputs:** design (b). `setup.BindAuthInputs(ctx, tx)` writes the
  `AuthContext` session and credential ids as transaction-local settings
  (`moduleforge.authz_session_id`, `moduleforge.authz_credential_id`). A bound context passes 0 for
  an absent id; an unbound query passes NULL, so the predicate can tell the two apart. The predicate
  signature is `(p_actor_entity_id, p_entity_id, p_owner_id, p_session_id, p_credential_id)
  RETURNS BOOLEAN`, and NULL counts as false.
- **Conformance:** `authztest.EntitySemantic.RowFilter` (a single-row prelude gate) and the exported
  test-support helper `authz/setup/paritytest.Compare`, used by the hooked parity test.
- **Validation:** golden test (pre-change output recorded before any code change) passes. Unit,
  integration (throwaway Postgres; full suite) and conformance tests pass. Mutation checks:
  disabling the filter fails all five per-arm subtests and the parity test; disabling the
  single-row gate fails parity; swapping the argument order fails all five arms. `make build`,
  `make test`, `api make lint` and `model make verify` pass. mod-users scratch-`go.work` build and
  both vets pass, and `make build.api` passes against the plan state, with mod-users status
  unchanged. The app-mfmanager scratch build fails identically before and after the change (the
  failures are in sibling packages unrelated to this change).
- **Files:** `api/authz/setup/row_filter.go`, `api/authz/setup/paritytest/paritytest.go`,
  `api/authz/setup/setup.go`, `api/authz/setup/grant_table.go`,
  `api/internal/authztest/authztest.go`, `api/authz/setup/golden_test.go`,
  `api/authz/setup/row_filter_test.go`, `api/authz/setup/row_filter_integration_test.go`,
  `api/authz/setup/testdata/`, `AGENTS.md`, `docs/architecture/type-level-authorization.md`.
