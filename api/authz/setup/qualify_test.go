package setup_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/moduleforge/core-api/authz/setup"
)

// allCanonicalNames returns the relations plus the functions.
func allCanonicalNames() []string {
	return append(append([]string{}, setup.CanonicalRelations...), setup.CanonicalFunctions...)
}

// TestCanonicalNames_IdentityModelAdditions pins the names the scope-aware
// arms added to the canonical lists (the own arm's authz_operations relation
// and profile_own_subject function). app-mfmanager's managed-mode rewriter
// must list the same names.
func TestCanonicalNames_IdentityModelAdditions(t *testing.T) {
	t.Parallel()
	has := func(list []string, name string) bool {
		for _, n := range list {
			if n == name {
				return true
			}
		}
		return false
	}
	if !has(setup.CanonicalRelations, "authz_operations") {
		t.Errorf("canonical relations %v missing authz_operations", setup.CanonicalRelations)
	}
	for _, fn := range []string{"type_is_or_descends_from", "profile_own_subject"} {
		if !has(setup.CanonicalFunctions, fn) {
			t.Errorf("canonical functions %v missing %s", setup.CanonicalFunctions, fn)
		}
	}
}

// publicSchemas maps every canonical name to "public".
func publicSchemas() map[string]string {
	m := map[string]string{}
	for _, n := range allCanonicalNames() {
		m[n] = "public"
	}
	return m
}

func TestQualifyIdentifiers_Cases(t *testing.T) {
	t.Parallel()
	schemas := publicSchemas()
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"bare relation", "SELECT 1 FROM entities e", `SELECT 1 FROM "public"."entities" e`},
		{"bare function", "WHERE type_is_or_descends_from(e.x, 'a')", `WHERE "public"."type_is_or_descends_from"(e.x, 'a')`},
		{"string literal untouched", "SELECT 'entities and grants' FROM grants", `SELECT 'entities and grants' FROM "public"."grants"`},
		{"escaped quote in literal", "SELECT 'it''s entities' FROM types", `SELECT 'it''s entities' FROM "public"."types"`},
		{"line comment untouched", "SELECT 1 -- from entities\nFROM grants", "SELECT 1 -- from entities\nFROM \"public\".\"grants\""},
		{"block comment untouched", "SELECT /* entities */ 1 FROM types", `SELECT /* entities */ 1 FROM "public"."types"`},
		{"unterminated block comment", "SELECT 1 /* entities", "SELECT 1 /* entities"},
		{"dotted reference untouched", "SELECT e.entities, ac.grants FROM entities e", `SELECT e.entities, ac.grants FROM "public"."entities" e`},
		{"dotted with space after dot", "SELECT e. entities FROM grants", `SELECT e. entities FROM "public"."grants"`},
		{"already quoted", `FROM "public"."entities" e`, `FROM "public"."entities" e`},
		{"already qualified bare schema", `FROM public.entities e`, `FROM public.entities e`},
		{"mixed case", "FROM Entities E JOIN GRANTS g", `FROM "public"."entities" E JOIN "public"."grants" g`},
		{"dollar delimiters", "AS $$\nSELECT 1 FROM entities\n$$;", "AS $$\nSELECT 1 FROM \"public\".\"entities\"\n$$;"},
		{"cte and header untouched", "CREATE OR REPLACE FUNCTION accessible_x_ids_for_actor(a BIGINT) AS $$ WITH RECURSIVE ActorChain AS (SELECT 1) SELECT * FROM ActorChain $$;",
			"CREATE OR REPLACE FUNCTION accessible_x_ids_for_actor(a BIGINT) AS $$ WITH RECURSIVE ActorChain AS (SELECT 1) SELECT * FROM ActorChain $$;"},
		{"longer identifiers untouched", "FROM entities_view v JOIN my_grants m", "FROM entities_view v JOIN my_grants m"},
		{"composite style arm", "SELECT e.id FROM entities e\nUNION\nSELECT n.id FROM namespaces n JOIN entities e2 ON e2.id = n.entity_id",
			"SELECT e.id FROM \"public\".\"entities\" e\nUNION\nSELECT n.id FROM namespaces n JOIN \"public\".\"entities\" e2 ON e2.id = n.entity_id"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, _ := setup.QualifyIdentifiers(tc.in, schemas)
			if got != tc.want {
				t.Errorf("rewrite mismatch\n in:   %q\n got:  %q\n want: %q", tc.in, got, tc.want)
			}
			// Rewriting twice is a no-op.
			again, counts := setup.QualifyIdentifiers(got, schemas)
			if again != got {
				t.Errorf("second rewrite changed text\n first:  %q\n second: %q", got, again)
			}
			if len(counts) != 0 {
				t.Errorf("second rewrite counted occurrences: %v", counts)
			}
		})
	}
}

