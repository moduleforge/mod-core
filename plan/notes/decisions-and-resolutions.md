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
| (b) Personal team plans | Creating a team plan from a personal profile idempotently creates the creator's `natural_person` party if none is linked, **owned by the user** (`owner_id` = the user principal), links it (`users.person_id`), and creates an explicit owned-scope `manage` grant held by the creator's personal profile with `target_id` = the person party and `target_type_id` NULL, so it covers everything the person party owns (billing account, team, team group, seat profiles, later team content) but never the person record itself (D7). This runs in its own transaction, committed before the purchase is authorized. Seats are party profiles of that party. A guest must upgrade to a full user first. | Uses only existing mechanisms (owned-scope grants, party profiles); keeps the own arm restricted to the user's own content. The ownership choice, the grant's scope and the commit-first ordering were settled by the mod-users and mod-billing passes (D21, D22). mod-core needs no change for any of them: the owner domain admits a user-owned legal entity. |
| (c) Several sessions in one browser | No authentication cookie. Access and any refresh tokens live in per-tab storage (`sessionStorage` or memory); the API accepts only `Authorization: Bearer`. This is the frontend contract. | Per-tab profiles require per-tab token state; a shared cookie silently couples tabs. The ADR's "Sessions, tokens and the active profile" section (HttpOnly session cookie renewal) is rewritten accordingly in the same ADR task, not only the points-to-settle section. |
| (d) Party-level `invite_only` | Dropped for v1. Only `apps.invite_only` exists; a party restricts its members to specific apps through group grants of `login`. Remove `party_authn_policies.invite_only` from the ADR. | Group `login` grants already express "this party's members may use these apps"; a second switch would duplicate it. |

The flag this note originally raised for the mod-users and mod-billing planners (resolution (b)
said the person party is owned by "itself", while the ADR's worked example has the user own it) is
settled. mod-users decision U1 makes the user the owner, and mod-billing's personal-party check
(`personal_party_of`) relies on it. D21 records the outcome.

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
| D12 | `core_ensure_system_actor(slug, name)` is SECURITY DEFINER, idempotent, creates principal, system actor row and personal profile, returns the principal id; mod-core's baseline seeds `anonymous`. EXECUTE is revoked from PUBLIC (a system actor's profile is operator-trusted); it is held by the function owner (migration-running role) and granted by app-mfmanager's managed-mode setup to the `mod_<module>_owner` roles of modules whose migrations seed system actors. | Callable from the migrations of any module that holds the grant (unblocks `billing.paddle_sync`) without letting an arbitrary database role mint an operator identity; mirrors the `types_create_entity_for` precedent (EXECUTE revoked from PUBLIC). |
| D13 | Profile status transitions and the personal-profile status rule are DB-enforced. | Cheap, write-path-independent, and they back the "ended is terminal" and "rejoining creates a new row" rules the uniqueness index relies on. |
| D14 | `created_by_profile_id` is an immediate (non-deferrable) foreign key to `profiles` and strictly immutable. | Matches "immutable" in the ADR; sign-up flows stamp the acting anonymous profile rather than the profile being created. |
| D15 | mod-core's code phases (schema, auth context and authorization contract, services/HTTP/GUI) run before every other participant. Its architecture-doc phase runs right after them and may overlap the first downstream phases; it must merge before the final coordination phase, and should merge before the downstream `doc-updates` phases. The final coordination phase runs after every other participant's last phase. The [master execution order](./execution-order.md) governs the cross-project order. | mod-core is the dependency root of every other project; its authorization-contract work has no build dependency on mod-authz because its integration tests use the existing stand-in grant tables (`api/internal/authztest`), updated to the agreed column names. The doc phase is no participant's build prerequisite: the binding contract is the API surface note plus the ADR rewritten in phase 1. mod-authz, mod-users and mod-workflows planned on that overlap (execution-order contradiction C2). |
| D16 | `AGENTS.md`, `README.md` and `model/README.md` rows change in the same task as the code they describe; the doc-updates phase reviews and completes them and owns the architecture documents. | Keeps each task's docs truthful at merge; the doc-updates phase is the review backstop. |
| D17 | The core-gui api-client defaults to per-tab token storage and `credentials: 'omit'`; `ProfileEditor` becomes `AccountEditor` without `is_admin`. | Resolution (c); "is admin" is no longer a user attribute (platform admin is an operator-party profile). |
| D18 | `AuthorizeTypeIn` is an optional capability with a fail-closed helper that falls back to `AuthorizeType`. | Same additive pattern as `TypeAuthorizer`; decorators and stubs without the capability deny owned-scope and own-arm creation rather than allow it. |
| D19 | `service_accounts` is keyed by `entity_id` (referencing `principals`), gains `app_id`, and service-account creation creates the personal profile in the same transaction, backed by a deferred "exactly one personal profile" check. | Follows the ADR sketch and invariant 4. |
| D20 | `profile_policy_confirmations`, `platform_settings` and `apps.invite_only` live in mod-core. | The ADR places them under mod-core; they are read by mod-users (sessions, liveness) and mod-authz (operator actors). |

