# Close Superseded Followups ygkL, rHzV and Uure

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

mod-core's `plan/followups.yaml` holds three followups that this plan supersedes:

- `ygkL`: service account versus natural person handling.
- `rHzV`: the per-operation ownership arm.
- `Uure`: the shared `apiresp` action-required error for step-up refusals, folded into phase 1 at
  the owner's plan review (decision D29, execution-order contradiction C9).

This task checks that the work resolving them has merged. It then produces the exact
`followups_remove` and `followups_reconcile` calls that close them. The task changes no code or
docs. Its output is a verification report and those calls. Under the manager's Follow-up resolution
protocol, only the manager removes followups, after the merge. This task's agent does not call
these tools itself.

The calls follow the same pattern as the other participants' reconciliation tasks (for example
mod-users phase 11 task 002, mod-authz phase 16 task 003, mod-billing phase 43 task 002):

- `resolved_by` names the task document that delivered the fix;
- `plan_slug` is passed, so the server resolves the path through this plan's `TODO.yaml` and binds
  the evidence for a later re-pin;
- a one-line `reason` cites the evidence;
- a final `followups_reconcile` narrows to the closed ids.

The task depends on tasks 001 and 002. Run it after both.

## Requirements

1. **Verify the resolving work.** For each item below, cite evidence: the merged commit or branch,
   and file:line in that project's plan branch or main checkout.
   - **mod-core**, which resolves `ygkL`, its part of `rHzV`, and `Uure`:
     - The owner-domain trigger (SQLSTATE `MF003`) is in `model/migrations/0001_baseline.sql`.
       It rejects a service account owned by NULL or by itself.
     - Service accounts are `principal` children with `app_id`, not legal entities.
     - The generator's per-operation own arm, restricted to users' personal profiles and testing
       `ownership_confers`, is in `api/authz/setup/grant_table.go`.
     - `apiresp.ActionRequired` and `*apiresp.ActionRequiredError` are in
       `api/apiresp/action_error.go`, and `WriteError` in `api/apiresp/writer.go` renders an
       `ActionRequiredError` as the action envelope before its sentinel mapping, with tests in
       `api/apiresp/action_error_test.go`. This resolves `Uure`.
     - All three are merged into the `plan/identity-model-impl` branch.
   - **mod-authz**: `authz_operations.ownership_confers` exists. The invariant "an operation
     implying a non-conferring operation is non-conferring" is enforced (`MF503`). `impersonate` is
     non-conferring. Use the `rHzV` evidence row that mod-authz phase 16 task
     `003-reconcile-superseded-followups` produced (task 002 of this phase collects it). Re-check
     its file and test names against mod-authz's merged plan branch rather than trusting the row.
   - **mod-authz**, for `Uure`: `ErrStepUpRequired` is built with `apiresp.ActionRequired` (action
     `users.step_up_required`, 409), and its grant handlers no longer render the step-up action
     themselves. Cite mod-authz phase 14 (`api/service` errors and `api/httpapi/grants.go`).
   - **mod-users**: the single-row own arm in its production `Authorizer` is op-aware through
     `ownership_confers`, so `checkGrantOrOwn` is no longer op-agnostic. A `users` row denotes a
     human user only; service accounts are not users. Cite mod-users phase 8 task
     `001-rewrite-authorization-engine` and its tests (task `002-authorization-engine-tests`).
     For `Uure`: its assurance gate (U14) and self-service step-up refusals (U8) return or wrap the
     shared error (mod-users phase 6 task `005-sessions-and-auth-routes`, phase 8 task
     `001-rewrite-authorization-engine`).
   - If mod-authz or mod-users still renders the step-up action locally instead of through the
     shared error, `Uure`'s mod-core part is still resolved. Report the consumer gap against the
     owning project (requirement 4) rather than withholding the removal.
   - **Remaining `ygkL` questions:**
     - The SSH-key registration case: the owner manages a service account's credentials through the
       `credentials` operation, which the own arm confers. Cite the ADR's "Machine principals"
       bullet and mod-authz's seed (id 17, conferring).
     - app-mfmanager service identities: `app_service_identity` is a `service_account` subtype with
       an API-key credential (app-mfmanager decision M1, phase 80 task 005).
     - If any point is not covered, say so.
