//go:build integration

package authztest_test

// authztest_integration_test.go exercises the stand-in schema, seed helpers and
// authorizers against a real Postgres database built from mod-core's own
// migrations. The suite resets and migrates its own database, core_authztest_dev.
// Run recipe: see AGENTS.md ("Integration tests (throwaway Postgres)"). CORE_DEV_PG_HOST
// is required; goose must be on PATH; -p 1 matters because TestMain drops and
// recreates the database.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moduleforge/core-api/apiresp"
	"github.com/moduleforge/core-api/internal/authztest"
	"github.com/moduleforge/core-api/opctx"
	coredb "github.com/moduleforge/core-model/db"
)

const (
	dbName     = "core_authztest_dev"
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
		fmt.Fprintln(os.Stderr, "integration: CORE_DEV_PG_HOST is not set; skipping authztest integration tests")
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
	if err := authztest.SetupSchema(context.Background(), pool); err != nil {
		fmt.Fprintf(os.Stderr, "integration: setup schema: %v\n", err)
		os.Exit(1)
	}
	code := m.Run()
	pool.Close()
	os.Exit(code)
}

func dsn(host, port, db string) string {
	return fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable", pgUser, pgPassword, host, port, db)
}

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

// must returns a checker that fails t on a non-nil error, so a two-value call
// can be wrapped as must[T](t)(f()).
func must[T any](t *testing.T) func(T, error) T {
	t.Helper()
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func typeID(t *testing.T, slug string) int64 {
	t.Helper()
	return must[coredb.Type](t)(coreQ.GetTypeBySlug(context.Background(), slug)).ID
}

// seedOrg inserts an organization party (no owner).
func seedOrg(t *testing.T) int64 {
	t.Helper()
	return must[int64](t)(authztest.SeedOrganization(context.Background(), pool, "Authztest Org"))
}

// seedOwned inserts a bare entity of typeSlug owned by owner.
func seedOwned(t *testing.T, typeSlug string, owner int64) int64 {
	t.Helper()
	e, err := coreQ.CreateEntity(context.Background(), coredb.CreateEntityParams{
		FundamentalTypeID: typeID(t, typeSlug),
		OwnerID:           pgtype.Int8{Int64: owner, Valid: true},
	})
	if err != nil {
		t.Fatalf("seed %s owned by %d: %v", typeSlug, owner, err)
	}
	return e.ID
}

func as(profile int64) context.Context {
	return opctx.WithAuthContext(context.Background(), opctx.AuthContext{ProfileID: profile})
}

func ownSubject(t *testing.T, profile int64) pgtype.Int8 {
	t.Helper()
	return must[pgtype.Int8](t)(coreQ.GetProfileOwnSubject(context.Background(), profile))
}

func allowed(err error) bool { return err == nil }

func TestSeedHelpersOwnSubject(t *testing.T) {
	ctx := context.Background()
	user, userProfile, err := authztest.SeedUser(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	org := seedOrg(t)
	partyProfile := must[int64](t)(authztest.SeedPartyProfile(ctx, pool, user, org))
	_, saProfile, err := authztest.SeedServiceAccount(ctx, pool, "sa", org)
	if err != nil {
		t.Fatal(err)
	}
	sysProfile := must[int64](t)(authztest.SeedSystemActor(ctx, pool, "authztest_actor", "Authztest Actor"))
	if again := must[int64](t)(authztest.SeedSystemActor(ctx, pool, "authztest_actor", "Authztest Actor")); again != sysProfile {
		t.Errorf("SeedSystemActor not idempotent: %d then %d", sysProfile, again)
	}

	if got := ownSubject(t, userProfile); !got.Valid || got.Int64 != user {
		t.Errorf("user personal profile own subject = %+v; want %d", got, user)
	}
	for name, p := range map[string]int64{"party": partyProfile, "service account": saProfile, "system actor": sysProfile} {
		if got := ownSubject(t, p); got.Valid {
			t.Errorf("%s profile own subject = %+v; want NULL", name, got)
		}
	}
}

func TestGrantsSchemaConstraints(t *testing.T) {
	ctx := context.Background()
	_, profile, err := authztest.SeedUser(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	org := seedOrg(t)
	orgType := typeID(t, "organization")

	if err := authztest.GrantOwned(ctx, pool, profile, authztest.OpRead, org, &orgType, true); err != nil {
		t.Fatalf("valid owned-scope grant: %v", err)
	}
	tests := []struct {
		name string
		sql  string
		args []any
	}{
		{"owned without owner", `INSERT INTO grants (actor_id, operation_id, scope) VALUES ($1, 2, 'owned')`, []any{profile}},
		{"entity scope with target type", `INSERT INTO grants (actor_id, operation_id, scope, target_type_id) VALUES ($1, 2, 'entity', $2)`, []any{profile, orgType}},
		{"unknown scope", `INSERT INTO grants (actor_id, operation_id, scope, target_id) VALUES ($1, 2, 'bogus', $2)`, []any{profile, org}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := pool.Exec(ctx, tc.sql, tc.args...); err == nil {
				t.Error("insert succeeded; want a constraint violation")
			}
		})
	}

	var confers map[string]bool = map[string]bool{}
	rows := must[pgx.Rows](t)(pool.Query(ctx, `SELECT slug, ownership_confers FROM authz_operations`))
	defer rows.Close()
	for rows.Next() {
		var slug string
		var c bool
		if err := rows.Scan(&slug, &c); err != nil {
			t.Fatal(err)
		}
		confers[slug] = c
	}
	for slug, want := range map[string]bool{"create": true, "read": true, "update": true, "delete": true, "list": true, "manage": false, "impersonate": false} {
		if confers[slug] != want {
			t.Errorf("ownership_confers[%s] = %v; want %v", slug, confers[slug], want)
		}
	}
}

func TestEntitySemanticArms(t *testing.T) {
	ctx := context.Background()
	user, userProfile, err := authztest.SeedUser(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	org := seedOrg(t)
	partyProfile := must[int64](t)(authztest.SeedPartyProfile(ctx, pool, user, org))
	az := &authztest.EntitySemantic{Pool: pool}
	orgType, npType, legalType := typeID(t, "organization"), typeID(t, "natural_person"), typeID(t, "legal_entity")

	userOwned := seedOwned(t, "natural_person", user)
	orgOwnedOrg := seedOwned(t, "organization", org)
	orgOwnedNP := seedOwned(t, "natural_person", org)

	t.Run("own arm confers per verb", func(t *testing.T) {
		for op, want := range map[string]bool{"read": true, "update": true, "list": true, "manage": false, "impersonate": false} {
			if got := allowed(az.Authorize(as(userProfile), op, &userOwned)); got != want {
				t.Errorf("own arm %s = %v; want %v", op, got, want)
			}
		}
		if allowed(az.Authorize(as(partyProfile), "read", &userOwned)) {
			t.Error("party profile has no own subject; own arm must not apply")
		}
		if err := az.Authorize(context.Background(), "read", &userOwned); !errors.Is(err, apiresp.ErrUnauthenticated) {
			t.Errorf("no actor = %v; want ErrUnauthenticated", err)
		}
	})

	t.Run("owned-scope grants", func(t *testing.T) {
		tests := []struct {
			name     string
			typeID   *int64
			subtypes bool
			op       int32
			target   int64
			verb     string
			want     bool
		}{
			{"untyped covers any type", nil, false, authztest.OpRead, orgOwnedNP, "read", true},
			{"untyped but wrong op", nil, false, authztest.OpRead, orgOwnedNP, "update", false},
			{"exact type matches", &orgType, false, authztest.OpRead, orgOwnedOrg, "read", true},
			{"exact type excludes sibling", &orgType, false, authztest.OpRead, orgOwnedNP, "read", false},
			{"ancestor without subtypes", &legalType, false, authztest.OpRead, orgOwnedNP, "read", false},
			{"ancestor with subtypes", &legalType, true, authztest.OpRead, orgOwnedNP, "read", true},
			{"manage satisfies impersonate", nil, false, authztest.OpManage, orgOwnedNP, "impersonate", true},
			{"other owner not covered", nil, false, authztest.OpManage, userOwned, "update", false},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				_, holder, err := authztest.SeedUser(ctx, pool)
				if err != nil {
					t.Fatal(err)
				}
				if err := authztest.GrantOwned(ctx, pool, holder, tc.op, org, tc.typeID, tc.subtypes); err != nil {
					t.Fatal(err)
				}
				if got := allowed(az.Authorize(as(holder), tc.verb, &tc.target)); got != tc.want {
					t.Errorf("Authorize(%s) = %v; want %v", tc.verb, got, tc.want)
				}
			})
		}
		_ = npType
	})

	t.Run("owned-scope grant is not an entity grant (D7)", func(t *testing.T) {
		_, holder, err := authztest.SeedUser(ctx, pool)
		if err != nil {
			t.Fatal(err)
		}
		if err := authztest.GrantOwned(ctx, pool, holder, authztest.OpManage, org, nil, false); err != nil {
			t.Fatal(err)
		}
		if allowed(az.Authorize(as(holder), "update", &org)) {
			t.Error("owned-scope grant over org's content must not authorize the org record itself")
		}
		// A wildcard needs scope 'entity'; an owned grant has a non-NULL target so cannot be one.
		if allowed(az.Authorize(as(holder), "update", nil)) {
			t.Error("owned-scope grant must not act as a wildcard")
		}
	})

	t.Run("type-entity grant covers the exact type's instances only", func(t *testing.T) {
		entityOf := func(slug string) int64 {
			return must[coredb.Type](t)(coreQ.GetTypeBySlug(ctx, slug)).EntityID.Int64
		}
		orgTE, npTE, sentinel := entityOf("organization"), entityOf("natural_person"), entityOf("type")
		_, holder, err := authztest.SeedUser(ctx, pool)
		if err != nil {
			t.Fatal(err)
		}
		if err := authztest.Grant(ctx, pool, holder, authztest.OpRead, &orgTE); err != nil {
			t.Fatal(err)
		}
		if !allowed(az.Authorize(as(holder), "read", &orgOwnedOrg)) {
			t.Error("a grant on the organization type entity must cover an organization instance")
		}
		if allowed(az.Authorize(as(holder), "read", &orgOwnedNP)) {
			t.Error("a grant on the organization type entity must not cover a natural_person instance")
		}
		if allowed(az.Authorize(as(holder), "update", &orgOwnedOrg)) {
			t.Error("the instance form must respect the operation")
		}
		if !allowed(az.Authorize(as(holder), "read", &orgTE)) {
			t.Error("the direct grant must authorize the type entity itself")
		}
		if allowed(az.Authorize(as(holder), "read", &npTE)) {
			t.Error("a grant on one type entity must not cover another type entity")
		}

		_, sentinelHolder, err := authztest.SeedUser(ctx, pool)
		if err != nil {
			t.Fatal(err)
		}
		if err := authztest.Grant(ctx, pool, sentinelHolder, authztest.OpRead, &sentinel); err != nil {
			t.Fatal(err)
		}
		if allowed(az.Authorize(as(sentinelHolder), "read", &orgTE)) {
			t.Error("a grant on the sentinel type entity must not cover every type entity")
		}
	})

	t.Run("entity grants and wildcard", func(t *testing.T) {
		_, holder, err := authztest.SeedUser(ctx, pool)
		if err != nil {
			t.Fatal(err)
		}
		if err := authztest.Grant(ctx, pool, holder, authztest.OpUpdate, &orgOwnedNP); err != nil {
			t.Fatal(err)
		}
		if !allowed(az.Authorize(as(holder), "update", &orgOwnedNP)) {
			t.Error("entity grant must authorize its target")
		}
		if allowed(az.Authorize(as(holder), "update", &orgOwnedOrg)) {
			t.Error("entity grant must not authorize another target")
		}
		if err := authztest.Grant(ctx, pool, holder, authztest.OpRead, nil); err != nil {
			t.Fatal(err)
		}
		if !allowed(az.Authorize(as(holder), "read", nil)) {
			t.Error("wildcard grant must authorize a nil target")
		}
	})
}

func TestTypeAwareAuthorizeTypeIn(t *testing.T) {
	ctx := context.Background()
	user, userProfile, err := authztest.SeedUser(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	org := seedOrg(t)
	partyProfile := must[int64](t)(authztest.SeedPartyProfile(ctx, pool, user, org))
	orgType, npType, legalType := typeID(t, "organization"), typeID(t, "natural_person"), typeID(t, "legal_entity")
	az := authztest.NewTypeAware(pool)

	// Own arm: the owner is the actor's own subject.
	if err := az.AuthorizeTypeIn(as(userProfile), "create", npType, user); err != nil {
		t.Errorf("own arm create in own subject = %v; want allow", err)
	}
	if err := az.AuthorizeTypeIn(as(userProfile), "manage", npType, user); err == nil {
		t.Error("own arm must not confer manage")
	}
	if err := az.AuthorizeTypeIn(as(userProfile), "create", npType, org); err == nil {
		t.Error("own arm must not apply to a different owner")
	}
	if err := az.AuthorizeTypeIn(as(partyProfile), "create", npType, user); err == nil {
		t.Error("party profile has no own subject")
	}

	// Owned-scope arm.
	for _, tc := range []struct {
		name     string
		typeID   *int64
		subtypes bool
		target   int64
		want     bool
	}{
		{"untyped", nil, false, npType, true},
		{"exact", &orgType, false, orgType, true},
		{"exact mismatch", &orgType, false, npType, false},
		{"ancestor no subtypes", &legalType, false, npType, false},
		{"ancestor with subtypes", &legalType, true, npType, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, holder, err := authztest.SeedUser(ctx, pool)
			if err != nil {
				t.Fatal(err)
			}
			if err := authztest.GrantOwned(ctx, pool, holder, authztest.OpCreate, org, tc.typeID, tc.subtypes); err != nil {
				t.Fatal(err)
			}
			if got := allowed(az.AuthorizeTypeIn(as(holder), "create", tc.target, org)); got != tc.want {
				t.Errorf("AuthorizeTypeIn = %v; want %v", got, tc.want)
			}
			if allowed(az.AuthorizeTypeIn(as(holder), "create", tc.target, user)) {
				t.Error("owned-scope grant must not cover another owner")
			}
		})
	}

	// Wildcard and exact type-entity grant.
	_, wild, _ := authztest.SeedUser(ctx, pool)
	if err := authztest.Grant(ctx, pool, wild, authztest.OpCreate, nil); err != nil {
		t.Fatal(err)
	}
	if err := az.AuthorizeTypeIn(as(wild), "create", npType, org); err != nil {
		t.Errorf("wildcard = %v; want allow", err)
	}
	_, typed, _ := authztest.SeedUser(ctx, pool)
	npEntity := must[coredb.Type](t)(coreQ.GetTypeBySlug(ctx, "natural_person")).EntityID.Int64
	if err := authztest.Grant(ctx, pool, typed, authztest.OpCreate, &npEntity); err != nil {
		t.Fatal(err)
	}
	if err := az.AuthorizeTypeIn(as(typed), "create", npType, org); err != nil {
		t.Errorf("type-entity grant = %v; want allow", err)
	}
	if err := az.AuthorizeTypeIn(as(typed), "create", orgType, org); err == nil {
		t.Error("type-entity grant must be exact-type")
	}

	// Fail closed.
	if err := az.AuthorizeTypeIn(as(wild), "create", 0, org); err == nil {
		t.Error("typeID 0 must be forbidden")
	}
	if err := az.AuthorizeTypeIn(as(wild), "create", npType, 0); err == nil {
		t.Error("ownerID 0 must be forbidden")
	}
	if err := az.AuthorizeTypeIn(as(wild), "bogus", npType, org); err == nil {
		t.Error("unknown verb must be forbidden")
	}
	if got := az.TypeInCalls(); got != 20 {
		t.Errorf("TypeInCalls = %d; want 20", got)
	}
}
