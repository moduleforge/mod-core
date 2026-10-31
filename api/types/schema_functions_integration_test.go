//go:build integration

package types_test

// schema_functions_integration_test.go proves the SQL functions and the
// platform-settings invariants of model/migrations/0001_baseline.sql against
// the throwaway Postgres: core_ensure_system_actor (idempotency and
// concurrency), the seeded anonymous actor, core_claim_operator_party
// (single winner under concurrency), is_profile, profile_ownership_subject,
// profile_own_subject, core_is_operator_profile, and the platform_settings
// guard (MF005).
//
// Concurrency tests use explicit transactions and an observed-state barrier
// (pg_blocking_pids), never a fixed sleep: the second caller is released only
// once Postgres reports it blocked behind the first, and the first commits
// only after that.

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---------------------------------------------------------------------------
// Operator-party state
// ---------------------------------------------------------------------------

// resetOperatorParty clears platform_settings.operator_party_id as the
// superuser, bypassing the set-once guard (user triggers are disabled for the
// statement). The tests that commit a claim restore the pristine state with it.
func resetOperatorParty(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("reset operator party: begin: %v", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
	for _, stmt := range []string{
		`ALTER TABLE public.platform_settings DISABLE TRIGGER USER`,
		`UPDATE public.platform_settings SET operator_party_id = NULL WHERE id = 1`,
		`ALTER TABLE public.platform_settings ENABLE TRIGGER USER`,
	} {
		if _, err := tx.Exec(ctx, stmt); err != nil {
			t.Fatalf("reset operator party: %s: %v", stmt, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("reset operator party: commit: %v", err)
	}
}

// requireOperatorUnset fails the test unless no operator party is set.
func requireOperatorUnset(t *testing.T, f *fx) {
	t.Helper()
	if got := f.scanNullable(`SELECT operator_party_id FROM public.platform_settings WHERE id = 1`); got != nil {
		t.Fatalf("operator_party_id = %d at test start; want NULL", *got)
	}
}

// committedOrg creates and commits an organization, returning its id.
func committedOrg(t *testing.T) int64 {
	t.Helper()
	f := newFx(t)
	id := f.org()
	if err := f.tx.Commit(f.ctx); err != nil {
		t.Fatalf("commit organization fixture: %v", err)
	}
	return id
}

// waitBlocked blocks until Postgres reports backend blocked is waiting behind
// backend blocker, or fails the test after a bounded wait.
func waitBlocked(t *testing.T, blocked, blocker int32) {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(15 * time.Second)
	for {
		var waiting bool
		if err := pool.QueryRow(ctx, `SELECT $2::int = ANY(pg_blocking_pids($1::int))`, blocked, blocker).Scan(&waiting); err != nil {
			t.Fatalf("pg_blocking_pids: %v", err)
		}
		if waiting {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("backend %d never blocked behind backend %d", blocked, blocker)
		}
		time.Sleep(5 * time.Millisecond) // poll interval of a condition wait, not an ordering sleep
	}
}

func beginWithPID(t *testing.T) (pgx.Tx, int32) {
	t.Helper()
	ctx := context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	t.Cleanup(conn.Release)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) }) //nolint:errcheck // no-op after commit
	var pid int32
	if err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatalf("pg_backend_pid: %v", err)
	}
	return tx, pid
}

type callResult struct {
	id  int64
	ok  bool
	err error
}

// ---------------------------------------------------------------------------
// core_ensure_system_actor
// ---------------------------------------------------------------------------

