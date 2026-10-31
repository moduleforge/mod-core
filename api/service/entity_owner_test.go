package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/moduleforge/core-api/opctx"
	"github.com/moduleforge/core-api/types"
	coredb "github.com/moduleforge/core-model/db"
)

// ownerStubQuerier records the CreateEntity arguments and serves a canned
// ownership subject.
type ownerStubQuerier struct {
	coredb.Querier
	subject    pgtype.Int8
	subjectErr error
	subjectFor int64
	ent        coredb.Entity
	err        error
	got        coredb.CreateEntityParams
	created    bool
}

func (s *ownerStubQuerier) GetProfileOwnershipSubject(_ context.Context, profileID int64) (pgtype.Int8, error) {
	s.subjectFor = profileID
	return s.subject, s.subjectErr
}

func (s *ownerStubQuerier) CreateEntity(_ context.Context, arg coredb.CreateEntityParams) (coredb.Entity, error) {
	s.created = true
	s.got = arg
	return s.ent, s.err
}

func actingCtx(profileID int64) context.Context {
	return opctx.WithAuthContext(context.Background(), opctx.AuthContext{PrincipalID: 1, ProfileID: profileID})
}

func TestCreateEntity_DefaultOwnerIsOwnershipSubject(t *testing.T) {
	q := &ownerStubQuerier{subject: pgtype.Int8{Int64: 55, Valid: true}, ent: coredb.Entity{ID: 7}}
	got, err := CreateEntity(actingCtx(9), q, 3)
	if err != nil || got.ID != 7 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if q.subjectFor != 9 {
		t.Errorf("ownership subject looked up for profile %d; want 9", q.subjectFor)
	}
	want := coredb.CreateEntityParams{
		FundamentalTypeID:  3,
		OwnerID:            pgtype.Int8{Int64: 55, Valid: true},
		CreatedByProfileID: pgtype.Int8{Int64: 9, Valid: true},
	}
	if q.got != want {
		t.Errorf("CreateEntity params = %+v; want %+v", q.got, want)
	}
}

func TestCreateEntity_DefaultOwnerNullSubject(t *testing.T) {
	q := &ownerStubQuerier{}
	if _, err := CreateEntity(actingCtx(9), q, 3); err != nil {
		t.Fatal(err)
	}
	if q.got.OwnerID.Valid {
		t.Errorf("owner = %+v; want NULL when the subject is NULL", q.got.OwnerID)
	}
}

func TestCreateEntity_ExplicitOwner(t *testing.T) {
	q := &ownerStubQuerier{subject: pgtype.Int8{Int64: 55, Valid: true}}
	if _, err := CreateEntity(actingCtx(9), q, 3, WithOwner(77)); err != nil {
		t.Fatal(err)
	}
	if q.got.OwnerID != (pgtype.Int8{Int64: 77, Valid: true}) {
		t.Errorf("owner = %+v; want 77", q.got.OwnerID)
	}
	if q.subjectFor != 0 {
		t.Error("ownership subject must not be consulted when an owner is explicit")
	}
	if q.got.CreatedByProfileID != (pgtype.Int8{Int64: 9, Valid: true}) {
		t.Errorf("created_by = %+v; want 9", q.got.CreatedByProfileID)
	}
}

func TestCreateEntity_ExplicitNullOwner(t *testing.T) {
	q := &ownerStubQuerier{subject: pgtype.Int8{Int64: 55, Valid: true}}
	if _, err := CreateEntity(actingCtx(9), q, 3, WithoutOwner()); err != nil {
		t.Fatal(err)
	}
	if q.got.OwnerID.Valid {
		t.Errorf("owner = %+v; want NULL", q.got.OwnerID)
	}
	if q.subjectFor != 0 {
		t.Error("ownership subject must not be consulted for an explicit NULL owner")
	}
}

func TestCreateEntity_MissingAuthContext(t *testing.T) {
	q := &ownerStubQuerier{}
	_, err := CreateEntity(context.Background(), q, 3)
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("want ErrForbidden, got %v", err)
	}
	if q.created {
		t.Error("CreateEntity must not reach the database without an AuthContext")
	}
	if _, err := ResolveOwnershipSubject(context.Background(), q); !errors.Is(err, ErrForbidden) {
		t.Fatalf("ResolveOwnershipSubject: want ErrForbidden, got %v", err)
	}
}

