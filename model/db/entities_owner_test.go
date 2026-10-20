package db_test

// entities_owner_test.go is a live-Postgres integration test proving that
// CreateEntity (the three-argument core_create_entity seam) sets owner_id and
// created_by_profile_id at INSERT time without tripping the immutability
// guards (model/migrations/0001_baseline.sql), which only fire BEFORE UPDATE
// OF owner_id / created_by_profile_id, never on INSERT, and that the owner
// domain (SQLSTATE MF003) holds through the sqlc query layer.
//
// This is the regression CreateEntity's owner argument exists to fix: the
// older CreateEntity-then-UPDATE-owner_id pattern is a NULL -> value
// transition on UPDATE and trips entities_owner_immutable every time.
//
// The test connects to Postgres using DATABASE_URL (falling back to the same
// default used by model/Makefile) and skips itself if no server is reachable,
// since CI may not always have a live Postgres available. The database must
// already carry the baseline migration (make migrate.up). All work happens
// inside a transaction that is rolled back at the end, so the test is
// idempotent and leaves no fixtures behind in a persistent dev database.

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/moduleforge/core-model/db"
)

const defaultTestDatabaseURL = "postgresql://core:core@localhost:5432/core?sslmode=disable"

func testDatabaseURL() string {
	if v := os.Getenv("DATABASE_URL"); v != "" {
		return v
	}
	return defaultTestDatabaseURL
}

func connectOrSkip(t *testing.T) *pgx.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, testDatabaseURL())
	if err != nil {
		t.Skipf("skipping: no live Postgres reachable at %q: %v", testDatabaseURL(), err)
	}
	if err := conn.Ping(ctx); err != nil {
		_ = conn.Close(ctx)
		t.Skipf("skipping: Postgres ping failed: %v", err)
	}
	return conn
}

// beginRolledBack opens a transaction that is always rolled back.
func beginRolledBack(t *testing.T) (context.Context, pgx.Tx, *db.Queries) {
	t.Helper()
	conn := connectOrSkip(t)
	ctx := context.Background()
	t.Cleanup(func() { _ = conn.Close(ctx) })
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	return ctx, tx, db.New(tx)
}

func int8Of(n int64) pgtype.Int8 { return pgtype.Int8{Int64: n, Valid: true} }

// requireSQLState requires err to carry exactly the given SQLSTATE.
func requireSQLState(t *testing.T, what string, err error, code string) {
	t.Helper()
	var pgErr *pgconn.PgError
	switch {
	case err == nil:
		t.Errorf("%s: succeeded; want SQLSTATE %s", what, code)
	case !errors.As(err, &pgErr):
		t.Errorf("%s: got non-database error %v; want SQLSTATE %s", what, err, code)
	case pgErr.Code != code:
		t.Errorf("%s: got %s (%s); want SQLSTATE %s", what, pgErr.Code, pgErr.Message, code)
	}
}

// try runs fn in a savepoint so a failing statement does not abort tx.
func try(ctx context.Context, t *testing.T, tx pgx.Tx, fn func() error) error {
	t.Helper()
	if _, err := tx.Exec(ctx, "SAVEPOINT try_sp"); err != nil {
		t.Fatalf("savepoint: %v", err)
	}
	err := fn()
	stmt := "RELEASE SAVEPOINT try_sp"
	if err != nil {
		stmt = "ROLLBACK TO SAVEPOINT try_sp"
	}
	if _, serr := tx.Exec(ctx, stmt); serr != nil {
		t.Fatalf("%s: %v", stmt, serr)
	}
	return err
}

// TestCreateEntity_SetsOwnerAtInsert proves CreateEntity can set a non-self
// owner_id at INSERT time, and that doing so does not trip
// entities_owner_immutable.
func TestCreateEntity_SetsOwnerAtInsert(t *testing.T) {
	ctx, _, q := beginRolledBack(t)

	userType, err := q.GetTypeBySlug(ctx, "user")
	if err != nil {
		t.Fatalf("GetTypeBySlug(user): %v", err)
	}
	// A user owns itself (entities_owner_self_default), so it is a convenient
	// non-NULL owner to point another entity at.
	owner, err := q.CreateEntity(ctx, db.CreateEntityParams{FundamentalTypeID: userType.ID})
	if err != nil {
		t.Fatalf("CreateEntity(user) for owner fixture: %v", err)
	}
	if !owner.OwnerID.Valid || owner.OwnerID.Int64 != owner.ID {
		t.Fatalf("expected user to own itself, got OwnerID=%+v ID=%d", owner.OwnerID, owner.ID)
	}

	orgType, err := q.GetTypeBySlug(ctx, "organization")
	if err != nil {
		t.Fatalf("GetTypeBySlug(organization): %v", err)
	}
	got, err := q.CreateEntity(ctx, db.CreateEntityParams{
		FundamentalTypeID: orgType.ID,
		OwnerID:           int8Of(owner.ID),
	})
	if err != nil {
		t.Fatalf("CreateEntity with an owner must not trip entities_owner_immutable on INSERT, got error: %v", err)
	}
	if !got.OwnerID.Valid || got.OwnerID.Int64 != owner.ID {
		t.Fatalf("expected OwnerID=%d, got %+v", owner.ID, got.OwnerID)
	}
	if got.FundamentalTypeID != orgType.ID {
		t.Fatalf("expected FundamentalTypeID=%d, got %d", orgType.ID, got.FundamentalTypeID)
	}

	// Re-fetch independently to confirm the write is durable within the
	// transaction (not just an artifact of the RETURNING clause).
	refetched, err := q.GetEntityByID(ctx, got.ID)
	if err != nil {
		t.Fatalf("GetEntityByID(%d): %v", got.ID, err)
	}
	if refetched.FundamentalTypeSlug != "organization" {
		t.Fatalf("expected refetched type slug=organization, got %q", refetched.FundamentalTypeSlug)
	}
	if !refetched.OwnerID.Valid || refetched.OwnerID.Int64 != owner.ID {
		t.Fatalf("refetched OwnerID = %+v, want %d", refetched.OwnerID, owner.ID)
	}
}

