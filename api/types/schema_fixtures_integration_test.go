//go:build integration

package types_test

// schema_fixtures_integration_test.go holds the shared fixtures and assertion
// helpers for the schema-invariant integration tests
// (owner_domain_integration_test.go, profile_invariants_integration_test.go,
// schema_functions_integration_test.go). The harness (TestMain, pool,
// newSlug, shadowTx) comes from type_entities_integration_test.go and
// invoker_shadow_integration_test.go.
//
// Most tests run inside a transaction that is rolled back, so they leave no
// rows behind. A rejected statement runs inside a savepoint so the surrounding
// transaction survives it. Type ids are always resolved by slug; none is
// hardcoded.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/moduleforge/core-api/types"
)

// fx is a per-test fixture builder bound to one rolled-back transaction.
type fx struct {
	t   *testing.T
	ctx context.Context
	tx  pgx.Tx
}

func newFx(t *testing.T) *fx {
	t.Helper()
	ctx, tx := shadowTx(t)
	return &fx{t: t, ctx: ctx, tx: tx}
}

// try runs stmt in a savepoint so a failure does not abort the transaction.
func (f *fx) try(stmt string, args ...any) error {
	f.t.Helper()
	return f.tryScan(nil, stmt, args...)
}

// tryScan runs stmt in a savepoint and scans the single result row into dest
// (when dest is non-nil). A failure rolls back to the savepoint.
func (f *fx) tryScan(dest []any, stmt string, args ...any) error {
	f.t.Helper()
	if _, err := f.tx.Exec(f.ctx, `SAVEPOINT try_sp`); err != nil {
		f.t.Fatalf("savepoint: %v", err)
	}
	var err error
	if dest == nil {
		_, err = f.tx.Exec(f.ctx, stmt, args...)
	} else {
		err = f.tx.QueryRow(f.ctx, stmt, args...).Scan(dest...)
	}
	if err != nil {
		if _, rerr := f.tx.Exec(f.ctx, `ROLLBACK TO SAVEPOINT try_sp`); rerr != nil {
			f.t.Fatalf("rollback to savepoint: %v", rerr)
		}
		return err
	}
	if _, rerr := f.tx.Exec(f.ctx, `RELEASE SAVEPOINT try_sp`); rerr != nil {
		f.t.Fatalf("release savepoint: %v", rerr)
	}
	return nil
}

func (f *fx) exec(stmt string, args ...any) {
	f.t.Helper()
	if _, err := f.tx.Exec(f.ctx, stmt, args...); err != nil {
		f.t.Fatalf("exec %q: %v", stmt, err)
	}
}

func (f *fx) scanInt(stmt string, args ...any) int64 {
	f.t.Helper()
	var n int64
	if err := f.tx.QueryRow(f.ctx, stmt, args...).Scan(&n); err != nil {
		f.t.Fatalf("query %q: %v", stmt, err)
	}
	return n
}

// scanNullable scans a single nullable bigint.
func (f *fx) scanNullable(stmt string, args ...any) *int64 {
	f.t.Helper()
	var n *int64
	if err := f.tx.QueryRow(f.ctx, stmt, args...).Scan(&n); err != nil {
		f.t.Fatalf("query %q: %v", stmt, err)
	}
	return n
}

func (f *fx) typeID(slug string) int64 {
	f.t.Helper()
	return txTypeID(f.ctx, f.t, f.tx, slug)
}

// tryEntity creates an entity of the given type through the three-argument
// core_create_entity seam; the error (if any) is returned, not fatal.
func (f *fx) tryEntity(typeSlug string, owner, createdBy *int64) (int64, error) {
	f.t.Helper()
	var id int64
	err := f.tryScan([]any{&id}, `SELECT (public.core_create_entity($1::bigint, $2::bigint, $3::bigint)).id`,
		f.typeID(typeSlug), owner, createdBy)
	return id, err
}

func (f *fx) entity(typeSlug string, owner, createdBy *int64) int64 {
	f.t.Helper()
	id, err := f.tryEntity(typeSlug, owner, createdBy)
	if err != nil {
		f.t.Fatalf("create %s entity: %v", typeSlug, err)
	}
	return id
}

func (f *fx) ownerOf(id int64) *int64 {
	f.t.Helper()
	return f.scanNullable(`SELECT owner_id FROM public.entities WHERE id = $1`, id)
}

