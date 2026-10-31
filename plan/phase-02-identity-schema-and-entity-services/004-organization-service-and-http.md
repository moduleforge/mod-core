# Organization Service and HTTP

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Complete the corporation-to-organization rename at the service, HTTP and OpenAPI layers: the
organization fields (`legal_form`, `registration_number`, `jurisdiction`, encrypted `tax_id`),
validation, ownership-aware creation, the `/v1/entities/organizations` routes, and the OpenAPI
organization schemas.

Suggested role: `developer-go`.

Dependencies: `entity-types-and-service-core`. Parallel-eligible with `principal-services-and-apps`,
`manifest-and-gui` and `schema-invariant-integration-tests`. Both this task and
`principal-services-and-apps` edit `api/httpapi/router.go` and `api/openapi.fragment.yaml`; keep
edits to the organization blocks so the merge is a clean textual union.

## Requirements

Contract: [the API surface note](../notes/mod-core-api-surface.md), sections 2.6, 7.6 and 7.7;
decision D10.

1. **`OrganizationService`** (the organization files `entity-types-and-service-core` renamed from
   `api/service/corporation.go`): create, get and update over `legal_name` (required),
   `legal_form` (required on create; one of `corporation`, `llc`, `partnership`, `nonprofit`,
   `public_body`, `trust`), `jurisdiction`, `registration_number`, `tax_id` (encrypted with the same
   envelope as `natural_persons.ssn`). Field-error codes `organizations.legal_name_required` and
   `organizations.legal_form_invalid`. Tax id is request field `tax_id`; responses carry `tax_id`
   with `tax_id_type: "TIN"` (natural persons keep `"SSN"`), masked as the existing EIN handling is.
2. **Creation** authorizes with `authz.AuthorizeTypeIn(ctx, az, "create", organizationTypeID, owner)`
   where `owner` comes from `service.ResolveOwnershipSubject`, then creates through
   `service.CreateEntity` (default owner). No explicit-owner input on the organization API in v1.
3. **HTTP** (`api/httpapi/corporations.go` becomes `organizations.go`; `router.go`):
   `/v1/entities/corporations*` becomes `/v1/entities/organizations*` (create, get, update). Route
   order 401, 400, 403, 404/409 is unchanged. Responses never expose internal ids.
4. **Tests**: rename and update `api/service/corporation_test.go` (already renamed),
   `api/service/tax_id_test.go`, `api/httpapi/taxid_test.go`, and the organization cases in the
   `api/httpapi` handler, decode, order and masked-lookup tests, covering `legal_form` validation,
   the TIN label, and the new route paths.
5. **OpenAPI** (`api/openapi.fragment.yaml`): organization request and response schemas and paths
   replacing the corporation ones.
6. **Docs** (decision D16): `README.md` entity list and wire changes for organizations;
   `AGENTS.md` rows naming the organization files.
7. Remove every `TODO(organization-service-and-http)` left by `entity-types-and-service-core`.

## Validation

- `cd api && go build ./... && go vet ./...` pass; `cd api && make lint` passes.
- `cd api && go test ./service/... ./httpapi/...` passes for every organization, tax-id and route
  test (report any remaining failures and which other task owns them).
- Organization integration tests (where the touched files have them) pass against the throwaway
  Postgres (`AGENTS.md`, "Integration tests (throwaway Postgres)").
- `grep -rni "corporation" api/service api/httpapi api/entity api/types` shows only the
  `legal_form` value `corporation`, apart from `*type_level_authz*` test files (those, and the
  `api/authz/setup` tests, are `adapt-authorization-tests-to-new-schema`'s).
- `grep -n "corporation" api/openapi.fragment.yaml` shows only the `legal_form` enum value.
- `grep -rn "TODO(organization-service-and-http)" api` returns nothing.

## Assumptions

- `entity-types-and-service-core` has landed; `api` builds; the organization service compiles with
  the pre-rename behavior shape.
- The organization display renderer and `DecryptOrganizationTaxID` already exist (previous task).

## References

- [Mod-core API surface](../notes/mod-core-api-surface.md), sections 2.6, 7.6, 7.7.
- [Decisions and resolutions](../notes/decisions-and-resolutions.md), D10, D16.
- [Work packages](../notes/work-packages.md), package 4.

## Checkpoint hints

- After the service fields, validation and creation path.
- After the HTTP route rename and handler tests.
- After the OpenAPI fragment and docs rows.

## Status

- Outcome: succeeded (2026-10-20).
- Validation: `go build`, `go vet`, `make lint` pass; `go test ./service/... ./httpapi/...` passes; both greps and the TODO grep are clean (only the `legal_form` value `corporation` remains, apart from `*type_level_authz*` files).
- Integration run (`-tags=integration` over `./service/... ./httpapi/... ./types/...`) could not exercise organization cases: the `service` and `httpapi` integration suites abort in the shared fixture (`api/internal/authztest/authztest.go` resolves a `corporation` type that no longer exists; owned by `adapt-authorization-tests-to-new-schema`), and `api/types` integration tests fail on pre-existing schema drift (`core_create_entity` signature, seed type ids) unrelated to this task.
- Changed: `api/service/organization.go`, `api/service/entity_view.go`, `api/service/legal_entity.go`, `api/service/service_account.go` (comment), `api/httpapi/organizations.go` (renamed from `corporations.go`), `api/httpapi/router.go`, `api/openapi.fragment.yaml`, `README.md`, `AGENTS.md`, and the organization/tax-id/route tests in `api/service` and `api/httpapi`, plus comment/message wording in `api/types` integration tests.
