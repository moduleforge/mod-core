package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/moduleforge/core-api/apiresp"
	"github.com/moduleforge/core-api/authz"
	"github.com/moduleforge/core-api/entity"
	"github.com/moduleforge/core-api/observer"
	"github.com/moduleforge/core-api/opctx"
	"github.com/moduleforge/core-api/txhelper"
	coredb "github.com/moduleforge/core-model/db"
)

// serviceAccountTypeSlug is the type slug of the plain service account;
// CreateServiceAccountInTx accepts it and any type descending from it.
const serviceAccountTypeSlug = "service_account"

// maxTypeDepth bounds the parent walk in typeDescendsFrom. The type tree is
// shallow; the bound only guards against a corrupt cycle.
const maxTypeDepth = 64

// CreateServiceAccountInput carries the fields required to create a service account.
type CreateServiceAccountInput struct {
	Label string
	// AppUUID optionally binds the account to an app (service_accounts.app_id).
	// The binding is descriptive metadata: it requires only the authority to
	// create the service account within its owner and no authority over the
	// app. Consumers must not treat service_accounts.app_id as conferring any
	// authority or as proof that the account is the app's backend. An unknown
	// and an archived app give the same 422 (service_accounts.app_not_found),
	// returned only after authorization, so a caller allowed to create service
	// accounts can learn whether a UUID names a live app; this is accepted.
	AppUUID *uuid.UUID
	// OwnerUUID optionally names the owner (a user or legal entity). When nil
	// the owner is the acting profile's ownership subject, which must be
	// non-NULL.
	OwnerUUID *uuid.UUID
}

// CreatedServiceAccount is the result of creating a service account.
type CreatedServiceAccount struct {
	// ServiceAccount is the new service_accounts row.
	ServiceAccount coredb.ServiceAccount
	// UUID is the service account entity's public UUID.
	UUID uuid.UUID
	// EntityID is the service account entity's internal id, for the caller's
	// post-commit observer call after CreateServiceAccountInTx. It must not
	// reach an HTTP response.
	EntityID int64
	// ProfileUUID is the public UUID of the account's personal profile.
	ProfileUUID uuid.UUID
}

// UpdateServiceAccountInput carries the fields that may be updated on a service account.
// Nil fields are left unchanged.
type UpdateServiceAccountInput struct {
	Label *string
}

// ServiceAccountServicer defines service account operations available to httpapi handlers.
type ServiceAccountServicer interface {
	Create(ctx context.Context, q coredb.Querier, in CreateServiceAccountInput) (CreatedServiceAccount, error)
	// CreateServiceAccountInTx creates a service account of typeSlug (a
	// descendant of service_account, or service_account itself) inside an
	// already-open transaction, with the same authorization and writes as
	// Create. The caller owns the transaction and must call ObserveAfterCommit
	// once it commits.
	CreateServiceAccountInTx(ctx context.Context, tx pgx.Tx, typeSlug string, in CreateServiceAccountInput) (CreatedServiceAccount, error)
	GetByEntityUUID(ctx context.Context, q coredb.Querier, entityUUID uuid.UUID) (EntityView, error)
	UpdateByEntityUUID(ctx context.Context, q coredb.Querier, entityUUID uuid.UUID, in UpdateServiceAccountInput) error
}

// ServiceAccountService implements service account CRUD with authorization,
// transactional mutation, and observer dispatch.
type ServiceAccountService struct {
	db             txhelper.DB
	az             authz.Authorizer
	obs            *observer.ObserverGroup
	newQuerier     func(pgx.Tx) coredb.Querier // injectable for tests; defaults to coredb.New
	entityResolver *entity.Resolver
}

// Compile-time assertion.
var _ ServiceAccountServicer = (*ServiceAccountService)(nil)

func (s *ServiceAccountService) querier(tx pgx.Tx) coredb.Querier {
	if s.newQuerier != nil {
		return s.newQuerier(tx)
	}
	return coredb.New(tx)
}

// typeDescendsFrom reports whether the type typeID is the type with slug
// ancestorSlug or descends from it, walking parent_id through GetTypeByID.
func typeDescendsFrom(ctx context.Context, q coredb.Querier, typeID int64, ancestorSlug string) (bool, error) {
	id := typeID
	for range maxTypeDepth {
		t, err := q.GetTypeByID(ctx, id)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return false, nil
			}
			return false, fmt.Errorf("resolve type ancestry: %w", err)
		}
		if t.Slug == ancestorSlug {
			return true, nil
		}
		if !t.ParentID.Valid {
			return false, nil
		}
		id = t.ParentID.Int64
	}
	return false, nil
}

