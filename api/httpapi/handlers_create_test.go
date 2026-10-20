package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/moduleforge/core-api/apiresp"
	"github.com/moduleforge/core-api/service"
	coredb "github.com/moduleforge/core-model/db"
)

// adminReq returns a request with actor entity ID 1 set in context.
func adminReq(method, url string, body *bytes.Buffer) *http.Request {
	var req *http.Request
	if body != nil {
		req = httptest.NewRequest(method, url, body)
	} else {
		req = httptest.NewRequest(method, url, nil)
	}
	return withActor(req, 1)
}

// --- POST /entities/natural-persons ---

func TestCreateNaturalPerson_201(t *testing.T) {
	entityUUID := uuid.New()
	npResult := coredb.CreateNaturalPersonRow{
		GivenName:  pgtype.Text{String: "Alice", Valid: true},
		FamilyName: pgtype.Text{String: "Smith", Valid: true},
	}
	npSvc := &fakeNaturalPersonService{createNP: npResult, createUUID: entityUUID}
	d := buildTestDeps(nil, npSvc, nil, nil)
	router := NewRouter(d)

	body, _ := json.Marshal(createNaturalPersonRequest{GivenName: "Alice", FamilyName: "Smith"})
	req := adminReq(http.MethodPost, "/entities/natural-persons", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("status: got %d, want %d — body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var resp map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp["uuid"] != entityUUID.String() {
		t.Errorf("uuid: got %v, want %v", resp["uuid"], entityUUID.String())
	}
	if resp["given_name"] != "Alice" {
		t.Errorf("given_name: got %v", resp["given_name"])
	}
}

func TestCreateNaturalPerson_400_BadJSON(t *testing.T) {
	d := buildTestDeps(nil, &fakeNaturalPersonService{}, nil, nil)
	router := NewRouter(d)

	req := adminReq(http.MethodPost, "/entities/natural-persons", bytes.NewBufferString("{bad"))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestCreateNaturalPerson_422_ServiceError(t *testing.T) {
	npSvc := &fakeNaturalPersonService{err: service.ErrInvalidInput}
	d := buildTestDeps(nil, npSvc, nil, nil)
	router := NewRouter(d)

	body, _ := json.Marshal(createNaturalPersonRequest{GivenName: "", FamilyName: ""})
	req := adminReq(http.MethodPost, "/entities/natural-persons", bytes.NewBuffer(body))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

// --- POST /entities/organizations ---

func TestCreateOrganization_201(t *testing.T) {
	entityUUID := uuid.New()
	corpResult := coredb.Organization{LegalName: "Acme Corp", LegalForm: "llc"}
	corpSvc := &fakeOrganizationService{createCorp: corpResult, createUUID: entityUUID}
	d := buildTestDeps(nil, nil, corpSvc, nil)
	router := NewRouter(d)

	body, _ := json.Marshal(createOrganizationRequest{LegalName: "Acme Corp", LegalForm: "llc"})
	req := adminReq(http.MethodPost, "/entities/organizations", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("status: got %d, want %d — body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var resp map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp["legal_name"] != "Acme Corp" {
		t.Errorf("legal_name: got %v", resp["legal_name"])
	}
	if resp["legal_form"] != "llc" {
		t.Errorf("legal_form: got %v, want llc", resp["legal_form"])
	}
}

func TestCreateOrganization_400_LegalForm(t *testing.T) {
	for _, form := range []string{"", "   ", "inc", "LLC"} {
		t.Run("form="+form, func(t *testing.T) {
			// A forbidden service must not be reached: the stateless check
			// answers 400 before authorization.
			orgSvc := &fakeOrganizationService{err: service.ErrForbidden}
			router := NewRouter(buildTestDeps(nil, nil, orgSvc, nil))

			body, _ := json.Marshal(createOrganizationRequest{LegalName: "Acme", LegalForm: form})
			req := httptest.NewRequest(http.MethodPost, "/entities/organizations", bytes.NewBuffer(body))
			req = withActor(req, 2)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status: got %d, want %d — body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "organizations.legal_form_invalid") {
				t.Errorf("body missing organizations.legal_form_invalid: %s", rec.Body.String())
			}
		})
	}
}

func TestUpdateOrganization_400_LegalForm(t *testing.T) {
	orgSvc := &fakeOrganizationService{err: service.ErrForbidden}
	router := NewRouter(buildTestDeps(nil, nil, orgSvc, nil))

	req := httptest.NewRequest(http.MethodPut, "/entities/organizations/"+uuid.New().String(), bytes.NewBufferString(`{"legal_form":"inc"}`))
	req = withActor(req, 2)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status: got %d, want %d — body: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "organizations.legal_form_invalid") {
		t.Errorf("body missing organizations.legal_form_invalid: %s", rec.Body.String())
	}
}

func TestCreateOrganization_400_BadJSON(t *testing.T) {
	d := buildTestDeps(nil, nil, &fakeOrganizationService{}, nil)
	router := NewRouter(d)

	req := adminReq(http.MethodPost, "/entities/organizations", bytes.NewBufferString("{bad"))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestCreateOrganization_403_NonAdmin(t *testing.T) {
	corpSvc := &fakeOrganizationService{err: service.ErrForbidden}
	d := buildTestDeps(nil, nil, corpSvc, nil)
	router := NewRouter(d)

	body, _ := json.Marshal(createOrganizationRequest{LegalName: "X", LegalForm: "llc"})
	req := httptest.NewRequest(http.MethodPost, "/entities/organizations", bytes.NewBuffer(body))
	req = withActor(req, 2) // non-admin actor; authz denies via service
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusForbidden)
	}
}

// --- POST /entities/service-accounts ---

func TestCreateServiceAccount_201(t *testing.T) {
	entityUUID := uuid.New()
	saResult := coredb.ServiceAccount{Label: "my-svc"}
	saSvc := &fakeServiceAccountService{createSA: saResult, createUUID: entityUUID}
	d := buildTestDeps(nil, nil, nil, saSvc)
	router := NewRouter(d)

	body, _ := json.Marshal(createServiceAccountRequest{Label: "my-svc"})
	req := adminReq(http.MethodPost, "/entities/service-accounts", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Errorf("status: got %d, want %d — body: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	var resp map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp["label"] != "my-svc" {
		t.Errorf("label: got %v", resp["label"])
	}
}

func TestCreateServiceAccount_ResponseCarriesProfileUUID(t *testing.T) {
	entityUUID, profileUUID := uuid.New(), uuid.New()
	saSvc := &fakeServiceAccountService{
		createSA:          coredb.ServiceAccount{EntityID: 4242, Label: "my-svc"},
		createUUID:        entityUUID,
		createProfileUUID: profileUUID,
	}
	router := NewRouter(buildTestDeps(nil, nil, nil, saSvc))

	req := adminReq(http.MethodPost, "/entities/service-accounts", bytes.NewBufferString(`{"label":"my-svc"}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status: got %d - %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp["uuid"] != entityUUID.String() || resp["profile_uuid"] != profileUUID.String() || resp["label"] != "my-svc" {
		t.Errorf("response = %v; want uuid, label and profile_uuid", resp)
	}
	// No internal ids: exactly these three members.
	if len(resp) != 3 {
		t.Errorf("response members = %v; want only uuid, label, profile_uuid", resp)
	}
	if strings.Contains(rec.Body.String(), "4242") {
		t.Errorf("response leaks an internal id: %s", rec.Body.String())
	}
	if saSvc.gotCreate.AppUUID != nil || saSvc.gotCreate.OwnerUUID != nil {
		t.Errorf("service input = %+v; want nil app and owner when omitted", saSvc.gotCreate)
	}
}

func TestCreateServiceAccount_PassesAppAndOwnerUUIDs(t *testing.T) {
	appUUID, ownerUUID := uuid.New(), uuid.New()
	saSvc := &fakeServiceAccountService{createSA: coredb.ServiceAccount{Label: "x"}, createUUID: uuid.New()}
	router := NewRouter(buildTestDeps(nil, nil, nil, saSvc))

	body := `{"label":"x","app_uuid":"` + appUUID.String() + `","owner_uuid":"` + ownerUUID.String() + `"}`
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, adminReq(http.MethodPost, "/entities/service-accounts", bytes.NewBufferString(body)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status: got %d - %s", rec.Code, rec.Body.String())
	}
	got := saSvc.gotCreate
	if got.AppUUID == nil || *got.AppUUID != appUUID || got.OwnerUUID == nil || *got.OwnerUUID != ownerUUID {
		t.Errorf("service input = %+v; want app %v and owner %v", got, appUUID, ownerUUID)
	}

	// Explicit null is the same as absent.
	saSvc.gotCreate = service.CreateServiceAccountInput{}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, adminReq(http.MethodPost, "/entities/service-accounts", bytes.NewBufferString(`{"label":"x","app_uuid":null,"owner_uuid":null}`)))
	if rec.Code != http.StatusCreated || saSvc.gotCreate.AppUUID != nil || saSvc.gotCreate.OwnerUUID != nil {
		t.Errorf("null uuids: status %d, input %+v; want 201 and nil app and owner", rec.Code, saSvc.gotCreate)
	}
}

func TestCreateServiceAccount_MalformedUUIDsAreStateless400(t *testing.T) {
	for _, c := range []struct{ name, body, field string }{
		{"app_uuid", `{"label":"x","app_uuid":"nope"}`, "app_uuid"},
		{"owner_uuid", `{"label":"x","owner_uuid":"nope"}`, "owner_uuid"},
		{"empty owner_uuid", `{"label":"x","owner_uuid":""}`, "owner_uuid"},
		{"wrong type", `{"label":"x","app_uuid":5}`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			// The service would answer 403; the stateless 400 must win.
			saSvc := &fakeServiceAccountService{err: service.ErrForbidden}
			router := NewRouter(buildTestDeps(nil, nil, nil, saSvc))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, adminReq(http.MethodPost, "/entities/service-accounts", bytes.NewBufferString(c.body)))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status: got %d, want 400 - %s", rec.Code, rec.Body.String())
			}
			if c.field != "" && !strings.Contains(rec.Body.String(), c.field) {
				t.Errorf("body does not name %q: %s", c.field, rec.Body.String())
			}
			if saSvc.calls != 0 {
				t.Errorf("service called %d time(s) for a malformed body", saSvc.calls)
			}
		})
	}
}

func TestCreateServiceAccount_ServiceErrorsMap(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		want int
	}{
		{"forbidden", service.ErrForbidden, http.StatusForbidden},
		{"invalid input (no owner)", service.ErrInvalidInput, http.StatusBadRequest},
		{"unprocessable (unknown app)", apiresp.Unprocessable(apiresp.FieldError{Field: "app_uuid", Code: "service_accounts.app_not_found"}), http.StatusUnprocessableEntity},
	} {
		t.Run(c.name, func(t *testing.T) {
			saSvc := &fakeServiceAccountService{err: c.err}
			router := NewRouter(buildTestDeps(nil, nil, nil, saSvc))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, adminReq(http.MethodPost, "/entities/service-accounts", bytes.NewBufferString(`{"label":"x"}`)))
			if rec.Code != c.want {
				t.Errorf("status: got %d, want %d - %s", rec.Code, c.want, rec.Body.String())
			}
		})
	}
}

func TestCreateServiceAccount_400_BadJSON(t *testing.T) {
	d := buildTestDeps(nil, nil, nil, &fakeServiceAccountService{})
	router := NewRouter(d)

	req := adminReq(http.MethodPost, "/entities/service-accounts", bytes.NewBufferString("{bad"))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestCreateServiceAccount_403_NonAdmin(t *testing.T) {
	saSvc := &fakeServiceAccountService{err: service.ErrForbidden}
	d := buildTestDeps(nil, nil, nil, saSvc)
	router := NewRouter(d)

	body, _ := json.Marshal(createServiceAccountRequest{Label: "x"})
	req := httptest.NewRequest(http.MethodPost, "/entities/service-accounts", bytes.NewBuffer(body))
	req = withActor(req, 2) // non-admin; authz denies via service
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusForbidden)
	}
}

// --- PUT /entities/service-accounts/{uuid} ---

func TestUpdateServiceAccount_401(t *testing.T) {
	d := buildTestDeps(nil, nil, nil, &fakeServiceAccountService{})
	router := NewRouter(d)

	body, _ := json.Marshal(map[string]string{"label": "x"})
	req := httptest.NewRequest(http.MethodPut, "/entities/service-accounts/"+uuid.New().String(), bytes.NewBuffer(body))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestUpdateServiceAccount_400_BadJSON(t *testing.T) {
	d := buildTestDeps(nil, nil, nil, &fakeServiceAccountService{})
	router := NewRouter(d)

	req := adminReq(http.MethodPut, "/entities/service-accounts/"+uuid.New().String(), bytes.NewBufferString("{bad"))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusBadRequest)
	}
}
