CREATE TABLE gateway.entitlements (
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    version bigint NOT NULL CHECK (version >= 0),
    max_accounts integer NOT NULL CHECK (max_accounts >= 1),
    media_bytes bigint CHECK (media_bytes >= 0),
    message_days integer CHECK (message_days >= 1),
    media_days integer CHECK (media_days >= 1),
    effective_at timestamptz NOT NULL,
    downgrade_deadline timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (downgrade_deadline IS NULL OR downgrade_deadline >= effective_at + interval '72 hours'),
    PRIMARY KEY (application_id, tenant_id, version),
    FOREIGN KEY (application_id, tenant_id) REFERENCES gateway.tenants(application_id, id)
);

CREATE TABLE gateway.accounts (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id uuid NOT NULL,
    tenant_id uuid NOT NULL,
    ownership_state text NOT NULL CHECK (ownership_state IN ('reserved', 'active', 'archived')),
    connection_state text NOT NULL DEFAULT 'disconnected'
        CHECK (connection_state IN ('disconnected', 'connecting', 'connected', 'logged_out')),
    phone_e164 text CHECK (phone_e164 ~ '^\+[1-9][0-9]{1,14}$'),
    is_primary boolean NOT NULL DEFAULT false,
    reserved_by text NOT NULL CHECK (btrim(reserved_by) <> ''),
    reserved_until timestamptz,
    activated_at timestamptz,
    archived_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (application_id, tenant_id, id),
    FOREIGN KEY (application_id, tenant_id) REFERENCES gateway.tenants(application_id, id),
    CHECK ((ownership_state = 'reserved' AND reserved_until IS NOT NULL AND phone_e164 IS NULL
                AND activated_at IS NULL AND archived_at IS NULL AND NOT is_primary)
        OR (ownership_state = 'active' AND reserved_until IS NULL AND phone_e164 IS NOT NULL
                AND activated_at IS NOT NULL AND archived_at IS NULL)
        OR (ownership_state = 'archived' AND reserved_until IS NULL AND phone_e164 IS NOT NULL
                AND activated_at IS NOT NULL AND archived_at IS NOT NULL AND NOT is_primary)),
    CHECK (ownership_state = 'active' OR connection_state = 'disconnected')
);

-- A disconnected active account still owns its number. Archives retain history.
CREATE UNIQUE INDEX accounts_bound_phone ON gateway.accounts(phone_e164)
    WHERE ownership_state = 'active';
CREATE UNIQUE INDEX accounts_primary ON gateway.accounts(application_id, tenant_id)
    WHERE is_primary;
CREATE INDEX accounts_tenant_state ON gateway.accounts(application_id, tenant_id, ownership_state);

ALTER TABLE gateway.entitlements ENABLE ROW LEVEL SECURITY;
CREATE POLICY entitlement_scope ON gateway.entitlements
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
ALTER TABLE gateway.accounts ENABLE ROW LEVEL SECURITY;
CREATE POLICY account_scope ON gateway.accounts
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);

-- Version 0 is the local default. Later versions are supplied by the application.
INSERT INTO gateway.entitlements(application_id, tenant_id, version, max_accounts, effective_at)
SELECT application_id, id, 0, 1, '1970-01-01 00:00:00+00' FROM gateway.tenants;

CREATE FUNCTION gateway.initialize_entitlement() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO gateway.entitlements(application_id, tenant_id, version, max_accounts, effective_at)
    VALUES (NEW.application_id, NEW.id, 0, 1, '1970-01-01 00:00:00+00');
    RETURN NEW;
END;
$$;
CREATE TRIGGER initialize_entitlement AFTER INSERT ON gateway.tenants
    FOR EACH ROW EXECUTE FUNCTION gateway.initialize_entitlement();
