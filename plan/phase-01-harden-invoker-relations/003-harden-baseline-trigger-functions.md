# Harden Baseline Trigger Functions

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task pins `search_path` and schema-qualifies every reference in the six remaining invoker-rights trigger functions in `model/migrations/0001_baseline.sql`. It also makes mod-core's existing `public` precondition explicit, adds tests that prove both shadow vectors are closed, and adds a catalog sweep that keeps the rule from regressing. Use the standard `implement-task` flow.

Depends on task 001 ([managed-mode schema check](./001-managed-mode-schema-check.md)). Read its `## Results` first. If 001 halted, or its gate verdict is not "public precondition confirmed", stop and report without changes.

Background is in [the design note](../notes/invoker-relations-design.md).

## Requirements

1. **Edit `model/migrations/0001_baseline.sql` in place.** Add no new migration file. mod-core is pre-release, and `0002`+ is reserved for post-release changes (AGENTS.md "Database migrations"). Keep every statement in its current position.
2. **Harden these six functions.** For each one, add `LANGUAGE plpgsql` / `SET search_path = public, pg_temp` in the header form the baseline already uses (for example `entities_check_concrete_type` at lines 224-226). Write every relation and function reference as `public.<name>`. All six stay `SECURITY INVOKER`.
   - `legal_entities_check_type` (503-516): `public.entities`, `public.type_is_or_descends_from`
   - `natural_persons_check_type` (540-553): same
   - `corporations_check_type` (580-593): same
   - `service_accounts_check_type` (614-627): same
   - `apps_check_type` (793-806): same
   - `entities_owner_default_self` (651-661): `public.type_is_or_descends_from` (both calls)

   Do not change any condition, error message, SQLSTATE, trigger name or trigger ordering.
3. **Leave these functions as they are**, and name them in the updated comment as deliberately excluded:
   - `core_create_entity`, `core_create_entity_with_owner`, `core_archive_entity` and `core_unarchive_entity` (691-751). They are the managed-mode name-shadowing seam, and a temp shadow only redirects the caller's own write.
   - `set_updated_at`, `entities_immutable_type` and `entities_immutable_owner`, which reference no relation or function.
   - the `accessible_*` stubs, which are replaced at runtime by task 004's path.
4. **Update the search-path comment block** at 371-382 (or move it to a single place both sections can reference). It should state that every invoker-rights function reading `entities` or `types`, or calling `type_is_or_descends_from`, is pinned to `public, pg_temp` and qualified. It should list the exclusions from requirement 3 with their one-line rationale. Rewrite any comment that would otherwise go stale.
5. **Explicit `public` precondition guard.** Immediately after `-- +goose Up` and the header comment, add a `DO` block wrapped in `StatementBegin`/`StatementEnd`. It raises an exception when `current_schema()` is not `public`, with a message that names the actual schema and says mod-core's migrations must run with `public` as the current schema. Add a short comment saying why: the baseline's `public.`-qualified function bodies require it, and app-mfmanager's probe-A ordering is unsupported.
6. **Integration tests.** Add a new file in `api/types/`, for example `invoker_shadow_integration_test.go` with `//go:build integration`. Reuse the package's existing `pool`, `TestMain` and helpers, and the temp-shadow pattern of `TestGuardsResistTempTableShadow` (`api/types/type_entities_integration_test.go:584-750`). `expectErrContaining`'s message may be generalized from "temp types shadow".
   - **Temp `entities` shadow, all five subtype tables.** In a rolled-back transaction, build real fixtures first. Then `CREATE TEMP TABLE entities (...) ON COMMIT DROP` with the columns the triggers read, and populate it with a row that gives a real, wrong-typed entity the target subtype's type id. Assert that the insert is still rejected with the existing "does not descend from" / "is not" message for each case:
     - an `app` entity into `legal_entities`;
     - a corporation's entity into `natural_persons`;
     - a natural person's entity into `corporations`;
     - an `app` entity into `service_accounts`;
     - a `service_account` entity into `apps`.

     Also add one "does not reference a known entity" case: an id that exists only in the temp shadow.
   - **Schema-shadowed function.** Run `CREATE SCHEMA` for a uniquely named schema inside the transaction. Create `<schema>.type_is_or_descends_from(bigint, text)` returning `true`, and `SET LOCAL search_path = <schema>, public`. Assert that a wrong-typed subtype insert is still rejected. Then make the shadow return `false` and assert that a `service_account` entity inserted with NULL `owner_id` still gets `owner_id = id` (`entities_owner_default_self`).
   - **Catalog sweep.** Query `pg_proc` for functions in `public` written in `plpgsql` or `sql` whose `prosrc` matches `\m(entities|types|type_is_or_descends_from)\M` and whose `proconfig` does not contain `search_path=public, pg_temp`. Use the exact stored form; verify it against an already-pinned function. Assert that the result is exactly the four `core_*` wrappers. Exclude `accessible\_%\_ids\_for\_actor` by name, with a comment that task 004's path and its own tests cover them. The test must fail if a future function is added unpinned.
   - **Mutation check.** Before finalizing, confirm that each new test fails against the unhardened function bodies: temporarily revert the baseline edits, recreate the DB, run the tests, and restore. Record that in the report.
