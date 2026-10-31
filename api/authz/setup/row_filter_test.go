package setup_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/moduleforge/core-api/authz/setup"
	"github.com/moduleforge/core-api/opctx"
)

const testRowFilter = "mod_example.access_row_permitted"

// rowFilterCall is the documented predicate call, argument order included, as
// RowFilterGenerator emits it for testRowFilter.
const rowFilterCall = testRowFilter + `(p_actor_entity_id, rf_e.id, rf_e.owner_id,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_session_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_credential_id', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('moduleforge.authz_system_actor', true), '')::BOOLEAN)`

func mustRowFilter(t *testing.T, inner setup.AccessFuncGenerator) *setup.RowFilterGenerator {
	t.Helper()
	g, err := setup.NewRowFilterGenerator(inner, testRowFilter)
	if err != nil {
		t.Fatalf("NewRowFilterGenerator: %v", err)
	}
	return g
}

func TestNewRowFilterGenerator_RejectsInvalidNames(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 64)
	for _, bad := range []string{
		"",
		"access_row_permitted",          // unqualified
		"a.b.c",                         // three parts
		"Mod_users.permitted",           // upper case
		`"mod_users".permitted`,         // quoted
		"mod_users.permitted()",         // call syntax
		"mod_users.permitted; DROP x",   // injection
		"mod_users .permitted",          // whitespace
		"1mod.permitted",                // leading digit
		"mod-users.permitted",           // hyphen
		"mod_users.permitted--",         // comment
		long + ".permitted",             // over-long schema
		"mod_users." + long,             // over-long function
		"pg_catalog.permitted",          // system schema
		"pg_temp.permitted",             // temp schema
		"information_schema.permitted",  // system schema
		"entities.permitted",            // canonical relation as schema
		"profile_own_subject.permitted", // canonical function as schema
	} {
		if _, err := setup.NewRowFilterGenerator(setup.NewGrantTableGenerator(), bad); err == nil {
			t.Errorf("NewRowFilterGenerator(%q): expected error", bad)
		}
	}
	if _, err := setup.NewRowFilterGenerator(nil, testRowFilter); err == nil {
		t.Error("NewRowFilterGenerator(nil inner): expected error")
	}
	for _, good := range []string{testRowFilter, "public.p", "mod_users_2.x_1", strings.Repeat("a", 63) + "." + strings.Repeat("b", 63)} {
		if _, err := setup.NewRowFilterGenerator(setup.NewGrantTableGenerator(), good); err != nil {
			t.Errorf("NewRowFilterGenerator(%q): unexpected error %v", good, err)
		}
	}
}

func TestRowFilterGenerator_ZeroValueRefuses(t *testing.T) {
	t.Parallel()
	if _, err := (&setup.RowFilterGenerator{}).GenerateForResource("tag"); err == nil {
		t.Error("zero RowFilterGenerator: expected error")
	}
	if _, err := setup.GenerateFuncs(&setup.RowFilterGenerator{}, []string{"tag"}); err == nil {
		t.Error("GenerateFuncs over a zero RowFilterGenerator: expected error")
	}
}

func TestRowFilterGenerator_PropagatesInnerError(t *testing.T) {
	t.Parallel()
	g := mustRowFilter(t, setup.NewGrantTableGenerator())
	if _, err := g.GenerateForResource("Bad'; slug"); err == nil {
		t.Error("expected the inner slug guard's error")
	}
}

