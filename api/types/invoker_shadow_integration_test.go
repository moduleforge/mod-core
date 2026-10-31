//go:build integration

package types_test

// invoker_shadow_integration_test.go proves that the invoker-rights trigger
// functions in model/migrations/0001_baseline.sql that read entities or call
// type_is_or_descends_from resolve them through a pinned search_path and
// public-qualified names. Two shadow vectors are closed: a session-local temp
// table named entities (pg_temp precedes public in the implicit search path),
// and a same-named function in an earlier schema on the caller's search_path.
// A catalog sweep keeps the rule from regressing.
//
// Harness (pool, TestMain, helpers) and the shadow pattern come from
// type_entities_integration_test.go (TestGuardsResistTempTableShadow).

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// entitiesShadowDDL creates a session-local temp table named entities with the
// columns the subtype triggers read.
const entitiesShadowDDL = `CREATE TEMP TABLE entities (id BIGINT, fundamental_type_id BIGINT) ON COMMIT DROP`

func shadowTx(t *testing.T) (context.Context, pgx.Tx) {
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
	t.Cleanup(func() { _ = tx.Rollback(ctx) }) //nolint:errcheck // rollback of a test transaction
	return ctx, tx
}

func txTypeID(ctx context.Context, t *testing.T, tx pgx.Tx, slug string) int64 {
	t.Helper()
	var id int64
	if err := tx.QueryRow(ctx, `SELECT id FROM public.types WHERE slug = $1`, slug).Scan(&id); err != nil {
		t.Fatalf("lookup type %q: %v", slug, err)
	}
	return id
}

func txNewEntity(ctx context.Context, t *testing.T, tx pgx.Tx, typeSlug string) int64 {
	t.Helper()
	return txNewOwnedEntity(ctx, t, tx, typeSlug, nil)
}

// txNewOwnedEntity creates an entity through the three-argument
// core_create_entity seam; owner may be nil.
func txNewOwnedEntity(ctx context.Context, t *testing.T, tx pgx.Tx, typeSlug string, owner *int64) int64 {
	t.Helper()
	var id int64
	if err := tx.QueryRow(ctx, `SELECT (public.core_create_entity($1::bigint, $2::bigint, NULL::bigint)).id`,
		txTypeID(ctx, t, tx, typeSlug), owner).Scan(&id); err != nil {
		t.Fatalf("create %s entity: %v", typeSlug, err)
	}
	return id
}

