CREATE TABLE gateway.media_descriptors (
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    account_id uuid NOT NULL,
    message_id uuid NOT NULL,
    descriptor bytea NOT NULL,
    byte_length bigint NOT NULL CHECK(byte_length>0),
    PRIMARY KEY(application_id,tenant_id,account_id,message_id),
    FOREIGN KEY(application_id,tenant_id,account_id,message_id)
        REFERENCES gateway.messages(application_id,tenant_id,account_id,id)
);
ALTER TABLE gateway.media_descriptors ENABLE ROW LEVEL SECURITY;
CREATE POLICY media_scope ON gateway.media_descriptors
    USING (application_id=nullif(current_setting('gateway.application_id',true),'')::uuid)
    WITH CHECK (application_id=nullif(current_setting('gateway.application_id',true),'')::uuid);
ALTER TABLE gateway.messages DROP CONSTRAINT messages_content_kind_check;
ALTER TABLE gateway.messages ADD CONSTRAINT messages_content_kind_check
    CHECK (content_kind IN ('text','image','video','document','audio','sticker','location','contact','poll','view_once','ephemeral','revoked','expired'));
