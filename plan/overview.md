# Identity Model Implementation: Mod-Core

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This is mod-core's share of the federated plan `identity-model-impl`, which implements the accepted
identity ADR (`docs/architecture/identity-model.md`) across ten projects. mod-core is the lead
project and the dependency root: it owns the entity type tree, the ownership rules, the operation
context and the authorization contract the other nine participants build on (mod-users, mod-authz,
mod-audit, mod-tokens, mod-billing, mod-workflows, mod-tasks, mod-repos, app-mfmanager).

### What must change in mod-core

1. **Entity type tree and baseline schema** (`model/migrations/0001_baseline.sql`, edited in
   place, no new migration files): abstract `principal` with `user` (type only), `service_account`
   and `system_actor` (moved into mod-core, with `core_ensure_system_actor`); the `profile` type and
   table, the only authority subject; `organization` with a `legal_form` CHECK replacing
   `corporation`; natural persons as ordinary parties that are no longer self-owned;
   `entities.created_by_profile_id`; the generalized owner-domain trigger replacing MF002 and
   subsuming the planned service-account rule and mod-users' `entities_no_system_actor_owner`;
   `platform_settings` with a race-free operator-party claim; `profile_policy_confirmations`;
   `apps.invite_only`.
2. **Core Go API**: `opctx.AuthContext` replacing the actor and sudo accessors;
   `authz.AuthorizeTypeIn`; SQLSTATE helpers in `api/types`; entity types; an ownership-aware
   `service.CreateEntity`; organization, natural-person, service-account and system-actor services;
   HTTP routes, OpenAPI, module manifest and GUI; and a shared `apiresp` action-required error
   (`apiresp.ActionRequired`) that `WriteError` renders as the action envelope, so step-up
   refusals reach clients as actions from any module (followup `Uure`, folded in at the owner's
   review).
3. **Access-function generator**: owned-scope grants with `include_subtypes`, and the
   per-operation own arm restricted to users' personal profiles (mod-core's share of followup
   `rHzV`).
4. **Documentation**: `entity-ownership.md`, `AGENTS.md`, the other architecture and repository
   docs, and the ADR's "Points to settle" section rewritten to the resolved decisions (with
   party-level `invite_only` removed).
5. **Closure**: mod-core's slice of the documentation drift scan, a cross-project coordinating
   scan, and the removal of followups `ygkL`, `rHzV` and `Uure` with `resolved_by` after merge.

### What must not change

- The type-entity model, the sentinel `type` root, the `types` append-only rules, the managed-mode
  `public` precondition and the search-path pinning rule (extended to the new functions, not
  relaxed).
- The `accessible_<slug>_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])` signature.
- The HTTP error order (401, 400, 403, 404/409), masked lookups, and "internal ids never leave the
  process".
- Field encryption and key rotation behavior.

### Hard constraints

- No production release: edit the baseline directly; no incremental migrations, no backward
  compatibility, no data migration. Refactor size is not a constraint.
- Every mod-core phase ends with `make build`, `make test`, `cd api && make lint`,
  `cd model && make verify`, and the integration suites green.
- `created_by_profile_id` is never an authority input; `owner_id` stays immutable.

### Success criteria

- Every DB invariant the ADR assigns to mod-core holds whatever the writer, proven by integration
  tests; every mod-core service-layer rule is proven by service tests.
- The contract in [the mod-core API surface](./notes/mod-core-api-surface.md) is implemented with
  the names it fixes, so the other participants' plans hold.
- mod-core's docs describe the new model; the ADR's open points read as decisions.
- Every row of [the migration note mapping](./notes/migration-note-mapping.md) is delivered by its
  owning project, and `ygkL`, `rHzV` and `Uure` are closed.

### Planning notes

- [The mod-core API surface](./notes/mod-core-api-surface.md): the binding contract for later
  participants (tables, triggers, functions, SQLSTATE codes, queries, Go packages, HTTP, GUI).
- [Decisions and resolutions](./notes/decisions-and-resolutions.md): the adopted resolutions of the
  ADR's points to settle, decisions D1 to D20 with reasons, decisions D21 to D28 adopted from the
  other participants' planning passes, decision D29 from the owner's review, components confirmed to belong to other projects, and
  coordination risks.
- [Migration note mapping](./notes/migration-note-mapping.md): each ADR impact note mapped to its
  owner and mod-core phase.
- [Work packages](./notes/work-packages.md): files, tests, suggested task boundaries and tiers for
  the phase-decomposition agents.
- [Execution order](./notes/execution-order.md): the one master cross-project execution order for
  all ten plans, with every hard merge deadline, the parallel-eligible groups, the sibling-link
  repointing requirement, and the contradictions found between the plans with their proposed
  resolutions.

## Current status

Planning complete. No phase has started. Phases 1 to 5 are registered with their tasks.

