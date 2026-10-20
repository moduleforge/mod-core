package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/moduleforge/core-api/observer"
	coredb "github.com/moduleforge/core-model/db"
)

// seedViewEntity registers an entity row of the given type slug in q and
// returns its internal id and uuid.
func seedViewEntity(q *mockQuerier, slug string) (int64, uuid.UUID) {
	entityID := q.nextSeq()
	now := pgtype.Timestamptz{Time: time.Now(), Valid: true}
	row := coredb.GetEntityByUUIDRow{
		ID:                  entityID,
		Uuid:                uuid.New(),
		FundamentalTypeID:   q.types[slug].ID,
		FundamentalTypeSlug: slug,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	q.entities[row.Uuid] = row
	q.entitiesByID[entityID] = row
	return entityID, row.Uuid
}

func TestResolveEntityView_NaturalPerson(t *testing.T) {
	q := newMockQuerier()
	entityID, _ := seedViewEntity(q, "natural_person")
	q.legalEntities[entityID] = entityID
	q.naturalPersons[entityID] = coredb.GetNaturalPersonByEntityIDRow{
		ID:         q.nextSeq(),
		EntityID:   entityID,
		GivenName:  pgtype.Text{String: "Alice", Valid: true},
		FamilyName: pgtype.Text{String: "Smith", Valid: true},
	}

	view, err := ResolveEntityView(context.Background(), q, entityID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if view.Kind != "natural_person" {
		t.Errorf("kind: got %q, want natural_person", view.Kind)
	}
	if view.NaturalPerson == nil {
		t.Fatal("expected non-nil NaturalPerson")
	}
	if view.NaturalPerson.GivenName.String != "Alice" {
		t.Errorf("given_name: got %q, want Alice", view.NaturalPerson.GivenName.String)
	}
}

func TestResolveEntityView_Organization(t *testing.T) {
	q := newMockQuerier()
	entityID, _ := seedViewEntity(q, "organization")
	q.legalEntities[entityID] = entityID
	q.organizations[entityID] = coredb.Organization{
		EntityID:  entityID,
		LegalName: "Acme Corp",
		LegalForm: "corporation",
	}

	view, err := ResolveEntityView(context.Background(), q, entityID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if view.Kind != "organization" {
		t.Errorf("kind: got %q, want organization", view.Kind)
	}
	if view.Organization == nil || view.Organization.LegalName != "Acme Corp" {
		t.Fatalf("Organization: got %+v", view.Organization)
	}
}

func TestResolveEntityView_ServiceAccount(t *testing.T) {
	q := newMockQuerier()
	entityID, _ := seedViewEntity(q, "service_account")
	disabled := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	q.principals[entityID] = coredb.Principal{EntityID: entityID, DisabledAt: &disabled}
	q.serviceAccts[entityID] = coredb.ServiceAccount{EntityID: entityID, Label: "test-sa"}

	view, err := ResolveEntityView(context.Background(), q, entityID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if view.Kind != "service_account" {
		t.Errorf("kind: got %q, want service_account", view.Kind)
	}
	sa := view.ServiceAccount
	if sa == nil {
		t.Fatal("expected non-nil ServiceAccount")
	}
	if sa.Label != "test-sa" {
		t.Errorf("label: got %q, want test-sa", sa.Label)
	}
	if sa.AppUUID != nil {
		t.Errorf("app uuid: got %v, want nil for an unbound account", sa.AppUUID)
	}
	if sa.DisabledAt == nil || !sa.DisabledAt.Equal(disabled) {
		t.Errorf("disabled_at: got %v, want %v", sa.DisabledAt, disabled)
	}
}

func TestResolveEntityView_ServiceAccount_AppUUID(t *testing.T) {
	q := newMockQuerier()
	entityID, _ := seedViewEntity(q, "service_account")
	appID := q.nextSeq()
	appUUID := uuid.New()
	q.entitiesByID[appID] = coredb.GetEntityByUUIDRow{ID: appID, Uuid: appUUID, FundamentalTypeSlug: "app"}
	q.principals[entityID] = coredb.Principal{EntityID: entityID}
	q.serviceAccts[entityID] = coredb.ServiceAccount{
		EntityID: entityID, Label: "bound", AppID: pgtype.Int8{Int64: appID, Valid: true},
	}

	view, err := ResolveEntityView(context.Background(), q, entityID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if view.ServiceAccount == nil || view.ServiceAccount.AppUUID == nil || *view.ServiceAccount.AppUUID != appUUID {
		t.Fatalf("app uuid: got %+v, want %v", view.ServiceAccount, appUUID)
	}
	if view.ServiceAccount.DisabledAt != nil {
		t.Errorf("disabled_at: got %v, want nil", view.ServiceAccount.DisabledAt)
	}
}

func TestResolveEntityView_SystemActor(t *testing.T) {
	q := newMockQuerier()
	entityID, _ := seedViewEntity(q, "system_actor")
	q.systemActors = []coredb.ListSystemActorsRow{
		{EntityID: entityID + 100, Slug: "other", Name: "Other"},
		{EntityID: entityID, Slug: "billing.paddle_sync", Name: "Paddle sync"},
	}

	view, err := ResolveEntityView(context.Background(), q, entityID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if view.Kind != "system_actor" {
		t.Errorf("kind: got %q, want system_actor", view.Kind)
	}
	if view.SystemActor == nil || view.SystemActor.Slug != "billing.paddle_sync" || view.SystemActor.Name != "Paddle sync" {
		t.Fatalf("SystemActor: got %+v", view.SystemActor)
	}
}

func TestResolveEntityView_SystemActor_Missing(t *testing.T) {
	q := newMockQuerier()
	entityID, _ := seedViewEntity(q, "system_actor")
	if _, err := ResolveEntityView(context.Background(), q, entityID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound for a system_actor entity with no system_actors row, got %v", err)
	}
}

func TestResolveEntityView_Profile(t *testing.T) {
	q := newMockQuerier()
	entityID, _ := seedViewEntity(q, "profile")
	holderID, holderUUID := seedViewEntity(q, "natural_person")
	partyID, partyUUID := seedViewEntity(q, "organization")
	q.profiles[entityID] = coredb.Profile{
		EntityID: entityID,
		HolderID: holderID,
		PartyID:  pgtype.Int8{Int64: partyID, Valid: true},
		Status:   "active",
		Source:   "scim",
	}

	view, err := ResolveEntityView(context.Background(), q, entityID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	pv := view.Profile
	if view.Kind != "profile" || pv == nil {
		t.Fatalf("kind %q, Profile %+v", view.Kind, pv)
	}
	if pv.HolderUUID != holderUUID {
		t.Errorf("holder uuid: got %v, want %v", pv.HolderUUID, holderUUID)
	}
	if pv.PartyUUID == nil || *pv.PartyUUID != partyUUID {
		t.Errorf("party uuid: got %v, want %v", pv.PartyUUID, partyUUID)
	}
	if pv.Status != "active" || pv.Source != "scim" {
		t.Errorf("status/source: got %q/%q", pv.Status, pv.Source)
	}
}

func TestResolveEntityView_PersonalProfileHasNoParty(t *testing.T) {
	q := newMockQuerier()
	entityID, _ := seedViewEntity(q, "profile")
	holderID, _ := seedViewEntity(q, "natural_person")
	q.profiles[entityID] = coredb.Profile{EntityID: entityID, HolderID: holderID, Status: "active", Source: "manual"}

	view, err := ResolveEntityView(context.Background(), q, entityID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if view.Profile == nil || view.Profile.PartyUUID != nil {
		t.Fatalf("Profile: got %+v, want nil party uuid", view.Profile)
	}
}

// TestResolveEntityView_UnknownKindIsMinimal covers a type with no dedicated
// view (the "user" type, or any downstream module's type): the view carries
// the kind and uuid and no error.
func TestResolveEntityView_UnknownKindIsMinimal(t *testing.T) {
	q := newMockQuerier()
	q.types["user"] = coredb.Type{ID: 50, Slug: "user", Concrete: true, Name: "user"}
	entityID, entityUUID := seedViewEntity(q, "user")

	view, err := ResolveEntityView(context.Background(), q, entityID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if view.Kind != "user" || view.Entity.Uuid != entityUUID {
		t.Errorf("kind %q uuid %v; want user %v", view.Kind, view.Entity.Uuid, entityUUID)
	}
	if view.NaturalPerson != nil || view.Organization != nil || view.ServiceAccount != nil ||
		view.SystemActor != nil || view.Profile != nil || view.Type != nil {
		t.Errorf("minimal view must carry no sub-type data: %+v", view)
	}
}

func TestResolveEntityView_NotFound(t *testing.T) {
	q := newMockQuerier()
	_, err := ResolveEntityView(context.Background(), q, 99999)
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound for a missing entity, got %v", err)
	}
}

func TestServiceAccountService_Create_WritesObserver(t *testing.T) {
	q := newMockQuerier()
	rec := &recordingObserver{}
	svc := &ServiceAccountService{
		db:             newFakeDB(),
		az:             allowAllAuthz{},
		obs:            observer.NewObserverGroup(rec),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}
	sa, entityUUID, err := svc.Create(authedCtx(), q, CreateServiceAccountInput{Label: "my-service"})
	if err != nil {
		t.Fatalf("Create: unexpected error: %v", err)
	}
	if sa.Label != "my-service" {
		t.Errorf("label: got %q, want my-service", sa.Label)
	}
	if entityUUID.String() == "" {
		t.Error("expected non-empty UUID")
	}
	if len(rec.observeCalls) != 1 {
		t.Fatalf("expected 1 in-tx observe call, got %d", len(rec.observeCalls))
	}
}

func TestServiceAccountService_Create_AuthzDenied(t *testing.T) {
	q := newMockQuerier()
	authzErr := errors.New("forbidden")
	svc := &ServiceAccountService{
		db:             newFakeDB(),
		az:             denyAllAuthz{err: authzErr},
		obs:            observer.NewObserverGroup(),
		newQuerier:     mockQuerierFactory(q),
		entityResolver: testEntityResolver(),
		typeResolver:   testTypeResolver(q),
	}

	_, _, err := svc.Create(authedCtx(), q, CreateServiceAccountInput{Label: "x"})
	if !errors.Is(err, authzErr) {
		t.Errorf("expected authz error, got %v", err)
	}
}

func TestServiceAccountService_Create_EmptyLabel(t *testing.T) {
	q := newMockQuerier()
	svc := newSAService(q)
	_, _, err := svc.Create(authedCtx(), q, CreateServiceAccountInput{Label: ""})
	if !isErrInvalid(err) {
		t.Errorf("expected ErrInvalidInput, got %v", err)
	}
}

func TestLegalEntityService_Create(t *testing.T) {
	q := newMockQuerier()
	svc := &LegalEntityService{}

	// Create an entity with natural_person type first.
	t1 := q.types["natural_person"]
	entity, _ := q.CreateEntity(context.Background(), coredb.CreateEntityParams{FundamentalTypeID: t1.ID})
	id, err := svc.Create(authedCtx(), q, entity.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != entity.ID {
		t.Errorf("entity_id: got %d, want %d", id, entity.ID)
	}
}

func TestLegalEntityService_GetByEntityID_Found(t *testing.T) {
	q := newMockQuerier()
	svc := &LegalEntityService{}

	entityUUID := q.seedNaturalPerson("Eve", "Gray")
	entity, _ := q.GetEntityByUUID(context.Background(), entityUUID)

	id, err := svc.GetByEntityID(context.Background(), q, entity.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != entity.ID {
		t.Errorf("entity_id: got %d, want %d", id, entity.ID)
	}
}

func TestServices_New(t *testing.T) {
	q := newMockQuerier()
	svcs := New(q, newFakeDB(), allowAllAuthz{}, observer.NewObserverGroup(), testCipher(t),
		testEntityResolver(), testTypeResolver(q))
	if svcs == nil {
		t.Fatal("expected non-nil Services")
	}
	if svcs.Entity == nil {
		t.Error("Entity service should not be nil")
	}
	if svcs.NaturalPerson == nil {
		t.Error("NaturalPerson service should not be nil")
	}
	if svcs.Querier() == nil {
		t.Error("Querier() should not be nil")
	}
}

// isErrForbidden checks if err wraps ErrForbidden.
func isErrForbidden(err error) bool {
	return errors.Is(err, ErrForbidden)
}

// isErrInvalid checks if err wraps ErrInvalidInput.
func isErrInvalid(err error) bool {
	return errors.Is(err, ErrInvalidInput)
}

func TestResolveEntityView_Type(t *testing.T) {
	q := newMockQuerier()
	entityID := q.nextSeq()
	sentinel := coredb.Type{ID: 6, Slug: "type", Name: "Type", Concrete: true}
	q.types["type"] = sentinel
	target := coredb.Type{
		ID: 7, Slug: "widget", Name: "Widget", Concrete: true,
		Description: pgtype.Text{String: "a widget", Valid: true},
		EntityID:    pgtype.Int8{Int64: entityID, Valid: true},
	}
	q.types["widget"] = target
	q.entitiesByID[entityID] = coredb.GetEntityByUUIDRow{
		ID: entityID, Uuid: uuid.New(), FundamentalTypeID: sentinel.ID, FundamentalTypeSlug: "type",
	}

	view, err := ResolveEntityView(context.Background(), q, entityID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if view.Kind != "type" {
		t.Errorf("kind: got %q, want type", view.Kind)
	}
	if view.Type == nil || view.Type.Slug != "widget" || view.Type.Name != "Widget" {
		t.Fatalf("Type: got %+v", view.Type)
	}
}

func TestResolveEntityView_TypeNotFound(t *testing.T) {
	q := newMockQuerier()
	entityID := q.nextSeq()
	q.entitiesByID[entityID] = coredb.GetEntityByUUIDRow{ID: entityID, Uuid: uuid.New(), FundamentalTypeSlug: "type"}
	if _, err := ResolveEntityView(context.Background(), q, entityID); err == nil {
		t.Fatal("expected error for a type entity with no types row")
	}
}
