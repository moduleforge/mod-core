# Mod-Core API Surface

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This note is the contract mod-core publishes to the other nine participants of the federated
`identity-model-impl` plan (mod-users, mod-authz, mod-audit, mod-tokens, mod-billing,
mod-workflows, mod-tasks, mod-repos, app-mfmanager). It fixes the names, signatures, SQLSTATE codes
and semantics of everything mod-core adds, changes or removes, so that later planning passes and
implementers can code against it before mod-core's branch is merged. It refines the ADR
(`docs/architecture/identity-model.md`), whose table and column names are a sketch; where this note
and the ADR's sketch differ, this note wins and the reason is in
[decisions and resolutions](./decisions-and-resolutions.md).

Everything here lands in mod-core's phases 1 to 3 (see [overview](../overview.md)). Names are
binding for implementers: a mod-core task that needs to change one must record the change in its
task document and flag it, because other projects plan against it.

Notation: "entity id" means `entities.id` (internal BIGINT, never exposed over HTTP); "uuid" means
`entities.uuid`.

## 1. Type tree (seeded in `model/migrations/0001_baseline.sql`)

| Slug | Parent | Concrete | Owner of the subtype table | Notes |
|---|---|---|---|---|
| `entity` | — | no | mod-core | unchanged |
| `legal_entity` | `entity` | no | mod-core (`legal_entities`) | description becomes "abstract party" |
| `natural_person` | `legal_entity` | yes | mod-core (`natural_persons`) | no longer self-owned |
| `organization` | `legal_entity` | yes | mod-core (`organizations`) | replaces `corporation`; the `corporation` type no longer exists |
| `principal` | `entity` | no | mod-core (`principals`) | abstract authenticatable root |
| `user` | `principal` | yes | **type seeded by mod-core**; `users` table and user-only invariants owned by mod-users | see decision D1 |
| `service_account` | `principal` | yes | mod-core (`service_accounts`) | moved from under `entity` to under `principal` |
| `system_actor` | `principal` | yes | mod-core (`system_actors`) | moved from mod-users |
| `profile` | `entity` | yes | mod-core (`profiles`) | the only authority subject |
| `app` | `entity` | yes | mod-core (`apps`) | unchanged; not a principal, never an owner |
| `type` | — (second root) | yes | mod-core | sentinel, unchanged |

app-mfmanager's `app_service_identity` becomes a child of `service_account` (app-mfmanager seeds
it). Seed order changes the `types.id` values; nothing may hardcode a type id (tests that do must
be changed to resolve by slug).

## 2. Tables

All tables are created in `0001_baseline.sql` (edited in place; no new migration files). "Type
check" means the usual `BEFORE INSERT` trigger asserting the row's entity descends from the named
type, pinned to `search_path = public, pg_temp` with `public.`-qualified references.

### 2.1 `entities` (changed)

- `owner_id BIGINT NULL REFERENCES entities(id)` — unchanged column; immutable (unchanged
  `entities_owner_immutable`); domain enforced by the new owner-domain trigger (section 3).
- **New** `created_by_profile_id BIGINT NULL REFERENCES profiles(entity_id)` — the profile that
  created the row. Immutable after insert (`BEFORE UPDATE OF created_by_profile_id` trigger). NULL
  only for seeded and system rows. Never an authority input: no authorization code (Go or
  generated SQL) may read it.
- Indexes: `entities(owner_id, fundamental_type_id) WHERE owner_id IS NOT NULL` (replaces
  `entities_owner_id_idx`); `entities(created_by_profile_id) WHERE created_by_profile_id IS NOT NULL`.

### 2.2 `principals` (new)

`entity_id BIGINT PRIMARY KEY REFERENCES entities(id)`, `disabled_at TIMESTAMPTZ NULL`,
`disabled_reason TEXT NULL`, `created_at`, `updated_at`. Type check: descends from `principal`.
`disabled_at` is the kill switch (mod-users writes it; liveness reads it).

### 2.3 `service_accounts` (rewritten)

