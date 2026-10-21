# Owned-Scope and Own-Arm Tests

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Prove the new list-side authorization semantics with integration and parity tests: owned-scope exact
versus subtype matching, the scope filter, the own arm's restriction to users' personal profiles,
and `impersonate` never conferred by ownership; and prove that the generated list functions and the
stand-in single-row authorizer (including `AuthorizeTypeIn`) agree. This closes the phase: it must
end with every mod-core gate green.

Suggested role: `developer-go` (with `developer-sql` for fixture SQL). No standard skill covers this
task.

Dependencies: tasks 001 and 002 (both hard: the tests exercise the stand-in helpers and authorizers
from 001 and the generated functions from 002).

## Requirements

1. **Generator integration tests** (`api/authz/setup/grant_table_integration_test.go`). Using the
   task-001 seed helpers, with every actor a profile entity id, cover:
   - **Owned-scope exact match:** an owned-scope grant with `target_type_id = T` lists rows of type
     `T` owned by the grant's owner, and not rows of a subtype of `T` or of an unrelated type, nor
     rows of type `T` owned by another owner.
   - **Owned-scope subtype match:** the same grant with `include_subtypes = true` also lists rows of
     a subtype of `T` (use the `legal_entity` → `natural_person`/`organization` branch or a
     test-only child type registered by slug); `target_type_id` NULL lists every type the requested
     access function scopes to, owned by that owner.
   - **Scope filter:** an owned-scope grant on party P never lists P's own entity record (P is not
     owned by P), and never acts as a wildcard grant or a type-entity grant; an owned-scope grant
     held by an actor group applies to its members through the actor chain.
   - **Own arm:** a user's personal profile lists rows owned by that user for a conferring operation
     (`read`, `list`); a party profile of the same user, a service account's personal profile, and a
     system actor's profile list nothing through the own arm, even for rows owned by their holder or
     party.
   - **`impersonate` never conferred:** calling the access function with the `impersonate`
     operation ids (its satisfied-by closure, which includes `manage`) returns no row through the
     own arm, while the same actor still lists those rows for `read`.
   - Each arm stays type-scoped: an owner's rows of one type never appear in another type's access
     function (extend `TestGrantVerification_CrossTypeIsolation` for the owned-scope and own arms).
   - Rewrite or remove existing tests whose premise the new model invalidates (for example
     self-owned natural persons as own-arm actors), keeping their intent where it still applies.
2. **Parity tests** (`api/authz/setup/grant_table_symmetry_integration_test.go`): for a fixture
   covering each arm above (wildcard, entity grant, target-group grant, type-entity grant,
   owned-scope exact and subtype, own arm, and their negative cases), assert for every
   (actor, operation, entity) triple that the entity is in the generated access function's result
   if and only if `EntitySemantic.Authorize` (via `TypeAware`) allows it. Add a parity check for
   creation-side semantics: for each (actor, operation, type, owner) case, `authz.AuthorizeTypeIn`
   over `TypeAware` allows exactly when an owned-scope grant, a type-entity grant, the wildcard, or
   the own arm would make a row of that type and owner visible to the list function.
3. **Qualifier tests** (`qualify_test.go`, `qualify_integration_test.go`): installed definitions
   qualify `authz_operations` and `profile_own_subject`; the shadow-resistance test covers a
   shadowing `profile_own_subject` and `authz_operations` in a non-public schema earlier on the
   search path; `TestGenerateFuncs_CanonicalNamesAppearBare` asserts both new names appear bare.
4. **SQL-text unit tests** (`setup_test.go`): assert the body contains the four arms, `scope =
   'entity'` on the wildcard and granted-target CTEs, the owned-scope predicate including
   `include_subtypes`, the `profile_own_subject(p_actor_entity_id)` own arm with the
   `ownership_confers` test, and never `created_by_profile_id`.
5. **Service and HTTP type-level tests** (`api/service/type_level_authz_integration_test.go`,
   `api/httpapi/apps_type_level_authz_integration_test.go`): migrate fixtures to profile actors;
   add cases showing an owned-scope grant on an owner does not satisfy `AuthorizeType` (type-level,
   ownerless) for that type, that `AuthorizeTypeIn` with that owner is allowed, and that an
   authorizer without the capability falls back to `AuthorizeType` (fail closed). Keep the existing
   "type id is never an entity target" cases.
6. Test-only changes: if a test reveals a defect in the generator or the stand-ins, fix it in this
   task and describe the fix in the structured report.

## Validation

