//go:build integration

package setup_test

// grant_table_integration_test.go exercises the REAL GrantTableGenerator (via
// setup.ApplyFuncs, not a hand-copied SQL mirror) against a live, ephemeral
// Postgres seeded with real rows, and proves — by executing the generated
// accessible_<slug>_ids_for_actor SQL functions and inspecting actual query
// results — correct row-level access for the six resource slugs mod-core can
// exercise without depending on any downstream module's schema:
// natural_person, organization, service_account, legal_entity,
// authz_actor_group, authz_target_group. ("tag" and "task", which depend on
// mod-tags/mod-tasks schema, are covered by sibling integration-verification
// tasks in this phase.)
//
// Structural precedent: mod-authz/api/service/grants_integration_test.go,
// mod-audit/api/service/integration_main_test.go, and
// mod-users/api/internal/authz/authz_integration_test.go establish the
// TestMain / prerequisite-check / DB-reset / seed-helper pattern this file
// follows. Two load-bearing adaptations from that precedent:
//
//  1. Migrations directory. The precedent tests hard-code an absolute,
//     machine-specific, cross-repo composed-schema path (see the
//     integrationMigrationsDir / migrationsDir constants in those files)
//     that does not exist in this environment. This file instead resolves
//     mod-core's OWN migrations directory (model/migrations, mod-core's
//     1-99 range) relative to this source file's location via
//     runtime.Caller, so it works from any checkout.
//  2. Postgres host resolution. The precedent tests resolve the
//     users-module-postgres container's Docker-network IP (falling back to a
//     hard-coded sandbox IP), on the theory that the test binary runs as a
//     network peer of the container and "localhost" resolves to the test
//     process's own loopback. Empirically, in the environment this task was
//     implemented in (Docker Desktop for macOS), the reverse holds: the
//     container's internal Docker-network IP is NOT reachable from the host
//     network namespace, but the container's published port IS reachable via
//     "localhost". resolvePostgresHost therefore verifies reachability with
//     an actual TCP dial and prefers "localhost", falling back to the
//     docker-inspect IP and then the historical hard-coded IP for
//     environments shaped like the precedent tests'. CORE_DEV_PG_HOST always
//     wins when set.
//
// Local grants / operations / actor-group / target-group schema:
// GrantTableGenerator's body (grant_table.go) references the grants,
// authz_operations, authz_actor_group_members, and authz_target_group_members
// tables by name. Those tables are owned by mod-authz (migrations 0501-0505), not mod-core,
// and mod-authz is out of scope for this plan (see plan/overview.md scope
// boundaries); mod-core's own migration range (1-99) does not define them
// either. In the real composed application, mod-authz's migrations create
// these tables before any Authorizer implementation calls setup.ApplyFuncs.
// setupLocalAuthzSchema below creates minimal local stand-ins so the
// generated access functions execute correctly against a database built from
// only mod-core's own migrations.
//
// Run with (preferred: a throwaway Postgres container with a unique name and
// a random host port; safe on a shared Docker host). From the repo root:
//
//	name="mod-core-integ-$(openssl rand -hex 4)"
//	docker run -d --rm --name "$name" -e POSTGRES_USER=users -e POSTGRES_PASSWORD=users \
//	  -e POSTGRES_DB=postgres -p 127.0.0.1::5432 postgres:16
//	port="$(docker port "$name" 5432/tcp | head -1 | sed 's/.*://')"
//	until docker exec "$name" pg_isready -U users >/dev/null 2>&1; do sleep 1; done
//	(cd api && CORE_DEV_PG_HOST=127.0.0.1 CORE_DEV_PG_PORT="$port" \
//	   go test -tags=integration -p 1 -count=1 -v ./authz/setup/...)
//	docker rm -f "$name"
//
// CORE_DEV_PG_HOST and CORE_DEV_PG_PORT (default 5432) select the Postgres
// endpoint. When CORE_DEV_PG_HOST is set the users-module-postgres container
// check is skipped and an unreachable Postgres FAILS the run (exit 1) rather
// than skipping it.
//
// Legacy alternative (NOT for use on a shared Docker host): with no env vars
// set, the suite targets the shared users-module-postgres container on port
// 5432 and silently skips (exit 0) if it is not running.
//
//	cd mod-core/api && go test -tags=integration -p 1 -v ./authz/setup/...
//
// The -p 1 flag matches the sibling suites' convention: TestMain drops and
// recreates the shadow database, so concurrent runs against the same Postgres
// host would conflict.

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moduleforge/core-api/authz/setup"
	"github.com/moduleforge/core-api/internal/authztest"
	coredb "github.com/moduleforge/core-model/db"
)

// ---------------------------------------------------------------------------
// Package-level state
// ---------------------------------------------------------------------------

// pool is the connection pool for the core_grant_verify_dev shadow database.
// Initialized by TestMain; closed after all tests complete.
var pool *pgxpool.Pool

// coreQ wraps pool with mod-core's own sqlc-generated queries (CreateEntity,
// CreateLegalEntity, CreateNaturalPerson, CreateOrganization,
// CreateServiceAccount, GetTypeBySlug) — the same queries mod-core's own
// service layer uses, so seed data is created exactly the way production
// code creates it. In particular, every CreateEntity call here exercises the
// real owner-domain triggers from 0001_baseline.sql.
var coreQ *coredb.Queries

// coreGrantVerifyDB is the dedicated shadow database for this suite, distinct
// from the shadow databases other modules' integration tests use on the same
// shared Postgres host (authz_dev, audit_dev, ...).
const coreGrantVerifyDB = "core_grant_verify_dev"

// pgContainerName is the shared Postgres container reused by every
// integration test suite in this environment; this suite does not start its
// own container.
const pgContainerName = "users-module-postgres"

// pgPort is the Postgres TCP port: CORE_DEV_PG_PORT when set, else 5432.
// Resolved once at package init and used for every DSN and dial.
var pgPort = envOrDefault("CORE_DEV_PG_PORT", "5432")

// envOrDefault returns the value of env var key, or def when unset or empty.
func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

const (
	pgUser     = "users"
	pgPassword = "users"
)

// testOpID is the stand-in authz_operations.id every grant in this suite uses
// and every access-function call passes as p_op_ids. It is
// authztest.OpCreate, an operation that confers ownership, so the own arm
// applies; the stand-in grants table has no authz_operations FK, so a single
// fixed value exercises every arm without wiring the full operation registry.
const testOpID = authztest.OpCreate

// ---------------------------------------------------------------------------
// TestMain
// ---------------------------------------------------------------------------

func TestMain(m *testing.M) {
	if err := checkIntegrationPrerequisites(); err != nil {
		fmt.Fprintf(os.Stderr, "integration: skipping mod-core grant-table tests — %v\n", err)
		os.Exit(0) // exit 0 so `go test` reports skipped, not failed.
	}

	pgHost := resolvePostgresHost()
	if !postgresReachable(pgHost, 2*time.Second) {
		fmt.Fprintf(os.Stderr,
			"integration: skipping mod-core grant-table tests — postgres not reachable at %s:%s\n",
			pgHost, pgPort)
		if os.Getenv("CORE_DEV_PG_HOST") != "" {
			os.Exit(1) // explicitly configured: a silent skip would hide a red run.
		}
		os.Exit(0)
	}

	if err := resetCoreGrantVerifyDB(pgHost); err != nil {
		fmt.Fprintf(os.Stderr, "integration: shadow DB reset failed: %v\n", err)
		os.Exit(1)
	}

	ctx := context.Background()
	dsn := fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable", pgUser, pgPassword, pgHost, pgPort, coreGrantVerifyDB)
	p, err := pgxpool.New(ctx, dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "integration: open pool: %v\n", err)
		os.Exit(1)
	}
	pool = p
	coreQ = coredb.New(pool)

	if err := setupLocalAuthzSchema(ctx, pool); err != nil {
		fmt.Fprintf(os.Stderr, "integration: local authz schema setup: %v\n", err)
		pool.Close()
		os.Exit(1)
	}

	slugs := []string{
		"natural_person", "organization", "service_account",
		"legal_entity", "authz_actor_group", "authz_target_group",
		"type", "user",
	}
	if err := setup.ApplyFuncs(ctx, pool, setup.NewGrantTableGenerator(), slugs); err != nil {
		fmt.Fprintf(os.Stderr, "integration: apply grant functions: %v\n", err)
		pool.Close()
		os.Exit(1)
	}

	code := m.Run()
	pool.Close()
	os.Exit(code)
}

// checkIntegrationPrerequisites verifies that docker and goose are available
// and the shared Postgres container is running. Matches the structural
// precedent's prerequisite check.
func checkIntegrationPrerequisites() error {
	// An explicit CORE_DEV_PG_HOST targets a caller-managed (e.g. throwaway)
	// Postgres, so the shared-container check does not apply.
	if os.Getenv("CORE_DEV_PG_HOST") == "" {
		cmd := exec.Command("docker", "inspect", "--format={{.State.Running}}", pgContainerName)
		out, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("docker inspect: %w", err)
		}
		if strings.TrimSpace(string(out)) != "true" {
			return fmt.Errorf("container %s is not running", pgContainerName)
		}
	}
	if _, err := exec.LookPath("goose"); err != nil {
		return fmt.Errorf("goose not in PATH: %w", err)
	}
	return nil
}

