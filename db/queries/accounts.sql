-- name: GetReservationRequest :one
SELECT requested_by, account_id FROM gateway.account_reservation_requests
WHERE application_id = $1 AND tenant_id = $2 AND key_hash = $3;

-- name: GetAccount :one
SELECT id, tenant_id, ownership_state, reserved_until, phone_e164
FROM gateway.accounts WHERE application_id = $1 AND tenant_id = $2 AND id = $3;

-- name: DeleteExpiredReservations :exec
DELETE FROM gateway.accounts WHERE application_id = $1 AND tenant_id = $2
AND ownership_state = 'reserved' AND reserved_until <= clock_timestamp();

-- name: CountOccupiedSlots :one
SELECT count(*) FROM gateway.accounts WHERE application_id = $1 AND tenant_id = $2
AND (ownership_state = 'active' OR (ownership_state = 'reserved' AND reserved_until > clock_timestamp()));

-- name: InsertReservation :one
INSERT INTO gateway.accounts(application_id, tenant_id, ownership_state, reserved_by, reserved_until)
VALUES ($1, $2, 'reserved', $3, clock_timestamp() + interval '5 minutes')
RETURNING id, tenant_id, ownership_state, reserved_until, phone_e164;

-- name: InsertReservationRequest :exec
INSERT INTO gateway.account_reservation_requests(application_id, tenant_id, key_hash, requested_by, account_id)
VALUES ($1, $2, $3, $4, $5);

-- name: ActivateReservation :one
UPDATE gateway.accounts AS target SET ownership_state = 'active', phone_e164 = $4,
    activated_at = clock_timestamp(), reserved_until = NULL,
    is_primary = NOT EXISTS (SELECT 1 FROM gateway.accounts a
        WHERE a.application_id = $1 AND a.tenant_id = $2 AND a.is_primary)
WHERE target.application_id = $1 AND target.tenant_id = $2 AND target.id = $3
AND target.ownership_state = 'reserved' AND target.reserved_until > clock_timestamp()
RETURNING target.id, target.tenant_id, target.ownership_state, target.reserved_until, target.phone_e164;

-- name: ListApplications :many
SELECT id FROM gateway.applications ORDER BY id;

-- name: ListExpiredTenants :many
SELECT DISTINCT tenant_id FROM gateway.accounts WHERE application_id = $1
AND ownership_state = 'reserved' AND reserved_until <= clock_timestamp() LIMIT 100;
