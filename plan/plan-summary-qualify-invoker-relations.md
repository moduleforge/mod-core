# Plan Summary: qualify-invoker-relations

## What was planned and why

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

### Phase 1: Harden invoker-rights relation resolution

1. [Managed-mode schema placement check](./phase-01-harden-invoker-relations/001-managed-mode-schema-check.md) (`sonnet-med`). This task makes no code change. It migrates the baseline under app-mfmanager's three foundation orderings and confirms that mod-core already requires `public`. It also confirms that the `core_*` name-shadowing seam and app-mfmanager's rewriter are untouched by the design. It records the decision inputs for task 003.
2. [Measure search_path cost in list functions](./phase-01-harden-invoker-relations/002-measure-list-search-path-cost.md) (`sonnet-med`). This task makes no code change. It compares plan shape and timing for unqualified, qualified, and `SET`-pinned access-function bodies on a representative list query, and applies the written decision rule for task 004.
3. [Harden baseline trigger functions](./phase-01-harden-invoker-relations/003-harden-baseline-trigger-functions.md) (`sonnet-med`). Depends on 001. It pins and qualifies the six functions, adds the `public` precondition guard, writes the shadow tests, and adds the catalog sweep.
4. [Qualify applied access function bodies](./phase-01-harden-invoker-relations/004-qualify-applied-access-functions.md) (`sonnet-high`). Depends on 002. It adds resolved-schema qualification inside `ApplyFuncs`, with unit and integration tests and downstream compatibility checks.

Parallelism: 001 and 002 run in parallel. Once both are done, 003 and 004 run in parallel: 003 touches `model/migrations/` and `api/types/` tests, and 004 touches `api/authz/setup/`. 003 needs only 001, and 004 needs only 002.

### Phase 2: Documentation updates

1. [Update architecture docs](./phase-02-doc-updates/001-update-architecture-docs.md) (`sonnet-high`). It carries the durable content into `docs/architecture/` and `AGENTS.md`: the pinned-and-qualified rule, the `public` precondition, `ApplyFuncs`' qualification contract, and the measurement result.

## What shipped

### Phase 01 — Harden Invoker-Rights Relation Resolution

1. **Managed-Mode Schema Placement Check** (`001-managed-mode-schema-check.md`, tier `sonnet-med`) — Probe A (mod_mfmanager schema first) fails at CREATE FUNCTION type_is_or_descends_from with relation public.types does not exist. Probe B/C succeeds with entities and types in public, so the public precondition is confirmed. Task 004 must leave GenerateFuncs output unqualified.
   Commit `49a5f41`, merged at `39b659ecd17e2079ed919741ea5d9745d442268b`.

2. **Measure Search Path Cost In List Functions** (`002-measure-list-search-path-cost.md`, tier `sonnet-med`) — Measured U, Q and S of accessible_natural_person_ids_for_actor on PostgreSQL 16.15 at 10k and 100k. U and Q inline with identical plans; pooled Q overhead at most +4.0%. S forces Function Scan, up to about 1000x slower on point lookup. Verdict Q; literal 5% halt rule ambiguous on single-cell noise.
   Commit `be1b65e`, merged at `1702dccb87ebc8e7aa30f51bd6bef377aa649607`.

3. **Harden Baseline Trigger Functions** (`003-harden-baseline-trigger-functions.md`, tier `sonnet-med`) — Baseline trigger functions (six) set to LANGUAGE plpgsql, SET search_path = public, pg_temp, SECURITY INVOKER; all relation and function references public.-qualified; public precondition DO block added. Integration tests for temp-shadow and schema-shadowed function added; mutation check and guard probes passed.
   Commit `78f8c19`, merged at `01f2b319e417d9765ad51955e71c6f7f218c6862`.

4. **Qualify Applied Access Function Bodies** (`004-qualify-applied-access-functions.md`, tier `sonnet-high`) — GenerateFuncs-output canonical names qualified at ApplyFuncs via qualify.go (schema resolved from pg_class/pg_proc, public preferred, fail on absent/ambiguous); no SET clause added; grant_table.go comment-only. Unit and full integration suites pass; mutation check (bypassing qualification) fails the new shadow-resistance tests. Owner verdict Q applied.
   Commit `16e047d`, merged at `ec87aa591b903797c77a26bbb6cf0cd59d7021af`.

### Phase 02 — Documentation Updates

1. **Update Architecture Docs** (`001-update-architecture-docs.md`, tier `sonnet-high`) — Documented the invoker-rights hardening in two architecture docs and AGENTS.md: the pinned-path rule with its exclusions, the public migration precondition, ApplyFuncs qualification, and the measured rationale for qualification over SET search_path.
   Commit `04043e6`, merged at `d53c1da5660976728f0c587625d020f4bc1ade78`.

### Phase 03 — Remediation Round 1

1. **Fix Pinned-Path List Omission And Stranded Paragraph In Type Entities Doc** (`001-fix-type-entities-doc-gaps.md`, tier `sonnet-low`) — Added entities_enforce_natural_person_self_owner to pinned-path rule list and moved stranded paragraph to end of creation section. Documentation only.
   Commit `887497a`, merged at `7b3c50a`.

## Key decisions

_No `## Why this shape` section is recorded in `plan/overview.md`, so this plan's cross-task rationale was never written down. Per-task outcomes are under "What shipped" above._

## Findings

- **`KN24`** — **mod-repos visibility arms name relations bare** — promoted — ref: `KN24` — 2026-10-14

