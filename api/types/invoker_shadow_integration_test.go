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
	"fmt"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"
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
	var id int64
	if err := tx.QueryRow(ctx, `SELECT (public.core_create_entity($1)).id`, txTypeID(ctx, t, tx, typeSlug)).Scan(&id); err != nil {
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
	saE := txNewEntity(ctx, t, tx, "service_account")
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

// TestSubtypeChecksResistSchemaShadowedFunction proves the subtype triggers and
// entities_owner_default_self call public.type_is_or_descends_from: a
// same-named function in a schema ahead of public on the caller's search_path
// cannot change their answer.
func TestSubtypeChecksResistSchemaShadowedFunction(t *testing.T) {
	ctx, tx := shadowTx(t)

	appE := txNewEntity(ctx, t, tx, "app")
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

	// Flip the shadow to false: a service_account must still own itself
	// (entities_owner_default_self).
	if _, err := tx.Exec(ctx, fmt.Sprintf(`CREATE OR REPLACE FUNCTION %s.type_is_or_descends_from(bigint, text) RETURNS boolean LANGUAGE sql AS 'SELECT false'`, schema)); err != nil {
		t.Fatalf("replace shadow function: %v", err)
	}
	var id, owner *int64
	if err := tx.QueryRow(ctx, `
INSERT INTO public.entities (fundamental_type_id) VALUES ($1) RETURNING id, owner_id`, saT).Scan(&id, &owner); err != nil {
		t.Fatalf("insert service_account entity: %v", err)
	}
	if owner == nil || id == nil || *owner != *id {
		t.Errorf("service_account owner_id = %v, want self (%v) under a false function shadow", owner, id)
	}
}

// TestInvokerFunctionsArePinned is the regression sweep: every plpgsql or sql
// function in public that mentions entities, types or type_is_or_descends_from
// must pin search_path = public, pg_temp. The only exceptions are the four
// core_* entity-write wrappers (the deliberate managed-mode name-shadowing
// seam) and the accessible_*_ids_for_actor stubs (replaced at runtime by the
// applied access-function generator, which has its own path and tests), plus
// entities_immutable_type and entities_immutable_owner, which match only
// because their error messages say "entities:" and reference no relation or
// function. A
// future function added unpinned fails this test.
func TestInvokerFunctionsArePinned(t *testing.T) {
	rows, err := pool.Query(context.Background(), `
SELECT p.proname
  FROM pg_proc p
  JOIN pg_namespace n ON n.oid = p.pronamespace
  JOIN pg_language l ON l.oid = p.prolang
 WHERE n.nspname = 'public'
   AND l.lanname IN ('plpgsql', 'sql')
   AND p.prosrc ~ '\m(entities|types|type_is_or_descends_from)\M'
   AND NOT COALESCE(p.proconfig @> ARRAY['search_path=public, pg_temp'], false)
   AND p.proname NOT LIKE 'accessible\_%\_ids\_for\_actor'
   AND p.proname NOT IN ('entities_immutable_type', 'entities_immutable_owner')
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
	want := []string{"core_archive_entity", "core_create_entity", "core_create_entity_with_owner", "core_unarchive_entity"}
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
