# Principal Services and Apps

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Make service-account and natural-person creation ownership-aware, add the reusable
`CreateServiceAccountInTx`, add the system-actor profile lookup helper for trusted code, and carry
`apps.invite_only` through the apps service and HTTP layer, with matching OpenAPI.

Suggested role: `developer-go`.

Dependencies: `entity-types-and-service-core`. Parallel-eligible with
`organization-service-and-http`, `manifest-and-gui` and `schema-invariant-integration-tests`. Both
this task and `organization-service-and-http` edit `api/httpapi/router.go` and
`api/openapi.fragment.yaml`; keep edits to the service-account, natural-person and app blocks.

## Requirements

Contract: [the API surface note](../notes/mod-core-api-surface.md), sections 2.3, 2.4, 2.5, 2.7,
7.6 and 7.7; decisions D3, D12, D19, D20.

1. **Service accounts** (`api/service/service_account.go`):
   - `ServiceAccountService.Create` input `{Label, AppUUID *uuid.UUID, OwnerUUID *uuid.UUID}`.
   - The acting profile (`opctx.ProfileID`) must be held by a `user` (resolve the holder's type by
     slug); otherwise `ErrForbidden`.
   - Owner defaults to `service.ResolveOwnershipSubject` and must be non-NULL (else
     `ErrInvalidInput` with fixed text); an explicit `OwnerUUID` is resolved to its entity id.
   - Authorize `authz.AuthorizeTypeIn(ctx, az, "create", serviceAccountTypeID, &owner)` before any
     write.
   - In one transaction: entity (`service.CreateEntity` with `WithOwner`), `principals` row,
     `service_accounts` row (label, app id), and the personal profile (`profiles` row, status
     `active`, holder = the service account, owner = the ownership subject per
     `profile_ownership_subject`, created_by = the acting profile). The deferred one-personal-profile
     check must pass at commit.
   - `CreateServiceAccountInTx(ctx, tx, typeSlug, in)`: the same steps against a caller-supplied
     transaction and a `service_account` descendant type slug (app-mfmanager uses it for
     `app_service_identity`); `Create` delegates to it. Reject a `typeSlug` that does not descend
     from `service_account`.
   - Returned value carries the profile uuid.
2. **Natural persons** (`api/service/natural_person.go`): `Create` owns the new person by the
   creator's ownership subject (never self; decision D3) via `service.CreateEntity`; `CreateInTx`
   takes `OwnerID` and `CreatedByProfileID` in its input. Authorize with `AuthorizeTypeIn` on the
   resolved owner.
3. **System actors**: a new `api/service` file with
   `SystemActorProfileID(ctx, q, slug) (int64, error)` over `GetSystemActorBySlug`, returning the
   personal profile id for trusted code that then calls `opctx.WithSystemActor`; not-found maps to
   `ErrNotFound`. Unit test with a mock Querier.
4. **Apps** (`api/httpapi/apps.go` and the apps service code): create, update and read carry
   `invite_only` (default false).
5. **HTTP** (`api/httpapi/service_accounts.go`, `natural_persons.go`, `apps.go`, `router.go`):
   `POST /v1/entities/service-accounts` accepts optional `app_uuid` and `owner_uuid`; the response
   adds `profile_uuid`. Route order 401, 400, 403, 404/409 unchanged. No internal ids in responses.
6. **Tests**: handler, decode and order tests for the changed routes (`apps_test.go`,
   `apps_decode_order_test.go`, `apps_order_test.go`, `handlers_create_test.go`,
   `handlers_extra_test.go`, and the service-account and natural-person cases of other handler
   tests), plus service unit tests for the forbidden non-user creator, NULL-owner rejection, and
   type-slug rejection in `CreateServiceAccountInTx`. Broader invariant integration tests are
   `service-layer-invariant-tests`'s.
7. **OpenAPI** (`api/openapi.fragment.yaml`): service-account request/response, natural-person and
   app schemas updated.
8. **Docs** (decision D16): `README.md` wire changes for service accounts and apps; `AGENTS.md`
   `service/` row for the new helpers.
9. Remove every `TODO(principal-services-and-apps)` left by `entity-types-and-service-core`.

## Validation

- `cd api && go build ./... && go vet ./...` pass; `cd api && make lint` passes.
- `cd api && go test ./service/... ./httpapi/...` passes for every service-account, natural-person,
  system-actor and app test (report any remaining failures and which other task owns them).
