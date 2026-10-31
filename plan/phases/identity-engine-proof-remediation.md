# mod-core remediation: identity engine proof

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Goals

mod-users' phase 8 exercised mod-core's identity engine end to end and found gaps in mod-core. The
user approved fixing all of them before mod-core's plan branch lands on main. This phase fixes them
in mod-core only; adopting the new mod-core APIs in mod-users is mod-users' work.

It runs before phase 5's tasks 002 and 003, which stay last. Its tasks run one at a time, in task
order.

| Task | Findings | Store |
| --- | --- | --- |
| [001](../phase-11-identity-engine-proof-remediation/001-enforce-impersonation-session-invariant.md) | `bRvr` | mod-core project followups |
| [002](../phase-11-identity-engine-proof-remediation/002-harden-core-is-operator-profile.md) | `Q6ZQ`, `wZYK`, `O75M` | mod-core project followups |
| [003](../phase-11-identity-engine-proof-remediation/003-document-service-account-app-binding.md) | `GPMQ`, `4s1w` | mod-core project followups |
| [004](../phase-11-identity-engine-proof-remediation/004-fix-sqlstate-and-invariants-doc-wording.md) | `9A80`, `wL0j` | mod-core project followups |
| [005](../phase-11-identity-engine-proof-remediation/005-list-side-row-filter-hook.md) | `Ddx9` | mod-users project followups |
| [006](../phase-11-identity-engine-proof-remediation/006-system-actor-marker-and-authz-contract.md) | `j75L`, `qvSR` (`WZTj` stays a followup) | mod-users project followups |
| [007](../phase-11-identity-engine-proof-remediation/007-profile-lock-org-create-in-tx-policy-index.md) | `FAK8`, `0b75`, `h0m8` | mod-users project followups |

`Rx8b` (mod-users) needs no mod-core task: mod-core's side (`KUfk`) landed in phase 10.

## Inputs

- Phases 1 to 4 and remediation phases 6 to 10, merged on the plan branch.
- The finding texts in mod-core's and mod-users' project followups.
- mod-users' plan worktree (read-only), for the consumers of the changed APIs.

## Outputs

- The fixes and tests each task names, with mod-core build, unit, lint and integration suites green.
- mod-users (and, for task 005, app-mfmanager) still building against the changed mod-core, with
  no sibling edited.
- Per task, a report naming the findings resolved, so the manager can close them.
