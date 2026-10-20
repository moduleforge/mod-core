//go:build integration

package principalit

// principal_integration_test.go proves, against a real Postgres database built
// from mod-core's own migrations, that:
//
//   - ServiceAccountService.Create writes the entity, principal, service
//     account and personal profile in one transaction and that transaction
//     commits, which means the deferred one-personal-profile check
//     (principals_machine_personal_profile) passed;
//   - the same deferred check rejects a service account committed without its
//     profile (so the success above is not vacuous);
//   - CreateServiceAccountInTx creates a service_account descendant type and
//     leaves the commit to the caller;
//   - a creator that is not held by a user is refused and nothing is written;
//   - natural persons are owned by the creator's ownership subject (never
//     themselves), and CreateInTx honours an explicit owner and creator;
//   - SystemActorProfileID resolves the seeded anonymous actor;
//   - POST /apps, GET /apps/{uuid} and PUT /apps/{uuid} round-trip invite_only
//     and create apps with a NULL owner.
//
// The suite resets and migrates its own database, core_principal_services_dev.
// Run recipe (throwaway Postgres container), from the repo root:
//
//	name="mod-core-integ-$(openssl rand -hex 4)"
//	docker run -d --rm --name "$name" -e POSTGRES_USER=users -e POSTGRES_PASSWORD=users \
//	  -e POSTGRES_DB=postgres -p 127.0.0.1::5432 postgres:16
//	port="$(docker port "$name" 5432/tcp | head -1 | sed 's/.*://')"
//	until docker exec "$name" pg_isready -U users >/dev/null 2>&1; do sleep 1; done
//	(cd api && CORE_DEV_PG_HOST=127.0.0.1 CORE_DEV_PG_PORT="$port" \
//	   go test -tags=integration -p 1 -count=1 ./internal/principalit/...)
//	docker rm -f "$name"
//
// CORE_DEV_PG_HOST is required (this suite never targets the shared container);
// goose must be on PATH. -p 1 matters: TestMain drops and recreates the database.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moduleforge/core-api/entity"
	"github.com/moduleforge/core-api/httpapi"
	"github.com/moduleforge/core-api/internal/fieldcrypto"
	"github.com/moduleforge/core-api/observer"
	"github.com/moduleforge/core-api/opctx"
	"github.com/moduleforge/core-api/service"
	"github.com/moduleforge/core-api/types"
	coredb "github.com/moduleforge/core-model/db"
)

const (
	dbName     = "core_principal_services_dev"
	pgUser     = "users"
	pgPassword = "users"
)

var (
	pool  *pgxpool.Pool
	coreQ *coredb.Queries
)

func TestMain(m *testing.M) {
	host := os.Getenv("CORE_DEV_PG_HOST")
	if host == "" {
		fmt.Fprintln(os.Stderr, "integration: CORE_DEV_PG_HOST is not set; skipping principal services integration tests")
		os.Exit(0)
	}
	port := os.Getenv("CORE_DEV_PG_PORT")
	if port == "" {
		port = "5432"
	}
	if _, err := exec.LookPath("goose"); err != nil {
		fmt.Fprintf(os.Stderr, "integration: goose not in PATH: %v\n", err)
		os.Exit(1)
	}
	if err := resetDB(host, port); err != nil {
		fmt.Fprintf(os.Stderr, "integration: reset database: %v\n", err)
		os.Exit(1)
	}
	p, err := pgxpool.New(context.Background(), dsn(host, port, dbName))
	if err != nil {
		fmt.Fprintf(os.Stderr, "integration: open pool: %v\n", err)
		os.Exit(1)
	}
	pool = p
	coreQ = coredb.New(pool)
	code := m.Run()
	pool.Close()
	os.Exit(code)
}

func dsn(host, port, db string) string {
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable", pgUser, pgPassword, host, port, db)
}

