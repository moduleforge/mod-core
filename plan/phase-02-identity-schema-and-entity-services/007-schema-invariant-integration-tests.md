# Schema Invariant Integration Tests

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Prove every database-level invariant mod-core owns (the DB half of the ADR's "Invariants: database
versus service layer" split) with integration tests against a throwaway Postgres. Tests only; if a
test exposes a defect in `model/migrations/0001_baseline.sql`, fix the baseline in this task and
report the fix explicitly (it changes a contract other projects read).

Suggested role: `developer-go` (with `developer-sql` for reading the triggers).

Dependencies: `entity-types-and-service-core` (the `api/types` integration test package imports
`api/service` and only compiles once that task lands; the `model/db` tests could start after
`regenerate-queries-and-sqlstate-helpers`). Parallel-eligible with `organization-service-and-http`,
`principal-services-and-apps` and `manifest-and-gui`.

## Requirements

Use the throwaway-Postgres recipe in `AGENTS.md` ("Integration tests (throwaway Postgres)") and the
`//go:build integration` convention of the existing files. Resolve type ids by slug; never hardcode
one. Each rejection asserts the specific SQLSTATE (`MF003`, `MF004`, `MF005`, or `23505` with the
named index) through the `api/types` helpers where the test package can import them.

1. **Owner domain** (`MF003`): accepted owners NULL, a `user`, an `organization`, a
   `natural_person`, a self-owned legal entity (`owner_id = id`), a self-owned user (default and
   explicit); rejected owners a profile, a service account, a system actor, an app, a type entity,
   and an actor-group-like stand-in entity; a service account owned by NULL or by itself rejected.
2. **Immutability**: `owner_id` and `created_by_profile_id` cannot change after insert.
3. **Profiles** (`MF004` unless stated): `profiles_one_personal_per_holder` and
   `profiles_one_open_per_holder_party` (`23505`), and rejoining after `ended` allowed; party-profile
   holder must be a `user`; personal-profile status only `active`/`suspended`; every legal and
   illegal status transition, `ended` terminal, `ended_at` set exactly when `ended`; holder and
   party immutable; profile owner equals its ownership subject (`MF003`).
4. **Deferred check**: a service account or system actor without exactly one (personal) profile
   fails at commit; with one, it commits.
5. **Functions**: `core_ensure_system_actor` idempotency (same id, name unchanged) and concurrent
   callers on the same new slug (one row, both get the same id); the seeded `anonymous` actor and
   its active personal profile; `core_claim_operator_party` single winner under concurrency and
   rejection of a non-legal-entity argument; `is_profile`; `profile_ownership_subject` for each
   profile kind (party, user personal, service-account personal, system-actor personal) and
   `MF004` for a non-profile; `profile_own_subject` (holder for a user's personal profile, NULL for
   the rest); `core_is_operator_profile` for each case including "no operator party set".
6. **Platform settings** (`MF005`): `operator_party_id` set-once; DELETE rejected.
7. **Organizations**: `legal_form` CHECK rejects an unknown value; NOT NULL enforced.
8. **Files**: rewrite `model/db/entities_owner_test.go` and
   `model/db/entities_write_functions_test.go` for the three-argument `core_create_entity` and the
   new owner rules; add an owner-domain integration test in `api/types` replacing the deleted
   `natural_person_owner_integration_test.go`; extend
   `api/types/invoker_shadow_integration_test.go` to cover the new STABLE invoker-rights helpers and
   pinned search paths; extend `api/types/type_entities_integration_test.go` for the new type seeds
   (tree shape, abstract/concrete flags, no `corporation`). Add new test files as needed for
   profiles, platform settings and system actors.

## Validation

- Every new and changed integration test passes against the throwaway Postgres, with the commands
  and results in the report: `cd api && CORE_DEV_PG_HOST=127.0.0.1 CORE_DEV_PG_PORT=<port> go test -tags=integration -p 1 -count=1 ./types/...`
  per the `AGENTS.md` recipe, and `cd model && DATABASE_URL=<throwaway url> go test ./db/...`
  (the `model/db` live tests read `DATABASE_URL` and skip when Postgres is unreachable: the report
  must show they ran, not skipped).
- The concurrency tests are deterministic (use explicit transactions and barriers, not sleeps) and
  pass on three consecutive runs (`-count=3`).
- `cd api && make lint` and `cd model && make verify` pass.
- Every numbered requirement above maps to at least one named test; the report lists the mapping.
- If the baseline was changed, `cd model && make lint` passes and the report states the change.

## Assumptions

- `entity-types-and-service-core` has landed; all `api` test packages compile.
- Docker is available for the throwaway Postgres.

## References

- [Mod-core API surface](../notes/mod-core-api-surface.md), sections 2 to 5.
- [Decisions and resolutions](../notes/decisions-and-resolutions.md), D2, D3, D11 to D14, D19.
- [Work packages](../notes/work-packages.md), package 7.
- `docs/architecture/identity-model.md`, "Invariants: database versus service layer".
- `AGENTS.md`, "Integration tests (throwaway Postgres)".

## Checkpoint hints

- After the owner-domain and immutability tests.
- After the profile invariant and deferred-check tests.
- After the SQL function, platform-settings and organization tests.
- After the invoker-shadow and type-entity test extensions.

## Status

Outcome: succeeded (2026-10-20). Baseline `model/migrations/0001_baseline.sql` was not changed; no test exposed a defect in it.

Validation: `cd api && CORE_DEV_PG_HOST=127.0.0.1 CORE_DEV_PG_PORT=<port> go test -tags=integration -p 1 -count=1 ./types/...` passes (60 top-level tests; `-count=3` also passes); `cd model && DATABASE_URL=<throwaway url> go test -v ./db/...` passes with all four tests running (none skipped); `cd api && make lint` and `cd model && make verify` pass. Mutation check: 20 deliberate single-line breaks of the baseline's invariants were each caught by at least one new test (baseline restored afterwards).

Requirement to test mapping (all in `api/types` unless noted):

1. Owner domain: `TestOwnerDomainAccepted`, `TestOwnerDomainRejected`; `model/db`: `TestCreateEntity_OwnerDomain`.
2. Immutability: `TestOwnerAndCreatedByImmutable`; `model/db`: `TestCreateEntity_CreatedByIsStampedAndImmutable`, `TestCreateEntity_SetsOwnerAtInsert`.
3. Profiles: `TestProfileUniqueness`, `TestProfileHolderAndType`, `TestProfilePersonalStatus`, `TestProfileStatusTransitions`, `TestProfileEndedAt`, `TestProfileOwnerIsOwnershipSubject`.
4. Deferred check: `TestMachinePrincipalProfileDeferredCheck`.
5. Functions: `TestEnsureSystemActorIdempotent`, `TestEnsureSystemActorConcurrent`, `TestAnonymousSystemActorSeeded`, `TestClaimOperatorPartySingleWinnerSerialized`, `TestClaimOperatorPartySingleWinnerRace`, `TestClaimOperatorPartyRejections`, `TestIsProfile`, `TestProfileOwnershipSubject`, `TestProfileOwnSubject`, `TestCoreIsOperatorProfile`.
6. Platform settings: `TestPlatformSettingsGuard`.
7. Organizations: `TestOrganizationLegalForm`.
8. Files: `model/db/entities_owner_test.go` and `model/db/entities_write_functions_test.go` rewritten for the three-argument `core_create_entity`; new `api/types/owner_domain_integration_test.go` (replaces the deleted natural-person owner test), `profile_invariants_integration_test.go`, `schema_functions_integration_test.go`, `schema_fixtures_integration_test.go` (shared helpers); `invoker_shadow_integration_test.go` extended (`TestOwnerAndProfileChecksResistTempShadows`, `TestProfileHelpersResistTempShadows`, `TestHelperFunctionAttributes`, widened `TestInvokerFunctionsArePinned`, updated for the new owner rules); `type_entities_integration_test.go` updated (`TestSeededTypeTree`, `TestAbstractSeedTypesCannotBeInstantiated`, eleven-type sentinel check, three-argument `core_create_entity`).

Decisions: concurrency tests use an observed-state barrier (`pg_blocking_pids`) instead of sleeps; committed claim tests reset `platform_settings.operator_party_id` as superuser in cleanup so later tests see the pristine state; one finding filed (the `platform_settings` guard does not intercept TRUNCATE).
