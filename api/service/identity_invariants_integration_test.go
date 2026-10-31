//go:build integration

package service_test

// identity_invariants_integration_test.go proves, against the real Postgres
// schema (TestMain in rotating_cipher_integration_test.go), the service-layer
// half of the identity model's invariant split (docs/architecture/identity-model.md,
// "Invariants: database versus service layer"): what the database cannot decide
// is decided by api/service, and what it can decide surfaces through the service
// as a caller-safe error.
//
// Requirement-to-test map (the numbers are the task's numbered requirements):
//
//	1  TestIdentityInvariants_OwnershipSubjectDefaulting
//	2  TestIdentityInvariants_ExplicitOwnerRequiresPriorTypeAuthorization
//	   TestIdentityInvariants_ExplicitOwnerWithoutTypeGrantDenied
//	3  TestIdentityInvariants_ServiceAccount_CreatorMustBeHeldByUser
//	   TestIdentityInvariants_ServiceAccount_NullOwnerRejected
//	   TestIdentityInvariants_ServiceAccount_CreateIsAtomic
//	   TestIdentityInvariants_ServiceAccount_CreateInTxSubtypeSlugs
//	4  TestIdentityInvariants_NaturalPersonOwnedByCreatorSubjectNeverSelf
//	5  TestIdentityInvariants_ErrorMapping_OwnerDomain
//	   TestIdentityInvariants_ErrorMapping_ProfileInvariant
//	6  TestIdentityInvariants_Organization_CreateValidation
//	   TestIdentityInvariants_Organization_UpdateValidation
//	   TestIdentityInvariants_Organization_TaxIDEncryptedAtRestLabeledTIN
//
// The HTTP half (response bodies) is in api/httpapi/identity_invariants_integration_test.go.
//
// Run recipe is in the header of rotating_cipher_integration_test.go.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/moduleforge/core-api/apiresp"
	"github.com/moduleforge/core-api/authz"
	"github.com/moduleforge/core-api/entity"
	"github.com/moduleforge/core-api/internal/authztest"
	"github.com/moduleforge/core-api/observer"
	"github.com/moduleforge/core-api/opctx"
	"github.com/moduleforge/core-api/service"
	"github.com/moduleforge/core-api/types"
	coredb "github.com/moduleforge/core-model/db"
)

// ---------------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------------

// idinvAllowAll authorizes everything, including the type-level and
// owner-scoped checks.
type idinvAllowAll struct{}

func (idinvAllowAll) Authorize(context.Context, string, *int64) error { return nil }

// idinvOwnerScoped is an Authorizer that implements the owner-scoped
// capability: AuthorizeTypeIn allows only the owners in allow. It records each
// owner-scoped call together with how many entities existed when the check
// ran, so a test can prove the check happened before any write.
type idinvOwnerScoped struct {
	allow map[int64]bool
	calls []idinvOwnerCall
}

type idinvOwnerCall struct {
	op             string
	typeID, owner  int64
	entitiesAtCall int
}

func (a *idinvOwnerScoped) Authorize(context.Context, string, *int64) error { return nil }