2. **Map each item to its resolving task document.** In this plan's `plan/TODO.yaml`, find the task
   that delivered the fix. It must be `done` with a non-empty `git.commit` list. Confirm with
   `git log --oneline -- <file>` that one of its commits touched the cited file.
   - `ygkL`: `phase-02-identity-schema-and-entity-services/001-rewrite-baseline-schema.md` (the
     owner-domain trigger and the service-account placement).
   - `rHzV`: `phase-03-access-function-generator/002-generator-scope-aware-arms.md` (the generator's
     own arm).
   - `Uure`: `phase-01-auth-context-and-authz-contract/004-apiresp-action-required-error.md` (the
     shared action-required error).
   If the fix landed in a different task, use that task's path and say why. If no single task
   document can be identified, use the plan branch `plan/identity-model-impl` and say why. A branch
   reference is never re-pinned, so it is the fallback, not the default.
3. **Do not mutate followups yourself.** Do not call `followups_remove`, `followups_reconcile`,
   `followups_patch` or `followups_add`, and do not edit `plan/followups.yaml`. Instead, put the
   exact calls below under `requests_for_manager` in the structured report, for the manager to run
   after verification passes. Use the checkout that receives the plan branch's merge as
   `project_root`. For mod-core that is `/Users/zane/playground/moduleforge/mod-core`. Pass no
   `scope`: these are project-store items.

   ```text
   mcp__flow-mcp__followups_remove({project_root: "/Users/zane/playground/moduleforge/mod-core", id: "ygkL", resolved_by: "plan/phase-02-identity-schema-and-entity-services/001-rewrite-baseline-schema.md", plan_slug: "identity-model-impl", reason: "<one line, at most 500 characters: owner-domain trigger MF003 and service_account under principal, with file:line>"})
   mcp__flow-mcp__followups_remove({project_root: "/Users/zane/playground/moduleforge/mod-core", id: "rHzV", resolved_by: "plan/phase-03-access-function-generator/002-generator-scope-aware-arms.md", plan_slug: "identity-model-impl", reason: "<one line, at most 500 characters: generator own arm on ownership_confers, plus the mod-authz MF503 invariant and the mod-users op-aware own arm, with file:line>"})
   mcp__flow-mcp__followups_remove({project_root: "/Users/zane/playground/moduleforge/mod-core", id: "Uure", resolved_by: "plan/phase-01-auth-context-and-authz-contract/004-apiresp-action-required-error.md", plan_slug: "identity-model-impl", reason: "<one line, at most 500 characters: apiresp.ActionRequired / ActionRequiredError rendered by WriteError, plus mod-authz ErrStepUpRequired and mod-users step-up refusals built on it, with file:line>"})
   mcp__flow-mcp__followups_reconcile({project_root: "/Users/zane/playground/moduleforge/mod-core", ids: ["ygkL", "rHzV", "Uure"]})
   ```

   Replace each `resolved_by` with the path found in requirement 2 if it differs.
   - **Expected outcome:** each remove returns `removed` if the resolving task's commits are already
     ancestors of that checkout's `HEAD`. Otherwise it returns `pending-merge` and the item stays
     tagged with its pinned evidence. Plan close-out's reconcile
     (`finalize-completed-plan-documents` / `complete-plan-closeout`) confirms it after the merge.
     A `pending-merge` result is expected and is not a failure.
   - **If the manager's dispatch did grant this task those tools under the protocol:** run the
     calls in that order. Report each call's response status (`removed`, `pending-merge`, or an
     error) and the reconcile report's `removed` and `pending` lists.
4. **If verification fails:** for example, mod-users' own arm is still op-agnostic, or an
   ownership-confers invariant is missing. In that case, do not request removal of the affected
   item. Report the gap and the owning project. Propose a followup request for it (target project,
   title of at most 45 characters, tags, text). Removing only the item whose resolution is verified
   is acceptable.