func TestEnsureSystemActorIdempotent(t *testing.T) {
	f := newFx(t)
	slug := newSlug("idem")

	first := f.scanInt(`SELECT public.core_ensure_system_actor($1, 'First Name')`, slug)
	second := f.scanInt(`SELECT public.core_ensure_system_actor($1, 'Changed Name')`, slug)
	if first != second {
		t.Fatalf("second call returned %d, want the first call's %d", second, first)
	}
	var name string
	if err := f.tx.QueryRow(f.ctx, `SELECT name FROM public.system_actors WHERE slug = $1`, slug).Scan(&name); err != nil {
		t.Fatalf("read actor: %v", err)
	}
	if name != "First Name" {
		t.Errorf("name = %q after the second call, want it unchanged (%q)", name, "First Name")
	}
	if got := f.scanInt(`SELECT count(*) FROM public.system_actors WHERE slug = $1`, slug); got != 1 {
		t.Errorf("%d system_actors rows for the slug, want 1", got)
	}
	if got := f.scanInt(`SELECT count(*) FROM public.profiles WHERE holder_id = $1`, first); got != 1 {
		t.Errorf("%d profiles for the actor after two calls, want 1", got)
	}

	// What the first call created.
	if got := f.ownerOf(first); got != nil {
		t.Errorf("system actor owner = %d, want NULL", *got)
	}
	if got := f.scanNullable(`SELECT created_by_profile_id FROM public.entities WHERE id = $1`, first); got != nil {
		t.Errorf("system actor created_by_profile_id = %d, want NULL", *got)
	}
	var typeSlug string
	if err := f.tx.QueryRow(f.ctx, `
SELECT t.slug FROM public.entities e JOIN public.types t ON t.id = e.fundamental_type_id WHERE e.id = $1`, first).Scan(&typeSlug); err != nil || typeSlug != "system_actor" {
		t.Errorf("actor type = %q (err %v), want system_actor", typeSlug, err)
	}
	if got := f.scanInt(`SELECT count(*) FROM public.principals WHERE entity_id = $1`, first); got != 1 {
		t.Errorf("%d principals rows, want 1", got)
	}
	var status string
	var partyNull bool
	var profileOwner *int64
	if err := f.tx.QueryRow(f.ctx, `
SELECT p.status, p.party_id IS NULL, e.owner_id
  FROM public.profiles p JOIN public.entities e ON e.id = p.entity_id
 WHERE p.holder_id = $1`, first).Scan(&status, &partyNull, &profileOwner); err != nil {
		t.Fatalf("read profile: %v", err)
	}
	if status != "active" || !partyNull || profileOwner != nil {
		t.Errorf("profile = (status %q, personal %v, owner %v), want (active, true, NULL)", status, partyNull, profileOwner)
	}

	// The slug CHECK still guards the function's insert.
	requireSQLState(t, "invalid slug", f.try(`SELECT public.core_ensure_system_actor('Not A Slug', 'x')`), "23514")
}

// TestEnsureSystemActorConcurrent: two callers on the same new slug end with
// one row and the same id. The first caller holds its insert uncommitted; the
// second is observed blocked on the slug's unique index before the first
// commits.
func TestEnsureSystemActorConcurrent(t *testing.T) {
	ctx := context.Background()
	slug := newSlug("race")

	txA, pidA := beginWithPID(t)
	txB, pidB := beginWithPID(t)

	var idA int64
	if err := txA.QueryRow(ctx, `SELECT public.core_ensure_system_actor($1, 'Caller A')`, slug).Scan(&idA); err != nil {
		t.Fatalf("caller A: %v", err)
	}

	done := make(chan callResult, 1)
	go func() {
		var r callResult
		r.err = txB.QueryRow(ctx, `SELECT public.core_ensure_system_actor($1, 'Caller B')`, slug).Scan(&r.id)
		done <- r
	}()

	waitBlocked(t, pidB, pidA)
	select {
	case r := <-done:
		t.Fatalf("caller B returned (%+v) before caller A committed", r)
	default:
	}
	if err := txA.Commit(ctx); err != nil {
		t.Fatalf("commit caller A: %v", err)
	}

	r := <-done
	if r.err != nil {
		t.Fatalf("caller B: %v", r.err)
	}
	if r.id != idA {
		t.Errorf("caller B got id %d, want caller A's %d", r.id, idA)
	}
	if err := txB.Commit(ctx); err != nil {
		t.Fatalf("commit caller B (its deferred checks must not trip on the rolled-back attempt): %v", err)
	}

	if got := queryInt(t, `SELECT count(*) FROM system_actors WHERE slug = $1`, slug); got != 1 {
		t.Errorf("%d rows for the slug, want 1", got)
	}
	var name string
	if err := pool.QueryRow(ctx, `SELECT name FROM system_actors WHERE slug = $1`, slug).Scan(&name); err != nil || name != "Caller A" {
		t.Errorf("name = %q (err %v), want the winner's %q", name, err, "Caller A")
	}
	if got := queryInt(t, `SELECT count(*) FROM profiles WHERE holder_id = $1`, idA); got != 1 {
		t.Errorf("%d profiles for the actor, want 1", got)
	}
	// The loser's entity and principal rows were rolled back with its sub-block.
	if got := queryInt(t, `
SELECT count(*) FROM entities e
 WHERE e.fundamental_type_id = (SELECT id FROM types WHERE slug = 'system_actor')
   AND NOT EXISTS (SELECT 1 FROM system_actors s WHERE s.entity_id = e.id)`); got != 0 {
		t.Errorf("%d orphan system_actor entities left behind", got)
	}
	if got := queryInt(t, `SELECT count(*) FROM principals p WHERE NOT EXISTS (SELECT 1 FROM entities e WHERE e.id = p.entity_id)`); got != 0 {
		t.Errorf("%d orphan principals", got)
	}
}

