// Package authztest holds integration-test support for exercising mod-core's
// type-level authorization against a real Postgres database: minimal stand-ins
// for the grant, operation and group tables, profile seed helpers, and test
// authorizers.
//
// THIS IS NOT PRODUCTION CODE. Only _test.go files (behind the integration
// build tag) may import it. The authorizers below MODEL the production
// users-module Authorizer closely enough to reproduce its entity-semantic
// treatment of a non-nil Authorize target (EntitySemantic), its exact-type
// AuthorizeType arm and its owner-scoped AuthorizeTypeIn (TypeAware); they are
// not that implementation and make no attempt to match its operation registry,
// caching, or error surface. mod-core owns no grants or group tables and no
// operation registry (those belong to peer modules), so the stand-ins here use
// one fixed operation id per verb.
//
// The stand-in grants table carries the mod-authz column contract the
// generated access functions depend on, with exactly these names: scope
// ('entity' or 'owned', default 'entity'), target_type_id (BIGINT NULL
// REFERENCES types(id), non-NULL only when scope is 'owned') and
// include_subtypes (BOOLEAN NOT NULL DEFAULT false); the authz_operations
// stand-in carries ownership_confers (BOOLEAN NOT NULL). It also models the
// operation-implication invariant the own arm relies on: an operation that
// implies a non-conferring operation is itself non-conferring (so "manage",
// which implies "impersonate", is non-conferring), which makes "some operation
// in the satisfied-by closure confers" equal to "the requested operation
// confers".
package authztest

import (
	"context"
	"fmt"
	"regexp"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moduleforge/core-api/apiresp"
	"github.com/moduleforge/core-api/authz"
	"github.com/moduleforge/core-api/opctx"
	coredb "github.com/moduleforge/core-model/db"
)

// Stand-in operation ids, one per verb. OpManage is a wildcard-capable
// "manage"-style operation that, like the production registry, satisfies every
// other verb (a grant on it answers "create", "read", "impersonate", ...).
const (
	OpCreate      int32 = 1
	OpRead        int32 = 2
	OpUpdate      int32 = 3
	OpDelete      int32 = 4
	OpList        int32 = 5
	OpManage      int32 = 6
	OpImpersonate int32 = 7
)

// standInOperations is the authz_operations seed: one row per stand-in
// operation id.
//
// Operation-implication invariant (mod-authz decision D6): an operation that
// implies a non-conferring operation is itself non-conferring. "manage"
// satisfies every verb, including "impersonate", and "impersonate" is never
// conferred by ownership, so "manage" is non-conferring too; the CRUD verbs and
// "list" confer. This makes "some operation in the satisfied-by closure
// confers" equal to "the requested operation confers", which is what the own
// arm tests.
var standInOperations = []struct {
	id               int32
	slug             string
	ownershipConfers bool
}{
	{OpCreate, "create", true},
	{OpRead, "read", true},
	{OpUpdate, "update", true},
	{OpDelete, "delete", true},
	{OpList, "list", true},
	{OpManage, "manage", false},
	{OpImpersonate, "impersonate", false},
}

// OperationIDs returns the stand-in operation ids that satisfy op: the verb's
// own id and OpManage (the satisfied-by closure). It returns nil for an unknown
// verb, which makes the authorizers fail closed.
func OperationIDs(op string) []int32 {
	var own int32
	switch op {
	case "create":
		own = OpCreate
	case "read":
		own = OpRead
	case "update":
		own = OpUpdate
	case "delete":
		own = OpDelete
	case "list":
		own = OpList
	case "impersonate":
		own = OpImpersonate
	case "manage":
		return []int32{OpManage}
	default:
		return nil
	}
	return []int32{own, OpManage}
}

