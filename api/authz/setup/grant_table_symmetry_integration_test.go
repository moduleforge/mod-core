//go:build integration

package setup_test

// grant_table_symmetry_integration_test.go proves that the generated
// accessible_<slug>_ids_for_actor list function agrees with the single-row
// checks mod-users' Authorizer runs:
//
//   - TestGrantVerification_TypeGrantListSingleRowSymmetry compares a type-grant
//     holder against a test-local reference query ported verbatim from
//     mod-users.
//   - TestListFunctionParity_EntitySemantic compares every arm (wildcard,
//     entity grant, target-group grant, type-entity grant, owned-scope exact and
//     subtype, own arm, and their negative cases) against
//     authztest.EntitySemantic.Authorize, over every (actor, operation, entity).
//   - TestListFunctionParity_AuthorizeTypeIn compares the creation side:
//     authz.AuthorizeTypeIn over authztest.TypeAware against whether a fresh
//     row of that type and owner would be listed.
//
// mod-core cannot import mod-users' production Authorizer (mod-users depends
// on mod-core), so the single-row side is a test-local reference query ported
// verbatim from mod-users, and the stand-in authorizers in internal/authztest.
// The production-side symmetry assertion against the real Authorizer lives in
// mod-users.

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/moduleforge/core-api/apiresp"
	"github.com/moduleforge/core-api/authz"
	"github.com/moduleforge/core-api/internal/authztest"
	"github.com/moduleforge/core-api/opctx"
)

// referenceGrantOrOwnSQL is the single-row grant-or-own query, ported verbatim
// from checkGrantOrOwn (grantOrOwnCheckSQL) in
// mod-users/api/internal/authz/authz.go on the mod-users plan branch
// plan/type-scoped-grants, at mod-users commit 6d228fd
// (git log -1 --format=%h -- api/internal/authz/authz.go). Only parameter
// binding is adapted: $1 actor id, $2 target id, $3 operation ids (here the
// same []int32{testOpID} the list helper uses). The actor chain and the target
// walk with the Q1 instance seed and its type-entity exclusion are unchanged.
// Two adaptations bring it to the identity model's single-row semantics (the
// four-arm Authorize contract the generated list functions implement): the
// grant arm considers only scope = 'entity' grants, and the ownership arm is
// the new own arm (owner_id = profile_own_subject(actor) and an operation in
// the closure confers ownership) instead of owner_id = actor. The owned-scope
// arm is not ported: no fixture here creates an owned-scope grant. If mod-users
// changes the original, this copy drifts silently.
const referenceGrantOrOwnSQL = `
WITH RECURSIVE
    ActorChain AS (
        SELECT $1::bigint AS aid
        UNION
        SELECT agm.group_id
        FROM authz_actor_group_members agm
        JOIN ActorChain ac ON agm.member_id = ac.aid
    ),
    TargetChain AS (
        SELECT $2::bigint AS tid
        UNION
        SELECT t.entity_id
        FROM entities e
        JOIN types t ON t.id = e.fundamental_type_id
        WHERE e.id = $2::bigint
          AND t.entity_id IS NOT NULL
          AND NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = $2::bigint)
        UNION
        SELECT atgm.group_id
        FROM authz_target_group_members atgm
        JOIN TargetChain tc ON atgm.member_id = tc.tid
    )
SELECT
    EXISTS (
        SELECT 1 FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        JOIN TargetChain tc ON g.target_id = tc.tid
        WHERE g.operation_id = ANY($3::int[])
          AND g.scope = 'entity'
    )
    OR EXISTS (
        SELECT 1 FROM entities e
        WHERE e.id = $2::bigint
          AND e.owner_id = profile_own_subject($1::bigint)
          AND EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY($3::int[]) AND o.ownership_confers)
    )`