// ensureActorRole creates a NOLOGIN role (pre-cleaning a leftover from a
// crashed run) and drops it on cleanup. The role holds no grants.
func ensureActorRole(t *testing.T, role string) {
	t.Helper()
	ctx := context.Background()
	for _, stmt := range []string{"DROP OWNED BY " + role, "DROP ROLE " + role} {
		_, _ = pool.Exec(ctx, stmt) // best-effort pre-clean
	}
	if _, err := pool.Exec(ctx, "CREATE ROLE "+role+" NOLOGIN"); err != nil {
		t.Fatalf("create role %s: %v", role, err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "DROP OWNED BY "+role)
		_, _ = pool.Exec(ctx, "DROP ROLE "+role)
	})
}

// TestEnsureSystemActorExecutePrivilege: EXECUTE on core_ensure_system_actor
// is revoked from PUBLIC. A role without a grant gets insufficient_privilege
// (42501) and creates nothing; the owner (the migration-running role) can
// still call it; a role explicitly granted EXECUTE can call it.
func TestEnsureSystemActorExecutePrivilege(t *testing.T) {
	ctx := context.Background()
	const fn = "public.core_ensure_system_actor(text, text)"
	ungranted := "tg_actor_ungranted"
	granted := "tg_actor_granted"
	ensureActorRole(t, ungranted)
	ensureActorRole(t, granted)
	if _, err := pool.Exec(ctx, "GRANT EXECUTE ON FUNCTION "+fn+" TO "+granted); err != nil {
		t.Fatalf("grant execute: %v", err)
	}

	// PUBLIC holds no EXECUTE (acl grantee 0 is PUBLIC).
	if got := queryInt(t, `
SELECT count(*) FROM pg_proc p, aclexplode(COALESCE(p.proacl, acldefault('f', p.proowner))) a
 WHERE p.oid = 'public.core_ensure_system_actor(text, text)'::regprocedure
   AND a.grantee = 0 AND a.privilege_type = 'EXECUTE'`); got != 0 {
		t.Error("PUBLIC still holds EXECUTE on core_ensure_system_actor")
	}
	if got := queryInt(t, `SELECT has_function_privilege($1, $2, 'EXECUTE')::int`, ungranted, fn); got != 0 {
		t.Error("a role without a grant reports EXECUTE on core_ensure_system_actor")
	}
	if got := queryInt(t, `SELECT has_function_privilege($1, $2, 'EXECUTE')::int`, granted, fn); got != 1 {
		t.Error("the explicitly granted role does not report EXECUTE")
	}

	callAs := func(role, slug string) (int64, error) {
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck // always rolled back
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+role); err != nil {
			t.Fatalf("set role: %v", err)
		}
		var id int64
		err = tx.QueryRow(ctx, `SELECT public.core_ensure_system_actor($1, 'Priv Test')`, slug).Scan(&id)
		return id, err
	}

	// No grant: refused, and nothing is created.
	denied := newSlug("denied")
	_, err := callAs(ungranted, denied)
	requireSQLState(t, "ungranted role", err, "42501")
	if got := queryInt(t, `SELECT count(*) FROM public.system_actors WHERE slug = $1`, denied); got != 0 {
		t.Errorf("%d system actors created by the refused call, want 0", got)
	}

	// Explicit grant: allowed.
	if id, err := callAs(granted, newSlug("granted")); err != nil || id == 0 {
		t.Errorf("granted role: id %d, err %v; want success", id, err)
	}

	// The owner (the migration-running role) keeps EXECUTE.
	f := newFx(t)
	if id := f.scanInt(`SELECT public.core_ensure_system_actor($1, 'Owner Call')`, newSlug("owner")); id == 0 {
		t.Error("owner call returned no id")
	}
}