// SetupSchema creates stand-in authorization tables in the (already migrated)
// mod-core database (grants, authz_operations and the two group-member
// tables), plus the two group entity types. mod-core's schema has none of these
// tables; the real ones live in peer modules.
func SetupSchema(ctx context.Context, pool *pgxpool.Pool) error {
	const schemaSQL = `
CREATE TABLE grants (
    id           BIGSERIAL PRIMARY KEY,
    actor_id     BIGINT NOT NULL REFERENCES entities(id),
    operation_id INT    NOT NULL,
    target_id    BIGINT REFERENCES entities(id),
    scope            TEXT    NOT NULL DEFAULT 'entity' CHECK (scope IN ('entity', 'owned')),
    target_type_id   BIGINT  NULL REFERENCES types(id),
    include_subtypes BOOLEAN NOT NULL DEFAULT false,
    -- target_type_id narrows an owned-scope grant only.
    CONSTRAINT grants_target_type_owned_only CHECK (target_type_id IS NULL OR scope = 'owned'),
    -- An owned-scope grant names its owner in target_id.
    CONSTRAINT grants_owned_has_owner CHECK (scope <> 'owned' OR target_id IS NOT NULL)
);

CREATE TABLE authz_operations (
    id                INT     PRIMARY KEY,
    slug              TEXT    UNIQUE NOT NULL,
    ownership_confers BOOLEAN NOT NULL
);

CREATE TABLE authz_actor_group_members (
    group_id  BIGINT NOT NULL REFERENCES entities(id),
    member_id BIGINT NOT NULL REFERENCES entities(id),
    PRIMARY KEY (group_id, member_id)
);

CREATE TABLE authz_target_group_members (
    group_id  BIGINT NOT NULL REFERENCES entities(id),
    member_id BIGINT NOT NULL REFERENCES entities(id),
    PRIMARY KEY (group_id, member_id)
);
`
	if _, err := pool.Exec(ctx, schemaSQL); err != nil {
		return fmt.Errorf("create stand-in authz tables: %w", err)
	}
	for _, op := range standInOperations {
		if _, err := pool.Exec(ctx,
			`INSERT INTO authz_operations (id, slug, ownership_confers) VALUES ($1, $2, $3)`,
			op.id, op.slug, op.ownershipConfers); err != nil {
			return fmt.Errorf("seed authz_operations %q: %w", op.slug, err)
		}
	}
	const seedGroupType = `
INSERT INTO types (slug, parent_id, concrete, name, description)
SELECT $1, id, true, $2, 'Test-only stand-in for a peer-module group type.'
FROM types WHERE slug = 'entity'
ON CONFLICT (slug) DO NOTHING`
	for _, g := range [][2]string{
		{"authz_actor_group", "Authorization Actor Group"},
		{"authz_target_group", "Authorization Target Group"},
	} {
		if _, err := pool.Exec(ctx, seedGroupType, g[0], g[1]); err != nil {
			return fmt.Errorf("seed %s type: %w", g[0], err)
		}
	}
	return nil
}

// SeedEntity inserts a bare entity of the given concrete type slug (no subtype
// rows, NULL owner and creator) and returns its id. Used for group entities, which need only an
// entities row.
func SeedEntity(ctx context.Context, pool *pgxpool.Pool, typeSlug string) (int64, error) {
	q := coredb.New(pool)
	typ, err := q.GetTypeBySlug(ctx, typeSlug)
	if err != nil {
		return 0, fmt.Errorf("resolve type %q: %w", typeSlug, err)
	}
	ent, err := q.CreateEntity(ctx, coredb.CreateEntityParams{FundamentalTypeID: typ.ID})
	if err != nil {
		return 0, fmt.Errorf("create %s entity: %w", typeSlug, err)
	}
	return ent.ID, nil
}

// SeedUserProfile inserts a user (entity + principal) and its personal profile
// through mod-core's own queries and returns the profile's entity id. See
// SeedUser, which also returns the principal id. Grants are held by profiles and
// the service layer resolves the creating owner from the acting profile, so this
// is the actor to use for tests that run the real Create paths.
func SeedUserProfile(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	_, profileID, err := SeedUser(ctx, pool)
	return profileID, err
}

// SeedUser inserts a user (entity + principal) and its personal profile and
// returns the principal's and the profile's entity ids. The user owns itself
// (the self-owner default) and the profile is owned by the user, as production
// creates them, so profile_own_subject(profileID) is the user's id. The profile
// has no creator: it is seed data.
func SeedUser(ctx context.Context, pool *pgxpool.Pool) (principalID, profileID int64, err error) {
	q := coredb.New(pool)
	userType, err := q.GetTypeBySlug(ctx, "user")
	if err != nil {
		return 0, 0, fmt.Errorf("resolve user type: %w", err)
	}
	user, err := q.CreateEntity(ctx, coredb.CreateEntityParams{FundamentalTypeID: userType.ID})
	if err != nil {
		return 0, 0, fmt.Errorf("create user entity: %w", err)
	}
	if _, err := q.CreatePrincipal(ctx, user.ID); err != nil {
		return 0, 0, fmt.Errorf("create user principal: %w", err)
	}
	profileID, err = seedProfile(ctx, q, user.ID, pgtype.Int8{}, user.ID)
	if err != nil {
		return 0, 0, err
	}
	return user.ID, profileID, nil
}

// SeedPartyProfile inserts an active party profile of the given user principal
// in the given party (a natural person or organization entity) and returns the
// profile's entity id. The profile entity is owned by the party, its ownership
// subject, so profile_own_subject of it is NULL and the own arm never applies.
func SeedPartyProfile(ctx context.Context, pool *pgxpool.Pool, userID, partyID int64) (int64, error) {
	return seedProfile(ctx, coredb.New(pool), userID, pgtype.Int8{Int64: partyID, Valid: true}, partyID)
}

