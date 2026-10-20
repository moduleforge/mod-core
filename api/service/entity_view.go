package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/moduleforge/core-api/types"
	coredb "github.com/moduleforge/core-model/db"
)

// EntityView is a composite view of any entity with its sub-type data
// populated. Entity holds the entity row together with its resolved
// fundamental_type_slug. Kind is populated from Entity.FundamentalTypeSlug for
// convenience.
//
// Exactly the sub-type field matching Kind is set. A Kind with no dedicated
// view (for example "user", or a type a downstream module defines) leaves every
// sub-type field nil: the view is then just Kind and the entity uuid.
//
// Internal ids never appear in a view: references to other entities are
// carried as uuids.
//
// TaxID and TaxIDType are populated (plaintext) when a cipher is available.
// The http layer is responsible for stripping them from responses when the
// caller lacks authorization to view them.
type EntityView struct {
	Entity         coredb.GetEntityByUUIDRow
	Kind           string
	NaturalPerson  *coredb.GetNaturalPersonByEntityIDRow
	Organization   *coredb.Organization
	ServiceAccount *ServiceAccountView
	SystemActor    *SystemActorView
	Profile        *ProfileView
	Type           *types.TypeInfo // populated when Kind is the type sentinel (types.SentinelSlug)
	TaxID          string          // plaintext; "" if none or not decrypted
	TaxIDType      string          // "SSN" | "EIN" | ""
}

// ServiceAccountView is the service_account part of an EntityView.
type ServiceAccountView struct {
	Label      string
	AppUUID    *uuid.UUID // nil when the account is not bound to an app
	DisabledAt *time.Time // principals.disabled_at; nil while enabled
}

// SystemActorView is the system_actor part of an EntityView.
type SystemActorView struct {
	Slug string
	Name string
}

// ProfileView is the profile part of an EntityView.
type ProfileView struct {
	HolderUUID uuid.UUID
	PartyUUID  *uuid.UUID // nil for a personal profile
	Status     string
	Source     string
}

// ResolveEntityView loads an entity's sub-type records from the database and
// returns a populated EntityView. Dispatches via fundamental_type_slug.
// cipher is optional; when non-nil, TaxID/TaxIDType are populated from the
// decrypted field, and a blob written under a retired key is re-encrypted and
// persisted under the active key on read. When nil they remain empty strings.
func ResolveEntityView(ctx context.Context, q coredb.Querier, entityID int64, cipher ...*RotatingCipher) (EntityView, error) {
	entity, err := q.GetEntityByID(ctx, entityID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return EntityView{}, ErrNotFound
		}
		return EntityView{}, fmt.Errorf("resolve entity view: entity %d: %w", entityID, err)
	}

	view := EntityView{
		Entity: coredb.GetEntityByUUIDRow{
			ID:                  entity.ID,
			Uuid:                entity.Uuid,
			FundamentalTypeID:   entity.FundamentalTypeID,
			FundamentalTypeSlug: entity.FundamentalTypeSlug,
			CreatedAt:           entity.CreatedAt,
			UpdatedAt:           entity.UpdatedAt,
			ArchivedAt:          entity.ArchivedAt,
			OwnerID:             entity.OwnerID,
			CreatedByProfileID:  entity.CreatedByProfileID,
		},
		Kind: entity.FundamentalTypeSlug,
	}

	// Resolve optional cipher (variadic, at most one element).
	var c *RotatingCipher
	if len(cipher) > 0 {
		c = cipher[0]
	}

	switch entity.FundamentalTypeSlug {
	case "natural_person":
		np, err := q.GetNaturalPersonByEntityID(ctx, entity.ID)
		if err != nil {
			return EntityView{}, fmt.Errorf("resolve entity view natural_person: %w", err)
		}
		view.NaturalPerson = &np
		if c != nil {
			val, err := c.DecryptSSN(ctx, np.EntityID, np.Ssn)
			if err != nil {
				return EntityView{}, fmt.Errorf("resolve entity view decrypt ssn: %w", err)
			}
			view.TaxID = val
			view.TaxIDType = "SSN"
		}

	case "organization":
		org, err := q.GetOrganizationByEntityID(ctx, entity.ID)
		if err != nil {
			return EntityView{}, fmt.Errorf("resolve entity view organization: %w", err)
		}
		view.Organization = &org
		if c != nil {
			val, err := c.DecryptOrganizationTaxID(ctx, org.EntityID, org.TaxID)
			if err != nil {
				return EntityView{}, fmt.Errorf("resolve entity view decrypt tax_id: %w", err)
			}
			view.TaxID = val
			// TODO(organization-service-and-http): relabel as "TIN".
			view.TaxIDType = "EIN"
		}

	case "service_account":
		sav, err := resolveServiceAccountView(ctx, q, entity.ID)
		if err != nil {
			return EntityView{}, err
		}
		view.ServiceAccount = &sav

	case "system_actor":
		sav, err := resolveSystemActorView(ctx, q, entity.ID)
		if err != nil {
			return EntityView{}, err
		}
		view.SystemActor = &sav

	case "profile":
		pv, err := resolveProfileView(ctx, q, entity.ID)
		if err != nil {
			return EntityView{}, err
		}
		view.Profile = &pv

	case types.SentinelSlug:
		info, err := types.EntityTypeInfo(ctx, q, entity.ID)
		if err != nil {
			return EntityView{}, fmt.Errorf("resolve entity view type: %w", err)
		}
		view.Type = &info
	}

	return view, nil
}

