package service

import (
	"context"
	"errors"
	"testing"

	"github.com/moduleforge/core-api/observer"
)

func newCorpService(t *testing.T, q *mockQuerier) *OrganizationService {
	t.Helper()
	return &OrganizationService{
		db:             newFakeDB(),
		az:             allowAllAuthz{},
		obs:            observer.NewObserverGroup(),
		cipher:         testRotatingCipher(t),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}
}

func TestOrganizationService_Create_WritesObserver(t *testing.T) {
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

	in := CreateOrganizationInput{LegalName: "Acme Corp", Jurisdiction: "DE"}
	corp, entityUUID, err := svc.Create(authedCtx(), q, in)
	if err != nil {
		t.Fatalf("Create: unexpected error: %v", err)
	}
	if corp.LegalName != "Acme Corp" {
		t.Errorf("legal_name: got %q, want %q", corp.LegalName, "Acme Corp")
	}
	if entityUUID.String() == "" {
		t.Error("expected non-empty entity UUID")
	}

	if len(rec.observeCalls) != 1 {
		t.Fatalf("expected 1 in-tx observe call, got %d", len(rec.observeCalls))
	}
	c := rec.observeCalls[0]
	if c.op != "create" {
		t.Errorf("op: got %q, want create", c.op)
	}
	if c.resource != "organization" {
		t.Errorf("resource: got %q, want organization", c.resource)
	}
}

func TestOrganizationService_Create_AuthzDenied(t *testing.T) {
	q := newMockQuerier()
	authzErr := errors.New("unauthorized")
	svc := &OrganizationService{
		db:             newFakeDB(),
		az:             denyAllAuthz{err: authzErr},
		obs:            observer.NewObserverGroup(),
		cipher:         testRotatingCipher(t),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}

	_, _, err := svc.Create(authedCtx(), q, CreateOrganizationInput{LegalName: "Foo"})
	if !errors.Is(err, authzErr) {
		t.Errorf("expected authz error, got %v", err)
	}
}

func TestOrganizationService_Create_EmptyLegalName(t *testing.T) {
	q := newMockQuerier()
	svc := newCorpService(t, q)

	_, _, err := svc.Create(authedCtx(), q, CreateOrganizationInput{LegalName: "   "})
	if !errors.Is(err, ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput, got %v", err)
	}
}

func TestOrganizationService_GetByEntityUUID_NotFound(t *testing.T) {
	q := newMockQuerier()
	svc := newCorpService(t, q)

	_, err := svc.GetByEntityUUID(context.Background(), q, randomUUID(nil))
	if !errors.Is(err, ErrForbidden) {
		t.Errorf("expected ErrForbidden for missing entity, got %v", err)
	}
}

func TestOrganizationService_GetByEntityUUID_Found(t *testing.T) {
	q := newMockQuerier()
	svc := newCorpService(t, q)

	// Create via the service to set up all rows.
	_, entityUUID, err := svc.Create(authedCtx(), q, CreateOrganizationInput{LegalName: "Beta LLC"})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	profile, err := svc.GetByEntityUUID(context.Background(), q, entityUUID)
	if err != nil {
		t.Fatalf("GetByEntityUUID: %v", err)
	}
	if profile.Kind != "organization" {
		t.Errorf("kind: got %q, want organization", profile.Kind)
	}
}

func TestOrganizationService_Update_AuthzDenied(t *testing.T) {
	q := newMockQuerier()
	authzErr := errors.New("unauthorized")

	// First create via allow-all service.
	setupSvc := newCorpService(t, q)
	_, entityUUID, err := setupSvc.Create(authedCtx(), q, CreateOrganizationInput{LegalName: "Gamma Inc"})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	svc := &OrganizationService{
		db:             newFakeDB(),
		az:             denyAllAuthz{err: authzErr},
		obs:            observer.NewObserverGroup(),
		cipher:         testRotatingCipher(t),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}
	ln := "Delta Inc"
	err = svc.UpdateByEntityUUID(authedCtx(), q, entityUUID, UpdateOrganizationInput{LegalName: &ln})
	if !errors.Is(err, authzErr) {
		t.Errorf("expected authz error, got %v", err)
	}
}

func TestOrganizationService_Update_AdminSucceeds(t *testing.T) {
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

	_, entityUUID, err := svc.Create(authedCtx(), q, CreateOrganizationInput{LegalName: "Epsilon Corp"})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	// Reset recording after create.
	rec.observeCalls = nil
	rec.observeAfterCommitCalls = nil

	ln := "Epsilon Corporation"
	err = svc.UpdateByEntityUUID(authedCtx(), q, entityUUID, UpdateOrganizationInput{LegalName: &ln})
	if err != nil {
		t.Fatalf("Update: unexpected error: %v", err)
	}

	if len(rec.observeCalls) != 1 {
		t.Fatalf("expected 1 in-tx observe call for update, got %d", len(rec.observeCalls))
	}
	if rec.observeCalls[0].op != "update" {
		t.Errorf("op: got %q, want update", rec.observeCalls[0].op)
	}
}

