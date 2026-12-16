CREATE TABLE gateway.applications (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL UNIQUE CHECK (btrim(name) <> ''),
    key_hash bytea NOT NULL UNIQUE CHECK (octet_length(key_hash) = 32),
    enabled boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE gateway.tenants (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id uuid NOT NULL REFERENCES gateway.applications(id),
    external_id text NOT NULL CHECK (length(external_id) BETWEEN 1 AND 255),
    name text NOT NULL CHECK (length(name) BETWEEN 1 AND 255),
    UNIQUE (application_id, external_id),
    UNIQUE (application_id, id)
);

-- Scope is local to one request transaction, even when pgx reuses the connection.
ALTER TABLE gateway.tenants ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_scope ON gateway.tenants
    USING (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid)
    WITH CHECK (application_id = nullif(current_setting('gateway.application_id', true), '')::uuid);
