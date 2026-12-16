#!/bin/sh
set -eu
: "${OWAFS_APP_PASSWORD:?Set OWAFS_APP_PASSWORD in .env}"

psql -X -v ON_ERROR_STOP=1 <<'SQL'
SELECT 'CREATE ROLE owafs_app LOGIN'
WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'owafs_app')
\gexec
GRANT USAGE ON SCHEMA gateway TO owafs_app;
GRANT USAGE, CREATE ON SCHEMA whatsmeow TO owafs_app;
GRANT SELECT (id, key_hash, enabled) ON gateway.applications TO owafs_app;
GRANT SELECT, INSERT (application_id, external_id, name), UPDATE (name)
    ON gateway.tenants TO owafs_app;
GRANT SELECT, INSERT (application_id, tenant_id, version, max_accounts, media_bytes,
    message_days, media_days, effective_at, downgrade_deadline)
    ON gateway.entitlements TO owafs_app;
GRANT SELECT, INSERT (application_id, tenant_id, ownership_state, reserved_by, reserved_until),
    UPDATE (ownership_state, phone_e164, activated_at, reserved_until, is_primary, connection_state, archived_at), DELETE
    ON gateway.accounts TO owafs_app;
GRANT SELECT, INSERT (application_id, tenant_id, key_hash, requested_by, account_id)
    ON gateway.account_reservation_requests TO owafs_app;
GRANT SELECT, INSERT (application_id, tenant_id, account_id, device_jid)
    ON gateway.whatsapp_sessions TO owafs_app;
GRANT UPDATE (device_jid, linked_at) ON gateway.whatsapp_sessions TO owafs_app;
GRANT SELECT, INSERT (application_id, tenant_id, entitlement_version, account_id, position, selected_by), DELETE
    ON gateway.account_selections TO owafs_app;
GRANT SELECT, INSERT (application_id, tenant_id, account_id, event_type, actor_ref)
    ON gateway.account_events TO owafs_app;
GRANT SELECT, INSERT, UPDATE ON gateway.browser_config, gateway.permission_versions TO owafs_app;
GRANT SELECT, INSERT, DELETE ON gateway.realtime_tickets TO owafs_app;
GRANT SELECT, INSERT, UPDATE ON gateway.conversations, gateway.messages, gateway.chat_streams TO owafs_app;
GRANT SELECT, INSERT ON gateway.chat_events TO owafs_app;
GRANT SELECT, INSERT, DELETE ON gateway.sync_cursors TO owafs_app;
GRANT SELECT, INSERT, UPDATE ON gateway.webhook_endpoints, gateway.webhook_deliveries TO owafs_app;
GRANT SELECT, INSERT, UPDATE ON gateway.message_receipts TO owafs_app;
GRANT SELECT, INSERT ON gateway.message_views TO owafs_app;
GRANT SELECT, INSERT, UPDATE ON gateway.read_jobs TO owafs_app;
GRANT SELECT, INSERT, DELETE ON gateway.media_descriptors TO owafs_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON gateway.dispatch_config TO owafs_app;
GRANT SELECT, INSERT, DELETE ON gateway.media_cache TO owafs_app;
GRANT SELECT, INSERT, UPDATE ON gateway.message_actions TO owafs_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON gateway.message_reactions TO owafs_app;
SQL

# psql hashes the password on the client. Never pass it as a command argument.
if [ "$(psql -XAtc "SELECT rolpassword IS NULL FROM pg_authid WHERE rolname='owafs_app'")" = t ]; then
    printf '%s\n%s\n' "$OWAFS_APP_PASSWORD" "$OWAFS_APP_PASSWORD" | psql -X -v ON_ERROR_STOP=1 -c '\password owafs_app'
fi
PGPASSWORD="$OWAFS_APP_PASSWORD" psql -X -U owafs_app -v ON_ERROR_STOP=1 -c 'SELECT 1' >/dev/null
