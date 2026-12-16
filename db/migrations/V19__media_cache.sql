CREATE TABLE gateway.media_cache (
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    message_id uuid NOT NULL,
    file_id uuid NOT NULL UNIQUE,
    byte_length bigint NOT NULL CHECK (byte_length > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (application_id,tenant_id,account_id,message_id),
    FOREIGN KEY (application_id,tenant_id,account_id,message_id)
        REFERENCES gateway.media_descriptors(application_id,tenant_id,account_id,message_id) ON DELETE CASCADE
);
ALTER TABLE gateway.media_cache ENABLE ROW LEVEL SECURITY;
CREATE POLICY media_cache_scope ON gateway.media_cache
    USING (application_id=nullif(current_setting('gateway.application_id',true),'')::uuid)
    WITH CHECK (application_id=nullif(current_setting('gateway.application_id',true),'')::uuid);
