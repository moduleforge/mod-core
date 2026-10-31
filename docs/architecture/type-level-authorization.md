# Type-Level Authorization

## Purpose and scope

Documents the contract for authorization checks in `core-api/authz`: the optional
`TypeAuthorizer` capability, the `AuthorizeType` helper, the owner-scoped
`OwnerScopedTypeAuthorizer` capability and `AuthorizeTypeIn` helper, the arms an `Authorize`
implementation evaluates, the division of labour between the host's authentication middleware and
`Authorize`, and the rule that an `Authorize` target is always an `entities.id`. Intended for a
module author writing a service method or handler that gates `create` or `list` by resource type or
by owner, and for an `Authorizer` implementer deciding what to answer.

Also records the order in which mod-core's routes and services apply authentication, request-shape
validation, authorization, and lookup, and the target-0 call that the masked resolve makes.

Not covered here: the `Authorizer` and `OpResolver` interfaces in general (see the `authz/` row of
[AGENTS.md](../../AGENTS.md#key-types-and-packages) and the doc comments in `api/authz/authz.go`).

## The target rule

`Authorizer.Authorize(ctx, operation, target *int64)` takes one untyped `*int64`. The target is
**always an `entities.id`**: the object acted on, a parent entity for dependent data (for example
`list` of a legal entity's contacts), or nil when no specific target exists yet.

Passing a `types.id` as the target is a caller bug. `types.id` and `entities.id` are independent
sequences that both start at 1, and both are `int64`, so an implementation cannot detect the mix-up.
An entity-semantic implementation matches the value against whichever entity has that id, through
ownership or targeted grants, and admits an actor who has no authority over the type. This is an
authorization bypass.

## The type-level call

Type-level checks, such as admin-gated `create` or type-scoped `list`, use the helper:

```go
if err := authz.AuthorizeType(ctx, az, "create", typeID); err != nil {
    return err
}
```

`authz.AuthorizeType` behaves as follows:

| Condition | Result |
|---|---|
| `az` is nil, or `typeID <= 0` | `apiresp.ErrForbidden`, without calling `az`. |
| `az` implements `authz.TypeAuthorizer` | Its `AuthorizeType` result, unchanged and final. A deny is never retried through `Authorize`. |
| Otherwise | `az.Authorize(ctx, operation, nil)`. |

The helper never passes `typeID`, or any non-nil target, to `Authorize`.

The nil check detects only an untyped-nil `az`; a typed-nil pointer in the interface may panic on the nil receiver (failing closed), so Authorizers must be constructed non-nil.

## The fallback rule

A nil target is the core contract's "no specific target exists yet". The authorization-design
contract requires an `Authorizer` to answer it from wildcard grants only, which is the wildcard
subset of what `TypeAuthorizer` answers. So an `Authorizer` that lacks the capability, hides it
behind a decorator, or is a test stub still fails closed rather than matching an unrelated entity,
provided the implementation honors that contract.

The same rule has a fail-closed consequence for type grants. The nil-target fallback answers from
wildcard grants only, so an `Authorizer` that lacks the capability, or hides it behind a decorator,
denies a holder of a type grant. A type grant takes effect only through an implementation that
provides `TypeAuthorizer`.

## Implementing the capability

An `Authorizer` that can answer type-level questions implements:

```go
AuthorizeType(ctx context.Context, operation string, typeID int64) error
```

Go interfaces are structural, so no import of the core type is needed to satisfy it. The method
answers type-scoped authority only:

- wildcard grants (`target_id IS NULL`), and
- grants whose target is the entity of exactly `typeID` (the lookup is `types.entity_id` for that
  `typeID`), held directly or through target-group membership, by the actor or any actor group in
  its chain.

It never consults entity ownership. It never walks to parent or child types: a grant on a parent
type does not cover its subtypes (no subtype inheritance). It never treats `typeID` as an
`entities.id`. Callers do not invoke it directly; they call `authz.AuthorizeType`.

## The owner-scoped call

Creating or listing within an owner ("may the actor `create` a `service_account` owned by Acme?") is
a different question from a type-level one, and it uses the owner-scoped helper:

```go
owner, err := service.ResolveOwnershipSubject(ctx, q) // the owner CreateEntity will apply
if err != nil {
    return err
}
if err := authz.AuthorizeTypeIn(ctx, az, "create", typeID, owner); err != nil {
    return err
}
```

`authz.AuthorizeTypeIn(ctx, az, operation, typeID, ownerID *int64)` behaves as follows:

| Condition | Result |
|---|---|
| `ownerID` is nil | `authz.AuthorizeType(ctx, az, operation, typeID)`: a NULL owner is platform content, authorized at type level. |
| `az` is nil (including a typed-nil pointer, map, slice, func or chan), `typeID <= 0`, or `*ownerID <= 0` | `apiresp.ErrForbidden`, without calling `az`. |
| `az` implements `authz.OwnerScopedTypeAuthorizer` | Its `AuthorizeTypeIn` result, unchanged and final. |
| Otherwise | `authz.AuthorizeType(ctx, az, operation, typeID)`. |

The helper never passes `typeID`, `ownerID` or any non-nil target to `Authorize`: `typeID` is a
`types.id` and `ownerID` is not the target of an entity-level check, so either would match an
unrelated entity. The fallback is the same fail-closed rule as for `AuthorizeType`: an `Authorizer`
that lacks the capability, hides it behind a decorator, or is a test stub denies a holder of an
owned-scope grant or of the own arm. Those take effect only through an implementation that provides
`OwnerScopedTypeAuthorizer`.

An `Authorizer` that can answer owner-scoped questions implements:

```go
AuthorizeTypeIn(ctx context.Context, operation string, typeID int64, ownerID int64) error
```

It allows the call when any of these holds for the effective actor and its actor-group chain:

- a wildcard grant (held by operator actors only);
- a type-entity grant on the exact type (`types.entity_id` for `typeID`);
- an owned-scope grant with `target_id = ownerID` whose `target_type_id` is NULL, equals `typeID`, or,
  when `include_subtypes` is set, is an ancestor of `typeID`;
- the own arm: `ownerID` equals `profile_own_subject(actor)` and the operation confers ownership.

`impersonate` is never conferred by ownership.

## The Authorize contract

`Authorize(ctx, operation, target)` resolves the effective actor from the context: it is
`opctx.ProfileID`, the entity id of the acting profile. The profile is the only authority subject.
Under impersonation the effective actor is the impersonated profile, and the administrator is carried
separately in `AuthContext.ImpersonatorPrincipalID`.

### Evaluation order

A conforming implementation evaluates these arms in order:

1. **Wildcard**, for operator actors only: a grant with `target_id IS NULL` and `scope = 'entity'`.
2. **Entity grant and type-entity grant**, `scope = 'entity'` only: a grant on the target, or on a
   target group containing it, or on the entity of exactly the target's type (see
   [Type entities](#type-entities)).
3. **Owned-scope grant**, `scope = 'owned'`: a grant whose `target_id` is the target's `owner_id`
   (the grant's `target_type_id` NULL, equal to the target's type, or with `include_subtypes` an
   ancestor of it). The grant reaches what the owner owns, never the owner's own row.
4. **Own arm**: the target's `owner_id` equals `profile_own_subject(actor)` and the operation's
   `ownership_confers` is set.

The scope filter is what keeps arms 1 and 2 apart from arm 3. An owned-scope grant's `target_id` names
an owner, a party for example, not a granted entity. If the wildcard and entity-grant arms considered
it, "everything Acme owns" would also confer authority over Acme's own record. So `WildcardAdmin` and
`GrantedTarget` in the generated access functions consider only `scope = 'entity'` grants.

`grants.scope`, `grants.target_type_id`, `grants.include_subtypes` and
`authz_operations.ownership_confers` are columns that mod-authz creates; mod-core's generator reads
them by those exact names.

### The own arm

The own arm confers every operation that the operation catalog marks `ownership_confers`: it is
per-operation, not blanket. It never confers `impersonate`, and it never confers `manage`, because the
catalog invariant (enforced by mod-authz) is that an operation implying a non-conferring operation is
itself non-conferring, and `manage` implies `impersonate`. That invariant is what lets the generated
SQL test `ownership_confers` over the whole satisfied-by closure and get the answer for the requested
operation.

`profile_own_subject(actor)` is the holder only when the actor is a user's personal profile. A party
profile, a service account and a system actor have no own subject, so the own arm never matches for
them; a party profile reaches party-owned content through owned-scope grants. A user, who is its own
owner, reaches its own record through the own arm.

### Who checks what

Three checks surround an operation, and each runs in exactly one place. Every conforming `Authorizer`
relies on this division:

- **The host's authentication middleware** evaluates liveness and profile availability (confinement,
  the party gate and the party `min_acr`) once per request, in one database round trip, before it
  installs the `AuthContext`. `RequireAuth` then enforces the 401 gate from that context.
- **`Authorize` trusts the installed context.** It applies only the operation-level assurance gate
  (`op.min_acr` and `op.max_auth_age`), and only when the context carries a `SessionID` or a
  `CredentialID`. A context with a non-zero `ImpersonatorPrincipalID` always carries a session, so it
  is never exempt. The host's authentication middleware derives impersonation from the session row
  that also supplies the `SessionID`, so the invariant holds by construction; `opctx.WithAuthContext`
  and `Authorize` do not validate it.
- **Only contexts carrying the explicit system-actor marker, and the anonymous context, skip both
  checks.** `opctx.WithSystemActor` sets `AuthContext.SystemActor`, and `opctx.IsSystemActor(ctx)`
  is true only when the marker is set, `Anonymous` is false, `ImpersonatorPrincipalID` is 0 and
  `ProfileID` is positive. The marker asserts authority without authentication and is for trusted
  code only; a marker combined with impersonation or anonymity is not a system actor. A context
  with no session, no credential and no marker is **not** trusted, and a consumer must fail closed
  for it rather than infer trust from the absent fields. The anonymous context belongs to a
  grant-less profile.
- **An implementation may add gates of its own in a prelude before the arms.** A typical one
  refuses (`apiresp.ErrForbidden`) an actor outside the target's owning party whose session or
  credential does not meet that party's authentication policy, even for a wildcard or grant holder;
  such a refusal is not a contract violation. The `OwnerScopedTypeAuthorizer` arms are subject to
  the same prelude gates. An implementation that adds such a gate must apply the same predicate on
  the list side through [the row-filter hook](#the-row-filter-hook).

An assurance-gate refusal is returned as the shared action-required error,
`apiresp.ActionRequired(action, message, path, data)`, so that `apiresp.WriteError` renders it as the
step-up action envelope wherever it surfaces, rather than as a plain 403 or 409. The error unwraps to
`ErrConflict` for a 409 action and `ErrForbidden` for a 403 action, so `errors.Is` checks on those
sentinels keep working. Wrapping with `%w` does not break the match. The action codes belong to the
modules; mod-core registers none.

### The anonymous context

An unauthenticated request carries the `AuthContext` of the seeded `anonymous` system actor, whose
profile holds no grants, so authorization has an effective actor to evaluate. That context is not
authenticated: `authz.RequireAuthenticated` returns `apiresp.ErrUnauthenticated` (401) for a missing
`AuthContext`, an `AuthContext` with `Anonymous` set, or one whose `ProfileID` is not positive. Every
other installed context (normal, impersonating, system actor) with a positive `ProfileID` counts as
authenticated.

## Type entities

Every type has one entity of the sentinel type `type`, created together with the type. Grants and
target groups reference it through `grants.target_id`. A grant on a type's entity
(`types.entity_id`) confers the type-level abilities checked through `AuthorizeType`, for example
`create` and `list`, and also the same operation over every existing and future instance of exactly
that type. Entity-level `Authorize` and the list-side `accessible_<slug>_ids_for_actor` functions
that `GrantTableGenerator` produces both apply the instance rule. It works through target groups
and actor groups. It never extends to subtypes or parent types, and it never applies to type
entities themselves: a grant on the sentinel `type` entity confers nothing over other type
entities. Only `scope = 'entity'` grants feed it; an owned-scope grant never does. The identity
model restricts wildcard and type-entity grants to operator actors (mod-authz enforces it, not
mod-core). The reverse does not hold: a grant on an instance never satisfies a type-level check, and
`AuthorizeType` and the `TypeAuthorizer` contract are unchanged.

A type's own entity is a legitimate `entities.id` target for entity-level operations on the type
entity itself, for example `read` or `grant`. It is never a stand-in for the type id in a
type-level `create` or `list` check.

The design requires that type entities and instance entities not share a target group, and that
mod-authz, not mod-core, enforces it. mod-core's schema does not enforce it, and this document
does not assert that any peer module does. See [type-entities.md](./type-entities.md) for the type
entity data model.

> **Warning: a type grant is an instance-wide grant.**
>
> - A grant on a type entity confers the operation over **every existing and future instance** of
>   exactly that type, for every operation in its closure. `manage` on a type entity is full control
>   of every instance (read, update, delete, `impersonate`, `grant`, `revoke`, and any other operation
>   `manage` implies). For example, `manage` on the `user` type entity confers `impersonate`
>   of every user in a deployment that includes mod-users.
> - The `impersonate` of every user that `manage` on the `user` type entity confers includes users
>   whose profiles themselves hold wildcard or admin grants, so that grant is effectively full
>   admin.
> - `manage` or `grant` on the type entity of `authz_actor_group` or `authz_target_group` confers
>   authority over every group of that kind. Adding a member needs `grant` on the member and, for
>   actor groups, `update` and `grant` on the group; a bare `update` only permits removal. Such a
>   holder can edit groups that hold wildcard grants, a path to privilege escalation. The same
>   applies to every other type that has instances.
> - `list` implies `read`, so a type-level `list` grant also reads every instance of the type.
> - `manage` or `grant` on a type-only target group confers all of the above for every type in the
>   group.
> - It does not extend to subtypes or parent types, and it never applies to type entities
>   themselves.
> - A holder of `grant` on a type entity can hand out instance-wide authority over that type. Grant
>   on type entities only to principals trusted with every instance, and prefer `create` and `list`
>   for create-only or list-only authority.
> - Every `Authorizer` implementation, and every hand-written stand-in of one in tests, must apply
>   the same rule as `GrantTableGenerator`, or single-row and list checks disagree for type-grant
>   holders.

## How the access functions decide

`GrantTableGenerator` produces the list-side counterpart of `Authorize`: for each registered resource
slug, `accessible_<slug>_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])` returns the ids of
that type's entities the actor may act on. `p_actor_entity_id` is always the acting profile's entity
id, and `p_op_ids` is exactly one request's satisfied-by closure (the requested operation plus every
operation that implies it). Each body unions the four arms of
[the evaluation order](#evaluation-order), and every arm is scoped to the slug by
`type_is_or_descends_from(e.fundamental_type_id, '<slug>')`, so one type's rows never leak into
another type's function:

1. **Wildcard**: every row, when the actor chain holds a `scope = 'entity'` grant with
   `target_id IS NULL` for an operation in `p_op_ids`.
2. **Entity grant and instance form**: rows reachable from a `scope = 'entity'` grant, directly or
   through target groups, plus the instances of exactly the type whose type entity is reachable (never
   type entities themselves).
3. **Owned scope**: rows where an owned-scope grant held by the actor chain has
   `target_id = e.owner_id`, and `target_type_id` is NULL, equals the row's type, or, with
   `include_subtypes`, names a type the row's type descends from. The arm excludes the owner's own row
   (`e.id <> e.owner_id`), so an owned-scope grant on a party reaches what the party owns but never
   the party's own record, including a self-owned user. Owned-scope grants do not walk target groups,
   because the owner is the grant's target; actor-group membership applies through the actor chain.
4. **Own**: rows where `e.owner_id = profile_own_subject(p_actor_entity_id)` and some operation in
   `p_op_ids` has `authz_operations.ownership_confers`. The own subject is computed inside the
   function, so the function signature and parameter name are unchanged; the own arm does not exclude
   the owner's own row, which is how a user reaches its own record.

The generated SQL never reads `entities.created_by_profile_id`: creation provenance is not authority.

## The row-filter hook

An `Authorizer` implementation may refuse a target in its prelude, before any arm, for reasons the
four arms do not express. One example is an owning-party policy: the acting profile is outside the
party that owns the target, and the request's session or credential does not meet that party's
authentication requirements. The arms alone would then list rows that single-row `Authorize`
refuses. The row-filter hook lets the module apply the same gate on the list side. mod-core supplies
the call and its arguments, and the module supplies the predicate. mod-core knows nothing of what
the predicate tests.

**What the module supplies.** A `BOOLEAN` SQL function, named as `schema.function`:

```sql
<schema>.<function>(
    p_actor_entity_id BIGINT,  -- the acting profile (the access function's own argument)
    p_entity_id       BIGINT,  -- the candidate row's entities.id
    p_owner_id        BIGINT,  -- the candidate row's entities.owner_id; NULL when unowned
    p_session_id      BIGINT,  -- AuthContext.SessionID as bound; 0 = no session
    p_credential_id   BIGINT,  -- AuthContext.CredentialID as bound; 0 = no credential
    p_system_actor    BOOLEAN  -- opctx.IsSystemActor(ctx) as bound; false = not a system actor
) RETURNS BOOLEAN
```

The arguments are positional, in this order. A row is listed only when the predicate returns
`true`. Both `false` and `NULL` drop the row (fail closed).

**How it is installed.** `setup.NewRowFilterGenerator(inner, "schema.function")` wraps another
generator. `inner` is usually `setup.NewGrantTableGenerator()`, or a module's decorating generator
around it, so the filter also covers arms the decorator appends. Pass the result to `ApplyFuncs`
(or `GenerateFuncs`) in place of `inner`. The wrapper selects from the inner body as a derived
table, joins `entities` for `owner_id`, and calls the predicate once per row of the deduplicated
union, so no arm can admit a row the predicate rejects. The function name is validated: it must be
two lower_snake_case identifiers of at most 63 bytes each, the schema must not be a system schema,
and the schema must not share a name with a canonical reference. It is emitted exactly as written.
Qualification leaves it alone and does not add it to the canonical lists. Qualification does
qualify the wrapper's own `entities` join. Without the hook, `GenerateFuncs`, `ApplyFuncs` and
`GrantTableGenerator` emit byte-identical text to before, and a golden test pins that.

**How the request's authentication reaches it.** The access-function signature does not change, so
every list query in every module keeps calling `accessible_<slug>_ids_for_actor(actor, op_ids)`, and
app-mfmanager's managed-mode rewriter is unaffected. Instead, `setup.BindAuthInputs(ctx, tx)` writes
the session id, the credential id and the system-actor marker (`opctx.IsSystemActor`) of ctx's
`AuthContext` as transaction-local settings
(`set_config(..., true)` on mod-core-owned names). The generated call reads them with
`pg_catalog.current_setting` and passes them to the predicate. The binding lasts until the
transaction ends and never leaks to a later transaction on the same pooled connection. Explicit
function parameters were rejected for this purpose. A signature change would need a
`DROP FUNCTION` of the old signature, because `CREATE OR REPLACE` cannot change an argument list and
an overload would make two-argument calls ambiguous. It would also break every list query in every
composed module at once, including modules that do not use the hook.

**Missing binding.** A list query run outside a bound transaction (the caller never called
`BindAuthInputs`, or ran the query directly on a pool) passes `NULL` for all three inputs. A
bound context without a session or credential passes `0`, and one that is not a system actor passes
`false`, so the predicate can tell "no binding" apart from "bound, no session" and from "bound, a
trusted system actor" (`p_system_actor` true). A context that merely lacks a session and a
credential is not a system actor. An unbound caller is a caller that skipped the binding, not a trusted
context. The predicate should therefore refuse any row its gate would refuse. The failure is
silent: the list returns fewer rows rather than an error. A module adopting the hook must bind in
every transaction that runs a list query. In a composed app that includes list queries of other
modules on the same access functions.

**Cost.** The predicate runs once per candidate row, after deduplication, plus one primary-key
lookup on `entities`. For a wildcard actor that is every row of the type. The wrapped access
function stays a single `SELECT` and is still inlined into the calling query (checked with
`EXPLAIN` on PostgreSQL 16: no `Function Scan`). The predicate sits in a plain `WHERE` position. A
`LANGUAGE sql STABLE` predicate with no `SET` clause and no `SECURITY DEFINER`, whose body is a
single expression without subqueries, is inlined too. A predicate that reads tables, as any real
policy check does, is called once per row. Back its lookups with indexes.

**Parity obligation.** A module that adds an implementation-level gate to single-row `Authorize`
must supply the same predicate on the list side, reading the session, the credential and the system-actor marker the same way,
or list and single-row checks disagree. `authz/setup/paritytest.Compare` runs a module's list
functions under the binding against its `Authorizer` for one request context and operation, and
reports every disagreeing row. mod-core's own conformance test uses it with the stand-in
`authztest.EntitySemantic.RowFilter`.

## How the access functions are hardened

The `accessible_<slug>_ids_for_actor` functions are `LANGUAGE sql` and invoker-rights, and they name
`entities`, `types`, `grants`, `authz_operations`, `authz_actor_group_members`,
`authz_target_group_members`, `type_is_or_descends_from` and `profile_own_subject`. A bare name re-resolves at call time against the calling session's
`search_path`, so a temporary table or a same-named object in an earlier schema could change which
rows an access function returns.

- **The generator's text is deliberately unqualified.** `GenerateFuncs` and
  `GrantTableGenerator.GenerateForResource` emit the eight canonical names bare. app-mfmanager's
  managed-mode rewriter schema-qualifies that text itself and fails provisioning if a canonical name
  stops appearing bare, and downstream text tests depend on the same shape. Qualifying in the
  generator would break both, so the generator output and its `GenerateFuncs` format are unchanged.
- **`ApplyFuncs` qualifies on the standalone path.** Before executing the DDL, in the same
  transaction, it resolves the schema of each canonical name that actually appears bare (relations
  through `pg_class`, functions through `pg_proc`, ignoring system schemas and temporary schemas)
  and rewrites every bare occurrence to `"<schema>"."<name>"`. `public` wins when the name is there,
  otherwise the single schema that has it; a name that exists nowhere, or only in several non-public
  schemas, fails with an error rather than producing a dangling or guessed reference. Column and
  alias references, string literals, comments, already-quoted identifiers and the body's own CTE
  names are left alone, so rewriting twice is a no-op. A generator that names none of the canonical
  names (`DenyingGenerator`, `PermissiveGenerator`) is applied unchanged. No `SET` clause is added to
  the created functions.
- **Callers that bypass `ApplyFuncs` must qualify for themselves.** Anything that executes
  `GenerateFuncs` output directly, as the managed-mode provisioner does, is responsible for
  qualifying the canonical names before the functions run.

### Why qualification, not `SET search_path`

Pinning each access function with `SET search_path = public, pg_temp` (the approach used for the
baseline trigger functions) was measured and rejected. On PostgreSQL 16.15, with 10,000 and 100,000
natural persons and three actor shapes (a wildcard grant, a targeted grant on a 50-member group, and
ownership of only itself), both list and single-row queries joined to the function:

| Variant | Plan shape | Overhead against the unqualified text |
|---|---|---|
| Unqualified (the generator's text) | Inlined into the calling plan in every scenario | baseline |
| Schema-qualified | Identical to the unqualified plan in every scenario | Pooled median within -13.8% to +4.0%; single sub-3 ms cells above 5% did not reproduce when run order was swapped and are noise |
| `SET search_path` | `Function Scan` in every scenario (the function is not inlined) | Single-row queries about 7x to 10x slower for targeted and self-owned actors (2.4 to 3.3 ms against about 0.33 ms), and about 1000x for a wildcard actor (about 36 ms at 10k and 330 to 357 ms at 100k against about 0.35 ms); list queries from 62% faster to 7% slower, a plan trade-off |

A `SET` clause on a function prevents inlining, so the planner materializes the whole accessible set
before filtering it, which is what makes the single-row `WHERE entity_id = $n` queries so much
slower. Qualification keeps the function inlinable with the same plan
and, in the measured data, no overhead beyond noise. Both the recursive CTE body and the qualified
names inline on PostgreSQL 16. Re-measure before changing a large-scale plan shape or the
PostgreSQL major version.

## Request order and the target-0 call

mod-core's HTTP routes and the service methods behind them reject a request at the first stage that
applies, in this order. The ecosystem rule is in
`docs/mf-standards/architecture/http-error-precedence.md`; this section records how mod-core
realizes it.

| # | Status | Stage | How mod-core does it |
|---|---|---|---|
| 1 | 401 | Unauthenticated | `authz.RequireAuth`, mounted at router level, not per handler (see below). It reads the installed `AuthContext`; the anonymous context answers 401. |
| 2 | 400 | Request shape | Stateless decode only: `apiresp.DecodeJSON` and `apiresp.ParseUUIDParam`. No database or service call. |
| 3 | 403 | Authorization | `entity.Resolver.AuthorizeResolve` for an id-addressed target; `authz.AuthorizeType` or a nil-target `Authorize` otherwise. A missing id is 403. |
| 4 | 404 / 409 | Lookup, then conflict | The real lookup after authorization (404 only if the row vanishes in a race), then state conflicts such as a duplicate app slug. |

**Authentication is mounted at the router, not in handlers.** `httpapi.NewRouter` applies
`authz.RequireAuth` with `r.Use`, so every route it serves, including unknown paths under the core
`/v1` catch-all, answers an anonymous caller 401 before decode or authorization. The registrars that
attach to a shared `/v1` router (`RegisterAppRoutes`, `RegisterFieldCryptoKeyRoutes`) cannot use
`r.Use` on the shared router without gating peer modules' routes, so each applies `RequireAuth`
inside its own `r.Group`; the gate covers only that registrar's routes. Handlers carry no inline 401
check, and the former actor accessors on `opctx` no longer exist: the gate reads the installed
`AuthContext`, so an impersonating or system-actor context with a positive `ProfileID` reaches
authorization, while the anonymous context and a zero-value context get 401. The module manifest entry for the `/v1` router
declares `scope: authenticated` explicitly, because mfgen treats an empty scope as public.

**Stateless decode comes before authorization.** Handlers parse path UUIDs and decode bodies first.
An unauthorized caller sending a malformed body or UUID therefore gets 400, and an anonymous caller
gets 401. Decode failures use detail codes `invalid_json_body`, `invalid_uuid`, and
`body_too_large`; unknown members, trailing data, an empty body, and a body over 1 MiB are 400. The
field-crypto key routes keep their 4 KiB cap and the `field_crypto_keys.` code prefix, and
`Rotate`, `MarkCompromised`, and `SetGrace` now run every stateless check (body decode, grace
checks, key-material parsing, the `{version}` parameter) before the nil-target `manage` authorize.
None of these routes is authorize-first, and `Cipher.Reload` is reachable only after authorization.

**A masked resolve gives 403 for a missing id.** For id-addressed targets the resolve and the
authorize are one step, `Resolver.AuthorizeResolve`:

1. It requires an authenticated effective actor through `authz.RequireAuthenticated`
   (`ErrUnauthenticated` for a missing or anonymous `AuthContext`).
2. A nil authorizer fails closed (`ErrForbidden`) before any database read.
3. It looks the id up. On a hit it calls `Authorize(ctx, op, &entityID)` and returns that error
   unchanged. On a miss it calls `Authorize(ctx, op, &0)`, discards the result, and always returns
   `ErrForbidden`, so a missing id and an existing-but-forbidden id are indistinguishable, including
   for an admin.

The service methods that fetch then authorize (`EntityService.Archive` and the `UpdateByEntityUUID`
methods of the natural person, organization, and service account services) call it inside the
service, so in-process callers see the same order as HTTP: `ErrForbidden` for a missing id and
`ErrUnauthenticated` when no actor is in the context. The apps handler routes `GET`, `PUT`, and
`DELETE /v1/apps/{uuid}` through it with operations `read`, `update`, and `delete` (an app's
`apps.id` is its `entities.id`), after the path UUID parse and, for `PUT`, the body decode. The
real lookup follows authorization, so a 404 appears only when the row vanishes between the two.

**Accepted residual: the resolve is not type-scoped.** The `slug` argument is an error label only;
`AuthorizeResolve` looks the id up in `entities` regardless of its type and authorizes against it.
A caller who is already authorized on an existing entity of another type therefore passes the
resolve and gets a 404 from the subsequent subtype lookup (for example `PUT
/entities/organizations/{uuid}` with a natural person's id), while a nonexistent id gets 403. This
reveals only that an id the caller is already authorized on is not of the requested type, so no
unauthorized caller gains an existence oracle. Accepted; do not add a type check to the resolve.

**The target-0 authorizer rule.** The miss call passes target `0`, which is never a real
`entities.id`. Every `Authorizer` reachable through `AuthorizeResolve` must deny target 0 (no grant
can legitimately match it), must not panic or fail loudly on it, and must not treat it as misuse.
Operators should expect audit logs to show one extra `Authorize` call with target 0 per masked
miss. Test fakes that count `Authorize` calls must allow it. This is distinct from the nil target of
`AuthorizeType`'s fallback and from the rule that a target is never a `types.id`.

**Conflicts come after authorization.** `POST /v1/apps` and `PUT /v1/apps/{uuid}` return 409 with
detail code `apps.slug_taken` on a duplicate slug (a Postgres unique violation on the
`apps_slug_key` constraint; a unique violation on any other constraint stays a 500). Only an
authorized caller can see it. `PUT /entities/service-accounts/{uuid}` now updates the label (inside
a transaction, with the same `update` observer events as the other entity updates). The blank-name
checks on the natural person, organization and service account create routes are stateless shape
errors: the handlers run them right after decoding the body and before the service's
`AuthorizeType`, so an unauthorized caller with a blank name gets 400, not 403. The update routes
follow the same rule: a present but blank (after trimming) `given_name`, `family_name`,
`legal_name` or `label` is a stateless 400 before authorization, and an absent or null field stays a
no-op. The services keep their own blank checks (after `AuthorizeType` on create, after
`AuthorizeResolve` on update) for non-HTTP callers.

**Order is tested.** `api/httpapi` carries one `apiresp/ordertest` route per handler for the apps,
entity, and field-crypto routes (`apps_order_test.go`, `entities_order_test.go`,
`field_crypto_keys_order_test.go`), asserting 401, then 400, then 403 (identical envelopes for a
missing and a forbidden id), then the late 409s. Apps routes set `AuthorizedMissingStatus: 403`
because every miss is masked. No mod-core route sets `AuthzFirst`: the create routes decode before
the service's `AuthorizeType`. Further tests assert that `RequireAuth` covers every route, that the
group-scoped gate does not gate a peer route on a shared router, and that a masked miss calls
`Authorize` once with target 0 and opens no transaction.

## Adopting the helper in a module

A module that carries a local structural interface and helper for the same purpose (for example
mod-users, mod-authz, and mod-workflows) can switch to the core definition once its build sees a
mod-core commit that contains it.
Note the local helpers differ in edge-case guards (mod-authz does not reject a nil `az` or `typeID <= 0`; mod-users does not reject a nil `az`), so switching also adopts the core guards. The steps are:

- Replace the local helper body with `authz.AuthorizeType(ctx, az, op, typeID)`.
- Replace the local interface with an alias, `type TypeAuthorizer = authz.TypeAuthorizer`, keeping
  the compile-time assertion. This applies only to mod-users' exported `localAuthz.TypeAuthorizer`,
  which has one. The mod-authz and mod-workflows interfaces are unexported (`typeAuthorizer`), so for
  them, delete the local interface and call `authz.AuthorizeType` directly. The method signatures must
  stay identical so structural satisfaction holds.
- Authorizer decorators should forward `AuthorizeType` and `AuthorizeTypeIn` to the wrapped
  authorizer. Until they do, callers take the fallback, which fails closed.

Modules do not have to wait for each other: the local helpers and the core helper
share the same `AuthorizeType` method signature, so they interoperate.

## mod-core call sites

mod-core's type-level `create` paths use the helpers. `NaturalPersonService.Create`,
`OrganizationService.Create` and `ServiceAccountService.Create` (and its
`CreateServiceAccountInTx`) call `authz.AuthorizeTypeIn` against the owner that
`service.CreateEntity` will apply, resolved with `service.ResolveOwnershipSubject` (a service account
also accepts an explicit owner, and only a `user`-held acting profile may create one).
`AppsHandler.Create` (`POST /v1/apps`; the handler decodes the body before the authorization call,
see [Request order and the target-0 call](#request-order-and-the-target-0-call)) creates platform
content with a NULL owner, so it calls `authz.AuthorizeType`, which is the `AuthorizeTypeIn` case with
no owner. These call sites never pass the type id as an entity target. A grant on an
unrelated entity whose id happens to equal the type id confers nothing: a non-wildcard actor who
owns, or holds a targeted grant over, the entity whose id equals the type id is denied with
`ErrForbidden`. A grant on the type's own entity is honoured only through `AuthorizeType` (or
`AuthorizeTypeIn`). Wildcard `manage` and `create` holders are unaffected (a non-positive type id is
denied for everyone). mod-core has no type-scoped `list` call: `AppsHandler.List` authorizes with a
nil target.

The ecosystem call-shape table in `docs/mf-standards/architecture/authorization-design.md` still
describes passing the type id as the target. That submodule is not edited from mod-core; the
design requires that mod-authz, not mod-core, correct it. The rule in this
document and in the `api/authz/authz.go` doc comments is authoritative for mod-core.