func TestOrganizationService_UpdateByEntityUUID_NotFound(t *testing.T) {
	q := newMockQuerier()
	svc := newCorpService(t, q)

	ln := "X"
	err := svc.UpdateByEntityUUID(authedCtx(), q, randomUUID(t), UpdateOrganizationInput{LegalName: &ln})
	if !errors.Is(err, ErrForbidden) {
		t.Errorf("expected ErrForbidden for missing entity, got %v", err)
	}
}

// TestOrganizationService_GetByEntityUUID_AuthzDenied verifies that a caller
// blocked by the Authorizer receives ErrForbidden before any profile data is
// read. This is the primary enforcement gate for the getCorporation path.
func TestOrganizationService_GetByEntityUUID_AuthzDenied(t *testing.T) {
	q := newMockQuerier()
	authzErr := errors.New("denied")
	svc := &OrganizationService{
		db:             newFakeDB(),
		az:             denyAllAuthz{err: authzErr},
		obs:            observer.NewObserverGroup(),
		cipher:         testRotatingCipher(t),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}

	// Seed the organization so the resolver succeeds; authz should fire next and deny.
	entityUUID := q.seedOrganization("Denied Corp", nil)
	_, err := svc.GetByEntityUUID(context.Background(), q, entityUUID)
	if !errors.Is(err, authzErr) {
		t.Errorf("expected authz error, got %v", err)
	}
}

// TestOrganizationService_GetByEntityUUID_AdminSeesEIN verifies that an admin
// caller (Authorize passes) reading an organization with an EIN gets the EIN
// included in the returned Profile. The service always decrypts and populates
// TaxID/TaxIDType when a cipher is configured; the Authorize gate is the only
// access control at the service layer.
func TestOrganizationService_GetByEntityUUID_AdminSeesEIN(t *testing.T) {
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

	const plainEIN = "12-3456789"
	einBlob, err := cipher.Encrypt(context.Background(), plainEIN)
	if err != nil {
		t.Fatalf("encrypt ein: %v", err)
	}
	entityUUID := q.seedOrganization("Visible Corp", einBlob)

	profile, err := svc.GetByEntityUUID(context.Background(), q, entityUUID)
	if err != nil {
		t.Fatalf("GetByEntityUUID: unexpected error: %v", err)
	}
	if profile.Kind != "organization" {
		t.Errorf("kind: got %q, want organization", profile.Kind)
	}
	if profile.TaxIDType != "EIN" {
		t.Errorf("TaxIDType: got %q, want EIN", profile.TaxIDType)
	}
	if profile.TaxID != plainEIN {
		t.Errorf("TaxID: got %q, want %q", profile.TaxID, plainEIN)
	}
}

// TestOrganizationService_GetByEntityUUID_GrantedCallerSeesEIN verifies that a
// non-admin caller whose Authorize check passes (grant-based) also receives the
// full profile including EIN. For organizations there is no "subject" own-predicate
// (non-admins are never organizations), so any caller that clears the Authorize
// gate is treated equivalently at the service layer. The HTTP handler's
// profileResponse includes tax_id for every authorized caller; further field-level
// restriction is a future hardening step documented in next-steps.md.
func TestOrganizationService_GetByEntityUUID_GrantedCallerSeesEIN(t *testing.T) {
	q := newMockQuerier()
	cipher := testRotatingCipher(t)
	// allowAllAuthz simulates a non-admin caller whose grant-based check passed.
	svc := &OrganizationService{
		db:             newFakeDB(),
		az:             allowAllAuthz{},
		obs:            observer.NewObserverGroup(),
		cipher:         cipher,
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}

	const plainEIN = "98-7654321"
	einBlob, err := cipher.Encrypt(context.Background(), plainEIN)
	if err != nil {
		t.Fatalf("encrypt ein: %v", err)
	}
	entityUUID := q.seedOrganization("Granted Corp", einBlob)

	profile, err := svc.GetByEntityUUID(context.Background(), q, entityUUID)
	if err != nil {
		t.Fatalf("GetByEntityUUID: unexpected error: %v", err)
	}
	// Any caller cleared by Authorize receives the full profile including EIN.
	// No secondary subject-based strip happens at the service layer for organizations.
	if profile.TaxID != plainEIN {
		t.Errorf("TaxID: got %q, want %q", profile.TaxID, plainEIN)
	}
	if profile.TaxIDType != "EIN" {
		t.Errorf("TaxIDType: got %q, want EIN", profile.TaxIDType)
	}
}