// TestSubtypeChecksResistTempEntitiesShadow proves every subtype type-check
// trigger reads public.entities: a temp entities table that gives a real,
// wrong-typed entity the target subtype's type id cannot make the insert pass.
func TestSubtypeChecksResistTempEntitiesShadow(t *testing.T) {
	ctx, tx := shadowTx(t)

	// Fixtures first, against the real entities table.
	appForLegal := txNewEntity(ctx, t, tx, "app")
	appForSA := txNewEntity(ctx, t, tx, "app")
	corpE := txNewEntity(ctx, t, tx, "organization")
	npE := txNewEntity(ctx, t, tx, "natural_person")
	saE := txNewOwnedEntity(ctx, t, tx, "service_account", &corpE) // a service account needs an owner
	// natural_persons and organizations reference legal_entities.
	for _, id := range []int64{corpE, npE} {
		if _, err := tx.Exec(ctx, `INSERT INTO public.legal_entities (entity_id) VALUES ($1)`, id); err != nil {
			t.Fatalf("insert legal_entities fixture: %v", err)
		}
	}
	const phantom = int64(900000000000) // an id that exists only in the shadow

	legalT := txTypeID(ctx, t, tx, "legal_entity")
	npT := txTypeID(ctx, t, tx, "natural_person")
	corpT := txTypeID(ctx, t, tx, "organization")
	saT := txTypeID(ctx, t, tx, "service_account")
	appT := txTypeID(ctx, t, tx, "app")

	if _, err := tx.Exec(ctx, entitiesShadowDDL); err != nil {
		t.Fatalf("create temp shadow: %v", err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO pg_temp.entities (id, fundamental_type_id) VALUES
  ($1, $2), ($3, $4), ($5, $6), ($7, $8), ($9, $10), ($11, $12)`,
		appForLegal, legalT, // app claims to be a legal_entity
		corpE, npT, // organization claims to be a natural_person
		npE, corpT, // natural_person claims to be an organization
		appForSA, saT, // app claims to be a service_account
		saE, appT, // service_account claims to be an app
		phantom, legalT, // exists only in the shadow
	); err != nil {
		t.Fatalf("populate temp shadow: %v", err)
	}

	expectErrContaining(ctx, t, tx, "does not descend from legal_entity", "app entity into legal_entities",
		`INSERT INTO public.legal_entities (entity_id) VALUES ($1)`, appForLegal)
	expectErrContaining(ctx, t, tx, "is not natural_person", "organization entity into natural_persons",
		`INSERT INTO public.natural_persons (entity_id) VALUES ($1)`, corpE)
	expectErrContaining(ctx, t, tx, "is not organization", "natural person entity into organizations",
		`INSERT INTO public.organizations (entity_id, legal_name, legal_form) VALUES ($1, 'x', 'corporation')`, npE)
	expectErrContaining(ctx, t, tx, "is not service_account", "app entity into service_accounts",
		`INSERT INTO public.service_accounts (entity_id, label) VALUES ($1, 'x')`, appForSA)
	expectErrContaining(ctx, t, tx, "does not descend from app", "service_account entity into apps",
		`INSERT INTO public.apps (id, slug, name) VALUES ($1, 'x', 'x')`, saE)
	expectErrContaining(ctx, t, tx, "does not reference a known entity", "shadow-only entity id into legal_entities",
		`INSERT INTO public.legal_entities (entity_id) VALUES ($1)`, phantom)
}

// TestSubtypeChecksResistSchemaShadowedFunction proves the subtype triggers,
// entities_owner_default_self and entities_check_owner_domain call
// public.type_is_or_descends_from: a same-named function in a schema ahead of
// public on the caller's search_path cannot change their answer.
func TestSubtypeChecksResistSchemaShadowedFunction(t *testing.T) {
	ctx, tx := shadowTx(t)

	appE := txNewEntity(ctx, t, tx, "app")
	userT := txTypeID(ctx, t, tx, "user")
	appT := txTypeID(ctx, t, tx, "app")
	saT := txTypeID(ctx, t, tx, "service_account")

	schema := newSlug("shadowfn")
	for _, stmt := range []string{
		fmt.Sprintf(`CREATE SCHEMA %s`, schema),
		fmt.Sprintf(`CREATE FUNCTION %s.type_is_or_descends_from(bigint, text) RETURNS boolean LANGUAGE sql AS 'SELECT true'`, schema),
		fmt.Sprintf(`SET LOCAL search_path = %s, public`, schema),
	} {
		if _, err := tx.Exec(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}

	// The shadow claims every type descends from every slug; a wrong-typed
	// insert must still be rejected.
	expectErrContaining(ctx, t, tx, "is not service_account", "app entity into service_accounts under a true function shadow",
		`INSERT INTO public.service_accounts (entity_id, label) VALUES ($1, 'x')`, appE)

	// Under the true shadow, an app with a NULL owner must stay NULL
	// (entities_owner_default_self defaults users only) and a service account
	// with a NULL owner must still be refused (entities_check_owner_domain).
	var id int64
	var owner *int64
	if err := tx.QueryRow(ctx, `INSERT INTO public.entities (fundamental_type_id) VALUES ($1) RETURNING id, owner_id`, appT).Scan(&id, &owner); err != nil {
		t.Fatalf("insert app entity: %v", err)
	}
	if owner != nil {
		t.Errorf("app owner_id = %d under a true function shadow, want NULL", *owner)
	}
	expectSQLState(ctx, t, tx, "MF003", "NULL-owned service account under a true function shadow",
		`INSERT INTO public.entities (fundamental_type_id) VALUES ($1)`, saT)

	// Flip the shadow to false: a user must still own itself, and the rules
	// that reject an out-of-domain owner must still fire.
	if _, err := tx.Exec(ctx, fmt.Sprintf(`CREATE OR REPLACE FUNCTION %s.type_is_or_descends_from(bigint, text) RETURNS boolean LANGUAGE sql AS 'SELECT false'`, schema)); err != nil {
		t.Fatalf("replace shadow function: %v", err)
	}
	if err := tx.QueryRow(ctx, `INSERT INTO public.entities (fundamental_type_id) VALUES ($1) RETURNING id, owner_id`, userT).Scan(&id, &owner); err != nil {
		t.Fatalf("insert user entity: %v", err)
	}
	if owner == nil || *owner != id {
		t.Errorf("user owner_id = %v, want self (%d) under a false function shadow", owner, id)
	}
	expectSQLState(ctx, t, tx, "MF003", "app-owned entity under a false function shadow",
		`INSERT INTO public.entities (fundamental_type_id, owner_id) VALUES ($1, $2)`, appT, appE)
	expectSQLState(ctx, t, tx, "MF003", "NULL-owned service account under a false function shadow",
		`INSERT INTO public.entities (fundamental_type_id) VALUES ($1)`, saT)
}

// expectSQLState is expectErrContaining for a SQLSTATE: stmt runs in a
// savepoint and must fail with exactly the given code.
func expectSQLState(ctx context.Context, t *testing.T, tx pgx.Tx, code, what, stmt string, args ...any) {
	t.Helper()
	if _, err := tx.Exec(ctx, `SAVEPOINT s`); err != nil {
		t.Fatalf("savepoint: %v", err)
	}
	_, err := tx.Exec(ctx, stmt, args...)
	var pgErr *pgconn.PgError
	switch {
	case err == nil:
		t.Errorf("%s succeeded; want SQLSTATE %s", what, code)
	case !errors.As(err, &pgErr) || pgErr.Code != code:
		t.Errorf("%s: got %v; want SQLSTATE %s", what, err, code)
	}
	if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT s`); err != nil {
		t.Fatalf("rollback to savepoint: %v", err)
	}
}

// TestOwnerAndProfileChecksResistTempShadows proves the owner-domain trigger
// and the profile invariants read public.entities: a temp entities table that
// lies about an entity's type cannot make an out-of-domain owner, a service
// account holder, or a wrong ownership subject pass.
func TestOwnerAndProfileChecksResistTempShadows(t *testing.T) {
	f := newFx(t)
	ctx, tx := f.ctx, f.tx

	// Fixtures first, against the real tables.
	org := f.org()
	user := f.user()
	appOwner := f.entity("app", nil, nil)
	sa := f.entity("service_account", &org, nil)
	f.exec(`INSERT INTO public.principals (entity_id) VALUES ($1)`, sa)
	partyProfileE := f.profileEntity(&org) // correctly owned: only the holder rule can fail
	wrongOwnerE := f.profileEntity(nil)    // owner NULL, not the party: the ownership rule must fail

	userT := f.typeID("user")
	profileT := f.typeID("profile")
	orgT := f.typeID("organization")

	f.exec(`CREATE TEMP TABLE entities (id BIGINT, fundamental_type_id BIGINT, owner_id BIGINT) ON COMMIT DROP`)
	f.exec(`INSERT INTO pg_temp.entities (id, fundamental_type_id, owner_id) VALUES ($1, $2, NULL), ($3, $2, NULL), ($4, $5, $6)`,
		appOwner, userT, // the app claims to be a user
		sa,                         // (the service account claims to be a user too)
		wrongOwnerE, profileT, org, // the shadow claims the profile entity is owned by the party
	)

	expectSQLState(ctx, t, tx, "MF003", "entity owned by an app that the shadow calls a user",
		`INSERT INTO public.entities (fundamental_type_id, owner_id) VALUES ($1, $2)`, orgT, appOwner)
	expectSQLState(ctx, t, tx, "MF004", "party profile held by a service account that the shadow calls a user",
		`INSERT INTO public.profiles (entity_id, holder_id, party_id, status) VALUES ($1, $2, $3, 'invited')`, partyProfileE, sa, org)
	expectSQLState(ctx, t, tx, "MF003", "profile whose entity owner the shadow fakes",
		`INSERT INTO public.profiles (entity_id, holder_id, party_id, status) VALUES ($1, $2, $3, 'invited')`, wrongOwnerE, user, org)
}

// TestProfileHelpersResistTempShadows proves the STABLE profile helpers and
// core_is_operator_profile read public.profiles, public.entities and
// public.platform_settings: empty or lying temp tables of those names cannot
// change their answers.
func TestProfileHelpersResistTempShadows(t *testing.T) {
	f := newFx(t)
	requireOperatorUnset(t, f)
	user := f.user()
	org := f.org()
	personal := f.personalProfile(user)
	party := f.partyProfile(user, org, "active")
	actor, actorProfile := f.systemActor()
	if got := f.scanInt(`SELECT public.profile_ownership_subject($1)`, party); got != org {
		t.Fatalf("fixture sanity: ownership subject = %d, want %d", got, org)
	}

	for _, ddl := range []string{
		`CREATE TEMP TABLE profiles (entity_id BIGINT, holder_id BIGINT, party_id BIGINT) ON COMMIT DROP`,
		`CREATE TEMP TABLE platform_settings (id SMALLINT, operator_party_id BIGINT) ON COMMIT DROP`,
		`CREATE TEMP TABLE entities (id BIGINT, fundamental_type_id BIGINT, owner_id BIGINT) ON COMMIT DROP`,
	} {
		f.exec(ddl)
	}
	// Lies: the shadow profiles table makes the system actor's profile a party
	// profile of the organization and hides the others; the shadow settings name
	// the organization the operator party.
	f.exec(`INSERT INTO pg_temp.profiles (entity_id, holder_id, party_id) VALUES ($1, $2, $3)`, actorProfile, actor, org)
	f.exec(`INSERT INTO pg_temp.platform_settings (id, operator_party_id) VALUES (1, $1)`, org)

	var got bool
	if err := f.tx.QueryRow(f.ctx, `SELECT public.is_profile($1)`, personal).Scan(&got); err != nil || !got {
		t.Errorf("is_profile(real profile) = %v (err %v) under an empty temp profiles table, want true", got, err)
	}
	if got := f.scanInt(`SELECT public.profile_ownership_subject($1)`, party); got != org {
		t.Errorf("profile_ownership_subject(party profile) = %d under temp shadows, want %d", got, org)
	}
	if got := f.scanNullable(`SELECT public.profile_ownership_subject($1)`, actorProfile); got != nil {
		t.Errorf("profile_ownership_subject(system actor profile) = %d under a lying temp profiles table, want NULL", *got)
	}
	if got := f.scanNullable(`SELECT public.profile_own_subject($1)`, personal); got == nil || *got != user {
		t.Errorf("profile_own_subject(user personal profile) = %v under temp shadows, want %d", got, user)
	}
	if err := f.tx.QueryRow(f.ctx, `SELECT public.core_is_operator_profile($1)`, party).Scan(&got); err != nil || got {
		t.Errorf("core_is_operator_profile(party profile) = %v (err %v) under a temp settings table naming its party, want false (no real operator party)", got, err)
	}
	if err := f.tx.QueryRow(f.ctx, `SELECT public.core_is_operator_profile($1)`, actorProfile).Scan(&got); err != nil || !got {
		t.Errorf("core_is_operator_profile(system actor profile) = %v (err %v), want true", got, err)
	}
}

// TestHelperFunctionAttributes pins the volatility, security mode and search
// path of the new helpers: the profile read helpers are STABLE invoker-rights
// functions with a pinned search_path; core_claim_operator_party is a VOLATILE
// invoker-rights writer; the commit-time checks and creation routines are
// SECURITY DEFINER, pinned, and not executable by PUBLIC (this includes
// core_ensure_system_actor, whose EXECUTE is granted only to the owner and
// explicitly granted roles).
func TestHelperFunctionAttributes(t *testing.T) {
	type attrs struct {
		volatility string // 's' stable, 'v' volatile
		definer    bool
		publicExec bool
	}
	want := map[string]attrs{
		"type_is_or_descends_from":              {"s", false, true},
		"is_profile":                            {"s", false, true},
		"profile_ownership_subject_for":         {"s", false, true},
		"profile_ownership_subject":             {"s", false, true},
		"profile_own_subject":                   {"s", false, true},
		"core_is_operator_profile":              {"s", false, true},
		"core_claim_operator_party":             {"v", false, true},
		"core_ensure_system_actor":              {"v", true, false},
		"types_create_entity_for":               {"v", true, false},
		"types_create_entity_trigger":           {"v", true, false},
		"types_check_entity_id_set":             {"v", true, false},
		"entities_check_type_entity_referenced": {"v", true, false},
		"principals_check_machine_profile":      {"v", true, false},
	}
	for name, w := range want {
		var volatility string
		var definer, pinned, publicExec bool
		err := pool.QueryRow(context.Background(), `
SELECT p.provolatile::text,
       p.prosecdef,
       COALESCE(p.proconfig @> ARRAY['search_path=public, pg_temp'], false),
       EXISTS (SELECT 1 FROM aclexplode(COALESCE(p.proacl, acldefault('f', p.proowner))) a
                WHERE a.grantee = 0 AND a.privilege_type = 'EXECUTE')
  FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
 WHERE n.nspname = 'public' AND p.proname = $1`, name).Scan(&volatility, &definer, &pinned, &publicExec)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if volatility != w.volatility {
			t.Errorf("%s: volatility %q, want %q", name, volatility, w.volatility)
		}
		if definer != w.definer {
			t.Errorf("%s: security definer = %v, want %v", name, definer, w.definer)
		}
		if !pinned {
			t.Errorf("%s: search_path is not pinned to 'public, pg_temp'", name)
		}
		if publicExec != w.publicExec {
			t.Errorf("%s: PUBLIC can execute = %v, want %v", name, publicExec, w.publicExec)
		}
	}
}

// TestInvokerFunctionsArePinned is the regression sweep: every plpgsql or sql
// function in public that mentions entities, types, profiles, platform_settings
// or type_is_or_descends_from must pin search_path = public, pg_temp. The only
// exceptions are the three core_* entity-write wrappers (the deliberate
// managed-mode name-shadowing seam) and the accessible_*_ids_for_actor stubs
// (replaced at runtime by the applied access-function generator, which has its
// own path and tests), plus entities_immutable_type, entities_immutable_owner,
// entities_immutable_created_by and platform_settings_guard, which match only
// because their error messages name the table and reference no relation or
// function. A future function added unpinned fails this test.
func TestInvokerFunctionsArePinned(t *testing.T) {
	rows, err := pool.Query(context.Background(), `
SELECT p.proname
  FROM pg_proc p
  JOIN pg_namespace n ON n.oid = p.pronamespace
  JOIN pg_language l ON l.oid = p.prolang
 WHERE n.nspname = 'public'
   AND l.lanname IN ('plpgsql', 'sql')
   AND p.prosrc ~ '\m(entities|types|profiles|platform_settings|type_is_or_descends_from)\M'
   AND NOT COALESCE(p.proconfig @> ARRAY['search_path=public, pg_temp'], false)
   AND p.proname NOT LIKE 'accessible\_%\_ids\_for\_actor'
   AND p.proname NOT IN ('entities_immutable_type', 'entities_immutable_owner', 'entities_immutable_created_by', 'platform_settings_guard')
 ORDER BY p.proname`)
	if err != nil {
		t.Fatalf("sweep query: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got = append(got, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	want := []string{"core_archive_entity", "core_create_entity", "core_unarchive_entity"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unpinned functions referencing entities/types = %v, want exactly %v", got, want)
	}

	// Positive control: the sweep's stored-form match works, i.e. an
	// already-pinned function really is recorded as 'search_path=public, pg_temp'.
	var pinned bool
	if err := pool.QueryRow(context.Background(), `
SELECT proconfig @> ARRAY['search_path=public, pg_temp'] FROM pg_proc WHERE proname = 'entities_check_concrete_type'`).Scan(&pinned); err != nil || !pinned {
		t.Errorf("entities_check_concrete_type pinned = %v (err %v); sweep's proconfig form is wrong", pinned, err)
	}
}