// referenceAllows reports whether the ported single-row query allows actor on
// target for testOpID.
func referenceAllows(t *testing.T, ctx context.Context, actor, target int64) bool {
	t.Helper()
	var ok bool
	if err := pool.QueryRow(ctx, referenceGrantOrOwnSQL, actor, target, []int32{testOpID}).Scan(&ok); err != nil {
		t.Fatalf("referenceAllows(actor=%d, target=%d): %v", actor, target, err)
	}
	return ok
}

// inTypeSubtree reports whether the entity's fundamental type is slug or
// descends from it.
func inTypeSubtree(t *testing.T, ctx context.Context, entity int64, slug string) bool {
	t.Helper()
	var ok bool
	const q = `SELECT type_is_or_descends_from(e.fundamental_type_id, $2) FROM entities e WHERE e.id = $1`
	if err := pool.QueryRow(ctx, q, entity, slug).Scan(&ok); err != nil {
		t.Fatalf("inTypeSubtree(entity=%d, slug=%s): %v", entity, slug, err)
	}
	return ok
}

func TestGrantVerification_TypeGrantListSingleRowSymmetry(t *testing.T) {
	ctx := context.Background()
	orgType := typeEntityID(t, ctx, "organization")
	leType := typeEntityID(t, ctx, "legal_entity")
	npType := typeEntityID(t, ctx, "natural_person")
	sentinel := typeEntityID(t, ctx, "type")

	// grantFixture installs the grants for a fresh actor. It runs after the
	// first organization exists and before the second, so the candidate set
	// covers an instance created after the grant.
	fixtures := []struct {
		name  string
		grant func(t *testing.T, actor int64)
	}{
		{"direct grant on organization type entity", func(t *testing.T, actor int64) {
			grantDirect(t, ctx, actor, orgType)
		}},
		{"type-only target group held by an actor group", func(t *testing.T, actor int64) {
			actorGroup := seedGroupEntity(t, ctx, "authz_actor_group")
			if _, err := pool.Exec(ctx, `INSERT INTO authz_actor_group_members (group_id, member_id) VALUES ($1, $2)`, actorGroup, actor); err != nil {
				t.Fatalf("add actor to group: %v", err)
			}
			grantDirect(t, ctx, actorGroup, seedTargetGroupOf(t, ctx, orgType))
		}},
		{"grant on legal_entity type entity", func(t *testing.T, actor int64) {
			grantDirect(t, ctx, actor, leType)
		}},
		{"grant on sentinel type entity", func(t *testing.T, actor int64) {
			grantDirect(t, ctx, actor, sentinel)
		}},
		{"natural_person with no grants (control)", func(t *testing.T, actor int64) {}},
	}
	slugs := []string{"organization", "natural_person", "legal_entity", "type"}

	for _, fx := range fixtures {
		t.Run(fx.name, func(t *testing.T) {
			actor := seedNaturalPerson(t, ctx)
			otherNP := seedNaturalPerson(t, ctx)
			orgBefore := seedOrganization(t, ctx, "Sym Corp Before")
			fx.grant(t, actor)
			orgAfter := seedOrganization(t, ctx, "Sym Corp After")

			candidates := []struct {
				name string
				id   int64
			}{
				{"organization instance created before the grant", orgBefore},
				{"organization instance created after the grant", orgAfter},
				{"the actor's own natural_person row", actor},
				{"another natural_person instance", otherNP},
				{"organization type entity", orgType},
				{"legal_entity type entity", leType},
				{"natural_person type entity", npType},
				{"sentinel type entity", sentinel},
			}

			for _, slug := range slugs {
				listed := accessibleIDs(t, ctx, slug, actor)
				for _, c := range candidates {
					inList := containsID(listed, c.id)
					single := referenceAllows(t, ctx, actor, c.id)
					inSubtree := inTypeSubtree(t, ctx, c.id, slug)
					want := single && inSubtree
					if inList != want {
						t.Errorf("fixture %q, slug %q, candidate %q (entity %d): list function allowed=%v, single-row reference allowed=%v, in slug subtree=%v; %s",
							fx.name, slug, c.name, c.id, inList, single, inSubtree, sideDescription(inList, single && inSubtree))
					}
				}
			}
		})
	}
}

