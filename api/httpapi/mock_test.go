package httpapi

import (
	"context"
	"io"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/moduleforge/core-api/opctx"
	"github.com/moduleforge/core-api/service"
	coredb "github.com/moduleforge/core-model/db"
)

// actorCtx returns a context with the given actor entity ID set.
// Use entityID=0 to simulate an unauthenticated request (opctx stores int64;
// 0 is never a valid DB entity ID, but FromContext returns (0, false) for
// missing keys, so we model unauthenticated by omitting the actor entirely).
func actorCtx(entityID int64) context.Context {
	return opctx.WithAuthContext(context.Background(), opctx.AuthContext{PrincipalID: entityID, ProfileID: entityID})
}

// --- fake service implementations ---

type fakeEntityService struct {
	profile service.EntityView
	err     error
}

func (f *fakeEntityService) GetByUUID(_ context.Context, _ coredb.Querier, _ uuid.UUID) (coredb.GetEntityByUUIDRow, error) {
	return f.profile.Entity, f.err
}

func (f *fakeEntityService) GetByID(_ context.Context, _ coredb.Querier, _ int64) (coredb.GetEntityByIDRow, error) {
	row := coredb.GetEntityByIDRow{
		ID:                  f.profile.Entity.ID,
		Uuid:                f.profile.Entity.Uuid,
		FundamentalTypeID:   f.profile.Entity.FundamentalTypeID,
		FundamentalTypeSlug: f.profile.Entity.FundamentalTypeSlug,
		CreatedAt:           f.profile.Entity.CreatedAt,
		UpdatedAt:           f.profile.Entity.UpdatedAt,
		ArchivedAt:          f.profile.Entity.ArchivedAt,
	}
	return row, f.err
}

func (f *fakeEntityService) Archive(_ context.Context, _ coredb.Querier, _ uuid.UUID) error {
	return f.err
}

func (f *fakeEntityService) ResolveView(_ context.Context, _ coredb.Querier, _ uuid.UUID) (service.EntityView, error) {
	return f.profile, f.err
}

var _ service.EntityServicer = (*fakeEntityService)(nil)

type fakeNaturalPersonService struct {
	profile    service.EntityView
	createNP   coredb.CreateNaturalPersonRow
	createUUID uuid.UUID
	err        error
}

func (f *fakeNaturalPersonService) Create(_ context.Context, _ coredb.Querier, _ service.CreateNaturalPersonInput) (coredb.CreateNaturalPersonRow, uuid.UUID, error) {
	return f.createNP, f.createUUID, f.err
}

func (f *fakeNaturalPersonService) CreateInTx(_ context.Context, _ pgx.Tx, _ service.CreateNaturalPersonInput) (coredb.CreateNaturalPersonRow, uuid.UUID, int64, error) {
	return f.createNP, f.createUUID, 0, f.err
}

func (f *fakeNaturalPersonService) GetByEntityUUID(_ context.Context, _ coredb.Querier, _ uuid.UUID) (service.EntityView, error) {
	return f.profile, f.err
}

func (f *fakeNaturalPersonService) UpdateByEntityUUID(_ context.Context, _ coredb.Querier, _ uuid.UUID, _ service.UpdateNaturalPersonInput) error {
	return f.err
}

var _ service.NaturalPersonServicer = (*fakeNaturalPersonService)(nil)

type fakeOrganizationService struct {
	profile    service.EntityView
	createCorp coredb.Organization
	createUUID uuid.UUID
	err        error
}

func (f *fakeOrganizationService) Create(_ context.Context, _ coredb.Querier, _ service.CreateOrganizationInput) (coredb.Organization, uuid.UUID, error) {
	return f.createCorp, f.createUUID, f.err
}

func (f *fakeOrganizationService) CreateInTx(_ context.Context, _ pgx.Tx, _ service.CreateOrganizationInput, _ ...service.CreateOption) (coredb.Organization, uuid.UUID, int64, error) {
	return coredb.Organization{}, uuid.UUID{}, 0, nil
}

