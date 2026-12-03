# Update Architecture Docs

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Review the module's architecture documentation against the new reserved code `rate_limited` (429, optional `Retry-After`) and update only where the architecture docs describe the apiresp contract or the error status vocabulary.

## Requirements

- Planned implementation task docs that surfaced the implications (read as inputs, do not link or name them in durable content): `plan/phase-02-rate-limited-code/001-apiresp-rate-limited.md`.
- Files to review: `docs/architecture/*.md` (notably `display-name-http.md`, which enumerates error codes, and `type-level-authorization.md`'s request-order section), `AGENTS.md` and `README.md` (already edited by phase 2; confirm consistency). There is no `docs/*-spec.md`. `docs/mf-standards/` is a submodule and is out of bounds for edits.
- role_doc: `plugins/flow/roles/architect-backend.md`
- Follow `plugins/flow/task-procedures/update-architecture-docs/SKILL.md`.
- Write durable content into the project docs only; never link or name the plan task docs listed above. Current model only; none of the phrases deviat, exception, previously, used to, no longer, replaces, instead of the old, formerly.

## Validation

- Each file named above was reviewed; any that enumerate the reserved codes or status vocabulary now include `rate_limited` (429) consistently with `AGENTS.md`.
- Banned-phrase grep over added lines is clean; no `plan/` links in durable docs.

## Status

Outcome: succeeded (2026-12-03). Reviewed `docs/architecture/*.md`, `AGENTS.md`, `README.md`. Updated the reserved-code list in `docs/architecture/display-name-http.md` to include `rate_limited`. `type-level-authorization.md` request-order table describes mod-core's own stages (no throttled routes), left unchanged; `AGENTS.md` already consistent; `README.md` does not enumerate codes. Banned-phrase and plan-link greps over added lines are clean.
