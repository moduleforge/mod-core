package types_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	coredb "github.com/moduleforge/core-model/db"

	"github.com/moduleforge/core-api/types"
)

// --- minimal stub Querier ---

// stubQuerier implements coredb.Querier with only ListAllTypes populated.
// All other methods are no-ops to satisfy the interface.
type stubQuerier struct {
	types []coredb.Type
	err   error
}

func (s *stubQuerier) ListAllTypes(_ context.Context) ([]coredb.Type, error) {
	return s.types, s.err
}

// --- required no-op stubs to satisfy coredb.Querier ---

func (s *stubQuerier) ArchiveEntity(_ context.Context, _ uuid.UUID) error { return nil }
func (s *stubQuerier) CreateEntity(_ context.Context, _ coredb.CreateEntityParams) (coredb.Entity, error) {
	return coredb.Entity{}, nil
}
func (s *stubQuerier) CreateLegalEntity(_ context.Context, _ int64) (int64, error) { return 0, nil }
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
func (s *stubQuerier) GetEntityByID(_ context.Context, _ int64) (coredb.GetEntityByIDRow, error) {
	return coredb.GetEntityByIDRow{}, nil
}
func (s *stubQuerier) GetEntityByUUID(_ context.Context, _ uuid.UUID) (coredb.GetEntityByUUIDRow, error) {
	return coredb.GetEntityByUUIDRow{}, nil
}
func (s *stubQuerier) GetFieldCryptoKeyByVersion(_ context.Context, _ int32) (coredb.GetFieldCryptoKeyByVersionRow, error) {
	return coredb.GetFieldCryptoKeyByVersionRow{}, nil
}
func (s *stubQuerier) GetLegalEntityByEntityID(_ context.Context, _ int64) (int64, error) {
	return 0, nil
}
func (s *stubQuerier) GetNaturalPersonByEntityID(_ context.Context, _ int64) (coredb.GetNaturalPersonByEntityIDRow, error) {
	return coredb.GetNaturalPersonByEntityIDRow{}, nil
}
func (s *stubQuerier) GetServiceAccountByEntityID(_ context.Context, _ int64) (coredb.ServiceAccount, error) {
	return coredb.ServiceAccount{}, nil
}
func (s *stubQuerier) GetTypeByID(_ context.Context, _ int64) (coredb.Type, error) {
	return coredb.Type{}, nil
}
func (s *stubQuerier) GetTypeBySlug(_ context.Context, _ string) (coredb.Type, error) {
	return coredb.Type{}, nil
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
func (s *stubQuerier) UpdateNaturalPerson(_ context.Context, _ coredb.UpdateNaturalPersonParams) error {
	return nil
}
func (s *stubQuerier) UpdateNaturalPersonSSNBlob(_ context.Context, _ coredb.UpdateNaturalPersonSSNBlobParams) (int64, error) {
	return 0, nil
}

func (s *stubQuerier) UpdateServiceAccountLabel(_ context.Context, _ coredb.UpdateServiceAccountLabelParams) (coredb.ServiceAccount, error) {
	return coredb.ServiceAccount{}, nil
}

func (s *stubQuerier) ClaimOperatorParty(_ context.Context, _ int64) (bool, error) {
	return false, nil
}
func (s *stubQuerier) ClearPrincipalDisabled(_ context.Context, _ int64) (coredb.Principal, error) {
	return coredb.Principal{}, nil
}
func (s *stubQuerier) CreateOrganization(_ context.Context, _ coredb.CreateOrganizationParams) (coredb.Organization, error) {
	return coredb.Organization{}, nil
}
func (s *stubQuerier) CreatePrincipal(_ context.Context, _ int64) (coredb.Principal, error) {
	return coredb.Principal{}, nil
}
func (s *stubQuerier) CreateProfile(_ context.Context, _ coredb.CreateProfileParams) (coredb.Profile, error) {
	return coredb.Profile{}, nil
}
func (s *stubQuerier) DeleteProfilePolicyConfirmation(_ context.Context, _ coredb.DeleteProfilePolicyConfirmationParams) error {
	return nil
}
func (s *stubQuerier) GetOrganizationByEntityID(_ context.Context, _ int64) (coredb.Organization, error) {
	return coredb.Organization{}, nil
}
func (s *stubQuerier) GetPersonalProfileByHolder(_ context.Context, _ int64) (coredb.Profile, error) {
	return coredb.Profile{}, nil
}
func (s *stubQuerier) GetPlatformSettings(_ context.Context) (coredb.PlatformSetting, error) {
	return coredb.PlatformSetting{}, nil
}
func (s *stubQuerier) GetPrincipalByEntityID(_ context.Context, _ int64) (coredb.Principal, error) {
	return coredb.Principal{}, nil
}
func (s *stubQuerier) GetProfileByEntityID(_ context.Context, _ int64) (coredb.Profile, error) {
	return coredb.Profile{}, nil
}
func (s *stubQuerier) GetProfileByUUID(_ context.Context, _ uuid.UUID) (coredb.Profile, error) {
	return coredb.Profile{}, nil
}
func (s *stubQuerier) GetProfileOwnSubject(_ context.Context, _ int64) (pgtype.Int8, error) {
	return pgtype.Int8{}, nil
}
func (s *stubQuerier) GetProfileOwnershipSubject(_ context.Context, _ int64) (pgtype.Int8, error) {
	return pgtype.Int8{}, nil
}
func (s *stubQuerier) GetProfilePolicyConfirmation(_ context.Context, _ coredb.GetProfilePolicyConfirmationParams) (coredb.ProfilePolicyConfirmation, error) {
	return coredb.ProfilePolicyConfirmation{}, nil
}
func (s *stubQuerier) GetSystemActorBySlug(_ context.Context, _ string) (coredb.GetSystemActorBySlugRow, error) {
	return coredb.GetSystemActorBySlugRow{}, nil
}
func (s *stubQuerier) IsProfile(_ context.Context, _ int64) (bool, error) {
	return false, nil
}
func (s *stubQuerier) ListProfilesByHolder(_ context.Context, _ int64) ([]coredb.Profile, error) {
	return nil, nil
}
func (s *stubQuerier) ListProfilesByParty(_ context.Context, _ pgtype.Int8) ([]coredb.Profile, error) {
	return nil, nil
}
func (s *stubQuerier) ListSystemActors(_ context.Context) ([]coredb.ListSystemActorsRow, error) {
	return nil, nil
}
func (s *stubQuerier) SetPrincipalDisabled(_ context.Context, _ coredb.SetPrincipalDisabledParams) (coredb.Principal, error) {
	return coredb.Principal{}, nil
}
func (s *stubQuerier) UpdateOrganization(_ context.Context, _ coredb.UpdateOrganizationParams) error {
	return nil
}
func (s *stubQuerier) UpdateOrganizationTaxIDBlob(_ context.Context, _ coredb.UpdateOrganizationTaxIDBlobParams) (int64, error) {
	return 0, nil
}
func (s *stubQuerier) UpdatePlatformFlags(_ context.Context, _ coredb.UpdatePlatformFlagsParams) (coredb.PlatformSetting, error) {
	return coredb.PlatformSetting{}, nil
}
func (s *stubQuerier) UpdateProfileStatus(_ context.Context, _ coredb.UpdateProfileStatusParams) (coredb.Profile, error) {
	return coredb.Profile{}, nil
}
func (s *stubQuerier) UpsertProfilePolicyConfirmation(_ context.Context, _ coredb.UpsertProfilePolicyConfirmationParams) (coredb.ProfilePolicyConfirmation, error) {
	return coredb.ProfilePolicyConfirmation{}, nil
}

var _ coredb.Querier = (*stubQuerier)(nil)

// --- test fixtures ---

func seedTypes() []coredb.Type {
	return []coredb.Type{
		{ID: 1, Slug: "entity"},
		{ID: 2, Slug: "legal_entity"},
		{ID: 3, Slug: "natural_person"},
		{ID: 4, Slug: "organization"},
		{ID: 5, Slug: "service_account"},
	}
}

// --- tests ---

func TestNew_Succeeds(t *testing.T) {
	t.Parallel()
	q := &stubQuerier{types: seedTypes()}
	r, err := types.New(context.Background(), q)
	if err != nil {
		t.Fatalf("New: unexpected error: %v", err)
	}
	if r == nil {
		t.Fatal("expected non-nil Resolver")
	}
}

func TestNew_QueryError(t *testing.T) {
	t.Parallel()
	wantErr := errors.New("db down")
	q := &stubQuerier{err: wantErr}
	_, err := types.New(context.Background(), q)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, wantErr) {
		t.Errorf("expected wrapped wantErr; got %v", err)
	}
}

