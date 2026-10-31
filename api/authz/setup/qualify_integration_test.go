//go:build integration

package setup_test

// qualify_integration_test.go proves that setup.ApplyFuncs installs access
// functions whose canonical references are schema-qualified, so a
// session-local temp table cannot change a function's result set. It reuses
// grant_table_integration_test.go's harness (TestMain installs the real
// functions with setup.ApplyFuncs) and setupLocalAuthzSchema.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/moduleforge/core-api/authz/setup"
	"github.com/moduleforge/core-api/internal/authztest"
)

// installedSlugs mirrors the slugs TestMain passes to setup.ApplyFuncs.
var installedSlugs = []string{
	"natural_person", "organization", "service_account",
	"legal_entity", "authz_actor_group", "authz_target_group", "type",
}

// txAccessibleIDs runs accessible_<slug>_ids_for_actor on tx's connection and
// returns the sorted ids. slug is always a fixed literal from this file.
func txAccessibleIDs(t *testing.T, ctx context.Context, tx pgx.Tx, slug string, actor int64) []int64 {
	t.Helper()
	return txAccessibleIDsFor(t, ctx, tx, slug, actor, []int32{testOpID})
}

// txAccessibleIDsFor is txAccessibleIDs for an explicit p_op_ids array.
func txAccessibleIDsFor(t *testing.T, ctx context.Context, tx pgx.Tx, slug string, actor int64, ops []int32) []int64 {
	t.Helper()
	q := fmt.Sprintf(`SELECT entity_id FROM accessible_%s_ids_for_actor($1, $2::int[])`, slug)
	rows, err := tx.Query(ctx, q, actor, ops)
	if err != nil {
		t.Fatalf("txAccessibleIDs(%s): query: %v", slug, err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("txAccessibleIDs(%s): scan: %v", slug, err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("txAccessibleIDs(%s): rows: %v", slug, err)
	}
	slices.Sort(ids)
	return ids
}

func TestApplyFuncs_InstalledDefinitionIsQualified(t *testing.T) {
	ctx := context.Background()
	for _, slug := range installedSlugs {
		var prosrc string
		var proconfig []string
		err := pool.QueryRow(ctx, `
SELECT p.prosrc, p.proconfig
FROM pg_catalog.pg_proc p
WHERE p.pronamespace = 'public'::regnamespace
  AND p.proname = $1`, "accessible_"+slug+"_ids_for_actor").Scan(&prosrc, &proconfig)
		if err != nil {
			t.Fatalf("%s: read installed definition: %v", slug, err)
		}
		if bare := setup.BareCanonicalCounts(prosrc); len(bare) != 0 {
			t.Errorf("%s: installed body still names canonical references bare: %v", slug, bare)
		}
		for _, name := range append(append([]string{}, setup.CanonicalRelations...), setup.CanonicalFunctions...) {
			if !strings.Contains(prosrc, `"public"."`+name+`"`) {
				t.Errorf("%s: installed body does not contain %q", slug, `"public"."`+name+`"`)
			}
		}
		if proconfig != nil {
			t.Errorf("%s: proconfig = %v, want NULL (no SET clause)", slug, proconfig)
		}
	}
}

// TestApplyFuncs_InstalledDefinitionQualifiesIdentityModelNames pins the two
// names the scope-aware arms added to the canonical lists: the installed body
// names authz_operations and profile_own_subject schema-qualified, never bare.
func TestApplyFuncs_InstalledDefinitionQualifiesIdentityModelNames(t *testing.T) {
	ctx := context.Background()
	for _, slug := range installedSlugs {
		var prosrc string
		if err := pool.QueryRow(ctx, `
SELECT p.prosrc FROM pg_catalog.pg_proc p
WHERE p.pronamespace = 'public'::regnamespace AND p.proname = $1`, "accessible_"+slug+"_ids_for_actor").Scan(&prosrc); err != nil {
			t.Fatalf("%s: read installed definition: %v", slug, err)
		}
		for _, want := range []string{`"public"."authz_operations"`, `"public"."profile_own_subject"(p_actor_entity_id)`} {
			if !strings.Contains(prosrc, want) {
				t.Errorf("%s: installed body does not contain %q", slug, want)
			}
		}
		if bare := setup.BareCanonicalCounts(prosrc); bare["authz_operations"] != 0 || bare["profile_own_subject"] != 0 {
			t.Errorf("%s: installed body names an identity-model canonical bare: %v", slug, bare)
		}
	}
}

func TestApplyFuncs_ShadowResistance(t *testing.T) {
	ctx := context.Background()

	t.Run("temp grants wildcard row", func(t *testing.T) {
		actor := seedNaturalPerson(t, ctx)
		seedNaturalPerson(t, ctx) // another person the actor must not see
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		before := txAccessibleIDs(t, ctx, tx, "natural_person", actor)
		if _, err := tx.Exec(ctx, `CREATE TEMP TABLE grants (LIKE public.grants INCLUDING DEFAULTS)`); err != nil {
			t.Fatalf("create temp grants: %v", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO pg_temp.grants (actor_id, operation_id, target_id) VALUES ($1, $2, NULL)`, actor, testOpID); err != nil {
			t.Fatalf("insert temp grant: %v", err)
		}
		after := txAccessibleIDs(t, ctx, tx, "natural_person", actor)
		if !slices.Equal(before, after) {
			t.Errorf("temp grants shadow changed the result: before %v, after %v", before, after)
		}
	})

	t.Run("temp entities forging owner_id", func(t *testing.T) {
		actor := seedNaturalPerson(t, ctx)
		victim := seedNaturalPerson(t, ctx)
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		before := txAccessibleIDs(t, ctx, tx, "natural_person", actor)
		if _, err := tx.Exec(ctx, `CREATE TEMP TABLE entities (LIKE public.entities INCLUDING DEFAULTS)`); err != nil {
			t.Fatalf("create temp entities: %v", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO pg_temp.entities SELECT * FROM public.entities WHERE id = $1`, victim); err != nil {
			t.Fatalf("copy victim into temp entities: %v", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE pg_temp.entities SET owner_id = $1 WHERE id = $2`, actor, victim); err != nil {
			t.Fatalf("forge owner_id: %v", err)
		}
		after := txAccessibleIDs(t, ctx, tx, "natural_person", actor)
		if !slices.Equal(before, after) {
			t.Errorf("temp entities shadow changed the result: before %v, after %v", before, after)
		}
		if containsID(after, victim) {
			t.Errorf("forged ownership exposed victim %d: %v", victim, after)
		}
	})

	t.Run("temp authz_actor_group_members placing actor in wildcard group", func(t *testing.T) {
		actor := seedNaturalPerson(t, ctx)
		seedNaturalPerson(t, ctx)
		group := seedGroupEntity(t, ctx, "authz_actor_group")
		seedWildcardGrant(t, ctx, group)
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		before := txAccessibleIDs(t, ctx, tx, "natural_person", actor)
		if _, err := tx.Exec(ctx, `CREATE TEMP TABLE authz_actor_group_members (LIKE public.authz_actor_group_members INCLUDING DEFAULTS)`); err != nil {
			t.Fatalf("create temp members: %v", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO pg_temp.authz_actor_group_members (group_id, member_id) VALUES ($1, $2)`, group, actor); err != nil {
			t.Fatalf("insert temp member: %v", err)
		}
		after := txAccessibleIDs(t, ctx, tx, "natural_person", actor)
		if !slices.Equal(before, after) {
			t.Errorf("temp group-members shadow changed the result: before %v, after %v", before, after)
		}
	})

	// The two names the identity model added to the canonical lists. A shadow
	// earlier on the search path (here a dedicated schema; the installed body is
	// qualified, so it never consults the search path) must not change a result.
	shadowSchema := func(t *testing.T, ctx context.Context, tx pgx.Tx) {
		t.Helper()
		for _, stmt := range []string{
			`CREATE SCHEMA qual_shadow`,
			`SET LOCAL search_path = qual_shadow, public`,
		} {
			if _, err := tx.Exec(ctx, stmt); err != nil {
				t.Fatalf("%s: %v", stmt, err)
			}
		}
	}

	t.Run("shadow authz_operations marking impersonate as conferring", func(t *testing.T) {
		user, profile := seedUser(t, ctx)
		np := seedNaturalPersonOwnedBy(t, ctx, user)
		impersonate := authztest.OperationIDs("impersonate")
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		before := txAccessibleIDsFor(t, ctx, tx, "natural_person", profile, impersonate)
		if len(before) != 0 {
			t.Fatalf("setup: own arm must not confer impersonate; got %v", before)
		}
		shadowSchema(t, ctx, tx)
		if _, err := tx.Exec(ctx, `CREATE TABLE qual_shadow.authz_operations (id INT PRIMARY KEY, slug TEXT, ownership_confers BOOLEAN NOT NULL)`); err != nil {
			t.Fatalf("create shadow authz_operations: %v", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO qual_shadow.authz_operations SELECT id, slug, true FROM public.authz_operations`); err != nil {
			t.Fatalf("seed shadow authz_operations: %v", err)
		}
		after := txAccessibleIDsFor(t, ctx, tx, "natural_person", profile, impersonate)
		if !slices.Equal(before, after) {
			t.Errorf("shadow authz_operations changed the result: before %v, after %v", before, after)
		}
		if containsID(after, np) {
			t.Errorf("a forged ownership_confers exposed %d to impersonate: %v", np, after)
		}
	})

	t.Run("shadow profile_own_subject forging the own subject", func(t *testing.T) {
		user, _, err := authztest.SeedUser(ctx, pool)
		if err != nil {
			t.Fatal(err)
		}
		victim := seedNaturalPersonOwnedBy(t, ctx, user)
		party := seedOrganization(t, ctx, "Shadow Party")
		// A party profile has no own subject, so the real function lists nothing.
		actor, err := authztest.SeedPartyProfile(ctx, pool, user, party)
		if err != nil {
			t.Fatal(err)
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		before := txAccessibleIDs(t, ctx, tx, "natural_person", actor)
		shadowSchema(t, ctx, tx)
		// The forgery returns the profile's holder, as if a party profile were
		// the holder's personal profile.
		if _, err := tx.Exec(ctx, `CREATE FUNCTION qual_shadow.profile_own_subject(p BIGINT) RETURNS BIGINT
LANGUAGE sql STABLE AS $$ SELECT holder_id FROM public.profiles WHERE entity_id = p $$`); err != nil {
			t.Fatalf("create shadow profile_own_subject: %v", err)
		}
		var forged int64
		if err := tx.QueryRow(ctx, `SELECT profile_own_subject($1)`, actor).Scan(&forged); err != nil || forged != user {
			t.Fatalf("setup: the unqualified call must resolve to the shadow (got %d, err %v; want %d)", forged, err, user)
		}
		after := txAccessibleIDs(t, ctx, tx, "natural_person", actor)
		if !slices.Equal(before, after) {
			t.Errorf("shadow profile_own_subject changed the result: before %v, after %v", before, after)
		}
		if containsID(after, victim) {
			t.Errorf("a forged own subject exposed %d: %v", victim, after)
		}
	})
}

func TestApplyFuncs_OtherGenerators(t *testing.T) {
	ctx := context.Background()
	// Distinct slugs so the real functions installed by TestMain are untouched.
	const denySlug, permSlug = "qualtest_deny", "qualtest_perm"
	t.Cleanup(func() {
		for _, s := range []string{denySlug, permSlug} {
			_, _ = pool.Exec(ctx, fmt.Sprintf(`DROP FUNCTION IF EXISTS accessible_%s_ids_for_actor(BIGINT, INT[])`, s))
		}
	})
	actor := seedNaturalPerson(t, ctx)

	if err := setup.ApplyFuncs(ctx, pool, setup.DenyingGenerator(), []string{denySlug}); err != nil {
		t.Fatalf("ApplyFuncs(DenyingGenerator): %v", err)
	}
	if ids := accessibleIDs(t, ctx, denySlug, actor); len(ids) != 0 {
		t.Errorf("DenyingGenerator: expected empty set, got %v", ids)
	}

	if err := setup.ApplyFuncs(ctx, pool, setup.PermissiveGenerator(map[string]string{permSlug: "natural_persons"}), []string{permSlug}); err != nil {
		t.Fatalf("ApplyFuncs(PermissiveGenerator): %v", err)
	}
	if ids := accessibleIDs(t, ctx, permSlug, actor); !containsID(ids, actor) {
		t.Errorf("PermissiveGenerator: expected actor %d in result, got %v", actor, ids)
	}

	// Bodies naming no canonical reference are installed exactly as generated.
	var src string
	if err := pool.QueryRow(ctx, `SELECT prosrc FROM pg_catalog.pg_proc WHERE pronamespace = 'public'::regnamespace AND proname = $1`,
		"accessible_"+denySlug+"_ids_for_actor").Scan(&src); err != nil {
		t.Fatalf("read deny body: %v", err)
	}
	if strings.TrimSpace(src) != "SELECT 0::BIGINT WHERE FALSE" {
		t.Errorf("deny body = %q, want the generated text unchanged", src)
	}
}

func TestQualifyGenerated_ResolutionPreferencePublic(t *testing.T) {
	ctx := context.Background()
	raw, err := setup.GenerateFuncs(setup.NewGrantTableGenerator(), []string{"natural_person"})
	if err != nil {
		t.Fatalf("GenerateFuncs: %v", err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	for _, stmt := range []string{
		`CREATE SCHEMA qual_alt`,
		`CREATE TABLE qual_alt.entities (id BIGINT)`,
		`CREATE TABLE qual_alt.grants (id BIGINT)`,
		`CREATE TEMP TABLE entities (id BIGINT)`,
	} {
		if _, err := tx.Exec(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	got, err := setup.QualifyGenerated(ctx, tx, raw)
	if err != nil {
		t.Fatalf("QualifyGenerated: %v", err)
	}
	if strings.Contains(got, "qual_alt") || strings.Contains(got, "pg_temp") {
		t.Errorf("resolution chose a non-public schema:\n%s", got)
	}
	if !strings.Contains(got, `"public"."entities"`) || !strings.Contains(got, `"public"."grants"`) {
		t.Errorf("expected public qualification of entities and grants:\n%s", got)
	}
	if bare := setup.BareCanonicalCounts(got); len(bare) != 0 {
		t.Errorf("bare canonical names remain: %v", bare)
	}
}
