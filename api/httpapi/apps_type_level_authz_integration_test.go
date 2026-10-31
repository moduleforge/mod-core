//go:build integration

package httpapi_test

// apps_type_level_authz_integration_test.go reproduces, against a real
// Postgres database, the type-id-as-entity-target authorization bypass in
// AppsHandler.Create (POST /v1/apps), and pins the fix. See
// api/service/type_level_authz_integration_test.go for the full background:
// the handler passed the app types.id as the Authorize target, the production
// Authorizer reads every non-nil target as an entities.id, and the two id
// sequences collide, so an actor holding a targeted grant over the entity whose
// id equals the app type id could create apps.
//
// Type entities now occupy the low entity ids, so an owned entity can no longer
// be seeded at a type id (the id is taken and type entities are unowned with an
// immutable owner_id); the former ownership arm is gone, replaced by
// TestAppsTypeLevelAuthz_EntityAtTypeIDIsUnowned. Under the type-aware wiring a
// grant on the exact app type's entity is admitted, a grant on another type's
// entity is denied, and a grant on an instance entity whose id equals a
// test-only type's types.id is denied (the ilu6 regression in its new form).
//
// The authorizers are the entity-semantic and type-aware test authorizers in
// api/internal/authztest, which MODEL the production authorizer; they are not
// production code. TestMain (field_crypto_keys_integration_test.go) calls
// authztest.SetupSchema and seedTypeLevelFixture after the DB reset.
//
// Run recipe (throwaway Postgres container) is in the header of
// field_crypto_keys_integration_test.go.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/go-chi/chi/v5"
	"github.com/moduleforge/core-api/apiresp"
	"github.com/moduleforge/core-api/authz"
	"github.com/moduleforge/core-api/entity"
	"github.com/moduleforge/core-api/httpapi"
	"github.com/moduleforge/core-api/internal/authztest"
	"github.com/moduleforge/core-api/observer"
	"github.com/moduleforge/core-api/opctx"
	"github.com/moduleforge/core-api/types"
)

// typeLevelSlugs are the types whose ids this package's fixture collides with
// entity ids.
var typeLevelSlugs = []string{"app"}

// typeLevelFx is populated by seedTypeLevelFixture from TestMain.
var typeLevelFx authztest.Fixture

// seedTypeLevelFixture builds the id-collision fixture after the DB reset and
// the stand-in schema, before m.Run. It returns an error (TestMain exits 1)
// rather than skipping if the fixture cannot be built.
func seedTypeLevelFixture() error {
	fx, err := authztest.SeedCollisionFixture(context.Background(), pool, typeLevelSlugs...)
	if err != nil {
		return err
	}
	typeLevelFx = fx
	return nil
}

// grantActors seeds two non-wildcard actors keyed by arm, each granted create
// over every entity in targets: "targeted-grant" holds direct grants;
// "group-path" is a member of an actor group that holds a grant on a target
// group containing every target.
func grantActors(t *testing.T, targets []int64) map[string]int64 {
	t.Helper()
	ctx := context.Background()

	ugrant, err := authztest.SeedUserProfile(ctx, pool)
	if err != nil {
		t.Fatalf("seed Ugrant: %v", err)
	}
	ugroup, err := authztest.SeedUserProfile(ctx, pool)
	if err != nil {
		t.Fatalf("seed Ugroup: %v", err)
	}
	actorGroup, err := authztest.SeedEntity(ctx, pool, "authz_actor_group")
	if err != nil {
		t.Fatalf("seed actor group: %v", err)
	}
	targetGroup, err := authztest.SeedEntity(ctx, pool, "authz_target_group")
	if err != nil {
		t.Fatalf("seed target group: %v", err)
	}
	if err := authztest.AddActorGroupMember(ctx, pool, actorGroup, ugroup); err != nil {
		t.Fatal(err)
	}
	if err := authztest.Grant(ctx, pool, actorGroup, authztest.OpCreate, &targetGroup); err != nil {
		t.Fatal(err)
	}
	for _, target := range targets {
		if err := authztest.Grant(ctx, pool, ugrant, authztest.OpCreate, &target); err != nil {
			t.Fatal(err)
		}
		if err := authztest.AddTargetGroupMember(ctx, pool, targetGroup, target); err != nil {
			t.Fatal(err)
		}
	}
	return map[string]int64{
		"targeted-grant": ugrant,
		"group-path":     ugroup,
	}
}

