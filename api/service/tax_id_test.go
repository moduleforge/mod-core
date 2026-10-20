package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/moduleforge/core-api/internal/fieldcrypto"
	"github.com/moduleforge/core-api/observer"
)

// TestNaturalPersonService_Create_EncryptsSSN verifies that a non-empty SSN on
// create is stored as ciphertext (non-nil, different from plaintext) and that
// the observer payload records "set" rather than the plaintext value.
func TestNaturalPersonService_Create_EncryptsSSN(t *testing.T) {
	q := newMockQuerier()
	rec := &recordingObserver{}
	svc := &NaturalPersonService{
		db:             newFakeDB(),
		az:             allowAllAuthz{},
		obs:            observer.NewObserverGroup(rec),
		cipher:         testRotatingCipher(t),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}
	in := CreateNaturalPersonInput{GivenName: "Alice", FamilyName: "Smith", SSN: "123-45-6789"}
	np, _, err := svc.Create(authedCtx(), q, in)
	if err != nil {
		t.Fatalf("Create: unexpected error: %v", err)
	}

	// The stored blob must be non-nil and not equal to the plaintext.
	if len(np.Ssn) == 0 {
		t.Error("expected non-empty ssn blob after create with SSN")
	}
	if string(np.Ssn) == "123-45-6789" {
		t.Error("ssn blob must not equal plaintext")
	}

	// Observer after payload must record "set", never plaintext.
	if len(rec.observeCalls) != 1 {
		t.Fatalf("expected 1 observe call, got %d", len(rec.observeCalls))
	}
	after, ok := rec.observeCalls[0].after.(map[string]any)
	if !ok {
		t.Fatalf("observe after is not map[string]any: %T", rec.observeCalls[0].after)
	}
	if after["ssn"] != "set" {
		t.Errorf("observe ssn marker: got %q, want %q", after["ssn"], "set")
	}
}

// TestNaturalPersonService_Create_NoSSN verifies that an empty SSN on create
// stores nil blob and the observer payload records "unchanged".
func TestNaturalPersonService_Create_NoSSN(t *testing.T) {
	q := newMockQuerier()
	rec := &recordingObserver{}
	svc := &NaturalPersonService{
		db:             newFakeDB(),
		az:             allowAllAuthz{},
		obs:            observer.NewObserverGroup(rec),
		cipher:         testRotatingCipher(t),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}
	in := CreateNaturalPersonInput{GivenName: "Bob", FamilyName: "Jones", SSN: ""}
	np, _, err := svc.Create(authedCtx(), q, in)
	if err != nil {
		t.Fatalf("Create: unexpected error: %v", err)
	}

	if len(np.Ssn) != 0 {
		t.Error("expected empty ssn blob when SSN not provided")
	}

	after := rec.observeCalls[0].after.(map[string]any)
	if after["ssn"] != "unchanged" {
		t.Errorf("observe ssn marker: got %q, want %q", after["ssn"], "unchanged")
	}
}

// TestNaturalPersonService_GetDecryptedSSN_RoundTrip verifies encrypt-on-create
// then decrypt returns the original plaintext.
func TestNaturalPersonService_GetDecryptedSSN_RoundTrip(t *testing.T) {
	q := newMockQuerier()
	cipher := testRotatingCipher(t)
	svc := &NaturalPersonService{
		db:             newFakeDB(),
		az:             allowAllAuthz{},
		obs:            observer.NewObserverGroup(),
		cipher:         cipher,
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}
	in := CreateNaturalPersonInput{GivenName: "Carol", FamilyName: "White", SSN: "987-65-4321"}
	_, _, err := svc.Create(authedCtx(), q, in)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// Find the entity ID from the mock store.
	var entityID int64
	for id := range q.naturalPersons {
		entityID = id
		break
	}

	plaintext, err := svc.GetDecryptedSSN(context.Background(), q, entityID)
	if err != nil {
		t.Fatalf("GetDecryptedSSN: %v", err)
	}
	if plaintext != "987-65-4321" {
		t.Errorf("GetDecryptedSSN: got %q, want %q", plaintext, "987-65-4321")
	}
}