- **`95ud`** — **Trigger SET search_path per-row cost** — promoted — ref: `95ud` — 2026-10-16

- **`Lvxt`** — **Dangling doc links to docs/mf-standards** — promoted — ref: `Lvxt` — 2026-10-16

- **`TqH7`** — **core_create_entity, core_create_entity_with_…** — promoted — ref: `TqH7` — 2026-10-16

- **`b1R3`** — **Dangling docs/mf-standards links** — promoted — ref: `b1R3` — 2026-10-16

- **`zFQb`** — **The "pinned-path rule" bullet list of covere…** — dismissed — 2026-10-16 — reason: Already fixed: docs/architecture/type-entities.md:74 now lists entities_owner_default_self and
  entities_enforce_natural_person_self_owner together in the pinned-path rule (phase 3 task 001, merged).

- **`xhDE`** — **The paragraph "A caller may not choose a typ…** — dismissed — 2026-10-16 — reason: Already fixed: the 'A caller may not choose a type's entity' paragraph is now at
  docs/architecture/type-entities.md:57, before the '### The pinned-path rule' heading at line 60
  (phase 3 task 001, merged).

- **`ltc9`** — **Dangling forward link: target ./docs/mf-stan…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`eUgb`** — **Dangling forward link: target ./docs/mf-stan…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`J0yt`** — **Dangling forward link: target ./docs/mf-stan…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`fKKj`** — **Dangling forward link: target ../docs/mf-sta…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`oydg`** — **Dangling forward link: target ../mf-standard…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`xgJu`** — **Dangling forward link: target ../mf-standard…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`WshH`** — **Dangling forward link: target ../mf-standard…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`aRW4`** — **Dangling forward link: target ../mf-standard…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`SIrH`** — **Dangling forward link: target ./.claude/sett…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`5N0Z`** — **Dangling forward link: target ./docs/mf-stan…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`HOQj`** — **Dangling forward link: target ./docs/mf-stan…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`jFAQ`** — **Dangling forward link: target ./docs/mf-stan…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`I3w2`** — **Dangling forward link: target ./docs/mf-stan…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`l3KP`** — **Dangling forward link: target ./docs/mf-stan…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`KbtV`** — **Dangling forward link: target ./docs/mf-stan…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`GCp3`** — **Dangling forward link: target ./docs/mf-stan…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`Kblu`** — **Dangling forward link: target ../docs/mf-sta…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`W0sJ`** — **Dangling forward link: target ../docs/mf-sta…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`cD7U`** — **Dangling forward link: target ../../docs/mf-…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`hOyG`** — **Dangling forward link: target ../../docs/mf-…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

- **`nc1R`** — **Dangling forward link: target ../../docs/mf-…** — dismissed — 2026-10-16 — reason: Not actionable within this plan: the link-bearing file is untouched by this plan's diff (git diff against
  the merge base), and the target is pre-existing. docs/mf-standards is a git submodule (.gitmodules) that is
  uninitialised (empty) in this worktree, and .claude/settings.local.json is a local untracked file, so the
  scan false-positives in this checkout. No change to this plan's scope could resolve it.

## Remediation

- Rounds used: 1 across all gates (resolved max_rounds: 4 per gate).
- Remediation tasks added: 1 (resolved max_tasks_per_remediation_round per round: 25).
- Remediation phases:
  - `remediation-01` — 1 task(s)
- Security review required: no.

## Final Task State

# TODO

## Purpose and scope

Tracking document for the active plan.

## Tasks

### Phase 01 — Harden Invoker-Rights Relation Resolution

- [x] [001-managed-mode-schema-check.md](./phase-01-harden-invoker-relations/001-managed-mode-schema-check.md) — tier `sonnet-med` · branch `plan/qualify-invoker-relations-01-001` · commit `49a5f41` · merge `39b659ecd17e2079ed919741ea5d9745d442268b`
- [x] [002-measure-list-search-path-cost.md](./phase-01-harden-invoker-relations/002-measure-list-search-path-cost.md) — tier `sonnet-med` · branch `plan/qualify-invoker-relations-01-002` · commit `be1b65e` · merge `1702dccb87ebc8e7aa30f51bd6bef377aa649607`
- [x] [003-harden-baseline-trigger-functions.md](./phase-01-harden-invoker-relations/003-harden-baseline-trigger-functions.md) — tier `sonnet-med` · branch `plan/qualify-invoker-relations-01-003` · commit `78f8c19` · merge `01f2b319e417d9765ad51955e71c6f7f218c6862`
- [x] [004-qualify-applied-access-functions.md](./phase-01-harden-invoker-relations/004-qualify-applied-access-functions.md) — tier `sonnet-high` · branch `plan/qualify-invoker-relations-01-004` · commit `16e047d` · merge `ec87aa591b903797c77a26bbb6cf0cd59d7021af`

### Phase 02 — Documentation Updates

- [x] [001-update-architecture-docs.md](./phase-02-doc-updates/001-update-architecture-docs.md) — tier `sonnet-high` · branch `plan/qualify-invoker-relations-02-001` · commit `04043e6` · merge `d53c1da5660976728f0c587625d020f4bc1ade78`

### Phase 03 — Remediation Round 1

- [x] [001-fix-type-entities-doc-gaps.md](./phase-03-remediation-01/001-fix-type-entities-doc-gaps.md) — tier `sonnet-low` · branch `plan/qualify-invoker-relations-03-001` · commit `887497a` · merge `7b3c50a`
