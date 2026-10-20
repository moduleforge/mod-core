package service

// principal_services_test.go covers ownership-aware service-account and
// natural-person creation, CreateServiceAccountInTx, and the system-actor
// profile lookup, over the in-memory mockQuerier.

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/moduleforge/core-api/authz"
	"github.com/moduleforge/core-api/observer"
	"github.com/moduleforge/core-api/opctx"
	coredb "github.com/moduleforge/core-model/db"
)

// ownerScopedAuthz is an OwnerScopedTypeAuthorizer that records its calls.
type ownerScopedAuthz struct {
	allowAllAuthz
	err   error
	calls []ownerScopedCall
}

type ownerScopedCall struct {
	op      string
	typeID  int64
	ownerID int64
}

func (a *ownerScopedAuthz) AuthorizeTypeIn(_ context.Context, op string, typeID, ownerID int64) error {
	a.calls = append(a.calls, ownerScopedCall{op: op, typeID: typeID, ownerID: ownerID})
	return a.err
}

func newSAServiceWith(q *mockQuerier, az authz.Authorizer, rec *recordingObserver) *ServiceAccountService {
	var obs *observer.ObserverGroup
	if rec != nil {
		obs = observer.NewObserverGroup(rec)
	} else {
		obs = observer.NewObserverGroup()
	}
	return &ServiceAccountService{
		db:             newFakeDB(),
		az:             az,
		obs:            obs,
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
	}
}

// seedOwnerUser seeds a user entity (a valid explicit owner) and returns its
// uuid and id.
func seedOwnerUser(q *mockQuerier) (uuid.UUID, int64) {
	id := q.nextSeq()
	u := uuid.New()
	row := coredb.GetEntityByUUIDRow{ID: id, Uuid: u, FundamentalTypeID: q.types["user"].ID, FundamentalTypeSlug: "user"}
	q.entities[u] = row
	q.entitiesByID[id] = row
	return u, id
}

func TestServiceAccountCreate_WritesEntityPrincipalAccountAndProfile(t *testing.T) {
	q := newMockQuerier()
	rec := &recordingObserver{}
	az := &ownerScopedAuthz{}
	svc := newSAServiceWith(q, az, rec)

	res, err := svc.Create(authedCtx(), q, CreateServiceAccountInput{Label: "  ci  "})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if res.ServiceAccount.Label != "ci" {
		t.Errorf("label = %q; want trimmed ci", res.ServiceAccount.Label)
	}
	if res.UUID == (uuid.UUID{}) || res.ProfileUUID == (uuid.UUID{}) || res.UUID == res.ProfileUUID {
		t.Errorf("uuids = %v / %v; want two distinct non-zero uuids", res.UUID, res.ProfileUUID)
	}

	// The account entity: owned by the acting ownership subject, created by the
	// acting profile.
	acct := q.entitiesByID[res.EntityID]
	wantOwner := pgtype.Int8{Int64: actingUserID, Valid: true}
	wantBy := pgtype.Int8{Int64: actingProfileID, Valid: true}
	if acct.OwnerID != wantOwner || acct.CreatedByProfileID != wantBy {
		t.Errorf("account owner/created_by = %+v / %+v; want %+v / %+v", acct.OwnerID, acct.CreatedByProfileID, wantOwner, wantBy)
	}
	if _, ok := q.principals[res.EntityID]; !ok {
		t.Error("no principals row for the account")
	}

	// The personal profile: held by the account, no party, active, owned by the
	// account's ownership subject (its owner), created by the acting profile.
	var profile *coredb.Profile
	var profileEntity coredb.GetEntityByUUIDRow
	for id, p := range q.profiles {
		if p.HolderID == res.EntityID {
			p := p
			profile = &p
			profileEntity = q.entitiesByID[id]
		}
	}
	if profile == nil {
		t.Fatal("no personal profile created for the account")
	}
	if profile.PartyID.Valid || profile.Status != "active" || profile.Source != "manual" || profile.StartedAt == nil {
		t.Errorf("profile = %+v; want personal, active, manual, started", *profile)
	}
	if profileEntity.Uuid != res.ProfileUUID {
		t.Errorf("profile uuid = %v; want %v", profileEntity.Uuid, res.ProfileUUID)
	}
	if profileEntity.OwnerID != wantOwner || profileEntity.CreatedByProfileID != wantBy {
		t.Errorf("profile owner/created_by = %+v / %+v; want %+v / %+v", profileEntity.OwnerID, profileEntity.CreatedByProfileID, wantOwner, wantBy)
	}
	if profileEntity.FundamentalTypeSlug != "profile" {
		t.Errorf("profile entity type = %q; want profile", profileEntity.FundamentalTypeSlug)
	}

	// Authorized as AuthorizeTypeIn(create, service_account, owner).
	if len(az.calls) != 1 {
		t.Fatalf("AuthorizeTypeIn calls = %+v; want exactly 1", az.calls)
	}
	if got, want := az.calls[0], (ownerScopedCall{"create", q.types["service_account"].ID, actingUserID}); got != want {
		t.Errorf("AuthorizeTypeIn call = %+v; want %+v", got, want)
	}

	if len(rec.observeCalls) != 1 || len(rec.observeAfterCommitCalls) != 1 {
		t.Errorf("observer calls in-tx=%d after-commit=%d; want 1 and 1", len(rec.observeCalls), len(rec.observeAfterCommitCalls))
	}
}