// actingProfileHeldByUser reports whether the acting profile on ctx is held by
// a user. A ctx without an acting profile, or one naming a missing profile or
// holder, is not.
func actingProfileHeldByUser(ctx context.Context, q coredb.Querier) (bool, error) {
	profileID, ok := opctx.ProfileID(ctx)
	if !ok {
		return false, nil
	}
	prof, err := q.GetProfileByEntityID(ctx, profileID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, fmt.Errorf("resolve acting profile: %w", err)
	}
	holder, err := q.GetEntityByID(ctx, prof.HolderID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, fmt.Errorf("resolve acting profile holder: %w", err)
	}
	return typeDescendsFrom(ctx, q, holder.FundamentalTypeID, "user")
}

// Create inserts the service account atomically inside a transaction: entity,
// principal, service_accounts row and the account's personal profile. Every
// precondition and the type-level authorization are settled with the
// caller-supplied q (typically pool-backed) before the transaction opens, so
// an unauthorized caller never reaches the persistence layer; the writes run
// in a transaction the service opens via s.db. Service accounts do not have a
// legal_entity row. See CreateServiceAccountInTx for the rules, including the
// descriptive-only app binding (CreateServiceAccountInput.AppUUID).
func (s *ServiceAccountService) Create(
	ctx context.Context,
	q coredb.Querier,
	in CreateServiceAccountInput,
) (CreatedServiceAccount, error) {
	plan, err := s.prepareCreate(ctx, q, serviceAccountTypeSlug, in)
	if err != nil {
		return CreatedServiceAccount{}, err
	}

	var res CreatedServiceAccount
	err = txhelper.Run(ctx, s.db, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		res, err = s.writeCreate(ctx, tx, plan)
		return err
	})
	if err != nil {
		return CreatedServiceAccount{}, err
	}

	// Post-commit observers.
	entityID := res.EntityID
	s.obs.ObserveAfterCommit(ctx, "create", "service_account", &entityID, serviceAccountAudit(res))
	return res, nil
}

// serviceAccountAudit is the observer payload for a created service account.
func serviceAccountAudit(res CreatedServiceAccount) map[string]any {
	return map[string]any{
		"uuid":         res.UUID.String(),
		"label":        res.ServiceAccount.Label,
		"profile_uuid": res.ProfileUUID.String(),
	}
}

// createPlan is the validated, authorized outcome of prepareCreate.
type createPlan struct {
	typeID int64
	owner  int64
	label  string
	appID  pgtype.Int8
}

// CreateServiceAccountInTx creates a service account of typeSlug inside the
// caller's transaction tx, and does not commit it. typeSlug must be
// service_account or a type descending from it (app-mfmanager's
// app_service_identity); any other slug is rejected with ErrInvalidInput.
//
// The steps, in order: the acting profile (opctx.ProfileID) must be held by a
// user, else ErrForbidden; the owner is in.OwnerUUID resolved to its entity id
// (an unknown uuid is ErrForbidden, masked) or, when nil, the acting profile's
// ownership subject, which must be non-NULL (else ErrInvalidInput);
// authz.AuthorizeTypeIn(create, the account's type, owner) runs before any
// write; then the entity (owned by the owner), principal, service_accounts row
// and personal profile (active, held by the account, owned by the ownership
// subject, created by the acting profile) are written. The deferred
// one-personal-profile check runs when the caller commits.
//
// The in-tx observer runs before return; the caller must call
// ObserveAfterCommit after the transaction commits. in.Label is trimmed and
// must be non-blank. An in.AppUUID that names no live app (unknown or
// archived, indistinguishably) is an ErrUnprocessable error, returned only
// after the create authorization has passed. The app binding is descriptive
// metadata: it needs no authority over the app, and consumers must not treat
// service_accounts.app_id as conferring authority or as proof that the account
// is the app's backend. The 422 lets a caller allowed to create service
// accounts learn whether an app UUID names a live app; this is accepted.
func (s *ServiceAccountService) CreateServiceAccountInTx(
	ctx context.Context,
	tx pgx.Tx,
	typeSlug string,
	in CreateServiceAccountInput,
) (CreatedServiceAccount, error) {
	plan, err := s.prepareCreate(ctx, s.querier(tx), typeSlug, in)
	if err != nil {
		return CreatedServiceAccount{}, err
	}
	return s.writeCreate(ctx, tx, plan)
}

