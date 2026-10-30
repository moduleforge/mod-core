// Package setup provides utilities for generating and applying SQL access
// policy functions at application startup.
//
// Access policy functions have the signature:
//
//	accessible_<slug>_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
//	  RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE
//
// These functions are referenced by list/search queries as JOIN targets.
// p_actor_entity_id is the acting profile's entity id. The p_op_ids parameter
// carries the satisfied-by closure for the requested operation (e.g.
// SatisfiedBy("read")); the access function uses it to look up grants over any
// of those operation IDs, and to decide whether ownership confers the
// operation.
// Because function bodies vary by Authorizer implementation, they are
// generated at runtime via CREATE OR REPLACE FUNCTION DDL rather than being
// baked into migration history.
//
// GrantTableGenerator, the production generator, emits a body that admits a
// row of the requested type through four arms: a wildcard grant (scope
// 'entity', NULL target); an entity-scope grant on the row, directly, through
// target groups, or on the row's exact type entity; an owned-scope grant on the
// row's owner, optionally narrowed to a type and its subtypes; and the own arm,
// for rows owned by profile_own_subject(p_actor_entity_id) (a user acting
// through their personal profile) when an operation in p_op_ids confers
// ownership. See GrantTableGenerator for the exact rules.
//
// # Row-filter hook
//
// A module whose single-row Authorize refuses a target in its prelude, before
// the arms (for example under an owning party's authentication policy), must
// apply the same gate on the list side. NewRowFilterGenerator wraps any
// generator so every row it admits, from every arm, passes through a
// module-supplied predicate:
//
//	<schema>.<function>(p_actor_entity_id BIGINT, p_entity_id BIGINT,
//	  p_owner_id BIGINT, p_session_id BIGINT, p_credential_id BIGINT,
//	  p_system_actor BOOLEAN) RETURNS BOOLEAN
//
// NULL and false drop the row. The access-function signature above does not
// change: BindAuthInputs binds the request's session id, credential id and
// system-actor marker (opctx.IsSystemActor) to the caller's transaction, and
// the generated call passes them to the predicate.
// A list query outside a bound transaction passes NULL for all three, and the
// predicate must treat that as untrusted (fail closed); the list then silently
// returns fewer rows. The predicate runs once per candidate row. See
// RowFilterGenerator for the full contract, and the paritytest package for
// checking a module's list functions against its Authorizer. Without the hook
// the generated text is unchanged.
//
// # Qualification of canonical references
//
// The text GenerateFuncs and GrantTableGenerator.GenerateForResource emit
// names the canonical relations (entities, types, grants, authz_operations,
// authz_actor_group_members, authz_target_group_members) and the functions
// type_is_or_descends_from and profile_own_subject bare, on purpose:
// app-mfmanager's managed-mode rewriter schema-qualifies that text itself and
// fails closed if a canonical name stops appearing bare, and downstream text
// tests depend on the same shape. A bare name re-resolves at call time against the calling session's
// search_path, so on the standalone path ApplyFuncs qualifies every canonical
// reference with its resolved schema before executing the DDL. Callers that
// bypass ApplyFuncs and execute GenerateFuncs output directly must qualify
// for themselves.
package setup

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// AccessFuncGenerator produces the SQL body for the access function targeting
// a given resource slug. The body is the SELECT statement only — the CREATE
// OR REPLACE FUNCTION wrapper is assembled by GenerateFuncs.
type AccessFuncGenerator interface {
	GenerateForResource(slug string) (string, error)
}