// TestRowFilterGenerator_CallOncePerFunction: the hooked output keeps the
// signature, contains the inner body verbatim, and calls the predicate exactly
// once per function, with the documented argument order, after every arm.
func TestRowFilterGenerator_CallOncePerFunction(t *testing.T) {
	t.Parallel()
	inner := setup.NewGrantTableGenerator()
	g := mustRowFilter(t, inner)
	out, err := setup.GenerateFuncs(g, goldenSlugs)
	if err != nil {
		t.Fatalf("GenerateFuncs: %v", err)
	}
	if got := strings.Count(out, testRowFilter+"("); got != len(goldenSlugs) {
		t.Errorf("predicate call count = %d, want one per function (%d)", got, len(goldenSlugs))
	}
	if got := strings.Count(out, rowFilterCall); got != len(goldenSlugs) {
		t.Errorf("predicate call with documented argument order found %d times, want %d", got, len(goldenSlugs))
	}
	for _, slug := range goldenSlugs {
		sig := "CREATE OR REPLACE FUNCTION accessible_" + slug + "_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])\n" +
			"RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$\n"
		if !strings.Contains(out, sig) {
			t.Errorf("%s: signature changed; want %q", slug, sig)
		}
		body, err := inner.GenerateForResource(slug)
		if err != nil {
			t.Fatal(err)
		}
		hooked, err := g.GenerateForResource(slug)
		if err != nil {
			t.Fatal(err)
		}
		// The inner body (all five arm SELECTs) sits wholly inside the derived
		// table, and the predicate follows it: no arm is outside the filter.
		start := strings.Index(hooked, body)
		call := strings.Index(hooked, rowFilterCall)
		if start < 0 || call < 0 || call < start+len(body) {
			t.Errorf("%s: inner body must precede the predicate call inside the wrapper; got:\n%s", slug, hooked)
		}
		if strings.Count(hooked, "SELECT e.id FROM entities e") != 5 {
			t.Errorf("%s: expected the five arm SELECTs inside the wrapper", slug)
		}
	}
	checkGolden(t, "hooked", "grant_table_funcs_row_filter.golden.sql", out)
}

// appendingGen models a decorating generator (such as a module that appends
// its own UNION arm to the GrantTableGenerator body).
type appendingGen struct{ inner setup.AccessFuncGenerator }

const appendedArm = "\nUNION\nSELECT e.id FROM entities e WHERE e.id = 42"

func (g appendingGen) GenerateForResource(slug string) (string, error) {
	body, err := g.inner.GenerateForResource(slug)
	return body + appendedArm, err
}

func TestRowFilterGenerator_CoversDecoratorArms(t *testing.T) {
	t.Parallel()
	g := mustRowFilter(t, appendingGen{inner: setup.NewGrantTableGenerator()})
	out, err := g.GenerateForResource("tag")
	if err != nil {
		t.Fatal(err)
	}
	arm := strings.Index(out, appendedArm)
	call := strings.Index(out, rowFilterCall)
	if arm < 0 || call < 0 || arm > call {
		t.Errorf("appended arm must be inside the filtered derived table; got:\n%s", out)
	}
}

// TestRowFilterGenerator_QualificationLeavesHookAsWritten: the qualification
// step ApplyFuncs runs rewrites every canonical reference (including the
// wrapper's own entities join) and leaves the predicate name and the
// pg_catalog.current_setting calls as written. The canonical lists do not
// grow because of the hook.
func TestRowFilterGenerator_QualificationLeavesHookAsWritten(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	out, err := setup.GenerateFuncs(mustRowFilter(t, setup.NewGrantTableGenerator()), []string{"natural_person", "tag"})
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	got, err := setup.QualifyGenerated(ctx, stubQuerier(allIn("public"), &asked), out)
	if err != nil {
		t.Fatalf("QualifyGenerated: %v", err)
	}
	if want := strings.Count(out, rowFilterCall); want != 2 || strings.Count(got, rowFilterCall) != want {
		t.Errorf("the predicate call must survive qualification unchanged (%d before, %d after)", want, strings.Count(got, rowFilterCall))
	}
	if !strings.Contains(got, `JOIN "public"."entities" rf_e`) {
		t.Errorf("the wrapper's entities join must be qualified; got:\n%s", got)
	}
	if bare := setup.BareCanonicalCounts(got); len(bare) != 0 {
		t.Errorf("bare canonical names remain: %v", bare)
	}
	for _, name := range asked {
		if !slices.Contains(allCanonicalNames(), name) {
			t.Errorf("qualification resolved a non-canonical name %q", name)
		}
	}
	wantRelations := []string{"entities", "types", "grants", "authz_operations", "authz_actor_group_members", "authz_target_group_members"}
	wantFunctions := []string{"type_is_or_descends_from", "profile_own_subject"}
	if !slices.Equal(setup.CanonicalRelations, wantRelations) || !slices.Equal(setup.CanonicalFunctions, wantFunctions) {
		t.Errorf("canonical lists changed: %v / %v", setup.CanonicalRelations, setup.CanonicalFunctions)
	}
}

