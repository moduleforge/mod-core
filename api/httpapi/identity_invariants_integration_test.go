//go:build integration

package httpapi_test

// identity_invariants_integration_test.go is the HTTP half of the service-layer
// invariant tests (the service half is api/service/identity_invariants_integration_test.go).
// It drives the real router, real services and the real Postgres schema
// (TestMain in field_crypto_keys_integration_test.go) and asserts on response
// bodies:
//
//	5  TestIdentityInvariantsHTTP_OwnerDomainViolationIsFixedInvalidInput  (MF003)
//	   TestIdentityInvariantsHTTP_ProfileInvariantViolationIsFixedInvalidInput  (MF004)
//	6  TestIdentityInvariantsHTTP_Organization_ValidationCodes
//	   TestIdentityInvariantsHTTP_Organization_TaxIDEncryptedAtRestLabeledTIN
//	3  TestIdentityInvariantsHTTP_ServiceAccount_RequiresUserCreator
//
// Run recipe is in the header of field_crypto_keys_integration_test.go.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/moduleforge/core-api/apiresp"
	"github.com/moduleforge/core-api/entity"
	"github.com/moduleforge/core-api/fieldcrypto"
	"github.com/moduleforge/core-api/httpapi"
	"github.com/moduleforge/core-api/internal/authztest"
	"github.com/moduleforge/core-api/observer"
	"github.com/moduleforge/core-api/opctx"
	"github.com/moduleforge/core-api/service"
	"github.com/moduleforge/core-api/types"
	coredb "github.com/moduleforge/core-model/db"
)

func idinvHRouter(t *testing.T) http.Handler {
	t.Helper()
	typeResolver, err := types.New(context.Background(), coreQ)
	if err != nil {
		t.Fatalf("types.New: %v", err)
	}
	cipher, err := fieldcrypto.NewFromKey(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	svcs := service.New(coreQ, pool, wildcardAuthorizer{}, observer.NewObserverGroup(), cipher, entity.NewResolver(), typeResolver)
	return httpapi.NewRouter(httpapi.NewDeps(svcs, slog.New(slog.NewTextHandler(io.Discard, nil))))
}

// idinvHUser seeds a user and returns its personal profile id.
func idinvHUser(t *testing.T) int64 {
	t.Helper()
	id, err := authztest.SeedUserProfile(context.Background(), pool)
	if err != nil {
		t.Fatalf("seed user: %v", err)
	}
	return id
}

func idinvHDo(h http.Handler, method, path, body string, profile int64) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(opctx.WithAuthContext(req.Context(), opctx.AuthContext{PrincipalID: profile, ProfileID: profile}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func idinvHEnvelope(t *testing.T, rec *httptest.ResponseRecorder) apiresp.Envelope {
	t.Helper()
	var env apiresp.Envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), err)
	}
	return env
}

func idinvHCount(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// idinvHLeakTokens are fragments of SQL text, constraint and trigger names,
// SQLSTATE codes and database wording that must never appear in a body.
var idinvHLeakTokens = []string{
	"MF003", "MF004", "SQLSTATE", "sqlstate", "pgconn", "ERROR:",
	"SELECT ", "INSERT ", "UPDATE ", "violates", "constraint",
	"entities_", "profiles_", "principals_", "_fkey", "_check", "trigger",
	"profile_ownership_subject", "owner domain", "owner_id", "owner_domain",
	"outside the owner", "ownership subject",
}

func idinvHAssertNoLeak(t *testing.T, label, body string) {
	t.Helper()
	for _, tok := range idinvHLeakTokens {
		if strings.Contains(body, tok) {
			t.Errorf("%s leaks %q: %s", label, tok, body)
		}
	}
}

func idinvHCodes(env apiresp.Envelope) []string {
	codes := make([]string, 0, len(env.Error.Details))
	for _, d := range env.Error.Details {
		codes = append(codes, d.Code)
	}
	return codes
}

func TestIdentityInvariantsHTTP_OwnerDomainViolationIsFixedInvalidInput(t *testing.T) {
	h := idinvHRouter(t)
	actor := idinvHUser(t)

	// An app is outside the owner domain (user or legal_entity).
	appType, err := coreQ.GetTypeBySlug(context.Background(), "app")
	if err != nil {
		t.Fatal(err)
	}
	appEnt, err := coreQ.CreateEntity(context.Background(), coredb.CreateEntityParams{FundamentalTypeID: appType.ID})
	if err != nil {
		t.Fatal(err)
	}

	label := "idinv-http-bad-owner-" + uuid.NewString()
	before := idinvHCount(t, `SELECT count(*) FROM entities`)
	rec := idinvHDo(h, http.MethodPost, "/entities/service-accounts",
		`{"label":"`+label+`","owner_uuid":"`+appEnt.Uuid.String()+`"}`, actor)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d (%s); want 400", rec.Code, rec.Body.String())
	}
	env := idinvHEnvelope(t, rec)
	if env.Error.Code != "invalid_input" || env.Error.Message != "one or more fields are invalid" {
		t.Errorf("error = %+v; want the fixed invalid_input envelope", env.Error)
	}
	idinvHAssertNoLeak(t, "response body", rec.Body.String())
	if after := idinvHCount(t, `SELECT count(*) FROM entities`); after != before {
		t.Errorf("entities %d -> %d after a rejected create", before, after)
	}
	if n := idinvHCount(t, `SELECT count(*) FROM service_accounts WHERE label = $1`, label); n != 0 {
		t.Errorf("%d service account row(s) for the rejected create", n)
	}
}