// resolvePostgresHost returns the host to use for connecting to the shared
// Postgres container. CORE_DEV_PG_HOST always wins when set. Otherwise it
// tries, in order, "localhost" (published-port forwarding), the container's
// Docker-network IP (docker inspect), and finally the historical hard-coded
// sandbox IP used by the structural precedent tests — verifying each
// candidate with an actual TCP dial before returning it, so this function
// returns a host TestMain can actually reach rather than assuming the
// precedent's network topology (see the file-level doc comment).
func resolvePostgresHost() string {
	if h := os.Getenv("CORE_DEV_PG_HOST"); h != "" {
		return h
	}

	const dialTimeout = 500 * time.Millisecond
	if postgresReachable("localhost", dialTimeout) {
		return "localhost"
	}

	cmd := exec.Command("docker", "inspect",
		"--format", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", pgContainerName)
	if out, err := cmd.Output(); err == nil {
		if ip := strings.TrimSpace(string(out)); ip != "" && postgresReachable(ip, dialTimeout) {
			return ip
		}
	}

	// Historical fallback IP from the structural precedent tests, for
	// environments shaped like theirs (test binary as a Docker-network peer).
	return "172.23.0.3"
}

// postgresReachable reports whether a TCP connection to host:pgPort succeeds
// within timeout. It does not verify the Postgres wire protocol or
// credentials — only that something is listening — which is enough to
// distinguish "wrong host" from a genuine connection failure surfaced later
// by pgx.
func postgresReachable(host string, timeout time.Duration) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, pgPort), timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// resetCoreGrantVerifyDB drops and recreates core_grant_verify_dev, then
// applies mod-core's own migrations (model/migrations, the 1-99 range) via
// goose. Idempotent: safe to re-run on every test binary invocation.
func resetCoreGrantVerifyDB(pgHost string) error {
	ctx := context.Background()
	adminURL := fmt.Sprintf("postgres://%s:%s@%s:%s/postgres?sslmode=disable", pgUser, pgPassword, pgHost, pgPort)

	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return fmt.Errorf("connect admin: %w", err)
	}
	defer conn.Close(ctx) //nolint:errcheck // best-effort close on an admin connection we're done with

	for _, stmt := range []string{
		"DROP DATABASE IF EXISTS " + coreGrantVerifyDB,
		"CREATE DATABASE " + coreGrantVerifyDB,
	} {
		if _, err := conn.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("%s: %w", stmt, err)
		}
	}

	dsn := fmt.Sprintf("postgres://%s:%s@%s:%s/%s?sslmode=disable", pgUser, pgPassword, pgHost, pgPort, coreGrantVerifyDB)
	cmd := exec.Command("goose", "-dir", migrationsDir(), "postgres", dsn, "up") //nolint:gosec // fixed args/resolved paths, not user input
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("goose up: %w\n%s", err, out)
	}
	return nil
}

// migrationsDir resolves mod-core's own model/migrations directory (the 1-99
// range) relative to this source file's location, so the test does not
// depend on a hand-typed absolute path tied to one machine's checkout
// layout. This file lives at <repo>/api/authz/setup/grant_table_integration_test.go;
// migrations live at <repo>/model/migrations.
func migrationsDir() string {
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "..", "..", "model", "migrations")
}

// ---------------------------------------------------------------------------
// Local authz schema (grants / actor-group / target-group stand-ins)
// ---------------------------------------------------------------------------

// setupLocalAuthzSchema creates the stand-ins for the tables
// GrantTableGenerator's body references but mod-core does not own (grants,
// authz_operations, authz_actor_group_members, authz_target_group_members) and
// registers the two group types (authz_actor_group, authz_target_group), by
// delegating to authztest.SetupSchema. Those tables and types belong to
// mod-authz in the real system and are absent from mod-core's own 1-99
// migration range; the stand-in carries the mod-authz column contract the
// generated functions depend on (grants.scope, target_type_id,
// include_subtypes; authz_operations.ownership_confers). testOpID is one of
// its seeded operations and confers ownership.
func setupLocalAuthzSchema(ctx context.Context, pool *pgxpool.Pool) error {
	return authztest.SetupSchema(ctx, pool)
}

// ---------------------------------------------------------------------------
// Entity seed helpers
// ---------------------------------------------------------------------------

// nextEntityID peeks the id the next entities INSERT will receive, so a
// natural person can name itself as its own owner through the three-argument
// core_create_entity (a natural person is a legal entity, inside the owner
// domain, so it may own itself; only users default to self-ownership). The
// suite runs its tests serially against its own database, so no other insert
// can interleave between the peek and the create.
func nextEntityID(t *testing.T, ctx context.Context) int64 {
	t.Helper()
	var id int64
	const q = `SELECT CASE WHEN is_called THEN last_value + 1 ELSE last_value END
FROM entities_id_seq`
	if err := pool.QueryRow(ctx, q).Scan(&id); err != nil {
		t.Fatalf("nextEntityID: %v", err)
	}
	return id
}

// seedNaturalPerson inserts entity -> legal_entity -> natural_person and
// returns the entity's internal ID. The person is created self-owned
// (owner_id = its own id) through the three-argument CreateEntity, because
// natural persons are no longer self-owned by default. A natural person is not
// a profile, so profile_own_subject of it is NULL and the own arm never
// applies when it is the actor: own-arm tests use seedUser's profile instead.
func seedNaturalPerson(t *testing.T, ctx context.Context) int64 {
	t.Helper()
	typ, err := coreQ.GetTypeBySlug(ctx, "natural_person")
	if err != nil {
		t.Fatalf("seedNaturalPerson: resolve type: %v", err)
	}
	self := nextEntityID(t, ctx)
	ent, err := coreQ.CreateEntity(ctx, coredb.CreateEntityParams{FundamentalTypeID: typ.ID, OwnerID: pgtype.Int8{Int64: self, Valid: true}})
	if err != nil {
		t.Fatalf("seedNaturalPerson: create entity: %v", err)
	}
	if ent.ID != self {
		t.Fatalf("seedNaturalPerson: entity id %d != peeked id %d", ent.ID, self)
	}
	if _, err := coreQ.CreateLegalEntity(ctx, ent.ID); err != nil {
		t.Fatalf("seedNaturalPerson: create legal_entity: %v", err)
	}
	if _, err := coreQ.CreateNaturalPerson(ctx, coredb.CreateNaturalPersonParams{EntityID: ent.ID}); err != nil {
		t.Fatalf("seedNaturalPerson: create natural_person: %v", err)
	}
	return ent.ID
}

// seedUser inserts a user principal and its personal profile and returns both
// entity ids. The own arm applies only to an actor that is a user's personal
// profile: profile_own_subject(profileID) is userID, so the profile reaches the
// rows the user owns.
func seedUser(t *testing.T, ctx context.Context) (userID, profileID int64) {
	t.Helper()
	userID, profileID, err := authztest.SeedUser(ctx, pool)
	if err != nil {
		t.Fatalf("seedUser: %v", err)
	}
	return userID, profileID
}

// seedNaturalPersonOwnedBy inserts entity -> legal_entity -> natural_person
// owned by owner (a user or legal entity) and returns the entity's internal ID.
func seedNaturalPersonOwnedBy(t *testing.T, ctx context.Context, owner int64) int64 {
	t.Helper()
	typ, err := coreQ.GetTypeBySlug(ctx, "natural_person")
	if err != nil {
		t.Fatalf("seedNaturalPersonOwnedBy: resolve type: %v", err)
	}
	ent, err := coreQ.CreateEntity(ctx, coredb.CreateEntityParams{FundamentalTypeID: typ.ID, OwnerID: pgtype.Int8{Int64: owner, Valid: true}})
	if err != nil {
		t.Fatalf("seedNaturalPersonOwnedBy: create entity: %v", err)
	}
	if _, err := coreQ.CreateLegalEntity(ctx, ent.ID); err != nil {
		t.Fatalf("seedNaturalPersonOwnedBy: create legal_entity: %v", err)
	}
	if _, err := coreQ.CreateNaturalPerson(ctx, coredb.CreateNaturalPersonParams{EntityID: ent.ID}); err != nil {
		t.Fatalf("seedNaturalPersonOwnedBy: create natural_person: %v", err)
	}
	return ent.ID
}

// seedOrganization inserts entity -> legal_entity -> organization (legal_form
// "llc") and returns the entity's internal ID. The organization is created
// unowned; owner_id stays NULL.
func seedOrganization(t *testing.T, ctx context.Context, legalName string) int64 {
	t.Helper()
	return seedOrganizationOwned(t, ctx, legalName, pgtype.Int8{})
}

// seedOrganizationOwnedBy inserts an organization owned by owner (a user or
// legal entity) and returns the entity's internal ID.
func seedOrganizationOwnedBy(t *testing.T, ctx context.Context, legalName string, owner int64) int64 {
	t.Helper()
	return seedOrganizationOwned(t, ctx, legalName, pgtype.Int8{Int64: owner, Valid: true})
}

func seedOrganizationOwned(t *testing.T, ctx context.Context, legalName string, owner pgtype.Int8) int64 {
	t.Helper()
	typ, err := coreQ.GetTypeBySlug(ctx, "organization")
	if err != nil {
		t.Fatalf("seedOrganization: resolve type: %v", err)
	}
	ent, err := coreQ.CreateEntity(ctx, coredb.CreateEntityParams{FundamentalTypeID: typ.ID, OwnerID: owner})
	if err != nil {
		t.Fatalf("seedOrganization: create entity: %v", err)
	}
	if _, err := coreQ.CreateLegalEntity(ctx, ent.ID); err != nil {
		t.Fatalf("seedOrganization: create legal_entity: %v", err)
	}
	if _, err := coreQ.CreateOrganization(ctx, coredb.CreateOrganizationParams{EntityID: ent.ID, LegalName: legalName, LegalForm: "llc"}); err != nil {
		t.Fatalf("seedOrganization: create organization: %v", err)
	}
	return ent.ID
}

