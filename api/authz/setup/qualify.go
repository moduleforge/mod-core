package setup

// qualify.go implements the schema-qualification step ApplyFuncs runs between
// GenerateFuncs and Exec. The generated access-function text is deliberately
// unqualified (see the package doc comment); this file resolves the schema
// each canonical name lives in and rewrites every bare occurrence to
// "<schema>"."<name>" so that a session-local temp table or an
// earlier-schema object cannot change an access function's result set.
//
// The resolution queries and the tokenizer are ported from
// app-mfmanager/api/pgownership (moduleschema.go's resolveRelationSchema,
// accessfuncs.go's resolveFunctionSchema and qualifyIdentifiers). They are
// copied rather than imported so mod-core does not depend on app-mfmanager.

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// canonicalRelations are the relations GrantTableGenerator's emitted text
// names unqualified (sharedCTEPrefix and GenerateForResource in
// grant_table.go). The body's own CTE names (ActorChain, WildcardAdmin,
// GrantedTarget, TargetChain) are lexically scoped and deliberately absent:
// qualifying one would be a syntax error, not a hardening.
//
// COUPLING: this set and canonicalFunctions must match the canonical relation
// and function lists in app-mfmanager's api/pgownership/accessfuncs.go
// (accessFuncCanonicalRelations / accessFuncCanonicalFunction), whose
// managed-mode rewriter fails closed if any of these stops appearing bare in
// GenerateFuncs output. The relation authz_operations (read by the own arm's
// ownership_confers test) and the function profile_own_subject (the own arm's
// subject) were added together, and app-mfmanager's single function constant
// must become a list holding both functions, in lockstep with this change.
// TestGenerateFuncs_CanonicalNamesAppearBare locks that contract; change the
// lists together.
var canonicalRelations = []string{
	"entities",
	"types",
	"grants",
	"authz_operations",
	"authz_actor_group_members",
	"authz_target_group_members",
}

// canonicalFunctions are the canonical functions the emitted text calls
// unqualified. They are resolved through pg_proc rather than pg_class. See the
// coupling note on canonicalRelations.
var canonicalFunctions = []string{
	"type_is_or_descends_from",
	"profile_own_subject",
}

// resolveRelationSchemaQuery answers, for one unqualified relation name,
// "which non-system schemas is there a relation by this name in?", ordered so
// that public sorts first when it is among them, then alphabetically. It is
// fully schema-qualified against pg_catalog and filters out information_schema
// and every pg_% schema, so neither the caller's search_path nor a temp table
// (pg_temp_N) can influence the answer. The relation kinds are those that can
// stand in a FROM/JOIN position. It aggregates, so it always returns exactly
// one row.
const resolveRelationSchemaQuery = `SELECT COALESCE(array_agg(n.nspname::text ORDER BY (n.nspname <> 'public'), n.nspname), ARRAY[]::text[])
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relname = $1
  AND c.relkind IN ('r', 'p', 'v', 'm', 'f')
  AND n.nspname <> 'information_schema'
  AND n.nspname NOT LIKE 'pg\_%'`

// resolveFunctionSchemaQuery is resolveRelationSchemaQuery's pg_proc
// counterpart. The inner DISTINCT makes it count schemas rather than
// overloads.
const resolveFunctionSchemaQuery = `SELECT COALESCE(array_agg(nspname ORDER BY (nspname <> 'public'), nspname), ARRAY[]::text[])
FROM (
  SELECT DISTINCT n.nspname::text AS nspname
  FROM pg_catalog.pg_proc p
  JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
  WHERE p.proname = $1
    AND n.nspname <> 'information_schema'
    AND n.nspname NOT LIKE 'pg\_%'
) s`

// schemaQuerier is the slice of pgx.Tx (or pgxpool.Pool) the resolution step
// needs. It is an interface so the selection logic can be tested against a
// stubbed query result.
type schemaQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// pickSchema applies the selection rule to the candidate schemas a
// resolution query returned: public wins whenever the name is there,
// otherwise the single schema that has it; it fails with an error naming the
// object when it exists nowhere, or naming the candidates when it is
// ambiguous among non-public schemas.
func pickSchema(kind, name string, schemas []string) (string, error) {
	for _, s := range schemas {
		if s == "public" {
			return s, nil
		}
	}
	switch len(schemas) {
	case 0:
		return "", fmt.Errorf("%s %q exists in no non-system schema, so the generated access function would carry a dangling reference", kind, name)
	case 1:
		return schemas[0], nil
	default:
		return "", fmt.Errorf("%s %q is not in `public` and exists in more than one other schema (%s), so which one the access function should reference cannot be determined", kind, name, strings.Join(schemas, ", "))
	}
}

func resolveSchema(ctx context.Context, q schemaQuerier, kind, query, name string) (string, error) {
	var schemas []string
	if err := q.QueryRow(ctx, query, name).Scan(&schemas); err != nil {
		return "", fmt.Errorf("resolve schema for %s %q: %w", kind, name, err)
	}
	return pickSchema(kind, name, schemas)
}