5. **Report the other identity-related mod-core followups; propose no removal.**
   - `O75M` (`core_is_operator_profile` counts the anonymous profile): (Manager amendment
     2026-11-10.) It was originally left open (execution-order contradiction C10), but phase 11 task
     002 (`harden-core-is-operator-profile`, commit `e3271710`) has since fixed it in mod-core and
     the followup carries that resolution pin. Verify the fix in the merged code (the function
     excludes the anonymous profile) and mod-authz's explicit exclusion (A11); do NOT request
     removal in this task: the manager removes it with `resolved_by` after verification.
     (`Uure` is closed by requirement 3.)
   - These open followups name components this plan renamed or removed: `h416` and `C6w8`
     (corporations), `3T6R` (the corporation route), `ldm9` (`opctx.ActorEntityID`, corporations),
     `vLTf` (the instance arm wording) and `ogPn` (the Authorizer implementer list). For each one
     whose concern survives in the new code, give the exact proposed `followups_patch` text that
     names the new component. For each one whose concern is gone, state the evidence and the
     intended reasoned removal. The manager decides both.

## Validation

- The report has a cited evidence line for each resolving component in requirement 1.
- The report names, for each of `ygkL`, `rHzV` and `Uure`, the resolving task document with its `done`
  state and commit list, or the stated reason for the branch fallback.
- The report has the four calls verbatim, with `resolved_by`, `plan_slug` and a completed
  `reason` (at most 500 characters, one line), or a stated reason why one of them is withheld.
- The report covers every followup named in requirement 5.
- `git status` in the task worktree shows no changes to `plan/followups.yaml` or to any other file.

## Assumptions

- Tasks 001 and 002 are complete, and every participant's last phase is done (task 002 confirmed
  this).
- `ygkL`, `rHzV` and `Uure` are in mod-core's project-scope `plan/followups.yaml`, not in a plan findings
  store. They carry no `plan/slug:` tag, which is why the calls pass `plan_slug` explicitly instead
  of relying on auto-selection.
- `followups_remove` accepts a task-document path with or without the `plan/` prefix.

## References

- `plan/followups.yaml` (mod-core main checkout): the `ygkL`, `rHzV`, `Uure`, `O75M` and
  requirement-5 entries.
- `docs/architecture/identity-model.md`: its "Superseded followups" migration note and the "Machine
  principals" section.
- [Migration note mapping](../notes/migration-note-mapping.md): the last row.
- [Decisions and resolutions](../notes/decisions-and-resolutions.md): D2, D3, D6, D19, D29.
- [Execution order](../notes/execution-order.md): contradictions C9 and C10.
- [The mod-core API surface](../notes/mod-core-api-surface.md): the owner domain and the generator
  own arm.
- Manager Operating Protocol, "Follow-up resolution": merge-confirmed removal, pinning and the
  reconcile checkpoints.

## Status

- **Outcome (2026-11-09):** succeeded as a verification-and-report task. No code or docs changed;
  no followups tool was called by this agent.
- **Verified:** `ygkL`, `rHzV` and `Uure` are resolved on mod-core `main` (HEAD `ccd4359`), which
  contains the resolving task commits `3484994` (phase-01 task-004, `Uure`), `ddb4d6a` (phase-02
  task-001, `ygkL`) and `feb6002` (phase-03 task-002, `rHzV`). The `O75M` fix (`e3271710`, phase-11
  task-002) is also on `main`; it was verified, not proposed for removal, per the manager amendment.
- **Requirement 5:** `ldm9` and `h416` concerns appear gone; `vLTf`, `3T6R`, `ogPn` survive in part;
  `C6w8` is not fully verified. Details are in the structured report, not repeated here.
- **Discrepancies noted:** the task summary names only `ygkL` and `rHzV`, while Requirements 1 and 3
  also cover `Uure`; this report follows the document. The requirement descriptions of `ldm9` and
  `ogPn` do not match the stored followup text.