func (a *idinvOwnerScoped) AuthorizeTypeIn(ctx context.Context, op string, typeID, ownerID int64) error {
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM entities`).Scan(&n); err != nil {
		return err
	}
	a.calls = append(a.calls, idinvOwnerCall{op: op, typeID: typeID, owner: ownerID, entitiesAtCall: n})
	if !a.allow[ownerID] {
		return apiresp.ErrForbidden
	}
	return nil
}

var (
	_ authz.Authorizer                = (*idinvOwnerScoped)(nil)
	_ authz.OwnerScopedTypeAuthorizer = (*idinvOwnerScoped)(nil)
)

// idinvFailingObserver fails every in-tx observation.
type idinvFailingObserver struct{}

func (idinvFailingObserver) Observe(context.Context, pgx.Tx, string, string, *int64, any, any) error {
	return errors.New("injected observer failure")
}

func (idinvFailingObserver) ObserveAfterCommit(context.Context, string, string, *int64, any) {}

func idinvServices(t *testing.T, az authz.Authorizer, obs *observer.ObserverGroup) *service.Services {
	t.Helper()
	ctx := context.Background()
	typeResolver, err := types.New(ctx, coreQ)
	if err != nil {
		t.Fatalf("types.New: %v", err)
	}
	cipher := bootstrapCipher(t, ctx)
	return service.New(coreQ, pool, az, obs, cipher, entity.NewResolver(), typeResolver)
}

func idinvTypeID(t *testing.T, slug string) int64 {
	t.Helper()
	ty, err := coreQ.GetTypeBySlug(context.Background(), slug)
	if err != nil {
		t.Fatalf("type %q: %v", slug, err)
	}
	return ty.ID
}

// idinvActor is an acting profile and the entity that holds it.
type idinvActor struct {
	profileID, holderID int64
}

func (a idinvActor) ctx() context.Context {
	return opctx.WithAuthContext(context.Background(), opctx.AuthContext{PrincipalID: a.holderID, ProfileID: a.profileID})
}

func idinvActorOfProfile(t *testing.T, profileID int64) idinvActor {
	t.Helper()
	p, err := coreQ.GetProfileByEntityID(context.Background(), profileID)
	if err != nil {
		t.Fatalf("profile %d: %v", profileID, err)
	}
	return idinvActor{profileID: profileID, holderID: p.HolderID}
}

// idinvUser seeds a user and its personal profile.
func idinvUser(t *testing.T) idinvActor {
	t.Helper()
	pid, err := authztest.SeedUserProfile(context.Background(), pool)
	if err != nil {
		t.Fatalf("seed user: %v", err)
	}
	return idinvActorOfProfile(t, pid)
}

// idinvOrg seeds an organization (entity, legal_entity, organization) with a
// NULL owner and returns its entity id and public uuid.
func idinvOrg(t *testing.T) coredb.Entity {
	t.Helper()
	ctx := context.Background()
	e, err := coreQ.CreateEntity(ctx, coredb.CreateEntityParams{FundamentalTypeID: idinvTypeID(t, "organization")})
	if err != nil {
		t.Fatalf("org entity: %v", err)
	}
	if _, err := coreQ.CreateLegalEntity(ctx, e.ID); err != nil {
		t.Fatalf("org legal_entity: %v", err)
	}
	if _, err := coreQ.CreateOrganization(ctx, coredb.CreateOrganizationParams{EntityID: e.ID, LegalName: "Idinv Org", LegalForm: "corporation"}); err != nil {
		t.Fatalf("org row: %v", err)
	}
	return e
}

// idinvPartyProfile seeds an active party profile of holder within party and
// returns the actor acting through it.
func idinvPartyProfile(t *testing.T, holder idinvActor, partyID int64) idinvActor {
	t.Helper()
	ctx := context.Background()
	pe, err := coreQ.CreateEntity(ctx, coredb.CreateEntityParams{
		FundamentalTypeID: idinvTypeID(t, "profile"),
		OwnerID:           pgtype.Int8{Int64: partyID, Valid: true},
	})
	if err != nil {
		t.Fatalf("party profile entity: %v", err)
	}
	now := time.Now()
	if _, err := coreQ.CreateProfile(ctx, coredb.CreateProfileParams{
		EntityID: pe.ID, HolderID: holder.holderID,
		PartyID: pgtype.Int8{Int64: partyID, Valid: true},
		Status:  "active", Source: "manual", StartedAt: &now,
	}); err != nil {
		t.Fatalf("party profile row: %v", err)
	}
	return idinvActor{profileID: pe.ID, holderID: holder.holderID}
}

// idinvServiceAccountActor creates a service account through the real service
// (as creator) and returns the actor acting through the account's personal
// profile.
func idinvServiceAccountActor(t *testing.T, svcs *service.Services, creator idinvActor) idinvActor {
	t.Helper()
	res, err := svcs.ServiceAccount.Create(creator.ctx(), svcs.Querier(), service.CreateServiceAccountInput{Label: uniqueMarker("idinv-sa-actor")})
	if err != nil {
		t.Fatalf("create service account: %v", err)
	}
	pe, err := coreQ.GetEntityByUUID(context.Background(), res.ProfileUUID)
	if err != nil {
		t.Fatalf("service account profile entity: %v", err)
	}
	return idinvActor{profileID: pe.ID, holderID: res.EntityID}
}

// idinvAnonymousCtx acts as the seeded anonymous system actor.
func idinvAnonymousCtx(t *testing.T) (context.Context, int64) {
	t.Helper()
	pid, err := service.SystemActorProfileID(context.Background(), coreQ, "anonymous")
	if err != nil {
		t.Fatalf("anonymous system actor: %v", err)
	}
	return opctx.WithSystemActor(context.Background(), 0, pid), pid
}

func idinvEntityRow(t *testing.T, id int64) coredb.GetEntityByIDRow {
	t.Helper()
	row, err := coreQ.GetEntityByID(context.Background(), id)
	if err != nil {
		t.Fatalf("entity %d: %v", id, err)
	}
	return row
}

func idinvCount(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}

// idinvRowCounts snapshots the row counts of every table a service-account
// creation writes.
func idinvRowCounts(t *testing.T) [4]int {
	t.Helper()
	return [4]int{
		idinvCount(t, `SELECT count(*) FROM entities`),
		idinvCount(t, `SELECT count(*) FROM principals`),
		idinvCount(t, `SELECT count(*) FROM service_accounts`),
		idinvCount(t, `SELECT count(*) FROM profiles`),
	}
}

func idinvWantOwner(t *testing.T, label string, id int64, wantOwner *int64, wantCreatedBy int64) {
	t.Helper()
	row := idinvEntityRow(t, id)
	switch {
	case wantOwner == nil && row.OwnerID.Valid:
		t.Errorf("%s: owner = %d; want NULL", label, row.OwnerID.Int64)
	case wantOwner != nil && (!row.OwnerID.Valid || row.OwnerID.Int64 != *wantOwner):
		t.Errorf("%s: owner = %+v; want %d", label, row.OwnerID, *wantOwner)
	}
	if !row.CreatedByProfileID.Valid || row.CreatedByProfileID.Int64 != wantCreatedBy {
		t.Errorf("%s: created_by_profile_id = %+v; want the acting profile %d", label, row.CreatedByProfileID, wantCreatedBy)
	}
}

// idinvFieldCodes renders err through apiresp.WriteError, as an HTTP handler
// would, and returns the status and the field-error codes of the envelope.
func idinvFieldCodes(t *testing.T, err error) (int, []string) {
	t.Helper()
	rec := httptest.NewRecorder()
	apiresp.WriteError(rec, httptest.NewRequest(http.MethodGet, "/", nil), err)
	var env apiresp.Envelope
	if jerr := json.Unmarshal(rec.Body.Bytes(), &env); jerr != nil {
		t.Fatalf("decode error envelope %q: %v", rec.Body.String(), jerr)
	}
	codes := make([]string, 0, len(env.Error.Details))
	for _, d := range env.Error.Details {
		codes = append(codes, d.Code)
	}
	return rec.Code, codes
}

// idinvLeakTokens are fragments that must never reach a caller: SQL text,
// constraint and trigger names, SQLSTATE codes and the database's own message
// wording.
var idinvLeakTokens = []string{
	"MF003", "MF004", "SQLSTATE", "sqlstate", "pgconn", "ERROR:",
	"SELECT ", "INSERT ", "UPDATE ", "violates", "constraint",
	"entities_", "profiles_", "principals_", "_fkey", "_check", "trigger",
	"profile_ownership_subject", "owner domain", "owner_id", "owner_domain",
	"outside the owner", "ownership subject",
}

func idinvAssertNoLeak(t *testing.T, label, text string) {
	t.Helper()
	for _, tok := range idinvLeakTokens {
		if strings.Contains(text, tok) {
			t.Errorf("%s leaks %q: %s", label, tok, text)
		}
	}
}

// ---------------------------------------------------------------------------
// Requirement 1: ownership-subject defaulting through service.CreateEntity
// ---------------------------------------------------------------------------

func TestIdentityInvariants_OwnershipSubjectDefaulting(t *testing.T) {
	svcs := idinvServices(t, idinvAllowAll{}, observer.NewObserverGroup())
	typeID := idinvTypeID(t, "authz_target_group") // a bare concrete type; CreateEntity writes only the entities row
	user := idinvUser(t)
	org := idinvOrg(t)
	party := idinvPartyProfile(t, user, org.ID)
	saActor := idinvServiceAccountActor(t, svcs, user)
	anonCtx, anonProfile := idinvAnonymousCtx(t)

	cases := []struct {
		name      string
		ctx       context.Context
		profileID int64
		wantOwner *int64
	}{
		{"personal profile of a user yields the user", user.ctx(), user.profileID, &user.holderID},
		{"party profile yields the party", party.ctx(), party.profileID, &org.ID},
		{"service account personal profile yields the account's owner", saActor.ctx(), saActor.profileID, &user.holderID},
		{"system actor profile yields NULL", anonCtx, anonProfile, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ent, err := service.CreateEntity(tc.ctx, coreQ, typeID)
			if err != nil {
				t.Fatalf("CreateEntity: %v", err)
			}
			idinvWantOwner(t, tc.name, ent.ID, tc.wantOwner, tc.profileID)

			// ResolveOwnershipSubject agrees with what CreateEntity applied.
			subject, err := service.ResolveOwnershipSubject(tc.ctx, coreQ)
			if err != nil {
				t.Fatalf("ResolveOwnershipSubject: %v", err)
			}
			switch {
			case tc.wantOwner == nil && subject != nil:
				t.Errorf("ResolveOwnershipSubject = %d; want nil", *subject)
			case tc.wantOwner != nil && (subject == nil || *subject != *tc.wantOwner):
				t.Errorf("ResolveOwnershipSubject = %v; want %d", subject, *tc.wantOwner)
			}
		})
	}

	t.Run("no acting profile is forbidden", func(t *testing.T) {
		before := idinvCount(t, `SELECT count(*) FROM entities`)
		if _, err := service.CreateEntity(context.Background(), coreQ, typeID); !errors.Is(err, service.ErrForbidden) {
			t.Errorf("CreateEntity without AuthContext: err = %v; want ErrForbidden", err)
		}
		if after := idinvCount(t, `SELECT count(*) FROM entities`); after != before {
			t.Errorf("entities %d -> %d after a forbidden create", before, after)
		}
	})
}

// ---------------------------------------------------------------------------
// Requirement 2: an explicit owner requires a prior AuthorizeTypeIn
// ---------------------------------------------------------------------------

func TestIdentityInvariants_ExplicitOwnerRequiresPriorTypeAuthorization(t *testing.T) {
	creator := idinvUser(t)
	ownerAllowed := idinvOrg(t)
	ownerDenied := idinvOrg(t)
	az := &idinvOwnerScoped{allow: map[int64]bool{ownerAllowed.ID: true}}
	svcs := idinvServices(t, az, observer.NewObserverGroup())
	saTypeID := idinvTypeID(t, "service_account")

	t.Run("owner without the type grant is denied before any write", func(t *testing.T) {
		before := idinvRowCounts(t)
		label := uniqueMarker("idinv-denied-owner")
		_, err := svcs.ServiceAccount.Create(creator.ctx(), svcs.Querier(), service.CreateServiceAccountInput{Label: label, OwnerUUID: &ownerDenied.Uuid})
		if !errors.Is(err, service.ErrForbidden) {
			t.Fatalf("Create: err = %v; want ErrForbidden", err)
		}
		if after := idinvRowCounts(t); after != before {
			t.Errorf("row counts %v -> %v after a denied create; want unchanged", before, after)
		}
		if n := idinvCount(t, `SELECT count(*) FROM service_accounts WHERE label = $1`, label); n != 0 {
			t.Errorf("%d service account row(s) for the denied create; want none", n)
		}
		last := az.calls[len(az.calls)-1]
		if last.op != "create" || last.typeID != saTypeID || last.owner != ownerDenied.ID {
			t.Errorf("AuthorizeTypeIn call = %+v; want create of type %d in owner %d", last, saTypeID, ownerDenied.ID)
		}
	})

	t.Run("owner with the type grant is authorized first, then written", func(t *testing.T) {
		calls := len(az.calls)
		entitiesBefore := idinvCount(t, `SELECT count(*) FROM entities`)
		res, err := svcs.ServiceAccount.Create(creator.ctx(), svcs.Querier(), service.CreateServiceAccountInput{Label: uniqueMarker("idinv-allowed-owner"), OwnerUUID: &ownerAllowed.Uuid})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if len(az.calls) != calls+1 {
			t.Fatalf("AuthorizeTypeIn invoked %d time(s); want 1", len(az.calls)-calls)
		}
		call := az.calls[calls]
		if call.owner != ownerAllowed.ID || call.typeID != saTypeID {
			t.Errorf("AuthorizeTypeIn call = %+v; want type %d in owner %d", call, saTypeID, ownerAllowed.ID)
		}
		if call.entitiesAtCall != entitiesBefore {
			t.Errorf("entities existing when AuthorizeTypeIn ran = %d; want %d (no write before the check)", call.entitiesAtCall, entitiesBefore)
		}
		idinvWantOwner(t, "service account", res.EntityID, &ownerAllowed.ID, creator.profileID)
	})
}

// typeOnlyAuthorizer exposes only Authorize and AuthorizeType of a TypeAware,
// hiding its owner-scoped capability the way a decorator without it would.
type typeOnlyAuthorizer struct{ ta *authztest.TypeAware }

func (a typeOnlyAuthorizer) Authorize(ctx context.Context, op string, target *int64) error {
	return a.ta.Authorize(ctx, op, target)
}

func (a typeOnlyAuthorizer) AuthorizeType(ctx context.Context, op string, typeID int64) error {
	return a.ta.AuthorizeType(ctx, op, typeID)
}

// With an Authorizer that has no owner-scoped capability, AuthorizeTypeIn
// falls back to the type-level check: a caller without the type grant is
// denied before any write even when the owner is explicit.
func TestIdentityInvariants_ExplicitOwnerWithoutTypeGrantDenied(t *testing.T) {
	ta := authztest.NewTypeAware(pool)
	az := typeOnlyAuthorizer{ta: ta}
	svcs := idinvServices(t, az, observer.NewObserverGroup())
	owner := idinvOrg(t)
	noGrant := idinvUser(t)

	before := idinvRowCounts(t)
	label := uniqueMarker("idinv-no-type-grant")
	callsBefore := ta.TypeCalls()
	_, err := svcs.ServiceAccount.Create(noGrant.ctx(), svcs.Querier(), service.CreateServiceAccountInput{Label: label, OwnerUUID: &owner.Uuid})
	if !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("Create without a type grant: err = %v; want ErrForbidden", err)
	}
	if ta.TypeCalls()-callsBefore != 1 {
		t.Errorf("AuthorizeType invoked %d time(s); want 1", ta.TypeCalls()-callsBefore)
	}
	if after := idinvRowCounts(t); after != before {
		t.Errorf("row counts %v -> %v after a denied create; want unchanged", before, after)
	}

	// The same caller with the exact type grant is admitted.
	granted := idinvUser(t)
	saTypeEntity := typeLevelFx.TypeEntityIDs["service_account"]
	if err := authztest.Grant(context.Background(), pool, granted.profileID, authztest.OpCreate, &saTypeEntity); err != nil {
		t.Fatal(err)
	}
	if _, err := svcs.ServiceAccount.Create(granted.ctx(), svcs.Querier(), service.CreateServiceAccountInput{Label: uniqueMarker("idinv-type-grant"), OwnerUUID: &owner.Uuid}); err != nil {
		t.Errorf("Create with the type grant: %v", err)
	}
}

// ---------------------------------------------------------------------------
// Requirement 3: service accounts
// ---------------------------------------------------------------------------

func TestIdentityInvariants_ServiceAccount_CreatorMustBeHeldByUser(t *testing.T) {
	svcs := idinvServices(t, idinvAllowAll{}, observer.NewObserverGroup())
	user := idinvUser(t)
	org := idinvOrg(t)
	party := idinvPartyProfile(t, user, org.ID)
	saActor := idinvServiceAccountActor(t, svcs, user)
	anonCtx, _ := idinvAnonymousCtx(t)

	for name, ctx := range map[string]context.Context{
		"service account profile": saActor.ctx(),
		"system actor profile":    anonCtx,
		"no acting profile":       context.Background(),
	} {
		t.Run(name, func(t *testing.T) {
			before := idinvRowCounts(t)
			label := uniqueMarker("idinv-not-user")
			_, err := svcs.ServiceAccount.Create(ctx, svcs.Querier(), service.CreateServiceAccountInput{Label: label})
			if !errors.Is(err, service.ErrForbidden) {
				t.Errorf("Create: err = %v; want ErrForbidden", err)
			}
			if after := idinvRowCounts(t); after != before {
				t.Errorf("row counts %v -> %v after a forbidden create", before, after)
			}
		})
	}

	// A party profile is held by a user, so it may create; the account is
	// owned by the party.
	t.Run("party profile held by a user is allowed", func(t *testing.T) {
		res, err := svcs.ServiceAccount.Create(party.ctx(), svcs.Querier(), service.CreateServiceAccountInput{Label: uniqueMarker("idinv-party-sa")})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		idinvWantOwner(t, "service account", res.EntityID, &org.ID, party.profileID)
	})
}

// nullSubjectQuerier reports a NULL ownership subject for every profile, the
// state the database never produces for a user-held profile; it lets the
// service's own NULL-owner guard run against an otherwise real database.
type idinvNullSubjectQuerier struct{ coredb.Querier }

func (idinvNullSubjectQuerier) GetProfileOwnershipSubject(context.Context, int64) (pgtype.Int8, error) {
	return pgtype.Int8{}, nil
}

func TestIdentityInvariants_ServiceAccount_NullOwnerRejected(t *testing.T) {
	svcs := idinvServices(t, idinvAllowAll{}, observer.NewObserverGroup())
	user := idinvUser(t)

	before := idinvRowCounts(t)
	label := uniqueMarker("idinv-null-owner")
	_, err := svcs.ServiceAccount.Create(user.ctx(), idinvNullSubjectQuerier{svcs.Querier()}, service.CreateServiceAccountInput{Label: label})
	if !errors.Is(err, service.ErrInvalidInput) {
		t.Fatalf("Create with a NULL resolved owner: err = %v; want ErrInvalidInput", err)
	}
	if after := idinvRowCounts(t); after != before {
		t.Errorf("row counts %v -> %v after a rejected create", before, after)
	}
}

func TestIdentityInvariants_ServiceAccount_CreateIsAtomic(t *testing.T) {
	user := idinvUser(t)

	// Success: all four rows exist together.
	t.Run("success writes entity principal account and profile together", func(t *testing.T) {
		svcs := idinvServices(t, idinvAllowAll{}, observer.NewObserverGroup())
		before := idinvRowCounts(t)
		res, err := svcs.ServiceAccount.Create(user.ctx(), svcs.Querier(), service.CreateServiceAccountInput{Label: uniqueMarker("idinv-atomic-ok")})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		after := idinvRowCounts(t)
		// entities: the account and its profile entity.
		want := [4]int{before[0] + 2, before[1] + 1, before[2] + 1, before[3] + 1}
		if after != want {
			t.Errorf("row counts %v -> %v; want %v", before, after, want)
		}
		if n := idinvCount(t, `SELECT count(*) FROM profiles WHERE holder_id = $1 AND party_id IS NULL AND status = 'active'`, res.EntityID); n != 1 {
			t.Errorf("active personal profiles held by the account = %d; want 1", n)
		}
	})

	// Failure injected by an in-tx observer, after the entity, principal,
	// service-account row and profile have all been written.
	t.Run("observer failure after the writes leaves no rows", func(t *testing.T) {
		svcs := idinvServices(t, idinvAllowAll{}, observer.NewObserverGroup(idinvFailingObserver{}))
		before := idinvRowCounts(t)
		label := uniqueMarker("idinv-atomic-observer")
		if _, err := svcs.ServiceAccount.Create(user.ctx(), svcs.Querier(), service.CreateServiceAccountInput{Label: label}); err == nil || !strings.Contains(err.Error(), "injected observer failure") {
			t.Fatalf("Create: err = %v; want the injected observer failure", err)
		}
		if after := idinvRowCounts(t); after != before {
			t.Errorf("row counts %v -> %v after a failed create; want unchanged", before, after)
		}
		if n := idinvCount(t, `SELECT count(*) FROM service_accounts WHERE label = $1`, label); n != 0 {
			t.Errorf("%d service account row(s) survived the failure", n)
		}
	})

	// Failure injected by the database itself between the entity insert and
	// the profile insert: a trigger that rejects this label's service_accounts
	// row. The entity and principal were already inserted when it fires.
	t.Run("database failure after the entity insert leaves no rows", func(t *testing.T) {
		ctx := context.Background()
		const label = "idinv-inject-after-entity"
		if _, err := pool.Exec(ctx, `
CREATE OR REPLACE FUNCTION idinv_inject_failure() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.label = 'idinv-inject-after-entity' THEN
    RAISE EXCEPTION 'injected failure';
  END IF;
  RETURN NEW;
END;
$$`); err != nil {
			t.Fatalf("create injection function: %v", err)
		}
		if _, err := pool.Exec(ctx, `
CREATE TRIGGER idinv_inject_failure BEFORE INSERT ON service_accounts
FOR EACH ROW EXECUTE FUNCTION idinv_inject_failure()`); err != nil {
			t.Fatalf("create injection trigger: %v", err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS idinv_inject_failure ON service_accounts`)
			_, _ = pool.Exec(context.Background(), `DROP FUNCTION IF EXISTS idinv_inject_failure()`)
		})

		svcs := idinvServices(t, idinvAllowAll{}, observer.NewObserverGroup())
		before := idinvRowCounts(t)
		if _, err := svcs.ServiceAccount.Create(user.ctx(), svcs.Querier(), service.CreateServiceAccountInput{Label: label}); err == nil || !strings.Contains(err.Error(), "injected failure") {
			t.Fatalf("Create: err = %v; want the injected database failure", err)
		}
		if after := idinvRowCounts(t); after != before {
			t.Errorf("row counts %v -> %v after a failed create; want unchanged", before, after)
		}
	})
}

