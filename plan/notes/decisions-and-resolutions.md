# Decisions and Resolutions

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Records every planning decision mod-core's slice makes on top of the accepted ADR
(`docs/architecture/identity-model.md`) and the shared plan brief, with the reason for each, so
implementers do not re-litigate them and the doc-updates and final phases can carry the durable
ones into project docs. The contract these decisions produce is in
[the mod-core API surface](./mod-core-api-surface.md).

## Resolutions of the ADR's "Points to settle at implementation"

All four manager-recommended resolutions are adopted; none showed a concrete defect against the
ADR or the code. The ADR's section is rewritten to state them as decisions in the first phase, `auth-context-and-authz-contract`, so every later implementer reads the resolved text.

| Point | Resolution adopted | Reason |
|---|---|---|
| (a) Outside-collaborator enforcement | The per-request `min_acr` check uses the party of the **acting** profile (the profile in the token). A recorded confirmation (`profile_policy_confirmations`) exempts the collaborator only from the inviting party's credential/provider rule, never from `min_acr`. Group or grant membership never changes which party's policy applies. | One deterministic rule evaluated from the token alone; no per-grant policy lookups in the hot path; a weakened collaborator loses access at once through factor-removal revocation and the next-login gate. |
| (b) Personal team plans | Creating a team plan from a personal profile idempotently creates the creator's `natural_person` party if none is linked, links it (`users.person_id`), and in the same transaction creates an explicit owned-scope grant giving the creator's personal profile `manage` on that party's profiles; seats are party profiles of that party. A guest must upgrade to a full user first. | Uses only existing mechanisms (owned-scope grants, party profiles); keeps the own arm restricted to the user's own content. mod-core impact: the owner domain admits a self-owned legal entity (`owner_id = id`) as well as a user-owned one, so either ownership choice for that person record is representable (see the flag below). |
| (c) Several sessions in one browser | No authentication cookie. Access and any refresh tokens live in per-tab storage (`sessionStorage` or memory); the API accepts only `Authorization: Bearer`. This is the frontend contract. | Per-tab profiles require per-tab token state; a shared cookie silently couples tabs. The ADR's "Sessions, tokens and the active profile" section (HttpOnly session cookie renewal) is rewritten accordingly in the same ADR task, not only the points-to-settle section. |
| (d) Party-level `invite_only` | Dropped for v1. Only `apps.invite_only` exists; a party restricts its members to specific apps through group grants of `login`. Remove `party_authn_policies.invite_only` from the ADR. | Group `login` grants already express "this party's members may use these apps"; a second switch would duplicate it. |

Flag for the mod-users and mod-billing planners (not a mod-core decision): resolution (b) says the
created person party is owned by "itself", while the ADR's worked example has the user's own person
record owned by the user. mod-core supports both; the service that creates it must pick one and
record it.

## Planning decisions

