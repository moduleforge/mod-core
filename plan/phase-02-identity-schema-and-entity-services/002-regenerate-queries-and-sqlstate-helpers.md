# Regenerate Queries and SQLSTATE Helpers

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Bring `model/queries/` and the sqlc-generated `model/db/` (package `coredb`) in line with the
rewritten baseline, and replace the MF002 SQLSTATE helpers in `api/types` with the MF003, MF004 and
MF005 helpers. Also update the hand-written `coredb.Querier` stubs in the `api/types`, `api/entity`
and `api/display` test packages so those packages keep compiling and passing.

Suggested role: `developer-go` (with `developer-sql` for the query files).

Dependencies: `rewrite-baseline-schema`.

**This task deliberately leaves `api/service`, `api/httpapi`, `api/internal/authztest` and the
`api/authz/setup` test package uncompilable.** `entity-types-and-service-core` restores
`cd api && go build ./...` and compilation of every test package; do not adapt those packages here.

## Requirements

Implement [the API surface note](../notes/mod-core-api-surface.md) section 5 (SQLSTATE contract)
and section 6 (sqlc queries). Query names there are binding; exact column lists are the
implementer's.

1. **Queries** (`model/queries/`):
   - `entities.sql`: `CreateEntity` takes `FundamentalTypeID`, `OwnerID pgtype.Int8`,
     `CreatedByProfileID pgtype.Int8` and calls the three-argument `core_create_entity`;
     `CreateEntityWithOwner` is deleted; `GetEntityByUUID` and `GetEntityByID` also return
     `owner_id` and `created_by_profile_id`.
   - `corporations.sql` becomes `organizations.sql` with `CreateOrganization`,
     `GetOrganizationByEntityID`, `UpdateOrganization`, `UpdateOrganizationTaxIDBlob` over
     `legal_name`, `legal_form`, `jurisdiction`, `registration_number`, `tax_id`.
   - `service_accounts.sql`: `CreateServiceAccount(entity_id, label, app_id)`; every query keyed by
     `entity_id` (the synthetic `id` is gone).
   - `apps.sql`: `InsertApp`, `UpdateApp`, `GetApp*` and `ListApps` carry `invite_only`.
   - New files `principals.sql`, `system_actors.sql`, `profiles.sql`, `platform_settings.sql`,
     `profile_policy_confirmations.sql` with exactly the query names listed in section 6
     (`GetSystemActorBySlug` returns entity id, slug, name and the personal profile id;
     `UpdateProfileStatus` sets `started_at`/`ended_at`/`end_reason` consistently;
     `GetProfileOwnershipSubject`, `GetProfileOwnSubject` and `IsProfile` wrap the SQL functions;
     `ClaimOperatorParty` wraps `core_claim_operator_party`).
2. Run `cd model && make gen`; commit the regenerated `model/db/` (never hand-edit it). Remove
   `model/db/corporations.sql.go`.
3. **`api/types/owner.go` and `owner_test.go`**: delete `NaturalPersonOwnerSQLState` and
   `IsNaturalPersonOwnerError`; add `OwnerDomainSQLState`/`IsOwnerDomainError` (MF003),
   `ProfileInvariantSQLState`/`IsProfileInvariantError` (MF004),
   `PlatformSettingsSQLState`/`IsPlatformSettingsError` (MF005), matched through `pgconn.PgError`
   unwrapping like the existing helpers; unit tests for each (match, wrapped match, non-match, nil).
4. **Test stub Queriers**: update the hand-written `coredb.Querier` stubs in
   `api/types/types_test.go`, `api/entity/resolver_test.go` and `api/display/registry_test.go` to
   the new interface (remove corporation and `CreateEntityWithOwner` methods, add the new ones).
   Replace test fixtures that use the `corporation` slug or a hardcoded type id for it with
   `organization` (type ids in these unit stubs are fixture values, not database ids; keep them
   consistent within each test).
5. **Docs** (decision D16): `AGENTS.md` `types/` and `model/` rows, and replace the MF002
   convention bullet with the owner-domain (MF003) convention; `model/README.md` query list.
6. Do not reuse `MF002` anywhere.

## Validation

- `cd model && make verify` passes; `cd model && make gen` produces no diff when re-run.
- `cd api && go build ./types/... ./entity/... ./display/...` passes and
  `cd api && go test ./types/... ./entity/... ./display/...` passes (unit tests only; the
  `//go:build integration` files in `api/types` import `api/service` and are restored by
  `entity-types-and-service-core` and rewritten by `schema-invariant-integration-tests`).
- `grep -rn "IsNaturalPersonOwnerError\|NaturalPersonOwnerSQLState\|CreateEntityWithOwner\|CreateCorporation" api/types api/entity api/display model`
  returns nothing.
- `ls model/queries` shows `organizations.sql` and the five new query files, and no
  `corporations.sql`.
- The report lists the packages left uncompilable (expected: `api/service`, `api/httpapi`,
  `api/internal/authztest`, `api/authz/setup` tests) and names `entity-types-and-service-core` as
  the restoring task.

## Assumptions

- `rewrite-baseline-schema` has landed and `cd model && make lint` passes.
- Adding methods to `coredb.Querier` breaks hand-written mocks in sibling modules (mod-tasks
  followup `EGGf` records an earlier instance); those modules adapt in their own phases. Do not
  touch sibling repositories.

## References

- [Mod-core API surface](../notes/mod-core-api-surface.md), sections 2, 4, 5, 6.
- [Decisions and resolutions](../notes/decisions-and-resolutions.md), D2, D4, D10, D16.
- `AGENTS.md`, "Code generation (sqlc)" and "Conventions".
- [Work packages](../notes/work-packages.md), package 2.

## Checkpoint hints

- After the query files and `make gen`.
- After `api/types/owner.go` and its tests.
- After the three test stub Queriers and the doc rows.

## Status

- Outcome: succeeded (2026-10-20), with one validation grep not fully clean (see below).
- `cd model && make verify` passes; re-running `make gen` produces no diff. `cd api && go build` and `go test` over `./types/... ./entity/... ./display/...` pass.
- Changed: `model/queries/` (new `organizations.sql`, `principals.sql`, `system_actors.sql`, `profiles.sql`, `platform_settings.sql`, `profile_policy_confirmations.sql`; edited `entities.sql`, `service_accounts.sql`, `apps.sql`; `corporations.sql` removed), regenerated `model/db/`, `api/types/owner.go` and `owner_test.go`, the three test stub Queriers, `AGENTS.md`, `model/README.md`.
- `GetProfileOwnershipSubject` and `GetProfileOwnSubject` select through a LEFT JOIN onto `entities` so sqlc types the NULL-able result as `pgtype.Int8`.
- Validation grep gap: `IsNaturalPersonOwnerError|CreateEntityWithOwner` still match in `api/types/natural_person_owner_integration_test.go` (deleted by `entity-types-and-service-core`) and `model/db/entities_owner_test.go`, `model/db/entities_write_functions_test.go` (rewritten by `schema-invariant-integration-tests`). They are integration-tagged files owned by those tasks and were left untouched.
- Left uncompilable (expected): `api/service`, `api/httpapi`, `api/internal/authztest`, `api/authz/setup` tests, plus the `model/db` test package and the `api/types` integration-tagged files. `entity-types-and-service-core` restores them.