// seedProfile inserts an active profile entity owned by ownerID plus its
// profiles row for (holderID, partyID). A zero partyID value (Valid false) is
// the holder's personal profile.
func seedProfile(ctx context.Context, q *coredb.Queries, holderID int64, partyID pgtype.Int8, ownerID int64) (int64, error) {
	profileType, err := q.GetTypeBySlug(ctx, "profile")
	if err != nil {
		return 0, fmt.Errorf("resolve profile type: %w", err)
	}
	pe, err := q.CreateEntity(ctx, coredb.CreateEntityParams{
		FundamentalTypeID: profileType.ID,
		OwnerID:           pgtype.Int8{Int64: ownerID, Valid: true},
	})
	if err != nil {
		return 0, fmt.Errorf("create profile entity: %w", err)
	}
	now := time.Now()
	if _, err := q.CreateProfile(ctx, coredb.CreateProfileParams{
		EntityID: pe.ID, HolderID: holderID, PartyID: partyID, Status: "active", Source: "manual", StartedAt: &now,
	}); err != nil {
		return 0, fmt.Errorf("create profile: %w", err)
	}
	return pe.ID, nil
}

// SeedServiceAccount inserts a service account (entity + principal +
// service_accounts row) owned by ownerID, a user or legal entity, together with
// its personal profile, and returns the account's and the profile's entity ids.
// The deferred one-personal-profile check requires the profile to be committed
// with the account, so everything is written in one transaction. The profile is
// owned by ownerID, the account's ownership subject.
func SeedServiceAccount(ctx context.Context, pool *pgxpool.Pool, label string, ownerID int64) (accountID, profileID int64, err error) {
	saType, err := coredb.New(pool).GetTypeBySlug(ctx, "service_account")
	if err != nil {
		return 0, 0, fmt.Errorf("resolve service_account type: %w", err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("begin service account seed: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op after a successful Commit
	q := coredb.New(tx)
	ent, err := q.CreateEntity(ctx, coredb.CreateEntityParams{
		FundamentalTypeID: saType.ID,
		OwnerID:           pgtype.Int8{Int64: ownerID, Valid: true},
	})
	if err != nil {
		return 0, 0, fmt.Errorf("create service account entity: %w", err)
	}
	if _, err := q.CreatePrincipal(ctx, ent.ID); err != nil {
		return 0, 0, fmt.Errorf("create service account principal: %w", err)
	}
	if _, err := q.CreateServiceAccount(ctx, coredb.CreateServiceAccountParams{EntityID: ent.ID, Label: label}); err != nil {
		return 0, 0, fmt.Errorf("create service_account: %w", err)
	}
	profileID, err = seedProfile(ctx, q, ent.ID, pgtype.Int8{}, ownerID)
	if err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, 0, fmt.Errorf("commit service account seed: %w", err)
	}
	return ent.ID, profileID, nil
}

// SeedSystemActor ensures the system actor with the given slug through
// core_ensure_system_actor (idempotent per slug) and returns its personal
// profile's entity id. profile_own_subject of that profile is NULL.
func SeedSystemActor(ctx context.Context, pool *pgxpool.Pool, slug, name string) (int64, error) {
	if _, err := pool.Exec(ctx, `SELECT core_ensure_system_actor($1, $2)`, slug, name); err != nil {
		return 0, fmt.Errorf("ensure system actor %q: %w", slug, err)
	}
	sa, err := coredb.New(pool).GetSystemActorBySlug(ctx, slug)
	if err != nil {
		return 0, fmt.Errorf("resolve system actor %q: %w", slug, err)
	}
	return sa.PersonalProfileID, nil
}

// SeedNaturalPerson inserts entity -> legal_entity -> natural_person through
// mod-core's own queries and returns the entity id. The person has a NULL
// owner and no creator: it is seed data, not created by an acting profile.
func SeedNaturalPerson(ctx context.Context, pool *pgxpool.Pool, given, family string) (int64, error) {
	q := coredb.New(pool)
	id, err := SeedEntity(ctx, pool, "natural_person")
	if err != nil {
		return 0, err
	}
	if _, err := q.CreateLegalEntity(ctx, id); err != nil {
		return 0, fmt.Errorf("create legal_entity: %w", err)
	}
	if _, err := q.CreateNaturalPerson(ctx, coredb.CreateNaturalPersonParams{
		EntityID:   id,
		GivenName:  pgtype.Text{String: given, Valid: true},
		FamilyName: pgtype.Text{String: family, Valid: true},
	}); err != nil {
		return 0, fmt.Errorf("create natural_person: %w", err)
	}
	return id, nil
}

// SeedOrganization inserts entity -> legal_entity -> organization through
// mod-core's own queries and returns the entity id. Like SeedNaturalPerson it
// has a NULL owner and no creator. It is a party a user can hold a party profile
// in (SeedPartyProfile) and an owner for service accounts and owned content.
func SeedOrganization(ctx context.Context, pool *pgxpool.Pool, legalName string) (int64, error) {
	q := coredb.New(pool)
	id, err := SeedEntity(ctx, pool, "organization")
	if err != nil {
		return 0, err
	}
	if _, err := q.CreateLegalEntity(ctx, id); err != nil {
		return 0, fmt.Errorf("create legal_entity: %w", err)
	}
	if _, err := q.CreateOrganization(ctx, coredb.CreateOrganizationParams{
		EntityID: id, LegalName: legalName, LegalForm: "llc",
	}); err != nil {
		return 0, fmt.Errorf("create organization: %w", err)
	}
	return id, nil
}

// Grant inserts an entity-scope grant of operation opID to actor over target
// (nil target = wildcard grant).
func Grant(ctx context.Context, pool *pgxpool.Pool, actor int64, opID int32, target *int64) error {
	if _, err := pool.Exec(ctx,
		`INSERT INTO grants (actor_id, operation_id, target_id) VALUES ($1, $2, $3)`,
		actor, opID, target); err != nil {
		return fmt.Errorf("insert grant: %w", err)
	}
	return nil
}

// GrantOwned inserts an owned-scope grant of operation opID to actor over
// everything owner owns (target_id = owner). A nil targetTypeID covers every
// type the owner owns; otherwise the grant is narrowed to that types.id, and to
// its subtypes as well when includeSubtypes is set.
func GrantOwned(ctx context.Context, pool *pgxpool.Pool, actor int64, opID int32, owner int64, targetTypeID *int64, includeSubtypes bool) error {
	if _, err := pool.Exec(ctx,
		`INSERT INTO grants (actor_id, operation_id, target_id, scope, target_type_id, include_subtypes)
VALUES ($1, $2, $3, 'owned', $4, $5)`,
		actor, opID, owner, targetTypeID, includeSubtypes); err != nil {
		return fmt.Errorf("insert owned-scope grant: %w", err)
	}
	return nil
}

// AddTargetGroupMember puts member into target group group.
func AddTargetGroupMember(ctx context.Context, pool *pgxpool.Pool, group, member int64) error {
	if _, err := pool.Exec(ctx,
		`INSERT INTO authz_target_group_members (group_id, member_id) VALUES ($1, $2)`,
		group, member); err != nil {
		return fmt.Errorf("insert target group member: %w", err)
	}
	return nil
}

// AddActorGroupMember puts member into actor group group.
func AddActorGroupMember(ctx context.Context, pool *pgxpool.Pool, group, member int64) error {
	if _, err := pool.Exec(ctx,
		`INSERT INTO authz_actor_group_members (group_id, member_id) VALUES ($1, $2)`,
		group, member); err != nil {
		return fmt.Errorf("insert actor group member: %w", err)
	}
	return nil
}

// CollisionType describes the test-only concrete type registered by
// SeedCollisionFixture, whose types.id is NOT its type entity's id, plus an
// ordinary instance entity inserted at entities.id == types.id.
type CollisionType struct {
	// Slug is the test-only type's slug.
	Slug string
	// TypeID is the type's types.id.
	TypeID int64
	// TypeEntityID is the type's own type entity (types.entity_id); it differs
	// from TypeID.
	TypeEntityID int64
	// InstanceID is an unowned instance entity of the test-only type's sibling
	// concrete type (organization) whose entities.id equals TypeID.
	InstanceID int64
}

// Fixture is the result of SeedCollisionFixture.
type Fixture struct {
	// TypeIDs maps a requested type slug to its types.id.
	TypeIDs map[string]int64
	// TypeEntityIDs maps a requested type slug to that type's own type entity
	// (types.entity_id).
	TypeEntityIDs map[string]int64
	// CollidingEntityIDs maps a requested type slug to the id of the entity
	// whose entities.id equals that slug's types.id. It has no key for a slug
	// when no such entity exists.
	CollidingEntityIDs map[string]int64
	// CollidingIsOwnTypeEntity records, per slug present in CollidingEntityIDs,
	// whether that entity is the slug's own type entity (types.entity_id).
	CollidingIsOwnTypeEntity map[string]bool
	// Instance is the test-only type and its instance-at-type-id collision.
	Instance CollisionType
}

// InstanceCollisionSlug is the slug of the test-only concrete type.
const InstanceCollisionSlug = "authztest_collision"

// SeedCollisionFixture builds the deterministic entity-id/type-id collisions.
// Type entities occupy the low entity ids, so the ownership arm this fixture
// once built (an owned entity inserted at id == types.id) is structurally
// impossible: the id is taken, the occupant is a type entity, and type entities
// are unowned with an immutable owner_id. It therefore:
//
//   - for each requested slug, resolves types.id and types.entity_id, and
//     records the entity whose id equals types.id (the collision target) and
//     whether it is that type's own type entity. It never inserts an entity at
//     a type id for these slugs;
//   - registers the test-only concrete type InstanceCollisionSlug after
//     advancing the types id sequence beyond every entities.id, so its
//     types.id is not its type entity's id, then inserts an unowned instance
//     entity at id == that types.id and advances the entities id sequence past
//     it. This is the instance-entity collision (the ilu6 regression).
func SeedCollisionFixture(ctx context.Context, pool *pgxpool.Pool, typeSlugs ...string) (Fixture, error) {
	q := coredb.New(pool)
	fx := Fixture{
		TypeIDs:                  map[string]int64{},
		TypeEntityIDs:            map[string]int64{},
		CollidingEntityIDs:       map[string]int64{},
		CollidingIsOwnTypeEntity: map[string]bool{},
	}

	for _, slug := range typeSlugs {
		typ, err := q.GetTypeBySlug(ctx, slug)
		if err != nil {
			return Fixture{}, fmt.Errorf("resolve type %q: %w", slug, err)
		}
		if !typ.EntityID.Valid {
			return Fixture{}, fmt.Errorf("type %q has no type entity", slug)
		}
		fx.TypeIDs[slug] = typ.ID
		fx.TypeEntityIDs[slug] = typ.EntityID.Int64

		var taken bool
		if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM entities WHERE id = $1)`, typ.ID).Scan(&taken); err != nil {
			return Fixture{}, fmt.Errorf("check entity id %d: %w", typ.ID, err)
		}
		if taken {
			fx.CollidingEntityIDs[slug] = typ.ID
			fx.CollidingIsOwnTypeEntity[slug] = typ.ID == typ.EntityID.Int64
		}
	}

	inst, err := seedInstanceCollision(ctx, pool)
	if err != nil {
		return Fixture{}, err
	}
	fx.Instance = inst
	return fx, nil
}

func seedInstanceCollision(ctx context.Context, pool *pgxpool.Pool) (CollisionType, error) {
	q := coredb.New(pool)
	var maxEntity int64
	if err := pool.QueryRow(ctx, `SELECT COALESCE(max(id), 0) FROM entities`).Scan(&maxEntity); err != nil {
		return CollisionType{}, fmt.Errorf("read max entities.id: %w", err)
	}
	if _, err := pool.Exec(ctx,
		`SELECT setval(pg_get_serial_sequence('types','id'), GREATEST($1::bigint + 10, (SELECT max(id) FROM types)))`,
		maxEntity); err != nil {
		return CollisionType{}, fmt.Errorf("advance types id sequence: %w", err)
	}
	if _, err := pool.Exec(ctx, `
INSERT INTO types (slug, parent_id, concrete, name, description)
SELECT $1, id, true, 'Authztest Collision', 'Test-only type whose types.id is not its type entity id.'
FROM types WHERE slug = 'entity'`, InstanceCollisionSlug); err != nil {
		return CollisionType{}, fmt.Errorf("register %s type: %w", InstanceCollisionSlug, err)
	}
	typ, err := q.GetTypeBySlug(ctx, InstanceCollisionSlug)
	if err != nil {
		return CollisionType{}, fmt.Errorf("resolve %s type: %w", InstanceCollisionSlug, err)
	}
	if !typ.EntityID.Valid || typ.EntityID.Int64 == typ.ID {
		return CollisionType{}, fmt.Errorf("%s type entity %+v must exist and differ from types.id %d", InstanceCollisionSlug, typ.EntityID, typ.ID)
	}
	corp, err := q.GetTypeBySlug(ctx, "organization")
	if err != nil {
		return CollisionType{}, fmt.Errorf("resolve organization type: %w", err)
	}
	var taken bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM entities WHERE id = $1)`, typ.ID).Scan(&taken); err != nil {
		return CollisionType{}, fmt.Errorf("check entity id %d: %w", typ.ID, err)
	}
	if taken {
		return CollisionType{}, fmt.Errorf("entities.id %d (== types.id of %q) is already taken", typ.ID, InstanceCollisionSlug)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO entities (id, fundamental_type_id) VALUES ($1, $2)`, typ.ID, corp.ID); err != nil {
		return CollisionType{}, fmt.Errorf("insert instance entity id %d: %w", typ.ID, err)
	}
	if _, err := pool.Exec(ctx,
		`SELECT setval(pg_get_serial_sequence('entities','id'), (SELECT max(id) FROM entities))`); err != nil {
		return CollisionType{}, fmt.Errorf("advance entities id sequence: %w", err)
	}
	return CollisionType{Slug: InstanceCollisionSlug, TypeID: typ.ID, TypeEntityID: typ.EntityID.Int64, InstanceID: typ.ID}, nil
}

// EntitySemantic is a test Authorizer that mirrors the production
// users-module Authorize contract: the target is an entities.id, and the
// effective actor is opctx.ProfileID. It models the four arms of the access
// functions:
//
//   - wildcard: a grant with target_id IS NULL and scope 'entity' held by the
//     actor chain on an operation id that satisfies the verb (the only arm
//     that applies to a nil target);
//   - entity grant: a scope 'entity' grant on the target, directly or through
//     the target-group closure, or its instance (type-entity) form: a grant
//     on the type entity of the target's exact fundamental type, unless the
//     target is itself a type entity (scope 'owned' grants are never
//     considered here: their target_id is an owner, not a granted entity);
//   - owned-scope: a scope 'owned' grant whose target_id equals the target's
//     owner_id and whose target_type_id is NULL, equals the target's type, or,
//     with include_subtypes, is an ancestor of it; never the owner's own row
//     (a self-owned user), matching the list function;
//   - own: the target's owner_id equals profile_own_subject(actor) and the
//     requested operation's satisfied-by closure contains an
//     ownership_confers operation (never "impersonate" or "manage").
//
// Because it treats every non-nil target as an entities.id, it admits an actor
// that holds a targeted grant over the entity whose id happens to equal a
// types.id passed as the target. That is the contract, not a defect in
// this stand-in; it is why call sites must never pass a type id.
//
// RowFilter, when set, models an implementation-level prelude gate: before any
// arm, a non-nil target is refused (ErrForbidden) unless the named predicate,
// called with the setup.RowFilterGenerator argument list (acting profile,
// target id, target owner_id, AuthContext.SessionID, AuthContext.CredentialID,
// opctx.IsSystemActor),
// returns true. NULL and a missing entities row refuse. This is the single-row
// counterpart of an access function generated through
// setup.NewRowFilterGenerator with the same predicate. A nil target (the
// wildcard-only check) is not gated, as there is no row to test.
type EntitySemantic struct {
	Pool *pgxpool.Pool
	// RowFilter is a "schema.function" name as accepted by
	// setup.NewRowFilterGenerator, or empty for no gate.
	RowFilter string
}

// rowFilterName guards the RowFilter name interpolated into SQL text; it is
// the same shape setup.NewRowFilterGenerator accepts.
var rowFilterName = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)

// rowPermitted evaluates the RowFilter predicate for target.
func (a *EntitySemantic) rowPermitted(ctx context.Context, actor, target int64) (bool, error) {
	if !rowFilterName.MatchString(a.RowFilter) {
		return false, fmt.Errorf("authztest: invalid RowFilter %q", a.RowFilter)
	}
	ac, _ := opctx.Auth(ctx)
	var ok bool
	if err := a.Pool.QueryRow(ctx, `SELECT COALESCE((
    SELECT `+a.RowFilter+`($1::bigint, e.id, e.owner_id, $3::bigint, $4::bigint, $5::boolean)
    FROM entities e WHERE e.id = $2::bigint), false)`,
		actor, target, ac.SessionID, ac.CredentialID, opctx.IsSystemActor(ctx)).Scan(&ok); err != nil {
		return false, fmt.Errorf("authztest: row filter: %w", err)
	}
	return ok, nil
}

// actorChainCTE walks UP the actor group hierarchy from $1.
const actorChainCTE = `WITH RECURSIVE ActorChain AS (
    SELECT $1::bigint AS aid
    UNION
    SELECT agm.group_id
    FROM authz_actor_group_members agm
    JOIN ActorChain ac ON agm.member_id = ac.aid
)`

// entityTargetChainCTE is the scope 'entity' grant closure: the targets the
// actor chain holds an entity-scope grant on for an operation id in $2,
// expanded through the target groups containing them. It continues
// actorChainCTE.
const entityTargetChainCTE = `,
    TargetChain AS (
        SELECT g.target_id AS tid
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY($2) AND g.scope = 'entity' AND g.target_id IS NOT NULL
        UNION
        SELECT atgm.member_id
        FROM authz_target_group_members atgm
        JOIN TargetChain tc ON atgm.group_id = tc.tid
    )`

// ownedTypeMatch is the owned-scope type predicate over grant alias g and a
// SQL types.id expression: the grant is unrestricted by type, names exactly
// that type, or (with include_subtypes) names an ancestor of it.
func ownedTypeMatch(typeExpr string) string {
	return `(g.target_type_id IS NULL
        OR g.target_type_id = ` + typeExpr + `
        OR (g.include_subtypes AND EXISTS (
            SELECT 1 FROM types tt
            WHERE tt.id = g.target_type_id AND type_is_or_descends_from(` + typeExpr + `, tt.slug))))`
}

// ownArmOps is the own-arm operation predicate over the satisfied-by closure
// in $2: some operation in it confers ownership. Combined with the
// operation-implication invariant this equals "the requested operation
// confers".
const ownArmOps = `EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY($2) AND o.ownership_confers)`

// Authorize implements authz.Authorizer.
func (a *EntitySemantic) Authorize(ctx context.Context, operation string, target *int64) error {
	actor, ok := opctx.ProfileID(ctx)
	if !ok {
		return apiresp.ErrUnauthenticated
	}
	ops := OperationIDs(operation)
	if len(ops) == 0 {
		return apiresp.ErrForbidden
	}

	// The prelude gate runs before every arm, the wildcard included, exactly
	// as the generated list function filters every arm's rows.
	if target != nil && a.RowFilter != "" {
		ok, err := a.rowPermitted(ctx, actor, *target)
		if err != nil {
			return err
		}
		if !ok {
			return apiresp.ErrForbidden
		}
	}

	wildcard, err := a.hasWildcard(ctx, actor, ops)
	if err != nil {
		return err
	}
	if wildcard {
		return nil
	}
	if target == nil {
		return apiresp.ErrForbidden
	}

	// Entity grant: the target itself is in the scope 'entity' closure, or its
	// instance (type-entity) form: the closure holds the type entity of the
	// target's exact fundamental type and the target is not itself a type
	// entity (a grant on the sentinel "type" entity must not cover every
	// type).
	var granted bool
	if err := a.Pool.QueryRow(ctx, actorChainCTE+entityTargetChainCTE+`
SELECT EXISTS (SELECT 1 FROM TargetChain WHERE tid = $3)
    OR EXISTS (
        SELECT 1
        FROM entities e
        JOIN types t ON t.id = e.fundamental_type_id
        JOIN TargetChain tc ON tc.tid = t.entity_id
        WHERE e.id = $3
          AND NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = e.id)
    )`,
		actor, ops, *target).Scan(&granted); err != nil {
		return fmt.Errorf("authztest: targeted grant check: %w", err)
	}
	if granted {
		return nil
	}

	var owned bool
	if err := a.Pool.QueryRow(ctx, actorChainCTE+`
SELECT EXISTS (
    SELECT 1
    FROM entities e
    JOIN grants g ON g.scope = 'owned' AND g.target_id = e.owner_id
    JOIN ActorChain ac ON g.actor_id = ac.aid
    WHERE e.id = $3 AND e.id <> e.owner_id AND g.operation_id = ANY($2)
      AND `+ownedTypeMatch("e.fundamental_type_id")+`
)`, actor, ops, *target).Scan(&owned); err != nil {
		return fmt.Errorf("authztest: owned-scope grant check: %w", err)
	}
	if owned {
		return nil
	}

	var owns bool
	if err := a.Pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 FROM entities e
    WHERE e.id = $3 AND e.owner_id = profile_own_subject($1::bigint)
      AND `+ownArmOps+`
)`, actor, ops, *target).Scan(&owns); err != nil {
		return fmt.Errorf("authztest: own arm check: %w", err)
	}
	if owns {
		return nil
	}
	return apiresp.ErrForbidden
}

