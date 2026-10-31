# Identity Schema and Entity Services

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Goals

Rewrite mod-core's baseline schema into the ADR's entity type tree and invariants, and carry the
change through every mod-core layer that consumes it (generated queries, Go entity types, services,
HTTP routes, OpenAPI, module manifest, GUI), so the phase ends with mod-core building and its DB-
and service-level invariants proven by tests. Schema and services share one phase because the
generated `coredb` API changes break `api/` until the services are adapted; splitting them would
leave a phase boundary red. It follows the authorization-contract phase because the new create
paths authorize with `AuthorizeTypeIn` and stamp the creator from `opctx.AuthContext`. Every other
participant consumes this phase's tables, functions, SQLSTATE codes and Go API.

## Inputs

- The previous phase's `opctx.AuthContext` and `authz.AuthorizeTypeIn`.
- The ADR's "Type tree", "Data model", "Ownership and created-by", "Machine principals, system
  actors, guests and apps", "Organizations" and "Invariants: database versus service layer".
- Sections 1 to 7 of [the API surface](../notes/mod-core-api-surface.md) (binding names) and
  decisions D1 to D4, D9 to D14, D17, D19, D20 in [decisions and resolutions](../notes/decisions-and-resolutions.md).
- Existing code: `model/migrations/0001_baseline.sql`, `model/queries/`, `model/db/`, `api/types/`,
  `api/entity/`, `api/service/`, `api/httpapi/`, `api/openapi.fragment.yaml`,
  `moduleforge.module.yaml`, `gui/src/`.
- mod-users' current `system_actor` seed and `entities_no_system_actor_owner`
  (`mod-users/model/migrations/sql/0100_baseline.sql`), as the reference for what mod-core takes
  over (mod-users deletes its copies in its own phases).

## Outputs

- `0001_baseline.sql` defining: the type tree (`principal`, `user`, `service_account`,
  `system_actor`, `profile`, `organization`); `principals`, `service_accounts` (rewritten),
  `system_actors`, `profiles`, `organizations` (replacing `corporations`), `platform_settings`,
  `profile_policy_confirmations`; `entities.created_by_profile_id`; `apps.invite_only`; the
  generalized owner-domain trigger (MF003) replacing MF002; profile invariants (MF004); platform
  settings invariants (MF005); `core_create_entity(type, owner, created_by)`,
  `core_ensure_system_actor`, `is_profile`, `profile_ownership_subject`, `profile_own_subject`,
  `core_is_operator_profile`, `core_claim_operator_party`; updated access-function stubs; the
  seeded anonymous system actor.
- Regenerated `model/db/` with the queries named in the API surface.
- `api/types` SQLSTATE helpers for MF003, MF004, MF005 (MF002 helpers gone).
- `api/entity` `Organization`, `Principal`, `SystemActor`, `Profile`; `service.EntityView`;
  `service.CreateEntity` with `WithOwner`/`WithoutOwner` and `ResolveOwnershipSubject`;
  `OrganizationService`; ownership-aware natural-person and service-account creation (with
  `CreateServiceAccountInTx`); a system-actor profile lookup helper.
- HTTP: `/v1/entities/organizations`, service-account create with owner/app/profile fields,
  `invite_only` on `/v1/apps`; OpenAPI fragment matching.
- Module manifest and GUI (`OrganizationForm`, `AccountEditor`, per-tab api-client default with
  `credentials: 'omit'`) current.
- Integration tests for every DB invariant mod-core owns and for the mod-core service-layer rules.
- `AGENTS.md`, `README.md` and `model/README.md` rows describing changed code kept current.
- mod-core building, unit and integration tests green.
