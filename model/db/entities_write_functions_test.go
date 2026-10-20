package db_test

// entities_write_functions_test.go is a live-Postgres integration test
// proving the entity-write function seam's SECURITY INVOKER wrapper
// functions (the three-argument core_create_entity, core_archive_entity,
// core_unarchive_entity) leave standalone entity-write behavior
// byte-equivalent to the raw INSERT/UPDATE statements they replace in
// model/queries/entities.sql: the self-owner default still fires on INSERT
// for a user (including through a NULL p_owner_id, since the function is
// deliberately not STRICT), a type outside the owner domain keeps a NULL
// owner, the returned row carries owner_id and created_by_profile_id, and
// archiving / unarchiving an already-archived / already-unarchived entity
// remains a no-op.
//
// Connects via the same connectOrSkip/testDatabaseURL helpers defined in
// entities_owner_test.go (same package); all work happens inside a
// transaction rolled back at the end, so the test is idempotent and leaves
// no fixtures behind in a persistent dev database.

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	db "github.com/moduleforge/core-model/db"
)

func TestEntityWriteFunctions_StandaloneBehavior(t *testing.T) {
	ctx, _, q := beginRolledBack(t)

	userType, err := q.GetTypeBySlug(ctx, "user")
	if err != nil {
		t.Fatalf("GetTypeBySlug(user): %v", err)
	}
	appType, err := q.GetTypeBySlug(ctx, "app")
	if err != nil {
		t.Fatalf("GetTypeBySlug(app): %v", err)
	}

	t.Run("CreateEntity sets the self-owner default for a user", func(t *testing.T) {
		// OwnerID left at its zero value (Valid: false): core_create_entity is
		// deliberately not STRICT, so this NULL argument reaches the INSERT, where
		// entities_owner_self_default (model/migrations/0001_baseline.sql) fills
		// it in for a user.
		got, err := q.CreateEntity(ctx, db.CreateEntityParams{FundamentalTypeID: userType.ID})
		if err != nil {
			t.Fatalf("CreateEntity(user): %v", err)
		}
		if got.ID == 0 {
			t.Fatalf("expected non-zero ID, got %d", got.ID)
		}
		if got.FundamentalTypeID != userType.ID {
			t.Fatalf("expected FundamentalTypeID=%d, got %d", userType.ID, got.FundamentalTypeID)
		}
		if got.ArchivedAt != nil {
			t.Fatalf("expected ArchivedAt nil on create, got %v", got.ArchivedAt)
		}
		if !got.OwnerID.Valid || got.OwnerID.Int64 != got.ID {
			t.Fatalf("expected user to own itself via core_create_entity, got OwnerID=%+v ID=%d", got.OwnerID, got.ID)
		}
		if got.CreatedByProfileID.Valid {
			t.Fatalf("expected CreatedByProfileID NULL, got %+v", got.CreatedByProfileID)
		}
	})

	t.Run("CreateEntity leaves owner NULL for a type that does not default", func(t *testing.T) {
		got, err := q.CreateEntity(ctx, db.CreateEntityParams{FundamentalTypeID: appType.ID})
		if err != nil {
			t.Fatalf("CreateEntity(app): %v", err)
		}
		if got.OwnerID.Valid {
			t.Fatalf("expected app OwnerID to stay NULL, got %+v", got.OwnerID)
		}
	})

	t.Run("CreateEntity keeps an explicit owner on a user", func(t *testing.T) {
		first, err := q.CreateEntity(ctx, db.CreateEntityParams{FundamentalTypeID: userType.ID})
		if err != nil {
			t.Fatalf("CreateEntity(user) fixture: %v", err)
		}
		got, err := q.CreateEntity(ctx, db.CreateEntityParams{
			FundamentalTypeID: userType.ID,
			OwnerID:           pgtype.Int8{Int64: first.ID, Valid: true},
		})
		if err != nil {
			t.Fatalf("CreateEntity(user, explicit owner): %v", err)
		}
		if !got.OwnerID.Valid || got.OwnerID.Int64 != first.ID {
			t.Fatalf("expected explicit owner %d to be kept, got %+v", first.ID, got.OwnerID)
		}
	})

	t.Run("ArchiveEntity then UnarchiveEntity round-trip, with no-op on repeat", func(t *testing.T) {
		created, err := q.CreateEntity(ctx, db.CreateEntityParams{FundamentalTypeID: appType.ID})
		if err != nil {
			t.Fatalf("CreateEntity(app) fixture: %v", err)
		}

		if err := q.ArchiveEntity(ctx, created.Uuid); err != nil {
			t.Fatalf("ArchiveEntity: %v", err)
		}
		archived, err := q.GetEntityByID(ctx, created.ID)
		if err != nil {
			t.Fatalf("GetEntityByID after archive: %v", err)
		}
		if archived.ArchivedAt == nil {
			t.Fatalf("expected ArchivedAt set after ArchiveEntity, got nil")
		}
		firstArchivedAt := *archived.ArchivedAt

		// Archiving an already-archived entity is a no-op: the
		// WHERE archived_at IS NULL guard means the second call matches zero
		// rows and archived_at does not move forward.
		if err := q.ArchiveEntity(ctx, created.Uuid); err != nil {
			t.Fatalf("ArchiveEntity (second call, no-op): %v", err)
		}
		reArchived, err := q.GetEntityByID(ctx, created.ID)
		if err != nil {
			t.Fatalf("GetEntityByID after second archive: %v", err)
		}
		if reArchived.ArchivedAt == nil || !reArchived.ArchivedAt.Equal(firstArchivedAt) {
			t.Fatalf("expected ArchiveEntity no-op to leave ArchivedAt=%v unchanged, got %v", firstArchivedAt, reArchived.ArchivedAt)
		}

		if err := q.UnarchiveEntity(ctx, created.Uuid); err != nil {
			t.Fatalf("UnarchiveEntity: %v", err)
		}
		unarchived, err := q.GetEntityByID(ctx, created.ID)
		if err != nil {
			t.Fatalf("GetEntityByID after unarchive: %v", err)
		}
		if unarchived.ArchivedAt != nil {
			t.Fatalf("expected ArchivedAt nil after UnarchiveEntity, got %v", unarchived.ArchivedAt)
		}

		// Unarchiving an already-unarchived entity is a no-op too (the
		// WHERE archived_at IS NOT NULL guard matches zero rows).
		if err := q.UnarchiveEntity(ctx, created.Uuid); err != nil {
			t.Fatalf("UnarchiveEntity (second call, no-op): %v", err)
		}
		reUnarchived, err := q.GetEntityByID(ctx, created.ID)
		if err != nil {
			t.Fatalf("GetEntityByID after second unarchive: %v", err)
		}
		if reUnarchived.ArchivedAt != nil {
			t.Fatalf("expected ArchivedAt to stay nil after no-op UnarchiveEntity, got %v", reUnarchived.ArchivedAt)
		}
	})
}
