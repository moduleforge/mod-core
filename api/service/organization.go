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
	"github.com/moduleforge/core-api/txhelper"
	"github.com/moduleforge/core-api/types"
	coredb "github.com/moduleforge/core-model/db"
)

// CreateOrganizationInput carries the fields required to create an organization.
type CreateOrganizationInput struct {
	LegalName string
	// LegalForm is required; one of the organizations.legal_form values (see
	// ValidOrganizationLegalForm).
	LegalForm          string
	Jurisdiction       string // optional
	RegistrationNumber string // optional
	TaxID              string // optional plaintext; "" means not recorded
}

// organizationLegalForms is the closed set of organizations.legal_form values,
// mirroring the table's CHECK constraint.
var organizationLegalForms = map[string]struct{}{
	"corporation": {},
	"llc":         {},
	"partnership": {},
	"nonprofit":   {},
	"public_body": {},
	"trust":       {},
}

// ValidOrganizationLegalForm reports whether form is an accepted
// organizations.legal_form value.
func ValidOrganizationLegalForm(form string) bool {
	_, ok := organizationLegalForms[form]
	return ok
}

// OrganizationLegalFormInvalid returns the field error for a missing or
// unrecognized legal_form.
func OrganizationLegalFormInvalid() error {
	return apiresp.InvalidInput(apiresp.FieldError{
		Field:   "legal_form",
		Code:    "organizations.legal_form_invalid",
		Message: "legal_form must be one of corporation, llc, partnership, nonprofit, public_body, trust",
	})
}

// UpdateOrganizationInput carries the fields that may be updated on an organization.
// Nil fields are left unchanged.
// For TaxID: nil = leave unchanged; pointer-to-"" = clear; non-empty pointer = set.
type UpdateOrganizationInput struct {
	LegalName          *string
	LegalForm          *string
	Jurisdiction       *string
	RegistrationNumber *string
	TaxID              *string
}

// OrganizationServicer defines organization operations available to httpapi handlers.
type OrganizationServicer interface {
	Create(ctx context.Context, q coredb.Querier, in CreateOrganizationInput) (coredb.Organization, uuid.UUID, error)
	// CreateInTx is the trusted, non-authorizing variant for callers composing
	// organization creation into their own transaction.
	CreateInTx(ctx context.Context, tx pgx.Tx, in CreateOrganizationInput, opts ...CreateOption) (coredb.Organization, uuid.UUID, int64, error)
	GetByEntityUUID(ctx context.Context, q coredb.Querier, entityUUID uuid.UUID) (EntityView, error)
	UpdateByEntityUUID(ctx context.Context, q coredb.Querier, entityUUID uuid.UUID, in UpdateOrganizationInput) error
}

// OrganizationService implements organization CRUD with authorization,
// transactional mutation, and observer dispatch.
type OrganizationService struct {
	db             txhelper.DB
	az             authz.Authorizer
	obs            *observer.ObserverGroup
	cipher         *RotatingCipher
	newQuerier     func(pgx.Tx) coredb.Querier // injectable for tests; defaults to coredb.New
	entityResolver *entity.Resolver
	typeResolver   *types.Resolver
}

// Compile-time assertion.
var _ OrganizationServicer = (*OrganizationService)(nil)

func (s *OrganizationService) querier(tx pgx.Tx) coredb.Querier {
	if s.newQuerier != nil {
		return s.newQuerier(tx)
	}
	return coredb.New(tx)
}