func TestAnonymousSystemActorSeeded(t *testing.T) {
	f := newFx(t)
	actor := f.scanInt(`SELECT entity_id FROM public.system_actors WHERE slug = 'anonymous'`)

	var name string
	if err := f.tx.QueryRow(f.ctx, `SELECT name FROM public.system_actors WHERE slug = 'anonymous'`).Scan(&name); err != nil || name != "Anonymous" {
		t.Errorf("anonymous name = %q (err %v), want Anonymous", name, err)
	}
	if got := f.ownerOf(actor); got != nil {
		t.Errorf("anonymous owner = %d, want NULL", *got)
	}
	var profile int64
	var status string
	var startedSet bool
	if err := f.tx.QueryRow(f.ctx, `
SELECT entity_id, status, started_at IS NOT NULL FROM public.profiles WHERE holder_id = $1 AND party_id IS NULL`, actor).Scan(&profile, &status, &startedSet); err != nil {
		t.Fatalf("anonymous personal profile: %v", err)
	}
	if status != "active" || !startedSet {
		t.Errorf("anonymous profile status = %q started_at set = %v, want active and set", status, startedSet)
	}
	if got := f.scanInt(`SELECT count(*) FROM public.profiles WHERE holder_id = $1`, actor); got != 1 {
		t.Errorf("anonymous has %d profiles, want exactly its personal one", got)
	}
	// Calling the seed again returns the seeded actor.
	if got := f.scanInt(`SELECT public.core_ensure_system_actor('anonymous', 'Other')`); got != actor {
		t.Errorf("core_ensure_system_actor(anonymous) = %d, want the seeded %d", got, actor)
	}
	// The anonymous actor is a system actor but never operator-trusted.
	var operator bool
	if err := f.tx.QueryRow(f.ctx, `SELECT public.core_is_operator_profile($1)`, profile).Scan(&operator); err != nil || operator {
		t.Errorf("core_is_operator_profile(anonymous profile) = %v (err %v), want false (anonymous is excluded)", operator, err)
	}
}

// ---------------------------------------------------------------------------
// core_claim_operator_party and platform_settings
// ---------------------------------------------------------------------------

// TestClaimOperatorPartySingleWinnerSerialized: the first claimant holds the
// singleton row's lock; the second is observed blocked, then re-evaluates the
// WHERE clause after the first commits and updates nothing.
func TestClaimOperatorPartySingleWinnerSerialized(t *testing.T) {
	ctx := context.Background()
	t.Cleanup(func() { resetOperatorParty(t) })
	resetOperatorParty(t)
	p1, p2 := committedOrg(t), committedOrg(t)

	txA, pidA := beginWithPID(t)
	txB, pidB := beginWithPID(t)

	var wonA bool
	if err := txA.QueryRow(ctx, `SELECT public.core_claim_operator_party($1)`, p1).Scan(&wonA); err != nil {
		t.Fatalf("claim A: %v", err)
	}
	if !wonA {
		t.Fatal("first claim returned false; want true")
	}

	done := make(chan callResult, 1)
	go func() {
		var r callResult
		r.err = txB.QueryRow(ctx, `SELECT public.core_claim_operator_party($1)`, p2).Scan(&r.ok)
		done <- r
	}()
	waitBlocked(t, pidB, pidA)
	if err := txA.Commit(ctx); err != nil {
		t.Fatalf("commit A: %v", err)
	}
	r := <-done
	if r.err != nil {
		t.Fatalf("claim B: %v", r.err)
	}
	if r.ok {
		t.Error("second claim returned true; want false (the first claim won)")
	}
	if err := txB.Commit(ctx); err != nil {
		t.Fatalf("commit B: %v", err)
	}
	if got := queryInt(t, `SELECT operator_party_id FROM platform_settings WHERE id = 1`); got != p1 {
		t.Errorf("operator_party_id = %d, want the first claimant %d", got, p1)
	}
}