// hasWildcard reports whether the actor chain holds a wildcard grant: scope
// 'entity' with a NULL target, on an operation id in ops.
func (a *EntitySemantic) hasWildcard(ctx context.Context, actor int64, ops []int32) (bool, error) {
	var ok bool
	if err := a.Pool.QueryRow(ctx, actorChainCTE+`
SELECT EXISTS (
    SELECT 1 FROM grants g
    JOIN ActorChain ac ON g.actor_id = ac.aid
    WHERE g.operation_id = ANY($2) AND g.scope = 'entity' AND g.target_id IS NULL
)`, actor, ops).Scan(&ok); err != nil {
		return false, fmt.Errorf("authztest: wildcard grant check: %w", err)
	}
	return ok, nil
}

// TypeAware is an EntitySemantic that also implements authz.TypeAuthorizer and
// authz.OwnerScopedTypeAuthorizer.
//
// AuthorizeType models the exact-type arm: allow when the actor chain holds a
// wildcard grant, or a scope 'entity' grant on the EXACT type's entity
// (types.entity_id for typeID), directly or through a target group containing
// it. typeID <= 0 is forbidden. It never consults ownership, never treats
// typeID as an entities.id or a grants.target_id, and does not walk to parent
// types (no inheritance).
//
// AuthorizeTypeIn models "may the actor <op> resources of type typeID owned by
// ownerID": the same wildcard and exact type-entity arms, an owned-scope grant
// with target_id = ownerID and a matching target_type_id (NULL, typeID, or with
// include_subtypes an ancestor of typeID), and the own arm (ownerID =
// profile_own_subject(actor) with a conferring operation). typeID <= 0 or
// ownerID <= 0 is forbidden.
//
// Both count their invocations so tests can prove the type-aware branch
// actually ran. Neither applies EntitySemantic.RowFilter: there is no row to
// pass to the predicate.
type TypeAware struct {
	*EntitySemantic
	calls       atomic.Int64
	typeInCalls atomic.Int64
}

