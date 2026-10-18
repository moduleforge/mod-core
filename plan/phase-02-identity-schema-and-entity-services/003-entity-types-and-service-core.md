# Entity Types and Service Core

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Add the new `api/entity` types, rename the composite entity view, introduce the ownership-aware
`service.CreateEntity` helper, and **restore compilation of the whole `api` module** against the
regenerated `coredb` API, so that the parallel tasks after this one (`organization-service-and-http`,
`principal-services-and-apps`, `schema-invariant-integration-tests`) can each build and run their
own tests.

Restoring compilation means mechanical, identifier-level adaptation of every remaining call site;
the behavioral work on organizations, service accounts, natural persons, system actors and apps
belongs to the next two tasks. Where an adaptation needs an interim behavior, use the new
`service.CreateEntity` default (owner = ownership subject) and leave a short `TODO(<task-slug>)`
comment naming the task that completes it; those comments must be gone by the end of the phase.

Suggested role: `developer-go`.

Dependencies: `regenerate-queries-and-sqlstate-helpers`. Unblocks `organization-service-and-http`,
`principal-services-and-apps` and `schema-invariant-integration-tests` (all parallel-eligible once
this lands).

## Requirements

Contract: [the API surface note](../notes/mod-core-api-surface.md), sections 7.5 and 7.6; decisions
D9 and D14.

1. **`api/entity/entity.go`** (and `entity_test.go`): replace `Corporation` with `Organization`
   (`Resource() == "organization"`); add `Principal`, `SystemActor` and `Profile`, each
   implementing `Entity`. No Go `User` type.
2. **Entity view**: rename `api/service/profile.go` and `profile_test.go` to an entity-view file
   pair; `service.Profile` becomes `service.EntityView`, `ResolveProfileByEntityID` becomes
   `ResolveEntityView`, `EntityService.ResolveProfile` becomes `ResolveView`. Views for
   `natural_person`, `organization`, `service_account` (label, app uuid, disabled_at from
   `principals`), `system_actor` (slug, name), `profile` (holder uuid, party uuid, status, source)
   and `type`; any other type (for example `user` or a downstream type) yields a minimal view (kind
   and uuid) instead of an error. Internal ids never appear in a view.
3. **`api/service/entity.go`**: remove `EntityService.GetSelf` and its tests.
4. **Ownership-aware creation** (`api/service/entity_owner.go` and its test, replacing
   `CreateEntityWithOwner`): `CreateEntity(ctx, q, typeID, opts...)`, `WithOwner`, `WithoutOwner`,
   `ResolveOwnershipSubject`, with `created_by = opctx.ProfileID` and the default owner from
   `GetProfileOwnershipSubject`. Map MF003 and MF004 to errors wrapping `ErrInvalidInput` with fixed
   text (raw SQL text never leaks). It does not authorize. Unit tests cover default owner,
   explicit owner, explicit NULL owner, missing `AuthContext`, and the two error mappings.
5. **`api/service/service.go`, `errors.go`, `display_builtins.go`, `display.go`,
   `legal_entity.go`, `rotating_cipher.go`** and their tests: `Services.Organization` field and the
   `OrganizationService`/`OrganizationServicer` names (implementation completed by
   `organization-service-and-http`); an `organization` display renderer replacing the corporation
   one; `RotatingCipher.DecryptEIN` becomes `DecryptOrganizationTaxID` over the `tax_id` column.
6. **`api/httpapi/response.go`, `entities.go`**: render `EntityView` for `GET /v1/entities/{uuid}`.
7. **Compile restoration** (mechanical; behavior completed later):
   - `api/service/corporation.go` and `corporation_test.go` become organization files using the
     organization queries (keep the existing behavior shape; `legal_form`, `registration_number`,
     validation codes and TIN labeling are `organization-service-and-http`'s);
   - `api/httpapi/corporations.go` compiles against the renamed service (route rename is
     `organization-service-and-http`'s);
   - `api/service/natural_person.go`, `service_account.go`, `api/httpapi/apps.go`,
     `api/internal/authztest/authztest.go`: switch `q.CreateEntity(ctx, typeID)` to the new
     signature (`service.CreateEntity` where the package may import `service`; the `coredb`
     params form in `authztest`), and `CreateServiceAccount` to its new parameters;
   - the `coredb.Querier` mocks `api/service/mock_test.go` and `api/httpapi/mock_test.go`;
   - every remaining test file in `api/` that fails to compile because of a renamed or removed
     identifier (including `api/authz/setup/*_test.go`, `api/types/type_entity_profile_integration_test.go`,
     and the `api/httpapi` and `api/service` handler and order tests): rename identifiers only;
     behavioral test expectations are updated by `organization-service-and-http`,
     `principal-services-and-apps` and `adapt-authorization-tests-to-new-schema`;
   - delete `api/types/natural_person_owner_integration_test.go` (its subject, MF002, is retired);
     `schema-invariant-integration-tests` adds the owner-domain test that replaces it.
8. **Docs** (decision D16): `AGENTS.md` `entity/` and `service/` rows.

## Validation

- `cd api && go build ./...` passes.
- `cd api && go vet ./...` and `cd api && go vet -tags integration ./...` compile every package
  (vet findings other than compile errors must also be clean).
- `cd api && go test ./entity/... ./types/... ./display/...` passes, and the new unit tests for
  `CreateEntity`, the entity view and the error mapping pass
  (`go test ./service/ -run 'CreateEntity|EntityView|ResolveView'` or the names chosen).
- `make build` passes at the repository root.
- `grep -rn "CreateEntityWithOwner\|ResolveProfileByEntityID\|GetSelf\|DecryptEIN\|entity.Corporation\b" api`
  returns nothing.
- The report lists every `TODO(<task-slug>)` left and every test known to fail behaviorally after
  this task (expected: service-account creation, natural-person ownership, corporation-route tests,
  and `api/authz/setup` own-arm tests), each with the task that fixes it.

## Metadata

architectural_impact: true

## Assumptions

- `regenerate-queries-and-sqlstate-helpers` has landed; `api/service`, `api/httpapi`,
  `api/internal/authztest` and the `api/authz/setup` tests do not compile at task start.
- The previous phase's `opctx.AuthContext`, `opctx.ProfileID` and `authz.AuthorizeTypeIn` exist.
- Some unit and integration tests are expected to fail behaviorally after this task (see
  Validation); compile errors are not acceptable.

## References

- [Mod-core API surface](../notes/mod-core-api-surface.md), sections 5, 6, 7.1, 7.5, 7.6.
- [Decisions and resolutions](../notes/decisions-and-resolutions.md), D9, D10, D14, D16.
- [Work packages](../notes/work-packages.md), package 3.
- `docs/architecture/display-name-http.md` (renderer registry; doc update is the doc-updates
  phase's).

## Checkpoint hints

- After `api/entity` types and the entity-view rename.
- After the `CreateEntity` helper and its unit tests.
- After `go build ./...` passes.
- After every test package compiles (`go vet ./...` and `go vet -tags integration ./...`).
