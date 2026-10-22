# Review Repository Docs

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Review mod-core's repository-level docs against the code the three previous mod-core phases
merged, and complete any row, convention or description that is still stale. Per decision D16 the
code tasks updated the rows describing their own code; this task is the review backstop, so most
files should need small edits or none. No standard skill covers it; follow the requirements below.

Scope: `AGENTS.md`, `README.md`, `model/README.md`, `gui/README.md`, `next-steps.md`, and the
descriptions in `api/openapi.fragment.yaml`. The architecture documents under `docs/architecture/`
belong to the parallel task `001-update-architecture-docs`; do not edit them here.

Suggested role: `plugins/flow/roles/tech-writer.md`.

## Requirements

1. **`AGENTS.md`.**
   - Replace the MF002 convention bullet ("A `natural_person` is only ever owned by itself...")
     with the owner-domain convention: the owner is NULL or a `user`/`legal_entity` descendant;
     service accounts need a non-NULL owner other than themselves; violations raise `MF003`
     (`types.IsOwnerDomainError`); create entities with `service.CreateEntity` after authorizing
     with `authz.AuthorizeTypeIn` on the resolved owner; `created_by_profile_id` is immutable and
     never an authority input. If a code task already replaced it, confirm the wording matches.
   - Check every package and directory row touched by the plan: `opctx/` (`AuthContext`,
     `ProfileID`, `WithSystemActor`; sudo accessors gone), `authz/` (`AuthorizeTypeIn`,
     anonymous-aware `RequireAuthenticated`), `authz/setup/` (owned-scope and own arms,
     `profile_own_subject` in the canonical function list), `types/` (`MF003`/`MF004`/`MF005`
     helpers; MF002 helpers deleted), `entity/`, `service/` (`EntityView`, `CreateEntity`,
     organization, service-account and system-actor services), `httpapi/` (organization routes,
     service-account `owner_uuid`/`app_uuid`/`profile_uuid`, `apps.invite_only`), `model/`
     (the `0001_baseline.sql` description: organizations, principals, system actors, profiles,
     platform settings, profile policy confirmations, the new triggers and functions), and the GUI
     row (`OrganizationForm`, `AccountEditor`, per-tab token storage).
   - Add a **SQLSTATE allocation** convention (decision D27). mod-core owns `MF001` to `MF005`, and
     `MF002` is retired and never reused. Every other module mints codes only from its own
     migration-number range, and the codes in use are:

     | Module | Codes |
     |---|---|
     | mod-users | `MF101` to `MF103` |
     | mod-audit | `MF401` |
     | mod-authz | `MF501` to `MF503` |
     | mod-tasks | `MF601` |
     | mod-billing | `MF901` |

     A module whose migration range overlaps mod-core's mints no `MF` code and uses standard codes:
     mod-repos raises `23514` (`check_violation`) for its container-owner triggers. No module may
     raise a code in mod-core's `MF0xx` range. This phase usually runs before the siblings'
     code merges, so take the codes from the siblings' binding plan notes (the decisions listed in
     References) and write them as allocations. Phase 5 task `002-cross-project-coordinating-scan`
     checks them against the merged migrations.
2. **`README.md`** — the entity list (`organization` not `corporation`; principals, service
   accounts, system actors, profiles) and any wire changes it describes.
3. **`model/README.md`** — tables, triggers, functions and SQLSTATE codes it lists. If it lists
   SQLSTATE codes, point to the `AGENTS.md` allocation convention rather than duplicating the
   cross-module table.
4. **`gui/README.md`** — component names (`OrganizationForm`, `AccountEditor`/`AccountData`
   without `is_admin`) and the api-client's per-tab token storage with `credentials: 'omit'`
   (Bearer only, no authentication cookie).
5. **`next-steps.md`** — drop items the plan resolved (for example, corporation or EIN items, the
   natural-person ownership rule, sudo-related gaps) and keep the rest unchanged.
6. **`api/openapi.fragment.yaml`** — descriptions (not schemas, which the code tasks changed) for
   organizations, service accounts and apps read correctly; no `corporation`, `ein` or sudo wording
   remains in descriptions.
7. Write durable content only; never link to `plan/` from any of these files. Where a file links to
   `docs/architecture/entity-ownership.md` or other architecture docs, keep the link (the parallel
   task keeps those files at the same paths).
8. Anything stale that falls outside these six files is not edited here; report it in the
   structured report for the manager. In particular, do not edit the `docs/mf-standards` submodule
   or bump its pin (decision D28). It is the separate docs-mf-standards repository, whose
   identity-model updates are tracked by its followups `UFNq` (authorization design, entity
   typing, schema ownership, managed-app navigation, HTTP error precedence) and `HIaZ` (audit op
   vocabulary). Report each stale standards passage that a mod-core doc links to, so the manager
   can check that `UFNq` or `HIaZ` covers it. Report the SQLSTATE allocation table as a candidate
   for the shared standards too.

## Validation

- `grep -nE "MF002|corporation|Corporation|CreateEntityWithOwner|EffectiveActorEntityID|SudoActorEntityID|WithSudoActor|ProfileEditor|\bein\b" AGENTS.md README.md model/README.md gui/README.md next-steps.md api/openapi.fragment.yaml`
  returns nothing, except `corporation` as a `legal_form` value and a sentence stating that MF002 is
  retired.
- `grep -rn "plan/" AGENTS.md README.md model/README.md gui/README.md next-steps.md` shows no link
  into `plan/`.
- `grep -n -E 'MF101|MF401|MF501|MF601|MF901|23514' AGENTS.md` shows the SQLSTATE allocation
  convention.
- `git diff --stat -- docs/mf-standards` is empty (submodule untouched).
- Every relative link in the edited files resolves to an existing file.
- `cd api && make lint` still passes if `api/openapi.fragment.yaml` was edited (or the project's
  OpenAPI validation target, if one exists).
- The structured report lists, per file, whether it was changed and the rows or sections touched.

## Assumptions

- The three code phases merged into the plan branch and each code task updated the `AGENTS.md`,
  `README.md` and `model/README.md` rows describing its own code (decision D16), so gaps should be
  few.

## References

- [The mod-core API surface](../notes/mod-core-api-surface.md) — the binding names to check docs
  against (sections 2, 5, 7).
- [Decisions and resolutions](../notes/decisions-and-resolutions.md) — D9, D10, D16, D17, D27 and
  D28 in particular.
- Sibling SQLSTATE sources (read-only): mod-users U13, mod-audit D3, mod-authz A10, mod-tasks T11,
  mod-billing B26 and mod-repos R17, in each sibling plan worktree's
  `plan/notes/decisions-and-resolutions.md`.

## Checkpoint hints

- After `AGENTS.md`.
- After `README.md`, `model/README.md` and `gui/README.md`.
- After `next-steps.md` and `api/openapi.fragment.yaml`.

## Status

Succeeded, 2026-10-22. Edited `AGENTS.md` (owner-domain bullet, new SQLSTATE allocation convention, `authz/setup/` row, gui entity-forms and token-storage section, baseline row functions), `README.md` (entity list), `next-steps.md` (`CorporationForm` to `OrganizationForm`), `api/openapi.fragment.yaml` (sudo wording removed from descriptions). `model/README.md` and `gui/README.md` needed no change. Validation: forbidden-term grep clean except allowed `legal_form` and retired-MF002 sentences; `docs/mf-standards` untouched; `api` `make lint` passes.
