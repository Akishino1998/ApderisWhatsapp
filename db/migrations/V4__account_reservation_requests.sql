CREATE TABLE gateway.account_reservation_requests (
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    key_hash bytea NOT NULL CHECK (octet_length(key_hash) = 32),
    requested_by text NOT NULL CHECK (length(requested_by) BETWEEN 1 AND 255),
    account_id uuid,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (application_id, tenant_id, key_hash),
    UNIQUE (account_id),
    FOREIGN KEY (application_id, tenant_id) REFERENCES gateway.tenants(application_id, id),
    FOREIGN KEY (application_id, tenant_id, account_id)
        REFERENCES gateway.accounts(application_id, tenant_id, id) ON DELETE SET NULL (account_id)
);

ALTER TABLE gateway.account_reservation_requests ENABLE ROW LEVEL SECURITY;
CREATE POLICY reservation_scope ON gateway.account_reservation_requests
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);

CREATE INDEX accounts_expiring ON gateway.accounts(application_id, tenant_id, reserved_until)
    WHERE ownership_state = 'reserved';