func (f *fakeOrganizationService) GetByEntityUUID(_ context.Context, _ coredb.Querier, _ uuid.UUID) (service.EntityView, error) {
	return f.profile, f.err
}

func (f *fakeOrganizationService) UpdateByEntityUUID(_ context.Context, _ coredb.Querier, _ uuid.UUID, _ service.UpdateOrganizationInput) error {
	return f.err
}

var _ service.OrganizationServicer = (*fakeOrganizationService)(nil)

type fakeServiceAccountService struct {
	profile           service.EntityView
	createSA          coredb.ServiceAccount
	createUUID        uuid.UUID
	createProfileUUID uuid.UUID
	err               error

	// gotCreate records the input of the last Create call.
	gotCreate service.CreateServiceAccountInput
	calls     int
}

func (f *fakeServiceAccountService) Create(_ context.Context, _ coredb.Querier, in service.CreateServiceAccountInput) (service.CreatedServiceAccount, error) {
	f.calls++
	f.gotCreate = in
	if f.err != nil {
		return service.CreatedServiceAccount{}, f.err
	}
	return service.CreatedServiceAccount{ServiceAccount: f.createSA, UUID: f.createUUID, ProfileUUID: f.createProfileUUID}, nil
}

func (f *fakeServiceAccountService) CreateServiceAccountInTx(_ context.Context, _ pgx.Tx, _ string, in service.CreateServiceAccountInput) (service.CreatedServiceAccount, error) {
	f.calls++
	f.gotCreate = in
	if f.err != nil {
		return service.CreatedServiceAccount{}, f.err
	}
	return service.CreatedServiceAccount{ServiceAccount: f.createSA, UUID: f.createUUID, ProfileUUID: f.createProfileUUID}, nil
}

func (f *fakeServiceAccountService) GetByEntityUUID(_ context.Context, _ coredb.Querier, _ uuid.UUID) (service.EntityView, error) {
	return f.profile, f.err
}

func (f *fakeServiceAccountService) UpdateByEntityUUID(_ context.Context, _ coredb.Querier, _ uuid.UUID, _ service.UpdateServiceAccountInput) error {
	return f.err
}

var _ service.ServiceAccountServicer = (*fakeServiceAccountService)(nil)

// fakeDisplayService is a fake service.DisplayServicer for handler-level
// display_test.go tests that don't need the real resolve/authorize/render
// chain (the end-to-end test in display_test.go wires a real
// service.DisplayService instead).
type fakeDisplayService struct {
	name      string
	available bool
	err       error
}

func (f *fakeDisplayService) RenderField(_ context.Context, _ coredb.Querier, _ uuid.UUID, _ string) (string, bool, error) {
	return f.name, f.available, f.err
}

var _ service.DisplayServicer = (*fakeDisplayService)(nil)

// buildTestDeps constructs a Deps with the given service overrides.
func buildTestDeps(
	entity *fakeEntityService,
	np *fakeNaturalPersonService,
	corp *fakeOrganizationService,
	sa *fakeServiceAccountService,
) Deps {
	svcs := &service.Services{}
	if entity != nil {
		svcs.Entity = entity
	}
	if np != nil {
		svcs.NaturalPerson = np
	}
	if corp != nil {
		svcs.Organization = corp
	}
	if sa != nil {
		svcs.ServiceAccount = sa
	}

	return Deps{
		Services: svcs,
		Logger:   noopLogger(),
	}
}

// buildTestDepsWithDisplay is buildTestDeps plus a Display service override,
// added as a sibling helper (rather than a new buildTestDeps parameter) so
// none of the package's many existing buildTestDeps(...) call sites need to
// change. Used by display_test.go to exercise getDisplayName.
func buildTestDepsWithDisplay(
	entity *fakeEntityService,
	np *fakeNaturalPersonService,
	corp *fakeOrganizationService,
	sa *fakeServiceAccountService,
	dsp service.DisplayServicer,
) Deps {
	d := buildTestDeps(entity, np, corp, sa)
	d.Display = dsp
	return d
}

// noopLogger returns a slog.Logger that discards all output.
func noopLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError + 1}))
}
