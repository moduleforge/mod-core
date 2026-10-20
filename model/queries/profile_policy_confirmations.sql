-- name: UpsertProfilePolicyConfirmation :one
INSERT INTO profile_policy_confirmations (profile_id, party_id, confirmed_by_profile_id)
VALUES ($1, $2, $3)
ON CONFLICT (profile_id, party_id) DO UPDATE
SET confirmed_by_profile_id = EXCLUDED.confirmed_by_profile_id,
    confirmed_at = now()
RETURNING profile_id, party_id, confirmed_by_profile_id, confirmed_at;

-- name: GetProfilePolicyConfirmation :one
SELECT profile_id, party_id, confirmed_by_profile_id, confirmed_at
FROM profile_policy_confirmations
WHERE profile_id = $1 AND party_id = $2;

-- name: DeleteProfilePolicyConfirmation :exec
DELETE FROM profile_policy_confirmations
WHERE profile_id = $1 AND party_id = $2;