// seedServiceAccount inserts entity -> principal -> service_account owned by
// owner, plus the account's personal profile, and returns the account's entity
// ID. A service account must be owned by a user or legal entity other than
// itself, and the deferred profile invariant requires its one personal profile
// to be committed with it, so everything is written in one transaction.
func seedServiceAccount(t *testing.T, ctx context.Context, label string, owner int64) int64 {
	t.Helper()
	saType, err := coreQ.GetTypeBySlug(ctx, "service_account")
	if err != nil {
		t.Fatalf("seedServiceAccount: resolve type: %v", err)
	}
	profileType, err := coreQ.GetTypeBySlug(ctx, "profile")
	if err != nil {
		t.Fatalf("seedServiceAccount: resolve profile type: %v", err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("seedServiceAccount: begin: %v", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // no-op after a successful Commit
	q := coreQ.WithTx(tx)
	ownerID := pgtype.Int8{Int64: owner, Valid: true}
	ent, err := q.CreateEntity(ctx, coredb.CreateEntityParams{FundamentalTypeID: saType.ID, OwnerID: ownerID})
	if err != nil {
		t.Fatalf("seedServiceAccount: create entity: %v", err)
	}
	if _, err := q.CreatePrincipal(ctx, ent.ID); err != nil {
		t.Fatalf("seedServiceAccount: create principal: %v", err)
	}
	if _, err := q.CreateServiceAccount(ctx, coredb.CreateServiceAccountParams{EntityID: ent.ID, Label: label}); err != nil {
		t.Fatalf("seedServiceAccount: create service_account: %v", err)
	}
	pe, err := q.CreateEntity(ctx, coredb.CreateEntityParams{FundamentalTypeID: profileType.ID, OwnerID: ownerID})
	if err != nil {
		t.Fatalf("seedServiceAccount: create profile entity: %v", err)
	}
	now := time.Now()
	if _, err := q.CreateProfile(ctx, coredb.CreateProfileParams{
		EntityID: pe.ID, HolderID: ent.ID, Status: "active", Source: "manual", StartedAt: &now,
	}); err != nil {
		t.Fatalf("seedServiceAccount: create personal profile: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("seedServiceAccount: commit: %v", err)
	}
	return ent.ID
}

// seedGroupEntity inserts a bare entities row of the given (locally seeded)
// group type slug — authz_actor_group or authz_target_group — with no
// subtype table. This matches the real system, where these are full Entity
// rows (backed by authz_actor_groups / authz_target_groups CTI tables), but
// the generic access function only needs entities + type_is_or_descends_from.
func seedGroupEntity(t *testing.T, ctx context.Context, typeSlug string) int64 {
	t.Helper()
	typ, err := coreQ.GetTypeBySlug(ctx, typeSlug)
	if err != nil {
		t.Fatalf("seedGroupEntity(%s): resolve type: %v", typeSlug, err)
	}
	ent, err := coreQ.CreateEntity(ctx, coredb.CreateEntityParams{FundamentalTypeID: typ.ID})
	if err != nil {
		t.Fatalf("seedGroupEntity(%s): create entity: %v", typeSlug, err)
	}
	return ent.ID
}

// ---------------------------------------------------------------------------
// Grant seed helpers
// ---------------------------------------------------------------------------

// seedWildcardGrant inserts a wildcard grant (target_id IS NULL) for the
// given actor entity and testOpID.
func seedWildcardGrant(t *testing.T, ctx context.Context, actorEntityID int64) {
	t.Helper()
	const q = `INSERT INTO grants (actor_id, operation_id, target_id) VALUES ($1, $2, NULL)`
	if _, err := pool.Exec(ctx, q, actorEntityID, testOpID); err != nil {
		t.Fatalf("seedWildcardGrant: %v", err)
	}
}

// seedTargetChainGrant wires an actor -> actor-group -> grant -> target-group
// -> target chain: actorEntityID is added as a member of a fresh
// authz_actor_group, targetEntityID is added as a member of a fresh
// authz_target_group, and a grant links the two groups for testOpID. Returns
// the two group entity IDs (useful for debugging; most callers ignore them).
func seedTargetChainGrant(t *testing.T, ctx context.Context, actorEntityID, targetEntityID int64) (actorGroupID, targetGroupID int64) {
	t.Helper()
	actorGroupID = seedGroupEntity(t, ctx, "authz_actor_group")
	targetGroupID = seedGroupEntity(t, ctx, "authz_target_group")

	const addActor = `INSERT INTO authz_actor_group_members (group_id, member_id) VALUES ($1, $2)`
	if _, err := pool.Exec(ctx, addActor, actorGroupID, actorEntityID); err != nil {
		t.Fatalf("seedTargetChainGrant: add actor to group: %v", err)
	}

	const addTarget = `INSERT INTO authz_target_group_members (group_id, member_id) VALUES ($1, $2)`
	if _, err := pool.Exec(ctx, addTarget, targetGroupID, targetEntityID); err != nil {
		t.Fatalf("seedTargetChainGrant: add target to group: %v", err)
	}

	const grantSQL = `INSERT INTO grants (actor_id, operation_id, target_id) VALUES ($1, $2, $3)`
	if _, err := pool.Exec(ctx, grantSQL, actorGroupID, testOpID, targetGroupID); err != nil {
		t.Fatalf("seedTargetChainGrant: insert grant: %v", err)
	}
	return actorGroupID, targetGroupID
}

// ---------------------------------------------------------------------------
// Access-function query helper
// ---------------------------------------------------------------------------

// accessibleIDs executes accessible_<slug>_ids_for_actor(actorEntityID,
// {testOpID}) and returns the resulting entity IDs. slug is always one of the
// small fixed set of literals this file passes to setup.ApplyFuncs in
// TestMain — never caller/user-supplied input — so interpolating it into the
// function-name portion of the SQL text (identifiers cannot be bound
// parameters) does not admit injection; the actor ID and operation IDs are
// bound parameters.
func accessibleIDs(t *testing.T, ctx context.Context, slug string, actorEntityID int64) []int64 {
	t.Helper()
	return accessibleIDsFor(t, ctx, slug, actorEntityID, []int32{testOpID})
}

// accessibleIDsFor is accessibleIDs for an explicit p_op_ids array (for example
// authztest.OperationIDs("impersonate")).
func accessibleIDsFor(t *testing.T, ctx context.Context, slug string, actorEntityID int64, ops []int32) []int64 {
	t.Helper()
	q := fmt.Sprintf(`SELECT entity_id FROM accessible_%s_ids_for_actor($1, $2::int[])`, slug)
	rows, err := pool.Query(ctx, q, actorEntityID, ops)
	if err != nil {
		t.Fatalf("accessibleIDs(%s): query: %v", slug, err)
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("accessibleIDs(%s): scan: %v", slug, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("accessibleIDs(%s): rows: %v", slug, err)
	}
	return ids
}

// containsID reports whether ids contains want.
func containsID(ids []int64, want int64) bool {
	for _, id := range ids {
		if id == want {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Tests — one per slug, plus the cross-type isolation proof
// ---------------------------------------------------------------------------

func TestGrantVerification_NaturalPerson(t *testing.T) {
	ctx := context.Background()

	actorA := seedNaturalPerson(t, ctx)
	actorB := seedNaturalPerson(t, ctx)

	// Own arm: user A's personal profile sees the natural person user A owns,
	// not user B's. A self-owned natural person used as the actor is not a
	// profile, so it does not see even its own row.
	userA, profileA := seedUser(t, ctx)
	userB, _ := seedUser(t, ctx)
	personOfA := seedNaturalPersonOwnedBy(t, ctx, userA)
	personOfB := seedNaturalPersonOwnedBy(t, ctx, userB)
	ownIDs := accessibleIDs(t, ctx, "natural_person", profileA)
	if !containsID(ownIDs, personOfA) {
		t.Errorf("own arm: expected profile A (%d) to see user A's person %d; got %v", profileA, personOfA, ownIDs)
	}
	if containsID(ownIDs, personOfB) {
		t.Errorf("own arm: profile A must not see user B's person %d; got %v", personOfB, ownIDs)
	}
	if ids := accessibleIDs(t, ctx, "natural_person", actorA); containsID(ids, actorA) {
		t.Errorf("own arm: a non-profile actor (%d) must not see its own row; got %v", actorA, ids)
	}

	// Wildcard arm: a wildcard-grant holder sees every seeded natural_person
	// row, including ones seeded above.
	wildcardActor := seedNaturalPerson(t, ctx)
	seedWildcardGrant(t, ctx, wildcardActor)
	wildcardIDs := accessibleIDs(t, ctx, "natural_person", wildcardActor)
	for _, want := range []int64{actorA, actorB, wildcardActor} {
		if !containsID(wildcardIDs, want) {
			t.Errorf("wildcard arm: expected to see entity %d; got %v", want, wildcardIDs)
		}
	}

	// Target-chain arm: a non-owning, non-wildcard actor granted access via
	// an actor-group -> target-group -> entity chain sees exactly the
	// granted row and not an ungranted control row.
	chainActor := seedNaturalPerson(t, ctx)
	grantedTarget := seedNaturalPerson(t, ctx)
	ungrantedControl := seedNaturalPerson(t, ctx)
	seedTargetChainGrant(t, ctx, chainActor, grantedTarget)
	chainIDs := accessibleIDs(t, ctx, "natural_person", chainActor)
	if !containsID(chainIDs, grantedTarget) {
		t.Errorf("target-chain arm: expected to see granted target %d; got %v", grantedTarget, chainIDs)
	}
	if containsID(chainIDs, ungrantedControl) {
		t.Errorf("target-chain arm: must not see ungranted control %d; got %v", ungrantedControl, chainIDs)
	}
}

func TestGrantVerification_ServiceAccount(t *testing.T) {
	ctx := context.Background()

	// A service account cannot own anything (it is outside the owner domain),
	// so the own arm is exercised from the owning user's side: the user's
	// personal profile sees the service accounts the user owns, and not
	// another owner's.
	ownerA, profileA := seedUser(t, ctx)
	ownerB := seedNaturalPerson(t, ctx)
	saA := seedServiceAccount(t, ctx, "Service A", ownerA)
	saB := seedServiceAccount(t, ctx, "Service B", ownerB)

	// Own arm.
	ownIDs := accessibleIDs(t, ctx, "service_account", profileA)
	if !containsID(ownIDs, saA) {
		t.Errorf("own arm: expected owner A's profile (%d) to see its service account %d; got %v", profileA, saA, ownIDs)
	}
	if containsID(ownIDs, saB) {
		t.Errorf("own arm: owner A's profile must not see owner B's service account %d; got %v", saB, ownIDs)
	}

	// Wildcard arm.
	wildcardActor := seedNaturalPerson(t, ctx)
	seedWildcardGrant(t, ctx, wildcardActor)
	wildcardIDs := accessibleIDs(t, ctx, "service_account", wildcardActor)
	for _, want := range []int64{saA, saB} {
		if !containsID(wildcardIDs, want) {
			t.Errorf("wildcard arm: expected to see entity %d; got %v", want, wildcardIDs)
		}
	}

	// Target-chain arm.
	chainActor := seedNaturalPerson(t, ctx)
	grantedTarget := seedServiceAccount(t, ctx, "Granted Service", ownerB)
	ungrantedControl := seedServiceAccount(t, ctx, "Ungranted Service", ownerB)
	seedTargetChainGrant(t, ctx, chainActor, grantedTarget)
	chainIDs := accessibleIDs(t, ctx, "service_account", chainActor)
	if !containsID(chainIDs, grantedTarget) {
		t.Errorf("target-chain arm: expected to see granted target %d; got %v", grantedTarget, chainIDs)
	}
	if containsID(chainIDs, ungrantedControl) {
		t.Errorf("target-chain arm: must not see ungranted control %d; got %v", ungrantedControl, chainIDs)
	}
}

func TestGrantVerification_Organization(t *testing.T) {
	ctx := context.Background()

	orgA := seedOrganization(t, ctx, "Corp A")
	requester := seedNaturalPerson(t, ctx) // any actor entity; corp ownership is never set

	// Own arm invariant: no creation path ever sets a organization's owner_id
	// (the owns-itself trigger's predicate only matches natural_person /
	// service_account), so it stays NULL. A plain, non-wildcard, non-granted
	// actor must see NO organization rows — this is now a data-layer
	// invariant, verified here against a live query result rather than by
	// SQL-text inspection (see plan/notes/generic-generator-collapse.md).
	noAccessIDs := accessibleIDs(t, ctx, "organization", requester)
	if containsID(noAccessIDs, orgA) {
		t.Errorf("own arm: non-owning actor must not see organization %d; got %v", orgA, noAccessIDs)
	}

	// Wildcard arm.
	wildcardActor := seedNaturalPerson(t, ctx)
	seedWildcardGrant(t, ctx, wildcardActor)
	wildcardIDs := accessibleIDs(t, ctx, "organization", wildcardActor)
	if !containsID(wildcardIDs, orgA) {
		t.Errorf("wildcard arm: expected to see organization %d; got %v", orgA, wildcardIDs)
	}

	// Target-chain arm.
	chainActor := seedNaturalPerson(t, ctx)
	grantedOrg := seedOrganization(t, ctx, "Granted Corp")
	ungrantedOrg := seedOrganization(t, ctx, "Ungranted Corp")
	seedTargetChainGrant(t, ctx, chainActor, grantedOrg)
	chainIDs := accessibleIDs(t, ctx, "organization", chainActor)
	if !containsID(chainIDs, grantedOrg) {
		t.Errorf("target-chain arm: expected to see granted organization %d; got %v", grantedOrg, chainIDs)
	}
	if containsID(chainIDs, ungrantedOrg) {
		t.Errorf("target-chain arm: must not see ungranted organization %d; got %v", ungrantedOrg, chainIDs)
	}
}

func TestGrantVerification_LegalEntity(t *testing.T) {
	ctx := context.Background()

	// Own arm: legal_entity's own-arm is the union of natural_person and
	// organization rows owned by the actor's own subject, scoped by
	// type_is_or_descends_from(..., 'legal_entity'). actorNP is owned by the
	// user whose personal profile is the actor; orgA is never owned by anyone;
	// otherNP is a different, self-owned row.
	user, profile := seedUser(t, ctx)
	actorNP := seedNaturalPersonOwnedBy(t, ctx, user)
	otherNP := seedNaturalPerson(t, ctx)
	orgA := seedOrganization(t, ctx, "LE Corp A")

	ownIDs := accessibleIDs(t, ctx, "legal_entity", profile)
	if !containsID(ownIDs, actorNP) {
		t.Errorf("own arm: expected actor to see its user's natural_person row %d; got %v", actorNP, ownIDs)
	}
	if containsID(ownIDs, otherNP) {
		t.Errorf("own arm: must not see other actor's natural_person row %d; got %v", otherNP, ownIDs)
	}
	if containsID(ownIDs, orgA) {
		t.Errorf("own arm: must not see unowned organization %d; got %v", orgA, ownIDs)
	}

	// Wildcard arm: sees both natural_person and organization rows under
	// legal_entity — proves the dropped sub-type delegation is behaviorally
	// identical to the union the old delegation produced.
	wildcardActor := seedNaturalPerson(t, ctx)
	seedWildcardGrant(t, ctx, wildcardActor)
	wildcardIDs := accessibleIDs(t, ctx, "legal_entity", wildcardActor)
	for _, want := range []int64{actorNP, otherNP, orgA} {
		if !containsID(wildcardIDs, want) {
			t.Errorf("wildcard arm: expected to see legal_entity row %d; got %v", want, wildcardIDs)
		}
	}

	// Target-chain arm, exercised against a organization target — proves the
	// chain works across concrete sub-types via the single generic
	// legal_entity predicate (no per-subtype delegation).
	chainActor := seedNaturalPerson(t, ctx)
	grantedOrg := seedOrganization(t, ctx, "LE Granted Corp")
	ungrantedOrg := seedOrganization(t, ctx, "LE Ungranted Corp")
	seedTargetChainGrant(t, ctx, chainActor, grantedOrg)
	chainIDs := accessibleIDs(t, ctx, "legal_entity", chainActor)
	if !containsID(chainIDs, grantedOrg) {
		t.Errorf("target-chain arm: expected to see granted organization %d; got %v", grantedOrg, chainIDs)
	}
	if containsID(chainIDs, ungrantedOrg) {
		t.Errorf("target-chain arm: must not see ungranted organization %d; got %v", ungrantedOrg, chainIDs)
	}
}

func TestGrantVerification_AuthzActorGroup(t *testing.T) {
	ctx := context.Background()

	groupA := seedGroupEntity(t, ctx, "authz_actor_group")
	requester := seedNaturalPerson(t, ctx)

	// Own arm invariant: authz_actor_group is an administrative object. A
	// group created through mod-authz is owned by its creator's ownership
	// subject; seedGroupEntity inserts the group directly with a NULL
	// owner_id, so it stays NULL. A plain, non-wildcard, non-granted actor
	// must see no authz_actor_group rows.
	noAccessIDs := accessibleIDs(t, ctx, "authz_actor_group", requester)
	if containsID(noAccessIDs, groupA) {
		t.Errorf("own arm: non-owning actor must not see authz_actor_group %d; got %v", groupA, noAccessIDs)
	}

	// Wildcard arm.
	wildcardActor := seedNaturalPerson(t, ctx)
	seedWildcardGrant(t, ctx, wildcardActor)
	wildcardIDs := accessibleIDs(t, ctx, "authz_actor_group", wildcardActor)
	if !containsID(wildcardIDs, groupA) {
		t.Errorf("wildcard arm: expected to see authz_actor_group %d; got %v", groupA, wildcardIDs)
	}

	// Target-chain arm.
	chainActor := seedNaturalPerson(t, ctx)
	grantedGroup := seedGroupEntity(t, ctx, "authz_actor_group")
	ungrantedGroup := seedGroupEntity(t, ctx, "authz_actor_group")
	seedTargetChainGrant(t, ctx, chainActor, grantedGroup)
	chainIDs := accessibleIDs(t, ctx, "authz_actor_group", chainActor)
	if !containsID(chainIDs, grantedGroup) {
		t.Errorf("target-chain arm: expected to see granted authz_actor_group %d; got %v", grantedGroup, chainIDs)
	}
	if containsID(chainIDs, ungrantedGroup) {
		t.Errorf("target-chain arm: must not see ungranted authz_actor_group %d; got %v", ungrantedGroup, chainIDs)
	}
}

func TestGrantVerification_AuthzTargetGroup(t *testing.T) {
	ctx := context.Background()

	groupA := seedGroupEntity(t, ctx, "authz_target_group")
	requester := seedNaturalPerson(t, ctx)

	// Own arm invariant: same "no own access" reasoning as authz_actor_group.
	noAccessIDs := accessibleIDs(t, ctx, "authz_target_group", requester)
	if containsID(noAccessIDs, groupA) {
		t.Errorf("own arm: non-owning actor must not see authz_target_group %d; got %v", groupA, noAccessIDs)
	}

	// Wildcard arm.
	wildcardActor := seedNaturalPerson(t, ctx)
	seedWildcardGrant(t, ctx, wildcardActor)
	wildcardIDs := accessibleIDs(t, ctx, "authz_target_group", wildcardActor)
	if !containsID(wildcardIDs, groupA) {
		t.Errorf("wildcard arm: expected to see authz_target_group %d; got %v", groupA, wildcardIDs)
	}

	// Target-chain arm.
	chainActor := seedNaturalPerson(t, ctx)
	grantedGroup := seedGroupEntity(t, ctx, "authz_target_group")
	ungrantedGroup := seedGroupEntity(t, ctx, "authz_target_group")
	seedTargetChainGrant(t, ctx, chainActor, grantedGroup)
	chainIDs := accessibleIDs(t, ctx, "authz_target_group", chainActor)
	if !containsID(chainIDs, grantedGroup) {
		t.Errorf("target-chain arm: expected to see granted authz_target_group %d; got %v", grantedGroup, chainIDs)
	}
	if containsID(chainIDs, ungrantedGroup) {
		t.Errorf("target-chain arm: must not see ungranted authz_target_group %d; got %v", ungrantedGroup, chainIDs)
	}
}

// TestGrantVerification_CrossTypeIsolation is the one non-obvious correctness
// requirement flagged in plan/notes/generic-generator-collapse.md: the
// type_is_or_descends_from(...) predicate must appear on EVERY arm, including
// the own-arm. Without it, an actor's own-arm match on one type could leak
// into another type's access function purely because they share the same
// owner_id column. This is the assertion that would fail if that predicate
// were missing from the own arm.
func TestGrantVerification_CrossTypeIsolation(t *testing.T) {
	ctx := context.Background()

	user, actor := seedUser(t, ctx)
	actorNP := seedNaturalPersonOwnedBy(t, ctx, user) // owned by the actor's own subject
	orgEntity := seedOrganization(t, ctx, "Isolation Corp")

	orgIDs := accessibleIDs(t, ctx, "organization", actor)
	if containsID(orgIDs, actorNP) {
		t.Errorf("cross-type isolation: actor's own natural_person entity %d leaked into organization access; got %v", actorNP, orgIDs)
	}

	npIDs := accessibleIDs(t, ctx, "natural_person", actor)
	if !containsID(npIDs, actorNP) {
		t.Errorf("cross-type isolation: expected actor to see its own natural_person row %d; got %v", actorNP, npIDs)
	}
	if containsID(npIDs, orgEntity) {
		t.Errorf("cross-type isolation: organization entity %d leaked into natural_person access; got %v", orgEntity, npIDs)
	}

	// Own arm: a user's rows of one type never appear in another type's
	// function, whichever type is requested.
	t.Run("own arm stays type-scoped", func(t *testing.T) {
		user, profile := seedUser(t, ctx)
		np := seedNaturalPersonOwnedBy(t, ctx, user)
		org := seedOrganizationOwnedBy(t, ctx, "Isolation Own Org", user)
		sa := seedServiceAccount(t, ctx, "isolation-own-sa", user)
		assertIDSet(t, "natural_person", accessibleIDs(t, ctx, "natural_person", profile), []int64{np})
		assertIDSet(t, "organization", accessibleIDs(t, ctx, "organization", profile), []int64{org})
		assertIDSet(t, "service_account", accessibleIDs(t, ctx, "service_account", profile), []int64{sa})
		assertIDSet(t, "legal_entity", accessibleIDs(t, ctx, "legal_entity", profile), []int64{np, org})
		assertIDSet(t, "authz_actor_group", accessibleIDs(t, ctx, "authz_actor_group", profile), nil)
	})

	// Owned-scope arm: an owner's rows of one type never appear in another
	// type's function, for a type-narrowed grant and for an untyped one.
	t.Run("owned-scope arm stays type-scoped", func(t *testing.T) {
		owner := seedOrganization(t, ctx, "Isolation Owned Owner")
		np := seedNaturalPersonOwnedBy(t, ctx, owner)
		org := seedOrganizationOwnedBy(t, ctx, "Isolation Owned Org", owner)
		sa := seedServiceAccount(t, ctx, "isolation-owned-sa", owner)
		group := seedGroupEntityOwnedBy(t, ctx, "authz_actor_group", owner)

		_, narrow := seedUser(t, ctx)
		if err := authztest.GrantOwned(ctx, pool, narrow, testOpID, owner, ptr(typeIDOf(t, ctx, "organization")), false); err != nil {
			t.Fatal(err)
		}
		assertIDSet(t, "narrow/organization", accessibleIDs(t, ctx, "organization", narrow), []int64{org})
		assertIDSet(t, "narrow/natural_person", accessibleIDs(t, ctx, "natural_person", narrow), nil)
		assertIDSet(t, "narrow/service_account", accessibleIDs(t, ctx, "service_account", narrow), nil)
		assertIDSet(t, "narrow/authz_actor_group", accessibleIDs(t, ctx, "authz_actor_group", narrow), nil)

		_, wide := seedUser(t, ctx)
		if err := authztest.GrantOwned(ctx, pool, wide, testOpID, owner, nil, false); err != nil {
			t.Fatal(err)
		}
		assertIDSet(t, "untyped/natural_person", accessibleIDs(t, ctx, "natural_person", wide), []int64{np})
		assertIDSet(t, "untyped/organization", accessibleIDs(t, ctx, "organization", wide), []int64{org})
		assertIDSet(t, "untyped/service_account", accessibleIDs(t, ctx, "service_account", wide), []int64{sa})
		assertIDSet(t, "untyped/authz_actor_group", accessibleIDs(t, ctx, "authz_actor_group", wide), []int64{group})
		assertIDSet(t, "untyped/authz_target_group", accessibleIDs(t, ctx, "authz_target_group", wide), nil)
		assertIDSet(t, "untyped/legal_entity", accessibleIDs(t, ctx, "legal_entity", wide), []int64{np, org})
	})
}

// ---------------------------------------------------------------------------
// Instance semantics (a grant on a type's entity covers exactly that type's
// instances, never type entities)
// ---------------------------------------------------------------------------

// typeEntityID returns the entity id that represents the type with the given
// slug (types.entity_id). Raw SQL through pool; nothing is added to
// coredb.Querier.
func typeEntityID(t *testing.T, ctx context.Context, slug string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(ctx, `SELECT entity_id FROM types WHERE slug = $1`, slug).Scan(&id); err != nil {
		t.Fatalf("typeEntityID(%s): %v", slug, err)
	}
	return id
}

// grantDirect inserts a grant of testOpID on target (an entity or a target
// group) held directly by holder (an actor or an actor group).
func grantDirect(t *testing.T, ctx context.Context, holder, target int64) {
	t.Helper()
	const q = `INSERT INTO grants (actor_id, operation_id, target_id) VALUES ($1, $2, $3)`
	if _, err := pool.Exec(ctx, q, holder, testOpID, target); err != nil {
		t.Fatalf("grantDirect: %v", err)
	}
}

// seedTargetGroupOf creates a fresh authz_target_group holding exactly the
// given members and returns its entity id. Callers keep groups kind-pure:
// only type entities, or only instance entities (groups of groups included).
func seedTargetGroupOf(t *testing.T, ctx context.Context, members ...int64) int64 {
	t.Helper()
	group := seedGroupEntity(t, ctx, "authz_target_group")
	const q = `INSERT INTO authz_target_group_members (group_id, member_id) VALUES ($1, $2)`
	for _, m := range members {
		if _, err := pool.Exec(ctx, q, group, m); err != nil {
			t.Fatalf("seedTargetGroupOf: add member %d: %v", m, err)
		}
	}
	return group
}

// instanceIDsOfType returns every entity whose fundamental type is exactly the
// given slug (including entities of other users' tests), ordered by id.
func instanceIDsOfType(t *testing.T, ctx context.Context, slug string) []int64 {
	t.Helper()
	return queryIDs(t, ctx, `SELECT e.id FROM entities e JOIN types t ON t.id = e.fundamental_type_id WHERE t.slug = $1 ORDER BY e.id`, slug)
}

func queryIDs(t *testing.T, ctx context.Context, q string, args ...any) []int64 {
	t.Helper()
	rows, err := pool.Query(ctx, q, args...)
	if err != nil {
		t.Fatalf("queryIDs: %v", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("queryIDs: scan: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("queryIDs: rows: %v", err)
	}
	return ids
}

// sameIDSet reports whether a and b hold the same ids, ignoring order and
// duplicates.
func sameIDSet(a, b []int64) bool {
	as, bs := map[int64]bool{}, map[int64]bool{}
	for _, v := range a {
		as[v] = true
	}
	for _, v := range b {
		bs[v] = true
	}
	if len(as) != len(bs) {
		return false
	}
	for v := range as {
		if !bs[v] {
			return false
		}
	}
	return true
}

// assertIDSet fails unless got is exactly the set want.
func assertIDSet(t *testing.T, label string, got, want []int64) {
	t.Helper()
	if !sameIDSet(got, want) {
		t.Errorf("%s: got %v, want exactly %v", label, got, want)
	}
}

func TestGrantVerification_TypeGrantInstanceSemantics(t *testing.T) {
	ctx := context.Background()
	orgType := typeEntityID(t, ctx, "organization")
	leType := typeEntityID(t, ctx, "legal_entity")
	sentinel := typeEntityID(t, ctx, "type")

	t.Run("direct grant on organization type entity", func(t *testing.T) {
		actor := seedNaturalPerson(t, ctx)
		otherNP := seedNaturalPerson(t, ctx)
		seedOrganization(t, ctx, "Inst Corp 1")
		grantDirect(t, ctx, actor, orgType)
		// Created after the grant: still covered.
		seedOrganization(t, ctx, "Inst Corp 2")

		corps := instanceIDsOfType(t, ctx, "organization")
		assertIDSet(t, "organization", accessibleIDs(t, ctx, "organization", actor), corps)

		// The actor is a self-owned natural person, not a profile, so the own
		// arm lists nothing: not even its own row.
		np := accessibleIDs(t, ctx, "natural_person", actor)
		assertIDSet(t, "natural_person (nothing)", np, nil)
		if containsID(np, otherNP) {
			t.Errorf("natural_person: must not list other natural_person %d", otherNP)
		}

		le := accessibleIDs(t, ctx, "legal_entity", actor)
		assertIDSet(t, "legal_entity (organizations only)", le, corps)

		// Direct arm: the granted type entity itself is listed under slug
		// type, and no other type entity is.
		assertIDSet(t, "type (direct arm only)", accessibleIDs(t, ctx, "type", actor), []int64{orgType})
	})

	t.Run("grant on legal_entity type entity is exact-type only", func(t *testing.T) {
		actor := seedNaturalPerson(t, ctx)
		corp := seedOrganization(t, ctx, "Inst Corp LE")
		grantDirect(t, ctx, actor, leType)
		if ids := accessibleIDs(t, ctx, "organization", actor); containsID(ids, corp) || len(ids) != 0 {
			t.Errorf("organization: legal_entity grant must list no organization; got %v", ids)
		}
		// No concrete instance has fundamental type legal_entity, and the
		// non-profile actor gets no own-arm rows.
		assertIDSet(t, "legal_entity", accessibleIDs(t, ctx, "legal_entity", actor), nil)
	})

	t.Run("type-only target group", func(t *testing.T) {
		actor := seedNaturalPerson(t, ctx)
		seedOrganization(t, ctx, "Inst Corp G")
		group := seedTargetGroupOf(t, ctx, orgType)
		grantDirect(t, ctx, actor, group)
		assertIDSet(t, "organization", accessibleIDs(t, ctx, "organization", actor), instanceIDsOfType(t, ctx, "organization"))
	})

	t.Run("nested type-only target group", func(t *testing.T) {
		actor := seedNaturalPerson(t, ctx)
		seedOrganization(t, ctx, "Inst Corp N")
		inner := seedTargetGroupOf(t, ctx, orgType)
		outer := seedTargetGroupOf(t, ctx, inner)
		grantDirect(t, ctx, actor, outer)
		assertIDSet(t, "organization", accessibleIDs(t, ctx, "organization", actor), instanceIDsOfType(t, ctx, "organization"))
	})

	t.Run("grant held by an actor group", func(t *testing.T) {
		actor := seedNaturalPerson(t, ctx)
		seedOrganization(t, ctx, "Inst Corp AG")
		actorGroup := seedGroupEntity(t, ctx, "authz_actor_group")
		if _, err := pool.Exec(ctx, `INSERT INTO authz_actor_group_members (group_id, member_id) VALUES ($1, $2)`, actorGroup, actor); err != nil {
			t.Fatalf("add actor to group: %v", err)
		}
		grantDirect(t, ctx, actorGroup, orgType)
		assertIDSet(t, "organization", accessibleIDs(t, ctx, "organization", actor), instanceIDsOfType(t, ctx, "organization"))
	})

	t.Run("operation not in queried op ids", func(t *testing.T) {
		actor := seedNaturalPerson(t, ctx)
		corp := seedOrganization(t, ctx, "Inst Corp Op")
		const q = `INSERT INTO grants (actor_id, operation_id, target_id) VALUES ($1, $2, $3)`
		if _, err := pool.Exec(ctx, q, actor, testOpID+1, orgType); err != nil {
			t.Fatalf("insert grant: %v", err)
		}
		if ids := accessibleIDs(t, ctx, "organization", actor); containsID(ids, corp) || len(ids) != 0 {
			t.Errorf("organization: grant for another operation must list nothing; got %v", ids)
		}
	})

	t.Run("grant on sentinel type entity never lists type entities", func(t *testing.T) {
		actor := seedNaturalPerson(t, ctx)
		grantDirect(t, ctx, actor, sentinel)
		got := accessibleIDs(t, ctx, "type", actor)
		assertIDSet(t, "type (direct arm only)", got, []int64{sentinel})
		if containsID(got, orgType) {
			t.Errorf("type: sentinel grant leaked organization's type entity %d", orgType)
		}
		// Every type entity is an instance of the sentinel type; none may be
		// reachable through the instance arm.
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM types`).Scan(&n); err != nil || n < 2 {
			t.Fatalf("count types: n=%d err=%v", n, err)
		}
		if len(got) != 1 {
			t.Errorf("type: expected exactly the sentinel entity among %d types; got %v", n, got)
		}
	})

	t.Run("no grants", func(t *testing.T) {
		actor := seedNaturalPerson(t, ctx)
		seedOrganization(t, ctx, "Inst Corp None")
		if ids := accessibleIDs(t, ctx, "organization", actor); len(ids) != 0 {
			t.Errorf("organization: actor with no grants must list nothing; got %v", ids)
		}
	})

	t.Run("join goes through types.entity_id, not types.id", func(t *testing.T) {
		const slug = "p9_instance_probe_type"
		// Advance the entities sequence so the new type's entity id differs
		// from its types.id.
		if _, err := pool.Exec(ctx, `SELECT setval(pg_get_serial_sequence('entities', 'id'), nextval(pg_get_serial_sequence('entities', 'id')) + 1000)`); err != nil {
			t.Fatalf("advance entities sequence: %v", err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO types (slug, parent_id, concrete, name, description)
SELECT $1, id, true, 'P9 probe', 'test-only concrete type' FROM types WHERE slug = 'entity'
ON CONFLICT (slug) DO NOTHING`, slug); err != nil {
			t.Fatalf("register probe type: %v", err)
		}
		var typeID, probeEntity int64
		if err := pool.QueryRow(ctx, `SELECT id, entity_id FROM types WHERE slug = $1`, slug).Scan(&typeID, &probeEntity); err != nil {
			t.Fatalf("read probe type: %v", err)
		}
		if typeID == probeEntity {
			t.Fatalf("test setup: types.id and types.entity_id must differ; both %d", typeID)
		}
		if err := setup.ApplyFuncs(ctx, pool, setup.NewGrantTableGenerator(), []string{slug}); err != nil {
			t.Fatalf("apply probe function: %v", err)
		}
		typ, err := coreQ.GetTypeBySlug(ctx, slug)
		if err != nil {
			t.Fatalf("resolve probe type: %v", err)
		}
		inst, err := coreQ.CreateEntity(ctx, coredb.CreateEntityParams{FundamentalTypeID: typ.ID})
		if err != nil {
			t.Fatalf("create probe instance: %v", err)
		}

		actor := seedNaturalPerson(t, ctx)
		grantDirect(t, ctx, actor, probeEntity)
		got := accessibleIDs(t, ctx, slug, actor)
		assertIDSet(t, "probe type", got, []int64{inst.ID})
		// An entity whose entities.id equals the probe's types.id exists and
		// must not be listed.
		if containsID(got, typeID) {
			t.Errorf("probe type: entity %d (== types.id) must not be listed", typeID)
		}

		// A holder of a grant on the entity whose id equals the probe's
		// types.id must not get the probe instance: a join on types.id would
		// wrongly match it.
		decoyHolder := seedNaturalPerson(t, ctx)
		grantDirect(t, ctx, decoyHolder, typeID)
		if ids := accessibleIDs(t, ctx, slug, decoyHolder); len(ids) != 0 {
			t.Errorf("probe type: grant on entity %d (== types.id) must not list instances; got %v", typeID, ids)
		}
	})
}

// ---------------------------------------------------------------------------
// Owned-scope arm, scope filter, own arm and the impersonate rule
// ---------------------------------------------------------------------------

func ptr[T any](v T) *T { return &v }

// typeIDOf returns types.id for slug.
func typeIDOf(t *testing.T, ctx context.Context, slug string) int64 {
	t.Helper()
	typ, err := coreQ.GetTypeBySlug(ctx, slug)
	if err != nil {
		t.Fatalf("typeIDOf(%s): %v", slug, err)
	}
	return typ.ID
}

// seedGroupEntityOwnedBy inserts a bare entities row of the given group type
// slug owned by owner (a user or legal entity).
func seedGroupEntityOwnedBy(t *testing.T, ctx context.Context, typeSlug string, owner int64) int64 {
	t.Helper()
	return seedOwnedEntity(t, ctx, typeSlug, owner)
}

// seedOwnedEntity inserts a bare entities row (no subtype table) of the
// given type slug owned by owner and returns its id. The generated functions
// only read entities, so this is enough for a type with no subtype table.
func seedOwnedEntity(t *testing.T, ctx context.Context, typeSlug string, owner int64) int64 {
	t.Helper()
	ent, err := coreQ.CreateEntity(ctx, coredb.CreateEntityParams{
		FundamentalTypeID: typeIDOf(t, ctx, typeSlug),
		OwnerID:           pgtype.Int8{Int64: owner, Valid: true},
	})
	if err != nil {
		t.Fatalf("seedOwnedEntity(%s, owner %d): %v", typeSlug, owner, err)
	}
	return ent.ID
}

// registerChildType registers a test-only concrete type slug under the parent
// type slug and installs its access function, so the owned-scope subtype
// match can be exercised on a type that is not in the legal_entity branch.
func registerChildType(t *testing.T, ctx context.Context, slug, parent string) {
	t.Helper()
	if _, err := pool.Exec(ctx, `INSERT INTO types (slug, parent_id, concrete, name, description)
SELECT $1, id, true, $2, 'test-only child type' FROM types WHERE slug = $3
ON CONFLICT (slug) DO NOTHING`, slug, "Owned probe "+slug, parent); err != nil {
		t.Fatalf("registerChildType(%s under %s): %v", slug, parent, err)
	}
	if err := setup.ApplyFuncs(ctx, pool, setup.NewGrantTableGenerator(), []string{slug}); err != nil {
		t.Fatalf("registerChildType(%s): apply function: %v", slug, err)
	}
}

// newHolder seeds a user and returns its personal profile: an actor with no
// grants, owning nothing.
func newHolder(t *testing.T, ctx context.Context) int64 {
	t.Helper()
	_, profile := seedUser(t, ctx)
	return profile
}

func grantOwnedTo(t *testing.T, ctx context.Context, holder int64, opID int32, owner int64, targetTypeID *int64, includeSubtypes bool) {
	t.Helper()
	if err := authztest.GrantOwned(ctx, pool, holder, opID, owner, targetTypeID, includeSubtypes); err != nil {
		t.Fatalf("GrantOwned: %v", err)
	}
}

// TestOwnedScope_ExactMatch: an owned-scope grant with target_type_id = T lists
// rows of exactly type T owned by the grant's owner.
func TestOwnedScope_ExactMatch(t *testing.T) {
	ctx := context.Background()
	npType := typeIDOf(t, ctx, "natural_person")
	leType := typeIDOf(t, ctx, "legal_entity")

	t.Run("lists the exact type owned by the owner and nothing else", func(t *testing.T) {
		owner := seedOrganization(t, ctx, "Exact Owner")
		other := seedOrganization(t, ctx, "Exact Other Owner")
		npOwned := seedNaturalPersonOwnedBy(t, ctx, owner)
		seedNaturalPersonOwnedBy(t, ctx, other)             // type T, another owner
		seedOrganizationOwnedBy(t, ctx, "Exact Org", owner) // sibling subtype, same owner
		seedServiceAccount(t, ctx, "exact-sa", owner)       // unrelated type, same owner
		holder := newHolder(t, ctx)
		grantOwnedTo(t, ctx, holder, testOpID, owner, &npType, false)

		assertIDSet(t, "natural_person", accessibleIDs(t, ctx, "natural_person", holder), []int64{npOwned})
		assertIDSet(t, "legal_entity (np row only)", accessibleIDs(t, ctx, "legal_entity", holder), []int64{npOwned})
		assertIDSet(t, "organization (not T)", accessibleIDs(t, ctx, "organization", holder), nil)
		assertIDSet(t, "service_account (unrelated)", accessibleIDs(t, ctx, "service_account", holder), nil)
	})

	t.Run("a grant on an ancestor type matches no subtype row without include_subtypes", func(t *testing.T) {
		owner := seedOrganization(t, ctx, "Exact Ancestor Owner")
		seedNaturalPersonOwnedBy(t, ctx, owner)
		seedOrganizationOwnedBy(t, ctx, "Exact Ancestor Org", owner)
		holder := newHolder(t, ctx)
		grantOwnedTo(t, ctx, holder, testOpID, owner, &leType, false)

		for _, slug := range []string{"legal_entity", "natural_person", "organization"} {
			assertIDSet(t, slug, accessibleIDs(t, ctx, slug, holder), nil)
		}
	})

	t.Run("a test-only child type is not matched by a grant on its parent", func(t *testing.T) {
		const child = "owned_exact_child"
		registerChildType(t, ctx, child, "natural_person")
		owner := seedOrganization(t, ctx, "Exact Child Owner")
		parentRow := seedNaturalPersonOwnedBy(t, ctx, owner)
		childRow := seedOwnedEntity(t, ctx, child, owner)
		holder := newHolder(t, ctx)
		grantOwnedTo(t, ctx, holder, testOpID, owner, &npType, false)

		got := accessibleIDs(t, ctx, "natural_person", holder)
		assertIDSet(t, "natural_person", got, []int64{parentRow})
		if containsID(got, childRow) {
			t.Errorf("exact match listed the subtype row %d", childRow)
		}
		assertIDSet(t, child, accessibleIDs(t, ctx, child, holder), nil)
	})

	t.Run("a grant for another operation lists nothing", func(t *testing.T) {
		owner := seedOrganization(t, ctx, "Exact Op Owner")
		seedNaturalPersonOwnedBy(t, ctx, owner)
		holder := newHolder(t, ctx)
		grantOwnedTo(t, ctx, holder, authztest.OpRead, owner, &npType, false)

		assertIDSet(t, "create ops", accessibleIDsFor(t, ctx, "natural_person", holder, authztest.OperationIDs("create")), nil)
		if got := accessibleIDsFor(t, ctx, "natural_person", holder, authztest.OperationIDs("read")); len(got) != 1 {
			t.Errorf("read ops: want the owned natural_person, got %v", got)
		}
	})
}

// TestOwnedScope_SubtypeMatch: include_subtypes widens the match to the
// descendants of target_type_id, and a NULL target_type_id lists every type the
// function scopes to.
func TestOwnedScope_SubtypeMatch(t *testing.T) {
	ctx := context.Background()
	npType := typeIDOf(t, ctx, "natural_person")
	leType := typeIDOf(t, ctx, "legal_entity")

	t.Run("legal_entity branch with include_subtypes", func(t *testing.T) {
		owner := seedOrganization(t, ctx, "Subtype Owner")
		other := seedOrganization(t, ctx, "Subtype Other Owner")
		np := seedNaturalPersonOwnedBy(t, ctx, owner)
		org := seedOrganizationOwnedBy(t, ctx, "Subtype Org", owner)
		seedNaturalPersonOwnedBy(t, ctx, other)
		seedServiceAccount(t, ctx, "subtype-sa", owner)
		holder := newHolder(t, ctx)
		grantOwnedTo(t, ctx, holder, testOpID, owner, &leType, true)

		assertIDSet(t, "legal_entity", accessibleIDs(t, ctx, "legal_entity", holder), []int64{np, org})
		assertIDSet(t, "natural_person", accessibleIDs(t, ctx, "natural_person", holder), []int64{np})
		assertIDSet(t, "organization", accessibleIDs(t, ctx, "organization", holder), []int64{org})
		assertIDSet(t, "service_account (not a legal_entity)", accessibleIDs(t, ctx, "service_account", holder), nil)
	})

	t.Run("test-only child type with include_subtypes", func(t *testing.T) {
		const child = "owned_subtype_child"
		registerChildType(t, ctx, child, "natural_person")
		owner := seedOrganization(t, ctx, "Subtype Child Owner")
		other := seedOrganization(t, ctx, "Subtype Child Other")
		parentRow := seedNaturalPersonOwnedBy(t, ctx, owner)
		childRow := seedOwnedEntity(t, ctx, child, owner)
		seedOwnedEntity(t, ctx, child, other)
		holder := newHolder(t, ctx)
		grantOwnedTo(t, ctx, holder, testOpID, owner, &npType, true)

		assertIDSet(t, "natural_person", accessibleIDs(t, ctx, "natural_person", holder), []int64{parentRow, childRow})
		assertIDSet(t, child, accessibleIDs(t, ctx, child, holder), []int64{childRow})
		assertIDSet(t, "organization (sibling of np)", accessibleIDs(t, ctx, "organization", holder), nil)
	})

	t.Run("NULL target type lists every type the function scopes to", func(t *testing.T) {
		owner := seedOrganization(t, ctx, "Null Type Owner")
		other := seedOrganization(t, ctx, "Null Type Other")
		np := seedNaturalPersonOwnedBy(t, ctx, owner)
		org := seedOrganizationOwnedBy(t, ctx, "Null Type Org", owner)
		sa := seedServiceAccount(t, ctx, "null-type-sa", owner)
		seedNaturalPersonOwnedBy(t, ctx, other)
		seedOrganizationOwnedBy(t, ctx, "Null Type Other Org", other)
		holder := newHolder(t, ctx)
		// include_subtypes is irrelevant to a NULL target type.
		grantOwnedTo(t, ctx, holder, testOpID, owner, nil, false)

		assertIDSet(t, "natural_person", accessibleIDs(t, ctx, "natural_person", holder), []int64{np})
		assertIDSet(t, "organization", accessibleIDs(t, ctx, "organization", holder), []int64{org})
		assertIDSet(t, "service_account", accessibleIDs(t, ctx, "service_account", holder), []int64{sa})
		assertIDSet(t, "legal_entity", accessibleIDs(t, ctx, "legal_entity", holder), []int64{np, org})
	})
}

// TestOwnedScope_SelfOwnedOwnerExcluded: an owned-scope grant on a self-owned
// user U never lists U's own row (a user owns itself), untyped or typed with
// include_subtypes, while the rows U owns are still listed.
func TestOwnedScope_SelfOwnedOwnerExcluded(t *testing.T) {
	ctx := context.Background()
	userType := typeIDOf(t, ctx, "user")
	leType := typeIDOf(t, ctx, "legal_entity")

	cases := []struct {
		name            string
		targetTypeID    *int64
		includeSubtypes bool
	}{
		{"untyped", nil, false},
		{"typed user exact", &userType, false},
		{"typed user with include_subtypes", &userType, true},
		{"typed legal_entity with include_subtypes", &leType, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			u, _ := seedUser(t, ctx)
			owned := seedNaturalPersonOwnedBy(t, ctx, u)
			holder := newHolder(t, ctx)
			grantOwnedTo(t, ctx, holder, testOpID, u, c.targetTypeID, c.includeSubtypes)

			if got := accessibleIDs(t, ctx, "user", holder); containsID(got, u) {
				t.Errorf("owned-scope grant on user %d listed the owner's own row: %v", u, got)
			}
			if c.targetTypeID == nil || *c.targetTypeID == leType {
				assertIDSet(t, "natural_person", accessibleIDs(t, ctx, "natural_person", holder), []int64{owned})
			}
		})
	}
}

// TestOwnedScope_ScopeFilter: an owned-scope grant on a party P is never an
// entity grant on P, a wildcard, or a type-entity grant, and an actor group's
// owned-scope grant applies to its members.
func TestOwnedScope_ScopeFilter(t *testing.T) {
	ctx := context.Background()

	t.Run("never lists the owner's own record", func(t *testing.T) {
		owner := seedOrganization(t, ctx, "Filter Party")
		owned := seedOrganizationOwnedBy(t, ctx, "Filter Owned Org", owner)
		holder := newHolder(t, ctx)
		grantOwnedTo(t, ctx, holder, testOpID, owner, nil, false)

		got := accessibleIDs(t, ctx, "organization", holder)
		assertIDSet(t, "organization", got, []int64{owned})
		if containsID(got, owner) {
			t.Errorf("owned-scope grant on %d listed the owner's own record", owner)
		}
		assertIDSet(t, "legal_entity", accessibleIDs(t, ctx, "legal_entity", holder), []int64{owned})
	})

	t.Run("never acts as a wildcard grant", func(t *testing.T) {
		owner := seedOrganization(t, ctx, "Filter Wildcard Party")
		seedNaturalPersonOwnedBy(t, ctx, owner)
		unrelated := seedOrganization(t, ctx, "Filter Unrelated Org")
		unrelatedNP := seedNaturalPersonOwnedBy(t, ctx, seedOrganization(t, ctx, "Filter Unrelated Owner"))
		holder := newHolder(t, ctx)
		grantOwnedTo(t, ctx, holder, testOpID, owner, nil, true)

		if got := accessibleIDs(t, ctx, "organization", holder); containsID(got, unrelated) {
			t.Errorf("owned-scope grant acted as a wildcard: listed unrelated organization %d", unrelated)
		}
		if got := accessibleIDs(t, ctx, "natural_person", holder); containsID(got, unrelatedNP) {
			t.Errorf("owned-scope grant acted as a wildcard: listed unrelated natural_person %d", unrelatedNP)
		}
	})

	t.Run("never acts as a type-entity grant", func(t *testing.T) {
		orgTypeEntity := typeEntityID(t, ctx, "organization")
		unowned := seedOrganization(t, ctx, "Filter Type Entity Org")
		holder := newHolder(t, ctx)
		// An owned-scope grant whose "owner" is a type entity: were the scope
		// ignored, this would be an instance grant over every organization.
		grantOwnedTo(t, ctx, holder, testOpID, orgTypeEntity, nil, false)

		if got := accessibleIDs(t, ctx, "organization", holder); containsID(got, unowned) || len(got) != 0 {
			t.Errorf("owned-scope grant on a type entity acted as a type-entity grant: %v", got)
		}
		assertIDSet(t, "type", accessibleIDs(t, ctx, "type", holder), nil)
	})

	t.Run("held by an actor group applies to its members through the actor chain", func(t *testing.T) {
		owner := seedOrganization(t, ctx, "Filter Group Owner")
		np := seedNaturalPersonOwnedBy(t, ctx, owner)
		member := newHolder(t, ctx)
		outsider := newHolder(t, ctx)
		group := seedGroupEntity(t, ctx, "authz_actor_group")
		parentGroup := seedGroupEntity(t, ctx, "authz_actor_group")
		if err := authztest.AddActorGroupMember(ctx, pool, group, member); err != nil {
			t.Fatal(err)
		}
		if err := authztest.AddActorGroupMember(ctx, pool, parentGroup, group); err != nil {
			t.Fatal(err)
		}
		// The grant sits on the outer group: reached transitively.
		grantOwnedTo(t, ctx, parentGroup, testOpID, owner, nil, false)

		assertIDSet(t, "member", accessibleIDs(t, ctx, "natural_person", member), []int64{np})
		assertIDSet(t, "outsider", accessibleIDs(t, ctx, "natural_person", outsider), nil)
	})

	t.Run("does not walk target groups", func(t *testing.T) {
		member := seedOrganization(t, ctx, "Filter Target Group Member")
		memberNP := seedNaturalPersonOwnedBy(t, ctx, member)
		holder := newHolder(t, ctx)
		// The grant's owner is a target group whose member owns a row. The
		// owner is the grant's target_id itself, never expanded through
		// authz_target_group_members, so the member's rows stay unlisted.
		group := seedTargetGroupOf(t, ctx, member)
		grantOwnedTo(t, ctx, holder, testOpID, group, nil, false)

		if got := accessibleIDs(t, ctx, "natural_person", holder); containsID(got, memberNP) || len(got) != 0 {
			t.Errorf("owned-scope grant on target group %d walked its members: %v", group, got)
		}
	})
}

// TestOwnArm_PersonalProfilesOfUsersOnly: the own arm reaches the rows a user
// owns only when the actor is that user's personal profile.
func TestOwnArm_PersonalProfilesOfUsersOnly(t *testing.T) {
	ctx := context.Background()
	user, personal, err := authztest.SeedUser(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	party := seedOrganization(t, ctx, "Own Arm Party")
	partyProfile, err := authztest.SeedPartyProfile(ctx, pool, user, party)
	if err != nil {
		t.Fatal(err)
	}
	_, saProfile, err := authztest.SeedServiceAccount(ctx, pool, "own-arm-sa", user)
	if err != nil {
		t.Fatal(err)
	}
	sysProfile, err := authztest.SeedSystemActor(ctx, pool, "own_arm_actor", "Own Arm Actor")
	if err != nil {
		t.Fatal(err)
	}
	otherUser, otherPersonal := seedUser(t, ctx)

	npUser := seedNaturalPersonOwnedBy(t, ctx, user)
	npParty := seedNaturalPersonOwnedBy(t, ctx, party)
	npOther := seedNaturalPersonOwnedBy(t, ctx, otherUser)
	// A NULL-owner row must not match a NULL own subject.
	orgNoOwner := seedOrganization(t, ctx, "Own Arm Ownerless Org")

	conferring := []string{"read", "list"}
	for _, verb := range conferring {
		ops := authztest.OperationIDs(verb)
		t.Run("personal profile lists the user's rows for "+verb, func(t *testing.T) {
			assertIDSet(t, "natural_person", accessibleIDsFor(t, ctx, "natural_person", personal, ops), []int64{npUser})
			got := accessibleIDsFor(t, ctx, "natural_person", personal, ops)
			for _, not := range []int64{npParty, npOther} {
				if containsID(got, not) {
					t.Errorf("personal profile listed row %d it does not own", not)
				}
			}
			assertIDSet(t, "other user's profile", accessibleIDsFor(t, ctx, "natural_person", otherPersonal, ops), []int64{npOther})
		})

		t.Run("other actors list nothing through the own arm for "+verb, func(t *testing.T) {
			actors := map[string]int64{
				"party profile of the same user": partyProfile,
				"service account profile":        saProfile,
				"system actor profile":           sysProfile,
			}
			for name, actor := range actors {
				for _, slug := range []string{"natural_person", "organization", "legal_entity", "service_account"} {
					if got := accessibleIDsFor(t, ctx, slug, actor, ops); len(got) != 0 {
						t.Errorf("%s listed %s rows %v through the own arm (rows owned by its holder %d or party %d)", name, slug, got, user, party)
					}
				}
			}
			if got := accessibleIDsFor(t, ctx, "organization", partyProfile, ops); containsID(got, orgNoOwner) {
				t.Errorf("a NULL own subject matched the ownerless organization %d", orgNoOwner)
			}
		})
	}
}

// TestOwnArm_ImpersonateNeverConferred: ownership never confers impersonate (nor
// manage, which implies it), while the same actor still lists the same rows
// for read. An explicit owned-scope grant is a grant, not ownership, and does.
func TestOwnArm_ImpersonateNeverConferred(t *testing.T) {
	ctx := context.Background()
	user, profile := seedUser(t, ctx)
	np := seedNaturalPersonOwnedBy(t, ctx, user)
	svc := seedServiceAccount(t, ctx, "impersonate-sa", user)

	read := authztest.OperationIDs("read")
	impersonate := authztest.OperationIDs("impersonate")
	manage := authztest.OperationIDs("manage")
	if len(impersonate) < 2 || impersonate[len(impersonate)-1] != authztest.OpManage {
		t.Fatalf("impersonate satisfied-by closure %v must include manage", impersonate)
	}

	assertIDSet(t, "read natural_person", accessibleIDsFor(t, ctx, "natural_person", profile, read), []int64{np})
	assertIDSet(t, "read service_account", accessibleIDsFor(t, ctx, "service_account", profile, read), []int64{svc})
	for name, ops := range map[string][]int32{"impersonate closure": impersonate, "manage": manage, "impersonate only": {authztest.OpImpersonate}} {
		for _, slug := range []string{"natural_person", "service_account", "legal_entity"} {
			if got := accessibleIDsFor(t, ctx, slug, profile, ops); len(got) != 0 {
				t.Errorf("own arm conferred %s on %s rows: %v", name, slug, got)
			}
		}
	}

	holder := newHolder(t, ctx)
	grantOwnedTo(t, ctx, holder, authztest.OpImpersonate, user, nil, false)
	assertIDSet(t, "explicit owned-scope grant for impersonate", accessibleIDsFor(t, ctx, "service_account", holder, impersonate), []int64{svc})
}