`entity_id BIGINT PRIMARY KEY REFERENCES principals(entity_id)`, `label TEXT NOT NULL`,
`app_id BIGINT NULL REFERENCES apps(id)`, `created_at`, `updated_at`. The synthetic `id` column is
dropped (`coredb.ServiceAccount.ID` disappears). Type check: descends from `service_account`
(so app-mfmanager's subtype rows also live here).

### 2.4 `system_actors` (new in mod-core; removed from mod-users)

`entity_id BIGINT PRIMARY KEY REFERENCES principals(entity_id)`, `slug TEXT UNIQUE NOT NULL`
(lower_snake_case or dotted, e.g. `anonymous`, `billing.paddle_sync`), `name TEXT NOT NULL`,
`created_at`. Type check: descends from `system_actor`. Rows are created only by
`core_ensure_system_actor` (section 4). The `anonymous` system actor is seeded by mod-core's
baseline.

### 2.5 `profiles` (new)

```text
entity_id             BIGINT PRIMARY KEY REFERENCES entities(id)
holder_id             BIGINT NOT NULL REFERENCES principals(entity_id)      -- immutable
party_id              BIGINT NULL REFERENCES legal_entities(entity_id)      -- immutable; NULL = personal profile
status                TEXT NOT NULL CHECK (status IN ('invited','active','suspended','ended'))
source                TEXT NOT NULL DEFAULT 'manual' CHECK (source IN ('manual','idp_jit','scim'))
invited_by_profile_id BIGINT NULL REFERENCES profiles(entity_id)
started_at            TIMESTAMPTZ NULL      -- set when the profile first becomes active
ended_at              TIMESTAMPTZ NULL      -- set iff status = 'ended'
end_reason            TEXT NULL
created_at, updated_at
UNIQUE (holder_id) WHERE party_id IS NULL                       -- one personal profile per holder
UNIQUE (holder_id, party_id) WHERE status <> 'ended'            -- one non-ended profile per (holder, party)
INDEX (party_id) WHERE party_id IS NOT NULL
```

DB invariants on `profiles` (SQLSTATE `MF004` unless stated):

1. Type check: the entity descends from `profile`.
2. `holder_id` and `party_id` are immutable.
3. A party profile's holder is a `user` (v1; checked by type slug).
4. A personal profile's status is `active` or `suspended` (never `invited` or `ended`).
5. Status transitions: `invited → active`, `invited → ended`, `active ⇄ suspended`,
   `active|suspended → ended`; `ended` is terminal. `ended_at` is set exactly when status is
   `ended`, and once ended, `ended_at` and `end_reason` cannot change.
6. The profile entity's `owner_id` equals `profile_ownership_subject` computed from the new row
   (checked `BEFORE INSERT ON profiles`, against the already-inserted `entities` row; `MF003`).
7. Deferred (commit-time) constraint triggers on `principals` INSERT and on `profiles` DELETE: a principal whose type descends from
   `service_account` or `system_actor` has exactly one profile, its personal profile, at commit.
   (Users are mod-users' business: a bring-your-own user has a personal profile, a managed user
   has none.)

### 2.6 `organizations` (replaces `corporations`)

`entity_id BIGINT PRIMARY KEY REFERENCES legal_entities(entity_id)`, `legal_name TEXT NOT NULL`,
`legal_form TEXT NOT NULL CHECK (legal_form IN ('corporation','llc','partnership','nonprofit','public_body','trust'))`,
`jurisdiction TEXT NULL`, `registration_number TEXT NULL`, `tax_id BYTEA NULL` (AES-256-GCM blob,
same envelope as `natural_persons.ssn`; generalizes `ein`), `created_at`, `updated_at`. Type check:
descends from `organization`.

### 2.7 `apps` (changed)

`+ invite_only BOOLEAN NOT NULL DEFAULT false`. When true, starting a session for the app requires
a `login` grant on the app entity (enforced by mod-users). There is no party-level `invite_only`.

### 2.8 `platform_settings` (new; singleton, not an entity)

`id SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1)`,
`operator_party_id BIGINT NULL REFERENCES legal_entities(entity_id)`,
`allow_byo_identity BOOLEAN NOT NULL DEFAULT true`, `allow_platform_grants BOOLEAN NOT NULL DEFAULT true`,
`updated_at`. The baseline inserts the single row with `operator_party_id` NULL. `operator_party_id`
is set-once (NULL to non-NULL only; trigger, `MF005`). DELETE is rejected.

### 2.9 `profile_policy_confirmations` (new)

`profile_id BIGINT REFERENCES profiles(entity_id)`, `party_id BIGINT REFERENCES legal_entities(entity_id)`,
`confirmed_by_profile_id BIGINT NOT NULL REFERENCES profiles(entity_id)`,
`confirmed_at TIMESTAMPTZ NOT NULL DEFAULT now()`, `PRIMARY KEY (profile_id, party_id)`. Records an
outside-collaborator policy-mismatch confirmation. Per resolution (a) it exempts the collaborator
only from the inviting party's credential/provider rule, never from `min_acr` (enforced by
mod-users).

