# Invoker Relations Design

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Planning research for followup `C8uH`. It records what the planner found about the exposure, the constraints that shape the fix, and the options considered. The plan's [overview](../overview.md) states the decisions. All line numbers refer to the plan worktree at planning time (2026-10-14).

## The file references in C8uH are stale

C8uH names `model/migrations/0009_legal_entities.sql` through `0015_apps.sql` and `0013_entity_ownership.sql`. Those files no longer exist. On 2026-10-14 the `core-migrations-baseline` plan collapsed the whole pre-release chain into `model/migrations/0001_baseline.sql`. The same functions now live at these places:

| Function | `0001_baseline.sql` lines | Unqualified references |
|---|---|---|
| `legal_entities_check_type` | 503-516 | `entities`, `type_is_or_descends_from` |
| `natural_persons_check_type` | 540-553 | `entities`, `type_is_or_descends_from` |
| `corporations_check_type` | 580-593 | `entities`, `type_is_or_descends_from` |
| `service_accounts_check_type` | 614-627 | `entities`, `type_is_or_descends_from` |
| `entities_owner_default_self` | 651-661 | `type_is_or_descends_from` (twice) |
| `apps_check_type` | 793-806 | `entities`, `type_is_or_descends_from` |

All six are `LANGUAGE plpgsql`, `SECURITY INVOKER` (the default) and have no `SET search_path`. The "0013:67-80" managed-mode comment the user cited is now `0001_baseline.sql:691-715` (the core entity-write seam comment).

The generator side is unchanged. `api/authz/setup/grant_table.go:28-57` (`sharedCTEPrefix`) and `:111-123` (the four-arm body) name `authz_actor_group_members`, `grants`, `authz_target_group_members`, `entities`, `types` and `type_is_or_descends_from` unqualified. `api/authz/setup/setup.go:56-57` wraps each body as `LANGUAGE sql STABLE` with no `SET` clause.

## Two exposure vectors, not one

1. **Temp-table shadowing (relations).** `pg_temp` is searched first for relations when it is not named on `search_path`. A session with `TEMP` privilege can create `pg_temp.entities` and make an unqualified `FROM entities` read forged rows. For the subtype triggers this lets a wrong-typed entity into a subtype table, for example a corporation's entity into `natural_persons`. It needs `TEMP` plus `INSERT` on the subtype table. For the generated access functions a temp `grants` or `entities` table forges row-level authorization for the caller's own list queries.
2. **Earlier-schema shadowing (functions and relations).** `pg_temp` is never searched for functions, so a temp schema cannot shadow `type_is_or_descends_from`. But any schema ahead of `public` on the caller's `search_path` can. app-mfmanager's managed-app contract measured that an app can assume `CREATE` on a pre-`public` `mod_<module>` schema (`app-mfmanager/docs/architecture/managed-app-foundation-access.md`, "Rule 1 covers an assumable pre-public CREATE"). This vector is why `entities_owner_default_self` matters even though it reads no relation.

A fix must close both. Two things do: a pinned `SET search_path = public, pg_temp` with `pg_temp` named last, or literal schema qualification of every reference.

## Established precedent in this repo

The type-scoped-grants remediation rounds (followups `VOrM`, `huL0`) hardened seven type-entity functions in the baseline with **both** `SET search_path = public, pg_temp` and literal `public.` qualification. Examples are `type_is_or_descends_from` at 108-118 and `entities_check_concrete_type` at 224-226. The block comment at 371-382 states the rationale. That work measured the `SET` cost on `type_is_or_descends_from` at about 4-5% per call and kept it. `docs/architecture/type-entities.md:50-55` documents the pinned path. `api/types/type_entities_integration_test.go:584-750` holds the temp-shadow test pattern (`shadowDDL`, `expectErrContaining`).

## Constraint 1: app-mfmanager rewrites the generator's output and fails closed

app-mfmanager does not call `ApplyFuncs`. Under managed mode it calls `setup.GenerateFuncs(setup.NewGrantTableGenerator(), slugs)` and post-processes the text (`app-mfmanager/api/pgownership/accessfuncs.go:288-347`). Its `qualifyIdentifiers` tokenizer rewrites every **bare** `entities`, `grants`, `authz_actor_group_members`, `authz_target_group_members`, `types` and `type_is_or_descends_from` to `"<resolved schema>"."<name>"`. It skips any identifier preceded by `.`. It then **fails provisioning** if any of those names was rewritten zero times. That guard exists to catch "core-api's access-function generator has changed".

Consequences:

- If mod-core emits `public.entities` in `GrantTableGenerator`'s body, app-mfmanager rewrites nothing, its count check fails, and **every managed-app provisioning fails**. It would also hard-code `public`, which that contract explicitly rejects ("never the literal string `public`").
- Managed mode is **already hardened**. MFManager qualifies every canonical reference to its resolved schema, including `types`, which joined its list with the instance arm.
- Only the **standalone** path is exposed: `setup.ApplyFuncs` callers such as `mod-users/api/cmd/server/main.go:323`, `app-mftodo/cmd/server/appsetup/access.go:53` (standalone only), app-mfgit, and the many downstream integration harnesses.
- mod-repos' `CompositeAccessFuncGenerator` (`mod-repos/api/authz/generator.go:112-129,183-200`) appends visibility arms to the delegate's text. Those arms name `entities`, `namespaces`, `repositories` and `type_is_or_descends_from`. Downstream text assertions on `GenerateForResource` output also exist, for example `mod-repos/api/authz/generator_test.go` and mod-core's own `api/authz/setup/setup_test.go`.

