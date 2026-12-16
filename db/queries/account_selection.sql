-- name: ListActiveAccounts :many
SELECT id, is_primary FROM gateway.accounts
WHERE application_id = $1 AND tenant_id = $2 AND ownership_state = 'active'
ORDER BY is_primary DESC, activated_at, id;

-- name: ListSelectedAccounts :many
SELECT account_id FROM gateway.account_selections
WHERE application_id = $1 AND tenant_id = $2 AND entitlement_version = $3 ORDER BY position;

-- name: DeleteSelections :exec
DELETE FROM gateway.account_selections WHERE application_id = $1 AND tenant_id = $2 AND entitlement_version = $3;

-- name: InsertSelection :exec
INSERT INTO gateway.account_selections(application_id, tenant_id, entitlement_version, account_id, position, selected_by)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: ListDueDowngrades :many
SELECT e.tenant_id FROM gateway.entitlements e
WHERE e.application_id = $1 AND e.downgrade_deadline <= clock_timestamp()
AND e.version = (SELECT max(e2.version) FROM gateway.entitlements e2
    WHERE e2.application_id = e.application_id AND e2.tenant_id = e.tenant_id
    AND e2.effective_at <= clock_timestamp());

-- name: IsDowngradeOpen :one
SELECT coalesce(downgrade_deadline > clock_timestamp(), false)::boolean AS is_open
FROM gateway.entitlements WHERE application_id = $1 AND tenant_id = $2 AND version = $3;

-- name: ClearPrimary :exec
UPDATE gateway.accounts SET is_primary = false
WHERE application_id = $1 AND tenant_id = $2 AND is_primary;

-- name: SetPrimary :exec
UPDATE gateway.accounts SET is_primary = true
WHERE application_id = $1 AND tenant_id = $2 AND id = $3 AND ownership_state = 'active';

-- name: ArchiveAccount :execrows
UPDATE gateway.accounts SET ownership_state = 'archived', connection_state = 'disconnected',
    archived_at = clock_timestamp(), is_primary = false
WHERE application_id = $1 AND tenant_id = $2 AND id = $3 AND ownership_state = 'active';

-- name: InsertAccountEvent :exec
INSERT INTO gateway.account_events(application_id, tenant_id, account_id, event_type, actor_ref)
VALUES ($1, $2, $3, $4, $5);
