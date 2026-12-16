CREATE TABLE gateway.dispatch_config (
    application_id uuid PRIMARY KEY REFERENCES gateway.applications(id),
    authorization_url text NOT NULL
);
ALTER TABLE gateway.dispatch_config ENABLE ROW LEVEL SECURITY;
CREATE POLICY dispatch_config_scope ON gateway.dispatch_config
    USING (application_id=nullif(current_setting('gateway.application_id',true),'')::uuid)
    WITH CHECK (application_id=nullif(current_setting('gateway.application_id',true),'')::uuid);
ALTER TABLE gateway.messages ADD COLUMN dispatch_ref uuid, ADD COLUMN category text;
ALTER TABLE gateway.messages ADD CONSTRAINT dispatch_category_check
    CHECK ((dispatch_ref IS NULL AND category IS NULL) OR
           (dispatch_ref IS NOT NULL AND category IN ('transaction','invoice','reminder','campaign')));
CREATE UNIQUE INDEX message_dispatch_unique ON gateway.messages(application_id,tenant_id,dispatch_ref)
    WHERE dispatch_ref IS NOT NULL;
