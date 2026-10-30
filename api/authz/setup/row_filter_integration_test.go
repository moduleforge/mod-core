//go:build integration

package setup_test

// row_filter_integration_test.go proves setup.RowFilterGenerator against a
// live database: every arm of the generated access function passes through the
// module predicate, rows the predicate accepts are unchanged, the
// missing-binding case fails closed, and list and single-row answers agree
// with the hook configured (authztest.EntitySemantic.RowFilter, compared
// through paritytest.Compare).
//
// The hooked functions are installed into their own schema (rowfilter_fns)
// through a pool whose search_path puts that schema first, so the unhooked
// functions TestMain installs in public stay in force for every other test.

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/moduleforge/core-api/authz/setup"
	"github.com/moduleforge/core-api/authz/setup/paritytest"
	"github.com/moduleforge/core-api/internal/authztest"
	"github.com/moduleforge/core-api/opctx"
)

// rfPredicate is the test-only module predicate. It accepts a row unless the
// row's owner is a marked party; a marked party's rows need session 4242 or
// credential 777, or from a system actor. With no binding it returns NULL (fail closed). It returns
// false when its arguments are not the documented ones in the documented
// order: the actor must be an entity and p_owner_id must be p_entity_id's
// owner.
const rfPredicate = "rowfilter_test.row_permitted"

const (
	rfSession    int64 = 4242
	rfCredential int64 = 777
)

const rowFilterFixtureSQL = `
CREATE SCHEMA rowfilter_test;
CREATE SCHEMA rowfilter_fns;
CREATE TABLE rowfilter_test.marked_parties (party_id BIGINT PRIMARY KEY);
CREATE FUNCTION rowfilter_test.row_permitted(
    p_actor_entity_id BIGINT, p_entity_id BIGINT, p_owner_id BIGINT,
    p_session_id BIGINT, p_credential_id BIGINT, p_system_actor BOOLEAN)
RETURNS BOOLEAN LANGUAGE sql STABLE AS $$
  SELECT CASE
    WHEN NOT EXISTS (SELECT 1 FROM public.entities a WHERE a.id = p_actor_entity_id)
      OR NOT EXISTS (SELECT 1 FROM public.entities e
                     WHERE e.id = p_entity_id AND e.owner_id IS NOT DISTINCT FROM p_owner_id)
      THEN false
    WHEN NOT EXISTS (SELECT 1 FROM rowfilter_test.marked_parties m WHERE m.party_id = p_owner_id)
      THEN true
    WHEN p_system_actor IS TRUE
      THEN true
    WHEN p_session_id IS NULL AND p_credential_id IS NULL AND p_system_actor IS NULL
      THEN NULL
    ELSE p_session_id = 4242 OR p_credential_id = 777
  END
$$;`

var (
	rfOnce    sync.Once
	rfPool    *pgxpool.Pool
	rfOnceErr error
)

// rowFilterPool installs the predicate and the hooked access functions once
// and returns a pool whose connections resolve accessible_<slug>_ids_for_actor
// to the hooked versions.
func rowFilterPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	rfOnce.Do(func() {
		ctx := context.Background()
		if _, err := pool.Exec(ctx, rowFilterFixtureSQL); err != nil {
			rfOnceErr = err
			return
		}
		cfg := pool.Config().Copy()
		cfg.ConnConfig.RuntimeParams["search_path"] = "rowfilter_fns, public"
		p, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			rfOnceErr = err
			return
		}
		gen, err := setup.NewRowFilterGenerator(setup.NewGrantTableGenerator(), rfPredicate)
		if err != nil {
			rfOnceErr = err
			return
		}
		if err := setup.ApplyFuncs(ctx, p, gen, paritySlugs); err != nil {
			rfOnceErr = err
			return
		}
		rfPool = p
	})
	if rfOnceErr != nil {
		t.Fatalf("row filter fixture: %v", rfOnceErr)
	}
	return rfPool
}

func markParty(t *testing.T, ctx context.Context, party int64) {
	t.Helper()
	if _, err := pool.Exec(ctx, `INSERT INTO rowfilter_test.marked_parties (party_id) VALUES ($1)`, party); err != nil {
		t.Fatalf("mark party %d: %v", party, err)
	}
}

type idQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// listOn runs the access function on q (a pool or a transaction) and returns
// the sorted ids.
func listOn(t *testing.T, ctx context.Context, q idQuerier, slug string, actor int64, ops []int32) []int64 {
	t.Helper()
	rows, err := q.Query(ctx, `SELECT entity_id FROM accessible_`+slug+`_ids_for_actor($1, $2::int[])`, actor, ops)
	if err != nil {
		t.Fatalf("list %s: %v", slug, err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatalf("list %s: %v", slug, err)
	}
	slices.Sort(ids)
	return ids
}

// listBound runs the hooked access function in a transaction bound with ac.
func listBound(t *testing.T, ctx context.Context, ac opctx.AuthContext, slug string, ops []int32) []int64 {
	t.Helper()
	tx, err := rowFilterPool(t).Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := setup.BindAuthInputs(opctx.WithAuthContext(ctx, ac), tx); err != nil {
		t.Fatalf("BindAuthInputs: %v", err)
	}
	return listOn(t, ctx, tx, slug, ac.ProfileID, ops)
}

// withoutMarkedOwners drops ids whose owner is a marked party.
func withoutMarkedOwners(t *testing.T, ctx context.Context, ids []int64) []int64 {
	t.Helper()
	marked := queryIDs(t, ctx, `SELECT e.id FROM entities e JOIN rowfilter_test.marked_parties m ON m.party_id = e.owner_id WHERE e.id = ANY($1)`, ids)
	return slices.DeleteFunc(slices.Clone(ids), func(id int64) bool { return slices.Contains(marked, id) })
}

// TestRowFilter_EveryArmFiltered: for each of the five arm SELECTs, an actor
// that reaches a marked party's row only through that arm loses it unless the
// bound session or credential satisfies the predicate, while an unmarked row
// reached through the same arm is listed unchanged.
func TestRowFilter_EveryArmFiltered(t *testing.T) {
	ctx := context.Background()
	rowFilterPool(t)
	ops := []int32{testOpID}

	orgM := seedOrganization(t, ctx, "RowFilter Marked")
	orgN := seedOrganization(t, ctx, "RowFilter Unmarked")
	markParty(t, ctx, orgM)
	userU, profileU := seedUser(t, ctx)
	userV, profileV := seedUser(t, ctx)
	markParty(t, ctx, userU)

	type armCase struct {
		name                       string
		slug                       string
		markedActor, markedRow     int64
		unmarkedActor, unmarkedRow int64
	}
	var cases []armCase

	{ // 1. wildcard
		w := newHolder(t, ctx)
		seedWildcardGrant(t, ctx, w)
		cases = append(cases, armCase{"wildcard", "natural_person",
			w, seedNaturalPersonOwnedBy(t, ctx, orgM), w, seedNaturalPersonOwnedBy(t, ctx, orgN)})
	}
	{ // 2. entity grant
		e := newHolder(t, ctx)
		m, n := seedNaturalPersonOwnedBy(t, ctx, orgM), seedNaturalPersonOwnedBy(t, ctx, orgN)
		grantDirect(t, ctx, e, m)
		grantDirect(t, ctx, e, n)
		cases = append(cases, armCase{"entity grant", "natural_person", e, m, e, n})
	}
	{ // 3. type-entity instance form
		ti := newHolder(t, ctx)
		grantDirect(t, ctx, ti, typeEntityID(t, ctx, "organization"))
		cases = append(cases, armCase{"type-entity instance", "organization",
			ti, seedOrganizationOwnedBy(t, ctx, "RF Owned M", orgM), ti, seedOrganizationOwnedBy(t, ctx, "RF Owned N", orgN)})
	}
	{ // 4. owned scope
		o := newHolder(t, ctx)
		grantOwnedTo(t, ctx, o, testOpID, orgM, nil, false)
		grantOwnedTo(t, ctx, o, testOpID, orgN, nil, false)
		cases = append(cases, armCase{"owned scope", "natural_person",
			o, seedNaturalPersonOwnedBy(t, ctx, orgM), o, seedNaturalPersonOwnedBy(t, ctx, orgN)})
	}
	// 5. own
	cases = append(cases, armCase{"own", "natural_person",
		profileU, seedNaturalPersonOwnedBy(t, ctx, userU), profileV, seedNaturalPersonOwnedBy(t, ctx, userV)})

	hooked := rowFilterPool(t)
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Precondition: the unhooked function admits both rows through this arm.
			if !containsID(accessibleIDs(t, ctx, c.slug, c.markedActor), c.markedRow) ||
				!containsID(accessibleIDs(t, ctx, c.slug, c.unmarkedActor), c.unmarkedRow) {
				t.Fatalf("fixture: the unhooked %s arm must list both rows", c.name)
			}

			for _, v := range []struct {
				name       string
				list       func(actor int64) []int64
				markedSeen bool
			}{
				{"unbound", func(a int64) []int64 { return listOn(t, ctx, hooked, c.slug, a, ops) }, false},
				{"bound, no session or credential", func(a int64) []int64 {
					return listBound(t, ctx, opctx.AuthContext{PrincipalID: a, ProfileID: a}, c.slug, ops)
				}, false},
				{"bound, other session", func(a int64) []int64 {
					return listBound(t, ctx, opctx.AuthContext{PrincipalID: a, ProfileID: a, SessionID: 1}, c.slug, ops)
				}, false},
				{"bound, accepted session", func(a int64) []int64 {
					return listBound(t, ctx, opctx.AuthContext{PrincipalID: a, ProfileID: a, SessionID: rfSession}, c.slug, ops)
				}, true},
				{"bound, system actor", func(a int64) []int64 {
					return listBound(t, ctx, opctx.AuthContext{PrincipalID: a, ProfileID: a, SystemActor: true}, c.slug, ops)
				}, true},
				{"bound, marker with impersonator (not a system actor)", func(a int64) []int64 {
					return listBound(t, ctx, opctx.AuthContext{PrincipalID: a, ProfileID: a, SystemActor: true, ImpersonatorPrincipalID: 1, SessionID: 1}, c.slug, ops)
				}, false},
				{"bound, accepted credential", func(a int64) []int64 {
					return listBound(t, ctx, opctx.AuthContext{PrincipalID: a, ProfileID: a, CredentialID: rfCredential}, c.slug, ops)
				}, true},
			} {
				if got := containsID(v.list(c.markedActor), c.markedRow); got != v.markedSeen {
					t.Errorf("%s: marked row %d listed=%v, want %v", v.name, c.markedRow, got, v.markedSeen)
				}
				if !containsID(v.list(c.unmarkedActor), c.unmarkedRow) {
					t.Errorf("%s: unmarked row %d must stay listed", v.name, c.unmarkedRow)
				}
			}

			// Rows the predicate accepts are unchanged: unbound, the hooked set is
			// the unhooked set minus marked owners' rows; with an accepted session
			// it is the unhooked set.
			for _, actor := range []int64{c.markedActor, c.unmarkedActor} {
				plain := accessibleIDs(t, ctx, c.slug, actor)
				slices.Sort(plain)
				if got, want := listOn(t, ctx, hooked, c.slug, actor, ops), withoutMarkedOwners(t, ctx, plain); !slices.Equal(got, want) {
					t.Errorf("actor %d unbound: hooked %v, want %v", actor, got, want)
				}
				if got := listBound(t, ctx, opctx.AuthContext{PrincipalID: actor, ProfileID: actor, SessionID: rfSession}, c.slug, ops); !slices.Equal(got, plain) {
					t.Errorf("actor %d accepted session: hooked %v, want unhooked %v", actor, got, plain)
				}
			}
		})
	}
}

