# Normalize Organization Empty Fields And Tax ID Echo

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task fixes findings `9BWP` and `FRPy`. The work targets the plan branch `plan/identity-model-impl` and lands through the ordinary per-task loop.

## Requirements

1. OrganizationService.UpdateByEntityUUID stores NULL (Valid: false) when jurisdiction or registration_number is set to an empty or blank string, matching Create.
2. The organization create response reports tax_id and tax_id_type only when the trimmed tax_id is non-blank, and echoes the trimmed value.

## Validation

1. Service and HTTP tests cover clearing jurisdiction or registration_number (stored NULL) and a whitespace-only tax_id (no tax_id in the 201 response); cd api && go test ./... and make lint pass; the organization integration tests pass.

## References

- Finding `9BWP` (type:bug) in this plan's plan/findings.yaml.
- Finding `FRPy` (type:bug) in this plan's plan/findings.yaml.

## Status

- Outcome: succeeded (2026-10-21). Integration tests could not be run (no database available); the integration-tagged build vets clean.
- `UpdateByEntityUUID` now stores NULL for blank jurisdiction/registration_number (trimmed) via `textOrNull` in `api/service/organization.go`; create response echoes trimmed tax_id only when non-blank in `api/httpapi/organizations.go`.
- Tests: `api/service/update_blank_test.go`, `api/httpapi/taxid_test.go`. `go test ./...` and `make lint` (in `api/`) pass.