// sideDescription names which side allowed a candidate the other did not.
func sideDescription(listAllowed, singleAllowedInSubtree bool) string {
	switch {
	case listAllowed && !singleAllowedInSubtree:
		return "only the list arm allowed it"
	case !listAllowed && singleAllowedInSubtree:
		return "only the single-row reference allowed it"
	default:
		return fmt.Sprintf("sides agree (%v)", listAllowed)
	}
}

// ---------------------------------------------------------------------------
// Whole-model parity: list functions vs the stand-in single-row authorizers
// ---------------------------------------------------------------------------

// parityOps are the verbs compared. Each maps to its satisfied-by closure via
// authztest.OperationIDs, so wildcard-manage satisfies every verb,
// "impersonate" is never conferred by ownership and "manage" is
// non-conferring.
var parityOps = []string{"create", "read", "list", "update", "manage", "impersonate"}

// paritySlugs are the access functions installed by TestMain that the parity
// tests compare. They cover a leaf type, a sibling leaf, their abstract parent,
// an unrelated type and the sentinel type of the type entities.
var paritySlugs = []string{"natural_person", "organization", "legal_entity", "service_account", "user", "type"}

type parityActor struct {
	name string
	id   int64
	// expectNone marks a negative case: it must be allowed nothing, so a
	// vacuous "both sides empty" cannot hide a missing arm.
	expectNone bool
	// createsSomething marks an actor whose arm covers rows created later, so
	// AuthorizeTypeIn must allow at least one case.
	createsSomething bool
}

type parityEntity struct {
	name string
	id   int64
}

// parityFixture is a world with one actor per arm and a candidate entity set
// covering the arms' positive and negative cases.
type parityFixture struct {
	actors   []parityActor
	entities []parityEntity
	// owners are the owner ids the creation parity varies, by name.
	owners map[string]int64
	// probes are rows created AFTER every grant, keyed by "<slug>/<owner>":
	// no entity-specific grant or target group names them, so they model the
	// row a creation would produce.
	probes map[string]int64
}

