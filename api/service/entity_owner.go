package service

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/moduleforge/core-api/opctx"
	"github.com/moduleforge/core-api/types"
	coredb "github.com/moduleforge/core-model/db"
)

// createConfig holds the resolved CreateOption state for one CreateEntity call.
type createConfig struct {
	explicitOwner bool
	owner         pgtype.Int8
}

// CreateOption customizes CreateEntity.
type CreateOption func(*createConfig)

// WithOwner creates the entity owned by ownerID instead of the acting
// profile's ownership subject. The caller must already have authorized the
// creation against that owner (authz.AuthorizeTypeIn).
func WithOwner(ownerID int64) CreateOption {
	return func(c *createConfig) {
		c.explicitOwner = true
		c.owner = pgtype.Int8{Int64: ownerID, Valid: true}
	}
}

// WithoutOwner creates the entity with an explicit NULL owner (platform
// content). The caller must already have authorized the creation.
func WithoutOwner() CreateOption {
	return func(c *createConfig) {
		c.explicitOwner = true
		c.owner = pgtype.Int8{}
	}
}

// ResolveOwnershipSubject returns the owner a CreateEntity call without an
// explicit owner would use: the acting profile's ownership subject, or nil when
// that subject is NULL. Callers use it to run the pre-create
// authz.AuthorizeTypeIn check against the same owner CreateEntity will apply.
// It returns ErrForbidden when ctx carries no AuthContext.
func ResolveOwnershipSubject(ctx context.Context, q coredb.Querier) (*int64, error) {
	profileID, ok := opctx.ProfileID(ctx)
	if !ok {
		return nil, ErrForbidden
	}
	subject, err := q.GetProfileOwnershipSubject(ctx, profileID)
	if err != nil {
		return nil, mapOwnershipError("resolve ownership subject", err)
	}
	if !subject.Valid {
		return nil, nil
	}
	return &subject.Int64, nil
}

// CreateEntity creates an entity of typeID as the acting profile on ctx:
// created_by_profile_id is opctx.ProfileID and the owner is the profile's
// ownership subject unless WithOwner or WithoutOwner is given.
//
// The database's owner-domain (SQLSTATE MF003) and profile-invariant (MF004)
// violations map to errors wrapping ErrInvalidInput with fixed text; the raw
// Postgres error is not propagated. Every other error is wrapped unchanged.
// A ctx without an AuthContext yields ErrForbidden.
//
// CreateEntity does not authorize. Callers authorize first, with
// authz.AuthorizeTypeIn against the resolved owner.
func CreateEntity(ctx context.Context, q coredb.Querier, typeID int64, opts ...CreateOption) (coredb.Entity, error) {
	profileID, ok := opctx.ProfileID(ctx)
	if !ok {
		return coredb.Entity{}, ErrForbidden
	}

	var cfg createConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	if !cfg.explicitOwner {
		subject, err := q.GetProfileOwnershipSubject(ctx, profileID)
		if err != nil {
			return coredb.Entity{}, mapOwnershipError("create entity", err)
		}
		cfg.owner = subject
	}

	ent, err := q.CreateEntity(ctx, coredb.CreateEntityParams{
		FundamentalTypeID:  typeID,
		OwnerID:            cfg.owner,
		CreatedByProfileID: pgtype.Int8{Int64: profileID, Valid: true},
	})
	if err != nil {
		return coredb.Entity{}, mapOwnershipError("create entity", err)
	}
	return ent, nil
}

// mapOwnershipError translates the owner-domain and profile-invariant
// SQLSTATEs into caller-safe errors and wraps anything else with op.
func mapOwnershipError(op string, err error) error {
	switch {
	case types.IsOwnerDomainError(err):
		return fmt.Errorf("%w: the owner is not permitted for this entity type", ErrInvalidInput)
	case types.IsProfileInvariantError(err):
		return fmt.Errorf("%w: the acting profile is not valid for this operation", ErrInvalidInput)
	}
	return fmt.Errorf("%s: %w", op, err)
}
