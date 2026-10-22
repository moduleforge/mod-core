# Mod-Core Documentation Drift Scan

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Run mod-core's slice of the identity-model documentation drift scan. Search mod-core's prose and
code comments for terms from the old identity model. Fix every match whose correct wording is clear
from the ADR and this plan's notes. For each match you do not fix, report a followup for the manager
to file. No standard skill covers this task. Follow the [Procedure](#procedure).

The task changes only docs and comments. Code identifiers, SQL and tests do not change. If a match
needs a code change, report it as a followup.

Boundary with task 002 (`cross-project-coordinating-scan`): task 002 owns
`docs/architecture/identity-model.md` (the ADR). Do not edit that file. Report any ADR match you
find to the manager, so task 002 handles it. Tasks 001 and 002 may run in parallel.

## Requirements

1. Scan these mod-core paths:
   - `README.md`, `AGENTS.md`, `next-steps.md`, `stories-next.md`
   - `model/README.md`, `gui/README.md`
   - everything under `docs/` except the ADR and the `docs/mf-standards` submodule. The submodule
     is the separate docs-mf-standards repository: its identity-model drift is tracked by that
     project's followups `UFNq` and `HIaZ` (decision D28). Do not edit it or bump its pin. Report
     its pinned commit and whether `UFNq` and `HIaZ` are still open, for task 002.
   - `api/openapi.fragment.yaml` (descriptions and summaries)
   - `moduleforge.module.yaml` comments
   - code comments in `api/`, `model/` (including `model/migrations/0001_baseline.sql` and
     `model/queries/*.sql`) and `gui/src/`

   Scan for these terms, case-insensitive:
   - `user_accounts` / `user_account`
   - `account_holder`
   - `corporation` (also `Corporation`, `corporations`)
   - `MF002`
   - service-account ownership described as "under review" or "under separate review"
   - `app_service_identity` described as something that logs in or holds a password or email
   - stateless JWT, and "session cookie" or "HttpOnly" wording for authentication
   - `assume` as an operation name or concept, as opposed to the ordinary English verb
   - `sudo` (also `Sudo`)
2. Classify each match:
   - **Stale.** The text describes the old model as current. Rewrite it to the new model, using
     the ADR, [the API surface note](../notes/mod-core-api-surface.md) and
     [decisions and resolutions](../notes/decisions-and-resolutions.md) as the source of truth.
   - **Legitimate.** Leave it. Examples:
     - historical or "replaces X" wording that is accurate
     - the retired-code note that `MF002` is never reused (decision D2)
     - the ordinary English verb "assume"
     - names owned by another project that are still correct there
   - **Unclear or out of scope.** The fix needs a code change, a design decision, or an edit in
     another project. Do not edit it. Report it as a followup (requirement 4).
3. The "service_account ownership is under separate review" sentence that the `doc-updates` phase
   left in `docs/architecture/entity-ownership.md` is now stale. This plan closes `ygkL` (task 003)
   and settles service-account ownership: the owner domain admits users and parties, never the
   service account itself or NULL. Rewrite the sentence to state the settled rule, using the API
   surface note's owner-domain section.
4. Do not edit `plan/followups.yaml` and do not call any `followups_*` tool. For each unfixed
   match, record a followup in the structured report under `requests_for_manager` with:
   - the target project (`mod-core`)
   - a proposed title of at most 45 characters
   - tags, including `type:documentation` or `type:bug`
   - text naming the file, the line and the term

   The manager files it.
5. Put a scan report in the structured report:
   - each term searched, with its match count
   - each fixed match, as file:line and a one-line description of the change
   - each legitimate match, with the reason
   - each reported followup
   - any ADR matches handed to task 002

## Validation

- After your edits, run `rg -n -i 'user_accounts?|account_holder|corporation|MF002|under (separate )?review|app_service_identity|stateless jwt|session cookie|httponly|\bsudo\b|\bassume\b' README.md AGENTS.md next-steps.md stories-next.md model/README.md gui/README.md docs api/openapi.fragment.yaml moduleforge.module.yaml api model gui/src --glob '!docs/architecture/identity-model.md' --glob '!docs/mf-standards/**'`. Every remaining match must appear in the scan report as legitimate or as a reported followup.
- `git diff --stat -- docs/mf-standards` is empty.
- `git diff --stat` shows changes only to docs, comments, the OpenAPI fragment, or comments in
  `.sql`, `.go`, `.ts` or `.tsx` files. Nothing outside comments changes in code files.
- `make build`, `make test`, `cd api && make lint` and `cd model && make verify` pass, which
  confirms that the comment edits did not break anything.
- Markdown edits follow the project's markdown style, and relative links still resolve.

## Assumptions

- Phases 1 to 4 of this plan are merged into the plan branch.
- Every other participant (mod-users, mod-authz, mod-audit, mod-tokens, mod-billing,
  mod-workflows, mod-tasks, mod-repos, app-mfmanager) has completed its own last phase. This
  phase starts only after that.
- Matches in other projects are not this task's concern. Task 002 handles them.

## References

- `docs/architecture/identity-model.md`: the accepted ADR. Read it; do not edit it.
- [The mod-core API surface](../notes/mod-core-api-surface.md): the implemented names (owner
  domain, MF003, MF004 and MF005, `opctx.AuthContext`, organizations).
- [Decisions and resolutions](../notes/decisions-and-resolutions.md): D2 (MF002 retired), D8 (no
  sudo accessors), D10 (organization), D17 (no auth cookie), and resolution (c).
- [Work packages](../notes/work-packages.md), the `identity-final-coordination` section.

## Procedure

1. Run the term search from [Validation](#validation) before making any edits, and record the
   match count for each term.
2. Classify each match as stale, legitimate, or unclear/out of scope (requirement 2).
3. Edit the stale matches. Commit after each group of files.
4. Re-run the search, then reconcile every remaining match against the scan report.
5. Run the build and test checks.

## Checkpoint hints

- After rewriting `docs/` (excluding the ADR) and the READMEs.
- After `AGENTS.md` and `next-steps.md`.
- After the code comments and the OpenAPI descriptions.

## Status

- Outcome: succeeded (2026-10-22).
- Validation: term search re-run, all remaining matches legitimate or reported; `make build`, `make test`, `cd api && make lint`, `cd model && make verify` pass; `docs/mf-standards` unchanged.
- Fixed: `stories-next.md` (CorporationForm to OrganizationForm), `docs/architecture/entity-ownership.md` (profiles trigger is BEFORE INSERT OR UPDATE), `docs/architecture/type-entities.md` (stale 0008 reference), `AGENTS.md` (SQLSTATE codes allocated not in use; module numbering ranges), `next-steps.md` (dangling plan report reference removed).