// prepareCreate runs every read-only precondition and the authorization for
// CreateServiceAccountInTx, in the documented order, using q. It writes
// nothing. The app lookup runs after the type-in-owner authorization and
// returns one error (service_accounts.app_not_found) for an unknown and an
// archived app; it checks no authority over the app (the binding is
// descriptive metadata).
func (s *ServiceAccountService) prepareCreate(
	ctx context.Context,
	q coredb.Querier,
	typeSlug string,
	in CreateServiceAccountInput,
) (createPlan, error) {
	// 1. The account type: service_account or one of its descendants.
	t, err := q.GetTypeBySlug(ctx, typeSlug)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return createPlan{}, fmt.Errorf("%w: the type is not a service account type", ErrInvalidInput)
		}
		return createPlan{}, fmt.Errorf("service_account.Create resolve type: %w", err)
	}
	if typeSlug != serviceAccountTypeSlug {
		isServiceAccountType, err := typeDescendsFrom(ctx, q, t.ID, serviceAccountTypeSlug)
		if err != nil {
			return createPlan{}, fmt.Errorf("service_account.Create type ancestry: %w", err)
		}
		if !isServiceAccountType {
			return createPlan{}, fmt.Errorf("%w: the type is not a service account type", ErrInvalidInput)
		}
	}

	// 2. Only a user may create a service account.
	byUser, err := actingProfileHeldByUser(ctx, q)
	if err != nil {
		return createPlan{}, fmt.Errorf("service_account.Create acting profile: %w", err)
	}
	if !byUser {
		return createPlan{}, ErrForbidden
	}

	// 3. Resolve the owner.
	var owner int64
	if in.OwnerUUID != nil {
		owner, err = s.entityResolver.Resolve(ctx, q, *in.OwnerUUID, "service_account_owner")
		if err != nil {
			return createPlan{}, err
		}
	} else {
		subject, err := ResolveOwnershipSubject(ctx, q)
		if err != nil {
			return createPlan{}, err
		}
		if subject == nil {
			return createPlan{}, fmt.Errorf("%w: a service account requires an owner", ErrInvalidInput)
		}
		owner = *subject
	}

	// 4. Type-level authorization within the owner, before any write. The type
	// id is a types.id, never an entities.id, so it must NEVER be passed to
	// Authorize as an entity target.
	if err := authz.AuthorizeTypeIn(ctx, s.az, "create", t.ID, &owner); err != nil {
		return createPlan{}, err
	}

	label := strings.TrimSpace(in.Label)
	if label == "" {
		return createPlan{}, apiresp.InvalidInput(apiresp.FieldError{
			Field:   "label",
			Code:    "service_accounts.label_required",
			Message: "label is required",
		})
	}

	var appID pgtype.Int8
	if in.AppUUID != nil {
		app, err := q.GetAppByUUID(ctx, *in.AppUUID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return createPlan{}, fmt.Errorf("service_account.Create resolve app: %w", err)
		}
		if err != nil || app.ArchivedAt != nil {
			return createPlan{}, apiresp.Unprocessable(apiresp.FieldError{
				Field:   "app_uuid",
				Code:    "service_accounts.app_not_found",
				Message: "app_uuid does not name an existing app",
			})
		}
		appID = pgtype.Int8{Int64: app.ID, Valid: true}
	}

	return createPlan{typeID: t.ID, owner: owner, label: label, appID: appID}, nil
}

// writeCreate performs the writes of a prepared service-account creation in
// tx: entity, principal, service_accounts row, personal profile, observer.
func (s *ServiceAccountService) writeCreate(ctx context.Context, tx pgx.Tx, plan createPlan) (CreatedServiceAccount, error) {
	q := s.querier(tx)

	profileType, err := q.GetTypeBySlug(ctx, "profile")
	if err != nil {
		return CreatedServiceAccount{}, fmt.Errorf("service_account.Create resolve profile type: %w", err)
	}

	ent, err := CreateEntity(ctx, q, plan.typeID, WithOwner(plan.owner))
	if err != nil {
		return CreatedServiceAccount{}, fmt.Errorf("service_account.Create entity: %w", err)
	}
	if _, err := q.CreatePrincipal(ctx, ent.ID); err != nil {
		return CreatedServiceAccount{}, fmt.Errorf("service_account.Create principal: %w", err)
	}
	sa, err := q.CreateServiceAccount(ctx, coredb.CreateServiceAccountParams{
		EntityID: ent.ID,
		Label:    plan.label,
		AppID:    plan.appID,
	})
	if err != nil {
		return CreatedServiceAccount{}, fmt.Errorf("service_account.Create service_account: %w", err)
	}

	// The personal profile is owned by the account's ownership subject, which
	// for a service account is its owner (profile_ownership_subject).
	profileEnt, err := CreateEntity(ctx, q, profileType.ID, WithOwner(plan.owner))
	if err != nil {
		return CreatedServiceAccount{}, fmt.Errorf("service_account.Create profile entity: %w", err)
	}
	startedAt := profileEnt.CreatedAt.Time
	if _, err := q.CreateProfile(ctx, coredb.CreateProfileParams{
		EntityID:  profileEnt.ID,
		HolderID:  ent.ID,
		Status:    "active",
		Source:    "manual",
		StartedAt: &startedAt,
	}); err != nil {
		return CreatedServiceAccount{}, mapOwnershipError("service_account.Create profile", err)
	}

	res := CreatedServiceAccount{
		ServiceAccount: sa,
		UUID:           ent.Uuid,
		EntityID:       ent.ID,
		ProfileUUID:    profileEnt.Uuid,
	}
	entityID := ent.ID
	if err := s.obs.Observe(ctx, tx, "create", "service_account", &entityID, nil, serviceAccountAudit(res)); err != nil {
		return CreatedServiceAccount{}, err
	}
	return res, nil
}