// user creates a user entity (self-owned by default) and its principals row.
func (f *fx) user() int64 {
	f.t.Helper()
	id := f.entity("user", nil, nil)
	f.exec(`INSERT INTO public.principals (entity_id) VALUES ($1)`, id)
	return id
}

// org creates an organization entity with its legal_entities and
// organizations rows, owned by nobody.
func (f *fx) org() int64 {
	f.t.Helper()
	id := f.entity("organization", nil, nil)
	f.exec(`INSERT INTO public.legal_entities (entity_id) VALUES ($1)`, id)
	f.exec(`INSERT INTO public.organizations (entity_id, legal_name, legal_form) VALUES ($1, $2, 'llc')`, id, newSlug("org"))
	return id
}

// person creates a natural_person entity with its legal_entities and
// natural_persons rows, owned by nobody.
func (f *fx) person() int64 {
	f.t.Helper()
	id := f.entity("natural_person", nil, nil)
	f.exec(`INSERT INTO public.legal_entities (entity_id) VALUES ($1)`, id)
	f.exec(`INSERT INTO public.natural_persons (entity_id) VALUES ($1)`, id)
	return id
}

// profileEntity creates a bare entity of type profile with the given owner.
func (f *fx) profileEntity(owner *int64) int64 {
	f.t.Helper()
	return f.entity("profile", owner, nil)
}

// subjectFor returns profile_ownership_subject_for(holder, party).
func (f *fx) subjectFor(holder int64, party *int64) *int64 {
	f.t.Helper()
	return f.scanNullable(`SELECT public.profile_ownership_subject_for($1::bigint, $2::bigint)`, holder, party)
}

// insertProfile tries to insert a profiles row for entityID.
func (f *fx) insertProfile(entityID, holder int64, party *int64, status string, endedAt *time.Time) error {
	f.t.Helper()
	return f.try(`
INSERT INTO public.profiles (entity_id, holder_id, party_id, status, ended_at)
VALUES ($1, $2, $3, $4, $5)`, entityID, holder, party, status, endedAt)
}

// personalProfile creates the personal profile (entity owned by the holder's
// ownership subject, status active) of holder and returns its entity id.
func (f *fx) personalProfile(holder int64) int64 {
	f.t.Helper()
	pe := f.profileEntity(f.subjectFor(holder, nil))
	if err := f.insertProfile(pe, holder, nil, "active", nil); err != nil {
		f.t.Fatalf("personal profile for %d: %v", holder, err)
	}
	return pe
}

// partyProfile creates a party profile of holder (a user) for party in the
// given status, walking the legal transition path to reach it.
func (f *fx) partyProfile(holder, party int64, status string) int64 {
	f.t.Helper()
	pe := f.profileEntity(&party)
	initial := status
	if status == "suspended" || status == "ended" {
		initial = "invited"
	}
	if err := f.insertProfile(pe, holder, &party, initial, nil); err != nil {
		f.t.Fatalf("party profile (%d, %d) %s: %v", holder, party, initial, err)
	}
	switch status {
	case "suspended":
		f.setStatus(pe, "active")
		f.setStatus(pe, "suspended")
	case "ended":
		f.setStatus(pe, "ended")
	}
	return pe
}

// setStatus updates a profile's status, keeping ended_at consistent with it.
func (f *fx) setStatus(profile int64, status string) {
	f.t.Helper()
	if err := f.trySetStatus(profile, status); err != nil {
		f.t.Fatalf("set status %s on %d: %v", status, profile, err)
	}
}

func (f *fx) trySetStatus(profile int64, status string) error {
	f.t.Helper()
	return f.try(`
UPDATE public.profiles
   SET status = $2::text,
       ended_at = CASE WHEN $2::text = 'ended' THEN now() END
 WHERE entity_id = $1`, profile, status)
}

// serviceAccount creates a complete service account owned by owner: entity,
// principals row, service_accounts row and its personal profile. It returns
// the account id and its profile id.
func (f *fx) serviceAccount(owner int64) (int64, int64) {
	f.t.Helper()
	id := f.entity("service_account", &owner, nil)
	f.exec(`INSERT INTO public.principals (entity_id) VALUES ($1)`, id)
	f.exec(`INSERT INTO public.service_accounts (entity_id, label) VALUES ($1, $2)`, id, newSlug("sa"))
	return id, f.personalProfile(id)
}