func buildParityFixture(t *testing.T, ctx context.Context) parityFixture {
	t.Helper()
	fx := parityFixture{owners: map[string]int64{}, probes: map[string]int64{}}
	addEntity := func(name string, id int64) int64 {
		fx.entities = append(fx.entities, parityEntity{name, id})
		return id
	}

	orgA := addEntity("orgA (party, ownerless)", seedOrganization(t, ctx, "Parity Org A"))
	orgB := addEntity("orgB (party, ownerless)", seedOrganization(t, ctx, "Parity Org B"))
	userU, profileU, err := authztest.SeedUser(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	userV, profileV := seedUser(t, ctx)
	addEntity("user U (entity outside every slug)", userU)
	addEntity("profile of U", profileU)

	npA := addEntity("np owned by orgA", seedNaturalPersonOwnedBy(t, ctx, orgA))
	npB := addEntity("np owned by orgB", seedNaturalPersonOwnedBy(t, ctx, orgB))
	addEntity("np owned by U", seedNaturalPersonOwnedBy(t, ctx, userU))
	addEntity("np owned by V", seedNaturalPersonOwnedBy(t, ctx, userV))
	addEntity("np self-owned", seedNaturalPerson(t, ctx))
	orgOwnedA := addEntity("organization owned by orgA", seedOrganizationOwnedBy(t, ctx, "Parity Owned A", orgA))
	orgOwnedB := addEntity("organization owned by orgB", seedOrganizationOwnedBy(t, ctx, "Parity Owned B", orgB))
	addEntity("organization owned by U", seedOrganizationOwnedBy(t, ctx, "Parity Owned U", userU))
	addEntity("organization owned by V", seedOrganizationOwnedBy(t, ctx, "Parity Owned V", userV))
	addEntity("service account owned by orgA", seedServiceAccount(t, ctx, "parity-sa-a", orgA))
	addEntity("service account owned by U", seedServiceAccount(t, ctx, "parity-sa-u", userU))
	addEntity("actor group owned by orgA", seedGroupEntityOwnedBy(t, ctx, "authz_actor_group", orgA))

	orgTE := addEntity("organization type entity", typeEntityID(t, ctx, "organization"))
	npTE := addEntity("natural_person type entity", typeEntityID(t, ctx, "natural_person"))
	leTE := addEntity("legal_entity type entity", typeEntityID(t, ctx, "legal_entity"))
	sentinel := addEntity("sentinel type entity", typeEntityID(t, ctx, "type"))

	npType := typeIDOf(t, ctx, "natural_person")
	leType := typeIDOf(t, ctx, "legal_entity")

	actor := func(name string, id int64) int64 {
		fx.actors = append(fx.actors, parityActor{name: name, id: id})
		return id
	}
	none := func(name string, id int64) int64 {
		fx.actors = append(fx.actors, parityActor{name: name, id: id, expectNone: true})
		return id
	}
	grant := func(holder int64, op int32, target *int64) {
		t.Helper()
		if err := authztest.Grant(ctx, pool, holder, op, target); err != nil {
			t.Fatal(err)
		}
	}
	// groupHolder returns a fresh actor group with member in it.
	groupHolder := func(member int64) int64 {
		t.Helper()
		g := seedGroupEntity(t, ctx, "authz_actor_group")
		if err := authztest.AddActorGroupMember(ctx, pool, g, member); err != nil {
			t.Fatal(err)
		}
		return g
	}

	// Wildcard arm.
	grant(actor("wildcard on manage", newHolder(t, ctx)), authztest.OpManage, nil)
	grant(actor("wildcard on read only", newHolder(t, ctx)), authztest.OpRead, nil)

	// Entity grant arm: direct, and through nested target groups held by an
	// actor group.
	e := actor("entity grants (read on np A, manage on org B's org)", newHolder(t, ctx))
	grant(e, authztest.OpRead, &npA)
	grant(e, authztest.OpManage, &orgOwnedB)
	tg := actor("target-group grant held by an actor group", newHolder(t, ctx))
	inner := seedTargetGroupOf(t, ctx, orgOwnedA)
	outer := seedTargetGroupOf(t, ctx, npB, inner)
	grant(groupHolder(tg), authztest.OpRead, &outer)

	// Type-entity (instance) arm: direct, through a type-only target group,
	// parent type (exact-type only), and the sentinel.
	grant(actor("type-entity grant on organization", newHolder(t, ctx)), authztest.OpRead, &orgTE)
	te := actor("type-entity grants through a target group (np, legal_entity)", newHolder(t, ctx))
	grant(groupHolder(te), authztest.OpManage, ptr(seedTargetGroupOf(t, ctx, npTE, leTE)))
	grant(actor("type-entity grant on the sentinel", newHolder(t, ctx)), authztest.OpManage, &sentinel)

	// Owned-scope arm: exact, subtype, untyped, held by an actor group, owner
	// is a user, wrong operation, and the negative cases.
	oe := actor("owned-scope exact np on orgA", newHolder(t, ctx))
	grantOwnedTo(t, ctx, oe, authztest.OpRead, orgA, &npType, false)
	os := actor("owned-scope legal_entity+subtypes on orgA", newHolder(t, ctx))
	grantOwnedTo(t, ctx, os, authztest.OpRead, orgA, &leType, true)
	// No row has the abstract legal_entity as its fundamental type, so an exact
	// match on it lists (and allows) nothing.
	ol := none("owned-scope legal_entity exact on orgA", newHolder(t, ctx))
	grantOwnedTo(t, ctx, ol, authztest.OpRead, orgA, &leType, false)
	on := actor("owned-scope untyped on orgA (list)", newHolder(t, ctx))
	grantOwnedTo(t, ctx, on, authztest.OpList, orgA, nil, false)
	og := actor("owned-scope untyped on orgB held by an actor group", newHolder(t, ctx))
	grantOwnedTo(t, ctx, groupHolder(og), authztest.OpManage, orgB, nil, false)
	ou := actor("owned-scope untyped on user U", newHolder(t, ctx))
	grantOwnedTo(t, ctx, ou, authztest.OpRead, userU, nil, false)
	// A user owns itself; an owned-scope grant on U never reaches U's own row,
	// so a grant typed to the user type lists and allows nothing.
	userType := typeIDOf(t, ctx, "user")
	osu := none("owned-scope typed user on U (self row excluded)", newHolder(t, ctx))
	grantOwnedTo(t, ctx, osu, authztest.OpRead, userU, &userType, false)
	osus := none("owned-scope typed user+subtypes on U (self row excluded)", newHolder(t, ctx))
	grantOwnedTo(t, ctx, osus, authztest.OpRead, userU, &userType, true)
	oi := actor("owned-scope impersonate on orgA", newHolder(t, ctx))
	grantOwnedTo(t, ctx, oi, authztest.OpImpersonate, orgA, nil, false)
	ot := none("owned-scope on a type entity as owner", newHolder(t, ctx))
	grantOwnedTo(t, ctx, ot, authztest.OpManage, orgTE, nil, false)
	otg := none("owned-scope on a target group as owner", newHolder(t, ctx))
	grantOwnedTo(t, ctx, otg, authztest.OpManage, seedTargetGroupOf(t, ctx, orgA), nil, false)

	// Own arm.
	actor("own arm: U's personal profile", profileU)
	actor("own arm: V's personal profile", profileV)
	party, err := authztest.SeedPartyProfile(ctx, pool, userU, orgA)
	if err != nil {
		t.Fatal(err)
	}
	none("own arm: party profile of U in orgA", party)
	_, saProfile, err := authztest.SeedServiceAccount(ctx, pool, "parity-actor-sa", userU)
	if err != nil {
		t.Fatal(err)
	}
	none("own arm: service account profile", saProfile)
	sysProfile, err := authztest.SeedSystemActor(ctx, pool, "parity_actor", "Parity Actor")
	if err != nil {
		t.Fatal(err)
	}
	none("own arm: system actor profile", sysProfile)
	none("control: user with no grants and no rows", newHolder(t, ctx))

	for i := range fx.actors {
		switch fx.actors[i].name {
		case "wildcard on manage", "wildcard on read only", "type-entity grant on organization",
			"type-entity grants through a target group (np, legal_entity)",
			"owned-scope exact np on orgA", "owned-scope legal_entity+subtypes on orgA",
			"owned-scope untyped on orgA (list)", "owned-scope untyped on orgB held by an actor group",
			"owned-scope untyped on user U", "owned-scope impersonate on orgA",
			"own arm: U's personal profile", "own arm: V's personal profile":
			fx.actors[i].createsSomething = true
		}
	}

	// Probes, created after every grant above.
	fx.owners = map[string]int64{"orgA": orgA, "orgB": orgB, "U": userU, "V": userV}
	for name, owner := range fx.owners {
		fx.probes["natural_person/"+name] = seedNaturalPersonOwnedBy(t, ctx, owner)
		fx.probes["organization/"+name] = seedOrganizationOwnedBy(t, ctx, "Parity Probe "+name, owner)
	}
	for key, id := range fx.probes {
		fx.entities = append(fx.entities, parityEntity{"probe " + key, id})
	}
	return fx
}

func parityCtx(actor int64) context.Context {
	return opctx.WithAuthContext(context.Background(), opctx.AuthContext{PrincipalID: actor, ProfileID: actor})
}

// allowedOrFatal maps an authorizer result to allowed/denied, failing the test
// on any error other than ErrForbidden.
func allowedOrFatal(t *testing.T, err error) bool {
	t.Helper()
	switch {
	case err == nil:
		return true
	case errors.Is(err, apiresp.ErrForbidden):
		return false
	default:
		t.Fatalf("unexpected authorizer error: %v", err)
		return false
	}
}

// TestListFunctionParity_EntitySemantic: for every actor, operation and
// candidate entity, the entity is in the generated access function's result iff
// EntitySemantic.Authorize (through TypeAware) allows it and the entity is in
// the function's type subtree.
func TestListFunctionParity_EntitySemantic(t *testing.T) {
	ctx := context.Background()
	fx := buildParityFixture(t, ctx)
	az := authztest.NewTypeAware(pool)

	subtree := map[string]map[int64]bool{}
	for _, slug := range paritySlugs {
		subtree[slug] = map[int64]bool{}
		for _, e := range fx.entities {
			subtree[slug][e.id] = inTypeSubtree(t, ctx, e.id, slug)
		}
	}

	for _, a := range fx.actors {
		t.Run(a.name, func(t *testing.T) {
			allowedCount := 0
			for _, op := range parityOps {
				ops := authztest.OperationIDs(op)
				lists := map[string][]int64{}
				for _, slug := range paritySlugs {
					lists[slug] = accessibleIDsFor(t, ctx, slug, a.id, ops)
				}
				for _, e := range fx.entities {
					single := allowedOrFatal(t, az.Authorize(parityCtx(a.id), op, ptr(e.id)))
					for _, slug := range paritySlugs {
						inList := containsID(lists[slug], e.id)
						want := single && subtree[slug][e.id]
						if inList != want {
							t.Errorf("op %q, slug %q, entity %q (%d): list function allowed=%v, Authorize allowed=%v, in subtree=%v; %s",
								op, slug, e.name, e.id, inList, single, subtree[slug][e.id], sideDescription(inList, want))
						}
					}
					if single {
						allowedCount++
					}
				}
			}
			if a.expectNone && allowedCount != 0 {
				t.Errorf("negative case was allowed %d (operation, entity) pairs", allowedCount)
			}
			if !a.expectNone && allowedCount == 0 {
				t.Errorf("positive case was allowed nothing: the fixture does not exercise its arm")
			}
		})
	}
}

// TestListFunctionParity_AuthorizeTypeIn: for every actor, operation, concrete
// type and owner, authz.AuthorizeTypeIn over TypeAware allows exactly when a
// row of that type and owner, created after every grant, is in the type's
// generated access function (wildcard, type-entity grant, owned-scope grant or
// own arm; entity-specific grants name existing rows and cover no new one).
func TestListFunctionParity_AuthorizeTypeIn(t *testing.T) {
	ctx := context.Background()
	fx := buildParityFixture(t, ctx)
	az := authztest.NewTypeAware(pool)
	typeSlugs := []string{"natural_person", "organization"}

	for _, a := range fx.actors {
		t.Run(a.name, func(t *testing.T) {
			allowedCount := 0
			for _, op := range parityOps {
				ops := authztest.OperationIDs(op)
				for _, slug := range typeSlugs {
					listed := accessibleIDsFor(t, ctx, slug, a.id, ops)
					typeID := typeIDOf(t, ctx, slug)
					for ownerName, owner := range fx.owners {
						probe := fx.probes[slug+"/"+ownerName]
						inList := containsID(listed, probe)
						before := az.TypeInCalls()
						creates := allowedOrFatal(t, authz.AuthorizeTypeIn(parityCtx(a.id), az, op, typeID, ptr(owner)))
						if az.TypeInCalls() != before+1 {
							t.Fatalf("AuthorizeTypeIn did not reach the owner-scoped capability")
						}
						if creates != inList {
							t.Errorf("op %q, type %q, owner %q (%d): AuthorizeTypeIn allowed=%v, a new row is listed=%v; %s",
								op, slug, ownerName, owner, creates, inList, sideDescription(inList, creates))
						}
						if creates {
							allowedCount++
						}
					}
				}
			}
			if a.createsSomething && allowedCount == 0 {
				t.Errorf("AuthorizeTypeIn allowed nothing for an actor whose arm should cover new rows")
			}
			if !a.createsSomething && a.expectNone && allowedCount != 0 {
				t.Errorf("negative case may create in %d (operation, type, owner) cases", allowedCount)
			}
		})
	}
}