- Service-account creation succeeds end to end against the throwaway Postgres (`AGENTS.md`,
  "Integration tests (throwaway Postgres)") with the deferred one-personal-profile check, shown by
  at least one integration test in this task.
- `grep -n "invite_only\|owner_uuid\|profile_uuid" api/openapi.fragment.yaml` shows the new fields.
- `grep -rn "TODO(principal-services-and-apps)" api` returns nothing.

## Metadata

architectural_impact: true

## Assumptions

- `entity-types-and-service-core` has landed; `api` builds; `service.CreateEntity` and
  `ResolveOwnershipSubject` exist; `opctx.WithSystemActor` exists from the previous phase.
- The production `AuthorizeTypeIn` is mod-users'; tests here use the stand-in authorizers in
  `api/internal/authztest`.

## References

- [Mod-core API surface](../notes/mod-core-api-surface.md), sections 2.3 to 2.5, 2.7, 7.1, 7.2,
  7.6, 7.7, and 8 (app-mfmanager's use of `CreateServiceAccountInTx`).
- [Decisions and resolutions](../notes/decisions-and-resolutions.md), D3, D12, D18, D19, D20.
- [Work packages](../notes/work-packages.md), package 5.

## Checkpoint hints

- After service-account creation and `CreateServiceAccountInTx`.
- After natural-person ownership and the system-actor helper.
- After apps `invite_only`, HTTP routes and handler tests.
- After the OpenAPI fragment and docs rows.

## Status

Outcome: succeeded (2026-10-20).

Validation summary: `cd api && go build ./... && go vet ./...` and `make lint` pass; `go test ./service/... ./httpapi/...` passes (full `go test ./...` also green); the new integration suite `api/internal/principalit` passes against a throwaway Postgres 16 (service-account creation end to end with the deferred one-personal-profile check, the check's negative case, `CreateServiceAccountInTx` on a descendant type, non-user creator refused, natural-person ownership, `SystemActorProfileID`, apps `invite_only` round trip); the `invite_only|owner_uuid|profile_uuid` grep finds the new fields in `api/openapi.fragment.yaml`; `grep -rn "TODO(principal-services-and-apps)" api` returns nothing.

Changed (repo-relative): `api/service/service_account.go`, `api/service/natural_person.go`, `api/service/system_actor.go` (new), `api/service/entity_owner.go` (new `WithCreatedBy` option), `api/service/service.go`, `api/httpapi/service_accounts.go`, `api/httpapi/apps.go`, `api/openapi.fragment.yaml`, `README.md`, `AGENTS.md`, plus tests (`api/service/principal_services_test.go`, `api/service/entity_owner_test.go`, `api/service/mock_test.go`, updated service-account call sites, `api/httpapi/apps_test.go`, `apps_decode_order_test.go`, `handlers_create_test.go`, `entities_order_test.go`, `masked_lookup_test.go`, `mock_test.go`, `order_helpers_test.go`, and `api/internal/principalit/`).

Decisions and notes:

- `ServiceAccountServicer.Create` now returns `CreatedServiceAccount{ServiceAccount, UUID, EntityID, ProfileUUID}` (was `(ServiceAccount, uuid, error)`); `CreateServiceAccountInTx` is a method on the servicer (so app-mfmanager reaches it through `Services.ServiceAccount`) and authorizes against the created type's own id.
- `Create` settles every precondition and the authorization with the caller-supplied querier before opening the transaction, so an unauthorized caller never reaches the persistence layer (keeps the 401, 400, 403 order tests green).
- `CreateNaturalPersonInput` gains `OwnerID *int64` and `CreatedByProfileID *int64`, read by `CreateInTx` only; `Create` ignores them. `service.WithCreatedBy` was added to support `CreatedByProfileID`.
- Apps are created unowned (`WithoutOwner`): platform content, per the removed TODO.
- `PUT /apps/{uuid}` treats an absent or null `invite_only` as unchanged.
- An unknown `app_uuid` is `422` `service_accounts.app_not_found`, after authorization.
- The pre-existing `//go:build integration` suites in `api/service`, `api/httpapi`, `api/types` and `api/authz/setup` already fail on the schema rewrite (stale fixtures such as the `corporation` type); they belong to the invariant-integration-tests task and were not touched beyond one compile fix in `api/service/type_level_authz_integration_test.go`.