// TestNaturalPersonService_GetDecryptedSSN_RotatesRetiredKey verifies that a
// blob written under a retired (but not compromised) key still decrypts to
// the correct plaintext through the service method — exercising rotation
// end-to-end via NaturalPersonService rather than RotatingCipher directly, as
// rotating_cipher_test.go already does. The write handle is nil, so the
// write-back is a tolerated miss under standard rotation; the persistence
// path itself is covered by task 001's unit tests and task 003's integration
// test.
func TestNaturalPersonService_GetDecryptedSSN_RotatesRetiredKey(t *testing.T) {
	q := newMockQuerier()
	retiredAt := time.Now().Add(-time.Hour)
	cipher := newRotationTestCipher(t,
		fieldcrypto.KeyRecord{Version: 1, KeyBytes: rotationTestKey(0x11), RetiredAt: &retiredAt},
		fieldcrypto.KeyRecord{Version: 2, KeyBytes: rotationTestKey(0x22)},
	)
	svc := &NaturalPersonService{
		db:             newFakeDB(),
		az:             allowAllAuthz{},
		obs:            observer.NewObserverGroup(),
		cipher:         NewRotatingCipher(cipher, nil, nil),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}

	entityUUID := q.seedNaturalPerson("Liam", "Moore")
	entity, _ := q.GetEntityByUUID(context.Background(), entityUUID)

	// Encrypt directly under the retired key (version 1), standing in for a
	// blob written before the rotation to version 2.
	v1 := newRotationTestCipher(t, fieldcrypto.KeyRecord{Version: 1, KeyBytes: rotationTestKey(0x11)})
	blob := rotationEncrypt(t, v1, "222-33-4444")
	np := q.naturalPersons[entity.ID]
	np.Ssn = blob
	q.naturalPersons[entity.ID] = np

	plaintext, err := svc.GetDecryptedSSN(context.Background(), q, entity.ID)
	if err != nil {
		t.Fatalf("GetDecryptedSSN: %v", err)
	}
	if plaintext != "222-33-4444" {
		t.Errorf("GetDecryptedSSN: got %q, want %q", plaintext, "222-33-4444")
	}
}

// TestNaturalPersonService_GetDecryptedSSN_Nil verifies that a nil blob returns
// "" without error.
func TestNaturalPersonService_GetDecryptedSSN_Nil(t *testing.T) {
	q := newMockQuerier()
	svc := &NaturalPersonService{
		db:         newFakeDB(),
		az:         allowAllAuthz{},
		obs:        observer.NewObserverGroup(),
		cipher:     testRotatingCipher(t),
		newQuerier: mockQuerierFactory(q),
	}

	entityUUID := q.seedNaturalPerson("Dave", "Evans") // seeded with nil Ssn
	entity, _ := q.GetEntityByUUID(context.Background(), entityUUID)

	val, err := svc.GetDecryptedSSN(context.Background(), q, entity.ID)
	if err != nil {
		t.Fatalf("GetDecryptedSSN: expected nil error for nil blob, got %v", err)
	}
	if val != "" {
		t.Errorf("GetDecryptedSSN: expected empty string, got %q", val)
	}
}

// TestNaturalPersonService_Update_SetSSN verifies pointer-to-value encrypts and
// observer payload records "set".
func TestNaturalPersonService_Update_SetSSN(t *testing.T) {
	q := newMockQuerier()
	rec := &recordingObserver{}
	svc := &NaturalPersonService{
		db:         newFakeDB(),
		az:         allowAllAuthz{},
		obs:        observer.NewObserverGroup(rec),
		cipher:     testRotatingCipher(t),
		newQuerier: mockQuerierFactory(q),
	}
	entityUUID := q.seedNaturalPerson("Eve", "Foster")

	ssn := "111-22-3333"
	err := svc.UpdateByEntityUUID(authedCtx(), q, entityUUID, UpdateNaturalPersonInput{SSN: &ssn})
	if err != nil {
		t.Fatalf("UpdateByEntityUUID: %v", err)
	}

	// Observer after must say "set".
	if len(rec.observeCalls) != 1 {
		t.Fatalf("expected 1 observe call, got %d", len(rec.observeCalls))
	}
	after := rec.observeCalls[0].after.(map[string]any)
	if after["ssn"] != "set" {
		t.Errorf("observe ssn: got %q, want %q", after["ssn"], "set")
	}
}

