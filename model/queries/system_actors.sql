-- System actor rows are created only by core_ensure_system_actor, so this
-- file has read queries only.

-- name: GetSystemActorBySlug :one
SELECT sa.entity_id, sa.slug, sa.name, p.entity_id AS personal_profile_id
FROM system_actors sa
JOIN profiles p ON p.holder_id = sa.entity_id AND p.party_id IS NULL
WHERE sa.slug = $1;

-- name: ListSystemActors :many
SELECT sa.entity_id, sa.slug, sa.name, p.entity_id AS personal_profile_id
FROM system_actors sa
JOIN profiles p ON p.holder_id = sa.entity_id AND p.party_id IS NULL
ORDER BY sa.slug;
