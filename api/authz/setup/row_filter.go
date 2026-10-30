package setup

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/moduleforge/core-api/opctx"
)

// The transaction-local settings BindAuthInputs writes and the row-filter
// wrapper reads. They are mod-core's own names: a module never reads or writes
// them directly, it receives their values as predicate arguments.
const (
	sessionIDSetting    = "moduleforge.authz_session_id"
	credentialIDSetting = "moduleforge.authz_credential_id"
	systemActorSetting  = "moduleforge.authz_system_actor"
)

// rowFilterTemplate wraps an inner generator's body. %[1]s is the inner body,
// %[2]s the validated predicate name, %[3]s, %[4]s and %[5]s the setting names.
//
// The predicate runs once over the inner body's deduplicated result, so every
// arm the inner body unions (including arms a decorating generator appends)
// passes through it. NULLIF maps the empty string current_setting returns for
// a setting that was bound earlier in the session but not in this transaction
// to NULL, the same as a setting that was never bound. current_setting is
// pg_catalog-qualified so the calling session's search_path cannot shadow it.
const rowFilterTemplate = `SELECT rf_row.entity_id FROM (
%[1]s
) AS rf_row(entity_id)
  JOIN entities rf_e ON rf_e.id = rf_row.entity_id
  WHERE %[2]s(p_actor_entity_id, rf_e.id, rf_e.owner_id,
    NULLIF(pg_catalog.current_setting('%[3]s', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('%[4]s', true), '')::BIGINT,
    NULLIF(pg_catalog.current_setting('%[5]s', true), '')::BOOLEAN)`

// rowFilterNamePattern accepts exactly schema.function, both lower_snake_case
// unquoted identifiers. The name is interpolated into SQL text, so anything
// else is rejected rather than quoted.
var rowFilterNamePattern = regexp.MustCompile(`^([a-z][a-z0-9_]*)\.([a-z][a-z0-9_]*)$`)

// maxIdentifierLen is PostgreSQL's identifier limit (NAMEDATALEN - 1). A longer
// identifier is silently truncated, which could make the call resolve to a
// different function, so it is rejected.
const maxIdentifierLen = 63

// RowFilterGenerator is an AccessFuncGenerator that passes every row another
// generator's body admits through a module-supplied SQL predicate. It is the
// list-side hook for an implementation-level gate that a module's single-row
// Authorize applies before the grant arms (for example an owning party's
// authentication policy): mod-core supplies the call and its arguments, the
// module supplies the predicate, and mod-core knows nothing of what it tests.
//
// Construct it with NewRowFilterGenerator; the zero value refuses to generate.
// Without it (NewGrantTableGenerator() or &GrantTableGenerator{} passed to
// GenerateFuncs or ApplyFuncs directly) the generated text is unchanged and no
// filter applies.
//
// # The predicate contract
//
// The module defines, and names to NewRowFilterGenerator as "schema.function":
//
//	<schema>.<function>(
//	    p_actor_entity_id BIGINT, -- the acting profile (the access function's own argument)
//	    p_entity_id       BIGINT, -- the candidate row's entities.id
//	    p_owner_id        BIGINT, -- the candidate row's entities.owner_id; NULL when unowned
//	    p_session_id      BIGINT, -- opctx.AuthContext.SessionID as bound; 0 = no session
//	    p_credential_id   BIGINT, -- opctx.AuthContext.CredentialID as bound; 0 = no credential
//	    p_system_actor    BOOLEAN -- opctx.IsSystemActor(ctx) as bound; false = not a system actor
//	) RETURNS BOOLEAN
//
// A row is listed only when the predicate returns true; false and NULL both
// drop it (fail closed). The arguments are positional, in this order.
//
// # How the authentication inputs arrive
//
// The access-function signature is unchanged, so every list query in every
// module keeps calling accessible_<slug>_ids_for_actor(actor, op_ids). The
// request's authentication inputs travel as transaction-local settings that
// BindAuthInputs writes from the request's opctx.AuthContext; the generated
// call reads them and passes them to the predicate.
//
// When no binding was made in the current transaction (the caller never
// called BindAuthInputs, or ran the list query outside the transaction it
// bound), p_session_id, p_credential_id and p_system_actor are all NULL. A
// bound context without a session or credential passes 0, never NULL, and a
// bound context that is not a system actor passes false, so the predicate can
// tell "no binding" apart from "bound, with no session" and from "bound, a
// trusted system actor" (p_system_actor true, the explicit
// opctx.AuthContext.SystemActor marker as read by opctx.IsSystemActor; a
// context that merely lacks a session and a credential is not one). The
// predicate decides
// what an unbound call may see; it should fail closed for any row its gate
// would refuse, because an unbound call is a caller that skipped the binding,
// not a trusted context. The consequence is silent: an unbound list query
// returns fewer rows rather than an error.
//
// # Cost
//
// The predicate runs once per row of the inner body's result, after
// deduplication, plus one primary-key lookup on entities for owner_id. For a
// wildcard actor that is every row of the type. The wrapped access function
// stays a single SELECT and is still inlined into the calling query. The
// predicate is called in a plain WHERE position, so a LANGUAGE sql STABLE
// predicate with no SET clause and no SECURITY DEFINER whose body is a single
// expression without subqueries is inlined too; one that reads tables (any
// realistic policy check) is called per row. Back its lookups with indexes on
// the owner and the session or credential ids.
//
// # Parity
//
// A module that adds an implementation-level gate to single-row Authorize
// must supply the same predicate here, with the same reading of the session
// and credential, or list and single-row checks disagree. The paritytest
// package compares the two for a module's own authorizer and predicate.
//
// # Qualification
//
// The predicate name is emitted exactly as given and is never treated as a
// canonical name: ApplyFuncs' qualification step leaves it as written (it is
// already schema-qualified) and qualifies the wrapper's own entities
// reference like any other.
type RowFilterGenerator struct {
	inner     AccessFuncGenerator
	predicate string
}

