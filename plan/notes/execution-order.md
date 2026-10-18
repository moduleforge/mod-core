# Execution Order

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This note gives the one cross-project execution order for all ten plans of the federated plan
`identity-model-impl`. It was put together from each participant's overview (its execution-order
section) and its decisions notes. It lists every hard merge deadline those plans recorded, what can
run in parallel, the sibling-link repointing every task needs, and the contradictions and near-cycles
found between the plans, each with a proposed resolution.

Global phase numbers do **not** give the execution order. "Merged" always means merged into that
project's `plan/identity-model-impl` branch, which its plan worktree checks out at
`/Users/zane/playground/moduleforge/<project>/worktrees/plan/identity-model-impl`. Constraint IDs in
brackets cite the source plan's own constraint table, for example `[authz H3]` for constraint H3 in
mod-authz's overview.

## Participants and phase blocks

| Project | Phases (global numbers) | Final phase | Final phase's last task |
|---|---|---|---|
| mod-core | 1 `auth-context-and-authz-contract`, 2 `identity-schema-and-entity-services`, 3 `access-function-generator`, 4 `doc-updates`, 5 `identity-final-coordination` | 5 (runs last of all) | `003-close-superseded-followups` |
| mod-users | 6 `users-identity-core`, 7 `parties-profiles-and-bootstrap`, 8 `users-authorization-engine`, 9 `users-gui-and-frontend-contract`, 10 `doc-updates`, 11 `users-identity-final` | 11 | `002-reconcile-superseded-followups` |
| mod-authz | 12 `authz-auth-context-adoption`, 13 `authz-identity-schema`, 14 `authz-scoped-grants-and-gates`, 15 `doc-updates`, 16 `authz-identity-final` | 16 | `003-reconcile-superseded-followups` |
| mod-audit | 20 `audit-auth-context-adoption`, 21 `doc-updates`, 22 `audit-identity-final` | 22 | `001` and `002` (parallel) |
| mod-tokens | 30 `tokens-identity-retarget`, 31 `tokens-composition-verification`, 32 `doc-updates`, 33 `tokens-identity-final` | 33 | `002-reconcile-superseded-followups` |
| mod-billing | 40 `billing-identity-schema`, 41 `billing-identity-services`, 42 `doc-updates`, 43 `billing-identity-final` | 43 | `002-reconcile-superseded-followups` |
| mod-workflows | 50 `workflows-identity-retarget`, 51 `doc-updates`, 52 `workflows-identity-final` | 52 | `003-reconcile-resolved-followups` |
| mod-tasks | 60 `tasks-identity-retarget`, 61 `doc-updates`, 62 `tasks-identity-final` | 62 | `001-mod-tasks-drift-scan` (no reconciliation task) |
| mod-repos | 70 `repos-auth-context-and-ownership`, 71 `repos-ssh-and-party-scenarios`, 72 `doc-updates`, 73 `repos-identity-final` | 73 | `002-reconcile-superseded-followups` |
| app-mfmanager | 80 `mfmanager-identity-adoption`, 81 `mfmanager-gui-and-clients`, 82 `mfmanager-identity-end-to-end`, 83 `doc-updates`, 84 `mfmanager-identity-final` | 84 | `002-reconcile-superseded-followups` |

Each project's own phases run in their number order. The tables below govern only the order
between projects.

## Hard merge deadlines

These are the cross-project deadlines the plans recorded, numbered O1 to O16 so they do not clash
with the decision IDs in [decisions and resolutions](./decisions-and-resolutions.md). "Before X
closes" means the phase may start, but its phase gate (and so its last merge) waits for the named
work.

