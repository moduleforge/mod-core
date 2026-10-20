# Service-Layer Invariant Tests

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Prove the service-layer half of the ADR's invariant split that lives in mod-core, with integration
tests under `api/service` and `api/httpapi`, and run the full phase gate so the phase ends green.
Tests only; if a test exposes a defect in a service, fix it here and report it.

Suggested role: `developer-go`.

Dependencies: `entity-types-and-service-core`, `organization-service-and-http`,
`principal-services-and-apps`. Parallel-eligible with `adapt-authorization-tests-to-new-schema`.

## Requirements

Use the `//go:build integration` convention and the throwaway-Postgres recipe in `AGENTS.md`;
authorize with the stand-in authorizers in `api/internal/authztest`.

1. **Ownership-subject defaulting** through `service.CreateEntity`: a personal profile of a user
   yields the user; a party profile yields the party; a service account's personal profile yields
   the service account's owner; a system actor's profile yields NULL; `created_by_profile_id` is
   the acting profile in every case.
2. **Explicit owner** (`WithOwner`) requires a prior `AuthorizeTypeIn` on that owner: a caller
   without the type grant on that owner is denied before any write (assert no row was created).
3. **Service accounts**: a creator whose acting profile is not held by a `user` gets
   `ErrForbidden`; a NULL resolved owner is rejected; the entity, principal, service-account row
   and personal profile are created atomically (an injected failure after the entity insert leaves
   no rows); `CreateServiceAccountInTx` with a `service_account` subtype slug works and rejects a
   non-descendant slug.
4. **Natural persons** are owned by the creator's ownership subject, never self.
5. **Error mapping**: MF003 and MF004 surface as `ErrInvalidInput` with fixed text; assert the
   response body (HTTP) and the error string (service) contain no SQL text, constraint names or
   SQLSTATE codes.
6. **Organizations**: create and update validation (`organizations.legal_name_required`,
   `organizations.legal_form_invalid`), `tax_id` round-trip encrypted at rest and labeled `TIN`.
7. **Phase gate**: after the tests pass, run the full gate below and fix or report anything red.

## Validation

- `make build` and `make test` pass at the repository root.
- `cd api && make lint` and `cd model && make verify` pass; `cd model && make lint` passes.
- The full integration suite passes:
  `cd api && CORE_DEV_PG_HOST=127.0.0.1 CORE_DEV_PG_PORT=<port> go test -tags=integration -p 1 -count=1 ./...`
  (if `adapt-authorization-tests-to-new-schema` has not landed yet, report the `api/authz/setup`
  and type-level authorization results as that task's and rerun once it has).
- `grep -rn "TODO(entity-types-and-service-core)\|TODO(organization-service-and-http)\|TODO(principal-services-and-apps)" api`
  returns nothing.
- Every numbered requirement maps to at least one named test; the report lists the mapping.

## Assumptions

- `organization-service-and-http` and `principal-services-and-apps` have landed.
- `adapt-authorization-tests-to-new-schema` may run concurrently.

## References

- [Mod-core API surface](../notes/mod-core-api-surface.md), sections 5, 7.6 and 7.7.
- [Decisions and resolutions](../notes/decisions-and-resolutions.md), D3, D9, D10, D18, D19.
- [Work packages](../notes/work-packages.md), package 8.
- `docs/architecture/identity-model.md`, "Invariants: database versus service layer".

## Checkpoint hints

- After the ownership-defaulting and explicit-owner tests.
- After the service-account, natural-person and organization tests.
- After the full phase gate is green.

## Status

- Outcome: succeeded (2026-10-20). No service defects found; no service code changed.
- Added `api/service/identity_invariants_integration_test.go` and `api/httpapi/identity_invariants_integration_test.go` (both `//go:build integration`).
- Requirement-to-test map: 1 `TestIdentityInvariants_OwnershipSubjectDefaulting`; 2 `TestIdentityInvariants_ExplicitOwnerRequiresPriorTypeAuthorization`, `TestIdentityInvariants_ExplicitOwnerWithoutTypeGrantDenied`; 3 `TestIdentityInvariants_ServiceAccount_CreatorMustBeHeldByUser`, `_NullOwnerRejected`, `_CreateIsAtomic`, `_CreateInTxSubtypeSlugs` (and HTTP `TestIdentityInvariantsHTTP_ServiceAccount_RequiresUserCreator`); 4 `TestIdentityInvariants_NaturalPersonOwnedByCreatorSubjectNeverSelf`; 5 `TestIdentityInvariants_ErrorMapping_OwnerDomain`, `_ProfileInvariant` (and HTTP `TestIdentityInvariantsHTTP_OwnerDomainViolationIsFixedInvalidInput`, `_ProfileInvariantViolationIsFixedInvalidInput`); 6 `TestIdentityInvariants_Organization_CreateValidation`, `_UpdateValidation`, `_TaxIDEncryptedAtRestLabeledTIN` (and HTTP `TestIdentityInvariantsHTTP_Organization_ValidationCodes`, `_TaxIDEncryptedAtRestLabeledTIN`).
- Validation: `make build`, `make test`, `cd api && make lint`, `cd model && make verify`, `cd model && make lint` pass; full integration suite (`go test -tags=integration -p 1 -count=1 ./...` against a throwaway Postgres 16) passes including `api/authz/setup`; the TODO grep returns nothing.
- Notes: the NULL-resolved-owner branch is unreachable through the real database (a user-held profile always has a non-NULL subject), so that test wraps the caller-supplied Querier to report a NULL subject over the otherwise real database. The authztest authorizers do not implement the owner-scoped capability, so requirement 2 uses a test-local owner-scoped authorizer plus the type-aware fallback.