// resetDB drops, recreates and migrates the suite's database.
func resetDB(host, port string) error {
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn(host, port, "postgres"))
	if err != nil {
		return fmt.Errorf("connect admin: %w", err)
	}
	defer conn.Close(ctx) //nolint:errcheck // best-effort close
	for _, stmt := range []string{"DROP DATABASE IF EXISTS " + dbName, "CREATE DATABASE " + dbName} {
		if _, err := conn.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("%s: %w", stmt, err)
		}
	}
	_, thisFile, _, _ := runtime.Caller(0)
	migrations := filepath.Join(filepath.Dir(thisFile), "..", "..", "..", "model", "migrations")
	cmd := exec.Command("goose", "-dir", migrations, "postgres", dsn(host, port, dbName), "up") //nolint:gosec // fixed args
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("goose up: %w\n%s", err, out)
	}
	return nil
}

// --- fixtures ---

// allowAll authorizes everything and records the owner-scoped checks.
type allowAll struct{ typeIn []int64 }

func (*allowAll) Authorize(context.Context, string, *int64) error { return nil }
func (a *allowAll) AuthorizeTypeIn(_ context.Context, _ string, _ int64, ownerID int64) error {
	a.typeIn = append(a.typeIn, ownerID)
	return nil
}

func typeID(t *testing.T, slug string) int64 {
	t.Helper()
	ty, err := coreQ.GetTypeBySlug(context.Background(), slug)
	if err != nil {
		t.Fatalf("type %q: %v", slug, err)
	}
	return ty.ID
}

// actor is a user and its personal profile.
type actor struct {
	userID, profileID int64
	userUUID          uuid.UUID
}

// seedUser creates a user entity (self-owned by the owner-default trigger), its
// principal, and its personal profile, then returns the actor.
func seedUser(t *testing.T) actor {
	t.Helper()
	ctx := context.Background()
	u, err := coreQ.CreateEntity(ctx, coredb.CreateEntityParams{FundamentalTypeID: typeID(t, "user")})
	if err != nil {
		t.Fatalf("create user entity: %v", err)
	}
	if !u.OwnerID.Valid || u.OwnerID.Int64 != u.ID {
		t.Fatalf("user owner = %+v; want self-owned", u.OwnerID)
	}
	if _, err := coreQ.CreatePrincipal(ctx, u.ID); err != nil {
		t.Fatalf("create user principal: %v", err)
	}
	pe, err := coreQ.CreateEntity(ctx, coredb.CreateEntityParams{
		FundamentalTypeID: typeID(t, "profile"),
		OwnerID:           pgtype.Int8{Int64: u.ID, Valid: true},
	})
	if err != nil {
		t.Fatalf("create profile entity: %v", err)
	}
	now := time.Now()
	if _, err := coreQ.CreateProfile(ctx, coredb.CreateProfileParams{
		EntityID: pe.ID, HolderID: u.ID, Status: "active", Source: "manual", StartedAt: &now,
	}); err != nil {
		t.Fatalf("create personal profile: %v", err)
	}
	return actor{userID: u.ID, profileID: pe.ID, userUUID: u.Uuid}
}

func (a actor) ctx() context.Context {
	return opctx.WithAuthContext(context.Background(), opctx.AuthContext{PrincipalID: a.userID, ProfileID: a.profileID})
}

func newServices(t *testing.T, az *allowAll) *service.Services {
	t.Helper()
	ctx := context.Background()
	typeResolver, err := types.New(ctx, coreQ)
	if err != nil {
		t.Fatalf("types.New: %v", err)
	}
	key := bytes.Repeat([]byte{3}, 32)
	cipher, err := fieldcrypto.NewFromKey(key)
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	return service.New(coreQ, pool, az, observer.NewObserverGroup(), cipher, entity.NewResolver(), typeResolver)
}

func entityRow(t *testing.T, id int64) (typeSlug string, owner, createdBy pgtype.Int8) {
	t.Helper()
	row, err := coreQ.GetEntityByID(context.Background(), id)
	if err != nil {
		t.Fatalf("entity %d: %v", id, err)
	}
	return row.FundamentalTypeSlug, row.OwnerID, row.CreatedByProfileID
}

