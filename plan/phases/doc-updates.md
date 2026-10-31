# Documentation Updates

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Goals

Bring mod-core's durable documentation in line with what the three code phases built: the
architecture documents that describe ownership, type entities and the authorization contract, and
the repository-level docs (`AGENTS.md`, `README.md`, `model/README.md`, `gui/README.md`,
`next-steps.md`, OpenAPI descriptions). This is the architectural-implications `doc-updates` phase
the planning procedure requires; it is registered here, before the final coordination phase, so the
final drift scan sees updated docs. It runs right after phase 3 and may overlap the first
downstream phases. It is no participant's build prerequisite, because the binding contract is the
API surface note plus the ADR rewritten in phase 1. It should merge before the downstream
`doc-updates` phases start, and it must merge before phase 5
([execution order](../notes/execution-order.md), contradiction C2).

## Inputs

- The completed task documents of the three previous mod-core phases (the architectural
  implications they surfaced).
- [The API surface](../notes/mod-core-api-surface.md) and
  [decisions and resolutions](../notes/decisions-and-resolutions.md) (durable content to carry into
  project docs).
- Existing docs: `docs/architecture/entity-ownership.md`, `type-entities.md`,
  `type-level-authorization.md`, `display-name-http.md`, `identity-model.md`, `AGENTS.md`,
  `README.md`, `model/README.md`, `gui/README.md`, `next-steps.md`, `api/openapi.fragment.yaml`.

## Outputs

- `entity-ownership.md` describing the owner domain, ownership subject, `created_by_profile_id`
  and immutability, with the "service_account ownership is under separate review" text and MF002
  removed.
- `type-entities.md`, `type-level-authorization.md` and `display-name-http.md` describing the new
  ownership default, function lists, owned-scope grants, `AuthorizeTypeIn`, the per-operation own
  arm and `include_subtypes`, with sudo and `assume` wording gone.
- The ADR's authorization-engine text aligned with decision D5 (own subject computed inside the
  generated functions).
- `AGENTS.md` (the MF002 convention replaced by the owner-domain convention, every changed package
  row, the cross-module SQLSTATE allocation of decision D27), `README.md`, `model/README.md`,
  `gui/README.md`, `next-steps.md` and OpenAPI descriptions current.
- `type-level-authorization.md` stating that liveness and profile availability belong to the host's
  authentication middleware and that `Authorize` applies only the operation-level assurance gate
  (decision D23).
- No link from any project doc into `plan/`.
