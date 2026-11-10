# Cross-Project Coordinating Scan and ADR Status

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task is the federated plan `identity-model-impl`'s coordinating close-out check. It has five
parts:

1. Confirm that each of the other nine participants finished its own drift-scan slice.
2. Scan the docs of all ten repositories for drift that sits between projects. An example is one
   module's doc describing another module's old contract.
3. Mark the ADR implemented.
4. Confirm that the cross-plan facts written into the ADR and mod-core's docs during planning
   (decisions D21 to D27) still match the merged code.
5. Confirm that every row of the migration note mapping was delivered.

No standard skill covers this task.

In mod-core, this task edits only `docs/architecture/identity-model.md`. It edits nothing in other
repositories. A cross-project item that is not fixed becomes a followup filed against the project
that owns it. You report it, and the manager files it. Task 001 owns every other mod-core file. This
task can run in parallel with task 001.

## Requirements

1. **Participant completion.**
   - Check each of the nine other participants: mod-users, mod-authz, mod-audit, mod-tokens,
     mod-billing, mod-workflows, mod-tasks, mod-repos and app-mfmanager. Each checkout is a sibling
     of mod-core under `/Users/zane/playground/moduleforge/`.
   - For each one, read the `identity-model-impl` plan state through its plan registration and its
     plan worktree's `plan/TODO.yaml`, or through the manager-supplied project index when one is
     given. Confirm that its last phase, including its drift-scan task, is done.
   - Record in the report, per participant, the last phase's slug and done state, and the drift-scan
     task's path and done state. The expected final phases and their tasks are in the
     participants table of [the execution order](../notes/execution-order.md#participants-and-phase-blocks).
     mod-tasks' final phase has only its drift scan and no reconciliation task. mod-audit's two
     final tasks run in parallel.
   - Collect each participant's final-phase reports that mod-core's scan consumes:
     - the drift-scan summaries;
     - mod-audit's op-vocabulary verdict (its phase 22 task 002);
     - mod-authz's `rHzV` evidence rows (its phase 16 task 003), which task 003 of this phase
       needs;
     - mod-tokens' and mod-billing's foreign-key delivery statements (their reconciliation tasks:
       six and eight keys).
   - If any participant is not finished, stop. Do not edit the ADR. Halt and report which
     participants are incomplete. This phase must not run early.
2. **Cross-project term scan.**
   - Search the prose docs of all ten repositories:
     - `README.md`, `AGENTS.md`
     - `docs/**`, excluding each repository's `docs/mf-standards` submodule. Report the shared
       standards' state once: whether docs-mf-standards followups `UFNq` and `HIaZ` are still open,
       and which repositories' pins would need a bump after they land (decision D28).
     - any `openapi*.yaml` descriptions
     - module manifests' comments
   - Use the same term list as task 001:
     - `user_accounts` / `user_account`
     - `account_holder`
     - `corporation`
     - `MF002`
     - service-account ownership "under review"
     - `app_service_identity` login
     - stateless JWT and session-cookie auth wording
     - `assume` as an operation
     - `sudo`
   - Focus on drift between projects. Examples:
     - a module doc citing mod-core's `CorporationService`, `opctx` sudo accessors,
       `core_create_entity_with_owner`, or MF002
     - a module citing mod-authz's `assume` operation
     - a module citing mod-users' `user_accounts` or `/v1/me` shape
   - Matches inside a single project that the project's own slice should have fixed: report them
     too, as followups against that project.
3. **Followups for unfixed items.**
   - Do not edit other repositories. Do not edit any `plan/followups.yaml`, and do not call any
     `followups_*` tool.
   - For each unfixed item, put a followup request under `requests_for_manager` in the structured
     report, with:
     - `target_project`: the slug of the owning project, for `followups_add`'s `target_project`
     - a proposed title of at most 45 characters
     - tags, including `type:documentation` or `type:bug`
     - text naming the repository, the file, the line, the term and the correct current wording
   - The manager files each one.
4. **ADR status.** In `docs/architecture/identity-model.md`:
   - Replace the status paragraph that begins "**Status: Accepted, 2026-10-18. Design only; not
     yet implemented.**" with a status line stating the design is accepted and implemented. Include
     the implementation date.
   - Remove the sentences pointing readers to the superseded docs as "the current schema and
     contracts". These are the links to `entity-ownership.md`, `type-entities.md`,
     `type-level-authorization.md` and the AGENTS.md rows used as "current" stand-ins.
   - Keep the pointer to the migration and impact notes, reworded as history.
   - Fix the Related-documents entry that says `entity-ownership.md` is "superseded by" this ADR.
     That doc was rewritten in phase 4 and now describes the implemented model.
   - Fix any other ADR wording that task 001 handed over, or that the scan finds still describes
     the design as unimplemented. Leave the migration notes, the rejected alternatives and the
     "superseded followups" history as they are; they are accurate history.
5. **Cross-plan facts.** Phase 1 wrote decisions D21 to D27 into the ADR or mod-core's docs.
   Confirm each still matches the merged code, citing file:line:
   - D21: a user's own person record is owned by the user, and `EnsurePersonalParty`'s grant has
     `target_type_id` NULL (mod-users);
   - D22: mod-billing calls `EnsurePersonalParty` in its own committed transaction;
   - D23: liveness and availability run in mod-users' authentication middleware, not in
     `Authorize`;
   - D24: `auth_challenges.kind` admits `login_handoff`;
   - D25: mod-tokens six and mod-billing eight foreign keys, with actor columns on profiles;
   - D26: the mod-tokens relay `sub` is the pseudonymous subject;
   - D27: the SQLSTATE codes in `AGENTS.md`'s allocation table match each module's migrations.
   Also check D29, which is code rather than ADR text: across the ten repositories,
   `grep -rn -i "step_up_required\|StepUpRequired" --include='*.go'` finds the step-up action only
   in mod-users' `useraction` registry, in values built with `apiresp.ActionRequired`, and in
   tests, not in a `WriteActionRequired` call that renders step-up by hand. Report any such call
   as a followup request against its owner.
   Fix the ADR wording where the merged code differs and the correct wording is clear. Anything else
   becomes a followup request against the owning project (requirement 3). Changes to `AGENTS.md`'s
   table are task 001's file: hand them to the manager rather than editing them here.
6. **Migration note mapping.**
   - For every row of [the migration note mapping](../notes/migration-note-mapping.md), confirm
     that the owning project or projects delivered it. Use their completed plan tasks and a spot
     check of the code or schema.
   - Include the known downstream breakage the note lists:
     - mod-tasks `seedActor`
     - mod-workflows `seed006Actor`, the 007 lifecycle test and `cyclic-workflow.sql`
     - app-mfmanager `svcidentity_integration_test.go`
   - Report a table: row, owner, evidence (task path or file:line), and delivered yes or no.
   - Each undelivered row becomes a followup request against its owner (requirement 3) and is
     named in `requests_for_manager`.
7. **Scan report.** Record the scan report in the structured report, and summarise it in this task
   document's commit message. It must include:
   - the participant completion table
   - per-repository match counts
   - each item classified, with its disposition
   - the cross-plan facts table (requirement 5)
   - the migration-mapping table

## Validation

- The `identity-model.md` status paragraph says "implemented", and does not contain "Design only"
  or "not yet implemented". `rg -n 'not yet implemented|Until it is implemented' docs/architecture/identity-model.md` returns no match.
- Links in the ADR still resolve. Review the diff and check that only the status paragraph, the
  related-documents entries and the drift fixes changed.
- `git diff --stat` in mod-core touches only `docs/architecture/identity-model.md`. No sibling
  repository has uncommitted changes from this task.
- The report has:
  - a completion row for each of the nine participants
  - a match-count row for each of the ten repositories
  - a delivered-or-followup entry for each of the 13 migration-mapping rows (the foreign-key row
    expects 14 keys: mod-billing 8, mod-tokens 6)
  - a confirmed-or-followup entry for each of decisions D21 to D27
  - the `UFNq` and `HIaZ` status line for the shared standards
- `git diff --stat -- docs/mf-standards` is empty in mod-core.
- Every followup request names its target project, title, tags and text.

## Assumptions

- Phases 1 to 4 of mod-core's plan are merged into the plan branch. Every other participant has
  completed its last phase, and requirement 1 verifies this.
- You need read access to the nine sibling repositories and their plan worktrees under
  `/Users/zane/playground/moduleforge/`. If your sandbox blocks reads there, halt and report. Do
  not guess completion state.
- Sibling `worktrees/plan/mod-core` links resolve to mod-core's main checkout (see the coordination
  risks in [decisions and resolutions](../notes/decisions-and-resolutions.md)). Judge mod-core's
  implemented state from this plan's worktree, not from those links.