func TestServiceAccountCreate_ExplicitOwner(t *testing.T) {
	q := newMockQuerier()
	ownerUUID, ownerID := seedOwnerUser(q)
	az := &ownerScopedAuthz{}
	svc := newSAServiceWith(q, az, nil)

	res, err := svc.Create(authedCtx(), q, CreateServiceAccountInput{Label: "x", OwnerUUID: &ownerUUID})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got := q.entitiesByID[res.EntityID].OwnerID; got != (pgtype.Int8{Int64: ownerID, Valid: true}) {
		t.Errorf("account owner = %+v; want %d", got, ownerID)
	}
	if len(az.calls) != 1 || az.calls[0].ownerID != ownerID {
		t.Errorf("AuthorizeTypeIn calls = %+v; want one against owner %d", az.calls, ownerID)
	}
	for id, p := range q.profiles {
		if p.HolderID == res.EntityID && q.entitiesByID[id].OwnerID != (pgtype.Int8{Int64: ownerID, Valid: true}) {
			t.Errorf("profile owner = %+v; want the account's owner %d", q.entitiesByID[id].OwnerID, ownerID)
		}
	}
}

func TestServiceAccountCreate_UnknownOwnerIsMaskedForbidden(t *testing.T) {
	q := newMockQuerier()
	svc := newSAServiceWith(q, allowAllAuthz{}, nil)
	missing := uuid.New()
	_, err := svc.Create(authedCtx(), q, CreateServiceAccountInput{Label: "x", OwnerUUID: &missing})
	if !errors.Is(err, ErrForbidden) {
		t.Errorf("err = %v; want ErrForbidden for an unknown owner uuid", err)
	}
}

func TestServiceAccountCreate_AuthorizationDeniedWritesNothing(t *testing.T) {
	q := newMockQuerier()
	az := &ownerScopedAuthz{err: ErrForbidden}
	svc := newSAServiceWith(q, az, nil)
	before := len(q.entitiesByID)
	_, err := svc.Create(authedCtx(), q, CreateServiceAccountInput{Label: "x"})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("err = %v; want ErrForbidden", err)
	}
	if len(q.entitiesByID) != before || len(q.serviceAccts) != 0 || len(q.principals) != 0 {
		t.Error("rows were written for an unauthorized create")
	}
}

func TestServiceAccountCreate_NonUserCreatorForbidden(t *testing.T) {
	// Each case acts as a profile that is not held by a user.
	cases := map[string]func(q *mockQuerier) context.Context{
		"held by a service account": func(q *mockQuerier) context.Context {
			holderID := q.nextSeq()
			q.entitiesByID[holderID] = coredb.GetEntityByUUIDRow{ID: holderID, FundamentalTypeID: q.types["service_account"].ID, FundamentalTypeSlug: "service_account"}
			q.profiles[500] = coredb.Profile{EntityID: 500, HolderID: holderID, Status: "active"}
			return actingCtx(500)
		},
		"held by a system actor": func(q *mockQuerier) context.Context {
			holderID := q.nextSeq()
			q.entitiesByID[holderID] = coredb.GetEntityByUUIDRow{ID: holderID, FundamentalTypeID: q.types["system_actor"].ID, FundamentalTypeSlug: "system_actor"}
			q.profiles[501] = coredb.Profile{EntityID: 501, HolderID: holderID, Status: "active"}
			return actingCtx(501)
		},
		"profile does not exist": func(_ *mockQuerier) context.Context { return actingCtx(999) },
		"no auth context":        func(_ *mockQuerier) context.Context { return context.Background() },
	}
	for name, mk := range cases {
		t.Run(name, func(t *testing.T) {
			q := newMockQuerier()
			az := &ownerScopedAuthz{}
			svc := newSAServiceWith(q, az, nil)
			before := len(q.entitiesByID)
			_, err := svc.Create(mk(q), q, CreateServiceAccountInput{Label: "x"})
			if !errors.Is(err, ErrForbidden) {
				t.Fatalf("err = %v; want ErrForbidden", err)
			}
			if len(az.calls) != 0 {
				t.Errorf("authorizer consulted %d time(s) for a non-user creator; want 0", len(az.calls))
			}
			if len(q.entitiesByID) != before && name != "held by a service account" && name != "held by a system actor" {
				t.Error("entities were written for a forbidden create")
			}
			if len(q.serviceAccts) != 0 || len(q.principals) != 0 {
				t.Error("rows were written for a forbidden create")
			}
		})
	}
}