// systemActor creates a system actor through core_ensure_system_actor and
// returns its id and personal profile id.
func (f *fx) systemActor() (int64, int64) {
	f.t.Helper()
	id := f.scanInt(`SELECT public.core_ensure_system_actor($1, 'Fixture')`, newSlug("actor"))
	return id, f.scanInt(`SELECT entity_id FROM public.profiles WHERE holder_id = $1 AND party_id IS NULL`, id)
}

// registerStandInType registers an ordinary concrete type under 'entity' (the
// stand-in for an actor group or any other domain type outside the owner
// domain) and returns its slug.
func (f *fx) registerStandInType(prefix string) string {
	f.t.Helper()
	slug := newSlug(prefix)
	f.exec(`
INSERT INTO public.types (slug, parent_id, concrete, name)
SELECT $1, id, true, $1 FROM public.types WHERE slug = 'entity'`, slug)
	return slug
}

// ---------------------------------------------------------------------------
// Assertions
// ---------------------------------------------------------------------------

func describe(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code + ": " + pg.Message
	}
	return err.Error()
}

func requireOK(t *testing.T, what string, err error) {
	t.Helper()
	if err != nil {
		t.Errorf("%s: unexpected error %s", what, describe(err))
	}
}

func requireMF003(t *testing.T, what string, err error) {
	t.Helper()
	switch {
	case err == nil:
		t.Errorf("%s: succeeded; want MF003 (owner domain)", what)
	case !types.IsOwnerDomainError(err):
		t.Errorf("%s: got %s; want MF003 (owner domain)", what, describe(err))
	}
}

func requireMF004(t *testing.T, what string, err error) {
	t.Helper()
	switch {
	case err == nil:
		t.Errorf("%s: succeeded; want MF004 (profile invariant)", what)
	case !types.IsProfileInvariantError(err):
		t.Errorf("%s: got %s; want MF004 (profile invariant)", what, describe(err))
	}
}

func requireMF005(t *testing.T, what string, err error) {
	t.Helper()
	switch {
	case err == nil:
		t.Errorf("%s: succeeded; want MF005 (platform settings)", what)
	case !types.IsPlatformSettingsError(err):
		t.Errorf("%s: got %s; want MF005 (platform settings)", what, describe(err))
	}
}

// requireSQLState requires err to carry exactly the given SQLSTATE.
func requireSQLState(t *testing.T, what string, err error, code string) {
	t.Helper()
	var pg *pgconn.PgError
	switch {
	case err == nil:
		t.Errorf("%s: succeeded; want SQLSTATE %s", what, code)
	case !errors.As(err, &pg):
		t.Errorf("%s: got non-database error %v; want SQLSTATE %s", what, err, code)
	case pg.Code != code:
		t.Errorf("%s: got %s; want SQLSTATE %s", what, describe(err), code)
	}
}

// requireUnique requires a 23505 unique violation on the named index.
func requireUnique(t *testing.T, what string, err error, index string) {
	t.Helper()
	var pg *pgconn.PgError
	switch {
	case err == nil:
		t.Errorf("%s: succeeded; want unique violation on %s", what, index)
	case !errors.As(err, &pg):
		t.Errorf("%s: got non-database error %v; want unique violation on %s", what, err, index)
	case pg.Code != "23505" || pg.ConstraintName != index:
		t.Errorf("%s: got %s (constraint %q); want 23505 on %s", what, describe(err), pg.ConstraintName, index)
	}
}

// requireImmutable requires the plain P0001 exception the immutability
// triggers raise, naming column in its message.
func requireImmutable(t *testing.T, what string, err error, column string) {
	t.Helper()
	var pg *pgconn.PgError
	switch {
	case err == nil:
		t.Errorf("%s: succeeded; want %s immutable rejection", what, column)
	case !errors.As(err, &pg):
		t.Errorf("%s: got non-database error %v", what, err)
	case pg.Code != "P0001" || !containsAll(pg.Message, column, "immutable"):
		t.Errorf("%s: got %s; want P0001 naming %s as immutable", what, describe(err), column)
	}
}

func containsAll(s string, parts ...string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

func ptr(n int64) *int64 { return &n }