// TestClaimOperatorPartySingleWinnerRace: many concurrent claimants released
// together; exactly one sees true.
func TestClaimOperatorPartySingleWinnerRace(t *testing.T) {
	ctx := context.Background()
	t.Cleanup(func() { resetOperatorParty(t) })
	resetOperatorParty(t)
	const claimants = 8
	parties := make([]int64, claimants)
	for i := range parties {
		parties[i] = committedOrg(t)
	}

	start := make(chan struct{})
	results := make(chan callResult, claimants)
	var ready, wg sync.WaitGroup
	for _, p := range parties {
		ready.Add(1)
		wg.Add(1)
		go func(party int64) {
			defer wg.Done()
			var r callResult
			// A dedicated connection per claimant: the pool is smaller than the
			// claimant count, and every claimant must hold an open transaction
			// before the barrier lifts.
			conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig)
			if err != nil {
				r.err = err
				ready.Done()
				results <- r
				return
			}
			defer conn.Close(ctx) //nolint:errcheck // best-effort close of a test connection
			tx, err := conn.Begin(ctx)
			if err != nil {
				r.err = err
				ready.Done()
				results <- r
				return
			}
			defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
			ready.Done()
			<-start // barrier: every claimant has an open transaction
			r.id = party
			if err := tx.QueryRow(ctx, `SELECT public.core_claim_operator_party($1)`, party).Scan(&r.ok); err != nil {
				r.err = err
			} else if err := tx.Commit(ctx); err != nil {
				r.err = err
			}
			results <- r
		}(p)
	}
	ready.Wait()
	close(start)
	wg.Wait()
	close(results)

	winners := 0
	var winner int64
	for r := range results {
		if r.err != nil {
			t.Fatalf("claimant %d: %v", r.id, r.err)
		}
		if r.ok {
			winners++
			winner = r.id
		}
	}
	if winners != 1 {
		t.Fatalf("%d claimants won, want exactly 1", winners)
	}
	if got := queryInt(t, `SELECT operator_party_id FROM platform_settings WHERE id = 1`); got != winner {
		t.Errorf("operator_party_id = %d, want the winner %d", got, winner)
	}
}

func TestClaimOperatorPartyRejections(t *testing.T) {
	f := newFx(t)
	requireOperatorUnset(t, f)
	user := f.user()
	app := f.entity("app", nil, nil)
	notYetLegal := f.entity("organization", nil, nil) // a legal_entity-typed entity without its legal_entities row
	missing := f.scanInt(`SELECT coalesce(max(id), 0) + 1000000 FROM public.entities`)

	requireMF005(t, "claim by a user", f.try(`SELECT public.core_claim_operator_party($1)`, user))
	requireMF005(t, "claim by an app", f.try(`SELECT public.core_claim_operator_party($1)`, app))
	requireMF005(t, "claim by a type entity",
		f.try(`SELECT public.core_claim_operator_party((SELECT entity_id FROM public.types WHERE slug = 'organization'))`))
	requireMF005(t, "claim by a nonexistent entity", f.try(`SELECT public.core_claim_operator_party($1)`, missing))
	// Typed as an organization but without a legal_entities row: the foreign key refuses it.
	requireSQLState(t, "claim by an organization entity without legal_entities row",
		f.try(`SELECT public.core_claim_operator_party($1)`, notYetLegal), "23503")

	if got := f.scanNullable(`SELECT operator_party_id FROM public.platform_settings WHERE id = 1`); got != nil {
		t.Errorf("rejected claims left operator_party_id = %d", *got)
	}

	// A natural person (a legal entity) is accepted, and a second claim loses.
	person := f.person()
	var won bool
	if err := f.tx.QueryRow(f.ctx, `SELECT public.core_claim_operator_party($1)`, person).Scan(&won); err != nil || !won {
		t.Fatalf("claim by a natural person = %v (err %v), want true", won, err)
	}
	org := f.org()
	if err := f.tx.QueryRow(f.ctx, `SELECT public.core_claim_operator_party($1)`, org).Scan(&won); err != nil || won {
		t.Errorf("second claim = %v (err %v), want false", won, err)
	}
	if err := f.tx.QueryRow(f.ctx, `SELECT public.core_claim_operator_party($1)`, person).Scan(&won); err != nil || won {
		t.Errorf("repeat claim by the same party = %v (err %v), want false", won, err)
	}
}