7. **Guard check.** Re-run task 001's probe A procedure against the edited baseline. Confirm that it now fails at the guard with the new message, and that probe B/C still succeeds. Record both. Automating this as a test is optional.
8. **Rebuild note.** Record in your report that databases already built from the pre-edit baseline keep the old function bodies until they are dropped and recreated. This matches the baseline header's existing reset requirement.

## Validation

- `grep -nE 'FROM entities|NOT type_is_or_descends_from|\( type_is_or_descends_from|OR type_is_or_descends_from' model/migrations/0001_baseline.sql` returns no hit inside the six functions. Every remaining reference there is `public.`-qualified.
- In a migrated DB, `SELECT proname, proconfig FROM pg_proc WHERE proname IN ('legal_entities_check_type','natural_persons_check_type','corporations_check_type','service_accounts_check_type','apps_check_type','entities_owner_default_self')` shows `{"search_path=public, pg_temp"}` for all six, and `prosecdef = false` for all six.
- `cd model && make verify && make lint` pass. sqlc output is unchanged: `git diff --stat model/db` is empty.
- `cd api && make lint && make test` pass.
- The full integration suite passes on a throwaway container, following AGENTS.md "Integration tests". The new tests are included.
- Mutation check and guard check results are recorded in the report.
- Changed files, excluding `plan/`: `model/migrations/0001_baseline.sql` and the new test file. A small edit to `api/types/type_entities_integration_test.go`, if `expectErrContaining` is generalized, is also allowed. Nothing else changes.

## Metadata

architectural_impact: true

## Assumptions

- Task 001 confirmed that probe A already fails on the unedited baseline, so the guard adds no new restriction.
- `public` is the schema of every mod-core relation in every supported layout (probe B/C).
- Docker is available. If it is not, a local throwaway Postgres 14+ database is acceptable, and the report must say so. Never use `make dev.start`/`dev.restart`/`dev.stop`/`clean.data` or `users-module-postgres`.

## References

- `model/migrations/0001_baseline.sql:102-118,224-260,371-382,495-815`
- `api/types/type_entities_integration_test.go:584-750`, the shadow-test pattern
- `docs/architecture/type-entities.md:50-55`. Do not edit it here; the doc-updates phase covers it.

## Checkpoint hints

- After the six function edits and the comment block
- After the precondition guard
- After the temp-`entities` shadow tests
- After the function-shadow tests and the catalog sweep

## Status

Outcome: succeeded (2026-10-16). Docker `postgres:16` throwaway container used (removed afterwards).

- Edited `model/migrations/0001_baseline.sql` in place: six functions pinned (`LANGUAGE plpgsql` / `SET search_path = public, pg_temp`) and `public.`-qualified; search-path comment block rewritten with the exclusions; `public` precondition `DO` guard added after the header comment.
- Added `api/types/invoker_shadow_integration_test.go` (temp `entities` shadow x5 + unknown-entity case, schema-shadowed function, catalog sweep); generalized `expectErrContaining` message in `api/types/type_entities_integration_test.go`.
- Validation: grep check clean; all six functions show `{"search_path=public, pg_temp"}` and `prosecdef = f`; `model` `make verify`/`make lint` pass, `git diff --stat model/db` empty; `api` `make lint`/`make test` pass; full integration suite passes. Logs in `.flow/validation-logs/`.
- Mutation check: with the unedited baseline, all three new tests fail (every temp-shadow case, both function-shadow assertions, and the sweep listing the six unpinned functions). Restored afterwards.
- Guard check: probe A now fails at the guard with `mod-core migrations must run with public as the current schema, but current_schema() is mod_mfmanager`; probe B/C migrates with `entities`/`types` in `public`.
- Rebuild note: databases built from the pre-edit baseline keep the old function bodies until dropped and recreated (matches the baseline header's reset requirement).
- Sweep excludes `entities_immutable_type`/`entities_immutable_owner` by name: they match the regex only via "entities:" in error text and reference no relation (requirement 3 already excludes them).
