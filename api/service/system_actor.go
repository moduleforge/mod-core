package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	coredb "github.com/moduleforge/core-model/db"
)

// SystemActorProfileID returns the personal profile id of the system actor
// with the given slug (for example "anonymous" or "billing.paddle_sync").
//
// It is for trusted code that acts as a system actor: the caller passes the
// result to opctx.WithSystemActor to run work under that actor's profile. It
// does not authorize, and the id is an internal id that must never reach an
// HTTP response. An unknown slug yields ErrNotFound.
func SystemActorProfileID(ctx context.Context, q coredb.Querier, slug string) (int64, error) {
	row, err := q.GetSystemActorBySlug(ctx, slug)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, fmt.Errorf("system actor profile id: %w", err)
	}
	return row.PersonalProfileID, nil
}
