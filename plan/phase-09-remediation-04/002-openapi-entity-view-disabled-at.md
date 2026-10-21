# Correct Entity View disabled_at And deprecated_at In OpenAPI

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task fixes finding `pYf0`. The work targets the plan branch `plan/identity-model-impl` and lands through the ordinary per-task loop.

## Requirements

1. The Profile (entity view) schema's `deprecated_at` description says it is present only when `kind` is `type` and the type is deprecated.
2. The Profile schema gains a `disabled_at` property (string, date-time): present only when `kind` is `service_account` and the account is disabled.

## Validation

1. Cross-check the kind-specific keys this task touches (`deprecated_at` and `disabled_at`) that `api/httpapi/response.go` emits against the Profile schema properties: each appears, with a matching kind condition. (Manager scope decision: the five pre-existing gaps given_name, family_name, legal_name, jurisdiction, label, and the flat-versus-nested shape of the Profile schema, are out of scope and tracked as a separate followup.)
2. `cd api && make lint` and `go test ./...` pass.

## References

- Finding `pYf0` in this plan's `plan/findings.yaml`.

## Status

- Outcome: succeeded (2026-10-21, re-validated after scope narrowing).
- Requirements 1 and 2 implemented in `api/openapi.fragment.yaml`: Profile `deprecated_at` description is type-only; Profile gains `disabled_at` (string, date-time), present only when kind is `service_account` and the account is disabled.
- Validation 1 (narrowed to `deprecated_at` and `disabled_at`) passed: `api/httpapi/response.go` emits `deprecated_at` under kind `type` and `disabled_at` under kind `service_account`; both appear on the Profile schema with matching kind conditions.
- Validation 2 passed: `make lint` and `go test ./...` exit 0 in `api`.
- The five pre-existing kind-key gaps (given_name, family_name, legal_name, jurisdiction, label) are out of scope, tracked as followup kRoH.
- Affected file: `api/openapi.fragment.yaml`.
- Logs: `.flow/validation-logs/02-make-lint.log`, `03-go-test.log` (worktree-local).
