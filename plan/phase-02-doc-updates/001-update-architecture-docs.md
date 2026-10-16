# Update Architecture Docs

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Update mod-core's architecture docs and contributor docs to reflect the invoker-rights hardening planned in this session. That covers four things: pinned and qualified trigger functions, the explicit `public` precondition, `ApplyFuncs`' resolved-schema qualification of generated access functions, and the `search_path` cost measurement that decided it. Follow the `update-architecture-docs` task-procedure at `plugins/flow/task-procedures/update-architecture-docs/SKILL.md`.

## Requirements

- **Task documents that surfaced the implications.** Paths are relative to the plan worktree. Read each completed task document, including its `## Results` section or recorded outcome:
  - `plan/phase-01-harden-invoker-relations/001-managed-mode-schema-check.md`
  - `plan/phase-01-harden-invoker-relations/002-measure-list-search-path-cost.md`
  - `plan/phase-01-harden-invoker-relations/003-harden-baseline-trigger-functions.md`
  - `plan/phase-01-harden-invoker-relations/004-qualify-applied-access-functions.md`
- **Files to review and update where needed:**
  - `docs/architecture/type-entities.md`. Lines 50-55 describe the pinned `public, pg_temp` path for the type-entity functions. Generalize it to the rule now covering every invoker-rights function that reads `entities`/`types` or calls `type_is_or_descends_from`, and list the deliberate exclusions (the `core_*` entity-write seam and functions with no references).
  - `docs/architecture/type-level-authorization.md`. Describe how the generated `accessible_<slug>_ids_for_actor` bodies are hardened. `ApplyFuncs` qualifies canonical references to their resolved schemas on the standalone path. The generator's own text is deliberately unqualified, because app-mfmanager rewrites it in managed mode. Callers that bypass `ApplyFuncs` must qualify for themselves. Record the measurement verdict from task 002 (plan shape and overhead summary) as the durable rationale for qualification over `SET search_path`.
  - `docs/architecture/entity-ownership.md`, if it describes `entities_owner_default_self` resolution.
  - `AGENTS.md`. Update the `model/migrations/` row and the "Database migrations" section with the `public` precondition (migrations must run with `public` as the current schema; the baseline guard enforces it). Update the `authz/setup` package row, if present, with `ApplyFuncs`' qualification behavior.
  - A spec file found by globbing `docs/*-spec.md`, if one exists. None existed at planning time.
- **role_doc:** `plugins/flow/roles/architect-data.md`. The implications are primarily database schema and function resolution.
- **Durable content only.** Write durable content into the project docs named above. Never link to the plan task documents listed in this section; those paths are plain code text here, not Markdown links. Never link to anything under `plan/` except the durable artifacts the linking rule allows.

## Validation

- Every file listed above was reviewed, and the report states for each one whether it changed and why.
- `docs/architecture/type-entities.md` and `docs/architecture/type-level-authorization.md` describe the hardening as implemented, including the task 002 verdict with its numbers summarized.
- `AGENTS.md` states the `public` migration precondition.
- `grep -rnE '\]\((\.\./)*plan/(overview|phase-|notes/)' docs AGENTS.md README.md` returns nothing.
- Only Markdown files change. `git diff --name-only` excluding `plan/` lists only `docs/**` and `AGENTS.md`, plus `README.md` if it was touched.

## Status

Outcome: succeeded (2026-10-16). Validation: link grep returns nothing; changed files outside `plan/` are `AGENTS.md`, `docs/architecture/type-entities.md`, `docs/architecture/type-level-authorization.md`.

- `docs/architecture/type-entities.md`: changed. Added the pinned-path rule (with exclusions) and the `public` precondition.
- `docs/architecture/type-level-authorization.md`: changed. Added "How the access functions are hardened" with the task 002 verdict.
- `docs/architecture/entity-ownership.md`: reviewed, unchanged. It describes the ownership triggers, not the function's search-path resolution.
- `AGENTS.md`: changed. `public` precondition in "Database migrations" and the `model/migrations/` row; no `authz/setup` package row exists, so none was updated.
- `docs/*-spec.md`: none exists.
