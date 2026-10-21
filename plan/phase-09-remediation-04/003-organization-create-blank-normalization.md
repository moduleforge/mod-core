# Normalize Organization Create Blank Fields And Harden Clear Test

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task fixes findings `3dAZ` and `RAKi`. The work targets the plan branch `plan/identity-model-impl` and lands through the ordinary per-task loop.

## Requirements

1. `OrganizationService.Create` stores `jurisdiction` and `registration_number` through `textOrNull`, so values are trimmed and blank or whitespace-only input is stored as NULL, matching `UpdateByEntityUUID`.
2. `TestOrganizationService_Update_ClearsJurisdictionAndRegistrationNumber` asserts the mock holds exactly one organization before checking its fields, so it cannot pass vacuously.
3. A create-side test covers whitespace-only `jurisdiction` and `registration_number` (stored NULL) and a padded value (stored trimmed).

## Validation

1. `cd api && go test ./...` and `make lint` pass.
2. The organization integration tests (`go test -tags=integration -p 1 -count=1 ./service/... ./httpapi/...` against a throwaway Postgres) pass, and the task status records that they ran. The task 006 requirement to run them was previously unmet.

## References

- Finding `3dAZ` in this plan's `plan/findings.yaml`.
- Finding `RAKi` in this plan's `plan/findings.yaml`.

## Status

- Outcome: succeeded (2026-10-21).
- `OrganizationService.Create` now stores jurisdiction and registration_number via `textOrNull`; audit/observer payloads use the stored (trimmed) values. Files: `api/service/organization.go`, `api/service/update_blank_test.go` (added one-organization assertion to the clear test; added `TestOrganizationService_Create_NormalizesBlankAndPaddedFields`).
- Validation 1: `cd api && go test ./...` passed; `make lint` (run in `api/`, the root Makefile has no lint target) passed.
- Validation 2: integration tests RAN (not skipped) against a throwaway postgres:16 container with `go test -tags=integration -p 1 -count=1 -v ./service/... ./httpapi/...`; exit 0, 0 SKIP lines, container removed. Log: `.flow/validation-logs/02-integration.log`.