func TestServiceAccountCreate_NullOwnerRejected(t *testing.T) {
	q := newMockQuerier()
	q.ownershipSubject = pgtype.Int8{} // the acting profile's subject is NULL
	az := &ownerScopedAuthz{}
	svc := newSAServiceWith(q, az, nil)
	before := len(q.entitiesByID)
	_, err := svc.Create(authedCtx(), q, CreateServiceAccountInput{Label: "x"})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("err = %v; want ErrInvalidInput", err)
	}
	const want = "invalid_input: a service account requires an owner"
	if err.Error() != want {
		t.Errorf("err text = %q; want the fixed text %q", err.Error(), want)
	}
	if len(az.calls) != 0 || len(q.entitiesByID) != before {
		t.Error("authorized or wrote for a NULL owner")
	}
}

func TestServiceAccountCreate_BlankLabelAfterAuthorization(t *testing.T) {
	q := newMockQuerier()
	deny := &ownerScopedAuthz{err: ErrForbidden}
	if _, err := newSAServiceWith(q, deny, nil).Create(authedCtx(), q, CreateServiceAccountInput{Label: " "}); !errors.Is(err, ErrForbidden) {
		t.Errorf("unauthorized blank label: err = %v; want ErrForbidden first", err)
	}
	if _, err := newSAServiceWith(q, &ownerScopedAuthz{}, nil).Create(authedCtx(), q, CreateServiceAccountInput{Label: " "}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("authorized blank label: err = %v; want ErrInvalidInput", err)
	}
}

func TestServiceAccountCreate_AppBinding(t *testing.T) {
	q := newMockQuerier()
	appUUID := uuid.New()
	q.apps[40] = coredb.GetAppByUUIDRow{ID: 40, Uuid: appUUID, Slug: "billing", Name: "Billing"}
	svc := newSAServiceWith(q, allowAllAuthz{}, nil)

	res, err := svc.Create(authedCtx(), q, CreateServiceAccountInput{Label: "x", AppUUID: &appUUID})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if got := res.ServiceAccount.AppID; got != (pgtype.Int8{Int64: 40, Valid: true}) {
		t.Errorf("app_id = %+v; want 40", got)
	}

	none, err := svc.Create(authedCtx(), q, CreateServiceAccountInput{Label: "y"})
	if err != nil || none.ServiceAccount.AppID.Valid {
		t.Errorf("without app_uuid: app_id = %+v, err = %v; want NULL", none.ServiceAccount.AppID, err)
	}

	missing := uuid.New()
	_, err = svc.Create(authedCtx(), q, CreateServiceAccountInput{Label: "z", AppUUID: &missing})
	if !errors.Is(err, ErrUnprocessable) {
		t.Errorf("unknown app: err = %v; want ErrUnprocessable", err)
	}
}

func TestCreateServiceAccountInTx_TypeSlug(t *testing.T) {
	q := newMockQuerier()
	svc := newSAServiceWith(q, allowAllAuthz{}, nil)
	var tx pgx.Tx = &fakeTx{}

	// A descendant of service_account is accepted and created with that type.
	res, err := svc.CreateServiceAccountInTx(authedCtx(), tx, "app_service_identity", CreateServiceAccountInput{Label: "mfm"})
	if err != nil {
		t.Fatalf("descendant slug: %v", err)
	}
	if got := q.entitiesByID[res.EntityID].FundamentalTypeSlug; got != "app_service_identity" {
		t.Errorf("entity type = %q; want app_service_identity", got)
	}

	// The type itself is accepted too.
	if _, err := svc.CreateServiceAccountInTx(authedCtx(), tx, "service_account", CreateServiceAccountInput{Label: "plain"}); err != nil {
		t.Errorf("service_account slug: %v", err)
	}

	// Anything that does not descend from service_account is rejected, before
	// any write.
	for _, slug := range []string{"natural_person", "system_actor", "principal", "user", "profile", "no_such_type", ""} {
		t.Run("reject_"+slug, func(t *testing.T) {
			q := newMockQuerier()
			svc := newSAServiceWith(q, allowAllAuthz{}, nil)
			before := len(q.entitiesByID)
			_, err := svc.CreateServiceAccountInTx(authedCtx(), tx, slug, CreateServiceAccountInput{Label: "x"})
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("err = %v; want ErrInvalidInput", err)
			}
			if len(q.entitiesByID) != before || len(q.serviceAccts) != 0 {
				t.Error("rows were written for a rejected type slug")
			}
		})
	}
}

