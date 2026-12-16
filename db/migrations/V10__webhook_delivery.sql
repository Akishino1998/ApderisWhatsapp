CREATE TABLE gateway.webhook_endpoints (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id uuid NOT NULL REFERENCES gateway.applications(id),
    url text NOT NULL,
    enabled boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (application_id, id)
);
ALTER TABLE gateway.messages ADD COLUMN revision bigint NOT NULL DEFAULT 1 CHECK (revision > 0);
CREATE UNIQUE INDEX one_enabled_webhook ON gateway.webhook_endpoints(application_id) WHERE enabled;
ALTER TABLE gateway.chat_events ADD UNIQUE (application_id, id);
CREATE TABLE gateway.webhook_deliveries (
    application_id uuid NOT NULL,
    endpoint_id uuid NOT NULL,
    event_id uuid NOT NULL,
    state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','delivering','delivered','dead')),
    attempts integer NOT NULL DEFAULT 0,
    next_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    lease_until timestamptz,
    last_status integer,
    PRIMARY KEY (application_id, endpoint_id, event_id),
    FOREIGN KEY (application_id, endpoint_id) REFERENCES gateway.webhook_endpoints(application_id, id),
    FOREIGN KEY (application_id, event_id) REFERENCES gateway.chat_events(application_id, id)
);
CREATE INDEX webhook_due ON gateway.webhook_deliveries(application_id, next_at)
    WHERE state IN ('queued','delivering');
ALTER TABLE gateway.webhook_endpoints ENABLE ROW LEVEL SECURITY;
ALTER TABLE gateway.webhook_deliveries ENABLE ROW LEVEL SECURITY;
CREATE POLICY endpoint_scope ON gateway.webhook_endpoints
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
CREATE POLICY delivery_scope ON gateway.webhook_deliveries
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