func TestQualifyIdentifiers_NonPublicSchemaIsQuoted(t *testing.T) {
	t.Parallel()
	got, counts := setup.QualifyIdentifiers("FROM entities e, entities f", map[string]string{"entities": `We"ird`})
	want := `FROM "We""ird"."entities" e, "We""ird"."entities" f`
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if counts["entities"] != 2 {
		t.Errorf("counts[entities] = %d, want 2", counts["entities"])
	}
}

func TestQualifyIdentifiers_GeneratedTextOnlyRewritesCanonical(t *testing.T) {
	t.Parallel()
	raw, err := setup.GenerateFuncs(setup.NewGrantTableGenerator(), []string{"natural_person"})
	if err != nil {
		t.Fatalf("GenerateFuncs: %v", err)
	}
	got, counts := setup.QualifyIdentifiers(raw, publicSchemas())
	for _, n := range allCanonicalNames() {
		if counts[n] == 0 {
			t.Errorf("canonical name %q was not rewritten", n)
		}
	}
	if left := setup.BareCanonicalCounts(got); len(left) != 0 {
		t.Errorf("bare canonical names remain after rewrite: %v", left)
	}
	for _, keep := range []string{
		"CREATE OR REPLACE FUNCTION accessible_natural_person_ids_for_actor(",
		"ActorChain AS (", "WildcardAdmin AS (", "GrantedTarget AS (", "TargetChain AS (",
		"'natural_person'",
	} {
		if !strings.Contains(got, keep) {
			t.Errorf("expected rewritten text to keep %q", keep)
		}
	}
}

// TestGenerateFuncs_CanonicalNamesAppearBare locks the coupling with
// app-mfmanager's managed-mode rewriter (api/pgownership/accessfuncs.go),
// which schema-qualifies GenerateFuncs output itself and FAILS CLOSED if any
// canonical name stops appearing bare, or if the generator starts emitting
// them already qualified. ApplyFuncs qualifies the text only after generation,
// so the generated text must stay unqualified. If this test fails, the change
// breaks app-mfmanager's provisioning; coordinate before changing it.
func TestGenerateFuncs_CanonicalNamesAppearBare(t *testing.T) {
	t.Parallel()
	out, err := setup.GenerateFuncs(setup.NewGrantTableGenerator(), []string{"natural_person", "tag"})
	if err != nil {
		t.Fatalf("GenerateFuncs: %v", err)
	}
	bare := setup.BareCanonicalCounts(out)
	// The identity model's additions to the canonical lists must appear bare.
	for _, name := range []string{"authz_operations", "profile_own_subject"} {
		if bare[name] == 0 {
			t.Errorf("identity-model canonical name %q does not appear bare in GenerateFuncs output", name)
		}
	}
	for _, name := range allCanonicalNames() {
		if bare[name] == 0 {
			t.Errorf("canonical name %q does not appear bare in GenerateFuncs output", name)
		}
		if strings.Contains(out, `"`+name+`"`) {
			t.Errorf("canonical name %q appears double-quoted in GenerateFuncs output", name)
		}
		if regexp.MustCompile(`(?i)[\w"]\s*\.\s*` + regexp.QuoteMeta(name) + `\b`).MatchString(out) {
			t.Errorf("canonical name %q appears schema-qualified in GenerateFuncs output", name)
		}
	}
}