// TestPlatformSettingsGuard covers requirement 6 (MF005): operator_party_id is
// set-once and the singleton row cannot be deleted or truncated.
func TestPlatformSettingsGuard(t *testing.T) {
	f := newFx(t)
	requireOperatorUnset(t, f)
	orgA, orgB := f.org(), f.org()
	user := f.user()

	t.Run("DELETE is rejected", func(t *testing.T) {
		requireMF005(t, "delete the singleton", f.try(`DELETE FROM public.platform_settings WHERE id = 1`))
		requireMF005(t, "delete all rows", f.try(`DELETE FROM public.platform_settings`))
		if got := f.scanInt(`SELECT count(*) FROM public.platform_settings`); got != 1 {
			t.Errorf("%d platform_settings rows, want 1", got)
		}
	})

	t.Run("TRUNCATE is rejected", func(t *testing.T) {
		requireMF005(t, "truncate", f.try(`TRUNCATE public.platform_settings`))
		if got := f.scanInt(`SELECT count(*) FROM public.platform_settings`); got != 1 {
			t.Errorf("%d platform_settings rows, want 1", got)
		}
	})

	t.Run("a second row is impossible", func(t *testing.T) {
		requireSQLState(t, "insert id 2", f.try(`INSERT INTO public.platform_settings (id) VALUES (2)`), "23514")
		requireSQLState(t, "insert id 1 again", f.try(`INSERT INTO public.platform_settings (id) VALUES (1)`), "23505")
	})

	t.Run("operator_party_id must be a legal entity", func(t *testing.T) {
		requireSQLState(t, "set to a user",
			f.try(`UPDATE public.platform_settings SET operator_party_id = $1 WHERE id = 1`, user), "23503")
	})

	t.Run("operator_party_id is set once", func(t *testing.T) {
		requireOK(t, "NULL -> party",
			f.try(`UPDATE public.platform_settings SET operator_party_id = $1 WHERE id = 1`, orgA))
		requireMF005(t, "party -> other party",
			f.try(`UPDATE public.platform_settings SET operator_party_id = $1 WHERE id = 1`, orgB))
		requireMF005(t, "party -> NULL",
			f.try(`UPDATE public.platform_settings SET operator_party_id = NULL WHERE id = 1`))
		requireOK(t, "no-op re-set of the same party",
			f.try(`UPDATE public.platform_settings SET operator_party_id = $1 WHERE id = 1`, orgA))
		requireOK(t, "other columns stay mutable once the party is set",
			f.try(`UPDATE public.platform_settings SET allow_byo_identity = false, allow_platform_grants = false WHERE id = 1`))
		if got := f.scanInt(`SELECT operator_party_id FROM public.platform_settings WHERE id = 1`); got != orgA {
			t.Errorf("operator_party_id = %d, want %d", got, orgA)
		}
	})

	t.Run("claim after a direct set loses", func(t *testing.T) {
		var won bool
		if err := f.tx.QueryRow(f.ctx, `SELECT public.core_claim_operator_party($1)`, orgB).Scan(&won); err != nil || won {
			t.Errorf("claim after the party was set = %v (err %v), want false", won, err)
		}
	})
}

// ---------------------------------------------------------------------------
// Read helpers
// ---------------------------------------------------------------------------

