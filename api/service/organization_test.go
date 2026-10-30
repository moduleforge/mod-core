package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/moduleforge/core-api/apiresp"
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

	in := CreateOrganizationInput{LegalName: "Acme Corp", LegalForm: "corporation", Jurisdiction: "DE"}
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

	_, _, err := svc.Create(authedCtx(), q, CreateOrganizationInput{LegalName: "Foo", LegalForm: "corporation"})
	if !errors.Is(err, authzErr) {
		t.Errorf("expected authz error, got %v", err)
	}
}

func TestOrganizationService_Create_EmptyLegalName(t *testing.T) {
	q := newMockQuerier()
	svc := newCorpService(t, q)

	_, _, err := svc.Create(authedCtx(), q, CreateOrganizationInput{LegalName: "   ", LegalForm: "corporation"})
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
	_, entityUUID, err := svc.Create(authedCtx(), q, CreateOrganizationInput{LegalName: "Beta LLC", LegalForm: "corporation"})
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
	_, entityUUID, err := setupSvc.Create(authedCtx(), q, CreateOrganizationInput{LegalName: "Gamma Inc", LegalForm: "corporation"})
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

	_, entityUUID, err := svc.Create(authedCtx(), q, CreateOrganizationInput{LegalName: "Epsilon Corp", LegalForm: "corporation"})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	// Reset recording after create.
	rec.observeCalls = nil
	rec.observeAfterCommitCalls = nil

	ln := "Epsilon Holdings"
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
// read. This is the primary enforcement gate for the getOrganization path.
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

// TestOrganizationService_GetByEntityUUID_AdminSeesTIN verifies that an admin
// caller (Authorize passes) reading an organization with a tax id gets the TIN
// included in the returned Profile. The service always decrypts and populates
// TaxID/TaxIDType when a cipher is configured; the Authorize gate is the only
// access control at the service layer.
func TestOrganizationService_GetByEntityUUID_AdminSeesTIN(t *testing.T) {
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

	const plainTIN = "12-3456789"
	tinBlob, err := cipher.Encrypt(context.Background(), plainTIN)
	if err != nil {
		t.Fatalf("encrypt tax_id: %v", err)
	}
	entityUUID := q.seedOrganization("Visible Corp", tinBlob)

	profile, err := svc.GetByEntityUUID(context.Background(), q, entityUUID)
	if err != nil {
		t.Fatalf("GetByEntityUUID: unexpected error: %v", err)
	}
	if profile.Kind != "organization" {
		t.Errorf("kind: got %q, want organization", profile.Kind)
	}
	if profile.TaxIDType != "TIN" {
		t.Errorf("TaxIDType: got %q, want TIN", profile.TaxIDType)
	}
	if profile.TaxID != plainTIN {
		t.Errorf("TaxID: got %q, want %q", profile.TaxID, plainTIN)
	}
}

// TestOrganizationService_GetByEntityUUID_GrantedCallerSeesTIN verifies that a
// non-admin caller whose Authorize check passes (grant-based) also receives the
// full profile including the TIN. For organizations there is no "subject" own-predicate
// (non-admins are never organizations), so any caller that clears the Authorize
// gate is treated equivalently at the service layer. The HTTP handler's
// profileResponse includes tax_id for every authorized caller; further field-level
// restriction is a future hardening step documented in next-steps.md.
func TestOrganizationService_GetByEntityUUID_GrantedCallerSeesTIN(t *testing.T) {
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

	const plainTIN = "98-7654321"
	tinBlob, err := cipher.Encrypt(context.Background(), plainTIN)
	if err != nil {
		t.Fatalf("encrypt tax_id: %v", err)
	}
	entityUUID := q.seedOrganization("Granted Corp", tinBlob)

	profile, err := svc.GetByEntityUUID(context.Background(), q, entityUUID)
	if err != nil {
		t.Fatalf("GetByEntityUUID: unexpected error: %v", err)
	}
	// Any caller cleared by Authorize receives the full profile including the TIN.
	// No secondary subject-based strip happens at the service layer for organizations.
	if profile.TaxID != plainTIN {
		t.Errorf("TaxID: got %q, want %q", profile.TaxID, plainTIN)
	}
	if profile.TaxIDType != "TIN" {
		t.Errorf("TaxIDType: got %q, want TIN", profile.TaxIDType)
	}
}

// ownerAwareAuthz is an Authorizer that also implements the owner-scoped
// type-level capability and records its calls.
type ownerAwareAuthz struct {
	allowAllAuthz
	calls []ownerCall
}

type ownerCall struct {
	op      string
	typeID  int64
	ownerID int64
}

func (a *ownerAwareAuthz) AuthorizeTypeIn(_ context.Context, op string, typeID, ownerID int64) error {
	a.calls = append(a.calls, ownerCall{op, typeID, ownerID})
	return nil
}

func TestOrganizationService_Create_LegalFormValidation(t *testing.T) {
	for _, tc := range []struct {
		form string
		ok   bool
	}{
		{"corporation", true},
		{"llc", true},
		{"partnership", true},
		{"nonprofit", true},
		{"public_body", true},
		{"trust", true},
		{"", false},
		{"  ", false},
		{"inc", false},
		{"LLC", false},
	} {
		t.Run(tc.form, func(t *testing.T) {
			q := newMockQuerier()
			svc := newCorpService(t, q)
			_, _, err := svc.Create(authedCtx(), q, CreateOrganizationInput{LegalName: "Acme", LegalForm: tc.form})
			if tc.ok {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("want ErrInvalidInput, got %v", err)
			}
			rec := httptest.NewRecorder()
			apiresp.WriteError(rec, httptest.NewRequest(http.MethodPost, "/", nil), err)
			if !strings.Contains(rec.Body.String(), "organizations.legal_form_invalid") {
				t.Errorf("want organizations.legal_form_invalid detail, got %s", rec.Body.String())
			}
			if len(q.organizations) != 0 {
				t.Errorf("an organization row was created for invalid legal_form %q", tc.form)
			}
		})
	}
}

func TestOrganizationService_Create_AuthorizesTypeInResolvedOwner(t *testing.T) {
	q := newMockQuerier()
	q.ownershipSubject = pgtype.Int8{Int64: 77, Valid: true}
	az := &ownerAwareAuthz{}
	svc := newCorpService(t, q)
	svc.az = az

	_, _, err := svc.Create(authedCtx(), q, CreateOrganizationInput{
		LegalName: "Acme", LegalForm: "trust", RegistrationNumber: "HRB 123",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	typeID := q.types["organization"].ID
	if len(az.calls) != 1 || az.calls[0] != (ownerCall{"create", typeID, 77}) {
		t.Errorf("AuthorizeTypeIn calls = %+v; want exactly [{create %d 77}]", az.calls, typeID)
	}
	for _, o := range q.organizations {
		if o.LegalForm != "trust" || o.RegistrationNumber.String != "HRB 123" {
			t.Errorf("stored organization = %+v; want legal_form trust, registration_number HRB 123", o)
		}
	}
}

func TestOrganizationService_Update_LegalFormAndRegistrationNumber(t *testing.T) {
	q := newMockQuerier()
	svc := newCorpService(t, q)
	_, entityUUID, err := svc.Create(authedCtx(), q, CreateOrganizationInput{LegalName: "Acme", LegalForm: "llc"})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	bad := "inc"
	if err := svc.UpdateByEntityUUID(authedCtx(), q, entityUUID, UpdateOrganizationInput{LegalForm: &bad}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("invalid legal_form: want ErrInvalidInput, got %v", err)
	}

	form, reg := "nonprofit", "R-1"
	if err := svc.UpdateByEntityUUID(authedCtx(), q, entityUUID, UpdateOrganizationInput{LegalForm: &form, RegistrationNumber: &reg}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	for _, o := range q.organizations {
		if o.LegalForm != "nonprofit" || o.RegistrationNumber.String != "R-1" {
			t.Errorf("stored organization = %+v", o)
		}
	}
}

// failIfCalledAuthz fails the test when any authorization method is called.
type failIfCalledAuthz struct{ t *testing.T }

func (a failIfCalledAuthz) Authorize(context.Context, string, *int64) error {
	a.t.Helper()
	a.t.Error("CreateInTx must not call the Authorizer")
	return ErrForbidden
}

func newCorpServiceRec(t *testing.T, q *mockQuerier, rec *recordingObserver) *OrganizationService {
	t.Helper()
	return &OrganizationService{
		db:             newFakeDB(),
		az:             failIfCalledAuthz{t},
		obs:            observer.NewObserverGroup(rec),
		cipher:         testRotatingCipher(t),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}
}

func TestOrganizationCreateInTx_NormalizesAndObserves(t *testing.T) {
	q := newMockQuerier()
	rec := &recordingObserver{}
	svc := newCorpServiceRec(t, q, rec)

	org, u, id, err := svc.CreateInTx(authedCtx(), &fakeTx{}, CreateOrganizationInput{
		LegalName: "  Acme  ", LegalForm: " llc ", Jurisdiction: "  ", RegistrationNumber: "", TaxID: "  12-3456789 ",
	})
	if err != nil {
		t.Fatalf("CreateInTx: %v", err)
	}
	if org.LegalName != "Acme" || org.LegalForm != "llc" {
		t.Errorf("legal_name/form = %q/%q; want trimmed Acme/llc", org.LegalName, org.LegalForm)
	}
	if org.Jurisdiction.Valid || org.RegistrationNumber.Valid {
		t.Errorf("blank jurisdiction/registration_number stored %+v / %+v; want NULL", org.Jurisdiction, org.RegistrationNumber)
	}
	if len(org.TaxID) == 0 || strings.Contains(string(org.TaxID), "12-3456789") {
		t.Errorf("tax_id = %q; want a non-empty encrypted blob", org.TaxID)
	}
	plain, err := svc.cipher.DecryptOrganizationTaxID(context.Background(), id, org.TaxID)
	if err != nil || plain != "12-3456789" {
		t.Errorf("decrypted tax_id = %q, %v; want trimmed plaintext", plain, err)
	}
	row := q.entities[u]
	if row.ID != id || row.OwnerID.Int64 != actingUserID || row.CreatedByProfileID.Int64 != actingProfileID {
		t.Errorf("entity = %+v; want default owner/creator of the acting profile", row)
	}

	if len(rec.observeCalls) != 1 {
		t.Fatalf("in-tx observe calls = %d; want 1", len(rec.observeCalls))
	}
	c := rec.observeCalls[0]
	if c.op != "create" || c.resource != "organization" || c.targetEntityID == nil || *c.targetEntityID != id {
		t.Errorf("observe call = %+v; want create/organization on entity %d", c, id)
	}
	after, ok := c.after.(map[string]any)
	if !ok || after["tax_id"] != "set" || after["legal_name"] != "Acme" || after["uuid"] != u.String() {
		t.Errorf("audit map = %#v; want legal_name Acme, tax_id set, uuid", c.after)
	}
	if len(rec.observeAfterCommitCalls) != 0 {
		t.Error("CreateInTx must leave ObserveAfterCommit to the caller")
	}
}

func TestOrganizationCreateInTx_NoTaxIDAudit(t *testing.T) {
	q := newMockQuerier()
	rec := &recordingObserver{}
	svc := newCorpServiceRec(t, q, rec)
	org, _, _, err := svc.CreateInTx(authedCtx(), &fakeTx{}, CreateOrganizationInput{LegalName: "Acme", LegalForm: "corporation", TaxID: "   "})
	if err != nil {
		t.Fatalf("CreateInTx: %v", err)
	}
	if org.TaxID != nil {
		t.Errorf("tax_id = %q; want nil for a blank tax_id", org.TaxID)
	}
	if after := rec.observeCalls[0].after.(map[string]any); after["tax_id"] != "unchanged" {
		t.Errorf("audit tax_id = %v; want unchanged", after["tax_id"])
	}
}

func TestOrganizationCreateInTx_Validation(t *testing.T) {
	for name, in := range map[string]CreateOrganizationInput{
		"blank legal_name": {LegalName: "  ", LegalForm: "corporation"},
		"missing form":     {LegalName: "Acme"},
		"unknown form":     {LegalName: "Acme", LegalForm: "club"},
	} {
		t.Run(name, func(t *testing.T) {
			q := newMockQuerier()
			rec := &recordingObserver{}
			svc := newCorpServiceRec(t, q, rec)
			seeded := len(q.entitiesByID)
			_, _, _, err := svc.CreateInTx(authedCtx(), &fakeTx{}, in)
			if !errors.Is(err, ErrInvalidInput) {
				t.Errorf("err = %v; want ErrInvalidInput", err)
			}
			if len(q.entitiesByID) != seeded || len(rec.observeCalls) != 0 {
				t.Error("rows written or observer called for invalid input")
			}
		})
	}
}

func TestOrganizationCreateInTx_ExplicitOwnerOptions(t *testing.T) {
	q := newMockQuerier()
	svc := newCorpServiceRec(t, q, &recordingObserver{})
	in := CreateOrganizationInput{LegalName: "Acme", LegalForm: "corporation"}

	_, u, _, err := svc.CreateInTx(context.Background(), &fakeTx{}, in, WithoutOwner(), WithCreatedBy(654))
	if err != nil {
		t.Fatalf("WithoutOwner: %v", err)
	}
	if row := q.entities[u]; row.OwnerID.Valid || row.CreatedByProfileID.Int64 != 654 {
		t.Errorf("entity = %+v; want NULL owner, created_by 654", row)
	}

	_, u, _, err = svc.CreateInTx(authedCtx(), &fakeTx{}, in, WithOwner(321))
	if err != nil {
		t.Fatalf("WithOwner: %v", err)
	}
	if row := q.entities[u]; row.OwnerID != (pgtype.Int8{Int64: 321, Valid: true}) {
		t.Errorf("owner = %+v; want 321", row.OwnerID)
	}
}

func TestOrganizationCreateInTx_ObserverErrorPropagates(t *testing.T) {
	q := newMockQuerier()
	boom := errors.New("observer boom")
	rec := &recordingObserver{observeErr: boom}
	svc := newCorpServiceRec(t, q, rec)
	_, _, _, err := svc.CreateInTx(authedCtx(), &fakeTx{}, CreateOrganizationInput{LegalName: "Acme", LegalForm: "corporation"})
	if !errors.Is(err, boom) {
		t.Errorf("err = %v; want the observer error (the caller rolls back)", err)
	}
}
