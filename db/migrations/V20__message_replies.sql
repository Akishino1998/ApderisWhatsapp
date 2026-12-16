ALTER TABLE gateway.messages ADD COLUMN reply_to uuid;
ALTER TABLE gateway.messages ADD CONSTRAINT message_reply_scope
    FOREIGN KEY (application_id,tenant_id,account_id,reply_to)
    REFERENCES gateway.messages(application_id,tenant_id,account_id,id);
