# Revoke PUBLIC EXECUTE On core_ensure_system_actor

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task fixes findings `CTiR` and `RSc6` (both priority high, type security). Today any connecting database role can call `core_ensure_system_actor(TEXT, TEXT)` through the default PUBLIC EXECUTE and mint a system actor whose profile `core_is_operator_profile` treats as an operator. The owner decision (option 1, recommended by the finding evaluator) is to revoke PUBLIC EXECUTE and grant it only to the roles that legitimately need it. The work targets the plan branch `plan/identity-model-impl`, resource tier sonnet-high, and lands through the ordinary per-task loop.

## Requirements

1. In model/migrations/0001_baseline.sql (edited in place; no new migration), add `REVOKE EXECUTE ON FUNCTION core_ensure_system_actor(TEXT, TEXT) FROM PUBLIC;` immediately after the function's `-- +goose StatementEnd`, before the `anonymous` seed call. The function owner (the migration-running role) keeps EXECUTE, so the seed still works.
2. Rewrite the comments that say EXECUTE stays granted to PUBLIC: the search-path rule comment (around lines 531-535) and the function header comment (around lines 1789-1806). State that EXECUTE is revoked from PUBLIC like the other creation routines, and name the grant list from requirement 3.
3. Identify the roles that legitimately need EXECUTE from the baseline's role/grant conventions and the API surface, and record them. The baseline creates no roles itself; managed-mode module owner roles (`mod_<module>_owner`) are created by app-mfmanager after the baseline runs, so a GRANT in the baseline cannot name them. The expected list is: the migration-running/function-owner role (implicit), and the managed `mod_<module>_owner` roles of modules whose migrations seed system actors, granted by app-mfmanager's managed-mode setup. Verify this against the baseline and the API surface; if a role must be granted inside the baseline (for example a role the baseline or its tests do create), add that GRANT with the role guarded to exist, otherwise halt and report rather than guessing.
4. Leave `core_is_operator_profile` and its contract unchanged.
5. Amend plan/notes/decisions-and-resolutions.md D12 and plan/notes/mod-core-api-surface.md (section 4, the `core_ensure_system_actor` row near line 178, the line near 182, and the references near lines 427 and 435, including the section 8 managed-mode note near line 435) to record the revoked PUBLIC EXECUTE and the grant list. Also reconcile the durable mod-core `docs/architecture/identity-model.md` mention of the function, and the model/README.md baseline row if it describes the EXECUTE policy.

## Validation

1. New schema/integration tests in api/types (next to the `core_ensure_system_actor` cases in schema_functions_integration_test.go, using the `CREATE ROLE ... NOLOGIN` / `SET LOCAL ROLE` pattern of TestInsertTypeUnderManagedModeGrants) prove that a non-owner role without a grant fails calling the function with SQLSTATE 42501 (insufficient_privilege) and creates no system actor, that the owner/migration role can still call it, that a role explicitly granted EXECUTE can call it, and that `has_function_privilege` for PUBLIC reports false. Existing tests that call the function as a non-owner role are updated to run as the owner.
2. cd model && make lint and make verify pass; go build ./... passes; the schema-invariant integration suite and the full integration suite (cd api && go test -tags=integration -p 1 -count=1 ./...) pass.

## Acceptance criteria

1. Downstream plans that need the function are noted, not edited. The implementer checks the plan notes of mod-users, mod-authz and app-mfmanager for references to `core_ensure_system_actor` and lists each (file, line, and whether it assumes PUBLIC EXECUTE) in the task report under `request_for_manager`. None of those plans is edited by this task.

## References

- Finding `CTiR` (type:security) in this plan's plan/findings.yaml.
- Finding `RSc6` (type:security) in this plan's plan/findings.yaml.

## Status

Outcome: succeeded (2026-10-21).

- Baseline `model/migrations/0001_baseline.sql`: added `REVOKE EXECUTE ON FUNCTION core_ensure_system_actor(TEXT, TEXT) FROM PUBLIC;` after the function's `StatementEnd`, before the `anonymous` seed; rewrote the search-path rule comment and the function header comment to name the grant list (function owner implicit; managed `mod_<module>_owner` roles granted by app-mfmanager's managed-mode setup). No in-baseline GRANT: the baseline and its tests create no role that needs one.
- Tests: `api/types/schema_functions_integration_test.go` (`TestEnsureSystemActorExecutePrivilege`: ungranted role gets 42501 and creates nothing, granted role and owner succeed, PUBLIC has no EXECUTE); `api/types/invoker_shadow_integration_test.go` now expects no PUBLIC EXECUTE. No existing test called the function as a non-owner role (the pool is the superuser owner), so none needed to change.
- Docs: `docs/architecture/identity-model.md`, `plan/notes/decisions-and-resolutions.md` (D12), `plan/notes/mod-core-api-surface.md` (section 4 row, section 8 note). `model/README.md` does not describe the EXECUTE policy; unchanged.
- Validation: `make verify`, `make lint`, `go build ./...`, and the full `go test -tags=integration -p 1 -count=1 ./...` all pass.
- Downstream survey: no reference to `core_ensure_system_actor` exists in mod-users, mod-authz or app-mfmanager (checked files in those project directories); nothing to list.
