package setup

// Test-only exports of the unexported qualification machinery, so the
// external setup_test package can exercise the tokenizer and the schema
// selection logic. This file is compiled only into test binaries.

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// CanonicalRelations and CanonicalFunctions expose the canonical name set.
var CanonicalRelations = canonicalRelations

var CanonicalFunctions = canonicalFunctions

// QualifyIdentifiers exposes the tokenizer.
func QualifyIdentifiers(sql string, schemaFor map[string]string) (string, map[string]int) {
	return qualifyIdentifiers(sql, schemaFor)
}

// BareCanonicalCounts exposes the per-name bare-occurrence scan, usable as a
// checker for "no canonical name is bare".
func BareCanonicalCounts(sql string) map[string]int { return bareCanonicalCounts(sql) }

// QuerierFunc adapts a function to the unexported schemaQuerier interface.
type QuerierFunc func(ctx context.Context, sql string, args ...any) pgx.Row

func (f QuerierFunc) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return f(ctx, sql, args...)
}

// QualifyGenerated exposes the resolve-and-rewrite step ApplyFuncs runs.
func QualifyGenerated(ctx context.Context, q interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}, sql string) (string, error) {
	return qualifyGenerated(ctx, q, sql)
}