// GetByEntityUUID resolves the entity by UUID and returns its full EntityView.
// Returns ErrForbidden (masked 404) if the entity does not exist.
func (s *ServiceAccountService) GetByEntityUUID(ctx context.Context, q coredb.Querier, entityUUID uuid.UUID) (EntityView, error) {
	// 1. Resolve UUID → internal ID; default policy masks missing as 403.
	id, err := s.entityResolver.Resolve(ctx, q, entityUUID, "service_account")
	if err != nil {
		return EntityView{}, err
	}

	// 2. Authorize against the resolved entity ID.
	if err := s.az.Authorize(ctx, "read", &id); err != nil {
		return EntityView{}, err
	}

	view, err := ResolveEntityView(ctx, q, id)
	if err != nil {
		return EntityView{}, fmt.Errorf("service_account.GetByEntityUUID view: %w", err)
	}
	return view, nil
}

// UpdateByEntityUUID updates service_account fields for the given entity UUID.
// Requires admin authorization. A nil Label is a no-op; a present Label is
// trimmed and a blank one is rejected with InvalidInput (after authorization).
// ErrNotFound is returned when the service_account row is missing. The
// mutation runs in a transaction and dispatches 'update' observer events.
// The caller-supplied q parameter is used for the pre-tx entity lookup; the
// service opens its own transaction via s.db for the mutation.
func (s *ServiceAccountService) UpdateByEntityUUID(
	ctx context.Context,
	q coredb.Querier,
	entityUUID uuid.UUID,
	in UpdateServiceAccountInput,
) error {
	// 1. Masked resolve + authorize, before the no-op shortcut so an
	// unauthenticated or unauthorized caller never learns anything from a
	// nil-Label request: a missing id and an existing-but-forbidden id both
	// yield ErrForbidden.
	eid, err := s.entityResolver.AuthorizeResolve(ctx, q, s.az, "update", entityUUID, "service_account")
	if err != nil {
		return err
	}

	if in.Label == nil {
		// Nothing to update.
		return nil
	}

	label := strings.TrimSpace(*in.Label)
	if label == "" {
		return apiresp.InvalidInput(apiresp.FieldError{
			Field:   "label",
			Code:    "service_accounts.label_required",
			Message: "label is required",
		})
	}

	// 2. Mutate inside a transaction; observers participate in the same tx.
	err = txhelper.Run(ctx, s.db, func(ctx context.Context, tx pgx.Tx) error {
		txQ := s.querier(tx)

		// The before-state feeds the audit record (as the natural-person and
		// organization updates do). A missing row surfaces as ErrNotFound here
		// or, if it vanishes before the update, from UpdateServiceAccountLabel.
		cur, err := txQ.GetServiceAccountByEntityID(ctx, eid)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("service_account.UpdateByEntityUUID service_account: %w", err)
		}
		before := map[string]any{"label": cur.Label}

		if _, err := txQ.UpdateServiceAccountLabel(ctx, coredb.UpdateServiceAccountLabelParams{
			EntityID: eid,
			Label:    label,
		}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("service_account.UpdateByEntityUUID update: %w", err)
		}

		after := map[string]any{"label": label}
		return s.obs.Observe(ctx, tx, "update", "service_account", &eid, before, after)
	})
	if err != nil {
		return err
	}

	// 3. Post-commit observers.
	s.obs.ObserveAfterCommit(ctx, "update", "service_account", &eid, nil)
	return nil
}