func resolveServiceAccountView(ctx context.Context, q coredb.Querier, entityID int64) (ServiceAccountView, error) {
	sa, err := q.GetServiceAccountByEntityID(ctx, entityID)
	if err != nil {
		return ServiceAccountView{}, fmt.Errorf("resolve entity view service_account: %w", err)
	}
	principal, err := q.GetPrincipalByEntityID(ctx, entityID)
	if err != nil {
		return ServiceAccountView{}, fmt.Errorf("resolve entity view service_account principal: %w", err)
	}
	v := ServiceAccountView{Label: sa.Label, DisabledAt: principal.DisabledAt}
	if sa.AppID.Valid {
		appUUID, err := entityUUIDByID(ctx, q, sa.AppID.Int64)
		if err != nil {
			return ServiceAccountView{}, fmt.Errorf("resolve entity view service_account app: %w", err)
		}
		v.AppUUID = &appUUID
	}
	return v, nil
}

func resolveSystemActorView(ctx context.Context, q coredb.Querier, entityID int64) (SystemActorView, error) {
	actors, err := q.ListSystemActors(ctx)
	if err != nil {
		return SystemActorView{}, fmt.Errorf("resolve entity view system_actor: %w", err)
	}
	for _, a := range actors {
		if a.EntityID == entityID {
			return SystemActorView{Slug: a.Slug, Name: a.Name}, nil
		}
	}
	return SystemActorView{}, fmt.Errorf("resolve entity view system_actor: entity %d: %w", entityID, ErrNotFound)
}

func resolveProfileView(ctx context.Context, q coredb.Querier, entityID int64) (ProfileView, error) {
	p, err := q.GetProfileByEntityID(ctx, entityID)
	if err != nil {
		return ProfileView{}, fmt.Errorf("resolve entity view profile: %w", err)
	}
	holder, err := entityUUIDByID(ctx, q, p.HolderID)
	if err != nil {
		return ProfileView{}, fmt.Errorf("resolve entity view profile holder: %w", err)
	}
	v := ProfileView{HolderUUID: holder, Status: p.Status, Source: p.Source}
	if p.PartyID.Valid {
		party, err := entityUUIDByID(ctx, q, p.PartyID.Int64)
		if err != nil {
			return ProfileView{}, fmt.Errorf("resolve entity view profile party: %w", err)
		}
		v.PartyUUID = &party
	}
	return v, nil
}

// entityUUIDByID returns the public uuid of the entity with the given internal
// id, so a view can reference another entity without exposing its id.
func entityUUIDByID(ctx context.Context, q coredb.Querier, id int64) (uuid.UUID, error) {
	e, err := q.GetEntityByID(ctx, id)
	if err != nil {
		return uuid.UUID{}, err
	}
	return e.Uuid, nil
}