| ID | Decision | Reason |
|---|---|---|
| D1 | The `user` **type** is seeded in mod-core (child of `principal`); the `users` table and user-only invariants stay in mod-users. | mod-core's own invariants (owner domain, party-profile holder, ownership subject, self-default) reference `user` by slug; seeding it in mod-core makes them well-defined and testable without mod-users, and the ADR's "(mod-users)" annotation concerns the `users` table. |
| D2 | One owner-domain trigger (SQLSTATE `MF003`) replaces MF002, mod-users' `entities_no_system_actor_owner`, and the never-built MF003 service-account rule. `MF002` is retired, never reused. | The ADR's generalized rule; one check instead of three; a fresh code avoids conflating the old "person self-owned" meaning with the new domain rule. |
| D3 | The insert-time self-owner default applies only to `user`. | Natural persons are now owned by whoever recorded them and service accounts may not own themselves; a bring-your-own user is self-owned and only a trigger can see `NEW.id`. |
| D4 | One `core_create_entity(type, owner, created_by)` replaces `core_create_entity` and `core_create_entity_with_owner`. | Every creation now stamps a creator and a resolved owner, so the owner-less variant has no remaining caller; one seam is simpler for app-mfmanager to shadow. |
| D5 | The own subject is computed inside the generated `accessible_*` functions (`profile_own_subject(p_actor_entity_id)`); the function signature and parameter name stay. | The ADR's "own_subject parameter" would change every list query in every module for no gain: the actor parameter already is the profile and the lookup is one primary-key probe. The ADR wording is updated in the doc-updates phase. |
| D6 | The generated own arm tests `ownership_confers` over the satisfied-by closure, backed by a mod-authz invariant: an operation implying a non-conferring operation is non-conferring. | Keeps the list-function signature; makes the closure test exact; `impersonate` can never be reached through ownership (followup `rHzV`). |
| D7 | `WildcardAdmin` and `GrantedTarget` consider only `scope = 'entity'` grants. | An owned-scope grant's `target_id` is an owner (a party), not a granted entity; without the filter, "everything Acme owns" would also grant authority over Acme's own record. |
| D8 | `opctx.AuthContext` replaces the actor and sudo accessors outright (no transitional shims); it carries an `Anonymous` flag and `RequireAuthenticated` answers 401 for anonymous contexts. | The global constraint excludes backward compatibility; mod-core's phases all execute before any consumer project, so shims would never be exercised. The anonymous actor exists so that unauthenticated requests carry a grant-less profile; treating it as authenticated would blur 401 and 403. |
| D9 | `service.Profile` (the composite entity view) is renamed `service.EntityView`; `GetSelf` is removed. | "Profile" now names the authority subject; keeping both meanings in one package invites bugs. `/v1/me` is mod-users' route and needs user, person and profile data mod-core does not have. |
| D10 | `organizations` keyed by `entity_id`, `legal_form` NOT NULL without default, encrypted `tax_id` column (named like `ssn`, without an `_enc` suffix), `registration_number`; tax id type label `TIN`; routes `/v1/entities/organizations`. | Follows the ADR; a legal form must be chosen deliberately; `EIN` is a US-only label for what is now a generic jurisdiction-qualified number. |
| D11 | `platform_settings` is a set-once singleton with `core_claim_operator_party` as the bootstrap race arbiter. | Gives mod-users' setup-token bootstrap a database-level single winner, replacing the unlocked `count(*)` race. |
| D12 | `core_ensure_system_actor(slug, name)` is SECURITY DEFINER, idempotent, creates principal, system actor row and personal profile, returns the principal id; mod-core's baseline seeds `anonymous`. | Callable from any module's migrations (unblocks `billing.paddle_sync`); mirrors the `types_create_entity_for` managed-mode precedent. |
| D13 | Profile status transitions and the personal-profile status rule are DB-enforced. | Cheap, write-path-independent, and they back the "ended is terminal" and "rejoining creates a new row" rules the uniqueness index relies on. |
| D14 | `created_by_profile_id` is an immediate (non-deferrable) foreign key to `profiles` and strictly immutable. | Matches "immutable" in the ADR; sign-up flows stamp the acting anonymous profile rather than the profile being created. |
| D15 | mod-core's code phases (schema, auth context and authorization contract, services/HTTP/GUI) and its architecture-doc phase run before every other participant; the final coordination phase runs after every other participant's last phase. | mod-core is the dependency root of every other project; its authorization-contract work has no build dependency on mod-authz because its integration tests use the existing stand-in grant tables (`api/internal/authztest`), updated to the agreed column names. |
| D16 | `AGENTS.md`, `README.md` and `model/README.md` rows change in the same task as the code they describe; the doc-updates phase reviews and completes them and owns the architecture documents. | Keeps each task's docs truthful at merge; the doc-updates phase is the review backstop. |
| D17 | The core-gui api-client defaults to per-tab token storage and `credentials: 'omit'`; `ProfileEditor` becomes `AccountEditor` without `is_admin`. | Resolution (c); "is admin" is no longer a user attribute (platform admin is an operator-party profile). |
| D18 | `AuthorizeTypeIn` is an optional capability with a fail-closed helper that falls back to `AuthorizeType`. | Same additive pattern as `TypeAuthorizer`; decorators and stubs without the capability deny owned-scope and own-arm creation rather than allow it. |
| D19 | `service_accounts` is keyed by `entity_id` (referencing `principals`), gains `app_id`, and service-account creation creates the personal profile in the same transaction, backed by a deferred "exactly one personal profile" check. | Follows the ADR sketch and invariant 4. |
| D20 | `profile_policy_confirmations`, `platform_settings` and `apps.invite_only` live in mod-core. | The ADR places them under mod-core; they are read by mod-users (sessions, liveness) and mod-authz (operator actors). |

## Components confirmed to belong to other projects

Confirmed against the ADR and the code; mod-core does not plan them:

- `users`, `user_identifiers`, credentials and per-kind subtables, `auth_challenges`, `oidc_providers`
  changes, `party_authn_policies`, `credential_party_authorizations`, `sessions`, `session_factors`,
  liveness, landing, invitations, bootstrap, impersonation, and the production `Authorizer` and
  `AuthorizeTypeIn` (`api/internal/authz/authz.go`): **mod-users**.
- `authz_operations` changes (`ownership_confers`, `min_acr`, `max_auth_age`, `assume` renamed
  `impersonate`, `credentials`, `login` retargeted to apps), `grants` changes, actor and member
  triggers, the operator-actor grant trigger: **mod-authz**. The access-function **generator**
  itself (`api/authz/setup/grant_table.go`) is mod-core code and is planned here.
- The `profile` display-name renderer (it needs the holder user's name): **mod-users**, through the
  existing display registry.
- Removing mod-users' `system_actor` seed, `system_actors` table and `entities_no_system_actor_owner`:
  **mod-users** (mod-core adds the replacements).

## Load-bearing coordination risks (for the manager)

- **Sibling builds resolve mod-core to its main checkout.** Every consuming module's `api/go.mod`
  uses `replace ... => ../../mod-core/...`, and the `worktrees/plan/mod-core` and
  `worktrees/mod-core` entries in sibling projects are symlinks to the mod-core main checkout, not to
  mod-core's plan worktree. Downstream tasks will therefore compile and migrate against mod-core's
  working branch, which does not carry this plan's changes until close-out, unless the symlinks (or
  task-worktree equivalents) are repointed at mod-core's plan worktree while the plan runs.
- **Execution order is not phase-number order.** mod-core holds the lowest global phase numbers, but
  its final phase must run last, after every other participant's final (drift-scan) phase.
- **The doc-updates phase is registered among mod-core's phases**, before the final phase. A
  re-invocation of the planning procedure must not append a second, trailing doc-updates phase.
