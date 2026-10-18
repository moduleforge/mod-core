# Close Superseded Followups ygkL and rHzV

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

mod-core's `plan/followups.yaml` holds two followups that this plan supersedes:

- `ygkL`: service account versus natural person handling.
- `rHzV`: the per-operation ownership arm.

This task checks that the work resolving them has merged. It then produces the exact
`followups_remove` and `followups_reconcile` calls that close them. The task changes no code or
docs. Its output is a verification report and those calls. Under the manager's Follow-up resolution
protocol, only the manager removes followups, after the merge. This task's agent does not call
these tools itself.

The task depends on tasks 001 and 002. Run it after both.

## Requirements

1. **Verify the resolving work.** For each item below, cite evidence: the merged commit or branch,
   and file:line in that project's plan branch or main checkout.
   - **mod-core**, which resolves `ygkL` and its part of `rHzV`:
     - The owner-domain trigger (SQLSTATE `MF003`) is in `model/migrations/0001_baseline.sql`.
       It rejects a service account owned by NULL or by itself.
     - Service accounts are `principal` children with `app_id`, not legal entities.
     - The generator's per-operation own arm, restricted to users' personal profiles and testing
       `ownership_confers`, is in `api/authz/setup/grant_table.go`.
     - Both are merged into the `plan/identity-model-impl` branch.
   - **mod-authz**: `authz_operations.ownership_confers` exists. The invariant "an operation
     implying a non-conferring operation is non-conferring" is enforced. `impersonate` is
     non-conferring.
   - **mod-users**: the single-row own arm in its production `Authorizer` is op-aware through
     `ownership_confers`, so `checkGrantOrOwn` is no longer op-agnostic. A `users` row denotes a
     human user only; service accounts are not users.
   - **Remaining `ygkL` questions** (the SSH-key registration case and app-mfmanager service
     identities): confirm the ADR and the mod-repos and app-mfmanager plans answer them. If any
     point is not covered, say so.
2. **Do not mutate followups yourself.** Do not call `followups_remove`, `followups_reconcile`,
   `followups_patch` or `followups_add`, and do not edit `plan/followups.yaml`. Instead, put the
   exact calls below under `requests_for_manager` in the structured report, for the manager to run
   after verification passes. Use the checkout that receives the plan branch's merge as
   `project_root`. For mod-core that is `/Users/zane/playground/moduleforge/mod-core`.

   ```text
   mcp__flow-mcp__followups_remove({project_root: "/Users/zane/playground/moduleforge/mod-core", id: "ygkL", resolved_by: "plan/identity-model-impl"})
   mcp__flow-mcp__followups_remove({project_root: "/Users/zane/playground/moduleforge/mod-core", id: "rHzV", resolved_by: "plan/identity-model-impl"})
   mcp__flow-mcp__followups_reconcile({project_root: "/Users/zane/playground/moduleforge/mod-core", ids: ["ygkL", "rHzV"]})
   ```

   - **Expected outcome:** each remove returns `removed` if `plan/identity-model-impl` is already
     an ancestor of that checkout's `HEAD`. Otherwise it returns `pending-merge`, and the item stays
     tagged `resolution/branch:plan/identity-model-impl`. Plan close-out's reconcile
     (`finalize-completed-plan-documents` / `complete-plan-closeout`) confirms it after the merge.
     A `pending-merge` result is expected and is not a failure.
   - **If the manager's dispatch did grant this task those tools under the protocol:** run the
     calls in that order. Report each call's response status (`removed`, `pending-merge`, or an
     error) and the reconcile report's `removed` and `pending` lists.
3. **If verification fails:** for example, mod-users' own arm is still op-agnostic, or an
   ownership-confers invariant is missing. In that case, do not request removal of the affected
   item. Report the gap and the owning project. Propose a followup request for it (target project,
   title of at most 45 characters, tags, text). Removing only the item whose resolution is verified
   is acceptable.

## Validation

- The report has a cited evidence line for each resolving component in requirement 1.
- The report has the three calls verbatim, or a stated reason why one of them is withheld.
- `git status` in the task worktree shows no changes to `plan/followups.yaml` or to any other file.

## Assumptions

- Tasks 001 and 002 are complete, and every participant's last phase is done (task 002 confirmed
  this).
- `ygkL` and `rHzV` are in mod-core's project-scope `plan/followups.yaml`, not in a plan findings
  store. That is why the calls use the default `scope: project`.
- `resolved_by` names the mod-core resolving ref, the plan branch `plan/identity-model-impl`. The
  owner-domain trigger and the generator own arm both land on that branch.

## References

- `plan/followups.yaml` (mod-core main checkout): the `ygkL` and `rHzV` entries.
- `docs/architecture/identity-model.md`: its "Superseded followups" migration note.
- [Migration note mapping](../notes/migration-note-mapping.md): the last row.
- [Decisions and resolutions](../notes/decisions-and-resolutions.md): D2, D3, D6, D19.
- [The mod-core API surface](../notes/mod-core-api-surface.md): the owner domain and the generator
  own arm.