// NewRowFilterGenerator returns a generator that filters inner's body through
// predicate, a "schema.function" name of lower_snake_case identifiers (see
// RowFilterGenerator for the function's contract). inner is ordinarily
// NewGrantTableGenerator(), or a module's decorating generator around it, so
// the filter also covers arms the decorator adds.
//
// It returns an error when inner is nil or predicate is not a valid name: not
// exactly two lower_snake_case identifiers, an identifier longer than 63
// bytes, a system schema (pg_*, information_schema), or a schema named like a
// canonical relation or function (the qualification step would rewrite it).
func NewRowFilterGenerator(inner AccessFuncGenerator, predicate string) (*RowFilterGenerator, error) {
	if inner == nil {
		return nil, errors.New("setup.NewRowFilterGenerator: nil inner generator")
	}
	if err := validateRowFilterName(predicate); err != nil {
		return nil, fmt.Errorf("setup.NewRowFilterGenerator: %w", err)
	}
	return &RowFilterGenerator{inner: inner, predicate: predicate}, nil
}

func validateRowFilterName(name string) error {
	m := rowFilterNamePattern.FindStringSubmatch(name)
	if m == nil {
		return fmt.Errorf("invalid row filter function name %q: want schema.function in lower_snake_case", name)
	}
	schema, fn := m[1], m[2]
	if len(schema) > maxIdentifierLen || len(fn) > maxIdentifierLen {
		return fmt.Errorf("invalid row filter function name %q: an identifier exceeds %d bytes", name, maxIdentifierLen)
	}
	if strings.HasPrefix(schema, "pg_") || schema == "information_schema" {
		return fmt.Errorf("invalid row filter function name %q: system schema", name)
	}
	if slices.Contains(canonicalRelations, schema) || slices.Contains(canonicalFunctions, schema) {
		return fmt.Errorf("invalid row filter function name %q: schema shares a canonical reference name", name)
	}
	return nil
}

// GenerateForResource returns inner's body for slug wrapped in the row filter.
// Errors from inner are returned wrapped.
func (g *RowFilterGenerator) GenerateForResource(slug string) (string, error) {
	if g == nil || g.inner == nil {
		return "", errors.New("RowFilterGenerator: not constructed with NewRowFilterGenerator")
	}
	body, err := g.inner.GenerateForResource(slug)
	if err != nil {
		return "", fmt.Errorf("RowFilterGenerator: %w", err)
	}
	return fmt.Sprintf(rowFilterTemplate, body, g.predicate, sessionIDSetting, credentialIDSetting, systemActorSetting), nil
}

// BindAuthInputs binds the request authentication inputs of ctx's
// opctx.AuthContext (SessionID, CredentialID and the system-actor marker, as
// opctx.IsSystemActor reports it) to tx as transaction-local
// settings, which access functions generated by a RowFilterGenerator pass to
// the module's predicate. Call it once per transaction, before the list
// queries, with the context of the request the transaction serves; binding
// again overwrites the earlier values.
//
// The binding lasts until tx commits or rolls back and does not leak to later
// transactions on the same pooled connection. It must be made on the same
// transaction as the list queries: a list query run outside it (for example
// directly on a pool) sees no binding, and the predicate receives NULL for
// all three inputs. The binding is as trustworthy as the code that makes it, like
// any argument an application passes to SQL.
//
// It returns an error when ctx carries no AuthContext, or when the statement
// fails.
func BindAuthInputs(ctx context.Context, tx pgx.Tx) error {
	ac, ok := opctx.Auth(ctx)
	if !ok {
		return errors.New("setup.BindAuthInputs: ctx carries no opctx.AuthContext")
	}
	if _, err := tx.Exec(ctx,
		`SELECT pg_catalog.set_config($1, $2, true), pg_catalog.set_config($3, $4, true), pg_catalog.set_config($5, $6, true)`,
		sessionIDSetting, strconv.FormatInt(ac.SessionID, 10),
		credentialIDSetting, strconv.FormatInt(ac.CredentialID, 10),
		systemActorSetting, strconv.FormatBool(opctx.IsSystemActor(ctx)),
	); err != nil {
		return fmt.Errorf("setup.BindAuthInputs: %w", err)
	}
	return nil
}