### Decisions adopted from the other participants' planning passes

The other nine passes settled the following facts after this note was first written. They are
binding on mod-core's documentation tasks (phase 1 task `001-record-adr-resolved-decisions`, phase 4,
phase 5). None changes mod-core code or the API surface.

| ID | Decision | Reason |
|---|---|---|
| D21 | **The person record a user creates for themselves is owned by the user** (`entities.owner_id` = the user principal), whether created at sign-up, at guest upgrade or by `EnsurePersonalParty` (mod-users U1). The grant `EnsurePersonalParty` creates is an owned-scope `manage` grant held by the creator's personal profile, with `target_id` = the person party and **`target_type_id` NULL**: it covers everything the person party owns, not only its profiles (mod-users U2). The ADR's resolution (b) states both, replacing "owned by itself" and "`manage` on that party's profiles". | The ADR's decision text and worked example already have the user own their record. A user-owned record is reachable through the own arm for routine self-edits. A profile-only grant would force mod-billing and later modules to add one grant per type for the same party. D7 keeps the grant away from the person record itself. |
| D22 | **`EnsurePersonalParty` commits in its own transaction before the purchase is authorized** (mod-billing B6). This replaces resolution (b)'s "in the same transaction". The ADR states it as the general rule: a grant must be committed before an `Authorize` call can see it. | mod-users' production `Authorizer` reads grants through its own pool, so a grant in the caller's uncommitted transaction is invisible to it. The call is idempotent, so a later failed purchase leaves only a reusable person and grant. |
| D23 | **Liveness and profile availability run once per request in mod-users' authentication middleware**, in one SQL round trip (`mod_users.session_liveness`). Availability covers confinement, the party gate and the party `min_acr`. `Authorize` trusts the installed `AuthContext` and enforces only the operation-level assurance gate (`op.min_acr`, `op.max_auth_age`), and only for contexts that carry a `SessionID` or `CredentialID` (mod-users U5, U14). The ADR's "Sessions, tokens and the active profile", "Authorization engine" (prelude), "Assurance" and "Consequences" wording says so. mod-core's `docs/architecture/type-level-authorization.md` states it as part of the `Authorize` contract. | One query per request meets the ADR's zero-latency revocation without repeating the check in every `Authorize` call. System-actor and anonymous contexts are trusted or grant-less and skip both checks. mod-workflows, mod-repos and mod-tasks rely on this split. |
| D24 | **`auth_challenges.kind` gains `login_handoff`** (mod-users U7). The OIDC callback hands the tab a one-time `#handoff=<code>` (60-second TTL, single use) instead of a token in the redirect. The ADR's data-model sketch lists it. | Refresh tokens must not land in browser history. The ADR marks its names as a sketch, so the addition refines rather than changes it. |
| D25 | **The ADR's "13 foreign keys" are 14**: six in mod-tokens (`1103` to `1106`) and eight in mod-billing (`0902`, `0905`, `0906`, `0912`, three in `0913`, `0918`), each confirmed against code by its owner (mod-tokens decisions, mod-billing decisions). Re-keying splits by role. The billing owner moves to `entities.owner_id`. Seat holders move to a profile (`holder_profile_id`). Other **holder** columns move to the principal: mod-tokens subjects and device credentials to the user principal (`mod_users.users`), trial claimants and abuse-review subjects to the principal. **Actor** columns (who revoked, decided, excluded, lifted, invited, opened, resolved) move to the acting **profile** (mod-tokens T1, mod-billing B15). The ADR's impact note, its Billing section and [the migration note mapping](./migration-note-mapping.md) say so. | Each owner counted against its migrations. A profile's holder is immutable, so an actor profile yields the principal but not the reverse. Recording the profile matches `created_by_profile_id`, `invited_by_profile_id` and `grants.granted_by`. |
| D26 | **The mod-tokens relay keeps its pseudonymous `sub`** (`token_subjects.subject`, keyed 1:1 to the user principal), not the principal uuid (mod-tokens T9). Managed apps as OIDC relying parties do receive `sub` = principal uuid (mod-users `auth.IssueAudienceToken`, app-mfmanager M8). The ADR's offline-verifier bullet must not claim the principal uuid for the relay. | The pseudonym is a settled privacy property of the relay contract. The ADR's intent, that the subject identifies the principal and not a profile or an account, is met by the 1:1 mapping. |
| D27 | **SQLSTATE codes are allocated per module from its migration-number range**: mod-core `MF001` to `MF005` (`MF002` retired, never reused), mod-users `MF101` to `MF103`, mod-audit `MF401`, mod-authz `MF501` to `MF503`, mod-tasks `MF601`, mod-billing `MF901`. Modules whose migration range overlaps mod-core's mint no `MF` code and use standard codes: mod-repos raises `23514` (`check_violation`) for its container-owner triggers. mod-core's repository docs record this table (phase 4 task `002-review-repository-docs`). | Codes must not collide across composed schemas. mod-users U13, mod-authz A10, mod-audit D3, mod-tasks T11, mod-billing B26 and mod-repos R17 each chose their code on this rule. mod-core owns the lowest range and the existing convention, so its docs are the natural record. The shared standards are the long-term home (D28). |
| D28 | **mod-core does not edit the `docs/mf-standards` submodule.** The shared standards' identity-model updates are tracked in docs-mf-standards followups `UFNq` (authorization design, entity typing, schema ownership, managed-app navigation, HTTP error precedence) and `HIaZ` (audit op vocabulary). Bumping mod-core's submodule pin afterwards is a separate change that needs the user's consent (mod-core followup `UfN7` sets the precedent). mod-core's scans exclude the submodule and report its state. | docs-mf-standards is its own repository, and every consuming repository pins a copy. Editing it from this plan would fork the standards. |