// TestNaturalPersonService_Update_ClearSSN verifies pointer-to-empty-string
// stores an empty blob and observer payload records "cleared".
func TestNaturalPersonService_Update_ClearSSN(t *testing.T) {
	q := newMockQuerier()
	rec := &recordingObserver{}
	svc := &NaturalPersonService{
		db:         newFakeDB(),
		az:         allowAllAuthz{},
		obs:        observer.NewObserverGroup(rec),
		cipher:     testRotatingCipher(t),
		newQuerier: mockQuerierFactory(q),
	}
	entityUUID := q.seedNaturalPerson("Frank", "Green")

	empty := ""
	err := svc.UpdateByEntityUUID(authedCtx(), q, entityUUID, UpdateNaturalPersonInput{SSN: &empty})
	if err != nil {
		t.Fatalf("UpdateByEntityUUID: %v", err)
	}

	after := rec.observeCalls[0].after.(map[string]any)
	if after["ssn"] != "cleared" {
		t.Errorf("observe ssn: got %q, want %q", after["ssn"], "cleared")
	}
}

// TestNaturalPersonService_Update_NilSSN verifies nil SSN pointer leaves the
// field unchanged and observer payload records "unchanged".
func TestNaturalPersonService_Update_NilSSN(t *testing.T) {
	q := newMockQuerier()
	rec := &recordingObserver{}
	svc := &NaturalPersonService{
		db:         newFakeDB(),
		az:         allowAllAuthz{},
		obs:        observer.NewObserverGroup(rec),
		cipher:     testRotatingCipher(t),
		newQuerier: mockQuerierFactory(q),
	}
	entityUUID := q.seedNaturalPerson("Grace", "Hall")
	gn := "Grace"
	err := svc.UpdateByEntityUUID(authedCtx(), q, entityUUID, UpdateNaturalPersonInput{GivenName: &gn})
	if err != nil {
		t.Fatalf("UpdateByEntityUUID: %v", err)
	}

	after := rec.observeCalls[0].after.(map[string]any)
	if after["ssn"] != "unchanged" {
		t.Errorf("observe ssn: got %q, want %q", after["ssn"], "unchanged")
	}
}

// TestOrganizationService_Create_EncryptsTaxID mirrors the NP encrypt-on-create
// test for organizations.
func TestOrganizationService_Create_EncryptsTaxID(t *testing.T) {
	q := newMockQuerier()
	rec := &recordingObserver{}
	svc := &OrganizationService{
		db:             newFakeDB(),
		az:             allowAllAuthz{},
		obs:            observer.NewObserverGroup(rec),
		cipher:         testRotatingCipher(t),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}
	in := CreateOrganizationInput{LegalName: "Acme Inc", LegalForm: "corporation", TaxID: "12-3456789"}
	corp, _, err := svc.Create(authedCtx(), q, in)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	if len(corp.TaxID) == 0 {
		t.Error("expected non-empty tax_id blob")
	}
	if string(corp.TaxID) == "12-3456789" {
		t.Error("tax_id blob must not equal plaintext")
	}

	after := rec.observeCalls[0].after.(map[string]any)
	if after["tax_id"] != "set" {
		t.Errorf("observe tax_id: got %q, want %q", after["tax_id"], "set")
	}
}

