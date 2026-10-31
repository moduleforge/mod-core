-- name: CreateProfile :one
INSERT INTO profiles (entity_id, holder_id, party_id, status, source, invited_by_profile_id, started_at)
VALUES (
  sqlc.arg(entity_id),
  sqlc.arg(holder_id),
  sqlc.narg(party_id),
  sqlc.arg(status),
  sqlc.arg(source),
  sqlc.narg(invited_by_profile_id),
  sqlc.narg(started_at)
)
RETURNING entity_id, holder_id, party_id, status, source, invited_by_profile_id,
          started_at, ended_at, end_reason, created_at, updated_at;

-- name: GetProfileByEntityID :one
SELECT entity_id, holder_id, party_id, status, source, invited_by_profile_id,
       started_at, ended_at, end_reason, created_at, updated_at
FROM profiles
WHERE entity_id = $1;

-- name: GetProfileByUUID :one
SELECT p.entity_id, p.holder_id, p.party_id, p.status, p.source, p.invited_by_profile_id,
       p.started_at, p.ended_at, p.end_reason, p.created_at, p.updated_at
FROM profiles p
JOIN entities e ON e.id = p.entity_id
WHERE e.uuid = $1;

-- name: GetPersonalProfileByHolder :one
SELECT entity_id, holder_id, party_id, status, source, invited_by_profile_id,
       started_at, ended_at, end_reason, created_at, updated_at
FROM profiles
WHERE holder_id = $1 AND party_id IS NULL;

-- name: ListProfilesByHolder :many
SELECT entity_id, holder_id, party_id, status, source, invited_by_profile_id,
       started_at, ended_at, end_reason, created_at, updated_at
FROM profiles
WHERE holder_id = $1
ORDER BY entity_id;

-- name: ListProfilesByParty :many
SELECT entity_id, holder_id, party_id, status, source, invited_by_profile_id,
       started_at, ended_at, end_reason, created_at, updated_at
FROM profiles
WHERE party_id = $1
ORDER BY entity_id;

-- started_at is stamped the first time the profile becomes active and never
-- overwritten; ended_at is set exactly when the new status is 'ended' (the
-- profile invariant trigger enforces the same pairing).
-- name: UpdateProfileStatus :one
UPDATE profiles
SET status = sqlc.arg(status),
    started_at = CASE
      WHEN sqlc.arg(status)::TEXT = 'active' AND started_at IS NULL THEN now()
      ELSE started_at
    END,
    ended_at = CASE WHEN sqlc.arg(status)::TEXT = 'ended' THEN now() ELSE NULL END,
    end_reason = CASE WHEN sqlc.arg(status)::TEXT = 'ended' THEN sqlc.narg(end_reason)::TEXT ELSE NULL END
WHERE entity_id = sqlc.arg(entity_id)
RETURNING entity_id, holder_id, party_id, status, source, invited_by_profile_id,
          started_at, ended_at, end_reason, created_at, updated_at;

-- The SQL functions return NULL for "no subject". sqlc cannot infer a
-- function result's nullability, so the subject is re-read through a LEFT JOIN
-- onto entities (the subject is always an entity id), which makes sqlc type the
-- column as nullable (pgtype.Int8).
-- name: GetProfileOwnershipSubject :one
SELECT e.id AS ownership_subject
FROM (SELECT profile_ownership_subject(sqlc.arg(profile_id)::BIGINT) AS subject) s
LEFT JOIN entities e ON e.id = s.subject;

-- name: GetProfileOwnSubject :one
SELECT e.id AS own_subject
FROM (SELECT profile_own_subject(sqlc.arg(profile_id)::BIGINT) AS subject) s
LEFT JOIN entities e ON e.id = s.subject;

-- name: IsProfile :one
SELECT is_profile(sqlc.arg(entity_id)::BIGINT) AS is_profile;
