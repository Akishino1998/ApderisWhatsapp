CREATE TABLE gateway.browser_config (
    application_id uuid PRIMARY KEY REFERENCES gateway.applications(id),
    public_key bytea NOT NULL CHECK (octet_length(public_key) = 32),
    introspection_url text,
    origins text[] NOT NULL CHECK (cardinality(origins) > 0)
);
CREATE TABLE gateway.permission_versions (
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    user_ref text NOT NULL,
    min_version bigint NOT NULL CHECK (min_version > 0),
    PRIMARY KEY (application_id, tenant_id, user_ref),
    FOREIGN KEY (application_id, tenant_id) REFERENCES gateway.tenants(application_id, id)
);
CREATE TABLE gateway.realtime_tickets (
    token_hash bytea PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    claims jsonb NOT NULL,
    expires_at timestamptz NOT NULL,
    FOREIGN KEY (application_id, tenant_id, account_id)
        REFERENCES gateway.accounts(application_id, tenant_id, id)
);
ALTER TABLE gateway.permission_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE gateway.browser_config ENABLE ROW LEVEL SECURITY;
CREATE POLICY browser_config_scope ON gateway.browser_config
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
CREATE POLICY permission_scope ON gateway.permission_versions
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
ALTER TABLE gateway.realtime_tickets ENABLE ROW LEVEL SECURITY;
CREATE POLICY ticket_scope ON gateway.realtime_tickets
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