// GenerateFuncs assembles a single SQL string containing CREATE OR REPLACE
// FUNCTION statements for all the supplied resource slugs. Each function has
// the signature:
//
//	accessible_<slug>_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
//	  RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE
//
// The body of each function is obtained from gen. Slugs are processed in the
// order provided. An error from any generator call aborts and returns that
// error.
//
// The returned text is deliberately unqualified: canonical relation and
// function names appear bare (see the package doc comment). Callers that
// execute it directly, bypassing ApplyFuncs, must schema-qualify it
// themselves; otherwise each name re-resolves against the calling session's
// search_path on every call.
func GenerateFuncs(gen AccessFuncGenerator, slugs []string) (string, error) {
	var sb strings.Builder
	for i, slug := range slugs {
		body, err := gen.GenerateForResource(slug)
		if err != nil {
			return "", fmt.Errorf("setup.GenerateFuncs: generate body for %q: %w", slug, err)
		}

		if i > 0 {
			sb.WriteString("\n\n")
		}

		fmt.Fprintf(&sb,
			"CREATE OR REPLACE FUNCTION accessible_%s_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])\n"+
				"RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$\n"+
				"%s\n"+
				"$$;",
			slug, body,
		)
	}
	return sb.String(), nil
}

// ApplyFuncs generates the CREATE OR REPLACE FUNCTION DDL for all slugs and
// executes it inside a single transaction. The operation is idempotent: a
// subsequent call with the same generator and slugs replaces the existing
// function definitions with identical ones.
//
// ApplyFuncs is the standalone path and qualifies the generated DDL before
// executing it: inside the transaction it resolves the schema of each
// canonical name that appears bare in the text (preferring public, excluding
// information_schema and every pg_% schema, so a session-local temp table can
// never be chosen), rewrites each bare occurrence to "<schema>"."<name>", and
// only then executes. Resolution fails with an error naming the object when
// it exists in no schema, or naming the candidates when it is ambiguous among
// non-public schemas. A canonical name that does not appear in the text (as
// with DenyingGenerator or PermissiveGenerator) is not resolved and is never
// an error. The function header name, CTE names and any non-canonical name
// are left as written, and no SET clause is added to the created functions.
func ApplyFuncs(ctx context.Context, db *pgxpool.Pool, gen AccessFuncGenerator, slugs []string) error {
	sql, err := GenerateFuncs(gen, slugs)
	if err != nil {
		return fmt.Errorf("setup.ApplyFuncs: generate: %w", err)
	}

	tx, err := db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("setup.ApplyFuncs: begin tx: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // rollback on any path that doesn't commit

	sql, err = qualifyGenerated(ctx, tx, sql)
	if err != nil {
		return fmt.Errorf("setup.ApplyFuncs: qualify: %w", err)
	}

	if _, err := tx.Exec(ctx, sql); err != nil {
		return fmt.Errorf("setup.ApplyFuncs: exec DDL: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("setup.ApplyFuncs: commit: %w", err)
	}
	return nil
}

// PermissiveGenerator returns an AccessFuncGenerator that produces a body of
// the form:
//
//	SELECT entity_id FROM <table>
//
// for each resource slug, where <table> is looked up in tableForSlug. If a
// slug is not present in the map, GenerateForResource returns an error.
//
// Use this in test harnesses where authorization logic is not the focus and
// all entities should be accessible to any actor.
func PermissiveGenerator(tableForSlug map[string]string) AccessFuncGenerator {
	return &permissiveGen{tableForSlug: tableForSlug}
}

type permissiveGen struct {
	tableForSlug map[string]string
}

func (g *permissiveGen) GenerateForResource(slug string) (string, error) {
	table, ok := g.tableForSlug[slug]
	if !ok {
		return "", fmt.Errorf("permissive generator: no table mapping for slug %q", slug)
	}
	return fmt.Sprintf("SELECT entity_id FROM %s", table), nil
}

// DenyingGenerator returns an AccessFuncGenerator that produces a body of
// the form:
//
//	SELECT 0::BIGINT WHERE FALSE
//
// for every resource slug (returning the empty set). Use this in tests that
// verify deny paths — every access function returns no IDs, so all list
// queries return empty results.
func DenyingGenerator() AccessFuncGenerator {
	return &denyingGen{}
}

type denyingGen struct{}

func (*denyingGen) GenerateForResource(_ string) (string, error) {
	return "SELECT 0::BIGINT WHERE FALSE", nil
}
