-- Entity creation (fundamental_type = 'app') and archival reuse the existing
-- generic entities.sql queries (GetTypeBySlug + CreateEntity to create,
-- ArchiveEntity to archive) — the same pattern every other entity subtype
-- (organization, natural_person, service_account) already follows. Only the
-- apps-table-specific operations are defined here.

-- name: InsertApp :one
INSERT INTO apps (id, slug, name, invite_only)
VALUES ($1, $2, $3, $4)
RETURNING id, slug, name, invite_only;

-- name: GetAppByUUID :one
SELECT
  e.id, e.uuid, a.slug, a.name, a.invite_only, e.created_at, a.updated_at, e.archived_at
FROM apps a
JOIN entities e ON a.id = e.id
WHERE e.uuid = $1;

-- name: GetAppBySlug :one
SELECT
  e.id, e.uuid, a.slug, a.name, a.invite_only, e.created_at, a.updated_at, e.archived_at
FROM apps a
JOIN entities e ON a.id = e.id
WHERE a.slug = $1;

-- name: ListApps :many
SELECT
  e.id, e.uuid, a.slug, a.name, a.invite_only, e.created_at, a.updated_at, e.archived_at
FROM apps a
JOIN entities e ON a.id = e.id
WHERE e.archived_at IS NULL
ORDER BY a.name;

-- name: UpdateApp :exec
UPDATE apps
SET slug = $2, name = $3, invite_only = $4
WHERE id = $1;