// qualifyGenerated rewrites every bare canonical reference in the generated
// DDL sql to its resolved, quoted, qualified form. Only names that actually
// appear bare in sql are resolved: a generator that names none of them (for
// example DenyingGenerator or PermissiveGenerator) yields sql unchanged and
// runs no query, and a missing name is never an error. The function header
// name, CTE names and any non-canonical name are left as written.
func qualifyGenerated(ctx context.Context, q schemaQuerier, sql string) (string, error) {
	present := bareCanonicalCounts(sql)
	if len(present) == 0 {
		return sql, nil
	}

	schemaFor := make(map[string]string, len(present))
	for _, rel := range canonicalRelations {
		if present[rel] == 0 {
			continue
		}
		schema, err := resolveSchema(ctx, q, "relation", resolveRelationSchemaQuery, rel)
		if err != nil {
			return "", err
		}
		schemaFor[rel] = schema
	}
	for _, fn := range canonicalFunctions {
		if present[fn] == 0 {
			continue
		}
		schema, err := resolveSchema(ctx, q, "function", resolveFunctionSchemaQuery, fn)
		if err != nil {
			return "", err
		}
		schemaFor[fn] = schema
	}

	qualified, _ := qualifyIdentifiers(sql, schemaFor)

	// Post-condition: a silently unqualified body is the defect this step
	// exists to prevent and is invisible afterwards, so re-scan.
	if remaining := bareCanonicalCounts(qualified); len(remaining) > 0 {
		return "", fmt.Errorf("%d canonical reference name(s) are still unqualified after rewriting (%v)", len(remaining), remaining)
	}
	return qualified, nil
}

// bareCanonicalCounts returns, per canonical name, how many bare occurrences
// sql contains. Names with no bare occurrence are omitted.
func bareCanonicalCounts(sql string) map[string]int {
	probe := make(map[string]string, len(canonicalRelations)+len(canonicalFunctions))
	for _, rel := range canonicalRelations {
		probe[rel] = "x"
	}
	for _, fn := range canonicalFunctions {
		probe[fn] = "x"
	}
	_, counts := qualifyIdentifiers(sql, probe)
	return counts
}

// isIdentStart and isIdentPart bound what qualifyIdentifiers treats as one
// unquoted SQL identifier token. `$` is a legal identifier continuation
// character in Postgres but never a leading one, which is what lets the `$$`
// body delimiters GenerateFuncs wraps each body in fall through to the
// punctuation path instead of being mistaken for a token.
func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9') || c == '$'
}

// qualifyIdentifiers rewrites every bare occurrence of a name in schemaFor to
// `"<schema>"."<name>"`, returning the rewritten text and a per-name count of
// occurrences rewritten. Names match case-insensitively (Postgres folds an
// unquoted identifier to lower case) and are emitted lower-cased and quoted,
// which is the same object the unquoted name would have resolved to.
//
// Ported from qualifyIdentifiers in
// app-mfmanager/api/pgownership/accessfuncs.go with the same skip rules. The
// scan skips, verbatim:
//
//   - single-quoted string literals, so the slug interpolated into the body's
//     type predicate is never treated as an identifier;
//   - double-quoted identifiers, so an already-qualified reference is left as
//     written and rewriting twice is a no-op;
//   - `--` line comments and `/* */` block comments;
//   - any identifier immediately preceded by `.`, so a column or alias
//     reference (`e.id`) is never mistaken for a relation of the same name.
//
// Dollar-quoted text is deliberately not skipped: GenerateFuncs wraps every
// body in `AS $$ ... $$`, so treating that as an opaque literal would skip the
// only text this function exists to rewrite.
func qualifyIdentifiers(sql string, schemaFor map[string]string) (string, map[string]int) {
	var b strings.Builder
	b.Grow(len(sql) + 32*len(schemaFor))
	counts := make(map[string]int, len(schemaFor))

	// prevSignificant is the last non-whitespace byte the scan passed outside
	// a literal or comment; only its `.`-ness is consulted.
	var prevSignificant byte

	for i, n := 0, len(sql); i < n; {
		c := sql[i]
		switch {
		case c == '\'' || c == '"':
			j := i + 1
			for j < n {
				if sql[j] == c {
					if j+1 < n && sql[j+1] == c { // doubled quote: an escape, not a terminator
						j += 2
						continue
					}
					j++
					break
				}
				j++
			}
			b.WriteString(sql[i:j])
			i = j
			prevSignificant = c

		case c == '-' && i+1 < n && sql[i+1] == '-':
			j := i
			for j < n && sql[j] != '\n' {
				j++
			}
			b.WriteString(sql[i:j])
			i = j

		case c == '/' && i+1 < n && sql[i+1] == '*':
			j := i + 2
			for j+1 < n && !(sql[j] == '*' && sql[j+1] == '/') {
				j++
			}
			if j+1 < n {
				j += 2
			} else {
				j = n
			}
			b.WriteString(sql[i:j])
			i = j

		case isIdentStart(c):
			j := i + 1
			for j < n && isIdentPart(sql[j]) {
				j++
			}
			name := strings.ToLower(sql[i:j])
			if schema, ok := schemaFor[name]; ok && prevSignificant != '.' {
				b.WriteString(pgx.Identifier{schema, name}.Sanitize())
				counts[name]++
			} else {
				b.WriteString(sql[i:j])
			}
			i = j
			prevSignificant = 'x'

		default:
			b.WriteByte(c)
			if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
				prevSignificant = c
			}
			i++
		}
	}

	return b.String(), counts
}