### 2.10 Removed

`corporations`, `entities_owner_self_natural_person` and its function (MF002),
`core_create_entity_with_owner`, and `accessible_corporation_ids_for_actor`.

## 3. Ownership triggers on `entities`

| Trigger (BEFORE, row) | Event | Rule |
|---|---|---|
| `entities_owner_self_default` (retargeted) | INSERT | When `owner_id` IS NULL and the type descends from `user`, set `owner_id := NEW.id`. No other type is defaulted (natural persons and service accounts are no longer self-owned). |
| `entities_owner_within_domain` (new) | INSERT, UPDATE OF `owner_id`, `fundamental_type_id` | `owner_id` is NULL, or names an entity whose type descends from `user` or `legal_entity` (a self-reference `owner_id = NEW.id` is judged by `NEW.fundamental_type_id`, because the row is not yet visible). If the row's type descends from `service_account`, `owner_id` is NOT NULL and `<> NEW.id`. Violations raise SQLSTATE `MF003`. |
| `entities_owner_immutable` | UPDATE OF `owner_id` | unchanged |
| `entities_created_by_immutable` (new) | UPDATE OF `created_by_profile_id` | rejects any change |

Trigger names must keep the firing order correct (Postgres fires same-event row triggers in name
order): the self-default must run before the domain check on INSERT. The implementing task picks
final names and documents the order in the baseline comment. The domain trigger's name is chosen
so that it sorts after `entities_owner_self_default`: a name that sorted earlier would run the
domain check before the self-default on INSERT. `entities_owner_within_domain` sorts after it, so
the self-default runs first.

Consequences: profiles, service accounts, system actors, apps, actor and target groups, type
entities and every domain type are outside the owner domain, so they can never own anything. The
domain check subsumes mod-users' `entities_no_system_actor_owner` (mod-users deletes it) and the
never-implemented MF003 service-account rule (followup `ygkL`).

## 4. SQL functions

All read-only helpers are `STABLE`, invoker-rights, pinned to `search_path = public, pg_temp`, and
`public.`-qualified, per the baseline's existing rule (the invoker-shadow integration test must
cover them).

