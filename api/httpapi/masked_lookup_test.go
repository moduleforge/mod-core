package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/moduleforge/core-api/entity"
	"github.com/moduleforge/core-api/observer"
	"github.com/moduleforge/core-api/service"
	coredb "github.com/moduleforge/core-model/db"
)

// TestGetEntity_MaskedMiss_Returns403Forbidden is an httpapi-layer test that
// wires the real service.EntityService (via service.New, with a real
// entity.NewResolver()) into the router instead of a fake*Service. Every
// other httpapi test in this package injects fake*Service implementations
// that return a caller-supplied err directly, bypassing entity.Resolver
// entirely — they cannot exercise (and could not have caught) the
// masked-lookup bug fixed by aliasing entity.ErrForbidden/ErrNotFound onto
// the canonical apiresp sentinels. This test proves the fix end-to-end
// through the real resolver -> service -> apiresp.WriteError chain.
func TestGetEntity_MaskedMiss_Returns403Forbidden(t *testing.T) {
	q := &stubQuerier{getEntityErr: pgx.ErrNoRows}
	svcs := service.New(q, nil, &stubAuthorizer{}, observer.NewObserverGroup(), nil, entity.NewResolver(), nil)
	d := Deps{Services: svcs, Logger: noopLogger()}
	router := NewRouter(d)

	req := httptest.NewRequest(http.MethodGet, "/entities/"+uuid.New().String(), nil)
	req = withActor(req, 1)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status: got %d, want %d", rec.Code, http.StatusForbidden)
	}

	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Error.Code != "forbidden" {
		t.Errorf("error code: got %q, want %q", body.Error.Code, "forbidden")
	}
}

// --- minimal stub Querier ---
//
// stubQuerier implements coredb.Querier with controllable GetEntityByUUID
// behaviour, plus optional seeded entities for tests that need a UUID to
// resolve all the way through to a rendered sub-type field (e.g.
// display_test.go's end-to-end test). All other methods are no-ops beyond
// the seeded lookups; nothing else is invoked on the code paths these tests
// exercise. Mirrors the shape of api/entity/resolver_test.go's
// resolverStubQuerier, which lives in package entity_test and cannot be
// imported directly here.
type stubQuerier struct {
	coredb.Querier

	getEntityErr error

	// entitiesByUUID/entitiesByID seed GetEntityByUUID/GetEntityByID for a
	// test that routes a UUID all the way to a rendered field. Nil (the
	// zero value used by every pre-existing test) preserves the original
	// always-zero-row, nil-error behaviour; a non-nil, populated map reports
	// pgx.ErrNoRows for any key absent from it.
	entitiesByUUID map[uuid.UUID]coredb.GetEntityByUUIDRow
	entitiesByID   map[int64]coredb.GetEntityByIDRow

	naturalPersonsByEntityID  map[int64]coredb.GetNaturalPersonByEntityIDRow
	organizationsByEntityID   map[int64]coredb.Organization
	serviceAccountsByEntityID map[int64]coredb.ServiceAccount

	// ownershipSubject is returned by GetProfileOwnershipSubject (zero value:
	// NULL).
	ownershipSubject pgtype.Int8
	// profilesByID seeds GetProfileByEntityID; a nil map reports
	// pgx.ErrNoRows for every id.
	profilesByID map[int64]coredb.Profile
	// typesBySlug seeds GetTypeBySlug and GetTypeByID. A nil map keeps the
	// zero-row, nil-error behaviour; a non-nil map reports pgx.ErrNoRows for
	// an absent key.
	typesBySlug map[string]coredb.Type
}

func (s *stubQuerier) GetEntityByUUID(_ context.Context, u uuid.UUID) (coredb.GetEntityByUUIDRow, error) {
	if s.getEntityErr != nil {
		return coredb.GetEntityByUUIDRow{}, s.getEntityErr
	}
	if s.entitiesByUUID == nil {
		return coredb.GetEntityByUUIDRow{}, nil
	}
	row, ok := s.entitiesByUUID[u]
	if !ok {
		return coredb.GetEntityByUUIDRow{}, pgx.ErrNoRows
	}
	return row, nil
}