var (
	_ authz.TypeAuthorizer            = (*TypeAware)(nil)
	_ authz.OwnerScopedTypeAuthorizer = (*TypeAware)(nil)
)

// NewTypeAware returns a TypeAware over pool.
func NewTypeAware(pool *pgxpool.Pool) *TypeAware {
	return &TypeAware{EntitySemantic: &EntitySemantic{Pool: pool}}
}

// AuthorizeType implements authz.TypeAuthorizer.
func (a *TypeAware) AuthorizeType(ctx context.Context, operation string, typeID int64) error {
	a.calls.Add(1)
	if typeID <= 0 {
		return apiresp.ErrForbidden
	}
	actor, ops, err := a.actorAndOps(ctx, operation)
	if err != nil {
		return err
	}
	ok, err := a.allowedByWildcardOrTypeEntity(ctx, actor, ops, typeID)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	return apiresp.ErrForbidden
}

// AuthorizeTypeIn implements authz.OwnerScopedTypeAuthorizer.
func (a *TypeAware) AuthorizeTypeIn(ctx context.Context, operation string, typeID, ownerID int64) error {
	a.typeInCalls.Add(1)
	if typeID <= 0 || ownerID <= 0 {
		return apiresp.ErrForbidden
	}
	actor, ops, err := a.actorAndOps(ctx, operation)
	if err != nil {
		return err
	}
	ok, err := a.allowedByWildcardOrTypeEntity(ctx, actor, ops, typeID)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}

	var owned bool
	if err := a.Pool.QueryRow(ctx, actorChainCTE+`
SELECT EXISTS (
    SELECT 1
    FROM grants g
    JOIN ActorChain ac ON g.actor_id = ac.aid
    WHERE g.scope = 'owned' AND g.target_id = $4 AND g.operation_id = ANY($2)
      AND `+ownedTypeMatch("$3::bigint")+`
)`, actor, ops, typeID, ownerID).Scan(&owned); err != nil {
		return fmt.Errorf("authztest: owned-scope type grant check: %w", err)
	}
	if owned {
		return nil
	}

	var owns bool
	if err := a.Pool.QueryRow(ctx, `
SELECT EXISTS (
    SELECT 1 WHERE $3::bigint = profile_own_subject($1::bigint) AND `+ownArmOps+`
)`,
		actor, ops, ownerID).Scan(&owns); err != nil {
		return fmt.Errorf("authztest: own arm type check: %w", err)
	}
	if owns {
		return nil
	}
	return apiresp.ErrForbidden
}

