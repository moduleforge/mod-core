# Entity Ownership

## Purpose and scope

Documents who may own an entity in mod-core, how an entity's owner is chosen when it is created, and
the invariants the database enforces around `entities.owner_id` and `entities.created_by_profile_id`.
`entities.owner_id` (defined in `0001_baseline.sql`) names the entity that owns a row. The
authorization "own arm" and owned-scope grants key off it, so ownership is authority, not metadata.
Intended for a schema or service author changing `entities`, and for a peer-module author who creates
entities and must pick an owner.

Not covered here: how the own arm and owned-scope grants are evaluated (see
[type-level-authorization.md](./type-level-authorization.md)), and the design rationale for the whole
identity model (see [identity-model.md](./identity-model.md)).

## The owner domain

An entity's owner is either NULL or an entity whose type is `user` or descends from `legal_entity`
(`natural_person`, `organization`). Everything else is outside the owner domain and can never own
anything: profiles, service accounts, system actors, apps, actor and target groups, type entities and
every domain type.

| Rule | Mechanism |
| --- | --- |
| `owner_id` is NULL, or names an entity whose type descends from `user` or `legal_entity` | `BEFORE INSERT OR UPDATE OF owner_id, fundamental_type_id` trigger `entities_owner_within_domain`, raising SQLSTATE `MF003` |
| A `service_account` (or descendant) has an owner that is not NULL and not itself | the same trigger, `MF003` |
| A profile's owner equals its ownership subject (see [the ownership subject](#the-ownership-subject)) | checked in the INSERT branch only of the `BEFORE INSERT OR UPDATE` trigger `profiles_validate_invariants` (function `profiles_check_invariants`), `MF003`; the owner is immutable afterwards through `entities_owner_immutable` |
| `owner_id` defaults to the entity's own id for a `user` when the insert leaves it NULL | `BEFORE INSERT` trigger `entities_owner_self_default` |
| `owner_id` is immutable after insert | `BEFORE UPDATE OF owner_id` trigger `entities_owner_immutable` |
| `created_by_profile_id` is immutable after insert | `BEFORE UPDATE OF created_by_profile_id` trigger `entities_created_by_immutable` |

Violations of the owner-domain rules raise SQLSTATE `MF003`; Go callers detect them with
`types.IsOwnerDomainError`. `MF002`, the retired rule that a natural person is always self-owned, is
never raised and the code is never reused.

Behaviour:

