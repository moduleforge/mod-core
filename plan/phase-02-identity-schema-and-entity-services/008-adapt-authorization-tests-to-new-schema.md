# Adapt Authorization Tests to New Schema

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Keep the existing access-function generator and type-level authorization tests green against the
new schema, without changing the generator. The schema rewrite removes the `corporation` type and
`CreateCorporation`, and natural persons are no longer self-owned by default, so the generator's
own-arm tests (which today rely on a natural-person actor owning itself) and the corporation
fixtures break in this phase. The access-function generator's new arms and their tests are the
next phase's (`access-function-generator`); this task only preserves the current tests' intent so
this phase ends green.

This task is not in the work-packages note: the planner added it because those files would
otherwise leave this phase red.

Suggested role: `developer-go`.

Dependencies: `organization-service-and-http` and `principal-services-and-apps` (the type-level
authorization tests exercise their create paths). Parallel-eligible with
`service-layer-invariant-tests`.

## Requirements

1. **Generator tests** (`api/authz/setup/grant_table_integration_test.go`,
   `grant_table_symmetry_integration_test.go`, `qualify_integration_test.go`, `setup_test.go`):
   replace corporation fixtures with organization fixtures (`seedCorporation` becomes an
   organization seed with a `legal_form`; the `corporation` slug becomes `organization`); where a
   test relied on a natural person being self-owned, create it with an explicit owner through the
   three-argument `core_create_entity`/`coredb.CreateEntity` (a natural person may own itself:
   it is a legal entity, inside the owner domain); keep every assertion's intent (wildcard,
   target-chain, instance and own arms, cross-type isolation).
2. **Generator comment**: update the stale corporation wording in the `api/authz/setup/grant_table.go`
   doc comment (comment only; no generated-SQL change).
3. **Stand-in harness** (`api/internal/authztest/authztest.go`): confirm seeding helpers produce
   entities valid under the owner domain and created-by rules; adapt where they do not. Do not add
   the next phase's grant columns (`scope`, `target_type_id`, `include_subtypes`,
   `ownership_confers`).
4. **Type-level authorization tests** (`api/service/type_level_authz_integration_test.go`,
   `type_level_authz_test.go`, `api/httpapi/apps_type_level_authz_integration_test.go`,
   `apps_type_level_authz_test.go`): rename corporation to organization, use the new organization
   and service-account create inputs, and keep the existing type-grant assertions. Expected
   behavior changes (for example, service-account creation now also requires a user-held acting
   profile) are reflected by giving the test actor a user-held profile, not by weakening an
   assertion.
5. If preserving an assertion's intent is impossible without the next phase's generator arms,
   mark the test with `t.Skip("requires access-function-generator: <reason>")`, list each such skip
   in the report, and state the exact intended change for the manager to record as a finding
   against the `access-function-generator` phase (do not record it yourself).

## Validation

- Full integration suite per `AGENTS.md` ("Integration tests (throwaway Postgres)"):
  `cd api && CORE_DEV_PG_HOST=127.0.0.1 CORE_DEV_PG_PORT=<port> go test -tags=integration -p 1 -count=1 ./authz/... ./internal/... ./service/... ./httpapi/...`
  passes, with results in the report.
- `cd api && go test ./...` and `cd api && make lint` pass.
- `grep -rni "corporation" api/authz api/internal api/service/type_level_authz* api/httpapi/apps_type_level_authz*`
  shows only a `legal_form` value, if anything.
- `git diff --stat` shows no change to generated-SQL-producing code in `api/authz/setup` beyond
  the comment.
- Every skip, if any, is listed in the report with its reason.

## Assumptions

- `organization-service-and-http` and `principal-services-and-apps` have landed.
- The generator still emits the old own arm (`owner_id = p_actor_entity_id`) in this phase.

## References

- [Mod-core API surface](../notes/mod-core-api-surface.md), sections 3, 4 and 7.3 (what the next
  phase changes; not implemented here).
- [Work packages](../notes/work-packages.md), phase `access-function-generator` (the files the next
  phase rewrites).
- Header of `api/authz/setup/grant_table_integration_test.go` (test-database conventions).

## Checkpoint hints

- After the `api/authz/setup` tests pass.
- After the `authztest` harness check.
- After the service and httpapi type-level authorization tests pass.

## Status

Outcome: succeeded (2026-10-20).

- Validation: full integration suite (`./authz/... ./internal/... ./service/... ./httpapi/...`), `cd api && go test ./...` and `cd api && make lint` pass. The corporation grep shows only `legal_form: "corporation"` values and comments quoting it. `api/authz/setup` diff beyond tests is the `grant_table.go` doc comment only. No skips.
- Changed: `api/authz/setup/*_test.go` (organization fixtures; `seedNaturalPerson` self-owned through the three-argument `CreateEntity` using a peeked next entity id; `seedServiceAccount` takes an owner and writes principal and personal profile in one transaction; the service-account own arm is now exercised from the owning person's side), `api/authz/setup/grant_table.go` (comment), `api/internal/authztest/authztest.go` (corporation to organization; new `SeedUserProfile`), `api/service/type_level_authz_integration_test.go` and `api/httpapi/apps_type_level_authz_integration_test.go` (actors are user-held profiles), `api/httpapi/entity_update_integration_test.go` (allowed actor is a seeded user profile).
