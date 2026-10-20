-- name: CreatePrincipal :one
INSERT INTO principals (entity_id)
VALUES ($1)
RETURNING entity_id, disabled_at, disabled_reason, created_at, updated_at;

-- name: GetPrincipalByEntityID :one
SELECT entity_id, disabled_at, disabled_reason, created_at, updated_at
FROM principals
WHERE entity_id = $1;

-- name: SetPrincipalDisabled :one
UPDATE principals
SET disabled_at = now(),
    disabled_reason = sqlc.narg(disabled_reason)
WHERE entity_id = sqlc.arg(entity_id)
RETURNING entity_id, disabled_at, disabled_reason, created_at, updated_at;

-- name: ClearPrincipalDisabled :one
UPDATE principals
SET disabled_at = NULL,
    disabled_reason = NULL
WHERE entity_id = $1
RETURNING entity_id, disabled_at, disabled_reason, created_at, updated_at;
