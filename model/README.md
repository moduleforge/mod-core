# core-model

Generic entity-identity foundation for the moduleforge platform. This module
holds the goose versioned migrations and sqlc-generated Go queries for the
base entity hierarchy and the identity model
([../docs/architecture/identity-model.md](../docs/architecture/identity-model.md)):

- `entities` (with the immutable `owner_id` and `created_by_profile_id`) and the `types` registry, in
  which every type is paired with an entity (`types.entity_id`; see
  [../docs/architecture/type-entities.md](../docs/architecture/type-entities.md));
- parties: `legal_entities`, `natural_persons` and `organizations`;
- principals: `principals`, `service_accounts` and `system_actors` (the `user` type is seeded here; its
  `users` table belongs to mod-users);
- `profiles`, the only authority subject, and `profile_policy_confirmations`;
- `apps` and the singleton `platform_settings`.

The baseline also enforces the database invariants (owner domain `MF003`, profile invariants `MF004`,
platform settings `MF005`; `MF002` is retired), defines the SQL functions other modules call
(`core_create_entity`, `core_ensure_system_actor`, `is_profile`, `profile_ownership_subject`,
`profile_own_subject`, `core_is_operator_profile`, `core_claim_operator_party`) and seeds the
`anonymous` system actor. `core_is_operator_profile` is false for an ended or suspended profile, for a
profile whose holder is disabled (`principals.disabled_at`) and for the `anonymous` actor's profile. It is extracted from mod-users so that any downstream module can depend on a
stable, shared identity schema without pulling in mod-users application logic.

See [../docs/mf-standards/architecture/db-considerations.md](../docs/mf-standards/architecture/db-considerations.md)
for the rationale behind the Postgres + goose choices.

## Layout

- `migrations/` — goose versioned migration files (`.sql`)
- `queries/` — sqlc query files (`.sql`), one per concept
  - `entities.sql` — `CreateEntity`, `GetEntityByUUID`, `GetEntityByID`, `ArchiveEntity`, `UnarchiveEntity`
  - `types.sql` — `GetTypeBySlug`, `GetTypeByID`, `ListAllTypes`
  - `legal_entities.sql`, `natural_persons.sql`, `organizations.sql` — subtype tables (organization: `CreateOrganization`, `GetOrganizationByEntityID`, `UpdateOrganization`, `UpdateOrganizationTaxIDBlob`)
  - `principals.sql` — `CreatePrincipal`, `GetPrincipalByEntityID`, `SetPrincipalDisabled`, `ClearPrincipalDisabled`
  - `service_accounts.sql` — keyed by `entity_id`; `CreateServiceAccount(entity_id, label, app_id)`
  - `system_actors.sql` — `GetSystemActorBySlug`, `ListSystemActors`
  - `profiles.sql` — `CreateProfile`, `GetProfileByEntityID`, `GetProfileByUUID`, `GetPersonalProfileByHolder`, `ListProfilesByHolder`, `ListProfilesByParty`, `UpdateProfileStatus`, `GetProfileOwnershipSubject`, `GetProfileOwnSubject`, `IsProfile`
  - `platform_settings.sql` — `GetPlatformSettings`, `ClaimOperatorParty`, `UpdatePlatformFlags`
  - `profile_policy_confirmations.sql` — `UpsertProfilePolicyConfirmation`, `GetProfilePolicyConfirmation`, `DeleteProfilePolicyConfirmation`
  - `apps.sql` — `InsertApp`, `UpdateApp`, `GetAppByUUID`, `GetAppBySlug`, `ListApps` (all carry `invite_only`)
  - `field_crypto_keys.sql` — field-encryption key management
- `lockqueries/` — sqlc query files for row-locking reads (`profiles.sql` — `GetProfileByEntityIDForUpdate`), generated into a separate package so `coredb.Querier` does not grow
- `db/` — sqlc-generated Go code (do not edit)
- `dblock/` — sqlc-generated Go code for `lockqueries/` (do not edit)
- `scripts/shadow-db-lint.sh` — ephemeral-Postgres lint runner
- `sqlc.yaml` — sqlc v2 configuration

## Prerequisites

- [goose](https://github.com/pressly/goose) — `go install github.com/pressly/goose/v3/cmd/goose@latest`
- [sqlc](https://docs.sqlc.dev) — `go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.28.0`
- Docker (for `make lint`'s ephemeral shadow Postgres)
- Running Postgres instance (local: `docker compose up -d` from `deploy/local/`)

## Make targets

```
make build            # generate Go from sqlc queries (default)
make gen              # same as build
make verify           # goose file-format validate + sqlc compile
make migrate.new NAME=foo  # create a new migration file
make migrate.up       # apply pending migrations
make migrate.status   # show migration status
make test.integration # apply migrations against DATABASE_URL
make lint             # apply all migrations to an ephemeral Postgres container
make clean            # remove generated Go code
```

All targets default `DATABASE_URL` to `postgresql://core:core@localhost:5432/core?sslmode=disable`.

## Migration file format

Every migration file uses the goose annotation format:

```sql
-- +goose Up

CREATE TABLE example (...);

-- +goose StatementBegin
CREATE FUNCTION example_fn() RETURNS TRIGGER AS $$
BEGIN
  -- multi-statement bodies need StatementBegin/End so goose
  -- treats the function as one statement.
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd
```

Migrations are forward-only: the baseline has no `-- +goose Down` section, and new migrations should not add one.

## Resetting after the baseline collapse

The pre-release migration history (versions 1-17, 99 and 100) was collapsed into the single
`0001_baseline.sql`. goose identifies a migration purely by version number and filename, so a database
that recorded the old versions in `goose_db_version_core` cannot be upgraded in place: it would report the
old versions as applied and skip the new baseline. Drop and recreate any developer or CI database that
applied the old chain, then let the migrations run again from empty. Do not try to roll it back with
`goose down-to`; the old files and their Down sections no longer exist.

The baseline was later rewritten in place, still pre-release, for the identity model; a database created
from the earlier baseline must likewise be dropped and recreated. Seeded `types.id` values follow seed
order and are not a contract: code and tests resolve types by slug, never by id. Rows and foreign keys
that refer to ids from an older database cannot be migrated forward.
