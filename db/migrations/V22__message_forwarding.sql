ALTER TABLE gateway.messages
    ADD COLUMN forward_from uuid,
    ADD COLUMN forward_revision bigint,
    ADD CONSTRAINT message_forward_scope FOREIGN KEY (application_id,tenant_id,account_id,forward_from)
        REFERENCES gateway.messages(application_id,tenant_id,account_id,id),
    ADD CONSTRAINT message_forward_revision CHECK (
        (forward_from IS NULL AND forward_revision IS NULL) OR
        (forward_from IS NOT NULL AND forward_revision IS NOT NULL)
    );