func TestIsProfile(t *testing.T) {
	f := newFx(t)
	user := f.user()
	org := f.org()
	personal := f.personalProfile(user)
	party := f.partyProfile(f.user(), org, "invited")
	_, actorProfile := f.systemActor()
	bareProfileEntity := f.profileEntity(nil) // profile-typed entity without a profiles row
	missing := f.scanInt(`SELECT max(id) + 1000000 FROM public.entities`)

	want := map[string]struct {
		id   int64
		want bool
	}{
		"user personal profile":        {personal, true},
		"party profile":                {party, true},
		"system actor profile":         {actorProfile, true},
		"user":                         {user, false},
		"organization":                 {org, false},
		"profile entity without a row": {bareProfileEntity, false},
		"nonexistent id":               {missing, false},
	}
	for name, c := range want {
		var got bool
		if err := f.tx.QueryRow(f.ctx, `SELECT public.is_profile($1)`, c.id).Scan(&got); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got != c.want {
			t.Errorf("is_profile(%s) = %v, want %v", name, got, c.want)
		}
	}
}

func TestProfileOwnershipSubject(t *testing.T) {
	f := newFx(t)
	user := f.user()
	party := f.org()
	saOwner := f.org()
	userPersonal := f.personalProfile(user)
	partyProfile := f.partyProfile(user, party, "active")
	_, saProfile := f.serviceAccount(saOwner)
	_, actorProfile := f.systemActor()

	subject := func(id int64) *int64 {
		return f.scanNullable(`SELECT public.profile_ownership_subject($1)`, id)
	}
	expect := func(what string, got, want *int64) {
		t.Helper()
		switch {
		case got == nil && want == nil:
		case got == nil || want == nil || *got != *want:
			t.Errorf("profile_ownership_subject(%s) = %v, want %v", what, deref(got), deref(want))
		}
	}
	expect("party profile", subject(partyProfile), &party)
	expect("user personal profile", subject(userPersonal), &user)
	expect("service account personal profile", subject(saProfile), &saOwner)
	expect("system actor personal profile", subject(actorProfile), nil)

	requireMF004(t, "non-profile entity", f.try(`SELECT public.profile_ownership_subject($1)`, user))
	requireMF004(t, "nonexistent id", f.try(`SELECT public.profile_ownership_subject(-1)`))
}

func deref(n *int64) any {
	if n == nil {
		return "NULL"
	}
	return *n
}

func TestProfileOwnSubject(t *testing.T) {
	f := newFx(t)
	user := f.user()
	party := f.org()
	saOwner := f.org()
	userPersonal := f.personalProfile(user)
	partyProfile := f.partyProfile(user, party, "active")
	_, saProfile := f.serviceAccount(saOwner)
	_, actorProfile := f.systemActor()

	own := func(id int64) *int64 { return f.scanNullable(`SELECT public.profile_own_subject($1)`, id) }
	if got := own(userPersonal); got == nil || *got != user {
		t.Errorf("profile_own_subject(user personal profile) = %v, want the holder %d", deref(got), user)
	}
	for name, id := range map[string]int64{
		"party profile":                    partyProfile,
		"service account personal profile": saProfile,
		"system actor personal profile":    actorProfile,
		"non-profile entity":               user,
		"nonexistent id":                   -1,
	} {
		if got := own(id); got != nil {
			t.Errorf("profile_own_subject(%s) = %d, want NULL", name, *got)
		}
	}
}