## References

- `docs/architecture/identity-model.md`: the ADR being marked implemented. Its "Migration and
  impact notes" and "Related documents" sections are relevant.
- [Migration note mapping](../notes/migration-note-mapping.md): the 13 rows to confirm.
- [Decisions and resolutions](../notes/decisions-and-resolutions.md): components that belong to
  other projects, decisions D21 to D28, and the coordination risks.
- [Execution order](../notes/execution-order.md): the participants table and the contradictions
  this scan should find resolved (C3 to C9, C13).
- [The mod-core API surface](../notes/mod-core-api-surface.md): the implemented contract names to
  compare sibling docs against.
- [Work packages](../notes/work-packages.md), the `identity-final-coordination` section.

## Procedure

1. Verify participant completion (requirement 1). If any participant is incomplete, halt.
2. Run the term scan in each repository and classify the matches.
3. Check the cross-plan facts (requirement 5) and the migration mapping rows (requirement 6).
4. Edit the ADR, then commit.
5. Assemble the report and the followup requests.

## Checkpoint hints

- After the participant completion check and the term scan, before any edit.
- After the ADR edit.

## Status

- Outcome: succeeded (2026-11-09). The only repository file changed is `docs/architecture/identity-model.md`; no sibling repository was edited.
- Participants: all nine other participants have every task done on their plan worktree and merged into `main`. The expected final phases and drift-scan tasks are done (users 11, authz 16, audit 22, tokens 33, billing 43, workflows 52, tasks 62, repos 73, mfmanager 84).
- ADR edits: status line now reads Accepted 2026-10-18, Implemented 2026-11-09; the superseded-docs "current schema" sentences are removed; the migration-notes pointer is reworded as history; the Related-documents entries for entity ownership and type-level authorization are corrected; the Context "Today" wording and two other "today/existing" phrases are reworded as history; the foreign-key note records that mod-billing's migrations are folded into `0900_schema.sql` and that mod-tokens has a seventh profile foreign key (`device_credentials.authorized_by_profile_id`) that is not one of the six re-keyed keys (followup `Dklm`).
- Cross-plan facts D21 to D27 and D29 confirmed against merged code. The migration-mapping rows are delivered, except the `ygkL`/`rHzV` closure row, which is task 003's. The scan report and proposed followups are in the structured report.
- Validation: the `rg` for "not yet implemented", "Until it is implemented" and "Design only" returns no match; `git diff --stat` touches only `docs/architecture/identity-model.md`; `docs/mf-standards` diff is empty.
