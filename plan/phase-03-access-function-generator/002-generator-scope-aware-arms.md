# Generator Scope-Aware Arms

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Rewrite the body `GrantTableGenerator` emits for every `accessible_<slug>_ids_for_actor` function
so it implements the identity ADR's authorization engine on the list side: the scope filter on the
wildcard and entity arms, the new owned-scope arm with exact and `include_subtypes` type matching,
and the per-operation own arm restricted to users' personal profiles. Extend the canonical-name
lists the schema qualifier rewrites. This is mod-core's share of followup `rHzV`. New test coverage
for the semantics is task 003; this task keeps the existing suites green.

Suggested role: `developer-go` with `developer-sql`. No standard skill covers this task.

Dependencies: task 001 (the stand-in `grants` columns and `authz_operations` table must exist for
the generated functions to install in the integration suites). Task 003 depends on this task.

## Requirements

1. **Generator body** (`api/authz/setup/grant_table.go`), per
   [API surface 7.3](../notes/mod-core-api-surface.md#73-authzsetup-access-function-generator). Every
   arm stays scoped by `type_is_or_descends_from(e.fundamental_type_id, '<slug>')`:
   1. wildcard: `WildcardAdmin` matches only grants with `target_id IS NULL AND scope = 'entity'`;
   2. entity and instance (type-entity) arms: `GrantedTarget` considers only `scope = 'entity'`
      grants ([decision D7](../notes/decisions-and-resolutions.md#planning-decisions)), so an
      owned-scope grant on a party never confers authority over the party's own record; the
      instance arm's "never a type entity" exclusion is unchanged;
   3. owned-scope arm (new): a grant held by the actor chain for an operation in `p_op_ids` with
      `scope = 'owned'` and `target_id = e.owner_id`, where `target_type_id IS NULL`, or
      `e.fundamental_type_id = target_type_id`, or `include_subtypes` is true and the row's type
      descends from `target_type_id`;
   4. own arm (changed): `e.owner_id = profile_own_subject(p_actor_entity_id)` and
      `EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY(p_op_ids) AND o.ownership_confers)`.
      The old `e.owner_id = p_actor_entity_id` predicate is removed.
   Owned-scope grants do not walk target groups (the owner is the `target_id` itself); actor-group
   membership does apply, through `ActorChain`.
2. **Signature unchanged.** `accessible_<slug>_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])`
   keeps its name, parameters and return type; the own subject is computed inside
   ([decision D5](../notes/decisions-and-resolutions.md#planning-decisions)). The emitted text stays
   unqualified so `ApplyFuncs` and app-mfmanager's managed-mode rewriter can qualify it.
3. **Subtype test without new SQL functions.** `type_is_or_descends_from` takes a slug, not a type
   id. Express the `include_subtypes` match using canonical relations already in the list (for
   example resolving the grant's type slug from `types`), so that the canonical-name set grows only
   by what the API surface fixes. If a new SQL helper turns out to be unavoidable, stop and report
   it rather than adding it: it would be a baseline change (phase 2) and a new canonical name that
   app-mfmanager must track.
4. **Canonical lists** (`api/authz/setup/qualify.go`): `canonicalRelations` gains
   `authz_operations`; the single `canonicalFunction` constant becomes a list containing
   `type_is_or_descends_from` and `profile_own_subject`, and `qualifyGenerated` /
   `bareCanonicalCounts` resolve and qualify every listed function. Update the COUPLING comment to
   name both additions and app-mfmanager's `api/pgownership/accessfuncs.go`, which must change in
   lockstep.
5. **Docs in code.** Rewrite the `sharedCTEPrefix` and `GrantTableGenerator` doc comments for the
   four arms, the scope filter, the owned-scope match rules, the own arm (users' personal profiles
   only, via `profile_own_subject`; never `impersonate`, relying on the mod-authz invariant that an
   operation implying a non-conferring operation is non-conferring), and replace the stale
   "corporation / authz-group have no self-access" invariant text. Update `api/authz/setup/setup.go`
   package documentation where it describes the generated body.
6. **`created_by_profile_id` is never read** by the generated SQL (overview hard constraint).
7. **Existing tests stay green.** Update the SQL-text unit tests in `setup_test.go` and
   `qualify_test.go` (including `TestGenerateFuncs_CanonicalNamesAppearBare` and
   `TestGrantTableGenerator_NoDownstreamTableRefs`) for the new body and canonical names, and adjust
   any existing integration assertion in `grant_table_integration_test.go`,
   `grant_table_symmetry_integration_test.go` or `qualify_integration_test.go` whose expectation the
   new own arm legitimately changes. Do not add the new semantic coverage listed in task 003 beyond
   what is needed to keep the suites green.
8. **`AGENTS.md`** (decision D16): at planning time `AGENTS.md` has no `authz/setup` row and does
   not describe the generated body. If the code-organization table or conventions describe the
   access-function arms or the canonical-name coupling by the time this task runs, bring that text
   current; otherwise make no `AGENTS.md` change. `docs/architecture/type-level-authorization.md`
   is owned by the doc-updates phase, not this task.
9. If any binding name from the API surface must change, record it in the structured report and
   flag it: other projects plan against these names.

## Validation

- `make build`, `make test`, `cd api && make lint`, and `cd model && make verify` pass from the repo
  root.
- The integration suites pass under the throwaway-Postgres recipe in `AGENTS.md` ("Integration
  tests (throwaway Postgres)").
- `grep -n "owner_id = p_actor_entity_id" api/authz/setup/grant_table.go` returns nothing.
- `grep -n "created_by_profile_id" api/authz/setup/*.go` returns nothing outside comments.
- `grep -n "profile_own_subject\|authz_operations" api/authz/setup/qualify.go` shows both in the
  canonical lists.
- Manual check: `GenerateFuncs` output for one slug (for example via a unit test's golden text)
  contains the four arms, each with the `type_is_or_descends_from` scope, and `scope = 'entity'`
  appears on both the `WildcardAdmin` and `GrantedTarget` CTEs.

## Metadata

architectural_impact: true

## Assumptions

- Task 001 is merged: the stand-in `grants` has `scope`, `target_type_id`, `include_subtypes`, and a
  stand-in `authz_operations` with `ownership_confers` exists after `authztest.SetupSchema`.
- Phase 2 is merged: `profile_own_subject(BIGINT)` exists in the baseline, and the access-function
  stubs (including `organization` and `profile`) are in place.
- No mod-authz build is involved; the integration suites use the stand-in tables only.

## References

- [API surface 7.3](../notes/mod-core-api-surface.md#73-authzsetup-access-function-generator) — the binding arm definitions and mod-authz column names.
- [Decisions D5, D6, D7](../notes/decisions-and-resolutions.md#planning-decisions) — why the signature stays, the conferring test, the scope filter.
- [Phase summary](../phases/access-function-generator.md) — goals and outputs of this phase.
- `api/authz/setup/grant_table.go`, `qualify.go`, `setup.go` — the files this task changes.
- `app-mfmanager/api/pgownership/accessfuncs.go` (sibling project, read-only) — the managed-mode rewriter coupled to the canonical lists.

## Checkpoint hints

- After the generator body and its doc comments.
- After the canonical-list change in `qualify.go` and its unit tests.
- After existing integration tests and `AGENTS.md` are green and current.

## Status

- Outcome: succeeded (2026-10-21).
- Validation: `make build`, `make test`, `cd api && make lint`, `cd model && make verify` pass; the
  full integration run under the throwaway-Postgres recipe passes (all 16 packages `ok`). The
  `owner_id = p_actor_entity_id` grep on `grant_table.go` is empty; `created_by_profile_id` appears in
  `api/authz/setup` only in a doc comment and as a banned-substring literal in the new
  `TestGrantTableGenerator_ScopeAwareArms` negative assertion; both canonical additions are listed
  in `qualify.go`. The manual check is captured by `TestGrantTableGenerator_ScopeAwareArms` (golden
  substrings for all four arms over `GenerateFuncs` output; `g.scope = 'entity'` exactly twice).
- Files: `api/authz/setup/grant_table.go`, `qualify.go`, `setup.go`, `export_test.go`,
  `setup_test.go`, `qualify_test.go`, `qualify_integration_test.go`,
  `grant_table_integration_test.go`, `grant_table_symmetry_integration_test.go`.
- No binding API-surface name changed. No new SQL helper: the `include_subtypes` match resolves the
  grant type's slug from `types` and reuses `type_is_or_descends_from`.
- Integration harness: `setupLocalAuthzSchema` now delegates to `authztest.SetupSchema` (it had its
  own stand-in without the task-001 columns, so `ApplyFuncs` failed to resolve `authz_operations`);
  `testOpID` is `authztest.OpCreate` (conferring). Own-arm assertions now use a user's personal
  profile as the actor; expectations that relied on a self-owned natural person seeing its own row
  were changed to the new semantics. The symmetry suite's ported single-row reference was adapted to
  the scope-entity grant filter and the new own arm (documented in its comment).
- `AGENTS.md`: no change; it does not describe the access-function arms or the canonical-name coupling.
