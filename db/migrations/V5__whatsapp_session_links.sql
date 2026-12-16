CREATE SCHEMA whatsmeow;
REVOKE ALL ON SCHEMA whatsmeow FROM PUBLIC;

-- The library owns tables in the whatsmeow schema. This table links a saved
-- device to the gateway account without exposing session keys to business queries.
CREATE TABLE gateway.whatsapp_sessions (
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    device_jid text NOT NULL UNIQUE CHECK (btrim(device_jid) <> ''),
    linked_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (application_id, tenant_id, account_id),
    FOREIGN KEY (application_id, tenant_id, account_id)
        REFERENCES gateway.accounts(application_id, tenant_id, id)
);
ALTER TABLE gateway.whatsapp_sessions ENABLE ROW LEVEL SECURITY;
CREATE POLICY whatsapp_session_scope ON gateway.whatsapp_sessions
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
