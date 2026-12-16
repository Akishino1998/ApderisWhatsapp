-- name: GetPairingReservation :one
SELECT reserved_by, reserved_until FROM gateway.accounts
WHERE application_id = $1 AND tenant_id = $2 AND id = $3
AND ownership_state = 'reserved' AND reserved_until > clock_timestamp();
