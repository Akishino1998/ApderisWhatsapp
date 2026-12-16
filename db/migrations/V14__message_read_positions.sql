ALTER TABLE gateway.messages ADD CONSTRAINT message_scope_id_unique
    UNIQUE(application_id,tenant_id,account_id,id);
CREATE TABLE gateway.message_views (
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    message_id uuid NOT NULL,
    user_ref text NOT NULL,
    viewed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(application_id,tenant_id,account_id,message_id,user_ref),
    FOREIGN KEY(application_id,tenant_id,account_id,message_id)
        REFERENCES gateway.messages(application_id,tenant_id,account_id,id)
);
CREATE TABLE gateway.read_jobs (
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    message_id uuid NOT NULL,
    claims jsonb NOT NULL,
    attempts integer NOT NULL DEFAULT 0,
    available_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    done boolean NOT NULL DEFAULT false,
    PRIMARY KEY(application_id,tenant_id,account_id,message_id),
    FOREIGN KEY(application_id,tenant_id,account_id,message_id)
        REFERENCES gateway.messages(application_id,tenant_id,account_id,id)
);
ALTER TABLE gateway.message_views ENABLE ROW LEVEL SECURITY;
ALTER TABLE gateway.read_jobs ENABLE ROW LEVEL SECURITY;
CREATE POLICY view_scope ON gateway.message_views
    USING (application_id=nullif(current_setting('gateway.application_id',true),'')::uuid)
    WITH CHECK (application_id=nullif(current_setting('gateway.application_id',true),'')::uuid);
CREATE POLICY read_job_scope ON gateway.read_jobs
    USING (application_id=nullif(current_setting('gateway.application_id',true),'')::uuid)
    WITH CHECK (application_id=nullif(current_setting('gateway.application_id',true),'')::uuid);
