-- name: ListRestorableAccounts :many
SELECT a.tenant_id, a.id FROM gateway.accounts a
JOIN gateway.whatsapp_sessions s ON s.application_id = a.application_id
    AND s.tenant_id = a.tenant_id AND s.account_id = a.id
WHERE a.application_id = $1 AND a.ownership_state = 'active' AND a.connection_state <> 'logged_out';

-- name: ListTenantAccounts :many
SELECT id, ownership_state, connection_state, phone_e164, is_primary
FROM gateway.accounts WHERE application_id=$1 AND tenant_id=$2 AND ownership_state <> 'reserved'
ORDER BY is_primary DESC, activated_at, id;

-- name: SetConnectionState :execrows
UPDATE gateway.accounts SET connection_state = $4
WHERE application_id = $1 AND tenant_id = $2 AND id = $3
AND ownership_state = 'active' AND connection_state <> 'logged_out';

-- name: GetPairableAccount :one
SELECT reserved_by, reserved_until, ownership_state, phone_e164 FROM gateway.accounts
WHERE application_id = $1 AND tenant_id = $2 AND id = $3
AND ((ownership_state = 'reserved' AND reserved_until > clock_timestamp())
    OR (ownership_state = 'active' AND connection_state = 'logged_out'));

-- name: RelinkAccount :execrows
UPDATE gateway.accounts SET connection_state = 'disconnected'
WHERE application_id = $1 AND tenant_id = $2 AND id = $3
AND ownership_state = 'active' AND connection_state = 'logged_out';

-- name: ReplaceSessionLink :exec
INSERT INTO gateway.whatsapp_sessions(application_id, tenant_id, account_id, device_jid)
VALUES ($1, $2, $3, $4)
ON CONFLICT (application_id, tenant_id, account_id)
DO UPDATE SET device_jid = EXCLUDED.device_jid, linked_at = clock_timestamp();