// --- selection logic over a stubbed query result ---

type stubRow struct {
	schemas []string
	err     error
}

func (r stubRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*(dest[0].(*[]string)) = r.schemas
	return nil
}

// stubQuerier answers the resolution queries from a name -> schemas table and
// records which names were looked up.
func stubQuerier(table map[string][]string, asked *[]string) setup.QuerierFunc {
	return func(_ context.Context, _ string, args ...any) pgx.Row {
		name := args[0].(string)
		if asked != nil {
			*asked = append(*asked, name)
		}
		return stubRow{schemas: table[name]}
	}
}

func allIn(schemas ...string) map[string][]string {
	m := map[string][]string{}
	for _, n := range allCanonicalNames() {
		m[n] = schemas
	}
	return m
}

func TestQualifyGenerated_Selection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	const sql = "SELECT 1 FROM entities e WHERE type_is_or_descends_from(e.t, 'x')"

	t.Run("public preferred", func(t *testing.T) {
		t.Parallel()
		got, err := setup.QualifyGenerated(ctx, stubQuerier(allIn("public", "other"), nil), sql)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(got, `"public"."entities"`) || !strings.Contains(got, `"public"."type_is_or_descends_from"`) {
			t.Errorf("expected public qualification, got %q", got)
		}
	})
	t.Run("public chosen even when not listed first", func(t *testing.T) {
		t.Parallel()
		got, err := setup.QualifyGenerated(ctx, stubQuerier(allIn("a", "public", "b"), nil), sql)
		if err != nil || !strings.Contains(got, `"public"."entities"`) {
			t.Errorf("got %q, err %v", got, err)
		}
	})
	t.Run("single non-public schema", func(t *testing.T) {
		t.Parallel()
		got, err := setup.QualifyGenerated(ctx, stubQuerier(allIn("tenant"), nil), sql)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !strings.Contains(got, `"tenant"."entities"`) || !strings.Contains(got, `"tenant"."type_is_or_descends_from"`) {
			t.Errorf("expected tenant qualification, got %q", got)
		}
	})
	t.Run("ambiguous among non-public schemas", func(t *testing.T) {
		t.Parallel()
		_, err := setup.QualifyGenerated(ctx, stubQuerier(allIn("a", "b"), nil), sql)
		if err == nil || !strings.Contains(err.Error(), "entities") || !strings.Contains(err.Error(), "a, b") {
			t.Errorf("expected ambiguity error naming candidates, got %v", err)
		}
	})
	t.Run("absent everywhere", func(t *testing.T) {
		t.Parallel()
		_, err := setup.QualifyGenerated(ctx, stubQuerier(map[string][]string{}, nil), sql)
		if err == nil || !strings.Contains(err.Error(), `"entities"`) {
			t.Errorf("expected error naming the object, got %v", err)
		}
	})
	t.Run("only names present in the text are resolved", func(t *testing.T) {
		t.Parallel()
		var asked []string
		got, err := setup.QualifyGenerated(ctx, stubQuerier(map[string][]string{"entities": {"public"}, "type_is_or_descends_from": {"public"}}, &asked), sql+" -- grants")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(asked) != 2 {
			t.Errorf("expected lookups for entities and the function only, got %v", asked)
		}
		_ = got
	})
	t.Run("no canonical names is a no-op without queries", func(t *testing.T) {
		t.Parallel()
		var asked []string
		const deny = "CREATE OR REPLACE FUNCTION accessible_x_ids_for_actor(a BIGINT) RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$\nSELECT 0::BIGINT WHERE FALSE\n$$;"
		got, err := setup.QualifyGenerated(ctx, stubQuerier(nil, &asked), deny)
		if err != nil || got != deny || len(asked) != 0 {
			t.Errorf("got %q, err %v, asked %v", got, err, asked)
		}
	})
}