// Create inserts entity → legal_entity → organization rows atomically inside a
// transaction. The caller-supplied q is used only to resolve the acting
// profile's ownership subject for the pre-create authorization; the mutation
// opens its own transaction via s.db. The new organization is owned by that
// ownership subject (there is no explicit-owner input).
func (s *OrganizationService) Create(
	ctx context.Context,
	q coredb.Querier,
	in CreateOrganizationInput,
) (coredb.Organization, uuid.UUID, error) {
	// 1. Type-level authorization against the owner CreateEntity will apply.
	// The type id is a types.id, never an entities.id, so it must NEVER be
	// passed to Authorize as an entity target.
	owner, err := ResolveOwnershipSubject(ctx, q)
	if err != nil {
		return coredb.Organization{}, uuid.UUID{}, err
	}
	typeID := s.typeResolver.IDForSlugMust("organization")
	if err := authz.AuthorizeTypeIn(ctx, s.az, "create", typeID, owner); err != nil {
		return coredb.Organization{}, uuid.UUID{}, err
	}

	// 2. Validate, then mutate inside a transaction; observers participate in
	// the same tx. The owner is CreateEntity's default (the acting profile's
	// ownership subject), the same subject just authorized.
	in, err = normalizeOrganizationInput(in)
	if err != nil {
		return coredb.Organization{}, uuid.UUID{}, err
	}

	var (
		org        coredb.Organization
		entityUUID uuid.UUID
		entityID   int64
	)

	err = txhelper.Run(ctx, s.db, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		org, entityUUID, entityID, err = s.createOrganizationInTx(ctx, tx, typeID, in)
		return err
	})
	if err != nil {
		return coredb.Organization{}, uuid.UUID{}, err
	}

	// 3. Post-commit observers.
	s.observeOrganizationCreatedAfterCommit(ctx, org, entityUUID, entityID, in)

	return org, entityUUID, nil
}

// CreateInTx inserts entity → legal_entity → organization rows using the
// caller-supplied transaction. It does NOT call the Authorizer: it is for
// trusted, already-authorized callers composing organization creation into a
// larger transaction (for example a bootstrap flow). Callers on behalf of a
// request must authorize first.
//
// The owner comes from opts (WithOwner, WithoutOwner, WithCreatedBy); with no
// owner option the default is CreateEntity's (the acting profile's ownership
// subject, which requires an acting profile in ctx). Input normalization and
// validation are identical to Create: legal_name (trimmed) is required,
// legal_form is validated, blank jurisdiction and registration_number are
// stored as NULL, and a non-blank tax_id is trimmed and encrypted.
//
// The in-tx observer (Observe) is called before the function returns so the
// audit row participates in the caller's transaction; an observer error is
// returned and the caller's rollback discards the rows. The caller is
// responsible for calling ObserveAfterCommit (action "create", resource
// "organization", the returned entity id) after the transaction commits.
//
// It returns the organization row, the entity's public UUID and the entity's
// internal id.
func (s *OrganizationService) CreateInTx(
	ctx context.Context,
	tx pgx.Tx,
	in CreateOrganizationInput,
	opts ...CreateOption,
) (coredb.Organization, uuid.UUID, int64, error) {
	in, err := normalizeOrganizationInput(in)
	if err != nil {
		return coredb.Organization{}, uuid.UUID{}, 0, err
	}
	typeID := s.typeResolver.IDForSlugMust("organization")
	return s.createOrganizationInTx(ctx, tx, typeID, in, opts...)
}

// normalizeOrganizationInput trims and validates the creation input shared by
// Create and CreateInTx.
func normalizeOrganizationInput(in CreateOrganizationInput) (CreateOrganizationInput, error) {
	in.LegalName = strings.TrimSpace(in.LegalName)
	if in.LegalName == "" {
		return in, apiresp.InvalidInput(apiresp.FieldError{
			Field:   "legal_name",
			Code:    "organizations.legal_name_required",
			Message: "legal_name is required",
		})
	}

	in.LegalForm = strings.TrimSpace(in.LegalForm)
	if !ValidOrganizationLegalForm(in.LegalForm) {
		return in, OrganizationLegalFormInvalid()
	}
	return in, nil
}

