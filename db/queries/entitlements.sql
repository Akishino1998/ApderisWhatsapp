-- name: LockTenant :one
SELECT id FROM gateway.tenants WHERE application_id = $1 AND id = $2 FOR UPDATE;

-- name: LatestEntitlement :one
SELECT version, max_accounts, media_bytes, message_days, media_days, effective_at, downgrade_deadline
FROM gateway.entitlements
WHERE application_id = $1 AND tenant_id = $2 ORDER BY version DESC LIMIT 1;

-- name: EffectiveEntitlement :one
SELECT version, max_accounts, media_bytes, message_days, media_days, effective_at, downgrade_deadline
FROM gateway.entitlements
WHERE application_id = $1 AND tenant_id = $2 AND effective_at <= clock_timestamp()
ORDER BY version DESC LIMIT 1;

-- name: InsertEntitlement :one
INSERT INTO gateway.entitlements(application_id, tenant_id, version, max_accounts, media_bytes,
    message_days, media_days, effective_at, downgrade_deadline)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8,
    CASE WHEN sqlc.arg('is_downgrade')::boolean
        THEN greatest(now(), $8::timestamptz) + interval '72 hours' ELSE NULL END)
RETURNING version, max_accounts, media_bytes, message_days, media_days, effective_at, downgrade_deadline;