So the frozen-body constraint from type-scoped-grants can be relaxed, but **editing the body text is the wrong place for the fix**. Qualifying in `ApplyFuncs`, after `GenerateFuncs` and before execution, hardens every standalone caller. It also leaves `GenerateFuncs` and `GenerateForResource` output byte-identical, so app-mfmanager's contract and every downstream text test still hold. This mirrors MFManager's own resolved-schema approach. `ApplyFuncs` qualifies the canonical names inside a composite's appended arms too. mod-repos' own relations in those arms (`namespaces`, `repositories`) stay mod-repos' concern, and a finding is filed for them.

## Constraint 2: function-level SET defeats inlining of the list functions

`accessible_<slug>_ids_for_actor` is a `STABLE LANGUAGE sql` set-returning function. With no `SET` clause, the planner inlines it into the caller's list query (`JOIN accessible_tag_ids_for_actor(...) acc ON acc.entity_id = t.entity_id`, `mod-tags/model/queries/tags.sql:49`). app-mfmanager's contract recorded a PostgreSQL 16 measurement (section "The eight bodies are schema-qualified at generation time"). With `SET search_path = public`, the call plans as an opaque `Function Scan` and loses index selection and predicate pushdown. The user asked for the cost to be measured in this repo before choosing. Task 002 does that, and task 004 follows a written decision rule.

The trigger functions are plpgsql. They are never inlined and fire per written row, not per listed row. For them the `SET` cost question is already settled by the precedent above, so they get both `SET` and qualification.

## Constraint 3: mod-core already requires its relations in `public`

app-mfmanager's contract measured three migration orderings ("Foundation relations are located, never assumed"). In probe A, `mod_mfmanager` exists before the foundation migrations run, so mod-core's unqualified `CREATE TABLE`s land in `mod_mfmanager`. The contract calls probe A "a reachable state".

The baseline already contains `CREATE FUNCTION type_is_or_descends_from ... LANGUAGE sql ... FROM public.types` at 108-118. With `check_function_bodies` on (the default), a SQL-language body is parse-analyzed at `CREATE` time. Under probe A that statement should fail with `relation "public.types" does not exist`. So since the type-scoped-grants hardening, mod-core de facto supports only the `public` layout (probes B and C; C is the live control plane). This plan's `public` qualification adds no new restriction, but the existing one is implicit and fails obscurely. Task 001 confirms this empirically before anything else depends on it.

Options considered for the migration side:

- **(a) Keep hard-coded `public` and make the precondition explicit.** Add a guard at the top of the baseline that raises a clear error when `current_schema()` is not `public`. It is consistent with the seven already-hardened functions and with `docs/architecture/type-entities.md`, and it is the smallest change. **Chosen**, conditional on task 001's confirmation.
- **(b) Schema-agnostic pinning.** Resolve the schema at migration time and `ALTER FUNCTION ... SET search_path = <resolved>, pg_temp` through dynamic SQL, and drop literal qualification from all 13 functions. It would support probe A, but it reworks the precedent the type-scoped-grants plan just shipped and makes the baseline harder to read. **Rejected** for this plan. It belongs with a deliberate platform decision to support probe A, which is app-mfmanager's call.

## The managed-mode name-shadowing seam is unaffected

`0001_baseline.sql:691-751` defines `core_create_entity`, `core_create_entity_with_owner`, `core_archive_entity` and `core_unarchive_entity`. Managed mode relies on callers' **unqualified calls** to those names resolving to a private-schema `SECURITY DEFINER` body ahead of `public`. None of the six trigger functions calls a `core_*` function, and the generated bodies do not call them either. This plan must not qualify any `core_*` call site or any caller-side function name. The `core_*` wrapper bodies themselves (unqualified `entities`) are **out of scope by design**. A temp `entities` shadow only redirects the caller's own write into its own temp table, bypassing no invariant on the real table. The managed-mode seam comment describes those bodies as deliberately unchanged-resolution.

Other invoker functions with no relation or function references (`set_updated_at`, `entities_immutable_type`, `entities_immutable_owner`) have no exposure. The `accessible_*` deny stubs at 920-960 reference nothing and are replaced at runtime.

## Migration editing rule

AGENTS.md "Database migrations": "The pre-release history is collapsed into `0001_baseline.sql`; post-release migrations append as the next number after the baseline (`0002`...`0099`) ... and an applied migration is never edited after release". The repo has no release tags, and the baseline header records that pre-release databases must be dropped and recreated. The type-scoped-grants remediations also edited applied pre-release migrations in place. So **this plan edits `0001_baseline.sql` in place** and does not add `0002`, which the convention reserves for post-release changes. Databases already built from today's baseline keep the unhardened bodies until they are recreated. Task 003 records that in its report.