func TestIdentityInvariantsHTTP_ProfileInvariantViolationIsFixedInvalidInput(t *testing.T) {
	h := idinvHRouter(t)

	// The acting "profile" id names a user entity, not a profile: the database
	// raises the profile invariant (MF004) when resolving its ownership subject.
	profile := idinvHUser(t)
	p, err := coreQ.GetProfileByEntityID(context.Background(), profile)
	if err != nil {
		t.Fatal(err)
	}
	notProfile := p.HolderID

	given := "Idinv" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	before := idinvHCount(t, `SELECT count(*) FROM natural_persons`)
	rec := idinvHDo(h, http.MethodPost, "/entities/natural-persons", `{"given_name":"`+given+`","family_name":"Test"}`, notProfile)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d (%s); want 400", rec.Code, rec.Body.String())
	}
	env := idinvHEnvelope(t, rec)
	if env.Error.Code != "invalid_input" || env.Error.Message != "one or more fields are invalid" {
		t.Errorf("error = %+v; want the fixed invalid_input envelope", env.Error)
	}
	idinvHAssertNoLeak(t, "response body", rec.Body.String())
	if after := idinvHCount(t, `SELECT count(*) FROM natural_persons`); after != before {
		t.Errorf("natural_persons %d -> %d after a rejected create", before, after)
	}
}

