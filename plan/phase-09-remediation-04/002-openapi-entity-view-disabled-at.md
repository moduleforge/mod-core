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

- Outcome: validation failed (2026-10-21).
- Requirements 1 and 2 implemented in `api/openapi.fragment.yaml`: the `deprecated_at` description on the Profile schema is now type-only, and the Profile schema gains a `disabled_at` property (string, date-time) described as present only when kind is `service_account` and the account is disabled.
- Validation 2 passed: `make lint` and `go test ./...` both exit 0 in `api`.
- Validation 1 failed: the kind-key cross-check of `api/httpapi/response.go` against the Profile schema properties finds five emitted kind-specific keys with no Profile property: `given_name` and `family_name` (natural_person), `legal_name` and `jurisdiction` (organization), and `label` (service_account). These keys predate this task and are outside the Requirements, so the check could not pass without widening the task.
- Affected file: `api/openapi.fragment.yaml`.
- Logs: `.flow/validation-logs/01-kind-key-crosscheck.log`, `02-make-lint.log`, `03-go-test.log` (worktree-local, not committed).
- Decision: the cross-check treats `tax_id` and `tax_id_type` as not kind-specific (they are emitted whenever present, not by kind), so they are not counted as failures.
