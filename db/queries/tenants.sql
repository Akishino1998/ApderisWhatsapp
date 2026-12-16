-- name: Authenticate :one
SELECT id FROM gateway.applications WHERE key_hash = $1 AND enabled;

-- name: SetScope :exec
SELECT set_config('gateway.application_id', $1::text, true);

-- name: UpsertTenant :one
INSERT INTO gateway.tenants (application_id, external_id, name)
VALUES ($1, $2, $3)
ON CONFLICT (application_id, external_id) DO UPDATE SET name = EXCLUDED.name
RETURNING id, external_id, name;

-- name: GetTenant :one
SELECT id, external_id, name FROM gateway.tenants WHERE application_id = $1 AND id = $2;