| # | Deadline | Source | Why |
|---|---|---|---|
| O1 | mod-core 1, 2 and 3 merge before **any** other participant's phase starts. | core decision D15; users order 1; authz H1; audit E1; tokens E1; billing E1; workflows H1; tasks M1; repos H1; mfmanager E1 | Every participant compiles against mod-core's new `opctx`, `authz`, `service.CreateEntity` and schema. |
| O2 | mod-authz 12 merges before mod-users 6 closes. | authz H2; users order 2 | mod-users' dev server imports `authz-api/service`. |
| O3 | mod-authz 13 merges before mod-users 6 closes (and so before mod-users 8 starts). | authz H3 (stricter than users order 4; see C1) | After mod-core 3 the generated `accessible_*` bodies read mod-authz's new columns, so `setup.ApplyFuncs` fails on the old mod-authz schema. |
| O4 | mod-audit 20 merges before mod-users 6 closes. | audit E2; users order 2 | mod-users' dev server imports `audit-api/service` and `audit-api/httpapi`. |
| O5 | mod-authz 14 task `004-collaborator-gate-and-group-rules` (with its in-phase prerequisite `002-scoped-grant-service-and-http`) merges before mod-users 7 task `003-outside-collaborators-and-compliance` starts. | authz H5 and risk 3 | That mod-users task wires the gate only if the hook exists, and no later mod-users task picks the wiring up. |
| O6 | mod-authz 13 merges before mod-users 8 starts. | users order 4; authz H3 | The engine phase needs `grants.scope`, `ownership_confers`, `impersonate` and `credentials`. O3 already covers it. |
| O7 | mod-users 6 and mod-authz 13 merge before mod-billing 40 starts. | billing E1 | The rewritten billing migrations reference `mod_users.users`, `user_identifiers` and the new `authz_operations` columns. |
| O8 | mod-users 7 and 8, mod-authz 14, and either the requested `ProfileService.AdmitInTx` or the manager's fallback choice merge before mod-billing 41 starts. | billing E2 | Phase 41 calls `ProfileService`, `EnsurePersonalParty`, the production engine and `ActorGroupServicer.CreateInTx`. |
| O9 | mod-billing 40 **and** 41 merge before mod-tokens 30 starts; so do mod-users 6 and mod-authz 13. | tokens E1; billing E3 | mod-tokens compiles against `billing-api` (`Resolve`, `OpenIntent`, `TeamMembership` change signature in 41) and migrates billing in its harness. |
| O10 | mod-users 6 to 8, mod-authz 12 to 14, mod-billing 40 to 41 and mod-audit 20 merge before mod-tokens 31 starts. | tokens E3 | `make test.compose` builds the whole app and asserts mod-audit rows. |
| O11 | mod-users 6 to 8 and mod-authz 12 to 14 merge before mod-repos 70 starts; mod-tasks 60 merges before mod-repos 70 tasks `003` and `007`; mod-audit 20 merges before mod-repos 70 task `007`. | repos H1, H2 | mod-repos compiles against mod-authz 14's gate and step-up names and wraps mod-users' merged engine; pull-request creation uses `tasksdb.CreateTaskParams`; its audit test applies the real `0400_audit_log.sql`. |
| O12 | mod-users 6 to 8, mod-authz 12 to 14 and mod-audit 20 merge before app-mfmanager 80 starts. | mfmanager E1 | Nearly every `api/` package compiles against symbols those phases add or remove. |
| O13 | mod-users 9 and mod-core 2 merge before app-mfmanager 81 starts. | mfmanager E3 | The GUI composes users-gui's phase 9 components and core-gui's per-tab api-client. |
| O14 | mod-users 8 merges before mod-authz 16, mod-audit 22 and mod-workflows 52 start; mod-authz 13 merges before mod-workflows 52 starts. | authz H7; audit E6; workflows H4 | Their stand-in re-checks and the op-vocabulary sweep need mod-users' merged engine and session emitters. |
| O15 | Every participant's final phase (users 11, authz 16, audit 22, tokens 33, billing 43, workflows 52, tasks 62, repos 73, mfmanager 84) merges before mod-core 5 starts; so does mod-core 4. | every plan; core phase 5 | mod-core's coordinating scan checks each participant's drift-scan task and consumes the reports; task 003 closes `ygkL`, `rHzV` and `Uure`. |
| O16 | mod-core 1 task `004-apiresp-action-required-error` merges before mod-users 6 tasks `005-sessions-and-auth-routes` and `007-self-service-and-principals` start, and before mod-authz 14 starts (its step-up work in task `002-scoped-grant-service-and-http`). O1 already implies it, because the task is in mod-core phase 1; it is listed so consuming tasks can cite it. | core decision D29 (followup `Uure`); users U-X13, U8, U14; authz A20 | mod-users' step-up refusals and mod-authz's `ErrStepUpRequired` are built with `apiresp.ActionRequired`, which `WriteError` renders as the `users.step_up_required` action. mod-users 8's engine assurance gate uses it too. |