// recordingTx is a pgx.Tx whose Exec records its statement; every other
// method panics through the nil embedded interface.
type recordingTx struct {
	pgx.Tx
	sql  string
	args []any
	err  error
}

func (r *recordingTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	r.sql, r.args = sql, args
	return pgconn.CommandTag{}, r.err
}

func TestBindAuthInputs(t *testing.T) {
	t.Parallel()
	t.Run("no AuthContext", func(t *testing.T) {
		t.Parallel()
		tx := &recordingTx{}
		if err := setup.BindAuthInputs(context.Background(), tx); err == nil {
			t.Error("expected an error for a context without AuthContext")
		}
		if tx.sql != "" {
			t.Errorf("nothing may be bound without an AuthContext; ran %q", tx.sql)
		}
	})
	t.Run("binds session and credential transaction-locally", func(t *testing.T) {
		t.Parallel()
		tx := &recordingTx{}
		ctx := opctx.WithAuthContext(context.Background(), opctx.AuthContext{ProfileID: 9, SessionID: 4242, CredentialID: 0})
		if err := setup.BindAuthInputs(ctx, tx); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tx.sql, "pg_catalog.set_config($1, $2, true)") || !strings.Contains(tx.sql, "pg_catalog.set_config($3, $4, true)") || !strings.Contains(tx.sql, "pg_catalog.set_config($5, $6, true)") {
			t.Errorf("unexpected statement %q", tx.sql)
		}
		want := []any{"moduleforge.authz_session_id", "4242", "moduleforge.authz_credential_id", "0", "moduleforge.authz_system_actor", "false"}
		if !slices.Equal(tx.args, want) {
			t.Errorf("args = %v, want %v", tx.args, want)
		}
	})
	t.Run("binds the system-actor marker only for a trusted system actor", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name string
			ctx  context.Context
			want string
		}{
			{"system actor", opctx.WithSystemActor(context.Background(), 1, 9), "true"},
			{"sessionless user without marker", opctx.WithAuthContext(context.Background(), opctx.AuthContext{PrincipalID: 9, ProfileID: 9}), "false"},
			{"marker with impersonator", opctx.WithAuthContext(context.Background(), opctx.AuthContext{ProfileID: 9, ImpersonatorPrincipalID: 3, SessionID: 1, SystemActor: true}), "false"},
			{"marker with anonymous", opctx.WithAuthContext(context.Background(), opctx.AuthContext{ProfileID: 9, Anonymous: true, SystemActor: true}), "false"},
		} {
			tx := &recordingTx{}
			if err := setup.BindAuthInputs(tc.ctx, tx); err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if got := tx.args[len(tx.args)-1]; got != tc.want || tx.args[len(tx.args)-2] != "moduleforge.authz_system_actor" {
				t.Errorf("%s: args = %v, want system-actor value %q", tc.name, tx.args, tc.want)
			}
		}
	})
	t.Run("statement error is returned", func(t *testing.T) {
		t.Parallel()
		boom := errors.New("boom")
		ctx := opctx.WithAuthContext(context.Background(), opctx.AuthContext{ProfileID: 9})
		if err := setup.BindAuthInputs(ctx, &recordingTx{err: boom}); !errors.Is(err, boom) {
			t.Errorf("err = %v, want wrapping %v", err, boom)
		}
	})
}
