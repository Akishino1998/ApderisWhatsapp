CREATE TABLE gateway.account_selections (
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    entitlement_version bigint NOT NULL,
    account_id uuid NOT NULL,
    position integer NOT NULL CHECK (position >= 0),
    selected_by text NOT NULL CHECK (btrim(selected_by) <> ''),
    PRIMARY KEY (application_id, tenant_id, entitlement_version, account_id),
    UNIQUE (application_id, tenant_id, entitlement_version, position),
    FOREIGN KEY (application_id, tenant_id, entitlement_version)
        REFERENCES gateway.entitlements(application_id, tenant_id, version),
    FOREIGN KEY (application_id, tenant_id, account_id)
        REFERENCES gateway.accounts(application_id, tenant_id, id)
);
CREATE TABLE gateway.account_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    event_type text NOT NULL,
    actor_ref text NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (application_id, tenant_id, account_id)
        REFERENCES gateway.accounts(application_id, tenant_id, id)
);
ALTER TABLE gateway.account_selections ENABLE ROW LEVEL SECURITY;
CREATE POLICY selection_scope ON gateway.account_selections
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
ALTER TABLE gateway.account_events ENABLE ROW LEVEL SECURITY;
CREATE POLICY account_event_scope ON gateway.account_events
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
