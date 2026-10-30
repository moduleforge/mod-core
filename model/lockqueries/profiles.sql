-- Row-locking reads, generated into the separate dblock package so that they
-- do not extend the coredb.Querier interface (which sibling modules' test
-- fakes implement in full). Use them inside a transaction: dblock.New(tx).

-- name: GetProfileByEntityIDForUpdate :one
-- Row-locking variant of coredb GetProfileByEntityID for callers serialising a
-- read-modify-write on one profile.
SELECT entity_id, holder_id, party_id, status, source, invited_by_profile_id,
       started_at, ended_at, end_reason, created_at, updated_at
FROM profiles
WHERE entity_id = $1
FOR UPDATE;
