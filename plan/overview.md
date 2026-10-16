# Qualify Invoker Relations

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This is the standalone hardening for followup `C8uH`. Invoker-rights SQL in mod-core resolves `entities`, `types` and `type_is_or_descends_from` by unqualified name with no pinned `search_path`. A session-local temp `entities` table, or a function in a schema ahead of `public`, can then shadow the canonical objects. The plan closes this in one design that covers both the migration-side trigger functions and the runtime-generated `accessible_<slug>_ids_for_actor` bodies. It includes a managed-mode schema check, a measurement of `SET search_path` cost on the hot list-function path, and tests.

Research and option analysis are in [the invoker relations design note](./notes/invoker-relations-design.md).

### What must change

1. **Trigger functions in `model/migrations/0001_baseline.sql`.** `legal_entities_check_type`, `natural_persons_check_type`, `corporations_check_type`, `service_accounts_check_type`, `apps_check_type` and `entities_owner_default_self` each gain `SET search_path = public, pg_temp`. Every relation and function they reference is written as `public.<name>`. This is the same pattern as the seven type-entity functions hardened by type-scoped-grants. The C8uH references to `0009`-`0015` are stale: the chain was collapsed into `0001_baseline.sql` on 2026-10-14.
2. **Explicit `public` precondition.** mod-core already requires its relations in `public`, because the baseline's `public.types` references fail at `CREATE` time when they are not. This applies only if task 001 confirms that. The baseline then gains a guard at its top that fails clearly when `current_schema()` is not `public`.
3. **Generated access functions on the standalone path.** `setup.ApplyFuncs` schema-qualifies the canonical references in the generated DDL before executing it. Those are `entities`, `types`, `grants`, `authz_actor_group_members`, `authz_target_group_members` and `type_is_or_descends_from`. Each is qualified to its resolved schema, looked up from `pg_catalog` with temp and system schemas excluded. The text from `GenerateFuncs` and `GenerateForResource` stays byte-identical. This is the default per task 002's decision rule; if the measurement contradicts it, task 004 applies a function-level `SET` in `ApplyFuncs` instead.
4. **Tests** proving every hardened path resists both a temp-table shadow and an earlier-schema function shadow. A catalog regression sweep keeps future invoker functions from reintroducing unpinned references.

### What must not change

- **`GenerateFuncs` and `GenerateForResource` output.** app-mfmanager rewrites the bare names in that text and fails provisioning if any canonical name stops appearing bare (`app-mfmanager/api/pgownership/accessfuncs.go:288-347`). Downstream text assertions in mod-repos and mod-core also depend on it. The frozen-body constraint from type-scoped-grants is formally relaxed, but this design does not need to use that.
- **The managed-mode function-name seam.** No `core_*` call site and no caller-side function name is qualified. The `core_*` wrapper bodies stay as they are, deliberately (see the design note).
- **Trigger logic and error messages.** Only name resolution changes. Existing error text, SQLSTATEs and trigger ordering are preserved.
- **No sibling repository is edited.** app-mfmanager, mod-repos, mod-users and app-mftodo are read only, for compatibility checks.
- **No new migration file.** mod-core is pre-release, so the baseline is edited in place (AGENTS.md "Database migrations"; `0002`+ is for post-release).

### Success criteria

- All six trigger functions report `proconfig = {search_path=public, pg_temp}` and reference only qualified names.
- New integration tests fail against the pre-change code and pass after it, for temp-`entities` shadows on all five subtype tables and for a schema-shadowed `type_is_or_descends_from` on the subtype triggers and `entities_owner_default_self`.
- After `ApplyFuncs`, a temp `grants` or `entities` shadow cannot change an access function's result set. The installed body names every canonical reference schema-qualified and carries no `SET` clause, unless task 002's rule chose `SET`.
- `GenerateFuncs` output is unchanged, and all existing `api/authz/setup` unit tests pass unmodified.
- Measurement results and the schema-placement finding are recorded, then carried into durable docs by the doc-updates phase.
- `cd model && make verify && make lint`, `cd api && make lint && make test`, and the full integration suite (AGENTS.md "Integration tests") pass.

### Hard constraints

- Integration tests and probes run only on a uniquely named, throwaway `postgres:16` container. Never use `make dev.start`, `dev.restart`, `dev.stop`, `clean.data`, or the shared `users-module-postgres` container. If Docker is unavailable, a local throwaway Postgres 14+ database is acceptable, and the report must say so.
- Each task removes only the container it created.

## Current status

The plan begins at phase 1. Tasks 001 and 002 have no prerequisites and can start immediately, in parallel. No code has changed yet.

## Overview

### Phase 1: Harden invoker-rights relation resolution

1. [Managed-mode schema placement check](./phase-01-harden-invoker-relations/001-managed-mode-schema-check.md) (`sonnet-med`). This task makes no code change. It migrates the baseline under app-mfmanager's three foundation orderings and confirms that mod-core already requires `public`. It also confirms that the `core_*` name-shadowing seam and app-mfmanager's rewriter are untouched by the design. It records the decision inputs for task 003.
2. [Measure search_path cost in list functions](./phase-01-harden-invoker-relations/002-measure-list-search-path-cost.md) (`sonnet-med`). This task makes no code change. It compares plan shape and timing for unqualified, qualified, and `SET`-pinned access-function bodies on a representative list query, and applies the written decision rule for task 004.
3. [Harden baseline trigger functions](./phase-01-harden-invoker-relations/003-harden-baseline-trigger-functions.md) (`sonnet-med`). Depends on 001. It pins and qualifies the six functions, adds the `public` precondition guard, writes the shadow tests, and adds the catalog sweep.
4. [Qualify applied access function bodies](./phase-01-harden-invoker-relations/004-qualify-applied-access-functions.md) (`sonnet-high`). Depends on 002. It adds resolved-schema qualification inside `ApplyFuncs`, with unit and integration tests and downstream compatibility checks.

Parallelism: 001 and 002 run in parallel. Once both are done, 003 and 004 run in parallel: 003 touches `model/migrations/` and `api/types/` tests, and 004 touches `api/authz/setup/`. 003 needs only 001, and 004 needs only 002.

### Phase 2: Documentation updates

1. [Update architecture docs](./phase-02-doc-updates/001-update-architecture-docs.md) (`sonnet-high`). It carries the durable content into `docs/architecture/` and `AGENTS.md`: the pinned-and-qualified rule, the `public` precondition, `ApplyFuncs`' qualification contract, and the measurement result.
