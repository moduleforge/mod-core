# Extend Authz Stand-Ins

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Bring mod-core's test-only authorization stand-ins in `api/internal/authztest/authztest.go` up to
the agreed mod-authz contract, so that the generator change (task 002) can install its functions
against them and the parity tests (task 003) can compare list functions against a single-row
authorizer that has the same four arms. This task changes test-support code only; the generator
itself is task 002.

Suggested role: `developer-go` (with `developer-sql` for the stand-in DDL and authorizer queries).
No standard skill covers this task.

Dependencies: none inside the phase. Tasks 002 and 003 depend on this task (002 needs the stand-in
`authz_operations` table and the new `grants` columns to install the generated functions in
integration tests; 003 needs the seed helpers and authorizers).

## Requirements

1. **Stand-in `grants` columns.** In `SetupSchema`, add the columns mod-authz must create with
   exactly these names ([API surface 7.3](../notes/mod-core-api-surface.md#73-authzsetup-access-function-generator)):
   `scope TEXT NOT NULL DEFAULT 'entity' CHECK (scope IN ('entity','owned'))`,
   `target_type_id BIGINT NULL REFERENCES types(id)`, and
   `include_subtypes BOOLEAN NOT NULL DEFAULT false`. Add a CHECK that `target_type_id` is non-NULL
   only when `scope = 'owned'`, and that an owned-scope grant has a non-NULL `target_id` (the owner).
   Existing callers of `Grant` keep producing `scope = 'entity'` grants unchanged.
2. **Stand-in `authz_operations`.** Create an `authz_operations` table with at least
   `id INT PRIMARY KEY`, `slug TEXT UNIQUE NOT NULL` and `ownership_confers BOOLEAN NOT NULL`, and
   seed one row per stand-in operation id. Add an `OpImpersonate` constant and an `"impersonate"`
   verb to `OperationIDs`. Seed `ownership_confers` so the operation-implication invariant of
   [decision D6](../notes/decisions-and-resolutions.md#planning-decisions) holds: `impersonate` is
   non-conferring, and `manage` (which satisfies every verb, including `impersonate`) is therefore
   non-conferring too; `create`, `read`, `update`, `delete` and `list` confer. Document the
   invariant in a comment beside the seed, and keep `OperationIDs` returning the satisfied-by
   closure (the verb's own id plus `OpManage`).
3. **Grant helpers.** Keep `Grant` (entity scope). Add a helper that inserts an owned-scope grant:
   actor, operation, owner (`target_id`), optional `target_type_id`, and `include_subtypes`.
4. **Profile seed helpers.** Every actor passed to a generated `accessible_*` function or to a
   stand-in authorizer is now a profile entity id. Add helpers (reusing whatever phase 2 already
   added to this package or to `api/types` test support rather than duplicating it) that seed:
   - a `user` principal with its personal profile (returns principal and profile ids);
   - a party profile of a given user in a given party (a natural person or organization);
   - a service account (owned by a given party) with its personal profile;
   - a system actor via `core_ensure_system_actor`, returning its personal profile id.
   Rows must satisfy the phase-2 schema invariants (owner domain, profile ownership subject,
   created-by, the deferred one-personal-profile check); insert inside a transaction where the
   deferred check requires it.
5. **`EntitySemantic.Authorize`** models the four arms of
   [API surface 7.2](../notes/mod-core-api-surface.md#72-authz) with the effective actor taken from
   `opctx.ProfileID`:
   - wildcard: grants with `target_id IS NULL AND scope = 'entity'` held by the actor chain;
   - entity grant through the target-group closure, considering only `scope = 'entity'` grants
     (decision D7);
   - owned-scope: a grant with `scope = 'owned'`, `target_id` equal to the target's `owner_id`, and
     `target_type_id` NULL, equal to the target's type, or (with `include_subtypes`) an ancestor of
     it;
   - own arm: target `owner_id = profile_own_subject(actor)` and the requested operation's
     satisfied-by closure contains an `ownership_confers` operation. The old
     `owner_id = actor` check is removed.
   Update the type doc comment to describe these arms. `hasWildcard` must filter `scope = 'entity'`.
6. **`TypeAware`** keeps its exact-type `AuthorizeType` semantics, with the wildcard and type-entity
   grant arms filtered to `scope = 'entity'`, and implements the phase-1
   `authz.OwnerScopedTypeAuthorizer` capability (phase 1's `authz-contract` task may already have
   added a minimal stand-in `AuthorizeTypeIn`; if so, complete it rather than adding a second one):
   `AuthorizeTypeIn(ctx, op, typeID, ownerID)` per the
   conforming semantics in API surface 7.2 (wildcard; type-entity grant on the exact type;
   owned-scope grant with `target_id = ownerID` and the type match above; own arm when
   `ownerID = profile_own_subject(actor)` and the operation confers). `typeID <= 0` or
   `ownerID <= 0` is forbidden. Count `AuthorizeTypeIn` invocations the same way `AuthorizeType`
   calls are counted, so tests can prove the branch ran.
7. **Fixture compatibility.** Keep `SeedCollisionFixture` working against the phase-2 type tree (it
   must not reference the removed `corporation` type; resolve sibling types by slug). Update every
   existing caller of changed helpers in `api/authz/setup`, `api/service` and `api/httpapi`
   integration tests so the integration suites still compile and pass with the current generator.
8. The package doc comment stays accurate: still "NOT PRODUCTION CODE", now naming the mod-authz
   column contract and the operation-implication invariant it models.
9. Do not change the generator (`api/authz/setup/*.go` non-test files); that is task 002.

## Validation

- `cd api && go build ./... && go vet -tags=integration ./...` succeeds.
- `make build`, `make test`, `cd api && make lint` pass from the repo root.
- The integration suites pass under the throwaway-Postgres recipe in `AGENTS.md` ("Integration
  tests (throwaway Postgres)"): `go test -tags=integration -p 1 -count=1 ./...` from `api/`.
- `grep -n "EffectiveActorEntityID\|owner_id = \$2" api/internal/authztest/authztest.go` returns
  nothing (actor comes from `opctx.ProfileID`; the old direct-ownership arm is gone).
- `grep -n "corporation" api/internal/authztest/authztest.go` returns nothing.
- Manual check: the stand-in `grants` column names and types match API surface 7.3 exactly.

## Assumptions

- Phases 1 and 2 are merged into the phase branch: `opctx.ProfileID`, the
  `authz.OwnerScopedTypeAuthorizer` interface, the `profiles`/`principals`/`service_accounts`/
  `system_actors` tables, `profile_own_subject`, `core_ensure_system_actor` and the regenerated
  `coredb` queries exist.
- Phase 2's `entity-types-and-service-core` task restored `api/internal/authztest` and the
  `api/authz/setup` test package to compiling, passing state against the new schema; requirement 7
  covers whatever that task left (for example a remaining `corporation` reference or natural-person
  actors).
- The generator still emits its pre-phase body at task start, so it does not yet reference
  `authz_operations`; adding the stand-in table does not change its output.

## References

- [API surface 7.2 and 7.3](../notes/mod-core-api-surface.md#7-go-packages-githubcommoduleforgecore-api) — the authorizer arms and the mod-authz column contract.
- [Decisions D5 to D7 and D18](../notes/decisions-and-resolutions.md#planning-decisions) — own subject computed inside, the conferring invariant, the scope filter, the fail-closed `AuthorizeTypeIn`.
- [Work packages, phase `access-function-generator`](../notes/work-packages.md#phase-access-function-generator) — the files this phase must cover.
- `api/internal/authztest/authztest.go` — the file this task changes.

## Checkpoint hints

- After the stand-in DDL, operation seed and grant helpers.
- After the profile seed helpers.
- After the `EntitySemantic` and `TypeAware` authorizer changes and caller updates.

## Status

Outcome: succeeded (2026-10-21). All `## Validation` checks passed: build and vet with the integration tag, `make build`, `make test`, `cd api && make lint`, the full integration suite against throwaway Postgres 16 (16 packages ok), and both greps return nothing.

- Stand-in schema, operation seed (`impersonate` id 7; `manage` and `impersonate` non-conferring), `GrantOwned`, profile seed helpers (`SeedUser`, `SeedPartyProfile`, `SeedServiceAccount`, `SeedSystemActor`, `SeedOrganization`) and the four-arm `EntitySemantic` / `TypeAware.AuthorizeTypeIn` are in `api/internal/authztest/authztest.go`.
- New self-test suite: `api/internal/authztest/authztest_integration_test.go` (own database `core_authztest_dev`).
- Callers updated: `api/service/type_level_authz_integration_test.go` (grant actors now act through party profiles so the own arm cannot mask the type grants; counts sum `TypeCalls` and `TypeInCalls`) and `api/service/identity_invariants_integration_test.go` (a wrapper hides the owner-scoped capability to keep the fallback test meaningful).
- `api/authz/setup` tests use their own local schema and needed no change; `api/httpapi` suites passed unchanged.