func TestIdentityInvariants_ServiceAccount_CreateInTxSubtypeSlugs(t *testing.T) {
	svcs := idinvServices(t, idinvAllowAll{}, observer.NewObserverGroup())
	user := idinvUser(t)
	ctx := user.ctx()

	subtype := "idinv_service_identity_" + strings.ReplaceAll(uniqueMarker("t")[2:10], "-", "")
	if _, err := pool.Exec(context.Background(), `
INSERT INTO types (slug, parent_id, concrete, name)
SELECT $1, id, true, $1 FROM types WHERE slug = 'service_account'`, subtype); err != nil {
		t.Fatalf("register service_account subtype: %v", err)
	}

	for _, slug := range []string{"service_account", subtype} {
		t.Run("works for "+slug, func(t *testing.T) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx) //nolint:errcheck // no-op once committed
			res, err := svcs.ServiceAccount.CreateServiceAccountInTx(ctx, tx, slug, service.CreateServiceAccountInput{Label: uniqueMarker("idinv-intx")})
			if err != nil {
				t.Fatalf("CreateServiceAccountInTx(%q): %v", slug, err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatalf("commit (deferred one-personal-profile check): %v", err)
			}
			if got := idinvEntityRow(t, res.EntityID).FundamentalTypeSlug; got != slug {
				t.Errorf("entity type = %q; want %q", got, slug)
			}
			idinvWantOwner(t, slug+" account", res.EntityID, &user.holderID, user.profileID)
		})
	}

	for _, slug := range []string{"natural_person", "organization", "user", "idinv_no_such_type"} {
		t.Run("rejects non-descendant "+slug, func(t *testing.T) {
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx) //nolint:errcheck // best-effort
			before := idinvRowCounts(t)
			_, err = svcs.ServiceAccount.CreateServiceAccountInTx(ctx, tx, slug, service.CreateServiceAccountInput{Label: uniqueMarker("idinv-intx-bad")})
			if !errors.Is(err, service.ErrInvalidInput) {
				t.Errorf("CreateServiceAccountInTx(%q): err = %v; want ErrInvalidInput", slug, err)
			}
			if after := idinvRowCounts(t); after != before {
				t.Errorf("row counts %v -> %v after a rejected slug", before, after)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Requirement 4: natural persons are owned by the creator's subject, never self
// ---------------------------------------------------------------------------

func TestIdentityInvariants_NaturalPersonOwnedByCreatorSubjectNeverSelf(t *testing.T) {
	svcs := idinvServices(t, idinvAllowAll{}, observer.NewObserverGroup())
	user := idinvUser(t)
	org := idinvOrg(t)
	party := idinvPartyProfile(t, user, org.ID)
	saActor := idinvServiceAccountActor(t, svcs, user)
	anonCtx, anonProfile := idinvAnonymousCtx(t)

	cases := []struct {
		name      string
		ctx       context.Context
		profileID int64
		wantOwner *int64
	}{
		{"user creator", user.ctx(), user.profileID, &user.holderID},
		{"party profile creator", party.ctx(), party.profileID, &org.ID},
		{"service account creator", saActor.ctx(), saActor.profileID, &user.holderID},
		{"system actor creator", anonCtx, anonProfile, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, u, err := svcs.NaturalPerson.Create(tc.ctx, svcs.Querier(), service.CreateNaturalPersonInput{GivenName: "Ada", FamilyName: "Lovelace"})
			if err != nil {
				t.Fatalf("Create: %v", err)
			}
			ent, err := coreQ.GetEntityByUUID(context.Background(), u)
			if err != nil {
				t.Fatal(err)
			}
			idinvWantOwner(t, tc.name, ent.ID, tc.wantOwner, tc.profileID)
			if ent.OwnerID.Valid && ent.OwnerID.Int64 == ent.ID {
				t.Errorf("natural person %d owns itself", ent.ID)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Requirement 5: MF003 / MF004 surface as ErrInvalidInput with fixed text
// ---------------------------------------------------------------------------

func idinvAssertSafeInvalidInput(t *testing.T, label string, err error, wantText string) {
	t.Helper()
	if !errors.Is(err, service.ErrInvalidInput) {
		t.Fatalf("%s: err = %v; want ErrInvalidInput", label, err)
	}
	if got, want := err.Error(), service.ErrInvalidInput.Error()+": "+wantText; got != want {
		t.Errorf("%s: error text = %q; want the fixed %q", label, got, want)
	}
	idinvAssertNoLeak(t, label+" error string", err.Error())
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		t.Errorf("%s: raw Postgres error propagated: %v", label, pgErr)
	}
}

func TestIdentityInvariants_ErrorMapping_OwnerDomain(t *testing.T) {
	svcs := idinvServices(t, idinvAllowAll{}, observer.NewObserverGroup())
	user := idinvUser(t)
	typeID := idinvTypeID(t, "authz_target_group")

	// An app is outside the owner domain (user or legal_entity).
	appEnt, err := coreQ.CreateEntity(context.Background(), coredb.CreateEntityParams{FundamentalTypeID: idinvTypeID(t, "app")})
	if err != nil {
		t.Fatalf("app entity: %v", err)
	}

	const text = "the owner is not permitted for this entity type"
	t.Run("CreateEntity with a non-domain owner", func(t *testing.T) {
		before := idinvCount(t, `SELECT count(*) FROM entities`)
		_, err := service.CreateEntity(user.ctx(), coreQ, typeID, service.WithOwner(appEnt.ID))
		idinvAssertSafeInvalidInput(t, "CreateEntity", err, text)
		if after := idinvCount(t, `SELECT count(*) FROM entities`); after != before {
			t.Errorf("entities %d -> %d after a rejected create", before, after)
		}
	})

	t.Run("ServiceAccount.Create with a non-domain owner", func(t *testing.T) {
		before := idinvRowCounts(t)
		_, err := svcs.ServiceAccount.Create(user.ctx(), svcs.Querier(), service.CreateServiceAccountInput{Label: uniqueMarker("idinv-bad-owner"), OwnerUUID: &appEnt.Uuid})
		if !errors.Is(err, service.ErrInvalidInput) {
			t.Fatalf("err = %v; want ErrInvalidInput", err)
		}
		idinvAssertNoLeak(t, "ServiceAccount.Create error string", err.Error())
		if after := idinvRowCounts(t); after != before {
			t.Errorf("row counts %v -> %v after a rejected create", before, after)
		}
	})
}

func TestIdentityInvariants_ErrorMapping_ProfileInvariant(t *testing.T) {
	svcs := idinvServices(t, idinvAllowAll{}, observer.NewObserverGroup())
	user := idinvUser(t)
	typeID := idinvTypeID(t, "authz_target_group")

	// An acting "profile" id that names a user, not a profile: the database
	// raises the profile invariant (MF004) when asked for its ownership subject.
	notProfile := opctx.WithAuthContext(context.Background(), opctx.AuthContext{PrincipalID: user.holderID, ProfileID: user.holderID})
	const text = "the acting profile is not valid for this operation"

	t.Run("CreateEntity", func(t *testing.T) {
		_, err := service.CreateEntity(notProfile, coreQ, typeID)
		idinvAssertSafeInvalidInput(t, "CreateEntity", err, text)
	})
	t.Run("ResolveOwnershipSubject", func(t *testing.T) {
		_, err := service.ResolveOwnershipSubject(notProfile, coreQ)
		idinvAssertSafeInvalidInput(t, "ResolveOwnershipSubject", err, text)
	})
	t.Run("NaturalPerson.Create", func(t *testing.T) {
		before := idinvCount(t, `SELECT count(*) FROM natural_persons`)
		_, _, err := svcs.NaturalPerson.Create(notProfile, svcs.Querier(), service.CreateNaturalPersonInput{GivenName: "A", FamilyName: "B"})
		idinvAssertSafeInvalidInput(t, "NaturalPerson.Create", err, text)
		if after := idinvCount(t, `SELECT count(*) FROM natural_persons`); after != before {
			t.Errorf("natural_persons %d -> %d after a rejected create", before, after)
		}
	})
}

// ---------------------------------------------------------------------------
// Requirement 6: organizations
// ---------------------------------------------------------------------------

func idinvRequireCode(t *testing.T, label string, err error, want string) {
	t.Helper()
	if !errors.Is(err, service.ErrInvalidInput) {
		t.Fatalf("%s: err = %v; want ErrInvalidInput", label, err)
	}
	status, codes := idinvFieldCodes(t, err)
	if status != http.StatusBadRequest || len(codes) != 1 || codes[0] != want {
		t.Errorf("%s: status %d codes %v; want 400 [%s]", label, status, codes, want)
	}
}

func TestIdentityInvariants_Organization_CreateValidation(t *testing.T) {
	svcs := idinvServices(t, idinvAllowAll{}, observer.NewObserverGroup())
	user := idinvUser(t)

	cases := []struct {
		name, legalName, legalForm, wantCode string
	}{
		{"blank legal_name", "   ", "corporation", "organizations.legal_name_required"},
		{"missing legal_form", "Acme", "", "organizations.legal_form_invalid"},
		{"unknown legal_form", "Acme", "sole_proprietorship", "organizations.legal_form_invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := idinvCount(t, `SELECT count(*) FROM organizations`)
			_, _, err := svcs.Organization.Create(user.ctx(), svcs.Querier(), service.CreateOrganizationInput{LegalName: tc.legalName, LegalForm: tc.legalForm})
			idinvRequireCode(t, tc.name, err, tc.wantCode)
			if after := idinvCount(t, `SELECT count(*) FROM organizations`); after != before {
				t.Errorf("organizations %d -> %d after a rejected create", before, after)
			}
		})
	}

	t.Run("every accepted legal_form creates", func(t *testing.T) {
		for _, form := range []string{"corporation", "llc", "partnership", "nonprofit", "public_body", "trust"} {
			if _, _, err := svcs.Organization.Create(user.ctx(), svcs.Querier(), service.CreateOrganizationInput{LegalName: uniqueMarker("idinv-" + form), LegalForm: form}); err != nil {
				t.Errorf("legal_form %q: %v", form, err)
			}
		}
	})
}

func TestIdentityInvariants_Organization_UpdateValidation(t *testing.T) {
	svcs := idinvServices(t, idinvAllowAll{}, observer.NewObserverGroup())
	user := idinvUser(t)
	_, orgUUID, err := svcs.Organization.Create(user.ctx(), svcs.Querier(), service.CreateOrganizationInput{LegalName: "Before", LegalForm: "llc"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	blank, bad, fine := "  ", "cooperative", "After"

	t.Run("blank legal_name", func(t *testing.T) {
		err := svcs.Organization.UpdateByEntityUUID(user.ctx(), svcs.Querier(), orgUUID, service.UpdateOrganizationInput{LegalName: &blank})
		idinvRequireCode(t, "update blank legal_name", err, "organizations.legal_name_required")
	})
	t.Run("invalid legal_form", func(t *testing.T) {
		err := svcs.Organization.UpdateByEntityUUID(user.ctx(), svcs.Querier(), orgUUID, service.UpdateOrganizationInput{LegalForm: &bad})
		idinvRequireCode(t, "update invalid legal_form", err, "organizations.legal_form_invalid")
	})
	t.Run("rejected updates change nothing; a valid one applies", func(t *testing.T) {
		e, err := coreQ.GetEntityByUUID(context.Background(), orgUUID)
		if err != nil {
			t.Fatal(err)
		}
		org, err := coreQ.GetOrganizationByEntityID(context.Background(), e.ID)
		if err != nil || org.LegalName != "Before" || org.LegalForm != "llc" {
			t.Fatalf("organization after rejected updates = %+v, %v; want Before/llc", org, err)
		}
		if err := svcs.Organization.UpdateByEntityUUID(user.ctx(), svcs.Querier(), orgUUID, service.UpdateOrganizationInput{LegalName: &fine}); err != nil {
			t.Fatalf("valid update: %v", err)
		}
		org, _ = coreQ.GetOrganizationByEntityID(context.Background(), e.ID)
		if org.LegalName != "After" {
			t.Errorf("legal_name = %q; want After", org.LegalName)
		}
	})
}

func TestIdentityInvariants_Organization_TaxIDEncryptedAtRestLabeledTIN(t *testing.T) {
	svcs := idinvServices(t, idinvAllowAll{}, observer.NewObserverGroup())
	user := idinvUser(t)
	ctx := context.Background()

	const plain = "12-3456789"
	_, orgUUID, err := svcs.Organization.Create(user.ctx(), svcs.Querier(), service.CreateOrganizationInput{LegalName: "Taxed", LegalForm: "corporation", TaxID: plain})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	e, err := coreQ.GetEntityByUUID(ctx, orgUUID)
	if err != nil {
		t.Fatal(err)
	}

	assertEncrypted := func(label string, secret string) {
		t.Helper()
		raw := rawOrganizationTaxID(t, ctx, e.ID)
		if len(raw) == 0 {
			t.Fatalf("%s: stored tax_id is empty", label)
		}
		if bytes.Contains(raw, []byte(secret)) || bytes.Contains(raw, []byte(strings.ReplaceAll(secret, "-", ""))) {
			t.Errorf("%s: stored tax_id contains the plaintext", label)
		}
	}
	assertEncrypted("after create", plain)

	view, err := svcs.Organization.GetByEntityUUID(user.ctx(), svcs.Querier(), orgUUID)
	if err != nil {
		t.Fatalf("GetByEntityUUID: %v", err)
	}
	if view.TaxID != plain || view.TaxIDType != "TIN" {
		t.Errorf("view tax id = %q type %q; want %q TIN", view.TaxID, view.TaxIDType, plain)
	}

	// Update replaces it, still encrypted and still a TIN.
	const next = "98-7654321"
	n := next
	if err := svcs.Organization.UpdateByEntityUUID(user.ctx(), svcs.Querier(), orgUUID, service.UpdateOrganizationInput{TaxID: &n}); err != nil {
		t.Fatalf("update tax_id: %v", err)
	}
	assertEncrypted("after update", next)
	view, err = svcs.Organization.GetByEntityUUID(user.ctx(), svcs.Querier(), orgUUID)
	if err != nil || view.TaxID != next || view.TaxIDType != "TIN" {
		t.Errorf("view after update = %q type %q, %v; want %q TIN", view.TaxID, view.TaxIDType, err, next)
	}

	// Clearing removes it.
	empty := ""
	if err := svcs.Organization.UpdateByEntityUUID(user.ctx(), svcs.Querier(), orgUUID, service.UpdateOrganizationInput{TaxID: &empty}); err != nil {
		t.Fatalf("clear tax_id: %v", err)
	}
	if raw := rawOrganizationTaxID(t, ctx, e.ID); len(raw) != 0 {
		t.Errorf("stored tax_id after clear = %d byte(s); want none", len(raw))
	}
	view, err = svcs.Organization.GetByEntityUUID(user.ctx(), svcs.Querier(), orgUUID)
	if err != nil || view.TaxID != "" {
		t.Errorf("view after clear = %q, %v; want empty", view.TaxID, err)
	}
}