// TestCreateEntity_OwnerDomain proves the owner domain (MF003) through the
// query layer: which owners are accepted and rejected.
func TestCreateEntity_OwnerDomain(t *testing.T) {
	ctx, tx, q := beginRolledBack(t)

	typeID := func(slug string) int64 {
		t.Helper()
		ty, err := q.GetTypeBySlug(ctx, slug)
		if err != nil {
			t.Fatalf("GetTypeBySlug(%s): %v", slug, err)
		}
		return ty.ID
	}
	create := func(slug string, owner pgtype.Int8) (db.Entity, error) {
		var e db.Entity
		err := try(ctx, t, tx, func() error {
			var err error
			e, err = q.CreateEntity(ctx, db.CreateEntityParams{FundamentalTypeID: typeID(slug), OwnerID: owner})
			return err
		})
		return e, err
	}
	must := func(slug string, owner pgtype.Int8) db.Entity {
		t.Helper()
		e, err := create(slug, owner)
		if err != nil {
			t.Fatalf("CreateEntity(%s): %v", slug, err)
		}
		return e
	}

	user := must("user", pgtype.Int8{})
	org := must("organization", pgtype.Int8{})
	person := must("natural_person", pgtype.Int8{})
	if org.OwnerID.Valid || person.OwnerID.Valid {
		t.Fatalf("organization/natural_person with NULL owner got %+v / %+v; only users default to self", org.OwnerID, person.OwnerID)
	}

	for name, owner := range map[string]db.Entity{"user": user, "organization": org, "natural_person": person} {
		if _, err := create("app", int8Of(owner.ID)); err != nil {
			t.Errorf("app owned by %s: %v", name, err)
		}
	}
	if _, err := create("service_account", int8Of(org.ID)); err != nil {
		t.Errorf("service account owned by an organization: %v", err)
	}

	app := must("app", pgtype.Int8{})
	sa := must("service_account", int8Of(org.ID))
	actor := must("system_actor", pgtype.Int8{})
	profile := must("profile", pgtype.Int8{})
	for name, owner := range map[string]db.Entity{"app": app, "service account": sa, "system actor": actor, "profile": profile} {
		_, err := create("app", int8Of(owner.ID))
		requireSQLState(t, "app owned by a "+name, err, "MF003")
	}

	_, err := create("service_account", pgtype.Int8{})
	requireSQLState(t, "service account with NULL owner", err, "MF003")
}

// TestCreateEntity_CreatedByIsStampedAndImmutable proves created_by_profile_id
// is stamped at INSERT through the third argument and cannot change afterwards.
func TestCreateEntity_CreatedByIsStampedAndImmutable(t *testing.T) {
	ctx, tx, q := beginRolledBack(t)

	typeID := func(slug string) int64 {
		t.Helper()
		ty, err := q.GetTypeBySlug(ctx, slug)
		if err != nil {
			t.Fatalf("GetTypeBySlug(%s): %v", slug, err)
		}
		return ty.ID
	}

	// A user, its principal row and its personal profile (owned by the user,
	// the ownership subject of its own personal profile).
	user, err := q.CreateEntity(ctx, db.CreateEntityParams{FundamentalTypeID: typeID("user")})
	if err != nil {
		t.Fatalf("CreateEntity(user): %v", err)
	}
	if _, err := q.CreatePrincipal(ctx, user.ID); err != nil {
		t.Fatalf("CreatePrincipal: %v", err)
	}
	profileEntity, err := q.CreateEntity(ctx, db.CreateEntityParams{FundamentalTypeID: typeID("profile"), OwnerID: int8Of(user.ID)})
	if err != nil {
		t.Fatalf("CreateEntity(profile): %v", err)
	}
	now := time.Now()
	profile, err := q.CreateProfile(ctx, db.CreateProfileParams{
		EntityID:  profileEntity.ID,
		HolderID:  user.ID,
		Status:    "active",
		Source:    "manual",
		StartedAt: &now,
	})
	if err != nil {
		t.Fatalf("CreateProfile: %v", err)
	}

	created, err := q.CreateEntity(ctx, db.CreateEntityParams{
		FundamentalTypeID:  typeID("app"),
		CreatedByProfileID: int8Of(profile.EntityID),
	})
	if err != nil {
		t.Fatalf("CreateEntity with a creator: %v", err)
	}
	if !created.CreatedByProfileID.Valid || created.CreatedByProfileID.Int64 != profile.EntityID {
		t.Fatalf("CreatedByProfileID = %+v, want %d", created.CreatedByProfileID, profile.EntityID)
	}

	err = try(ctx, t, tx, func() error {
		_, err := tx.Exec(ctx, `UPDATE entities SET created_by_profile_id = NULL WHERE id = $1`, created.ID)
		return err
	})
	if err == nil {
		t.Error("clearing created_by_profile_id succeeded; want the immutability guard to reject it")
	}

	// A non-profile entity cannot be named as the creator (immediate foreign key).
	err = try(ctx, t, tx, func() error {
		_, err := q.CreateEntity(ctx, db.CreateEntityParams{FundamentalTypeID: typeID("app"), CreatedByProfileID: int8Of(user.ID)})
		return err
	})
	requireSQLState(t, "creator that is not a profile", err, "23503")
}