Execution order is **not** the global phase-number order, and the
[master execution order](./notes/execution-order.md) governs it across all ten plans. mod-core's
phases 1 to 3 run first, before any other participant, because every other project compiles against
their output. Phase 4 runs right after phase 3 and may overlap the first downstream phases (it is no
participant's build prerequisite); it must merge before phase 5. Phase 5 runs last, only after every
other participant has completed its final phase (including its own drift-scan slice).
Pre-condition for cross-project work: sibling projects resolve `../../mod-core` to mod-core's main
checkout through symlinks, so downstream tasks will not see this plan's mod-core changes until those
links point at mod-core's plan worktree or the plan is merged. The
[sibling-link repointing requirement](./notes/execution-order.md#sibling-link-repointing) states
how every participant repoints them.

**Concurrent plans.** Other plans active in participant repositories are ordered around this one,
as the [external sequencing](./notes/execution-order.md#external-sequencing) table records. This
identity plan runs first. mod-authz's `owned-groups-member-filter` does not run before mod-authz 12;
its phase 2 is subsumed by mod-authz A14, and the plan is re-planned from scratch after this plan
merges, against the profile-only actor-group model. mod-workflows' `failure-kind-payload-size` is
independent. mod-workflows' `assignee-display-name` merges before mod-workflows 50 starts, or is
deferred and re-planned afterwards. app-mfmanager's `group-revoke-ancestry` and
`mfmanager-conformance` merge before app-mfmanager 80 and may run in parallel with the upstream
phases. app-mfmanager's `mfmanager-postgres-disk` and `seccomp-ioctl-mask-fix` are treated as
independent unless a check at the start of app-mfmanager 80 shows overlap; a read-only look found
no `api/` file overlap, only possible textual overlap in `deploy/prod/`.

The procedure's architectural-implications `doc-updates` phase is already registered as phase 4,
before the final phase. A re-invocation of the planning procedure must add its
`update-architecture-docs` task to that phase rather than registering a second, trailing
`doc-updates` phase.

## Overview

| # | Phase | Summary | Depends on |
|---|---|---|---|
| 1 | [Auth Context and Authorization Contract](./phases/auth-context-and-authz-contract.md) | `opctx.AuthContext`, `authz.AuthorizeTypeIn`, anonymous-aware 401 gate; the shared `apiresp` action-required error; the ADR's points to settle rewritten as decisions. Go-only. | none |
| 2 | [Identity Schema and Entity Services](./phases/identity-schema-and-entity-services.md) | Baseline schema rewrite, queries, SQLSTATE helpers, entity types, services, HTTP, OpenAPI, manifest, GUI, and the DB- and service-level invariant tests. | 1 |
| 3 | [Access Function Generator](./phases/access-function-generator.md) | Owned-scope and per-operation own arms in the generated list functions, with parity tests against stand-in grant tables. | 1, 2 |
| 4 | [Documentation Updates](./phases/doc-updates.md) | Architecture docs (`entity-ownership.md` and others) and repository docs brought current. | 1 to 3 |
| 5 | [Identity Final Coordination](./phases/identity-final-coordination.md) | mod-core drift-scan slice, cross-project coordinating scan, ADR marked implemented, `ygkL`, `rHzV` and `Uure` closed. | 4, and every other participant's final phase |
| 11 | [mod-core remediation: identity engine proof](./phases/identity-engine-proof-remediation.md) | Fixes for the mod-core gaps mod-users' identity-engine proof found: impersonation session invariant, operator-profile availability, service-account app binding docs, doc wording, a module-supplied row filter for the generated access functions, an explicit system-actor marker and contract text, a profile row-lock query, a trusted organization `CreateInTx` and a policy-confirmation index. | 1 to 4, mod-users' phase 8 findings |

Phases 6 to 10 are finding-evaluation remediation rounds added at gates.

Within phase 1, the ADR task (001) is parallel with the code tasks. The `apiresp` action-required
error task (004) is independent of the others and is ordered before the phase-closing authz-contract
task (003), which depends on tasks 002 and 004. Within phase 2, the schema task comes
first and the queries task second; the service, organization, service-account and GUI work can then
run in parallel; the invariant test suites close the phase. Phase 3 is sequential. Phase 4's two
tasks are parallel. Phase 5's scans precede the followup closure. The
[work packages](./notes/work-packages.md) note gives the suggested task boundaries.

Phase 11 runs **before** phase 5's pending tasks 002 and 003, which must stay last (after every
participant finishes). Phase 11 is an ordinary phase numbered above 5, so the default selection
(lowest-numbered phase with a pending task) would pick phase 5 first: run phase 11 by naming it
explicitly. Phase 11's seven tasks are sequential, in task order: tasks 001 and 006 share
`api/opctx/opctx.go` and `api/authz/authz.go`, task 006 builds on task 005's hook, and tasks 002 and
007 both edit `model/migrations/0001_baseline.sql`.