- A self-reference (`owner_id` equal to the row's own id) is judged by the row's own
  `fundamental_type_id`, because the row is not yet visible to a lookup. A `user` may therefore own
  itself; a service account, system actor or profile may not.
- An `owner_id` that names no entity is left to the `owner_id` foreign key, which reports it precisely.
- An `UPDATE` that changes `owner_id` is rejected by `entities_owner_immutable`; the domain trigger is
  the independent backstop.
- Because the owner is immutable, access follows the owner for the row's whole lifetime. Ending a
  profile or disabling a user does not move what they own.

## The default owner

Only a `user` is defaulted by the database. A bring-your-own user owns itself, and only a trigger can
see the new row's id, so `entities_owner_self_default` fills a NULL owner with `NEW.id` for
`user` (and descendants). No other type is defaulted: a natural person is owned by whoever recorded
it, and a service account may not own itself.

Every other creation resolves its owner in the service layer from the acting profile (see
[Creating entities from Go](#creating-entities-from-go)). An entity that is deliberately platform
content, such as an app, is created with an explicit NULL owner.

### The ownership subject

The ownership subject of a profile is the owner an entity created by that profile receives by
default. It is computed by the SQL function `profile_ownership_subject(profile_id)`:

| Acting profile | Ownership subject |
| --- | --- |
| Party profile | the party (`profiles.party_id`) |
| Personal profile of a `user` | the holder user |
| Personal profile of a `service_account` | the service account's `owner_id` |
| Personal profile of a `system_actor` | NULL |

The function raises `MF004` when the id is not a profile (`types.IsProfileInvariantError`). Under
impersonation the effective actor is the impersonated profile, so its subject applies.

The ownership subject is distinct from the **own subject**, `profile_own_subject(profile_id)`, which
feeds the authorization own arm: it is the holder when the profile is a personal profile held by a
`user`, and NULL for party profiles, service accounts, system actors and non-profiles. A party
profile therefore creates party-owned content but does not reach it through the own arm; it reaches
it through owned-scope grants.

## Creating entities from Go

`service.CreateEntity(ctx, q, typeID, opts...)` is the one way a module creates an entity. It calls
the single SQL seam `core_create_entity(type, owner, created_by)` and:

- stamps `created_by_profile_id` with `opctx.ProfileID(ctx)`, unless `service.WithCreatedBy` names a
  profile (for trusted composers; a sign-up flow stamps the anonymous system actor's profile, never
  the profile being created);
- sets the owner to the acting profile's ownership subject, unless `service.WithOwner(ownerID)` names
  an explicit owner or `service.WithoutOwner()` asks for NULL;
- maps `MF003` and `MF004` to errors wrapping `service.ErrInvalidInput` with fixed text, so the raw
  SQL error is never exposed;
- returns `service.ErrForbidden` when the context carries no `AuthContext`, unless both an explicit
  owner option and `WithCreatedBy` are given.

`CreateEntity` does not authorize. The caller authorizes first with
[`authz.AuthorizeTypeIn`](./type-level-authorization.md#the-owner-scoped-call), against the owner
that `CreateEntity` will apply. `service.ResolveOwnershipSubject(ctx, q)` returns that owner (nil when
the subject is NULL) for the pre-create check; an explicit owner passed to `WithOwner` must itself
have been checked with `AuthorizeTypeIn`.

mod-core's own services follow this: `NaturalPersonService.Create` and `OrganizationService.Create`
own the new row by the acting profile's ownership subject, and `ServiceAccountService.Create`
requires a `user`-held acting profile and a non-NULL owner, which it takes from the input or from the
ownership subject. The SQL functions `core_create_entity`, `core_archive_entity` and
`core_unarchive_entity` are the managed-mode name-shadowing seam and are deliberately unqualified
(see [type-entities.md](./type-entities.md#the-pinned-path-rule)).

## Created-by

`entities.created_by_profile_id` records the profile that created the row.

- It is a foreign key to `profiles(entity_id)` that is not deferrable, with `ON DELETE RESTRICT`. A
  row cannot name a profile that does not yet exist, so a sign-up flow stamps the acting profile and
  not the profile being created.
- It is immutable after insert, and NULL only for seeded and system rows (the type entities, the
  `anonymous` system actor and its profile).
- It is never an authority input. No authorization code, in Go or in generated SQL, reads it: a
  "creator arm" would let departed members keep access. It exists for reporting and audit, such as
  "created by this member".

## Trigger firing order

PostgreSQL fires same-event row triggers in name order, and the owner rules depend on it. On `INSERT`
into `entities` the order is:

1. `entities_fundamental_type_concrete_check`: the type is known and concrete;
2. `entities_owner_self_default`: a `user` with a NULL owner becomes self-owned;
3. `entities_owner_within_domain`: the owner domain is checked, so a defaulted self-owner is judged
   too.

On `UPDATE OF owner_id`, `entities_owner_immutable` fires before `entities_owner_within_domain`.

The rule for a new `entities` trigger: its name must sort so that the self-default still runs before
the domain check, and the concrete-type check before both. A name that sorted earlier than
`entities_owner_self_default` among the owner triggers would run the domain check before the default
fills the owner.

## Rollout

`0001_baseline.sql` creates the owner triggers together with the `entities` table, so they exist
before any row does and no existing-row scan is needed. The pre-release migration history was
collapsed into that baseline, and the baseline was then rewritten in place for the identity model;
there is no separate migration for the invariants and no Down section. A database created from an
earlier baseline must be dropped and recreated (see the reset section of
[model/README.md](../../model/README.md#resetting-after-the-baseline-collapse)); it cannot be upgraded
in place.

## Related documents

- [identity-model.md](./identity-model.md) - the design this ownership model implements.
- [type-level-authorization.md](./type-level-authorization.md) - how the own arm, owned-scope grants
  and `AuthorizeTypeIn` use `owner_id`.
- [type-entities.md](./type-entities.md) - type entities, which are never owned, and the pinned-path
  rule for the trigger functions.
- [model/README.md](../../model/README.md) - migrations and the reset procedure.