func (s *stubQuerier) GetProfileOwnershipSubject(_ context.Context, _ int64) (pgtype.Int8, error) {
	return s.ownershipSubject, nil
}
func (s *stubQuerier) GetProfileByEntityID(_ context.Context, id int64) (coredb.Profile, error) {
	p, ok := s.profilesByID[id]
	if !ok {
		return coredb.Profile{}, pgx.ErrNoRows
	}
	return p, nil
}
func (s *stubQuerier) CreatePrincipal(_ context.Context, id int64) (coredb.Principal, error) {
	return coredb.Principal{EntityID: id}, nil
}
func (s *stubQuerier) CreateProfile(_ context.Context, _ coredb.CreateProfileParams) (coredb.Profile, error) {
	return coredb.Profile{}, nil
}
func (s *stubQuerier) ArchiveEntity(_ context.Context, _ uuid.UUID) error { return nil }
func (s *stubQuerier) CreateOrganization(_ context.Context, _ coredb.CreateOrganizationParams) (coredb.Organization, error) {
	return coredb.Organization{}, nil
}
func (s *stubQuerier) CreateEntity(_ context.Context, _ coredb.CreateEntityParams) (coredb.Entity, error) {
	return coredb.Entity{}, nil
}
func (s *stubQuerier) CreateLegalEntity(_ context.Context, _ int64) (int64, error) {
	return 0, nil
}
func (s *stubQuerier) CreateNaturalPerson(_ context.Context, _ coredb.CreateNaturalPersonParams) (coredb.CreateNaturalPersonRow, error) {
	return coredb.CreateNaturalPersonRow{}, nil
}
func (s *stubQuerier) CreateServiceAccount(_ context.Context, _ coredb.CreateServiceAccountParams) (coredb.ServiceAccount, error) {
	return coredb.ServiceAccount{}, nil
}
func (s *stubQuerier) GetAppBySlug(_ context.Context, _ string) (coredb.GetAppBySlugRow, error) {
	return coredb.GetAppBySlugRow{}, nil
}
func (s *stubQuerier) GetAppByUUID(_ context.Context, _ uuid.UUID) (coredb.GetAppByUUIDRow, error) {
	return coredb.GetAppByUUIDRow{}, nil
}
func (s *stubQuerier) GetOrganizationByEntityID(_ context.Context, id int64) (coredb.Organization, error) {
	if s.organizationsByEntityID == nil {
		return coredb.Organization{}, nil
	}
	row, ok := s.organizationsByEntityID[id]
	if !ok {
		return coredb.Organization{}, pgx.ErrNoRows
	}
	return row, nil
}
func (s *stubQuerier) GetPrincipalByEntityID(_ context.Context, id int64) (coredb.Principal, error) {
	return coredb.Principal{EntityID: id}, nil
}
func (s *stubQuerier) GetEntityByID(_ context.Context, id int64) (coredb.GetEntityByIDRow, error) {
	if s.entitiesByID == nil {
		return coredb.GetEntityByIDRow{}, nil
	}
	row, ok := s.entitiesByID[id]
	if !ok {
		return coredb.GetEntityByIDRow{}, pgx.ErrNoRows
	}
	return row, nil
}
func (s *stubQuerier) GetFieldCryptoKeyByVersion(_ context.Context, _ int32) (coredb.GetFieldCryptoKeyByVersionRow, error) {
	return coredb.GetFieldCryptoKeyByVersionRow{}, nil
}
func (s *stubQuerier) GetLegalEntityByEntityID(_ context.Context, _ int64) (int64, error) {
	return 0, nil
}
func (s *stubQuerier) GetNaturalPersonByEntityID(_ context.Context, id int64) (coredb.GetNaturalPersonByEntityIDRow, error) {
	if s.naturalPersonsByEntityID == nil {
		return coredb.GetNaturalPersonByEntityIDRow{}, nil
	}
	row, ok := s.naturalPersonsByEntityID[id]
	if !ok {
		return coredb.GetNaturalPersonByEntityIDRow{}, pgx.ErrNoRows
	}
	return row, nil
}
func (s *stubQuerier) GetServiceAccountByEntityID(_ context.Context, id int64) (coredb.ServiceAccount, error) {
	if s.serviceAccountsByEntityID == nil {
		return coredb.ServiceAccount{}, nil
	}
	row, ok := s.serviceAccountsByEntityID[id]
	if !ok {
		return coredb.ServiceAccount{}, pgx.ErrNoRows
	}
	return row, nil
}
func (s *stubQuerier) GetTypeByID(_ context.Context, id int64) (coredb.Type, error) {
	if s.typesBySlug == nil {
		return coredb.Type{}, nil
	}
	for _, t := range s.typesBySlug {
		if t.ID == id {
			return t, nil
		}
	}
	return coredb.Type{}, pgx.ErrNoRows
}
func (s *stubQuerier) GetTypeBySlug(_ context.Context, slug string) (coredb.Type, error) {
	if s.typesBySlug == nil {
		return coredb.Type{}, nil
	}
	t, ok := s.typesBySlug[slug]
	if !ok {
		return coredb.Type{}, pgx.ErrNoRows
	}
	return t, nil
}
func (s *stubQuerier) InsertActiveFieldCryptoKey(_ context.Context, _ []byte) (coredb.FieldCryptoKey, error) {
	return coredb.FieldCryptoKey{}, nil
}
func (s *stubQuerier) InsertApp(_ context.Context, _ coredb.InsertAppParams) (coredb.InsertAppRow, error) {
	return coredb.InsertAppRow{}, nil
}
func (s *stubQuerier) InsertInitialFieldCryptoKey(_ context.Context, _ []byte) (coredb.FieldCryptoKey, error) {
	return coredb.FieldCryptoKey{}, nil
}
func (s *stubQuerier) ListAllTypes(_ context.Context) ([]coredb.Type, error) {
	return nil, nil
}
func (s *stubQuerier) ListApps(_ context.Context) ([]coredb.ListAppsRow, error) {
	return nil, nil
}
func (s *stubQuerier) ListFieldCryptoKeyMetadata(_ context.Context) ([]coredb.ListFieldCryptoKeyMetadataRow, error) {
	return nil, nil
}
func (s *stubQuerier) ListUsableFieldCryptoKeys(_ context.Context) ([]coredb.FieldCryptoKey, error) {
	return nil, nil
}
func (s *stubQuerier) MarkFieldCryptoKeyCompromised(_ context.Context, _ int32) (coredb.MarkFieldCryptoKeyCompromisedRow, error) {
	return coredb.MarkFieldCryptoKeyCompromisedRow{}, nil
}
func (s *stubQuerier) RetireActiveFieldCryptoKey(_ context.Context, _ coredb.RetireActiveFieldCryptoKeyParams) (coredb.RetireActiveFieldCryptoKeyRow, error) {
	return coredb.RetireActiveFieldCryptoKeyRow{}, nil
}
func (s *stubQuerier) SetFieldCryptoKeyDecryptableUntil(_ context.Context, _ coredb.SetFieldCryptoKeyDecryptableUntilParams) (coredb.SetFieldCryptoKeyDecryptableUntilRow, error) {
	return coredb.SetFieldCryptoKeyDecryptableUntilRow{}, nil
}
func (s *stubQuerier) UnarchiveEntity(_ context.Context, _ uuid.UUID) error { return nil }
func (s *stubQuerier) UpdateApp(_ context.Context, _ coredb.UpdateAppParams) error {
	return nil
}
func (s *stubQuerier) UpdateOrganization(_ context.Context, _ coredb.UpdateOrganizationParams) error {
	return nil
}
func (s *stubQuerier) UpdateOrganizationTaxIDBlob(_ context.Context, _ coredb.UpdateOrganizationTaxIDBlobParams) (int64, error) {
	return 0, nil
}
func (s *stubQuerier) UpdateNaturalPerson(_ context.Context, _ coredb.UpdateNaturalPersonParams) error {
	return nil
}
func (s *stubQuerier) UpdateNaturalPersonSSNBlob(_ context.Context, _ coredb.UpdateNaturalPersonSSNBlobParams) (int64, error) {
	return 0, nil
}

func (s *stubQuerier) UpdateServiceAccountLabel(_ context.Context, _ coredb.UpdateServiceAccountLabelParams) (coredb.ServiceAccount, error) {
	return coredb.ServiceAccount{}, nil
}

var _ coredb.Querier = (*stubQuerier)(nil)

// --- minimal stub Authorizer ---
//
// stubAuthorizer always allows. It is not actually reached on the
// masked-miss path exercised above, since EntityService.GetByUUID /
// ResolveProfile call the resolver before authorization, but service.New
// requires a non-nil authz.Authorizer to type-check the aggregate, and a
// real request that does resolve should not spuriously fail authz.
type stubAuthorizer struct{}

func (stubAuthorizer) Authorize(_ context.Context, _ string, _ *int64) error {
	return nil
}