// createOrganizationInTx is the shared in-transaction body of Create and
// CreateInTx: entity → legal_entity → organization rows (tax_id encrypted)
// plus the in-tx create observation. in must already be normalized.
func (s *OrganizationService) createOrganizationInTx(
	ctx context.Context,
	tx pgx.Tx,
	typeID int64,
	in CreateOrganizationInput,
	opts ...CreateOption,
) (coredb.Organization, uuid.UUID, int64, error) {
	q := s.querier(tx)

	ent, err := CreateEntity(ctx, q, typeID, opts...)
	if err != nil {
		return coredb.Organization{}, uuid.UUID{}, 0, fmt.Errorf("organization.Create entity: %w", err)
	}

	if _, err = q.CreateLegalEntity(ctx, ent.ID); err != nil {
		return coredb.Organization{}, uuid.UUID{}, 0, fmt.Errorf("organization.Create legal_entity: %w", err)
	}

	var taxIDBlob []byte
	taxIDAudit := "unchanged"
	if strings.TrimSpace(in.TaxID) != "" {
		blob, err := s.cipher.Encrypt(ctx, strings.TrimSpace(in.TaxID))
		if err != nil {
			return coredb.Organization{}, uuid.UUID{}, 0, fmt.Errorf("encrypt tax_id: %w", err)
		}
		taxIDBlob = blob
		taxIDAudit = "set"
	}

	org, err := q.CreateOrganization(ctx, coredb.CreateOrganizationParams{
		EntityID:           ent.ID,
		LegalName:          in.LegalName,
		LegalForm:          in.LegalForm,
		Jurisdiction:       textOrNull(in.Jurisdiction),
		RegistrationNumber: textOrNull(in.RegistrationNumber),
		TaxID:              taxIDBlob,
	})
	if err != nil {
		return coredb.Organization{}, uuid.UUID{}, 0, fmt.Errorf("organization.Create organization: %w", err)
	}

	entityID := ent.ID
	after := map[string]any{
		"uuid":                ent.Uuid.String(),
		"legal_name":          in.LegalName,
		"legal_form":          in.LegalForm,
		"jurisdiction":        org.Jurisdiction.String,
		"registration_number": org.RegistrationNumber.String,
		"tax_id":              taxIDAudit,
	}
	if err := s.obs.Observe(ctx, tx, "create", "organization", &entityID, nil, after); err != nil {
		return coredb.Organization{}, uuid.UUID{}, 0, err
	}
	return org, ent.Uuid, entityID, nil
}

// observeOrganizationCreatedAfterCommit dispatches the post-commit create
// observation for Create.
func (s *OrganizationService) observeOrganizationCreatedAfterCommit(
	ctx context.Context,
	org coredb.Organization,
	entityUUID uuid.UUID,
	entityID int64,
	in CreateOrganizationInput,
) {
	after := map[string]any{
		"uuid":         entityUUID.String(),
		"legal_name":   in.LegalName,
		"legal_form":   in.LegalForm,
		"jurisdiction": org.Jurisdiction.String,
	}
	s.obs.ObserveAfterCommit(ctx, "create", "organization", &entityID, after)
}

// GetByEntityUUID resolves the entity by UUID and returns its full EntityView.
// Returns ErrForbidden (masked 404) if the entity does not exist.
// The cipher stored on the service is forwarded to ResolveEntityView so
// that TaxID/TaxIDType are always populated when the cipher is configured.
func (s *OrganizationService) GetByEntityUUID(ctx context.Context, q coredb.Querier, entityUUID uuid.UUID) (EntityView, error) {
	// 1. Resolve UUID → internal ID; default policy masks missing as 403.
	id, err := s.entityResolver.Resolve(ctx, q, entityUUID, "organization")
	if err != nil {
		return EntityView{}, err
	}

	// 2. Authorize against the resolved entity ID.
	if err := s.az.Authorize(ctx, "read", &id); err != nil {
		return EntityView{}, err
	}

	profile, err := ResolveEntityView(ctx, q, id, s.cipher)
	if err != nil {
		return EntityView{}, fmt.Errorf("organization.GetByEntityUUID profile: %w", err)
	}
	return profile, nil
}

