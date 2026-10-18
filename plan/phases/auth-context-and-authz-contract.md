# Auth Context and Authorization Contract

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Goals

Replace mod-core's actor and sudo context model with the ADR's single authority subject, and fix
the authorization contract every Authorizer implementation codes against, before any schema
changes. It comes first because it is pure Go with no schema dependency, so mod-core stays green
at the end of the phase, and because every later mod-core phase (service create paths call
`AuthorizeTypeIn`) and every other participant (mod-users' middleware and Authorizer, mod-audit's
actor columns) builds on it. The phase also records the four resolved "Points to settle" in the ADR
so that every later implementer, in every project, reads the resolved text. It also adds the shared
`apiresp` action-required error (followup `Uure`, decision D29), so that a step-up refusal raised
by mod-users' engine anywhere renders as an action through `WriteError`; mod-authz 14 and mod-users
6 and 8 build on it.

## Inputs

- The ADR, `docs/architecture/identity-model.md` ("Authorization engine", "Sessions, tokens and
  the active profile", "Impersonation", "Points to settle at implementation").
- The resolutions and decisions D8, D18 and D29 in [decisions and resolutions](../notes/decisions-and-resolutions.md).
- The `opctx`, `authz` and `apiresp` contracts in sections 7.1, 7.2 and 7.9 of [the API surface](../notes/mod-core-api-surface.md).
- Existing code: `api/opctx/`, `api/authz/authz.go`, `api/authz/middleware.go`,
  `api/internal/authztest/`, and their call sites in `api/service/`, `api/httpapi/`, `api/entity/`;
  `api/apiresp/` (the action-required writer and `WriteError`).

## Outputs

- `opctx.AuthContext` with `WithAuthContext`, `Auth`, `ProfileID`, `WithSystemActor`; the actor
  and sudo accessors removed; every mod-core call site migrated.
- `authz.OwnerScopedTypeAuthorizer` and the fail-closed `authz.AuthorizeTypeIn` helper;
  `Authorizer` documentation of the four arms and the per-operation own arm; an anonymous-aware
  `RequireAuthenticated`/`RequireAuth` (401 for anonymous contexts).
- The ADR's "Points to settle" section rewritten as resolved decisions (a) to (d), the party-level
  `invite_only` removed, and the session sections aligned with resolution (c). The ADR also takes
  in the facts the other participants' planning passes settled (decisions D21 to D26): the
  user-owned person record and the owner-wide personal-party grant, the commit-first personal party,
  liveness in the authentication middleware, `login_handoff`, the 14 re-keyed foreign keys, and the
  pseudonymous relay subject.
- `apiresp.ActionRequired` and `*apiresp.ActionRequiredError`, rendered by `WriteError` as the
  action-required envelope with the code's bound status, with unit tests (task
  `004-apiresp-action-required-error`, ordered before the phase-closing task 003).
- `AGENTS.md` `opctx/`, `authz/` and `apiresp/` rows current.
- mod-core building, unit-tested and lint-clean.
