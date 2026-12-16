CREATE TABLE gateway.conversations (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    chat_jid text NOT NULL,
    is_group boolean NOT NULL,
    last_message_at timestamptz NOT NULL,
    UNIQUE (application_id, tenant_id, account_id, chat_jid),
    UNIQUE (application_id, tenant_id, account_id, id),
    FOREIGN KEY (application_id, tenant_id, account_id)
        REFERENCES gateway.accounts(application_id, tenant_id, id)
);
CREATE TABLE gateway.messages (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    conversation_id uuid NOT NULL,
    wa_id text NOT NULL,
    sender_ref text NOT NULL,
    direction text NOT NULL CHECK (direction IN ('inbound','outbound')),
    source text NOT NULL CHECK (source IN ('whatsapp','apderis')),
    actor_ref text,
    permission_version bigint,
    auth_claims jsonb,
    body text NOT NULL,
    business_at timestamptz NOT NULL,
    status text NOT NULL CHECK (status IN ('queued','sending','unknown','sent','failed','cancelled','expired','received')),
    key_hash bytea,
    payload_hash bytea,
    expires_at timestamptz,
    started_at timestamptz,
    UNIQUE (application_id, tenant_id, account_id, conversation_id, wa_id, sender_ref),
    FOREIGN KEY (application_id, tenant_id, account_id, conversation_id)
        REFERENCES gateway.conversations(application_id, tenant_id, account_id, id)
);
CREATE UNIQUE INDEX message_idempotency ON gateway.messages(application_id, tenant_id, account_id, actor_ref, key_hash)
    WHERE key_hash IS NOT NULL;
CREATE INDEX message_history ON gateway.messages(application_id, tenant_id, account_id, conversation_id, business_at DESC, id DESC);
CREATE INDEX message_queue ON gateway.messages(application_id, tenant_id, account_id, business_at)
    WHERE status IN ('queued','sending');
CREATE TABLE gateway.chat_streams (
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    next_seq bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (application_id, tenant_id, account_id),
    FOREIGN KEY (application_id, tenant_id, account_id)
        REFERENCES gateway.accounts(application_id, tenant_id, id)
);
CREATE TABLE gateway.chat_events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    seq bigint NOT NULL,
    event_type text NOT NULL,
    is_group boolean NOT NULL,
    data jsonb NOT NULL,
    occurred_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    UNIQUE (application_id, tenant_id, account_id, seq),
    FOREIGN KEY (application_id, tenant_id, account_id)
        REFERENCES gateway.accounts(application_id, tenant_id, id)
);
CREATE TABLE gateway.sync_cursors (
    token uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    user_ref text NOT NULL,
    permission_version bigint NOT NULL,
    seq bigint NOT NULL,
    expires_at timestamptz NOT NULL DEFAULT clock_timestamp() + interval '24 hours',
    FOREIGN KEY (application_id, tenant_id, account_id)
        REFERENCES gateway.accounts(application_id, tenant_id, id)
);
ALTER TABLE gateway.conversations ENABLE ROW LEVEL SECURITY;
ALTER TABLE gateway.messages ENABLE ROW LEVEL SECURITY;
ALTER TABLE gateway.chat_streams ENABLE ROW LEVEL SECURITY;
ALTER TABLE gateway.chat_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE gateway.sync_cursors ENABLE ROW LEVEL SECURITY;
CREATE POLICY conversation_scope ON gateway.conversations
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
CREATE POLICY message_scope ON gateway.messages
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
CREATE POLICY stream_scope ON gateway.chat_streams
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
CREATE POLICY event_scope ON gateway.chat_events
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
CREATE POLICY cursor_scope ON gateway.sync_cursors
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