// UpdateByEntityUUID updates organization fields for the given entity UUID.
// Requires admin authorization. Nil fields in the input are left unchanged.
// The caller-supplied q parameter is accepted for interface compatibility but
// the service opens its own transaction via s.db.
func (s *OrganizationService) UpdateByEntityUUID(
	ctx context.Context,
	q coredb.Querier,
	entityUUID uuid.UUID,
	in UpdateOrganizationInput,
) error {
	// 1. Masked resolve + authorize: a missing id and an existing-but-forbidden
	// id both yield ErrForbidden (no existence oracle); ErrNotFound below is
	// only reachable by an authorized caller.
	eid, err := s.entityResolver.AuthorizeResolve(ctx, q, s.az, "update", entityUUID, "organization")
	if err != nil {
		return err
	}

	// Blank legal_name on a present field is rejected after authorization
	// (non-HTTP callers; the handler checks statelessly first).
	if in.LegalName != nil && strings.TrimSpace(*in.LegalName) == "" {
		return apiresp.InvalidInput(apiresp.FieldError{
			Field:   "legal_name",
			Code:    "organizations.legal_name_required",
			Message: "legal_name is required",
		})
	}

	// A present legal_form must be one of the accepted values.
	if in.LegalForm != nil && !ValidOrganizationLegalForm(strings.TrimSpace(*in.LegalForm)) {
		return OrganizationLegalFormInvalid()
	}

	// 2. Mutate inside a transaction; observers participate in the same tx.
	err = txhelper.Run(ctx, s.db, func(ctx context.Context, tx pgx.Tx) error {
		txQ := s.querier(tx)

		org, err := txQ.GetOrganizationByEntityID(ctx, eid)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("organization.UpdateByEntityUUID organization: %w", err)
		}

		before := map[string]any{
			"legal_name":          org.LegalName,
			"legal_form":          org.LegalForm,
			"jurisdiction":        org.Jurisdiction.String,
			"registration_number": org.RegistrationNumber.String,
			"tax_id":              "unchanged",
		}

		legalName := org.LegalName
		legalForm := org.LegalForm
		jurisdiction := org.Jurisdiction
		registrationNumber := org.RegistrationNumber
		if in.LegalName != nil {
			legalName = strings.TrimSpace(*in.LegalName)
		}
		if in.LegalForm != nil {
			legalForm = strings.TrimSpace(*in.LegalForm)
		}
		if in.Jurisdiction != nil {
			jurisdiction = textOrNull(*in.Jurisdiction)
		}
		if in.RegistrationNumber != nil {
			registrationNumber = textOrNull(*in.RegistrationNumber)
		}

		// taxIDParam: nil = leave unchanged (COALESCE keeps DB value); []byte{} = clear; non-empty = set.
		var taxIDParam []byte
		taxIDAudit := "unchanged"
		if in.TaxID != nil {
			val := strings.TrimSpace(*in.TaxID)
			if val == "" {
				taxIDParam = []byte{} // clear
				taxIDAudit = "cleared"
			} else {
				b, err := s.cipher.Encrypt(ctx, val)
				if err != nil {
					return fmt.Errorf("encrypt tax_id: %w", err)
				}
				taxIDParam = b
				taxIDAudit = "set"
			}
		}

		if err := txQ.UpdateOrganization(ctx, coredb.UpdateOrganizationParams{
			EntityID:           eid,
			LegalName:          legalName,
			LegalForm:          legalForm,
			Jurisdiction:       jurisdiction,
			RegistrationNumber: registrationNumber,
			TaxID:              taxIDParam,
		}); err != nil {
			return fmt.Errorf("organization.UpdateByEntityUUID update: %w", err)
		}

		after := map[string]any{
			"legal_name":          legalName,
			"legal_form":          legalForm,
			"jurisdiction":        jurisdiction.String,
			"registration_number": registrationNumber.String,
			"tax_id":              taxIDAudit,
		}

		return s.obs.Observe(ctx, tx, "update", "organization", &eid, before, after)
	})
	if err != nil {
		return err
	}

	// 3. Post-commit observers.
	s.obs.ObserveAfterCommit(ctx, "update", "organization", &eid, nil)
	return nil
}

// GetDecryptedTaxID returns the plaintext TaxID for the given entity, re-encrypting
// and persisting it under the active key when it was written under an older
// one. Returns "" if not set. Returns an error only on decrypt failure
// (i.e. stored blob is corrupt or the key is wrong) — not for NULL.
func (s *OrganizationService) GetDecryptedTaxID(ctx context.Context, q coredb.Querier, entityID int64) (string, error) {
	org, err := q.GetOrganizationByEntityID(ctx, entityID)
	if err != nil {
		return "", fmt.Errorf("organization.GetDecryptedTaxID: %w", err)
	}
	return s.cipher.DecryptOrganizationTaxID(ctx, entityID, org.TaxID)
}

// textOrNull trims v and returns a NULL pgtype.Text when the result is empty.
func textOrNull(v string) pgtype.Text {
	t := strings.TrimSpace(v)
	return pgtype.Text{String: t, Valid: t != ""}
}