| Function | Returns | Semantics |
|---|---|---|
| `core_create_entity(p_fundamental_type_id BIGINT, p_owner_id BIGINT, p_created_by_profile_id BIGINT)` | `entities` | The single entity-write seam (replaces both old create variants). SECURITY INVOKER, unqualified, not STRICT: it stays the managed-mode name-shadowing seam app-mfmanager overrides. |
| `core_archive_entity(p_uuid UUID)`, `core_unarchive_entity(p_uuid UUID)` | `void` | unchanged |
| `core_ensure_system_actor(p_slug TEXT, p_name TEXT)` | `BIGINT` (system actor principal entity id) | Idempotent. If `p_slug` exists, returns its id unchanged (name is not updated). Otherwise creates the `entities` row (type `system_actor`, owner NULL, created_by NULL), the `principals` row, the `system_actors` row, and the personal profile (`profiles` row with status `active`, owner NULL, created_by NULL). SECURITY DEFINER, pinned search_path, writes `public.entities` directly (never through the shadowable `core_create_entity`), like `types_create_entity_for`. EXECUTE is revoked from PUBLIC, like `types_create_entity_for`, because a system actor's profile is operator-trusted (`core_is_operator_profile`). It is held by the function owner (the migration-running role, implicitly, which is how the baseline seeds `anonymous`) and by the managed `mod_<module>_owner` roles of modules whose migrations seed system actors, which app-mfmanager's managed-mode setup grants (the baseline creates no roles, so it cannot name them); see the managed-mode note in section 8. Serialized against concurrent callers on the slug's unique index. |
| `is_profile(p_entity_id BIGINT)` | `BOOLEAN` | True iff a `profiles` row exists for the id. The single "actor-capable" definition used by mod-authz's grant-actor and actor-group-member triggers, mod-workflows and mod-users. |
| `profile_ownership_subject(p_profile_id BIGINT)` | `BIGINT` (NULL allowed) | Party profile: `party_id`. Personal profile of a `user`: the holder. Personal profile of a `service_account`: the service account's `owner_id`. Personal profile of a `system_actor`: NULL. Raises (`MF004`) when the id is not a profile. Under impersonation the caller passes the impersonated (target) profile. |
| `profile_own_subject(p_profile_id BIGINT)` | `BIGINT` (NULL allowed) | The holder when the profile is a personal profile whose holder is a `user`; NULL otherwise (party profiles, service accounts, system actors, non-profiles). Feeds the own arm. |
| `core_is_operator_profile(p_profile_id BIGINT)` | `BOOLEAN` | True for: a profile whose `party_id` is `platform_settings.operator_party_id`; a system actor's profile; the profile of a service account owned by the operator party. False when no operator party is set (system actors excepted). mod-authz adds the "group owned by the operator party" case itself in its wildcard/type-entity grant trigger. |
| `core_claim_operator_party(p_party_id BIGINT)` | `BOOLEAN` | `UPDATE platform_settings SET operator_party_id = p_party_id WHERE id = 1 AND operator_party_id IS NULL`; returns true iff this call set it. The race-free arbiter for setup-token bootstrap (mod-users): two concurrent bootstraps cannot both win. Raises if `p_party_id` is not a `legal_entity`. |
| `accessible_<slug>_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])` stubs | `TABLE(entity_id BIGINT)` | Signature unchanged; `p_actor_entity_id` is now always the acting **profile's** entity id. Stubs: `natural_person`, `organization` (new), `service_account`, `legal_entity`, `profile` (new), `authz_actor_group`, `authz_target_group`. `corporation` removed. No stub for `system_actor` or `principal`. |

## 5. SQLSTATE contract (`api/types`)

| Code | Meaning | Go helper |
|---|---|---|
| `MF001` | Creating an entity of a deprecated type (unchanged) | `types.IsDeprecatedTypeError` (unchanged) |
| `MF002` | **Retired.** Was the natural-person self-owner rule. Never reuse. | `NaturalPersonOwnerSQLState` and `IsNaturalPersonOwnerError` are deleted |
| `MF003` | Owner-domain violation: owner outside the domain, service account owner NULL or self, profile owner not its ownership subject | `types.OwnerDomainSQLState`, `types.IsOwnerDomainError(err) bool` |
| `MF004` | Profile invariant violation (holder type, personal-profile status, illegal status transition, holder/party change, not-a-profile argument) | `types.ProfileInvariantSQLState`, `types.IsProfileInvariantError(err) bool` |
| `MF005` | Platform-settings invariant violation (operator party already set, singleton delete) | `types.PlatformSettingsSQLState`, `types.IsPlatformSettingsError(err) bool` |

Unique violations on the profile partial indexes stay standard `23505`; the service layer maps
them (index names are part of the contract: `profiles_one_personal_per_holder`,
`profiles_one_open_per_holder_party`).

