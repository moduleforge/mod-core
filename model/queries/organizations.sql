-- name: CreateOrganization :one
INSERT INTO organizations (entity_id, legal_name, legal_form, jurisdiction, registration_number, tax_id)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING entity_id, legal_name, legal_form, jurisdiction, registration_number, tax_id, created_at, updated_at;

-- name: GetOrganizationByEntityID :one
SELECT entity_id, legal_name, legal_form, jurisdiction, registration_number, tax_id, created_at, updated_at
FROM organizations
WHERE entity_id = $1;

-- NOTE: pass NULL for tax_id to leave it unchanged; pass an empty bytea
-- to clear it. A non-empty bytea replaces it.
-- name: UpdateOrganization :exec
UPDATE organizations
SET legal_name = $2,
    legal_form = $3,
    jurisdiction = $4,
    registration_number = $5,
    tax_id = COALESCE($6, tax_id)
WHERE entity_id = $1;

-- Re-encrypt-on-read write-back: replaces the stored tax_id blob with a
-- freshly re-encrypted one. The old-tax_id predicate is a compare-and-swap
-- guard, not a lookup condition: it ensures the write only lands if the
-- stored blob is still the one that was read, so a concurrent writer's
-- change is never clobbered.
-- name: UpdateOrganizationTaxIDBlob :execrows
UPDATE organizations
SET tax_id = sqlc.arg(new_tax_id)
WHERE entity_id = sqlc.arg(entity_id) AND tax_id = sqlc.arg(old_tax_id);
