# Access Function Generator

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Goals

Bring mod-core's generated row-level access functions (`GrantTableGenerator`, the list-side half
of the authorization engine) in line with the ADR: owned-scope grants with exact and
`include_subtypes` type matching, the per-operation own arm that applies only to users' personal
profiles and never confers `impersonate`, and scope filtering so an owned-scope grant never acts as
an entity grant. This is mod-core's share of followup `rHzV`. It comes after the schema phase
because the own arm calls `profile_own_subject`, and before mod-authz and mod-users because they
must implement the same semantics on the single-row side and create the `grants` and
`authz_operations` columns the generator references. mod-core's own tests run against the stand-in
grant tables in `api/internal/authztest`, so the phase has no build dependency on mod-authz.

## Inputs

- `profile_own_subject` and the `profiles` table from the previous phase.
- `opctx.AuthContext` and `authz.AuthorizeTypeIn` from the first phase.
- The ADR's "Authorization engine" section; section 7.3 of [the API surface](../notes/mod-core-api-surface.md);
  decisions D5, D6 and D7 in [decisions and resolutions](../notes/decisions-and-resolutions.md).
- Existing code: `api/authz/setup/` (generator, qualifier, tests), `api/internal/authztest/`.

## Outputs

- A generator emitting four scope-aware arms with the unchanged
  `accessible_<slug>_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])` signature.
- Canonical-name lists extended with `authz_operations` and `profile_own_subject` (the coupling
  app-mfmanager's managed-mode rewriter must follow).
- Stand-in grant tables and stand-in authorizers matching the agreed mod-authz column names and the
  operation-implication invariant.
- Integration and parity tests covering owned-scope exact and subtype matching, the scope filter,
  the own arm's restriction to users' personal profiles, and `impersonate` never conferred by
  ownership.
- mod-core building, unit and integration tests green.
