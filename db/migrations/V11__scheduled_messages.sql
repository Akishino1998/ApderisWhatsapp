ALTER TABLE gateway.messages DROP CONSTRAINT messages_status_check;
ALTER TABLE gateway.messages ADD CONSTRAINT messages_status_check
    CHECK (status IN ('scheduled','queued','sending','unknown','sent','failed','cancelled','expired','received'));
ALTER TABLE gateway.messages ADD COLUMN available_at timestamptz NOT NULL DEFAULT clock_timestamp();
CREATE INDEX message_schedule ON gateway.messages(application_id, available_at)
    WHERE status IN ('scheduled','queued');
CREATE UNIQUE INDEX one_send_per_account ON gateway.messages(application_id, tenant_id, account_id)
    WHERE status = 'sending';