func TestCreateServiceAccountInTx_ProfileInvariantMapped(t *testing.T) {
	q := newMockQuerier()
	svc := newSAServiceWith(q, allowAllAuthz{}, nil)
	q.createProfileErr = errors.New("boom")
	_, err := svc.CreateServiceAccountInTx(authedCtx(), &fakeTx{}, "service_account", CreateServiceAccountInput{Label: "x"})
	if err == nil || errors.Is(err, ErrInvalidInput) {
		t.Errorf("err = %v; want a wrapped internal error", err)
	}
}

// --- natural persons ---

func newNPServiceAz(t *testing.T, q *mockQuerier, az authz.Authorizer) *NaturalPersonService {
	return &NaturalPersonService{
		db:             newFakeDB(),
		az:             az,
		obs:            observer.NewObserverGroup(),
		cipher:         testRotatingCipher(t),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}
}

func TestNaturalPersonCreate_OwnedByCreatorsSubjectNeverSelf(t *testing.T) {
	q := newMockQuerier()
	az := &ownerScopedAuthz{}
	svc := newNPServiceAz(t, q, az)

	_, u, err := svc.Create(authedCtx(), q, CreateNaturalPersonInput{GivenName: "Ada", FamilyName: "Lovelace"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	row := q.entities[u]
	if row.OwnerID != (pgtype.Int8{Int64: actingUserID, Valid: true}) {
		t.Errorf("owner = %+v; want the creator's ownership subject %d", row.OwnerID, actingUserID)
	}
	if row.OwnerID.Int64 == row.ID {
		t.Error("natural person owns itself")
	}
	if row.CreatedByProfileID != (pgtype.Int8{Int64: actingProfileID, Valid: true}) {
		t.Errorf("created_by = %+v; want the acting profile", row.CreatedByProfileID)
	}
	if len(az.calls) != 1 || az.calls[0].ownerID != actingUserID || az.calls[0].typeID != q.types["natural_person"].ID {
		t.Errorf("AuthorizeTypeIn calls = %+v; want one for natural_person against owner %d", az.calls, actingUserID)
	}
}

func TestNaturalPersonCreate_IgnoresCallerSuppliedOwner(t *testing.T) {
	q := newMockQuerier()
	svc := newNPServiceAz(t, q, allowAllAuthz{})
	other, creator := int64(4242), int64(7)

	_, u, err := svc.Create(authedCtx(), q, CreateNaturalPersonInput{
		GivenName: "Ada", FamilyName: "Lovelace", OwnerID: &other, CreatedByProfileID: &creator,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	row := q.entities[u]
	if row.OwnerID.Int64 != actingUserID || row.CreatedByProfileID.Int64 != actingProfileID {
		t.Errorf("owner/created_by = %+v / %+v; Create must ignore OwnerID and CreatedByProfileID", row.OwnerID, row.CreatedByProfileID)
	}
}

func TestNaturalPersonCreate_NullSubjectAuthorizesTypeLevel(t *testing.T) {
	q := newMockQuerier()
	q.ownershipSubject = pgtype.Int8{}
	az := &ownerScopedAuthz{}
	svc := newNPServiceAz(t, q, az)
	_, u, err := svc.Create(authedCtx(), q, CreateNaturalPersonInput{GivenName: "Ada", FamilyName: "Lovelace"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if q.entities[u].OwnerID.Valid {
		t.Errorf("owner = %+v; want NULL when the subject is NULL", q.entities[u].OwnerID)
	}
	if len(az.calls) != 0 {
		t.Errorf("owner-scoped authorizer called for a NULL owner: %+v", az.calls)
	}
}

func TestNaturalPersonCreate_AuthorizationDeniedWritesNothing(t *testing.T) {
	q := newMockQuerier()
	svc := newNPServiceAz(t, q, &ownerScopedAuthz{err: ErrForbidden})
	before := len(q.entitiesByID)
	_, _, err := svc.Create(authedCtx(), q, CreateNaturalPersonInput{GivenName: "Ada", FamilyName: "Lovelace"})
	if !errors.Is(err, ErrForbidden) {
		t.Fatalf("err = %v; want ErrForbidden", err)
	}
	if len(q.entitiesByID) != before {
		t.Error("entity written for an unauthorized create")
	}
}

func TestNaturalPersonCreateInTx_ExplicitOwnerAndCreator(t *testing.T) {
	q := newMockQuerier()
	svc := newNPServiceAz(t, q, denyAllAuthz{err: ErrForbidden}) // CreateInTx does not authorize
	owner, creator := int64(321), int64(654)

	_, u, id, err := svc.CreateInTx(authedCtx(), &fakeTx{}, CreateNaturalPersonInput{
		GivenName: "Ada", FamilyName: "Lovelace", OwnerID: &owner, CreatedByProfileID: &creator,
	})
	if err != nil {
		t.Fatalf("CreateInTx: %v", err)
	}
	row := q.entities[u]
	if row.ID != id || row.OwnerID != (pgtype.Int8{Int64: owner, Valid: true}) || row.CreatedByProfileID != (pgtype.Int8{Int64: creator, Valid: true}) {
		t.Errorf("row = %+v; want owner %d and created_by %d", row, owner, creator)
	}
}

func TestNaturalPersonCreateInTx_DefaultsToActingProfile(t *testing.T) {
	q := newMockQuerier()
	svc := newNPServiceAz(t, q, allowAllAuthz{})
	_, u, _, err := svc.CreateInTx(authedCtx(), &fakeTx{}, CreateNaturalPersonInput{GivenName: "Ada", FamilyName: "Lovelace"})
	if err != nil {
		t.Fatalf("CreateInTx: %v", err)
	}
	row := q.entities[u]
	if row.OwnerID.Int64 != actingUserID || row.CreatedByProfileID.Int64 != actingProfileID {
		t.Errorf("owner/created_by = %+v / %+v; want the acting profile's subject and id", row.OwnerID, row.CreatedByProfileID)
	}
}

func TestNaturalPersonCreateInTx_ExplicitCreatorWithoutAuthContext(t *testing.T) {
	// A trusted composer (sign-up) may supply both owner and creator without an
	// AuthContext on ctx.
	q := newMockQuerier()
	svc := newNPServiceAz(t, q, allowAllAuthz{})
	owner, creator := int64(5), int64(6)
	if _, _, _, err := svc.CreateInTx(context.Background(), &fakeTx{}, CreateNaturalPersonInput{
		GivenName: "Ada", FamilyName: "Lovelace", OwnerID: &owner, CreatedByProfileID: &creator,
	}); err != nil {
		t.Errorf("explicit owner and creator without auth context: %v", err)
	}
	if _, _, _, err := svc.CreateInTx(context.Background(), &fakeTx{}, CreateNaturalPersonInput{
		GivenName: "Ada", FamilyName: "Lovelace", OwnerID: &owner,
	}); !errors.Is(err, ErrForbidden) {
		t.Errorf("explicit owner only, no auth context: err = %v; want ErrForbidden", err)
	}
}

// --- system actors ---

func TestSystemActorProfileID(t *testing.T) {
	q := newMockQuerier()
	q.systemActors = []coredb.ListSystemActorsRow{
		{EntityID: 10, Slug: "anonymous", Name: "Anonymous", PersonalProfileID: 11},
		{EntityID: 20, Slug: "billing.paddle_sync", Name: "Paddle", PersonalProfileID: 21},
	}

	got, err := SystemActorProfileID(context.Background(), q, "billing.paddle_sync")
	if err != nil || got != 21 {
		t.Errorf("SystemActorProfileID = %d, %v; want 21, nil", got, err)
	}

	// The id feeds opctx.WithSystemActor.
	ctx := opctx.WithSystemActor(context.Background(), 20, got)
	if pid, ok := opctx.ProfileID(ctx); !ok || pid != 21 {
		t.Errorf("opctx profile = %d, %v; want 21", pid, ok)
	}

	if _, err := SystemActorProfileID(context.Background(), q, "nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown slug: err = %v; want ErrNotFound", err)
	}
}

func TestSystemActorProfileID_QueryErrorIsWrapped(t *testing.T) {
	q := newMockQuerier()
	boom := errors.New("db down")
	q.systemActorBySlugErr = boom
	_, err := SystemActorProfileID(context.Background(), q, "anonymous")
	if !errors.Is(err, boom) || errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v; want the wrapped query error, not ErrNotFound", err)
	}
}
