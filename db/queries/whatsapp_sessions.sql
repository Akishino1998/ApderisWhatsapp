-- name: InsertSessionLink :exec
INSERT INTO gateway.whatsapp_sessions(application_id, tenant_id, account_id, device_jid)
VALUES ($1, $2, $3, $4);

-- name: GetSessionLink :one
SELECT s.device_jid FROM gateway.whatsapp_sessions s
JOIN gateway.accounts a ON a.application_id = s.application_id
    AND a.tenant_id = s.tenant_id AND a.id = s.account_id
WHERE s.application_id = $1 AND s.tenant_id = $2 AND s.account_id = $3
    AND a.ownership_state = 'active';