func TestCreateEntity_MapsOwnerDomainViolation(t *testing.T) {
	raw := &pgconn.PgError{Code: types.OwnerDomainSQLState, Message: "entities: secret internal detail"}
	q := &ownerStubQuerier{err: raw}
	_, err := CreateEntity(actingCtx(9), q, 3, WithOwner(77))
	assertSafeInvalidInput(t, err)
}

func TestCreateEntity_MapsProfileInvariantViolation(t *testing.T) {
	raw := &pgconn.PgError{Code: types.ProfileInvariantSQLState, Message: "profiles: secret internal detail"}

	// From the ownership-subject lookup (the acting id is not a profile).
	_, err := CreateEntity(actingCtx(9), &ownerStubQuerier{subjectErr: raw}, 3)
	assertSafeInvalidInput(t, err)

	// From the insert itself (a trigger raising MF004).
	_, err = CreateEntity(actingCtx(9), &ownerStubQuerier{err: raw}, 3, WithoutOwner())
	assertSafeInvalidInput(t, err)

	_, err = ResolveOwnershipSubject(actingCtx(9), &ownerStubQuerier{subjectErr: raw})
	assertSafeInvalidInput(t, err)
}

func assertSafeInvalidInput(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("want ErrInvalidInput, got %v", err)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) || strings.Contains(err.Error(), "secret internal detail") {
		t.Errorf("raw SQL error leaked: %v", err)
	}
}

func TestCreateEntity_OtherErrorsWrapped(t *testing.T) {
	raw := &pgconn.PgError{Code: "23503", Message: "fk"}
	_, err := CreateEntity(actingCtx(9), &ownerStubQuerier{err: raw}, 3, WithoutOwner())
	if err == nil || errors.Is(err, ErrInvalidInput) || !errors.Is(err, raw) {
		t.Fatalf("want wrapped original error, got %v", err)
	}
}

func TestResolveOwnershipSubject(t *testing.T) {
	got, err := ResolveOwnershipSubject(actingCtx(9), &ownerStubQuerier{subject: pgtype.Int8{Int64: 55, Valid: true}})
	if err != nil || got == nil || *got != 55 {
		t.Fatalf("got %v, %v; want 55", got, err)
	}
	got, err = ResolveOwnershipSubject(actingCtx(9), &ownerStubQuerier{})
	if err != nil || got != nil {
		t.Fatalf("got %v, %v; want nil for a NULL subject", got, err)
	}
}

func TestCreateEntity_WithCreatedBy(t *testing.T) {
	q := &ownerStubQuerier{subject: pgtype.Int8{Int64: 55, Valid: true}}
	if _, err := CreateEntity(actingCtx(9), q, 3, WithCreatedBy(12)); err != nil {
		t.Fatal(err)
	}
	want := coredb.CreateEntityParams{
		FundamentalTypeID:  3,
		OwnerID:            pgtype.Int8{Int64: 55, Valid: true}, // still the acting profile's subject
		CreatedByProfileID: pgtype.Int8{Int64: 12, Valid: true},
	}
	if q.got != want {
		t.Errorf("CreateEntity params = %+v; want %+v", q.got, want)
	}
	if q.subjectFor != 9 {
		t.Errorf("ownership subject looked up for profile %d; want the acting profile 9", q.subjectFor)
	}
}

func TestCreateEntity_WithCreatedByNeedsNoAuthContextWithExplicitOwner(t *testing.T) {
	q := &ownerStubQuerier{}
	if _, err := CreateEntity(context.Background(), q, 3, WithOwner(4), WithCreatedBy(12)); err != nil {
		t.Fatalf("explicit owner and creator: %v", err)
	}
	if q.got.OwnerID.Int64 != 4 || q.got.CreatedByProfileID.Int64 != 12 {
		t.Errorf("params = %+v", q.got)
	}
	for name, opts := range map[string][]CreateOption{
		"creator only": {WithCreatedBy(12)},
		"owner only":   {WithOwner(4)},
		"neither":      nil,
	} {
		q := &ownerStubQuerier{}
		if _, err := CreateEntity(context.Background(), q, 3, opts...); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s: err = %v; want ErrForbidden", name, err)
		}
		if q.created {
			t.Errorf("%s: an entity was created without an acting profile", name)
		}
	}
}
