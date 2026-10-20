-- name: CreateServiceAccount :one
INSERT INTO service_accounts (entity_id, label, app_id)
VALUES ($1, $2, $3)
RETURNING entity_id, label, app_id, created_at, updated_at;

-- name: GetServiceAccountByEntityID :one
SELECT entity_id, label, app_id, created_at, updated_at
FROM service_accounts
WHERE entity_id = $1;

-- updated_at is maintained by the service_accounts_set_updated_at trigger.
-- name: UpdateServiceAccountLabel :one
UPDATE service_accounts
SET label = $2
WHERE entity_id = $1
RETURNING entity_id, label, app_id, created_at, updated_at;