// TestRowFilter_BindingIsTransactionLocal: a binding lasts for its
// transaction only. The same pooled connection, after commit, is unbound
// again, so the predicate sees NULL and the marked row is dropped.
func TestRowFilter_BindingIsTransactionLocal(t *testing.T) {
	ctx := context.Background()
	p := rowFilterPool(t)
	ops := []int32{testOpID}
	party := seedOrganization(t, ctx, "RowFilter Tx Local")
	markParty(t, ctx, party)
	actor := newHolder(t, ctx)
	row := seedNaturalPersonOwnedBy(t, ctx, party)
	grantDirect(t, ctx, actor, row)

	conn, err := p.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := setup.BindAuthInputs(opctx.WithAuthContext(ctx, opctx.AuthContext{ProfileID: actor, SessionID: rfSession}), tx); err != nil {
		t.Fatal(err)
	}
	if !containsID(listOn(t, ctx, tx, "natural_person", actor, ops), row) {
		t.Fatalf("bound transaction must list the marked row")
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var raw *string
	if err := conn.QueryRow(ctx, `SELECT pg_catalog.current_setting('moduleforge.authz_session_id', true)`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if raw != nil && *raw != "" {
		t.Fatalf("binding leaked past commit: %q", *raw)
	}
	if containsID(listOn(t, ctx, conn, "natural_person", actor, ops), row) {
		t.Errorf("after commit the connection is unbound; the marked row must be dropped")
	}
}

// TestRowFilter_InstalledDefinition: ApplyFuncs qualifies the canonical names,
// including the wrapper's entities join, and leaves the predicate name and the
// pg_catalog.current_setting calls as written. No SET clause is added.
func TestRowFilter_InstalledDefinition(t *testing.T) {
	ctx := context.Background()
	rowFilterPool(t)
	for _, slug := range paritySlugs {
		var prosrc string
		var proconfig []string
		if err := pool.QueryRow(ctx, `
SELECT p.prosrc, p.proconfig FROM pg_catalog.pg_proc p
WHERE p.pronamespace = 'rowfilter_fns'::regnamespace AND p.proname = $1`, "accessible_"+slug+"_ids_for_actor").Scan(&prosrc, &proconfig); err != nil {
			t.Fatalf("%s: read installed definition: %v", slug, err)
		}
		for _, want := range []string{
			rfPredicate + "(p_actor_entity_id, rf_e.id, rf_e.owner_id,",
			"pg_catalog.current_setting('moduleforge.authz_session_id', true)",
			`JOIN "public"."entities" rf_e`,
		} {
			if strings.Count(prosrc, want) != 1 {
				t.Errorf("%s: installed body must contain %q exactly once", slug, want)
			}
		}
		if bare := setup.BareCanonicalCounts(prosrc); len(bare) != 0 {
			t.Errorf("%s: bare canonical names remain: %v", slug, bare)
		}
		if proconfig != nil {
			t.Errorf("%s: proconfig = %v, want NULL", slug, proconfig)
		}
	}
}

// TestListFunctionParity_RowFilter is the conformance test with the hook
// configured: over the whole-model parity fixture (every arm and its negative
// cases), with two of its parties marked, the hooked list function agrees with
// authztest.EntitySemantic.Authorize applying the same predicate, for every
// actor, operation, slug and candidate, under four request contexts. It also
// proves the gate is not vacuous: for an actor of each arm, some (operation,
// entity) pair the ungated Authorize allows is refused without a session.
func TestListFunctionParity_RowFilter(t *testing.T) {
	ctx := context.Background()
	hooked := rowFilterPool(t)
	fx := buildParityFixture(t, ctx)
	markParty(t, ctx, fx.owners["orgA"])
	markParty(t, ctx, fx.owners["U"])

	gated := authztest.NewTypeAware(pool)
	gated.RowFilter = rfPredicate
	plain := authztest.NewTypeAware(pool)

	candidates := make([]int64, 0, len(fx.entities))
	for _, e := range fx.entities {
		candidates = append(candidates, e.id)
	}

	for _, a := range fx.actors {
		t.Run(a.name, func(t *testing.T) {
			for _, ac := range []opctx.AuthContext{
				{PrincipalID: a.id, ProfileID: a.id},
				{PrincipalID: a.id, ProfileID: a.id, SessionID: rfSession},
				{PrincipalID: a.id, ProfileID: a.id, CredentialID: 5},
				{PrincipalID: a.id, ProfileID: a.id, SystemActor: true},
			} {
				actx := opctx.WithAuthContext(ctx, ac)
				for _, op := range parityOps {
					mismatches, err := paritytest.Compare(actx, hooked, gated, op, authztest.OperationIDs(op), paritySlugs, candidates)
					if err != nil {
						t.Fatalf("session %d, credential %d, op %q: %v", ac.SessionID, ac.CredentialID, op, err)
					}
					for _, m := range mismatches {
						t.Errorf("session %d, credential %d, op %q: %v", ac.SessionID, ac.CredentialID, op, m)
					}
				}
			}
		})
	}

	// Non-vacuity, one actor per arm.
	for _, name := range []string{
		"wildcard on manage",
		"entity grants (read on np A, manage on org B's org)",
		"target-group grant held by an actor group",
		"type-entity grant on organization",
		"owned-scope exact np on orgA",
		"own arm: U's personal profile",
	} {
		i := slices.IndexFunc(fx.actors, func(a parityActor) bool { return a.name == name })
		if i < 0 {
			t.Fatalf("fixture has no actor %q", name)
		}
		id := fx.actors[i].id
		actx := parityCtx(id)
		refused := 0
		for _, op := range parityOps {
			for _, e := range fx.entities {
				if allowedOrFatal(t, plain.Authorize(actx, op, ptr(e.id))) && !allowedOrFatal(t, gated.Authorize(actx, op, ptr(e.id))) {
					refused++
				}
			}
		}
		if refused == 0 {
			t.Errorf("%s: the row filter refused nothing the ungated authorizer allows; the arm is not exercised", name)
		}
	}
}
