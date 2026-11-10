# Identity Model

## Purpose and scope

This is the architecture decision record for the ModuleForge identity, authentication and
authorization foundation: who authenticates (principals), how they prove it (credentials and
sessions), in what capacity they act (profiles), for whom (parties), and who owns what they create.
It records the final decisions, why they were made, the alternatives that were rejected, and the
extension points deliberately left for later.

**Status: Accepted, 2026-10-18. Implemented, 2026-11-09.** The [migration and impact notes](#migration-and-impact-notes)
record, as history, what the implementation changed in the earlier schema and contracts.

The design spans several modules (mod-core, mod-users, mod-authz, mod-audit, mod-billing,
mod-tokens, mod-repos, mod-workflows, app-mfmanager). It is recorded here because mod-core owns the
entity type tree, ownership rules and the authorization contract the rest builds on. This document
is not an implementation plan: it names no stages or tasks, and table and column names are a sketch
of the key constraints, not final DDL.

## Table of contents

1. [Context](#context)
2. [The model in one sentence](#the-model-in-one-sentence)
3. [Glossary](#glossary)
4. [Type tree](#type-tree)
5. [Data model](#data-model)
6. [Decisions](#decisions)
   - [Principals, users and the personal profile](#principals-users-and-the-personal-profile)
   - [Party profiles](#party-profiles)
   - [Credential gating and profile availability](#credential-gating-and-profile-availability)
   - [Sessions, tokens and the active profile](#sessions-tokens-and-the-active-profile)
   - [Platform administration and bootstrap](#platform-administration-and-bootstrap)
   - [Ownership and created-by](#ownership-and-created-by)
   - [Authorization engine](#authorization-engine)
   - [Outside collaborators](#outside-collaborators)
   - [Impersonation](#impersonation)
   - [Assurance](#assurance)
   - [Credentials](#credentials)
   - [Machine principals, system actors, guests and apps](#machine-principals-system-actors-guests-and-apps)
   - [Organizations](#organizations)
   - [Billing](#billing)
   - [Invariants: database versus service layer](#invariants-database-versus-service-layer)
7. [Consequences](#consequences)
8. [Alternatives rejected](#alternatives-rejected)
9. [Deferred extension points](#deferred-extension-points)
10. [Migration and impact notes](#migration-and-impact-notes)
11. [Resolved implementation decisions](#resolved-implementation-decisions)
12. [Related documents](#related-documents)

## Context

When the decision was made, three different things were fused, and the fusion caused most of the
identity defects. This section is written as the situation stood then; the sections that follow
record what replaced it:

- **The login identity.** `user_accounts` is a mod-users table outside the entity type tree. Its
  `account_holder` column is a unique foreign key to `legal_entities`, so there is one account per
  legal entity and every credential (password, email code, OIDC identity, guest token, SSH key)
  hangs off that account.
- **The authorization subject.** The effective actor is the account holder, a `natural_person` or
  other legal entity. There is no notion of acting *for* an organization as distinct from acting as
  oneself.
- **The accountable owner.** `entities.owner_id` doubles as "who created this" because a
  self-owned person is both.

The resulting problems:

- The generic `service_account` type has no credential path. app-mfmanager's `app_service_identity`
  sits under `legal_entity` as a workaround so it can hold a user account, and logs in with a
  derived `.invalid` email and a random password. Its only defense against OIDC email-link takeover
  is that domain.
- "Actor-capable" has three conflicting definitions: mod-workflows accepts `natural_person` or
  `service_account`, actor groups accept `legal_entity` descendants, and grants accept any entity.
- The ownership arm grants every operation, including `assume` and `grant`, to the owner.
  Followup `rHzV` asked for a per-operation ownership arm.
- Assume ("sudo") is a JWT claim with inverted naming. Nesting it loses the real administrator from
  the token and the audit log.
- Sessions are stateless 24-hour JWTs with no revocation, no assurance level and no MFA.
- The first account ever created gets a wildcard `manage` grant through an unlocked `count(*)`,
  which two concurrent first sign-ups can both win.
- A tenant (app-lexsocius's "every grant against the firm") cannot be expressed except by
  per-entity grants or global type grants, and a global `manage` grant on the `natural_person` type
  is admin-equivalent.

The owner proposed an `actor_profiles` refactor: profiles as the authorization point, credentials
("authentication paths") associated with a legal entity to select the available profile set, and
`app_service_identity` in place of `service_account`. Two architect review rounds and two rounds of
owner feedback refined it into the design below. There is no production release, every database is
reset, and refactor cost is not a constraint: the goal is a stable foundation for every application
type (app-mfmanager and app-lexsocius among them).

## The model in one sentence

*A **principal** proves who it is with **credentials** in a **session**, acts as one of its
**profiles**, and that profile's **grants** (plus ownership by its holder) decide; what it creates is
owned by the profile's **ownership subject**.*

## Glossary

| Term | Definition |
|---|---|
| **principal** | The authenticatable "who": something that proves its identity. Abstract type. Subtypes: `user`, `service_account`, `system_actor`. A principal never holds authority directly. |
| **user** | A human principal. Replaces `user_accounts`, and is an entity. It may link to a `natural_person` party (`users.person_id`). |
| **managed user** | A user created and owned by an organization (`users.managing_party_id`). It has no personal profile and acts only for that organization. |
| **service account** | A machine principal. It has non-interactive credentials only, an accountable owner, and exactly one profile. `app_service_identity` is its app-mfmanager subtype. |
| **system actor** | A platform-internal principal (`anonymous`, `billing.paddle_sync`). It has no credentials and no sessions, never owns, and may hold grants. |
| **credential** | One authenticator held by one principal: password, email OTP, OIDC identity, SSH key, API key, anonymous device token; later passkey, TOTP, mTLS, federated JWT. Replaces the proposal's "authentication path". |
| **identifier** | An address a user is known by (email, phone, username). It is **not** a credential: "work email" and "personal email" are identifiers. |
| **login context** | The set of credentials verified in the current session (its factors), with the derived assurance (`acr`, `amr`, `auth_time`). Party gates are evaluated against it. |
| **session** | One authentication event and its lifetime: principal, factors, assurance, and an optional impersonator. The unit of revocation. |
| **profile** | **The authority subject.** Every grant actor, actor-group member, effective actor and impersonation target is a profile. A profile has exactly one **holder** principal and acts either for the holder (a **personal profile**, `party_id` NULL) or for a **party** (a **party profile**, with a lifecycle: invited, active, suspended, ended). |
| **party** | A `legal_entity`: an accountable person or organization that can own things and be acted for. It never authenticates. |
| **organization** | A legally independent party (corporation, LLC, partnership, nonprofit, public body, trust). Replaces `corporation`. |
| **operator party** | The party that runs the deployment. The only party whose profiles may hold platform-wide (wildcard) authority. |
| **owner** / **owner domain** | `entities.owner_id`: the accountable owner. The domain is NULL, a `user`, or any `legal_entity`. Profiles, service accounts, system actors, groups and apps never own. |
| **ownership subject** | For a profile, the owner its creations get: the party (party profile), the holder user (a user's personal profile), or the service account's owner (a service account's profile). |
| **created by** | `entities.created_by_profile_id`: the profile that created the row. Immutable, and never an authority input. |
| **grant** | An entitlement held by a profile or actor group: entity-scoped (one target), owned-scoped (everything an owner owns, optionally of one type), or wildcard. |
| **actor group** | A set of profiles (or groups) that receives grants together. It is not a profile. |
| **party authn policy** | A party's gate on entering its profiles: which credentials count, a required IdP, and a minimum `acr`. |
| **credential authorization** | A party's statement that one credential is acceptable evidence for acting for it. |
| **confinement** | `credentials.confined_to_party_id`: a session that used this credential may act only for that party. |
| **impersonation** | Acting in someone else's profile with your identity recorded as `act`. It is not nestable. Replaces `assume`. |
| **app** | A registered client application (`apps`). A session audience and access gate, not a principal and not an owner. |

The proposal's "actor profile" is this design's **profile**. The intermediate review terms
"membership" (the principal × party row) and "capacity" (what a session acts as) are retired: they
collided with actor-group membership and billing seats.

## Type tree

```text
entity
├── legal_entity (abstract party)       natural_person | organization (legal_form column)
├── principal (abstract; principals: disabled_at)
│   ├── user                 (mod-users)  users
│   ├── service_account      (mod-core)   service_accounts └── app_service_identity (app-mfmanager)
│   └── system_actor         (mod-core)   system_actors
├── profile                  (mod-core)   profiles   ← the ONLY authority subject
├── app                      (mod-core)   apps       (client/audience; not principal, not owner)
├── authz_actor_group / authz_target_group (mod-authz, unchanged)
└── domain types (billing_account, team, repository, node, task, …)
```

The sentinel `type` root and type entities are unchanged ([Type Entities](./type-entities.md)).

## Data model

<!-- For AI agents and non-visual readers, the following diagram is explained in detail in the subsequent text -->
![Entity-relationship diagram of principals, credentials, sessions, profiles, parties, grants and ownership](./identity-model-er.svg?sanitize=true)

The diagram (source: [identity-model-er.mmd](./identity-model-er.mmd)) shows these relationships:

- A **principal** holds **credentials**, is the holder of **profiles**, and authenticates
  **sessions**.
- A **session** is verified by one or more **session factors**, each naming a credential.
- A **party** (legal entity) is acted for by party profiles, publishes at most one **party authn
  policy**, and issues **credential party authorizations** for credentials.
- A credential may be confined to one party (`confined_to_party_id`) and may name a landing profile
  (`default_profile_id`).
- A profile is the actor of **grants** and may be a member of **actor groups**.
- Every **entity** has an optional owner (a user or a party) and an optional created-by profile.
- A **user** optionally links to a **natural person** party (`person_id`).

The key tables, constraints only:

```sql
-- mod-core
entities           + created_by_profile_id BIGINT NULL -> profiles (immutable); owner_id immutable (transfer reserved)
organizations      (entity_id PK -> legal_entities, legal_name, legal_form CHECK(...), jurisdiction,
                    registration_number, tax_id_enc)                 -- replaces corporations
principals         (entity_id PK -> entities, disabled_at, disabled_reason)
service_accounts   (entity_id PK -> principals, label, app_id NULL -> apps)  -- owner NOT NULL, != self, in owner domain
system_actors      (entity_id PK -> principals, slug UNIQUE)          -- seeded via core_ensure_system_actor()
profiles           (entity_id PK -> entities, holder_id NOT NULL -> principals, party_id NULL -> legal_entities,
                    status CHECK IN ('invited','active','suspended','ended'), source CHECK IN ('manual','idp_jit','scim'),
                    invited_by_profile_id NULL, started_at, ended_at, end_reason)
                    UNIQUE (holder_id) WHERE party_id IS NULL
                    UNIQUE (holder_id, party_id) WHERE status <> 'ended'
profile_policy_confirmations (profile_id, party_id, confirmed_by_profile_id, confirmed_at, PK(profile_id, party_id))
                    -- outside-collaborator policy-mismatch confirmations
apps               + invite_only BOOL DEFAULT false
platform_settings  (singleton: operator_party_id -> legal_entities, allow_byo_identity, allow_platform_grants)
-- mod-users
users              (entity_id PK -> principals, person_id NULL -> natural_persons, managing_party_id NULL -> legal_entities,
                    is_guest, default_profile_id NULL -> profiles, default_app_id NULL -> apps)
user_identifiers   (id, user_id, kind CHECK IN ('email','phone','username'), value_canon, verified_at,
                    UNIQUE (kind, value_canon))
credential_kinds   (kind PK, class CHECK IN ('interactive','non_interactive'), factor, base_acr, phishing_resistant, service_allowed)
credentials        (id, uuid, principal_id -> principals, kind -> credential_kinds, label,
                    confined_to_party_id NULL -> legal_entities, default_profile_id NULL -> profiles,
                    created_by_profile_id, created_at, last_used_at, expires_at, revoked_at, revoke_reason)
cred_password(credential_id PK, identifier_id NULL, hash)   cred_email_otp(credential_id PK, identifier_id NOT NULL)
cred_oidc(credential_id PK, provider_id, issuer, subject, UNIQUE(issuer, subject))
cred_ssh_key(credential_id PK, key_type, public_key, fingerprint)  -- UNIQUE(fingerprint) WHERE active
cred_api_key(credential_id PK, client_id UNIQUE, secret_hash)      cred_anon(credential_id PK, token_hash UNIQUE)
-- reserved: cred_totp, cred_passkey, cred_mtls, cred_federated_jwt
auth_challenges    (id, kind CHECK IN ('email_code','verify_identifier','password_reset','step_up','login_handoff'),
                    identifier_id NULL, credential_id NULL, code_hash, expires_at, consumed_at)
oidc_providers     + party_id NULL, jit_mode CHECK IN ('none','byo','managed'), trust_acr
party_authn_policies (party_id PK, credential_rule CHECK IN ('any','authorized','provider'),
                    required_oidc_provider_id NULL, min_acr SMALLINT DEFAULT 1)
                    -- reserved: max_session_age, allow_operator_impersonation
credential_party_authorizations (credential_id, party_id, authorized_by_profile_id, authorized_at, PK(credential_id, party_id))
sessions           (id, uuid, principal_id, app_id NULL, acr, amr TEXT[], auth_time, impersonator_session_id NULL -> sessions,
                    impersonated_profile_id NULL -> profiles, impersonation_reason, created_at, last_seen_at,
                    expires_at, revoked_at, revoke_reason)
session_factors    (session_id, credential_id, verified_at, PK(session_id, credential_id))
-- mod-authz
authz_operations   + ownership_confers BOOL, min_acr SMALLINT, max_auth_age INTERVAL NULL; 'assume' -> 'impersonate'; + 'credentials'
grants             + scope CHECK IN ('entity','owned') DEFAULT 'entity', target_type_id NULL (only when scope='owned'),
                   + include_subtypes BOOL DEFAULT false
-- mod-billing
billing_accounts   become entities owned by the paying party (one per party: service-layer rule, no unique index)
teams              become entities owned by the same party; + actor_group_id
seat_assignments   holder_user_account_id -> holder_profile_id
-- mod-audit
audit_log          actor_entity_id (= profile), + principal_id, impersonator_principal_id, session_id, credential_id; - sudo_actor_entity_id
```

The following tables and channels are replaced: `user_accounts`, `auth_local`, `email_codes`,
`password_resets`, `auth_oidc_identities`, `anon_tokens`, `mod_users.ssh_public_keys` and
`apps_user_accounts` (with its unread `roles` column; app access becomes a `login` grant), plus the
unread role channels `Principal.Roles`, `UserContext.AppRoles` and `NewUserResolver`'s `adminRole`
parameter.

## Decisions

### Principals, users and the personal profile

- **`principal`** (not `actor`) is the authenticatable root, and **`user`** is the human principal.
  `user_accounts` is superseded; the name `user_account` is not kept because the row is now an
  entity in the type tree, and "account" collided with billing accounts.
- **`natural_person` is a party a user links to**, not the human principal. A person record is owned
  by whoever recorded it: an organization for CRM, client and KYC records, or the user for their
  own record. `users.person_id` is not unique. Linking to a person record owned by someone else
  needs a verified claim the owning party approves; otherwise a new person owned by the user is
  created. Guests have no person.
- **One personal profile per principal**, not one per application. It is created with the
  principal, has `party_id` NULL, and its ownership subject is the holder user. The application
  lives on the session instead: `sessions.app_id` and the token `aud` identify it, and
  `users.default_app_id` stays as a UX preference. Apps that compose the same module share its rows
  by design, so a per-app personal profile would make content created in app A invisible in app B.
  In each app the user still sees exactly one personal profile.
- **Both organization models are supported** with the same profile row:
  - *Bring-your-own identity:* the user is self-owned, has a personal profile, and holds party
    profiles in any number of parties.
  - *Organization-managed identity:* the user has `managing_party_id = X` and is owned by X. It has
    no personal profile, holds profiles only in X, and X can disable it. app-lexsocius's "every
    account in exactly one tenant, immutable" is this model.
- **Kill switch:** `principals.disabled_at` disables every profile of that principal on the next
  request.
- **Self-service account management** (own password, keys, identifiers) authorizes on
  `session.principal = target principal` plus step-up, not through grants, so it works from any of
  the user's profiles.

### Party profiles

A party profile is the two-key row (holder principal, represented party) plus a lifecycle. It
answers "in what capacity is this human acting right now?".

| Aspect | Rule |
|---|---|
| Holder | `profiles.holder_id → principals`. In v1 a party profile's holder must be a `user`; service-account party profiles are reserved. |
| Party | `profiles.party_id → legal_entities`; NULL for the personal profile. **Both `organization` and `natural_person` parties are supported in v1**, so an individual can sign up for a team account on their personal profile and act for their own person party (see [Billing](#billing)), and an attorney or accountant can act for a client. |
| Who creates | A profile of the party holding `create` on type `profile` within that party (`AuthorizeTypeIn`), a party-bound IdP's JIT path, or SCIM (reserved). |
| Invitation | `status='invited'`. The holder accepts from any of their own sessions, giving `active`. Managed users and IdP-JIT profiles start `active`. |
| Status | `invited → active ⇄ suspended → ended`. `ended` is terminal; rejoining creates a new row. At most one non-ended row per (holder, party). |
| Source | `manual`, `idp_jit`, or `scim` (reserved). |
| Owner | The party. The holder never owns it, so the holder's own arm cannot control it. |
| Revocation | A party admin suspends or ends it; the holder may end it ("leave"). |
| Session impact | Immediate: every request re-checks that the token's profile is active, so no cascade triggers are needed. |

**What a profile is not.** It is not actor-group membership and not an entitlement. A profile is
*who* you act as, an actor group is a *set of profiles* that shares grants, and a grant is the
*entitlement*. Example: John's Acme profile is a member of Acme's "Editors" group, and the group
holds an owned-scope `update` grant on Acme documents.

**Worked example.**

1. John signs up with personal Google: user `U1` (self-owned), credential `C1` (OIDC, Google),
   personal profile `PR1` (holder U1, party NULL), and natural person `P1` (owned by U1,
   `U1.person_id = P1`).
2. Acme LLC is organization `O1` with policy `credential_rule='authorized'`. Acme admin Alice,
   acting as her Acme profile, invites John: `PR2` (holder U1, party O1, status invited, owner O1,
   `invited_by_profile_id` = Alice's profile).
3. John accepts, so `PR2` becomes active. Alice adds PR2 to the "Editors" group.
4. John adds a password `C2` bound to identifier `john@acme.com`; Alice authorizes C2 for Acme
   (`credential_party_authorizations`). He sets `C2.default_profile_id = PR2`.
5. Login with C1 lands in PR1; PR2 is listed but locked ("sign in with an Acme-authorized
   credential"). Login with C2 lands in PR2.
6. In PR2 John creates document `D1`: `owner_id = O1`, `created_by_profile_id = PR2`. In PR1 the own
   arm compares `owner_id = U1` and nothing grants PR1 anything in Acme, so **D1 is invisible**. An
   object created while acting as an admin is never reachable from a lesser profile merely because
   the same human holds both.
7. John also consults for Beta Corp (`O2`, policy `any`), so `PR3` (holder U1, party O2) is
   reachable with C1: one credential, three parties, no duplicates.
8. John leaves Acme: PR2 is ended and tokens naming PR2 fail on the next request. C2's authorization
   for O1 is deleted, and C2 is revoked if it was confined to O1. D1 stays Acme's. U1, PR1, PR3 and
   personal content are untouched.

### Credential gating and profile availability

The gate's value is that *a stolen or phished personal credential must not reach the admin
profile*. Anything the holder can edit from a personal session fails that test. If one secret
unlocks both "logins", the email typed is a hint, not proof: it may choose where a session lands,
but it cannot be a security gate.

**Decision:** gating is party-published policy plus party-controlled credential authorizations,
plus two optional per-credential fields, `default_profile_id` (landing) and `confined_to_party_id`
(confinement). **Confinement is in v1.**

A profile `p` is **available** to a session `s` when all of these hold:

1. `p.holder = s.principal`, `p` is active, and the principal is not disabled.
2. **Confinement:** for every factor `f` of `s` with `f.confined_to_party_id` set,
   `p.party_id = f.confined_to_party_id`. A confined credential therefore hides the personal
   profile (and every other party's profiles) for that session.
3. **Party gate** (skipped when `p.party_id` is NULL). The policy of `p.party_id` is satisfied by
   some factor of `s`:
   - `any` passes;
   - `authorized` needs a factor in `credential_party_authorizations` for the party, or confined
     to it;
   - `provider` needs an OIDC factor from the party's `required_oidc_provider_id`;
   - and in every case `s.acr ≥ min_acr`.

**Landing.** The session lands on the first available profile among: the login credential's
`default_profile_id`, then `users.default_profile_id`, then the personal profile, then the only
available profile; otherwise the user is prompted. There is no "every profile set has a default"
constraint. **Locked profiles** (rule 3 fails) are shown with a remedy; satisfying it (for example,
signing in with Acme's IdP) **adds a factor to the same session** (step-up).

**Who may create an authorization or confinement:** only a party admin, or a session that already
satisfies the party's gate through another factor (the GitHub "authorize this key for SSO" pattern).
Credentials JIT-created from a party-bound IdP are confined to that party by default.

The owner's case is delivered: john@business, authorized for (or confined to) the party, lands in
the admin profile; john@personal lands in the personal profile with the admin profile locked. When
"admin" means platform admin, the party is the operator party
([Platform administration and bootstrap](#platform-administration-and-bootstrap)).

Counter-cases that a structural credential-to-party binding would break, and how this design handles
them:

| Case | Outcome |
|---|---|
| One SSH key for personal repos and two clients' repos (active fingerprints are globally unique) | One unconfined credential. SSH has no selection channel, so mod-repos derives the profile from the repository's owner: the principal's available profile in that party, else the personal profile. A client with `authorized` policy must authorize the key; otherwise the push is denied with "key not authorized for X". |
| Passkey (per device and relying party) | Unconfined. It satisfies `min_acr`, and the user authorizes it for parties that demand authorization. |
| Consultant with one Google login at three firms | One credential, three party profiles. A firm that demands its own IdP issues a guest IdP account: one more `cred_oidc` row on the same principal, confined to that firm. |
| Departure | The profile is ended (instant effect), the party's authorizations are deleted, and credentials confined to the party are revoked. A managed user is disabled. |
| Email as contact data | Identifiers stay contact and lookup data (mod-contacts already models personal and professional contact points). Only a credential bound to an identifier (password or email OTP) is evidence. |
| Shared mailbox (`support@x.com`) | Never a credential. Shared authority is an X-owned actor group of individual profiles. |

### Sessions, tokens and the active profile

Every claim fits in a JWT, but a self-contained JWT cannot stop being valid before `exp`.
Departure, a disabled principal, logout, a stolen token and an ended impersonation all need state.
Refresh-token rotation with reuse detection needs a server row too, which is a session table under
another name.

**Decisions:**

- **A `sessions` row is the revocation unit.** It records principal, app, factors
  (`session_factors`), `acr`, `amr`, `auth_time`, and impersonation fields.
- **The active profile rides on the token, not on the session row.** The carrier is an EdDSA JWT
  with `iss`, `aud` (app), `sub` (principal uuid), `sid`, `prof` (profile uuid), `acr`, `amr`,
  `auth_time`, `act.sub` when impersonating, and a 1-hour `exp`. No cookie carries authentication:
  each tab renews its access token with its own refresh token, and the API accepts only
  `Authorization: Bearer`.
- **Several tabs may use different profiles of the same session.** A profile switch mints a new
  token for the same `sid` after re-running the availability check; it writes nothing to the
  session row. Renewal re-runs the check for the profile the token names, so policy changes take
  effect at the next renewal at the latest.
- **Per-tab token storage is a frontend requirement.** The access token, any refresh token, and with
  them the active profile, are held per tab (`sessionStorage` or memory), never in storage shared
  across tabs, and there is no authentication cookie. Each tab holds its own refresh lineage, and a
  new tab forks one from a valid access token (mod-users U6). The short-lived `oidc_state` CSRF
  cookie of the OIDC login flow carries no authentication.
- **Separate logins are separate sessions.** A new login creates a new session; adding a factor to
  an existing session (step-up) does not. Confinement therefore only hides the personal profile of a
  session that itself used a confined factor.
- **Every request validates liveness once, in the authentication middleware,** in one database
  round trip: session not revoked or expired, principal not disabled, `prof` active and held by `sub`
  (or by the impersonation's target), and the profile still available (confinement, party gate and
  party `min_acr`). `Authorize` trusts the installed context. Only contexts carrying the explicit
  system-actor marker (`opctx.IsSystemActor`) and the anonymous context skip the check. Revocation latency is zero, or the cache TTL if a cache is
  added later.
- **The OIDC login return hands the tab a one-time code,** exchanged for that tab's tokens (a
  `login_handoff` challenge); a token is never placed in the redirect.
- **Non-interactive calls** (API key, SSH, client credentials) carry `cid` (credential) instead of
  `sid`, and liveness checks the credential. An API key goes through client credentials and yields a
  JWT with `prof` = the credential's `default_profile_id` (or the personal profile) and a 15-minute
  `exp`. SSH presents the key and the profile is derived from the target.
- **Offline verifiers.** Managed apps as OIDC relying parties receive separately minted,
  audience-bound tokens with `sub` = principal uuid. The mod-tokens relay keeps its own pseudonymous
  subject, keyed one-to-one to the user principal, and never carries the principal uuid.

Computing liveness per request replaces three families of cascade-revocation triggers.

### Platform administration and bootstrap

- **Platform admin is a profile in the operator party.** `platform_settings.operator_party_id`
  names the party that runs the deployment; only its profiles (and the operator actors listed under
  [Authorization engine](#authorization-engine)) may hold wildcard or type-entity grants. A personal
  login therefore never carries admin authority.
- **The owner may hold both a personal profile and an admin profile.** The admin profile is gated by
  the operator party's authn policy, which is how "the business login exposes the admin profile, the
  personal login does not" is delivered for platform administration.
- **First-run bootstrap is setup-token only, self-host included.** Presenting the setup token
  creates the operator party, the first user, that user's admin profile in the operator party, and
  the wildcard `manage` grant on that profile. For a single-person self-host the operator party may
  be the operator's own `natural_person` party. This removes the first-user `count(*)` race and the
  OIDC "first account gets wildcard `manage`" path.

### Ownership and created-by

- **The owner is the acting profile's ownership subject, resolved at insert:** the party for a party
  profile; the holder user for a user's personal profile; the service account's owner for a service
  account's profile; NULL for a system actor; and, under impersonation, the target profile's subject.
  A creator may name a different owner only if it is in the owner domain and the actor holds
  `create` on it in owned scope (for example an operator seeding a tenant).
- **Owner domain:** NULL, a `user`, or any `legal_entity` (organization or natural person; natural
  persons are needed for agency). Profiles, service accounts, system actors, groups and apps never
  own. A service account's owner is non-NULL and not itself.
- **`owner_id` stays immutable.** Owned-scope grants and the own arm both key off it, so access
  follows the owner automatically. Ending a profile changes nothing (the party keeps its content);
  a disabled user keeps owning their content, which operator wildcard authority reaches. Ownership
  transfer is a deferred extension point: one reserved, audited function
  ([Deferred extension points](#deferred-extension-points)).
- **`app` is never an owner.** It is not accountable, and shared module schemas exist so that apps
  share rows; app ownership would partition them. App-level platform content keeps a NULL owner or
  the operator party.
- **Add `entities.created_by_profile_id`.** Immutable; NULL only for seeded and system rows. Under
  party ownership the creator no longer appears in `owner_id`, and "created by me" or "by this
  member" is a routine filter and report. Because a profile's holder is immutable, the column yields
  both profile and principal. **It is never an authority input:** a "creator arm" would let departed
  members keep access. `audit_log` stays the full history.

### Authorization engine

- **One authority subject.** `is_profile(entity_id)` is the single "actor-capable" definition, used
  by the grants actor trigger, the actor-group member trigger, mod-workflows and sessions. Grant
  actors and actor-group members are profiles or actor groups. System actors get profiles, so the
  old "system actors cannot join groups" special case disappears.
- **`opctx` carries an `AuthContext`** {Principal, Profile, Impersonator, SessionID, CredentialID,
  ACR, AuthTime}. The effective actor is the Profile; the sudo-first rule is deleted.
- **Prelude:** the operation-level assurance gate (`op.min_acr`, `max_auth_age`), applied only to a
  context that carries a session or a credential (only contexts carrying the explicit
  system-actor marker and the anonymous context skip it; a sessionless, credential-less context
  without the marker is not exempt). The own subject, `profile_own_subject(actor)` (the holder if the actor is a
  user's personal profile, else none), is not a prelude input: the generated `accessible_*`
  functions compute it themselves. Liveness and profile availability, including the party `min_acr`,
  were already evaluated once per request by the authentication middleware.
- **Arms, in order:**
  1. wildcard (operator actors only);
  2. entity grant and type-entity grant (unchanged; see [Type-Level Authorization](./type-level-authorization.md));
  3. **owned-scope grant:** `g.scope='owned' AND g.target_id = target.owner_id AND (g.target_type_id IS NULL OR the target's type matches)`;
  4. **own arm:** `owner_id = profile_own_subject(actor) AND op.ownership_confers`.
- **Per-operation own arm.** `authz_operations.ownership_confers` declares, per operation, whether
  ownership confers it. The own arm confers read, sread, list, update, supdate, delete, create,
  grant, revoke, connect and a new `credentials` operation (manage a principal's credentials). It
  never confers `impersonate` (renamed from `assume`). `login` as a self-check on the holder is
  retired and retargeted to app entities. The own arm applies only when the actor is a user's
  personal profile; party profiles reach organization content through owned-scope grants.
- **Owned-scope type matching: an `include_subtypes` flag on the grant, default exact type.**
  With the flag unset, `target_type_id` matches only that exact type, matching the earlier instance arm.
  With it set, the grant also covers every descendant type. Trade-off: a flagged grant
  automatically covers subtypes registered later, including by other modules, which is convenient
  and also a silent widening; an unflagged grant never widens but misses new subtypes. A UI may fan
  a choice out into one exact-type grant per current subtype, but that is only a shortcut: it
  creates ordinary unflagged grants and does not cover later subtypes.
- **`AuthorizeTypeIn(op, type, owner)`** handles creation and listing within an owner. Generated
  `accessible_*_ids_for_actor` functions gain the owned arm and compute the own subject inside as
  `profile_own_subject(p_actor_entity_id)`; the function signature and parameter name do not change
  (there is no `own_subject` parameter), with parity tests. Indexes: `entities(owner_id, fundamental_type_id)` and
  `grants(actor_id, operation_id) WHERE scope='owned'`. ActorChain recursion is unchanged and is
  seeded with one profile.
- **Wildcard and type-entity grants** may be held only by operator actors: profiles whose party is
  the operator party, system actors' profiles (except the anonymous system actor's), service
  accounts owned by the operator party, or groups owned by the operator party. Never true for a
  profile whose `status` is `ended` or `suspended` (`invited` and `active` qualify), for a profile
  whose holder has `principals.disabled_at` set, or for the anonymous system actor's profile; see
  [`core_is_operator_profile`](type-entities.md#the-identity-functions). A DB trigger checks direct actors; the service layer checks
  group composition. Global type grants (admin-equivalent before this design) become tenant-scoped owned-scope
  grants for everyone else.
- **Tenant-strict deployments:** `allow_byo_identity=false` makes every user managed, so no personal
  profile exists to be granted to; `allow_platform_grants=false` additionally forbids wildcard and
  type-entity grants. Together they satisfy app-lexsocius's "no tenant-agnostic grants"; its "every
  grant against the firm's legal entity" maps to owned-scope grants on the firm, and its per-table
  tenant key is `entities.owner_id`.
- **Cross-tenant views:** no union profile. "All my organizations" is a client-side or aggregator
  fan-out of per-profile calls over `GET /v1/me/profiles`. Principal-addressed data such as
  notifications is owned by the user.

### Outside collaborators

- **A party's groups and grants may include profiles of other parties and personal profiles**
  (GitHub-style outside collaborators). This is an explicit cross-party grant.
- **Policy mismatch needs a loud warning and explicit confirmation.** When the invited profile's own
  party (or, for a personal profile, its holder's login context) does not meet the inviting party's
  authn policy, for example the inviting party requires two factors and the collaborator's party does
  not, the invite shows a prominent warning and proceeds only on explicit confirmation. The
  confirmation is recorded on the collaborator's profile, per inviting party: who confirmed (a
  profile) and when (`profile_policy_confirmations`).
- **Compliance is continuously enforced, not checked once:**
  - every session records its `acr`;
  - the acting profile's party `min_acr` is checked per request by the authentication middleware;
  - removing a factor (revoking a credential) revokes every session that relied on it;
  - a collaborator whose assurance has been downgraded is rejected at their next login for that
    party's profiles.

### Impersonation

- **The target is one profile.** The impersonator's current profile needs `impersonate` on the
  target profile, from an entity grant on the profile, an owned-scope grant on the profile's owner,
  or a wildcard. An Acme admin can therefore impersonate Acme profiles only, never John's personal or
  Beta profile. Impersonating a personal profile needs operator authority.
- **Several profiles held by the target:** the impersonator sees only the targeted profile. Switching
  inside an impersonation is refused; another profile needs a new impersonation.
- **Session shape:** a new session row with `principal_id` = the target's holder, a fixed
  `impersonated_profile_id`, `impersonator_session_id` → the admin's session, and a mandatory
  `impersonation_reason`. TTL 30 minutes, not renewable past 60. Requires
  `acr ≥ impersonate.min_acr` and a fresh `auth_time`.
- **No nesting:** a DB trigger rejects an `impersonator_session_id` whose session is itself an
  impersonation. The administrator always comes from the parent session's own principal, never from
  an effective actor, which removes the nested-assume audit bug structurally.
- **Audit:** profile (actor), principal (target holder), `impersonator_principal_id`, and
  `session_id`. The inverted `sudo_user_uuid` / `SudoActor` names are deleted.

### Assurance

- **Scale:** NIST AAL as `acr` 1, 2 or 3 (`SMALLINT`), plus RFC 8176 `amr`. Each credential kind
  declares `base_acr`; the session `acr` derives from its factors (two distinct factor classes give
  2; phishing-resistant plus user verification gives 3). External IdPs' `acr`/`amr` count only when
  `oidc_providers.trust_acr` is set.
- **Requirements are data:** `authz_operations.min_acr` and `max_auth_age`, and
  `party_authn_policies.min_acr`. The authentication middleware requires
  `session.acr ≥ party.min_acr` once per request; before any arm `Authorize` requires
  `session.acr ≥ op.min_acr` and freshness within `max_auth_age`, only for contexts that carry a
  session or a credential.
- **Step-up defaults:** `max_auth_age` of 10 minutes on `impersonate`, `credentials`,
  `grant`/`revoke` of `manage`, wildcard or owned scope, and profile administration (invite, end).
  `min_acr` is raised once TOTP or passkeys exist.
- **MFA is factor composition** within one session, not a separate path. The earlier email-code
  step-up becomes "add a factor to the session".

### Credentials

- **Kinds are registry data:** `credential_kinds(kind, class, factor, base_acr, phishing_resistant,
  service_allowed)`, one subtable per kind.
- **DB-enforced by principal type:** service accounts hold only `service_allowed` (non-interactive)
  kinds, system actors hold none, and guests hold only `anon`.
- **Uniqueness:** active SSH fingerprint, OIDC `(issuer, subject)`, API `client_id`, and identifier
  `(kind, value_canon)`.
- **Email codes** become the `email_otp` kind bound to an identifier. Verification codes, password
  resets and step-up challenges move to one `auth_challenges` table; challenges are not credentials.
- **OIDC linking:** never auto-link by email; link only from an authenticated session; JIT-create a
  bring-your-own user only for providers with `jit_mode='byo'`, and a managed user plus party
  profile only for party-bound providers (`jit_mode='managed'`); never link to managed or service
  principals.
- **Device credentials (mod-tokens)** stay in mod-tokens. They are outbound relay grants that never
  reach `opctx`, so they are not ModuleForge credentials. They are re-keyed to the principal and
  refuse refresh when the principal is disabled.
- **Node WireGuard keys** are a node data-plane attribute, not a principal credential.

### Machine principals, system actors, guests and apps

- **`service_account` is the generic mod-core machine principal; `app_service_identity` is its
  app-mfmanager subtype** (adding `deployment_slug`, `app_slug` and `managed_app`). Generic text says
  `service_account`; `app_service_identity` appears only in mfmanager deployment context. It loses
  its `legal_entities` row, user account and password: the `.invalid` email plus password login is
  replaced by a client-credentials token endpoint, and `MFSVC_ACCOUNT_EMAIL` becomes a client id. A
  service account cannot hold an `oidc` credential or an identifier, so OIDC email-link takeover is
  impossible.
- **Creator and owner:** the creator (`created_by_profile_id`) must be a profile held by a user; the
  owner is that profile's ownership subject, non-NULL and never itself. v1 service accounts have
  exactly one personal profile.
- **The owner may rotate a service account's keys** (the `credentials` operation, which the own arm
  confers) but may not impersonate it without an explicit grant. Minting a bot's key is acting as
  the bot; that is accepted and audited through `credentials.created_by_profile_id`.
- **Bots get no default grants.** Bot-created content is owned by the bot's owner, so the bot cannot
  edit its own creations without grants; this is deliberate least privilege. Grants go to the service
  account's profile explicitly. A UI "copy grants from …" helper is optional and non-normative: it
  creates ordinary explicit grants.
- **System actors** are principals with no credentials and no sessions; trusted code places their
  profile on the context with `opctx.WithSystemActor`, which sets the explicit system-actor marker. They never own and may hold grants. They move to mod-core with
  `core_ensure_system_actor(slug, name)`, callable from the migrations of any module that holds
  EXECUTE on it, which unblocks `billing.paddle_sync`. EXECUTE is revoked from `PUBLIC` because a
  system actor's profile is operator-trusted; it is held by the function owner (the
  migration-running role) and granted to the managed `mod_<module>_owner` roles of modules whose
  migrations seed system actors. The anonymous system actor stays: unauthenticated requests carry its
  profile, which holds no grants.
- **Anonymous guests** are users with `is_guest`, no person, and an `anon` credential (a device
  token hash, replacing `anon_tokens`). Upgrade happens in place (add an identifier and credential,
  clear `is_guest`), so content stays owned by the same principal. Guests no longer mint
  `natural_person` rows.
- **Apps are open by default.** An app is a client registration and token audience, not a principal
  and not an owner; its backend acts through a service account (`service_accounts.app_id` is
  optional descriptive metadata: binding it requires only the authority to create the service
  account within its owner and none over the app, and it confers no authority and is not proof that
  the account is the app's backend; an unknown or archived `app_uuid` gives the same 422
  `service_accounts.app_not_found` after authorization, so a caller allowed to create service
  accounts can learn whether an app UUID names a live app, which is accepted). Only an app can be set **invite-only** (`apps.invite_only`), which then requires a
  `login` grant on the app entity to start a session for that app. A party has no invite-only
  switch: it restricts its members to specific apps through group grants of `login`. The `login`
  grant replaces `apps_user_accounts`.

### Organizations

- **One concrete `organization` type replaces `corporation`**, with `legal_name`, a `legal_form`
  `CHECK` in (`corporation`, `llc`, `partnership`, `nonprofit`, `public_body`, `trust`),
  `jurisdiction`, `registration_number`, and an encrypted `tax_id` (generalizing `ein`).
- A column rather than subtypes: `fundamental_type_id` is immutable and LLCs convert to
  corporations, and the subtypes would have identical columns. The owner's restriction to legally
  independent bodies is the `CHECK` list. Sole proprietorships are excluded because they *are* the
  natural person.
- **Non-legal groupings are not parties.** Clubs, teams and departments are actor groups for shared
  authority or domain entities owned by a party. An unincorporated club's assets are owned by a
  person.

### Billing

- **One billing account per party, with several subscriptions.** `billing_account` becomes an entity
  owned by the paying party. "One account per party" is enforced in the service layer, not by a
  schema unique index. A party separates a team plan from an enterprise plan as two subscriptions on
  its one account.
- **`team` becomes an entity** owned by the same party, with one owned actor group
  (`teams.actor_group_id`). Grants to that group are the entitlement, so there is one membership
  system rather than two.
- **Team seats are party profiles.** `seat_assignments` carry `holder_profile_id`, an active profile
  in the paying party. While a seat is current the profile is in the team's group
  (service-maintained); ending the profile releases the seat.
- **A team plan is created from a personal profile and owned by the creator's `natural_person`
  party** (`users.person_id`), as set out in resolution (b) of
  [Resolved implementation decisions](#resolved-implementation-decisions). The seats attach as party
  profiles of that party, which is why natural-person parties are in v1.
- **The remaining billing and mod-tokens foreign keys** re-key by role: holder columns (trial
  claims, abuse-review subjects, mod-tokens device credentials and token subjects) to the principal,
  and actor columns to the acting profile (see [Migration and impact notes](#migration-and-impact-notes)). mod-tokens per-device
  team exclusions keep `team_id`.

### Invariants: database versus service layer

Database (must hold whatever the writer):

1. **Owner domain.** `owner_id` is NULL, a `user`, or a `legal_entity`. A service account's owner is
   non-NULL and not itself. A profile's owner is `ownership_subject(profile)`.
2. **Immutability.** `owner_id` is immutable outside the reserved transfer function;
   `created_by_profile_id` is immutable.
3. **Subjects.** `grants.actor_id` and `authz_actor_group_members.member_id` are profiles or actor
   groups. Wildcard and type-entity grants name only operator actors.
4. **Profiles.** One personal profile per holder, and one non-ended profile per (holder, party). A
   party profile's holder is a `user` (v1). A managed user has no personal profile and party
   profiles only in `managing_party_id`. A service account or system actor has exactly its personal
   profile.
5. **Credentials.** Kinds are restricted per principal type; the uniqueness rules above hold.
6. **Sessions.** An impersonation session's parent is not an impersonation.
   `impersonated_profile_id` is held by `principal_id`.

Service layer:

- profile availability and landing;
- invitation, acceptance and JIT;
- credential authorization and confinement issuance rules;
- outside-collaborator policy warnings and confirmations;
- ownership-subject defaulting and the explicit-owner check;
- impersonation reason, TTL and `acr`;
- setup-token bootstrap;
- wildcard group composition;
- one billing account per party, and seat ↔ team-group sync;
- self-service account endpoints (`session.principal = target`);
- OIDC linking rules.

## Consequences

Gains:

- **One authority subject kind** (the profile) replaces three conflicting "actor-capable"
  definitions and the special cases around system actors and groups.
- **Instant revocation** on departure, disable, logout and credential revocation, from per-request
  liveness, without cascade triggers.
- **Tenancy is expressible**: owned-scope grants give "everything party X owns (of type T)", and
  global type grants are restricted to operator actors.
- **Machine identity is clean**: no `.invalid` email, no password for machines, and no OIDC
  takeover path; any module can seed a system actor.
- **Impersonation is narrower and auditable**: one profile, a reason, a short TTL, step-up, no
  nesting, and the real administrator always recorded.
- **Owner's requirements kept**: work and personal separation, admin-versus-user content isolation,
  per-app experience, both organization models, MFA and step-up, and a path to ownership transfer.
  No feature is lost.

Costs and risks:

- **Profile confusion in the UI.** Users can act in the wrong profile. Mitigation: always-visible
  profile chrome, landing defaults, and a per-profile color.
- **Owned-scope grants are tenant-wide.** A mis-grant exposes a whole organization. Mitigation:
  `min_acr`/`max_auth_age` on owned-scope grant operations, and audit. `include_subtypes` widens
  silently as subtypes are added.
- **Policy lockout.** A party that requires a down IdP locks its members out. Mitigation:
  break-glass through audited operator impersonation, and a reserved per-party exempt profile.
- **Per-request liveness cost.** One database round trip per request in the authentication
  middleware, which also covers profile availability; a short cache is the escape hatch at the cost of revocation
  latency.
- **Generated list-function drift.** The owned arm must appear in every `accessible_*` function;
  parity tests guard it.
- **`created_by` misused as authority.** It must stay out of the engine; review standards enforce
  this.
- **Confined-factor surprise.** A session that steps up with a confined factor hides the personal
  profile until it ends. This is intended.
- **Outside collaborators weaken a party's gate** unless the confirmation and continuous enforcement
  are implemented as specified.
- **Email OTP as a gate** depends on the organization actually revoking the mailbox.
- **Frontend obligation.** Per-tab token storage is required for per-tab profiles; shared storage
  would silently switch every tab.

## Alternatives rejected

| Alternative | Why rejected |
|---|---|
| Structural credential → party binding that defines the available profile set (original proposal) | Fails the shared SSH key, passkey, consultant IdP and departure cases, and forces duplicate credentials (the "machine user per org" anti-pattern). The owner's behavior is delivered by policy, authorization and confinement instead. |
| Per-credential allowed-profile list edited by the user | Not a gate: an attacker holding the personal credential can edit it. The legitimate part is folded into party-controlled authorizations. |
| "Every profile set must have a default" | Needs a deferred constraint rechecked on every profile end. Replaced by the landing fallback chain. |
| Multiple personal profiles; a personal profile per application | No strong use case; per-app profiles would split ownership of rows that shared module schemas exist to share. One personal profile per principal, with the app as session audience. |
| Mutable `owner_id` limited to removing profiles | Needed only if profiles own things, and it would make every ownership-dependent check temporal. Under ownership-subject resolution, profile removal never touches ownership. Mutability is kept behind one deferred, audited transfer door. |
| Profile as owner | Strands content when the profile ends, and has no accountable owner. |
| `app` as owner | Not accountable, and it would partition rows that apps are meant to share. |
| `created_by` through the audit log only | Party ownership removes the creator from `owner_id`, and "created by" is a routine filter; the column earns its place. |
| Drop `service_account` for `app_service_identity` | Backwards: the defect was the `user_accounts` foreign key to `legal_entities`. A generic machine principal in mod-core serves CI bots and integrations; mfmanager specifics live in a subtype. |
| Everything in the JWT | Revocation needs state; the JWT is a carrier only. |
| Profile on the session row | Prevents per-tab profiles and makes a switch a session write. |
| Union cross-tenant profile | Merges authority across tenants; fan-out over `GET /v1/me/profiles` gives the same view. |
| Subtype per legal form | `fundamental_type_id` is immutable while legal forms change, and the subtypes would be identical. |
| Informal groups (clubs) as parties | Not accountable; actor groups and party-owned domain entities cover them. |
| Default owned-scope grants for new bots | Grants authority nobody chose; explicit grants only. |
| Descendant-aware owned-scope matching by default | Silently widens existing grants when subtypes are added; opt-in via `include_subtypes` instead. |
| The names "membership" and "capacity" | Collided with actor-group membership and billing seats, and were misread. Replaced by "profile". |

## Deferred extension points

| Deferred | Reserved by |
|---|---|
| Ownership transfer | One privileged function `core_transfer_ownership(root, to_owner, reason)` writing an append-only `ownership_transfers` ledger (entity, from, to, by profile, reason, at). The immutability trigger admits a change only inside that function, via a transaction-local setting checked against the ledger row. Domain modules register per-type closures of contained entities (a repository with its pull requests and releases). Allowed transitions: user→org, org→org, org→user, always into the owner domain. Entity-scoped grants held by the old party's profiles are revoked by default; owned-scope grants need no change; `created_by` and audit history stay. |
| Service-account party profiles (GitHub-App-style installations) | `profiles.holder_id → principals`; only a v1 trigger requires a user holder |
| SCIM provisioning | `profiles.source='scim'` |
| Workload federation | `credential_kinds` `federated_jwt`, `x509_svid`/`mtls` |
| TOTP, passkeys | `cred_totp`, `cred_passkey`; the `acr` scale |
| Delegation (an app acting *for* a user, OAuth-style) | The `act` claim shape; sessions with an app audience |
| Narrower roles or just-in-time elevation within a profile | A future profile-scoped role; not modeled now |
| Session age, operator-impersonation consent, verified domain claims, IP and device conditions | Reserved `party_authn_policies` columns (`max_session_age`, `allow_operator_impersonation`, …) |
| Per-party exempt (break-glass) profile | Reserved; operator impersonation is the interim break-glass |
| Informal groups as parties | Recommended against; the `legal_form` `CHECK` is the gate |
| Cross-tenant aggregation | `GET /v1/me/profiles` fan-out only |

Four choices are fixed now so that each deferred item is a product switch rather than a migration:
`profiles.party_id → legal_entities` (not organizations), `profiles.holder_id → principals` (not
users), an owner domain covering every legal entity, and `acr` as a `SMALLINT` AAL scale with the
registry columns.

## Migration and impact notes

There is no production data; every database is reset, so these are schema and code impacts, not
data migrations.

- **`user_accounts` is superseded.** Its naming and semantics ("the login identity that is also
  the person") are replaced by `principal` and its subtypes `user`, `service_account` and
  `system_actor`. Every credential table folds into `credentials` plus per-kind subtables.
- **`app_service_identity` becomes the app-mfmanager subtype of the generic `service_account`**,
  moving from under `legal_entity` to under `principal`, with an API-key credential and a
  client-credentials token endpoint instead of the `.invalid` email and password.
- **MF002 is dropped**, together with the `natural_person` self-ownership default
  (`entities_owner_self_default` for natural persons and `entities_owner_self_natural_person`).
  [Entity ownership](./entity-ownership.md) describes the implemented rules. The
  generalized owner-domain trigger replaces it and subsumes the service-account owner rule
  (MF003: non-NULL owner, not itself) and mod-users' `entities_no_system_actor_owner`.
- **`corporation` becomes `organization`** with the `legal_form` `CHECK`; `ein` generalizes to an
  encrypted `tax_id`. The `corporations.legal_name_required` field-error code and the
  `CorporationService` follow the rename.
- **The nested-assume audit bug** (assume takes the administrator from the effective actor, so a
  nested assume drops the real administrator from token and audit log) is removed structurally by
  impersonation sessions whose parent cannot itself be an impersonation.
- **The first-user admin bootstrap race** (an unlocked `count(*)` over `user_accounts` under READ
  COMMITTED lets two concurrent first sign-ups both get wildcard `manage`) is removed by the
  setup-token bootstrap.
- **The 14 mod-billing and mod-tokens foreign keys to `user_accounts(id)`** (mod-billing eight,
  mod-tokens six) all treated the account as "the person" (mod-billing `0902` billing owner,
  `0905`/`0906` seats, `0912`, `0913`, `0918`, since folded into `0900_schema.sql`; mod-tokens
  `1103`–`1106`). They did not all re-key to the user principal; they re-key by role:
  - the billing-account owner becomes `entities.owner_id`, and seats re-key to a profile
    (`holder_profile_id`);
  - other holder columns re-key to the principal: mod-tokens subjects and device credentials to the
    user principal, trial claims and abuse-review subjects to the principal;
  - actor columns (revoked, decided, excluded and lifted by; invited, opened and resolved by)
    re-key to the acting **profile**.

  The count of 14 is of the keys that referenced `user_accounts`. mod-tokens now also has a seventh
  identity foreign key, `device_credentials.authorized_by_profile_id` (to `profiles`), which did
  not reference `user_accounts` before and so is not one of the six.
- **mod-authz:** `assume` is renamed `impersonate`; `login` retargets to app entities; the
  `credentials` operation is added (SSH-key registration moves from `assume` to it); grants gain
  `scope`, `target_type_id` and `include_subtypes`; the actor and member triggers use
  `is_profile`.
- **mod-audit:** `actor_entity_id` becomes the profile; `principal_id`,
  `impersonator_principal_id`, `session_id` and `credential_id` are added; `sudo_actor_entity_id` is
  dropped.
- **mod-workflows** replaces its `natural_person OR service_account` actor check with `is_profile`.
- **mod-repos** resolves an SSH key to its principal and derives the profile from the repository's
  owner.
- **app-mfmanager:** node and deployment owners are in the owner domain (the ownership subject), and
  the redundant `nodes.owner_id` is dropped. Managed-app owner provisioning keeps its shape with
  `sub` = principal uuid.
- **Superseded followups:** `ygkL` (service account versus natural person handling) and `rHzV`
  (per-operation ownership arm) are superseded by this decision: service-account placement and
  ownership are decided under [Machine principals, system actors, guests and apps](#machine-principals-system-actors-guests-and-apps),
  and the per-operation own arm is `authz_operations.ownership_confers`.

## Resolved implementation decisions

These refine, and do not change, the decisions above; they settle details the decisions left to the
implementer.

- **(a) Outside-collaborator enforcement.** The per-request `min_acr` check uses the party of the
  **acting** profile (the profile in the token). A recorded confirmation
  (`profile_policy_confirmations`) exempts the collaborator only from the inviting party's
  credential and provider rule, never from `min_acr`. Group or grant membership never changes which
  party's policy applies. One deterministic rule is evaluated from the token alone, with no
  per-grant policy lookups in the hot path, and a weakened collaborator loses access at once through
  factor-removal revocation and the next-login gate.
- **(b) Personal team plans.** Creating a team plan from a personal profile idempotently creates the
  creator's `natural_person` party if none is linked, **owned by the user**, and links it
  (`users.person_id`). It also creates an explicit owned-scope `manage` grant held by the creator's
  personal profile, with `target_id` = that party and `target_type_id` NULL. The grant covers
  everything the person party owns (billing account, team, team group, seat profiles, later content),
  but never the person record itself. Both steps run in a transaction that is **committed before the
  purchase is authorized**, because the `Authorizer` reads grants through its own connection and
  cannot see an uncommitted grant. The call is idempotent, so a failed purchase leaves only a person
  and a grant that the next attempt reuses. Seats are party profiles of that party. A guest must
  upgrade to a full user first. This uses only existing mechanisms (owned-scope grants, party
  profiles) and keeps the own arm restricted to the user's own content.
- **(c) Several sessions in one browser.** There is no authentication cookie. Access and any refresh
  tokens live in per-tab storage (`sessionStorage` or memory), and the API accepts only
  `Authorization: Bearer`. Each tab holds its own refresh lineage, and a new tab forks one from a
  valid access token (mod-users U6). Per-tab profiles require per-tab token state, and a shared
  cookie would silently couple tabs. See [Sessions, tokens and the active profile](#sessions-tokens-and-the-active-profile).
- **(d) Party-level `invite_only`.** Dropped for v1. Only `apps.invite_only` exists, and a party
  restricts its members to specific apps through group grants of `login`, which already express
  "this party's members may use these apps".

## Related documents

- [README](../../README.md) — the project front door, which indexes the architecture documents.
- [AGENTS.md](../../AGENTS.md) — package and convention reference for the implementation.
- [Entity ownership](./entity-ownership.md) — the `owner_id` rules of the implemented model: the
  owner-domain trigger, the ownership subject, and MF002 retired.
- [Type Entities](./type-entities.md) — the type-entity model that type-entity grants and
  owned-scope `target_type_id` build on.
- [Type-Level Authorization](./type-level-authorization.md) — the `Authorize` /
  `AuthorizeType` contract that `AuthorizeTypeIn` and the owned-scope arm extend.
- [Project Roadmap](../project-roadmap.md) — possible future goals for mod-core.