func count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

func entityIDByUUID(t *testing.T, u uuid.UUID) int64 {
	t.Helper()
	e, err := coreQ.GetEntityByUUID(context.Background(), u)
	if err != nil {
		t.Fatalf("entity %s: %v", u, err)
	}
	return e.ID
}

// --- service accounts ---

func TestServiceAccountCreate_EndToEnd(t *testing.T) {
	creator := seedUser(t)
	az := &allowAll{}
	svcs := newServices(t, az)

	res, err := svcs.ServiceAccount.Create(creator.ctx(), svcs.Querier(), service.CreateServiceAccountInput{Label: "ci-bot"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// The commit succeeded, so the deferred one-personal-profile check passed.
	saID := entityIDByUUID(t, res.UUID)
	slug, owner, createdBy := entityRow(t, saID)
	if slug != "service_account" || owner.Int64 != creator.userID || createdBy.Int64 != creator.profileID {
		t.Errorf("account entity = %s owner=%+v created_by=%+v; want service_account owned by user %d created by profile %d",
			slug, owner, createdBy, creator.userID, creator.profileID)
	}
	if n := count(t, `SELECT count(*) FROM principals WHERE entity_id = $1`, saID); n != 1 {
		t.Errorf("principals rows = %d; want 1", n)
	}
	var label string
	var appID pgtype.Int8
	if err := pool.QueryRow(context.Background(), `SELECT label, app_id FROM service_accounts WHERE entity_id = $1`, saID).Scan(&label, &appID); err != nil {
		t.Fatalf("service_accounts row: %v", err)
	}
	if label != "ci-bot" || appID.Valid {
		t.Errorf("service account = %q app=%+v; want ci-bot with NULL app", label, appID)
	}

	// Exactly one profile, the personal one, active, held by the account and
	// owned by its ownership subject (the account's owner).
	if n := count(t, `SELECT count(*) FROM profiles WHERE holder_id = $1`, saID); n != 1 {
		t.Fatalf("profiles held by the account = %d; want 1", n)
	}
	profileID := entityIDByUUID(t, res.ProfileUUID)
	prof, err := coreQ.GetProfileByEntityID(context.Background(), profileID)
	if err != nil {
		t.Fatalf("profile row: %v", err)
	}
	if prof.HolderID != saID || prof.PartyID.Valid || prof.Status != "active" || prof.StartedAt == nil {
		t.Errorf("profile = %+v; want personal, active, started, held by %d", prof, saID)
	}
	pslug, powner, pcreatedBy := entityRow(t, profileID)
	if pslug != "profile" || powner.Int64 != creator.userID || pcreatedBy.Int64 != creator.profileID {
		t.Errorf("profile entity = %s owner=%+v created_by=%+v; want profile owned by user %d created by profile %d",
			pslug, powner, pcreatedBy, creator.userID, creator.profileID)
	}
	subject, err := coreQ.GetProfileOwnershipSubject(context.Background(), profileID)
	if err != nil || !subject.Valid || subject.Int64 != creator.userID {
		t.Errorf("profile_ownership_subject(profile) = %+v, %v; want the account's owner %d", subject, err, creator.userID)
	}

	if len(az.typeIn) != 1 || az.typeIn[0] != creator.userID {
		t.Errorf("AuthorizeTypeIn owners = %v; want [%d]", az.typeIn, creator.userID)
	}
}

func TestServiceAccountCreate_AppAndExplicitOwner(t *testing.T) {
	creator := seedUser(t)
	svcs := newServices(t, &allowAll{})

	// An app, created the way the apps handler does.
	appEnt, err := coreQ.CreateEntity(context.Background(), coredb.CreateEntityParams{FundamentalTypeID: typeID(t, "app")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := coreQ.InsertApp(context.Background(), coredb.InsertAppParams{ID: appEnt.ID, Slug: "billing-" + uuid.NewString(), Name: "Billing"}); err != nil {
		t.Fatal(err)
	}

	// An organization as the explicit owner.
	orgEnt, err := coreQ.CreateEntity(context.Background(), coredb.CreateEntityParams{FundamentalTypeID: typeID(t, "organization")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := coreQ.CreateLegalEntity(context.Background(), orgEnt.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := coreQ.CreateOrganization(context.Background(), coredb.CreateOrganizationParams{EntityID: orgEnt.ID, LegalName: "Acme", LegalForm: "corporation"}); err != nil {
		t.Fatal(err)
	}

	res, err := svcs.ServiceAccount.Create(creator.ctx(), svcs.Querier(), service.CreateServiceAccountInput{
		Label: "bound", AppUUID: &appEnt.Uuid, OwnerUUID: &orgEnt.Uuid,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if !res.ServiceAccount.AppID.Valid || res.ServiceAccount.AppID.Int64 != appEnt.ID {
		t.Errorf("app_id = %+v; want %d", res.ServiceAccount.AppID, appEnt.ID)
	}
	_, owner, _ := entityRow(t, entityIDByUUID(t, res.UUID))
	if owner.Int64 != orgEnt.ID {
		t.Errorf("account owner = %+v; want the organization %d", owner, orgEnt.ID)
	}
	_, powner, _ := entityRow(t, entityIDByUUID(t, res.ProfileUUID))
	if powner.Int64 != orgEnt.ID {
		t.Errorf("profile owner = %+v; want the account's owner %d", powner, orgEnt.ID)
	}

	// An owner outside the owner domain (an app) is rejected by the database
	// and surfaces as invalid input, with nothing committed.
	before := count(t, `SELECT count(*) FROM service_accounts`)
	_, err = svcs.ServiceAccount.Create(creator.ctx(), svcs.Querier(), service.CreateServiceAccountInput{Label: "bad-owner", OwnerUUID: &appEnt.Uuid})
	if !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("app as owner: err = %v; want ErrInvalidInput", err)
	}
	if after := count(t, `SELECT count(*) FROM service_accounts`); after != before {
		t.Errorf("service_accounts rows %d -> %d after a rejected create", before, after)
	}
}

func TestServiceAccountCreate_NonUserCreatorForbidden(t *testing.T) {
	creator := seedUser(t)
	svcs := newServices(t, &allowAll{})
	res, err := svcs.ServiceAccount.Create(creator.ctx(), svcs.Querier(), service.CreateServiceAccountInput{Label: "first"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Act as the new service account's own personal profile: held by a service
	// account, not a user.
	saActor := opctx.WithAuthContext(context.Background(), opctx.AuthContext{
		PrincipalID: entityIDByUUID(t, res.UUID), ProfileID: entityIDByUUID(t, res.ProfileUUID),
	})
	before := count(t, `SELECT count(*) FROM entities`)
	_, err = svcs.ServiceAccount.Create(saActor, svcs.Querier(), service.CreateServiceAccountInput{Label: "second"})
	if !errors.Is(err, service.ErrForbidden) {
		t.Errorf("service-account creator: err = %v; want ErrForbidden", err)
	}
	if after := count(t, `SELECT count(*) FROM entities`); after != before {
		t.Errorf("entities %d -> %d after a forbidden create", before, after)
	}

	// The anonymous system actor's profile is not held by a user either.
	anon, err := service.SystemActorProfileID(context.Background(), coreQ, "anonymous")
	if err != nil {
		t.Fatalf("SystemActorProfileID: %v", err)
	}
	anonCtx := opctx.WithSystemActor(context.Background(), 0, anon)
	if _, err := svcs.ServiceAccount.Create(anonCtx, svcs.Querier(), service.CreateServiceAccountInput{Label: "third"}); !errors.Is(err, service.ErrForbidden) {
		t.Errorf("system-actor creator: err = %v; want ErrForbidden", err)
	}
}

func TestDeferredPersonalProfileCheckRejectsAccountWithoutProfile(t *testing.T) {
	creator := seedUser(t)
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op once committed
	q := coredb.New(tx)
	ent, err := q.CreateEntity(ctx, coredb.CreateEntityParams{
		FundamentalTypeID:  typeID(t, "service_account"),
		OwnerID:            pgtype.Int8{Int64: creator.userID, Valid: true},
		CreatedByProfileID: pgtype.Int8{Int64: creator.profileID, Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreatePrincipal(ctx, ent.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := q.CreateServiceAccount(ctx, coredb.CreateServiceAccountParams{EntityID: ent.ID, Label: "orphan"}); err != nil {
		t.Fatal(err)
	}
	err = tx.Commit(ctx)
	if err == nil || !types.IsProfileInvariantError(err) {
		t.Errorf("commit without a personal profile: err = %v; want the profile invariant (MF004)", err)
	}
}

func TestCreateServiceAccountInTx_DescendantType(t *testing.T) {
	creator := seedUser(t)
	slug := "app_service_identity_" + uuid.NewString()[:8]
	if _, err := pool.Exec(context.Background(), `
INSERT INTO types (slug, parent_id, concrete, name)
SELECT $1, id, true, $1 FROM types WHERE slug = 'service_account'`, slug); err != nil {
		t.Fatalf("register descendant type: %v", err)
	}
	svcs := newServices(t, &allowAll{})
	ctx := creator.ctx()

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op once committed
	res, err := svcs.ServiceAccount.CreateServiceAccountInTx(ctx, tx, slug, service.CreateServiceAccountInput{Label: "mfm"})
	if err != nil {
		t.Fatalf("CreateServiceAccountInTx: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit (deferred personal-profile check): %v", err)
	}
	got, _, _ := entityRow(t, res.EntityID)
	if got != slug {
		t.Errorf("entity type = %q; want %q", got, slug)
	}
	if n := count(t, `SELECT count(*) FROM service_accounts WHERE entity_id = $1`, res.EntityID); n != 1 {
		t.Errorf("service_accounts rows = %d; want 1 (descendant types share the table)", n)
	}

	// Rolling the caller's transaction back leaves nothing behind.
	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	res2, err := svcs.ServiceAccount.CreateServiceAccountInTx(ctx, tx2, slug, service.CreateServiceAccountInput{Label: "rolled-back"})
	if err != nil {
		t.Fatal(err)
	}
	if err := tx2.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, `SELECT count(*) FROM entities WHERE id = $1`, res2.EntityID); n != 0 {
		t.Errorf("entity survived the caller's rollback")
	}

	// A type that does not descend from service_account is rejected.
	tx3, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx3.Rollback(ctx) //nolint:errcheck // best-effort
	if _, err := svcs.ServiceAccount.CreateServiceAccountInTx(ctx, tx3, "natural_person", service.CreateServiceAccountInput{Label: "x"}); !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("natural_person slug: err = %v; want ErrInvalidInput", err)
	}
}

// --- natural persons ---

func TestNaturalPerson_OwnedByCreatorNeverSelf(t *testing.T) {
	creator := seedUser(t)
	svcs := newServices(t, &allowAll{})

	_, u, err := svcs.NaturalPerson.Create(creator.ctx(), svcs.Querier(), service.CreateNaturalPersonInput{GivenName: "Ada", FamilyName: "Lovelace"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	id := entityIDByUUID(t, u)
	_, owner, createdBy := entityRow(t, id)
	if owner.Int64 != creator.userID || owner.Int64 == id || createdBy.Int64 != creator.profileID {
		t.Errorf("owner=%+v created_by=%+v; want owner %d (not self %d) and creator profile %d", owner, createdBy, creator.userID, id, creator.profileID)
	}
}

func TestNaturalPerson_CreateInTxExplicitOwnerAndCreator(t *testing.T) {
	owner := seedUser(t)
	svcs := newServices(t, &allowAll{})
	anon, err := service.SystemActorProfileID(context.Background(), coreQ, "anonymous")
	if err != nil {
		t.Fatalf("SystemActorProfileID: %v", err)
	}

	ctx := opctx.WithSystemActor(context.Background(), 0, anon)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op once committed
	_, u, id, err := svcs.NaturalPerson.CreateInTx(ctx, tx, service.CreateNaturalPersonInput{
		GivenName: "Grace", FamilyName: "Hopper", OwnerID: &owner.userID, CreatedByProfileID: &owner.profileID,
	})
	if err != nil {
		t.Fatalf("CreateInTx: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	_, gotOwner, gotBy := entityRow(t, id)
	if gotOwner.Int64 != owner.userID || gotBy.Int64 != owner.profileID || entityIDByUUID(t, u) != id {
		t.Errorf("owner=%+v created_by=%+v; want owner %d and creator %d", gotOwner, gotBy, owner.userID, owner.profileID)
	}
}

// --- system actors ---

func TestSystemActorProfileID_Anonymous(t *testing.T) {
	id, err := service.SystemActorProfileID(context.Background(), coreQ, "anonymous")
	if err != nil {
		t.Fatalf("anonymous: %v", err)
	}
	prof, err := coreQ.GetProfileByEntityID(context.Background(), id)
	if err != nil || prof.PartyID.Valid {
		t.Errorf("profile %d = %+v, %v; want the anonymous actor's personal profile", id, prof, err)
	}
	if _, err := service.SystemActorProfileID(context.Background(), coreQ, "no.such.actor"); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("unknown slug: err = %v; want ErrNotFound", err)
	}
}

// --- apps ---

func TestApps_InviteOnlyRoundTrip(t *testing.T) {
	admin := seedUser(t)
	typeResolver, err := types.New(context.Background(), coreQ)
	if err != nil {
		t.Fatal(err)
	}
	h := httpapi.NewAppsHandler(pool, coreQ, &allowAll{}, observer.NewObserverGroup(), entity.NewResolver(), typeResolver)
	r := chi.NewRouter()
	httpapi.RegisterAppRoutes(r, h)

	do := func(method, path, body string) (int, map[string]any) {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req = req.WithContext(admin.ctx())
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	slug := "app-" + uuid.NewString()[:8]
	code, created := do(http.MethodPost, "/apps", `{"slug":"`+slug+`","name":"Demo","invite_only":true}`)
	if code != http.StatusCreated || created["invite_only"] != true {
		t.Fatalf("create: %d %v; want 201 with invite_only true", code, created)
	}
	appUUID := created["uuid"].(string)

	// Platform content: no owner; created by the acting profile.
	u, _ := uuid.Parse(appUUID)
	_, owner, createdBy := entityRow(t, entityIDByUUID(t, u))
	if owner.Valid || createdBy.Int64 != admin.profileID {
		t.Errorf("app owner=%+v created_by=%+v; want NULL owner and creator %d", owner, createdBy, admin.profileID)
	}

	if code, got := do(http.MethodGet, "/apps/"+appUUID, ""); code != http.StatusOK || got["invite_only"] != true {
		t.Errorf("get: %d %v; want invite_only true", code, got)
	}
	if code, got := do(http.MethodPut, "/apps/"+appUUID, `{"name":"Renamed"}`); code != http.StatusOK || got["invite_only"] != true {
		t.Errorf("rename keeps invite_only: %d %v", code, got)
	}
	if code, got := do(http.MethodPut, "/apps/"+appUUID, `{"invite_only":false}`); code != http.StatusOK || got["invite_only"] != false {
		t.Errorf("clear invite_only: %d %v", code, got)
	}
	if code, got := do(http.MethodGet, "/apps/"+appUUID, ""); code != http.StatusOK || got["invite_only"] != false {
		t.Errorf("get after clear: %d %v", code, got)
	}

	// Default is false.
	slug2 := "app-" + uuid.NewString()[:8]
	if code, got := do(http.MethodPost, "/apps", `{"slug":"`+slug2+`","name":"Open"}`); code != http.StatusCreated || got["invite_only"] != false {
		t.Errorf("default create: %d %v; want invite_only false", code, got)
	}
}