// actorAndOps resolves the effective actor from ctx and the satisfied-by
// operation ids for operation, failing closed on an unknown verb.
func (a *TypeAware) actorAndOps(ctx context.Context, operation string) (int64, []int32, error) {
	actor, ok := opctx.ProfileID(ctx)
	if !ok {
		return 0, nil, apiresp.ErrUnauthenticated
	}
	ops := OperationIDs(operation)
	if len(ops) == 0 {
		return 0, nil, apiresp.ErrForbidden
	}
	return actor, ops, nil
}

// allowedByWildcardOrTypeEntity reports whether the actor chain holds a
// wildcard grant, or an entity-scope grant on the exact type's entity
// (types.entity_id for typeID), directly or through a target group.
func (a *TypeAware) allowedByWildcardOrTypeEntity(ctx context.Context, actor int64, ops []int32, typeID int64) (bool, error) {
	wildcard, err := a.hasWildcard(ctx, actor, ops)
	if err != nil {
		return false, err
	}
	if wildcard {
		return true, nil
	}
	var granted bool
	if err := a.Pool.QueryRow(ctx, actorChainCTE+entityTargetChainCTE+`
SELECT EXISTS (
    SELECT 1 FROM types t JOIN TargetChain tc ON tc.tid = t.entity_id WHERE t.id = $3
)`, actor, ops, typeID).Scan(&granted); err != nil {
		return false, fmt.Errorf("authztest: type grant check: %w", err)
	}
	return granted, nil
}

// TypeCalls returns how many times AuthorizeType has been invoked.
func (a *TypeAware) TypeCalls() int64 { return a.calls.Load() }

// TypeInCalls returns how many times AuthorizeTypeIn has been invoked.
func (a *TypeAware) TypeInCalls() int64 { return a.typeInCalls.Load() }
