CREATE TABLE gateway.message_actions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    message_id uuid NOT NULL,
    actor_ref text NOT NULL,
    auth_claims jsonb NOT NULL,
    key_hash bytea NOT NULL,
    payload_hash bytea NOT NULL,
    kind text NOT NULL CHECK (kind IN ('edit','revoke','reaction')),
    body text NOT NULL DEFAULT '',
    status text NOT NULL CHECK (status IN ('queued','sending','sent','cancelled','expired','unknown')),
    expires_at timestamptz NOT NULL,
    available_at timestamptz NOT NULL DEFAULT now(),
    started_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (application_id,tenant_id,account_id,actor_ref,key_hash),
    FOREIGN KEY (application_id,tenant_id,account_id,message_id)
        REFERENCES gateway.messages(application_id,tenant_id,account_id,id)
);
CREATE UNIQUE INDEX one_action_per_account ON gateway.message_actions(application_id,tenant_id,account_id)
    WHERE status='sending';
CREATE INDEX message_action_queue ON gateway.message_actions(application_id,available_at) WHERE status='queued';
CREATE TABLE gateway.message_reactions (
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    message_id uuid NOT NULL,
    reaction text NOT NULL,
    PRIMARY KEY (application_id,tenant_id,account_id,message_id),
    FOREIGN KEY (application_id,tenant_id,account_id,message_id)
        REFERENCES gateway.messages(application_id,tenant_id,account_id,id)
);
ALTER TABLE gateway.message_actions ENABLE ROW LEVEL SECURITY;
ALTER TABLE gateway.message_reactions ENABLE ROW LEVEL SECURITY;
CREATE POLICY action_scope ON gateway.message_actions
    USING (application_id=nullif(current_setting('gateway.application_id',true),'')::uuid)
    WITH CHECK (application_id=nullif(current_setting('gateway.application_id',true),'')::uuid);
CREATE POLICY reaction_scope ON gateway.message_reactions
    USING (application_id=nullif(current_setting('gateway.application_id',true),'')::uuid)
    WITH CHECK (application_id=nullif(current_setting('gateway.application_id',true),'')::uuid);