func TestIdentityInvariantsHTTP_ServiceAccount_RequiresUserCreator(t *testing.T) {
	h := idinvHRouter(t)
	user := idinvHUser(t)

	rec := idinvHDo(h, http.MethodPost, "/entities/service-accounts", `{"label":"idinv-http-first-`+uuid.NewString()+`"}`, user)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: status = %d (%s); want 201", rec.Code, rec.Body.String())
	}
	var created struct {
		ProfileUUID string `json:"profile_uuid"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	profileUUID, err := uuid.Parse(created.ProfileUUID)
	if err != nil {
		t.Fatal(err)
	}
	pe, err := coreQ.GetEntityByUUID(context.Background(), profileUUID)
	if err != nil {
		t.Fatal(err)
	}

	// Acting through the account's own personal profile (held by a service
	// account) is forbidden and writes nothing.
	label := "idinv-http-second-" + uuid.NewString()
	before := idinvHCount(t, `SELECT count(*) FROM entities`)
	rec = idinvHDo(h, http.MethodPost, "/entities/service-accounts", `{"label":"`+label+`"}`, pe.ID)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("service-account creator: status = %d (%s); want 403", rec.Code, rec.Body.String())
	}
	if after := idinvHCount(t, `SELECT count(*) FROM entities`); after != before {
		t.Errorf("entities %d -> %d after a forbidden create", before, after)
	}
}

func TestIdentityInvariantsHTTP_Organization_ValidationCodes(t *testing.T) {
	h := idinvHRouter(t)
	actor := idinvHUser(t)

	create := func(body string) *httptest.ResponseRecorder {
		return idinvHDo(h, http.MethodPost, "/entities/organizations", body, actor)
	}
	wantCode := func(label string, rec *httptest.ResponseRecorder, code string) {
		t.Helper()
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d (%s); want 400", label, rec.Code, rec.Body.String())
			return
		}
		if got := idinvHCodes(idinvHEnvelope(t, rec)); len(got) != 1 || got[0] != code {
			t.Errorf("%s: field codes = %v; want [%s]", label, got, code)
		}
	}

	before := idinvHCount(t, `SELECT count(*) FROM organizations`)
	wantCode("create blank legal_name", create(`{"legal_name":"  ","legal_form":"corporation"}`), "organizations.legal_name_required")
	wantCode("create missing legal_form", create(`{"legal_name":"Acme"}`), "organizations.legal_form_invalid")
	wantCode("create unknown legal_form", create(`{"legal_name":"Acme","legal_form":"cooperative"}`), "organizations.legal_form_invalid")
	if after := idinvHCount(t, `SELECT count(*) FROM organizations`); after != before {
		t.Errorf("organizations %d -> %d after rejected creates", before, after)
	}

	rec := create(`{"legal_name":"Acme","legal_form":"llc"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("valid create: status = %d (%s)", rec.Code, rec.Body.String())
	}
	var out struct {
		UUID string `json:"uuid"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	path := "/entities/organizations/" + out.UUID
	wantCode("update blank legal_name", idinvHDo(h, http.MethodPut, path, `{"legal_name":" "}`, actor), "organizations.legal_name_required")
	wantCode("update invalid legal_form", idinvHDo(h, http.MethodPut, path, `{"legal_form":"cooperative"}`, actor), "organizations.legal_form_invalid")
	if rec := idinvHDo(h, http.MethodPut, path, `{"legal_name":"Renamed","legal_form":"trust"}`, actor); rec.Code != http.StatusOK {
		t.Errorf("valid update: status = %d (%s); want 200", rec.Code, rec.Body.String())
	}
}

func TestIdentityInvariantsHTTP_Organization_TaxIDEncryptedAtRestLabeledTIN(t *testing.T) {
	h := idinvHRouter(t)
	actor := idinvHUser(t)

	const plain = "12-3456789"
	rec := idinvHDo(h, http.MethodPost, "/entities/organizations", `{"legal_name":"Taxed","legal_form":"corporation","tax_id":"`+plain+`"}`, actor)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: status = %d (%s)", rec.Code, rec.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created["tax_id"] != plain || created["tax_id_type"] != "TIN" {
		t.Errorf("create response tax_id = %v type %v; want %q TIN", created["tax_id"], created["tax_id_type"], plain)
	}
	orgUUID := created["uuid"].(string)

	rawTaxID := func() []byte {
		t.Helper()
		u, _ := uuid.Parse(orgUUID)
		e, err := coreQ.GetEntityByUUID(context.Background(), u)
		if err != nil {
			t.Fatal(err)
		}
		org, err := coreQ.GetOrganizationByEntityID(context.Background(), e.ID)
		if err != nil {
			t.Fatal(err)
		}
		return org.TaxID
	}
	assertEncrypted := func(label, secret string) {
		t.Helper()
		raw := rawTaxID()
		if len(raw) == 0 || bytes.Contains(raw, []byte(secret)) || bytes.Contains(raw, []byte(strings.ReplaceAll(secret, "-", ""))) {
			t.Errorf("%s: stored tax_id is empty or contains the plaintext", label)
		}
	}
	assertEncrypted("after create", plain)

	get := func() map[string]any {
		t.Helper()
		rec := idinvHDo(h, http.MethodGet, "/entities/organizations/"+orgUUID, "", actor)
		if rec.Code != http.StatusOK {
			t.Fatalf("get: status = %d (%s)", rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := get(); got["tax_id"] != plain || got["tax_id_type"] != "TIN" {
		t.Errorf("GET tax_id = %v type %v; want %q TIN", got["tax_id"], got["tax_id_type"], plain)
	}

	const next = "98-7654321"
	rec = idinvHDo(h, http.MethodPut, "/entities/organizations/"+orgUUID, `{"tax_id":"`+next+`"}`, actor)
	if rec.Code != http.StatusOK {
		t.Fatalf("update: status = %d (%s)", rec.Code, rec.Body.String())
	}
	assertEncrypted("after update", next)
	if got := get(); got["tax_id"] != next || got["tax_id_type"] != "TIN" {
		t.Errorf("GET after update tax_id = %v type %v; want %q TIN", got["tax_id"], got["tax_id_type"], next)
	}
}
