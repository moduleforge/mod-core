# Describe All Entity View Kinds And Fields In OpenAPI

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task fixes finding `G6pN`. The work targets the plan branch `plan/identity-model-impl` and lands through the ordinary per-task loop.

## Requirements

1. The schema GET /entities/{uuid} returns lists every kind ResolveEntityView can emit (including system_actor and profile), or documents the enum as open for minimal views of other kinds.
2. The optional per-kind response properties are described: app_uuid and disabled_at (service account), legal_form and registration_number (organization), slug and name (system actor), holder_uuid, party_uuid, status and source (profile).

## Validation

1. The fields in the OpenAPI fragment match the keys api/httpapi's entity view response emits (cross-check api/httpapi/entities.go or response.go); any existing OpenAPI lint or test in cd api && make lint and go test ./... passes.

## References

- Finding `G6pN` (type:bug) in this plan's plan/findings.yaml.

## Status

- Outcome: succeeded (2026-10-21).
- Validation: fragment fields cross-checked against `api/httpapi/response.go` (`entityViewResponse`); `make lint` and `go test ./...` in `api` pass.
- Changed: `api/openapi.fragment.yaml` (Entity.kind enum now includes `system_actor` and `profile` and documents minimal views for other kinds; ServiceAccount gains `app_uuid`, `disabled_at`; Profile gains flat per-kind properties).