Soft constraints (recommended, not blocking):

- mod-tasks 60 runs after mod-authz 14 merges, so its stand-in grant columns can be checked against
  the delivered ones [tasks soft; authz interleaving step 8].
- app-mfmanager 80's managed-mode suites that compose mod-tasks and mod-tags migrations stay red until
  mod-tasks 60 merges and mod-tags followup `KgJI` (non-federated) is done; phase 80 task 007 reports
  them [mfmanager risk 4].
- mod-core 4 runs right after mod-core 3, and merges before the downstream `doc-updates` phases start
  (see C2).
- mod-repos may start phase 70 tasks `001`, `002` and `005` early, after mod-core 1 to 3 and mod-authz
  13 only; tasks `003`, `004`, `006` and `007` keep O11 [repos interleaving note].

## Master sequence

Stages are earliest-start groups. Every item in a stage may run in parallel with the other items of
that stage and with any earlier item still in progress, subject to the deadlines above.

| Stage | Runs | Starts when |
|---|---|---|
| 0 | Manager pre-work: [sibling links repointed](#sibling-link-repointing) and the [concurrent plans](#external-sequencing) ordered (mod-workflows `assignee-display-name` merged before mod-workflows 50, or deferred). | Before any task. |
| 1 | **mod-core 1 → 2 → 3** (sequential). Phase 1 includes task `004-apiresp-action-required-error` (O16). | Immediately. |
| 2 | mod-core 4; **mod-authz 12**; **mod-audit 20**; mod-users 6 (start); mod-workflows 50. | mod-core 3 merged. |
| 3 | **mod-authz 13** (after 12); mod-audit 21 (after 20); mod-workflows 51 (after 50). mod-users 6 continues. | Per item. |
| 4 | **mod-authz 14** (after 13), with tasks 002 and 004 first so O5 is met early; mod-users 6 closes once mod-authz 12, 13 and mod-audit 20 have merged; mod-billing 40 (after mod-users 6 and mod-authz 13); mod-tasks 60 (recommended after mod-authz 14). | Per item. |
| 5 | **mod-users 7** (task 003 after O5); mod-authz 15 (after 14); mod-tasks 61 → 62. | mod-users 6 merged. |
| 6 | **mod-users 8**. | mod-users 7 merged. |
| 7 | mod-users 9; **mod-billing 41**; mod-repos 70; app-mfmanager 80; mod-authz 16; mod-audit 22; mod-workflows 52. | mod-users 8 merged, plus each item's own deadline (O8, O11, O12, O14). |
| 8 | mod-users 10 → 11; **mod-tokens 30**; mod-billing 42 → 43; mod-repos 71 → 72 → 73; app-mfmanager 81 (after mod-users 9) → 82 → 83 → 84. | mod-billing 41 merged for mod-tokens 30; per item otherwise. |
| 9 | mod-tokens 31 → 32 → 33 (32 may run alongside a blocked 31, per tokens' overview). | mod-tokens 30 merged and O10 met. |
| 10 | **mod-core 5** (tasks 001 and 002 in parallel, then 003). | O15 met. |

**Critical path.** mod-core 1 → 2 → 3 → mod-authz 12 → 13 → 14 (tasks 002, 004) → mod-users 7 → 8 →
mod-billing 41 → mod-tokens 30 → 31 → 32 → 33 → mod-core 5. A near-critical second chain is mod-users
8 → app-mfmanager 80 (ten tasks) → 81 (also after mod-users 9) → 82 → 83 → 84. Any slip in mod-authz
13 or 14 delays both chains, so mod-authz 12 to 14 deserve dispatch priority right after mod-core 3.

**Parallel-eligible groups.**

- Right after mod-core 3: mod-authz 12, mod-audit 20, mod-core 4, mod-workflows 50 and the start of
  mod-users 6. None depend on each other.
- mod-workflows 50 to 51 and mod-tasks 60 to 62 need only mod-core 1 to 3 at build level. They can run
  any time after stage 1, except that workflows 52 waits for O14.
- After mod-users 8: mod-users 9, mod-billing 41, mod-repos 70, app-mfmanager 80 and the three
  stand-in or sweep finals (authz 16, audit 22, workflows 52) are mutually independent.
- All `doc-updates` phases (10, 15, 21, 32, 42, 51, 61, 72, 83) run alongside other projects' code
  phases once their own code phases merge.

## Sibling-link repointing

Every consuming module resolves its siblings by relative path. `api/go.mod` and `model/go.mod` use
`replace github.com/moduleforge/<x> => ../../<sibling>/...`, and the `model/Makefile` compose
targets read sibling migrations the same way. From a task worktree
(`<repo>/worktrees/<task>/api`) that path lands on the symlink `<repo>/worktrees/<sibling>`. From
the plan worktree (`<repo>/worktrees/plan/identity-model-impl/api`) it lands on
`<repo>/worktrees/plan/<sibling>`. Both symlinks currently point at the sibling's **main checkout**
in every participant (checked 2026-10-18), and that checkout does not carry this plan's changes
until close-out.

**Requirement.** While the plan runs, every sibling a participant resolves must point at that
sibling's plan worktree, `/Users/zane/playground/moduleforge/<sibling>/worktrees/plan/identity-model-impl`.
That covers both the `worktrees/<sibling>` link (task worktrees) and the `worktrees/plan/<sibling>`
link (the plan worktree, used by phase gates and verification). `scripts/link-siblings.sh` links
`<current worktree's parent>/<sibling>` to `$MODULEFORGE_SIBLINGS_DIR/<sibling>`, which defaults to
the aggregate directory `/Users/zane/playground/moduleforge`. The supported way to repoint is:

1. Create a scratch staging directory that holds one symlink per sibling,
   `<sibling> -> /Users/zane/playground/moduleforge/<sibling>/worktrees/plan/identity-model-impl`.
2. Run `MODULEFORGE_SIBLINGS_DIR=<staging> scripts/link-siblings.sh` once from any task worktree of
   the participant (this rewrites `worktrees/<sibling>`) and once from its plan worktree (this
   rewrites `worktrees/plan/<sibling>`).
3. Never commit a link. Restore the defaults (run the script without the variable) after the
   participant's branches have merged at close-out.

The links are **shared**: every worktree of that repository at the same depth sees the change,
including worktrees of unrelated plans. Repoint once per participant for the duration of this plan,
not per task, and order the participant's other active plans around it, as
[External sequencing](#external-sequencing) lists. Each task report states how the links resolved,
as every participant plan already requires.

Siblings to repoint, per participant (from `scripts/link-siblings.sh` and the `go.mod` replaces):

| Participant | Siblings that must point at plan worktrees | Other notes |
|---|---|---|
| mod-core | none | mod-core is the root. Its `gui/` must be built in its plan worktree (`bun run build`) before any sibling GUI build. |
| mod-users | mod-core, mod-authz, mod-audit | Its bun workspace member `../mod-core/gui` must also resolve to mod-core's plan worktree. `mfgen` stays on its main checkout (not federated). |
| mod-authz | mod-core | |
| mod-audit | mod-core | |
| mod-tokens | mod-core, mod-users, mod-authz, mod-billing, mod-audit | |
| mod-billing | mod-core, mod-users, mod-authz, mod-audit | mod-audit is needed because `mod-users/api` requires `audit-api` (its `test-compose.sh` adds the replace). |
| mod-workflows | mod-core | |
| mod-tasks | mod-core | |
| mod-repos | mod-core, mod-authz, mod-tasks, mod-users | Its audit integration helper finds mod-audit through the aggregate directory; phase 70 task 007 adds an override that must name mod-audit's plan worktree. |
| app-mfmanager | mod-core, mod-users, mod-authz, mod-audit, mod-tasks | `mod-tags` and `mfgen` are not federated and stay on their main checkouts. The `.gui-siblings/` copies must be refreshed from the plan worktrees. |

Only merged work is visible through a link: a sibling task's commits reach the sibling's plan
worktree only when that task merges into the sibling's plan branch. A downstream task must not
start on the strength of an upstream task that is done but unmerged.

## External sequencing

Concurrent plans in participant repositories, and manager handoffs, that the federated order
depends on:

| Item | Required order | Source |
|---|---|---|
| mod-authz plan `owned-groups-member-filter` | This identity plan runs first. `owned-groups-member-filter` does **not** run before mod-authz 12; its phase 2 is subsumed by mod-authz A14. After this plan merges, that plan is revisited and re-planned from scratch: its phase-1 member filtering is re-evaluated against the new profile-only actor-group model. | authz risk 2; owner decision (replaces the earlier "run its phase 1 before mod-authz 12") |
| mod-workflows plan `failure-kind-payload-size` | Independent; may run at any time. | workflows risk 2 |
| mod-workflows plan `assignee-display-name` | Run and merge it **before** mod-workflows 50 starts: it is small and narrower than the identity rewrite of the same code. If it has not started when mod-workflows 50 is due, defer it and re-plan it after this plan closes. Never interleave it with mod-workflows 50 to 52. | workflows H5; owner decision |
| app-mfmanager plans `group-revoke-ancestry` and `mfmanager-conformance` | Merge both before app-mfmanager 80 starts. They may run in parallel with the upstream phases (mod-core, mod-users, mod-authz, mod-audit) meanwhile. | mfmanager E2; owner decision |
| app-mfmanager plans `mfmanager-postgres-disk` and `seccomp-ioctl-mask-fix` | Not assessed by the participant planners. Treat both as independent, unless an inspection at the start of app-mfmanager 80 shows overlap with the packages app-mfmanager's identity plan lists. Read-only look on 2026-10-18 (below the table). | owner decision; mod-core read-only inspection |
| mod-audit op vocabulary (mod-audit API surface 2.2) | Must reach mod-users 6 task `005-sessions-and-auth-routes`, mod-users 8 task `003-impersonation-sessions` and every other emitting task before they run. mod-users' reconciliation pass writes it into its plan (U21, API surface 10.1), so the manager only confirms it is merged on mod-users' plan branch. | audit E4; users U21 |
| mfgen (not federated) | Must compose mod-users' new manifest before mod-tokens 31 and mod-billing 41's `make test.compose`. | tokens E3 |

What the 2026-10-18 read-only look at the two unassessed app-mfmanager plans found (their plan
worktrees under `/Users/zane/playground/moduleforge/app-mfmanager/worktrees/plan/`):

- **`seccomp-ioctl-mask-fix`**: all five tasks are done on its plan branch (phase 1 and two
  remediation rounds); it had not been closed out to `main`. It touches
  `api/engine/seccomp_app_container_profile.json`, `api/engine/seccomp.go`, the seccomp unit and
  integration tests, and `docs/architecture/app-storage-and-host-ports.md`. app-mfmanager 80 tasks
  003, 005 and 008 edit other files in the same `api/engine` package (deployment authorization,
  `aws_env.go` and the other provider environments, the session secret). There is no named-file
  overlap, so a merge conflict is unlikely. Close it out before app-mfmanager 80 if convenient.
- **`mfmanager-postgres-disk`**: not started. Its own hard precondition is that the
  `platform-app-capabilities` plan is merged to `main`. It touches infrastructure only:
  `deploy/aws/tofu/*`, `deploy/aws/cloud-init/*`, `deploy/aws/scripts/fetch-secrets.sh`,
  `deploy/aws/README.md` and `deploy/prod/` (`docker-compose*.yml`, `README.md`). No `api/` package
  overlaps. Possible textual overlap: app-mfmanager 80 task `009-recompose-manifests-and-server`
  edits `deploy/local/*`, `deploy/prod/*` and the cloud provider environment templates (removing
  `JWT_ALG`, `AUTH_ADMIN_ROLE` and `AUTH_REQUIRE_STEP_UP`, adding `JWT_SIGNING_KEY`), and phase 83
  edits `deploy/README.md`. If both plans are active when app-mfmanager 80 task 009 starts,
  check `deploy/prod/` and the secret-fetching script for conflicts at that point.

## Contradictions and near-cycles

No dependency cycle exists among the ten plans' hard constraints. The edges were checked in both
directions for every pair that has one. Each candidate cycle stops at a notes-only dependency:

- **mod-users and mod-authz.** mod-users 6 closes after mod-authz 13. mod-users 7 task 003 waits for
  mod-authz 14 task 004, and mod-authz 16 waits for mod-users 8. mod-authz 12 to 14 depend on
  mod-users' binding **notes** only (the stand-in mirrors mod-users API surface 6.2, and the
  `CollaboratorGate` interface matches mod-users' signature structurally). They do not depend on
  merged mod-users code.
- **mod-billing and mod-tokens.** mod-tokens 30 waits for mod-billing 41. Nothing in mod-billing
  builds or composes mod-tokens: its compose app migrates core, users, authz and billing only.
- **mod-users and mod-billing.** mod-billing 41 waits for mod-users 7 and 8. mod-users never imports
  mod-billing, and its personal-party tests use `ProfileService.InviteInTx`, not billing.

The plans' stated orders and facts disagree in these places. Each has a proposed resolution.
mod-users, mod-tokens and mod-billing had uncommitted reconciliation edits in their plan worktrees
when this note was written (mod-users decisions U21 to U28 in particular). Rows C1 and C3 to C6 cite
those edits; the manager confirms they are committed before relying on them.

| # | Contradiction | Plans | Proposed resolution |
|---|---|---|---|
| C1 | mod-users' committed overview says mod-authz's schema phase must run "before phase 8". mod-authz H3 says mod-authz 13 must merge before mod-users 6 **closes**. | mod-users order 4 (committed text); mod-authz H3 and risk 1 | Adopt mod-authz H3 (O3). It is strictly stronger and is the true requirement: mod-users 6's gate runs `setup.ApplyFuncs`, which fails on the old mod-authz schema once mod-core 3 lands. mod-users' reconciliation pass adopts it as U27 (constraint U-X4). |
| C2 | mod-core's plan (decision D15, phase-4 summary, overview) has mod-core 4 run before any other participant. mod-authz, mod-users and mod-workflows let it run in parallel with what follows. | mod-core; mod-authz interleaving step 1; mod-users' reconciled interleaving step 1 (its committed text had phase 4 first); workflows placement | mod-core 4 is not a build or schema prerequisite of any participant: the binding contract is the API surface note plus the ADR rewritten in mod-core 1. Run it right after mod-core 3, in parallel with stage 2. Require it to merge before the downstream `doc-updates` phases (soft) and before mod-core 5 (hard, O15). mod-core's overview, phase summary and decision D15 are aligned to this. |
| C3 | Resolution (b) and mod-users API surface section 10 say mod-billing calls `EnsurePersonalParty` "in the same transaction" as plan creation. mod-billing B6 commits it in its **own** transaction before authorizing. | mod-core ADR task; mod-users §10; mod-billing B6 | Adopt B6. mod-users' production `Authorizer` reads grants through its own pool, so a grant in the caller's uncommitted transaction is invisible to the next `Authorize`. `EnsurePersonalParty(ctx, tx)` is transaction-parameterized and idempotent, so its signature needs no change. mod-core's ADR task records B6 in resolution (b) (decision D22). mod-users' reconciliation pass documents the commit-first pattern and adds a test (U28). It leaves one open question for the manager: whether to also offer an `EnsurePersonalPartyCommitted` variant (mod-users recommends no). |
| C4 | mod-users' committed API surface section 10 says seats are created with `ProfileService.InviteInTx`. mod-billing B9 needs a trusted `ProfileService.AdmitInTx` and makes it a hard prerequisite of mod-billing 41 (O8). | mod-users §10; mod-billing B9, E2, risk 1 | Add `AdmitInTx` to mod-users phase 7. mod-users' reconciliation pass does this as new task `007-trusted-profile-admission` (U22), which merges before mod-users 7 closes, so O8 needs no fallback. |
| C5 | mod-tokens' decisions note says "the manager is adding" a transaction-scoped `usersservice.ReadPrincipalSummaries` to mod-users phase 6, but mod-users' committed plan had no task for it. | mod-tokens T16, flag 1; mod-users plan | Add it to mod-users 6, with `DirectoryService.PrincipalSummaries` delegating to it. mod-users' reconciliation pass folds it into task `007-self-service-and-principals` (U23), so mod-tokens 30 takes its primary path; the T16 fallback remains only if it is absent when mod-tokens 30 task 002 starts. |
| C6 | app-mfmanager M8 needs a trusted OIDC-link helper. mod-users' committed plan had none. | mfmanager M8, risk 5 | Add it to mod-users 6. mod-users' reconciliation pass adds `CredentialService.LinkOIDCInTx` to task `004-users-identifiers-credentials-challenges` (U24), so app-mfmanager 80 task 006 needs no `usersdb` fallback. |
| C7 | The ADR counts "13" mod-billing and mod-tokens foreign keys. mod-tokens counts six of its own, mod-billing eight, so the total is 14. mod-billing's decisions note also says mod-tokens owns "the other five". | ADR; mod-tokens flag 3; mod-billing "What actually changes" | 14 is correct (6 + 8, each confirmed against code by its owner); mod-tokens owns six, not five. mod-core's ADR task corrects the ADR and the mapping note. The stray "five" is being fixed in the mod-billing plan itself, so no relay to mod-billing 42 or 43 is needed. |
| C8 | ADR sentences that other plans' binding decisions contradict: the self-owned person in resolution (b) (mod-users U1); "`manage` on that party's profiles" (U2 widens it to `target_type_id` NULL); liveness and the party `min_acr` inside the authorization prelude (U5: once per request in the authentication middleware); the `auth_challenges` kinds (U7 adds `login_handoff`); "the rest re-key to the principal" (mod-tokens T1 and mod-billing B15: actor columns re-key to profiles); the mod-tokens relay `sub` = principal uuid (T9: the pseudonymous subject stays). | ADR; mod-users; mod-tokens; mod-billing | All are aligned in the ADR by mod-core phase 1 task `001-record-adr-resolved-decisions`, before any participant codes against the ADR, and recorded as decisions D21 to D26 in [decisions and resolutions](./decisions-and-resolutions.md). |
| C9 | mod-authz A20, mod-repos R11 and mod-workflows risk 5 render step-up refusals as the action `users.step_up_required` (409). mod-core's `apiresp` had no generic action-required error, so a step-up refusal raised by the engine inside another module's service would reach clients as a plain 409, 403 or 500. mod-core followup `Uure` records it. | mod-authz A20, risk 4; mod-repos R11; mod-workflows risk 5; mod-users U8, U14, U-X13 | **Resolved: folded into the plan** (owner decision; core decision D29). New mod-core phase 1 task `004-apiresp-action-required-error`, ordered before the phase-closing task `003-authz-contract`, adds `apiresp.ActionRequired` and `*apiresp.ActionRequiredError`, which `WriteError` renders as the action envelope (API surface 7.9). mod-authz 14 builds `ErrStepUpRequired` with it in place of its own rendering, and mod-users 6 and 8 return it for every step-up refusal (deadline O16). mod-core 5 task 003 closes `Uure`. Residual risk for mod-users: its engine runs the assurance gate before the grant arms (mod-users API surface 6.2), so an actor with a stale session but no grant gets the 409 step-up action for an existing target, while `entity.AuthorizeResolve` answers 403 for a missing one. That is an existence signal. It existed before as a plain 409 as well. mod-users can close it by evaluating the gate only after an arm permits; mod-core's `AuthorizeResolve` is unchanged. |
| C10 | `core_is_operator_profile` returns true for the anonymous system actor's profile. mod-authz A11 excludes it explicitly in its triggers. mod-core followup `O75M` asks mod-core to exclude it in the function. | mod-authz A11, risk 5; mod-core API surface 4 | Compatible as planned, because mod-authz's explicit check runs first. **Decided: `O75M` stays an open followup, not in this plan** (owner decision). The API surface note is unchanged; mod-core 5 task 003 reports it as still open. |
| C11 | mod-repos H2 leaves "mod-tasks' schema/contract phase" for the manager to confirm. | mod-repos H2 | It is mod-tasks 60, which holds both the schema (task 001) and the contract (task 002) (O11). |
| C12 | mod-core's field-crypto key rotation emits audit op `rotate`, which mod-audit's `op` CHECK rejects under the `propagate` policy (mod-audit followup `DUf7`). No plan changes either side. | mod-audit 22 task 002; mod-core | Pre-existing and outside the identity model. mod-audit 22's sweep reports it against `DUf7`. No ordering impact. |
| C13 | mod-tokens' notes (R3, R4, T13) consume mod-billing's context-keyed `IsTeamManager(ctx, db, team)` and `ListCurrentSeatHolders(ctx, db, team) ([]SeatHolder, error)` (mod-billing B8). mod-billing B28 additionally added profile-keyed `IsDerivedManager` and `ListCurrentSeatHoldersFor` for mod-tokens, and assumed the Authorizer can evaluate a grant for an explicit profile. | mod-tokens T13, R3, R4; mod-billing B8, B28 | **Resolved: B28's profile-keyed forms are dropped** (owner decision), and with them B28's halt-on-assumption risk in mod-billing 41 task 004. mod-tokens uses the context-keyed `IsTeamManager` and `ListCurrentSeatHolders`; mod-billing 41 must merge with exactly those names, which mod-tokens 30's compile-time assertions use. |

## Manager decisions

The owner's review of this plan settled these requests:

1. **mod-billing B6, commit-first personal party (C3): accepted.** `EnsurePersonalParty` commits in
   its own transaction before the purchase is authorized (D22). No committed variant
   (`EnsurePersonalPartyCommitted`) was requested; mod-users recommends none.
2. **mod-repos SSH refusals: accepted.** mod-repos R14 (a key not authorized for the owning party
   stays inside the uniform SSH refusal, logged at debug level only) and R15 (no anonymous fallback
   on SSH, even for public fetches) stand as planned.
3. **Per-module SQLSTATE ranges: accepted** (D27).
4. **`Uure` folded in (C9)**, as mod-core phase 1 task `004-apiresp-action-required-error` (D29,
   O16).
5. **`O75M` left open (C10)**, outside this plan.
6. **mod-billing B28's profile-keyed forms dropped (C13).**
7. **The "other five" wording (C7)** is being fixed in the mod-billing plan.

Still open: confirm that mod-users' reconciliation edits (U21 to U28, task
`007-trusted-profile-admission`) are committed on its plan branch. If they are not, O8 waits on a
decision about `AdmitInTx` (C4), and mod-tokens 30 and app-mfmanager 80 fall back as C5 and C6
describe.
