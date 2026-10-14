# Managed-Mode Schema Check

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task checks the managed-mode schema premise empirically before task 003 hard-codes `public` into six more functions. It makes **no code or doc changes**. Its output is a `## Results` section appended to this task document, which task 003 and the doc-updates phase read.

Background, including the probe orderings and why the current baseline is expected to fail under probe A, is in [the design note](../notes/invoker-relations-design.md#constraint-3-mod-core-already-requires-its-relations-in-public).

No standard skill covers this work. Follow the procedure below.

## Requirements

1. **Schema placement probes.** On a uniquely named throwaway `postgres:16` container, apply mod-core's current migrations with goose (`model/migrations/`, tracking table `goose_db_version_core`). Use a fresh database for each probe, and connect with the DSN option `options=-c search_path=mod_mfmanager,public`. This mirrors app-mfmanager's admin DSN (`app-mfmanager/docs/architecture/managed-app-foundation-access.md`, "Foundation relations are located, never assumed").
   - **Probe A:** run `CREATE SCHEMA mod_mfmanager` first, then migrate.
   - **Probe B/C:** migrate with no `mod_mfmanager` schema. mod-core is the first foundation module in both of app-mfmanager's B and C orderings, so one probe covers both for mod-core.
   - For each probe, record: whether the migration succeeds; if it fails, the failing statement and the error text; and on success, `SELECT relnamespace::regnamespace FROM pg_class WHERE relname IN ('entities','types')`.
2. **Decision gate.** The expected result is that probe A **fails** at the `CREATE FUNCTION type_is_or_descends_from` statement (or another existing `public.`-qualified SQL-language body) with `relation "public.types" does not exist`, and probe B/C succeeds with both relations in `public`.
   - If the results match, record **"public precondition confirmed"**. Task 003 then adds the explicit guard.
   - If probe A **succeeds**, or fails for an unrelated reason, **halt and report**. Do not proceed, and do not edit anything. The plan's choice of hard-coded `public` would then add a new restriction, and the manager must take that decision to the user.
3. **Function-name seam check (static).** Confirm, with grep evidence in the Results:
   - None of the six target functions (`legal_entities_check_type`, `natural_persons_check_type`, `corporations_check_type`, `service_accounts_check_type`, `apps_check_type`, `entities_owner_default_self` in `model/migrations/0001_baseline.sql`) calls a `core_*` function.
   - `api/authz/setup/grant_table.go` and `setup.go` emit no `core_*` reference.
   - The `core_*` wrappers (`0001_baseline.sql:691-751`) are called unqualified by their Go callers (`model/queries/`, `api/`). The planned changes do not touch those call sites.
4. **Rewriter contract check (static).** Read `app-mfmanager/api/pgownership/accessfuncs.go:64-101,168-347` and confirm in the Results:
   - its canonical list is exactly `entities`, `grants`, `authz_actor_group_members`, `authz_target_group_members`, `types`, `type_is_or_descends_from`;
   - it skips identifiers preceded by `.`;
   - it fails provisioning when any canonical name is rewritten zero times.

   Quote the relevant lines as data. This confirms that task 004 must leave `GenerateFuncs` output unqualified.
5. Remove only your own container.

## Validation

- `## Results` exists in this task document and contains the probe A and probe B/C outcomes with error text or `pg_class` output, the decision-gate verdict, and the seam and rewriter evidence.
- `git diff --name-only` excluding `plan/` is empty: this task changes no code or project doc.
- `docker ps -a` shows no container left behind by this task.

## Assumptions

- `goose` is on `PATH` (AGENTS.md prerequisites). Docker is available. If it is not, a throwaway database on a local Postgres 14+ is acceptable, using `CREATE DATABASE` and `DROP DATABASE`. Say so in the Results.
- Never run `make dev.start`, `dev.restart`, `dev.stop`, `clean.data`, or touch `users-module-postgres`.

## References

- `AGENTS.md` "Integration tests (throwaway Postgres)" for the container recipe.
- `model/migrations/0001_baseline.sql:102-118,371-382,691-751`.
- `app-mfmanager/docs/architecture/managed-app-foundation-access.md`: sections "Foundation relations are located, never assumed" and "The eight bodies are schema-qualified at generation time".

## Results

Status: succeeded, 2026-10-14. Docker was available (throwaway `postgres:16`, container removed afterwards; `docker ps -a` shows no `mod-core-probe-*` container). Goose ran with `-table goose_db_version_core` against `model/migrations/` (only `0001_baseline.sql`) and DSN `...?sslmode=disable&options=-c search_path=mod_mfmanager,public`. One fresh database per probe. Full output: `.flow/validation-logs/01-probes.log`.

### Probe A (`CREATE SCHEMA mod_mfmanager` first, then migrate)

Migration FAILED (goose exit 1) at the `CREATE OR REPLACE FUNCTION type_is_or_descends_from(...)` statement (its body reads `FROM public.types`):

```
ERROR 0001_baseline.sql: failed to run SQL migration: ... CREATE OR REPLACE FUNCTION type_is_or_descends_from(p_type_id BIGINT, p_target_slug TEXT) ... SELECT id, slug, parent_id FROM public.types WHERE id = p_type_id ...: ERROR: relation "public.types" does not exist (SQLSTATE 42P01)
```

`pg_class` for `entities`,`types`: 0 rows. Only `goose_db_version_core` existed, in `mod_mfmanager` (the tracking table follows the first search_path schema when it exists).

### Probe B/C (no `mod_mfmanager` schema, then migrate)

Migration SUCCEEDED (`OK 0001_baseline.sql`, migrated to version 1).

```
 relname  | relnamespace
 entities | public
 types    | public
```

`goose_db_version_core` landed in `public`.

### Decision gate

Results match the expected outcome: **public precondition confirmed**. Task 003 proceeds to add the explicit guard.

### Function-name seam check (static)

- None of the six target functions calls a `core_*` function. Bodies in `model/migrations/0001_baseline.sql` (`legal_entities_check_type` 503-520, `natural_persons_check_type` 540-557, `corporations_check_type` 580-597, `service_accounts_check_type` 614-631, `entities_owner_default_self` 651-669, `apps_check_type` 793-810) were grepped case-insensitively for `core_`: no matches. The only `core_` hits in the file are comments (322, 702, 707, 971) and the four wrapper definitions (718, 727, 736, 745).
- `grep -c core_ api/authz/setup/grant_table.go api/authz/setup/setup.go` returns 0 for both files.
- The wrappers (`core_create_entity`, `core_create_entity_with_owner`, `core_archive_entity`, `core_unarchive_entity`) are called unqualified by their only non-test Go caller, the sqlc output `model/db/entities.sql.go` (lines 17, 27, 47, 141; source `model/queries/entities.sql`); integration tests in `api/types/` also call them unqualified. The planned changes do not touch these call sites.

### Rewriter contract check (static)

Source: `app-mfmanager/api/pgownership/accessfuncs.go`.

- Canonical list (lines 83-89) is five relations plus one function, six names in all, exactly the expected set:
  ```
  var accessFuncCanonicalRelations = []string{ "entities", "grants", "authz_actor_group_members", "authz_target_group_members", "types", }
  const accessFuncCanonicalFunction = "type_is_or_descends_from"
  ```
  The function is kept in a separate constant because it resolves via `pg_proc` rather than `pg_class`.
- Skips identifiers preceded by `.` (doc comment, line ~179: "any identifier immediately preceded by `.`, so a column or alias reference ... can never be mistaken for a relation"), implemented as `if schema, ok := schemaFor[name]; ok && prevSignificant != '.' {`.
- Fails provisioning when a canonical name is rewritten zero times:
  ```
  for name := range canonical {
      if counts[name] == 0 {
          return "", fmt.Errorf("pgownership: generate access functions: the generator's emitted text no longer names canonical reference %q ...", name)
  ```
  A second pass also errors if any bare occurrence remains after rewriting.

Consequence: task 004 must leave `GenerateFuncs` output unqualified. A pre-qualified name would be skipped (double-quoted or dot-preceded) and counted zero times, which would fail provisioning.

### Validation

- `git diff --name-only` excluding `plan/`: empty (this task only edits this task document).

## Status

Outcome: succeeded (2026-10-14). Validation: `## Results` present with probe, gate, seam, and rewriter evidence; no non-plan files changed; no container left behind. No source files changed.