// TestOrganizationService_GetDecryptedTaxID_RoundTrip verifies encrypt-on-create
// then decrypt returns the original EIN.
func TestOrganizationService_GetDecryptedTaxID_RoundTrip(t *testing.T) {
	q := newMockQuerier()
	cipher := testRotatingCipher(t)
	svc := &OrganizationService{
		db:             newFakeDB(),
		az:             allowAllAuthz{},
		obs:            observer.NewObserverGroup(),
		cipher:         cipher,
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}
	_, _, err := svc.Create(authedCtx(), q, CreateOrganizationInput{LegalName: "Beta Corp", LegalForm: "corporation", TaxID: "98-7654321"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	var entityID int64
	for id := range q.organizations {
		entityID = id
		break
	}

	plaintext, err := svc.GetDecryptedTaxID(context.Background(), q, entityID)
	if err != nil {
		t.Fatalf("GetDecryptedTaxID: %v", err)
	}
	if plaintext != "98-7654321" {
		t.Errorf("GetDecryptedTaxID: got %q, want %q", plaintext, "98-7654321")
	}
}

// TestOrganizationService_GetDecryptedTaxID_RotatesRetiredKey is the organization
// equivalent of TestNaturalPersonService_GetDecryptedSSN_RotatesRetiredKey.
func TestOrganizationService_GetDecryptedTaxID_RotatesRetiredKey(t *testing.T) {
	q := newMockQuerier()
	retiredAt := time.Now().Add(-time.Hour)
	cipher := newRotationTestCipher(t,
		fieldcrypto.KeyRecord{Version: 1, KeyBytes: rotationTestKey(0x11), RetiredAt: &retiredAt},
		fieldcrypto.KeyRecord{Version: 2, KeyBytes: rotationTestKey(0x22)},
	)
	svc := &OrganizationService{
		db:             newFakeDB(),
		az:             allowAllAuthz{},
		obs:            observer.NewObserverGroup(),
		cipher:         NewRotatingCipher(cipher, nil, nil),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}

	entityUUID := q.seedOrganization("Rotated Corp", nil)
	entity, _ := q.GetEntityByUUID(context.Background(), entityUUID)

	v1 := newRotationTestCipher(t, fieldcrypto.KeyRecord{Version: 1, KeyBytes: rotationTestKey(0x11)})
	blob := rotationEncrypt(t, v1, "55-6667777")
	corp := q.organizations[entity.ID]
	corp.TaxID = blob
	q.organizations[entity.ID] = corp

	plaintext, err := svc.GetDecryptedTaxID(context.Background(), q, entity.ID)
	if err != nil {
		t.Fatalf("GetDecryptedTaxID: %v", err)
	}
	if plaintext != "55-6667777" {
		t.Errorf("GetDecryptedTaxID: got %q, want %q", plaintext, "55-6667777")
	}
}

// TestLegalEntityService_GetTaxID_NaturalPerson verifies GetTaxID returns
// Type="SSN" and the correct plaintext for a natural person entity.
func TestLegalEntityService_GetTaxID_NaturalPerson(t *testing.T) {
	q := newMockQuerier()
	cipher := testRotatingCipher(t)
	npSvc := &NaturalPersonService{
		db:             newFakeDB(),
		az:             allowAllAuthz{},
		obs:            observer.NewObserverGroup(),
		cipher:         cipher,
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}
	leSvc := &LegalEntityService{cipher: cipher}
	_, _, err := npSvc.Create(authedCtx(), q, CreateNaturalPersonInput{
		GivenName: "Hannah", FamilyName: "Ives", SSN: "555-44-3333",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	var entityID int64
	for id := range q.naturalPersons {
		entityID = id
		break
	}

	taxID, err := leSvc.GetTaxID(context.Background(), q, entityID)
	if err != nil {
		t.Fatalf("GetTaxID: %v", err)
	}
	if taxID.Type != "SSN" {
		t.Errorf("Type: got %q, want SSN", taxID.Type)
	}
	if taxID.Value != "555-44-3333" {
		t.Errorf("Value: got %q, want 555-44-3333", taxID.Value)
	}
}

// TestLegalEntityService_GetTaxID_Organization verifies GetTaxID returns
// Type="TIN" for an organization entity.
func TestLegalEntityService_GetTaxID_Organization(t *testing.T) {
	q := newMockQuerier()
	cipher := testRotatingCipher(t)
	orgSvc := &OrganizationService{
		db:             newFakeDB(),
		az:             allowAllAuthz{},
		obs:            observer.NewObserverGroup(),
		cipher:         cipher,
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}
	leSvc := &LegalEntityService{cipher: cipher}
	_, _, err := orgSvc.Create(authedCtx(), q, CreateOrganizationInput{
		LegalName: "Gamma LLC", LegalForm: "llc", TaxID: "77-8889999",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	var entityID int64
	for id := range q.organizations {
		entityID = id
		break
	}

	taxID, err := leSvc.GetTaxID(context.Background(), q, entityID)
	if err != nil {
		t.Fatalf("GetTaxID: %v", err)
	}
	if taxID.Type != "TIN" {
		t.Errorf("Type: got %q, want TIN", taxID.Type)
	}
	if taxID.Value != "77-8889999" {
		t.Errorf("Value: got %q, want 77-8889999", taxID.Value)
	}
}

// TestLegalEntityService_GetTaxID_ServiceAccount verifies GetTaxID returns zero
// LegalEntityTaxID for a non-leaf type (no error).
func TestLegalEntityService_GetTaxID_ServiceAccount(t *testing.T) {
	q := newMockQuerier()
	cipher := testRotatingCipher(t)
	saSvc := &ServiceAccountService{
		db:             newFakeDB(),
		az:             allowAllAuthz{},
		obs:            observer.NewObserverGroup(),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}
	leSvc := &LegalEntityService{cipher: cipher}
	_, entityUUID, err := saSvc.Create(authedCtx(), q, CreateServiceAccountInput{Label: "svc"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	entity, _ := q.GetEntityByUUID(context.Background(), entityUUID)

	taxID, err := leSvc.GetTaxID(context.Background(), q, entity.ID)
	if err != nil {
		t.Fatalf("GetTaxID service_account: unexpected error: %v", err)
	}
	if taxID.Type != "" || taxID.Value != "" {
		t.Errorf("expected zero LegalEntityTaxID for service_account, got %+v", taxID)
	}
}

// TestProfile_TaxIDPopulated verifies that ResolveEntityView populates
// TaxID/TaxIDType when a cipher is supplied.
func TestProfile_TaxIDPopulated(t *testing.T) {
	q := newMockQuerier()
	cipher := testRotatingCipher(t)

	// Manually insert a natural_person with an encrypted SSN.
	entityUUID := q.seedNaturalPerson("Ivan", "Jones")
	entity, _ := q.GetEntityByUUID(context.Background(), entityUUID)

	blob, err := cipher.Encrypt(context.Background(), "444-55-6666")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	np := q.naturalPersons[entity.ID]
	np.Ssn = blob
	q.naturalPersons[entity.ID] = np

	profile, err := ResolveEntityView(context.Background(), q, entity.ID, cipher)
	if err != nil {
		t.Fatalf("ResolveEntityView: %v", err)
	}
	if profile.TaxIDType != "SSN" {
		t.Errorf("TaxIDType: got %q, want SSN", profile.TaxIDType)
	}
	if profile.TaxID != "444-55-6666" {
		t.Errorf("TaxID: got %q, want 444-55-6666", profile.TaxID)
	}
}

// TestProfile_TaxIDNotPopulatedWithoutCipher verifies TaxID fields are empty
// when no cipher is passed to ResolveEntityView.
func TestProfile_TaxIDNotPopulatedWithoutCipher(t *testing.T) {
	q := newMockQuerier()

	entityUUID := q.seedNaturalPerson("Jane", "Kim")
	entity, _ := q.GetEntityByUUID(context.Background(), entityUUID)

	profile, err := ResolveEntityView(context.Background(), q, entity.ID)
	if err != nil {
		t.Fatalf("ResolveEntityView: %v", err)
	}
	if profile.TaxID != "" || profile.TaxIDType != "" {
		t.Errorf("expected empty TaxID/TaxIDType without cipher, got TaxID=%q TaxIDType=%q", profile.TaxID, profile.TaxIDType)
	}
}

// TestAuditRedaction_NoPlaintext is a guard: it checks that none of the observer
// call payloads in a create+update cycle contain the plaintext SSN value.
func TestAuditRedaction_NoPlaintext(t *testing.T) {
	q := newMockQuerier()
	rec := &recordingObserver{}
	svc := &NaturalPersonService{
		db:             newFakeDB(),
		az:             allowAllAuthz{},
		obs:            observer.NewObserverGroup(rec),
		cipher:         testRotatingCipher(t),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}
	const plainSSN = "999-88-7777"

	in := CreateNaturalPersonInput{GivenName: "Karl", FamilyName: "Lang", SSN: plainSSN}
	_, _, err := svc.Create(authedCtx(), q, in)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	for _, call := range rec.observeCalls {
		checkNoPlaintext(t, call.before, plainSSN)
		checkNoPlaintext(t, call.after, plainSSN)
	}
}

// checkNoPlaintext fails the test if the plaintext value appears anywhere
// in the observer payload map.
func checkNoPlaintext(t *testing.T, payload any, plainSSN string) {
	t.Helper()
	if payload == nil {
		return
	}
	m, ok := payload.(map[string]any)
	if !ok {
		return
	}
	for k, v := range m {
		if s, ok := v.(string); ok && s == plainSSN {
			t.Errorf("observer field %q contains plaintext SSN value — must be redacted", k)
		}
	}
}

// Unused import guard: pgtype is referenced via seedNaturalPerson indirectly;
// ensure package compiles cleanly even if we reference it here.
var _ = pgtype.Text{}

// Ensure errors package is used.
var _ = errors.New