- `make build`, `make test`, `cd api && make lint`, and `cd model && make verify` pass from the repo
  root.
- All integration suites pass under the throwaway-Postgres recipe in `AGENTS.md` ("Integration
  tests (throwaway Postgres)"): `go test -tags=integration -p 1 -count=1 ./...` from `api/`.
- Each scenario in requirements 1 and 2 maps to a named test or subtest; list the mapping in the
  structured report.
- `grep -rn "corporation\|EffectiveActorEntityID\|SudoActor" api/authz/setup api/internal/authztest api/service/type_level_authz_integration_test.go api/httpapi/apps_type_level_authz_integration_test.go`
  returns nothing.

## Assumptions

- Tasks 001 and 002 are merged into the phase branch.
- If the parity test finds a case where the specified list semantics and the specified single-row
  semantics in [API surface 7.2 and 7.3](../notes/mod-core-api-surface.md#7-go-packages-githubcommoduleforgecore-api)
  genuinely disagree (not an implementation bug), stop and report it: mod-users implements the
  production single-row side against the same contract.

## References

- [API surface 7.2 and 7.3](../notes/mod-core-api-surface.md#7-go-packages-githubcommoduleforgecore-api) — the binding semantics under test.
- [Decisions D5 to D7 and D18](../notes/decisions-and-resolutions.md#planning-decisions) — the rules each test case pins.
- [Work packages, phase `access-function-generator`](../notes/work-packages.md#phase-access-function-generator) — the test files this phase must cover.
- [Phase summary](../phases/access-function-generator.md) — phase outputs, including the parity requirement.

## Checkpoint hints

- After the generator integration tests in `grant_table_integration_test.go`.
- After the list/single-row and `AuthorizeTypeIn` parity tests.
- After the qualifier and SQL-text unit tests.
- After the service and HTTP type-level tests.

## Status

- Outcome: succeeded (2026-10-21).
- Validation: `make build`, `make test`, `cd api && make lint`, `cd model && make verify` pass; the full
  integration run under the throwaway-Postgres recipe (`go test -tags=integration -p 1 -count=1 ./...`
  from `api/`) passes in all packages. The `corporation|EffectiveActorEntityID|SudoActor` grep over the
  listed paths returns nothing.
- Stand-in defect fixed: `authztest.EntitySemantic.Authorize` lacked the instance (type-entity) form of
  the entity-grant arm that the list functions and the `authz` contract document (a grant on the type
  entity of the target's exact fundamental type covers the target unless the target is itself a type
  entity). The parity test exposed it; the stand-in now models it and has its own unit test.
- Scenario to test mapping (all in `api/authz/setup` unless noted):
  - owned-scope exact: `TestOwnedScope_ExactMatch` (exact type, ancestor without subtypes, test-only child
    not matched, other operation).
  - owned-scope subtype and NULL type: `TestOwnedScope_SubtypeMatch` (legal_entity branch, test-only
    child type, NULL target type).
  - scope filter: `TestOwnedScope_ScopeFilter` (owner's own record, not a wildcard, not a type-entity
    grant, actor-group held, no target-group walk).
  - own arm: `TestOwnArm_PersonalProfilesOfUsersOnly`; impersonate: `TestOwnArm_ImpersonateNeverConferred`.
  - type scoping of own and owned-scope arms: `TestGrantVerification_CrossTypeIsolation` subtests.
  - list/single-row parity over every arm and negative case: `TestListFunctionParity_EntitySemantic`.
  - creation parity: `TestListFunctionParity_AuthorizeTypeIn`.
  - qualifier: `TestApplyFuncs_InstalledDefinitionQualifiesIdentityModelNames`,
    `TestApplyFuncs_ShadowResistance` (shadow `authz_operations`, shadow `profile_own_subject`),
    `TestGenerateFuncs_CanonicalNamesAppearBare`; SQL text: `TestGrantTableGenerator_ArmsForEverySlug`.
  - service and HTTP: `TestTypeLevelAuthz_OwnedScopeGrant_*`, `TestTypeLevelAuthz_TypeOnlyAuthorizer_*`
    (`api/service`), `TestAppsTypeLevelAuthz_OwnedScopeGrant*` (`api/httpapi`).
- Files: `api/authz/setup/{grant_table_integration_test,grant_table_symmetry_integration_test,qualify_integration_test,qualify_test,setup_test}.go`,
  `api/internal/authztest/{authztest,authztest_integration_test}.go`,
  `api/service/type_level_authz_integration_test.go`, `api/httpapi/apps_type_level_authz_integration_test.go`.