// typeLevelActors returns the targeted-grant arms over the entity whose id
// equals the app type id.
func typeLevelActors(t *testing.T) map[string]int64 {
	t.Helper()
	id, ok := typeLevelFx.CollidingEntityIDs["app"]
	if !ok {
		t.Fatalf("no entity with id == types.id for app")
	}
	return grantActors(t, []int64{id})
}

func wildcardHolder(t *testing.T, opID int32) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := authztest.SeedUserProfile(ctx, pool)
	if err != nil {
		t.Fatalf("seed wildcard holder: %v", err)
	}
	if err := authztest.Grant(ctx, pool, id, opID, nil); err != nil {
		t.Fatal(err)
	}
	return id
}

// postAppAs drives POST /apps through the real AppsHandler wired with az over
// the real database, as actor, creating an app whose slug is marker.
func postAppAs(t *testing.T, az authz.Authorizer, actor int64, marker string) *httptest.ResponseRecorder {
	t.Helper()
	typeResolver, err := types.New(context.Background(), coreQ)
	if err != nil {
		t.Fatalf("types.New: %v", err)
	}
	h := httpapi.NewAppsHandler(pool, coreQ, az, observer.NewObserverGroup(), entity.NewResolver(), typeResolver)
	r := chi.NewRouter()
	httpapi.RegisterAppRoutes(r, h)

	body, _ := json.Marshal(map[string]string{"slug": marker, "name": "Type Level " + marker})
	req := httptest.NewRequest(http.MethodPost, "/apps", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(opctx.WithAuthContext(req.Context(), opctx.AuthContext{PrincipalID: actor, ProfileID: actor}))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func appRows(t *testing.T, slug string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM apps WHERE slug = $1`, slug).Scan(&n); err != nil {
		t.Fatalf("count apps: %v", err)
	}
	return n
}

func uniqueSlug(prefix string) string {
	return prefix + "-" + strings.ToLower(uuid.NewString()[:13])
}

func assertAppDenied(t *testing.T, az authz.Authorizer, actor int64) {
	t.Helper()
	slug := uniqueSlug("denied")
	rec := postAppAs(t, az, actor, slug)
	if rec.Code != http.StatusForbidden {
		t.Errorf("POST /apps as actor %d: status = %d; want 403 — body: %s", actor, rec.Code, rec.Body.String())
	}
	if n := appRows(t, slug); n != 0 {
		t.Errorf("%d app row(s) created for denied actor %d; want none", n, actor)
	}
}

func assertAppAllowed(t *testing.T, az authz.Authorizer, actor int64) {
	t.Helper()
	slug := uniqueSlug("allowed")
	rec := postAppAs(t, az, actor, slug)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /apps as wildcard holder %d: status = %d; want 201 — body: %s", actor, rec.Code, rec.Body.String())
	}
	if n := appRows(t, slug); n != 1 {
		t.Errorf("app rows created = %d; want 1", n)
	}
}

// Characterization: the entity-semantic authorizer ADMITS the app type id as
// an entity target, for both targeted-grant arms. That
// is its contract (target is an entities.id) and is exactly why call sites
// must never pass a type id. If this fails, the stand-in no longer models the
// production authorizer and the red/green evidence is void.
func TestAppsTypeLevelAuthz_EntitySemanticAuthorizerAdmitsTypeIDAsEntityTarget(t *testing.T) {
	actors := typeLevelActors(t)
	az := &authztest.EntitySemantic{Pool: pool}
	asEntityID := typeLevelFx.TypeIDs["app"]
	for arm, actor := range actors {
		ctx := opctx.WithAuthContext(context.Background(), opctx.AuthContext{PrincipalID: actor, ProfileID: actor})
		if err := az.Authorize(ctx, "create", &asEntityID); err != nil {
			t.Errorf("%s: Authorize(create, &%d) = %v; want nil (entity-semantic authorizer matches the type id against entity %d)",
				arm, asEntityID, err, asEntityID)
		}
	}
}

// Red before the fix, green after: with the plain entity-semantic authorizer
// every non-wildcard arm gets 403 and no app is created.
func TestAppsTypeLevelAuthz_EntitySemanticWiring_NonWildcardActorsDenied(t *testing.T) {
	actors := typeLevelActors(t)
	az := &authztest.EntitySemantic{Pool: pool}
	for arm, actor := range actors {
		t.Run(arm, func(t *testing.T) { assertAppDenied(t, az, actor) })
	}
}

// The entity at id == the app types.id is never owned: type entities are
// unowned and owner_id is immutable, so an ownership arm cannot exist for it.
// When that entity is a type entity, its fundamental type is the sentinel
// `type`.
func TestAppsTypeLevelAuthz_EntityAtTypeIDIsUnowned(t *testing.T) {
	id, ok := typeLevelFx.CollidingEntityIDs["app"]
	if !ok {
		t.Fatalf("no entity with id == types.id %d", typeLevelFx.TypeIDs["app"])
	}
	var ownerNull bool
	var fundamental string
	if err := pool.QueryRow(context.Background(), `
SELECT e.owner_id IS NULL, t.slug FROM entities e JOIN types t ON t.id = e.fundamental_type_id
WHERE e.id = $1`, id).Scan(&ownerNull, &fundamental); err != nil {
		t.Fatalf("read entity %d: %v", id, err)
	}
	if !ownerNull {
		t.Errorf("entity %d (== types.id) has an owner; want owner_id IS NULL", id)
	}
	if typeLevelFx.CollidingIsOwnTypeEntity["app"] && fundamental != "type" {
		t.Errorf("type entity %d has fundamental type %q; want %q", id, fundamental, "type")
	}
}

// With the type-aware authorizer, an actor granted create on the exact app
// type's entity (directly or via the group path) may create apps, through
// AuthorizeType (proved by the invocation counter).
func TestAppsTypeLevelAuthz_TypeAwareWiring_ExactTypeEntityGrantAllowed(t *testing.T) {
	actors := grantActors(t, []int64{typeLevelFx.TypeEntityIDs["app"]})
	for arm, actor := range actors {
		t.Run(arm, func(t *testing.T) {
			az := authztest.NewTypeAware(pool)
			assertAppAllowed(t, az, actor)
			if got := az.TypeCalls(); got != 1 {
				t.Errorf("AuthorizeType invoked %d time(s); want 1", got)
			}
		})
	}
}

// An actor granted create on a DIFFERENT type's entity (organization's) is denied.
func TestAppsTypeLevelAuthz_TypeAwareWiring_OtherTypeEntityGrantDenied(t *testing.T) {
	other, err := coreQ.GetTypeBySlug(context.Background(), "organization")
	if err != nil {
		t.Fatalf("resolve organization: %v", err)
	}
	actors := grantActors(t, []int64{other.EntityID.Int64})
	for arm, actor := range actors {
		t.Run(arm, func(t *testing.T) {
			az := authztest.NewTypeAware(pool)
			assertAppDenied(t, az, actor)
			if got := az.TypeCalls(); got != 1 {
				t.Errorf("AuthorizeType invoked %d time(s); want 1", got)
			}
		})
	}
}

// The ilu6 regression in its new form: an actor whose grant targets an
// INSTANCE entity whose entities.id equals a test-only type's types.id is
// denied by AuthorizeType, while the entity-semantic authorizer admits it as an
// entity target.
func TestAppsTypeLevelAuthz_TypeAwareWiring_InstanceAtTypeIDDenied(t *testing.T) {
	inst := typeLevelFx.Instance
	if inst.TypeEntityID == inst.TypeID {
		t.Fatalf("fixture invalid: type entity id == types.id (%d)", inst.TypeID)
	}
	actors := grantActors(t, []int64{inst.InstanceID})
	ta := authztest.NewTypeAware(pool)
	es := &authztest.EntitySemantic{Pool: pool}
	for arm, actor := range actors {
		t.Run(arm, func(t *testing.T) {
			ctx := opctx.WithAuthContext(context.Background(), opctx.AuthContext{PrincipalID: actor, ProfileID: actor})
			target := inst.TypeID
			if err := es.Authorize(ctx, "create", &target); err != nil {
				t.Errorf("Authorize(create, &%d) = %v; want nil (instance entity %d has that id)", target, err, inst.InstanceID)
			}
			before := ta.TypeCalls()
			if err := authz.AuthorizeType(ctx, ta, "create", inst.TypeID); !errors.Is(err, apiresp.ErrForbidden) {
				t.Errorf("AuthorizeType(create, %d) = %v; want ErrForbidden", inst.TypeID, err)
			}
			if got := ta.TypeCalls() - before; got != 1 {
				t.Errorf("AuthorizeType invoked %d time(s); want 1", got)
			}
		})
	}
}

// A wildcard `create` holder and a wildcard `manage`-style holder can create
// apps under both wirings.
func TestAppsTypeLevelAuthz_WildcardHoldersAllowed(t *testing.T) {
	holders := map[string]int64{
		"wildcard-create": wildcardHolder(t, authztest.OpCreate),
		"wildcard-manage": wildcardHolder(t, authztest.OpManage),
	}
	for hname, actor := range holders {
		t.Run("entity-semantic/"+hname, func(t *testing.T) {
			assertAppAllowed(t, &authztest.EntitySemantic{Pool: pool}, actor)
		})
		t.Run("type-aware/"+hname, func(t *testing.T) {
			az := authztest.NewTypeAware(pool)
			assertAppAllowed(t, az, actor)
			if got := az.TypeCalls(); got != 1 {
				t.Errorf("AuthorizeType invoked %d time(s); want 1", got)
			}
		})
	}
}

// ownedScopeAppActor seeds an actor (a party profile of a fresh user) holding an
// untyped owned-scope create grant over a party's content, and returns the
// actor and the party.
func ownedScopeAppActor(t *testing.T) (actor, party int64) {
	t.Helper()
	ctx := context.Background()
	party, err := authztest.SeedOrganization(ctx, pool, "Apps Owned Scope Party")
	if err != nil {
		t.Fatalf("seed party: %v", err)
	}
	user, _, err := authztest.SeedUser(ctx, pool)
	if err != nil {
		t.Fatalf("seed user: %v", err)
	}
	actor, err = authztest.SeedPartyProfile(ctx, pool, user, party)
	if err != nil {
		t.Fatalf("seed party profile: %v", err)
	}
	if err := authztest.GrantOwned(ctx, pool, actor, authztest.OpCreate, party, nil, false); err != nil {
		t.Fatal(err)
	}
	return actor, party
}

// typeOnlyAppAuthorizer answers Authorize and AuthorizeType but hides the
// owner-scoped capability, so authz.AuthorizeTypeIn falls back to AuthorizeType.
type typeOnlyAppAuthorizer struct{ inner *authztest.TypeAware }

func (a typeOnlyAppAuthorizer) Authorize(ctx context.Context, operation string, target *int64) error {
	return a.inner.Authorize(ctx, operation, target)
}

func (a typeOnlyAppAuthorizer) AuthorizeType(ctx context.Context, operation string, typeID int64) error {
	return a.inner.AuthorizeType(ctx, operation, typeID)
}

// POST /apps creates platform content (no owner), so it needs a type-level
// grant. An owned-scope grant on an owner is not one: AuthorizeType denies it
// and the request is a 403 with no row, while AuthorizeTypeIn with that owner is
// allowed for the same actor and type.
func TestAppsTypeLevelAuthz_OwnedScopeGrantDoesNotSatisfyAuthorizeType(t *testing.T) {
	ctx := context.Background()
	actor, party := ownedScopeAppActor(t)
	az := authztest.NewTypeAware(pool)
	appType := typeLevelFx.TypeIDs["app"]
	actx := opctx.WithAuthContext(ctx, opctx.AuthContext{PrincipalID: actor, ProfileID: actor})

	if err := authz.AuthorizeType(actx, az, "create", appType); !errors.Is(err, apiresp.ErrForbidden) {
		t.Errorf("AuthorizeType(create, app) = %v; want ErrForbidden", err)
	}
	if err := authz.AuthorizeTypeIn(actx, az, "create", appType, &party); err != nil {
		t.Errorf("AuthorizeTypeIn(create, app, owner %d) = %v; want nil", party, err)
	}
	if err := authz.AuthorizeTypeIn(actx, az, "create", appType, nil); !errors.Is(err, apiresp.ErrForbidden) {
		t.Errorf("AuthorizeTypeIn(create, app, nil owner) = %v; want ErrForbidden", err)
	}

	before := az.TypeCalls()
	assertAppDenied(t, az, actor)
	if got := az.TypeCalls() - before; got != 1 {
		t.Errorf("AuthorizeType invoked %d time(s) by POST /apps; want 1", got)
	}
}

// Without the owner-scoped capability the owned-scope holder is denied through
// the AuthorizeType fallback, and an authorizer with no type-level capability
// at all falls back to the nil-target Authorize, which only a wildcard
// satisfies: both fail closed. A holder of a grant on the exact app type entity
// is still admitted through the type-only fallback.
func TestAppsTypeLevelAuthz_OwnedScopeGrant_FailClosedWithoutCapability(t *testing.T) {
	ctx := context.Background()
	actor, party := ownedScopeAppActor(t)
	appType := typeLevelFx.TypeIDs["app"]
	actx := opctx.WithAuthContext(ctx, opctx.AuthContext{PrincipalID: actor, ProfileID: actor})

	typeOnly := typeOnlyAppAuthorizer{inner: authztest.NewTypeAware(pool)}
	var asAuthorizer authz.Authorizer = typeOnly
	if _, ok := asAuthorizer.(authz.OwnerScopedTypeAuthorizer); ok {
		t.Fatal("test setup: the wrapper must not implement OwnerScopedTypeAuthorizer")
	}
	if err := authz.AuthorizeTypeIn(actx, typeOnly, "create", appType, &party); !errors.Is(err, apiresp.ErrForbidden) {
		t.Errorf("type-only AuthorizeTypeIn = %v; want ErrForbidden (falls back to AuthorizeType)", err)
	}
	assertAppDenied(t, typeOnly, actor)

	entityOnly := &authztest.EntitySemantic{Pool: pool}
	if err := authz.AuthorizeTypeIn(actx, entityOnly, "create", appType, &party); !errors.Is(err, apiresp.ErrForbidden) {
		t.Errorf("entity-semantic AuthorizeTypeIn = %v; want ErrForbidden", err)
	}
	assertAppDenied(t, entityOnly, actor)

	typed := grantActors(t, []int64{typeLevelFx.TypeEntityIDs["app"]})
	for arm, holder := range typed {
		t.Run("exact type entity grant via fallback/"+arm, func(t *testing.T) {
			assertAppAllowed(t, typeOnly, holder)
		})
	}
}