func TestCoreIsOperatorProfile(t *testing.T) {
	f := newFx(t)
	requireOperatorUnset(t, f)
	operator := f.org()
	other := f.org()
	user := f.user()

	operatorMember := f.partyProfile(user, operator, "active")
	otherMember := f.partyProfile(user, other, "active")
	userPersonal := f.personalProfile(user)
	_, saOfOperator := f.serviceAccount(operator)
	_, saOfOther := f.serviceAccount(other)
	_, saOfUser := f.serviceAccount(user)
	_, actorProfile := f.systemActor()
	anonymousProfile := f.scanInt(`
SELECT p.entity_id FROM public.profiles p JOIN public.system_actors s ON s.entity_id = p.holder_id WHERE s.slug = 'anonymous'`)

	isOperator := func(id int64) bool {
		var got bool
		if err := f.tx.QueryRow(f.ctx, `SELECT public.core_is_operator_profile($1)`, id).Scan(&got); err != nil {
			t.Fatalf("core_is_operator_profile(%d): %v", id, err)
		}
		return got
	}
	check := func(phase string, cases map[string][2]any) {
		t.Helper()
		for name, c := range cases {
			if got := isOperator(c[0].(int64)); got != c[1].(bool) {
				t.Errorf("%s: core_is_operator_profile(%s) = %v, want %v", phase, name, got, c[1])
			}
		}
	}

	check("no operator party set", map[string][2]any{
		"member of the future operator":       {operatorMember, false},
		"member of another party":             {otherMember, false},
		"user personal profile":               {userPersonal, false},
		"service account of the future party": {saOfOperator, false},
		"service account of another party":    {saOfOther, false},
		"service account of a user":           {saOfUser, false},
		"system actor":                        {actorProfile, true},
		"anonymous":                           {anonymousProfile, false},
		"non-profile entity":                  {user, false},
		"nonexistent id":                      {int64(-1), false},
	})

	var won bool
	if err := f.tx.QueryRow(f.ctx, `SELECT public.core_claim_operator_party($1)`, operator).Scan(&won); err != nil || !won {
		t.Fatalf("claim operator party = %v (err %v), want true", won, err)
	}

	check("operator party set", map[string][2]any{
		"member of the operator":           {operatorMember, true},
		"member of another party":          {otherMember, false},
		"user personal profile":            {userPersonal, false},
		"service account of the operator":  {saOfOperator, true},
		"service account of another party": {saOfOther, false},
		"service account of a user":        {saOfUser, false},
		"system actor":                     {actorProfile, true},
		"anonymous":                        {anonymousProfile, false},
		"non-profile entity":               {operator, false},
		"nonexistent id":                   {int64(-1), false},
	})

	// Availability: ended and suspended profiles never qualify, invited ones do.
	endedMember := f.partyProfile(f.user(), operator, "ended")
	suspendedMember := f.partyProfile(f.user(), operator, "suspended")
	invitedMember := f.partyProfile(f.user(), operator, "invited")
	disabledUser := f.user()
	disabledUserMember := f.partyProfile(disabledUser, operator, "active")
	disabledSA, disabledSAProfile := f.serviceAccount(operator)
	disabledActor, disabledActorProfile := f.systemActor()
	f.exec(`UPDATE public.principals SET disabled_at = now() WHERE entity_id = ANY($1)`,
		[]int64{disabledUser, disabledSA, disabledActor})

	check("availability", map[string][2]any{
		"active member of the operator":             {operatorMember, true},
		"ended member of the operator":              {endedMember, false},
		"suspended member of the operator":          {suspendedMember, false},
		"invited member of the operator":            {invitedMember, true},
		"member of the operator, holder disabled":   {disabledUserMember, false},
		"service account of the operator, disabled": {disabledSAProfile, false},
		"system actor, disabled":                    {disabledActorProfile, false},
		"active system actor":                       {actorProfile, true},
		"active service account of the operator":    {saOfOperator, true},
		"anonymous":                                 {anonymousProfile, false},
	})

	// A suspended system actor profile is excluded too.
	f.setStatus(actorProfile, "suspended")
	if isOperator(actorProfile) {
		t.Error("core_is_operator_profile(suspended system actor profile) = true, want false")
	}
	f.setStatus(actorProfile, "active")
	if !isOperator(actorProfile) {
		t.Error("core_is_operator_profile(reactivated system actor profile) = false, want true")
	}

	// The anonymous actor stays excluded even when disabled state is clear.
	f.exec(`UPDATE public.principals SET disabled_at = NULL WHERE entity_id = $1`, disabledActor)
	if !isOperator(disabledActorProfile) {
		t.Error("core_is_operator_profile(re-enabled system actor profile) = false, want true")
	}
}
