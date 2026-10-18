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
