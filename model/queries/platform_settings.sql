-- name: GetPlatformSettings :one
SELECT id, operator_party_id, allow_byo_identity, allow_platform_grants, updated_at
FROM platform_settings
WHERE id = 1;

-- Returns true iff this call set the operator party (set-once arbiter).
-- name: ClaimOperatorParty :one
SELECT core_claim_operator_party(sqlc.arg(party_id)::BIGINT) AS claimed;

-- name: UpdatePlatformFlags :one
UPDATE platform_settings
SET allow_byo_identity = sqlc.arg(allow_byo_identity),
    allow_platform_grants = sqlc.arg(allow_platform_grants)
WHERE id = 1
RETURNING id, operator_party_id, allow_byo_identity, allow_platform_grants, updated_at;