### Decisions taken at the owner's plan review

The owner accepted D22 (commit-first personal party, mod-billing B6) and D27 (per-module SQLSTATE
ranges), and folded followup `Uure` into phase 1:

| ID | Decision | Reason |
|---|---|---|
| D29 | **`apiresp` gains a shared action-required error**, `apiresp.ActionRequired(action, message, path, data) error` returning `*apiresp.ActionRequiredError`, which `WriteError` renders as the action envelope with the code's bound status (API surface 7.9). Its `Unwrap` returns `ErrConflict` for a 409 action and `ErrForbidden` for a 403 action. mod-authz builds `ErrStepUpRequired` with it, and mod-users returns it for every step-up refusal. Phase 1 task `004-apiresp-action-required-error` delivers it, and phase 5 task 003 closes `Uure`. | A step-up refusal raised by mod-users' engine inside another module's service otherwise reaches clients as a plain 409, 403 or 500, because only handlers that special-case it call `WriteActionRequired` (mod-authz A20 and risk 4, mod-repos R11, mod-workflows risk 5). The fields are unexported and the constructor applies the writer's path guard, so the open-redirect check runs where the error is built. `Unwrap` keeps the `errors.Is(err, apiresp.ErrConflict)` property mod-authz A20 relied on. |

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
  task-worktree equivalents) are repointed at mod-core's plan worktree while the plan runs. The
  [repointing requirement](./execution-order.md#sibling-link-repointing) applies to every sibling
  each participant resolves, not only mod-core.
- **Execution order is not phase-number order.** mod-core holds the lowest global phase numbers, but
  its final phase must run last, after every other participant's final (drift-scan) phase. The
  [master execution order](./execution-order.md) lists every cross-project deadline.
- **Cross-plan requests outside mod-core's scope** (execution-order contradictions C4 to C6, C9,
  C10). Other participants requested `ProfileService.AdmitInTx` (mod-billing), a
  transaction-scoped principal read (mod-tokens) and a trusted OIDC-link helper (app-mfmanager) of
  mod-users. mod-users' reconciliation pass adds all three (its U22 to U24); those edits were
  uncommitted when this was written. Of the two mod-core followups the other plans raised, the
  shared `apiresp` action-required error (`Uure`) is folded into phase 1 (D29). Excluding the
  anonymous profile from `core_is_operator_profile` (`O75M`) stays an open followup outside this
  plan; mod-authz's explicit check keeps it harmless.
- **The doc-updates phase is registered among mod-core's phases**, before the final phase. A
  re-invocation of the planning procedure must not append a second, trailing doc-updates phase.
