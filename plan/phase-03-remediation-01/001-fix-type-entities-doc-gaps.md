# Fix Pinned-Path List Omission And Stranded Paragraph In Type Entities Doc

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Fix plan findings zFQb and xhDE, both in `docs/architecture/type-entities.md`. Finding zFQb is the omission of `entities_enforce_natural_person_self_owner` from the pinned-path rule list. Finding xhDE is the misplaced "A caller may not choose a type's entity" paragraph, which sits under "### The public precondition" instead of at the end of the creation section.

This task targets the plan branch `plan/qualify-invoker-relations` and lands through the ordinary per-task loop (implement, validate, review, merge into the plan branch). It is a documentation-only change: Markdown only, no SQL and no code.

## Requirements

1. In `docs/architecture/type-entities.md`, add `entities_enforce_natural_person_self_owner` to the pinned-path rule list. The function is invoker-rights, calls `public.type_is_or_descends_from`, and is pinned to `search_path = public, pg_temp` in `model/migrations/0001_baseline.sql`. List it alongside or in the same bullet as `entities_owner_default_self`, and note that it calls `public.type_is_or_descends_from`. Change only Markdown; do not edit `model/migrations/0001_baseline.sql`.
2. Move the paragraph beginning "A caller may not choose a type's entity" from under "### The public precondition" to above "### The pinned-path rule" (the end of the creation section). Keep its text unchanged.

## Validation

1. `grep -n entities_enforce_natural_person_self_owner docs/architecture/type-entities.md` shows the function in the rule list.
2. The "A caller may not choose" paragraph appears before the "### The pinned-path rule" heading and not under "### The public precondition".
3. `grep -rnE '\]\((\.\./)*plan/(overview|phase-|notes/)' docs AGENTS.md README.md` returns nothing.
4. Only Markdown files change.

## References

- Finding zFQb, recorded in this plan's `plan/findings.yaml` (pinned-path rule list omission in `docs/architecture/type-entities.md`).
- Finding xhDE, recorded in this plan's `plan/findings.yaml` (misplaced "A caller may not choose a type's entity" paragraph in `docs/architecture/type-entities.md`).

## Status

- Outcome: succeeded (2026-10-16).
- Validation: all four checks passed (function listed in pinned-path rule list; paragraph now precedes "### The pinned-path rule"; no plan links; Markdown-only change).
- Affected: `docs/architecture/type-entities.md`.