func TestNew_EmptyTable(t *testing.T) {
	t.Parallel()
	q := &stubQuerier{types: nil}
	_, err := types.New(context.Background(), q)
	if err == nil {
		t.Fatal("expected error for empty types table, got nil")
	}
}

func TestIDForSlug_Found(t *testing.T) {
	t.Parallel()
	q := &stubQuerier{types: seedTypes()}
	r, err := types.New(context.Background(), q)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	cases := []struct {
		slug   string
		wantID int64
	}{
		{"entity", 1},
		{"legal_entity", 2},
		{"natural_person", 3},
		{"organization", 4},
		{"service_account", 5},
	}

	for _, tc := range cases {
		t.Run(tc.slug, func(t *testing.T) {
			t.Parallel()
			got, ok := r.IDForSlug(tc.slug)
			if !ok {
				t.Fatalf("IDForSlug(%q): not found", tc.slug)
			}
			if got != tc.wantID {
				t.Errorf("IDForSlug(%q) = %d; want %d", tc.slug, got, tc.wantID)
			}
		})
	}
}

func TestIDForSlug_NotFound(t *testing.T) {
	t.Parallel()
	q := &stubQuerier{types: seedTypes()}
	r, err := types.New(context.Background(), q)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	_, ok := r.IDForSlug("nonexistent_slug")
	if ok {
		t.Error("IDForSlug(unknown) reported found; want not found")
	}
}

func TestIDForSlugMust_Found(t *testing.T) {
	t.Parallel()
	q := &stubQuerier{types: seedTypes()}
	r, err := types.New(context.Background(), q)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	got := r.IDForSlugMust("natural_person")
	if got != 3 {
		t.Errorf("IDForSlugMust(natural_person) = %d; want 3", got)
	}
}

func TestIDForSlugMust_Panics(t *testing.T) {
	t.Parallel()
	q := &stubQuerier{types: seedTypes()}
	r, err := types.New(context.Background(), q)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	defer func() {
		if rec := recover(); rec == nil {
			t.Error("IDForSlugMust(unknown) did not panic")
		}
	}()
	r.IDForSlugMust("nonexistent_slug")
}
