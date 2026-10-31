# Identity Final Coordination

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Goals

Close the federated plan: run mod-core's slice of the documentation drift scan, run the
cross-project coordinating scan over all ten participants, confirm the cross-plan facts recorded
during planning (decisions D21 to D27), mark the ADR implemented, and close the superseded
followups `ygkL`, `rHzV` and `Uure`. The [master execution order](../notes/execution-order.md) lists the
final phase of every participant that must merge first. It is mod-core's last phase and must execute only after
every other participant (mod-users, mod-authz, mod-audit, mod-tokens, mod-billing, mod-workflows,
mod-tasks, mod-repos, app-mfmanager) has completed its own last phase, including its own drift-scan
slice, even though its global phase number is lower than theirs.

## Inputs

- Every participant's completed plan (its drift-scan slice in particular), read through the project
  index and each participant's `plan/TODO.yaml`.
- The term list for the scan: `user_accounts`, `account_holder`, `corporation`, `MF002`,
  service-account ownership "under review", `app_service_identity` login, stateless JWT, `assume`,
  `sudo`.
- [The migration note mapping](../notes/migration-note-mapping.md) (every row must be delivered).
- Followups `ygkL`, `rHzV` and `Uure` in mod-core's `plan/followups.yaml`, and the merged resolving
  work: mod-core's owner-domain trigger, generator own arm and `apiresp` action-required error,
  mod-authz's `ownership_confers` and step-up error, mod-users' single-row own arm and step-up
  refusals.

## Outputs

- mod-core docs and code comments free of the old-model terms, with followups filed for anything
  not fixed.
- A cross-project scan report in the task document, with followups filed against the owning
  project for every unfixed item.
- The ADR's status line stating the design is implemented, without the pointer to superseded docs.
- `ygkL`, `rHzV` and `Uure` removed with `resolved_by` and reconciled (confirmed, or `pending-merge` until
  plan close-out confirms them), on the same pattern the other participants' reconciliation tasks
  use: the resolving task document as `resolved_by`, `plan_slug`, and a one-line `reason`.
