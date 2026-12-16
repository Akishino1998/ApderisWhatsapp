ALTER TABLE gateway.messages ADD UNIQUE (application_id, tenant_id, account_id, id);
CREATE TABLE gateway.message_receipts (
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    message_id uuid NOT NULL,
    recipient_ref text NOT NULL,
    rank integer NOT NULL CHECK (rank IN (1,2)),
    observed_at timestamptz NOT NULL,
    PRIMARY KEY (application_id, tenant_id, account_id, message_id, recipient_ref),
    FOREIGN KEY (application_id, tenant_id, account_id, message_id)
        REFERENCES gateway.messages(application_id, tenant_id, account_id, id),
    FOREIGN KEY (application_id, tenant_id, account_id)
        REFERENCES gateway.accounts(application_id, tenant_id, id)
);
ALTER TABLE gateway.message_receipts ENABLE ROW LEVEL SECURITY;
CREATE POLICY receipt_scope ON gateway.message_receipts
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