Other modules allocate their own codes from their migration range (decision D27; informational, not
part of mod-core's Go API): mod-users `MF101` to `MF103`, mod-audit `MF401`, mod-authz `MF501` to
`MF503`, mod-tasks `MF601`, mod-billing `MF901`. mod-repos, whose migration range overlaps
mod-core's, uses standard `23514`. No other module may raise a code in mod-core's `MF0xx` range.

## 6. sqlc queries (`model/queries`, package `coredb`)

Changed: `CreateEntity` takes `CreateEntityParams{FundamentalTypeID int64, OwnerID pgtype.Int8, CreatedByProfileID pgtype.Int8}`
and calls `core_create_entity`; `CreateEntityWithOwner` is deleted. `GetEntityByUUID` and
`GetEntityByID` additionally return `owner_id` and `created_by_profile_id`. Corporation queries are
renamed to organization queries (`CreateOrganization`, `GetOrganizationByEntityID`,
`UpdateOrganization`, `UpdateOrganizationTaxIDBlob`). `CreateServiceAccount` takes
`(entity_id, label, app_id)`.

New (names binding; exact column lists are the implementer's):

- principals: `CreatePrincipal`, `GetPrincipalByEntityID`, `SetPrincipalDisabled`, `ClearPrincipalDisabled`;
- system actors: `GetSystemActorBySlug` (returns entity id, slug, name and the personal profile id), `ListSystemActors`;
- profiles: `CreateProfile`, `GetProfileByEntityID`, `GetProfileByUUID`, `GetPersonalProfileByHolder`,
  `ListProfilesByHolder`, `ListProfilesByParty`, `UpdateProfileStatus` (sets `started_at`/`ended_at`/`end_reason` consistently),
  `GetProfileOwnershipSubject` and `GetProfileOwnSubject` (wrappers over the SQL functions), `IsProfile`;
- platform settings: `GetPlatformSettings`, `ClaimOperatorParty`, `UpdatePlatformFlags`;
- profile policy confirmations: `UpsertProfilePolicyConfirmation`, `GetProfilePolicyConfirmation`, `DeleteProfilePolicyConfirmation`;
- apps: `InsertApp`/`UpdateApp`/`GetApp*`/`ListApps` carry `invite_only`.

Adding methods to `coredb.Querier` breaks the hand-written Querier mocks in sibling modules
(mod-tasks followup `EGGf` records an earlier instance of the drift; mod-tasks decision T13 moves
its mocks to embedding); each consuming project regenerates or extends its mocks in its own phases.

## 7. Go packages (`github.com/moduleforge/core-api`)

### 7.1 `opctx`

Removed: `WithActor`, `ActorEntityID`, `WithSudoActor`, `SudoActorEntityID`,
`EffectiveActorEntityID` (the sudo-first rule is deleted). Added:

```go
type AuthContext struct {
    PrincipalID             int64     // entities.id of the authenticated principal; under impersonation, the target profile's holder
    ProfileID               int64     // entities.id of the acting profile: THE effective actor
    ImpersonatorPrincipalID int64     // 0 unless impersonating; the administrator's own principal
    SessionID               int64     // sessions.id; 0 for non-interactive, system and anonymous contexts
    CredentialID            int64     // credentials.id for non-interactive calls (API key, SSH); 0 otherwise
    ACR                     int16     // session assurance (NIST AAL 1..3); 0 when none
    AuthTime                time.Time // zero when none
    Anonymous               bool      // true only for the anonymous system actor's context
}
func WithAuthContext(ctx context.Context, ac AuthContext) context.Context
func Auth(ctx context.Context) (AuthContext, bool)
func ProfileID(ctx context.Context) (int64, bool)   // effective actor; false when no AuthContext
func WithSystemActor(ctx context.Context, principalID, profileID int64) context.Context // trusted code only
```

`RequestID` accessors are unchanged. The internal ids never leave the process.

### 7.2 `authz`

- `Authorizer.Authorize(ctx, op, target *int64)` keeps its signature. Documented semantics: the
  effective actor is `opctx.ProfileID`; arms in order: wildcard (operator actors only), entity grant
  and type-entity grant (scope `entity`), owned-scope grant, own arm (`owner_id =
  profile_own_subject(actor)` and the operation's `ownership_confers`). `impersonate` is never
  conferred by ownership. A conforming `Authorize` trusts the installed `AuthContext`: liveness
  and profile availability (including the party `min_acr`) are checked once per request by the
  host's authentication middleware (mod-users U5), and `Authorize` itself applies only the
  operation-level assurance gate (`op.min_acr`, `op.max_auth_age`), and only for contexts that carry
  a `SessionID` or `CredentialID` (mod-users U14; decision D23). An assurance-gate refusal is
  returned as the shared `apiresp` action-required error (7.9), so `WriteError` renders it as an
  action wherever it surfaces.
- `TypeAuthorizer` / `AuthorizeType` unchanged.
- **New** optional capability and helper:

```go
type OwnerScopedTypeAuthorizer interface {
    AuthorizeTypeIn(ctx context.Context, operation string, typeID int64, ownerID int64) error
}
// AuthorizeTypeIn answers "may the actor <op> resources of type typeID owned by ownerID?"
// (creation and listing within an owner). ownerID == nil delegates to AuthorizeType.
// Fails closed: nil az, typeID <= 0 or *ownerID <= 0 -> apiresp.ErrForbidden; an az without
// the capability falls back to AuthorizeType (never to Authorize with a non-nil target).
func AuthorizeTypeIn(ctx context.Context, az Authorizer, operation string, typeID int64, ownerID *int64) error
```

  Conforming semantics: wildcard; type-entity grant on the exact type; owned-scope grant with
  `target_id = ownerID` and `target_type_id` NULL, equal to `typeID`, or (with `include_subtypes`)
  an ancestor of `typeID`; own arm when `ownerID = profile_own_subject(actor)` and the operation's
  `ownership_confers`.
- `RequireAuthenticated` / `RequireAuth`: 401 when there is no `AuthContext` **or** it is
  `Anonymous`. (Behavior change: the anonymous actor no longer passes the 401 gate.)

### 7.3 `authz/setup` (access-function generator)

`GrantTableGenerator` bodies become (each arm scoped by `type_is_or_descends_from(e.fundamental_type_id, '<slug>')`):

1. wildcard: grants with `target_id IS NULL AND scope = 'entity'` held by the actor chain;
2. entity grant and instance (type-entity) arm: `GrantedTarget` restricted to `scope = 'entity'`;
3. **owned-scope arm (new):** `g.scope = 'owned' AND g.target_id = e.owner_id` held by the actor
   chain for an op in `p_op_ids`, and `g.target_type_id IS NULL OR e.fundamental_type_id =
   g.target_type_id OR (g.include_subtypes AND e's type descends from g.target_type_id)`;
4. **own arm (changed):** `e.owner_id = profile_own_subject(p_actor_entity_id) AND EXISTS (SELECT 1
   FROM authz_operations o WHERE o.id = ANY(p_op_ids) AND o.ownership_confers)`.

The function signature is unchanged (the own subject is computed inside; decision D5). The
generator therefore depends on these mod-authz columns, which mod-authz must create with exactly
these names: `grants.scope TEXT ('entity'|'owned', default 'entity')`, `grants.target_type_id
BIGINT NULL REFERENCES types(id)` (non-NULL only when scope is `owned`), `grants.include_subtypes
BOOLEAN NOT NULL DEFAULT false`, `authz_operations.ownership_confers BOOLEAN NOT NULL`. Contract the
own arm relies on (mod-authz must enforce it): an operation that implies a non-conferring operation
is itself non-conferring (so `manage`, which implies `impersonate`, is non-conferring), which makes
"some operation in the satisfied-by closure confers" equal to "the requested operation confers".

`canonicalRelations` gains `authz_operations`; the canonical function list gains
`profile_own_subject` (the single `canonicalFunction` constant becomes a list). This is a coupling
change for app-mfmanager's `api/pgownership/accessfuncs.go`, which must change in lockstep.

### 7.4 `types`

SQLSTATE helpers in section 5. `Resolver`, `List`, `EntityTypeInfo`, `SentinelSlug` unchanged.

### 7.5 `entity`

`Corporation` is replaced by `Organization` (`Resource() == "organization"`). Added: `Principal`,
`SystemActor`, `Profile` (all implementing `Entity`). `ServiceAccount` stays. There is no Go `User`
type in mod-core (mod-users defines it).

### 7.6 `service`

- `service.Profile` (the composite entity view) is renamed `service.EntityView`;
  `ResolveProfileByEntityID` becomes `ResolveEntityView`; `EntityService.ResolveProfile` becomes
  `ResolveView`. Views exist for `natural_person`, `organization`, `service_account` (label, app
  uuid, disabled_at), `system_actor` (slug, name), `profile` (holder uuid, party uuid, status,
  source) and `type`; any other type (for example `user` or a downstream type) yields a minimal
  view (kind and uuid) instead of an error.
- `EntityService.GetSelf` is removed (mod-users composes `/v1/me` itself).
- **Ownership-aware creation helper** (the one way every module should create entities):

```go
// CreateEntity creates an entity of typeID as the acting profile on ctx:
// created_by = opctx.ProfileID; owner = profile_ownership_subject(actor) unless WithOwner is given.
// It maps MF003/MF004 to errors wrapping ErrInvalidInput with fixed text (raw SQL text never leaks).
// It does NOT authorize; callers authorize first (AuthorizeTypeIn with the resolved owner).
func CreateEntity(ctx context.Context, q coredb.Querier, typeID int64, opts ...CreateOption) (coredb.Entity, error)
func WithOwner(ownerID int64) CreateOption          // explicit owner (caller must have checked AuthorizeTypeIn on it)
func WithoutOwner() CreateOption                   // explicit NULL owner (platform content)
func ResolveOwnershipSubject(ctx context.Context, q coredb.Querier) (*int64, error) // for the pre-create AuthorizeTypeIn call
```

  `CreateEntityWithOwner` is deleted.
- `CorporationService`/`CorporationServicer` become `OrganizationService`/`OrganizationServicer`
  (`Services.Organization`). Field-error codes: `organizations.legal_name_required`,
  `organizations.legal_form_invalid`. Tax id: request field `tax_id`, response `tax_id` with
  `tax_id_type: "TIN"` (natural persons keep `"SSN"`). `RotatingCipher.DecryptEIN` becomes
  `DecryptOrganizationTaxID`.
- `ServiceAccountService.Create` input `{Label, AppUUID *uuid.UUID, OwnerUUID *uuid.UUID}`: the
  acting profile must be held by a `user` (else `ErrForbidden`); owner defaults to the ownership
  subject and must be non-NULL; authorizes `AuthorizeTypeIn(create, service_account, owner)`;
  creates entity, principal, service account and personal profile in one transaction. A reusable
  `CreateServiceAccountInTx(ctx, tx, typeSlug, in)` lets app-mfmanager create its
  `app_service_identity` subtype the same way.
- `NaturalPersonService.Create`/`CreateInTx`: owner is the ownership subject (or an explicit owner
  for `CreateInTx`, which takes `OwnerID` and `CreatedByProfileID` in its input), never self.
- System actors: `service.SystemActorProfileID(ctx, q, slug) (int64, error)` for trusted code that
  then calls `opctx.WithSystemActor`.

### 7.7 `httpapi`

- `/v1/entities/corporations*` becomes `/v1/entities/organizations*` (create, get, update), with
  `legal_form` (required on create), `registration_number`, `tax_id`.
- `POST /v1/entities/service-accounts` accepts optional `app_uuid` and `owner_uuid`; the response
  adds `profile_uuid`. Responses never expose internal ids.
- `/v1/apps` create, update and read carry `invite_only`.
- `GET /v1/entities/{uuid}` renders the views in 7.6.
- Route order 401, 400, 403, 404/409 is unchanged.

### 7.8 GUI (`@moduleforge/core-gui`)

`CorporationForm` becomes `OrganizationForm` (legal form select, registration number, tax id);
`ServiceAccountForm` unchanged in shape; `ProfileEditor`/`ProfileData` become `AccountEditor`/`AccountData`
(no `is_admin`), freeing "profile" for the authority subject. The api-client's default token
storage becomes per-tab (`sessionStorage`) and requests are sent with `credentials: 'omit'`; the
API accepts only `Authorization: Bearer` (resolution (c)).

### 7.9 `apiresp` (new action-required error; phase 1 task `004-apiresp-action-required-error`)

The existing action-required writer stays as it is: `ActionCode{Code string; Status int}`,
`ActionBody`, `ActionEnvelope` and
`WriteActionRequired(w, r, action ActionCode, message, path string, data any)`. Added (decision D29,
followup `Uure`):

```go
type ActionRequiredError struct{ /* unexported: action ActionCode; message, path string; data any */ }
// ActionRequired builds the error. It panics when path is not application-relative
// (the same open-redirect guard as WriteActionRequired).
func ActionRequired(action ActionCode, message, path string, data any) error
func (e *ActionRequiredError) Error() string      // "action required: <code>"; never sent to clients
func (e *ActionRequiredError) Unwrap() error      // ErrConflict for a 409 action, ErrForbidden for 403, nil otherwise
func (e *ActionRequiredError) Action() ActionCode
```

- `WriteError` checks `errors.As` against `*ActionRequiredError` before its sentinel mapping. On a match
  it writes the `action` envelope through `WriteActionRequired` with `action.Status` verbatim (403,
  409 or 503), never the `error` envelope. Wrapping with `%w` does not break the match.
- The value is immutable, so a module may hold it in a package-level `var` and match it with
  `errors.Is` by identity, or match the type with `errors.As`.
- Action codes stay per-module; mod-core registers none. The step-up action is mod-users'
  `users.step_up_required` (409, path `/step-up`).
- **mod-authz** declares `ErrStepUpRequired = apiresp.ActionRequired(apiresp.ActionCode{Code:
  "users.step_up_required", Status: http.StatusConflict}, <message>, "/step-up", nil)` in place of
  its `fmt.Errorf("%w: ...", apiresp.ErrConflict)` value and its handler-local rendering.
  `errors.Is(err, apiresp.ErrConflict)` still holds through `Unwrap`.
- **mod-users** returns or wraps it for every step-up refusal: the engine's assurance gate
  (`op.min_acr`, `op.max_auth_age`; U14) and self-service changes past
  `AUTH_SELF_SERVICE_MAX_AUTH_AGE` (U8), built from its `useraction.StepUpRequired` code.
- A conforming `Authorizer` (7.2) returns an assurance-gate refusal as this error.

## 8. Notes for specific consumers

- **mod-users:** owns `users` (with `person_id`, `managing_party_id`, `is_guest`,
  `default_profile_id`, `default_app_id`), the managed-user invariants (no personal profile;
  party profiles only in `managing_party_id`; owner is self or the managing party), credentials,
  sessions, liveness, landing, invitations, bootstrap (`core_claim_operator_party`), and the
  production `Authorizer`/`AuthorizeTypeIn`. Deletes its `system_actor` type seed, `system_actors`
  table, anonymous seed and `entities_no_system_actor_owner`. Sign-up stamps `created_by_profile_id`
  with the acting (anonymous system actor's) profile, never with the profile being created, because
  `created_by_profile_id` is immutable and its foreign key is not deferrable. A user's own person
  record is owned by the user (mod-users U1, decision D21), which the owner domain admits as it
  stands.
- **mod-authz:** `grants` columns in 7.3, actor and member triggers use `is_profile`, the
  wildcard/type-entity grant trigger uses `core_is_operator_profile` plus its own group case, and the
  operation-implication invariant in 7.3. Its step-up error is built with
  `apiresp.ActionRequired` (7.9).
- **app-mfmanager:** the managed-mode shadow generator (`api/pgownership/entitywrite.go`) must
  shadow the new three-argument `core_create_entity` and drop `core_create_entity_with_owner`; the
  access-function rewriter (`accessfuncs.go`) must track the new canonical relation and function
  (7.3); managed module roles need whatever privileges the new triggers' invoker-rights reads
  require (`public.principals`, `public.profiles`, `public.platform_settings`), and the
  `core_ensure_system_actor` has EXECUTE revoked from PUBLIC, so the managed-mode setup must
  `GRANT EXECUTE ON FUNCTION core_ensure_system_actor(TEXT, TEXT)` to each `mod_<module>_owner` role
  of a module whose migrations seed system actors.
  `app_service_identity` becomes a `service_account` subtype created via
  `CreateServiceAccountInTx`.
- **Every module that creates entities** (mod-tasks, mod-repos, mod-workflows, mod-billing,
  mod-tokens, and the non-federated siblings) moves from `q.CreateEntity(ctx, typeID)` to
  `service.CreateEntity(ctx, q, typeID, ...)` after authorizing with `AuthorizeTypeIn`.
