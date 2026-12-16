-- Run against the isolated integration database only. All changes are rolled back.
BEGIN;
DO $$
DECLARE
    app_a uuid;
    app_b uuid;
    tenant_a uuid;
    tenant_b uuid;
BEGIN
    SELECT id INTO STRICT app_a FROM gateway.applications WHERE name = 'test-a';
    SELECT id INTO STRICT app_b FROM gateway.applications WHERE name = 'test-b';
    SELECT id INTO STRICT tenant_a FROM gateway.tenants WHERE application_id = app_a AND external_id = '128';
    SELECT id INTO STRICT tenant_b FROM gateway.tenants WHERE application_id = app_b AND external_id = '128';

    INSERT INTO gateway.accounts(application_id, tenant_id, ownership_state, connection_state,
        phone_e164, is_primary, reserved_by, activated_at)
    VALUES (app_a, tenant_a, 'active', 'disconnected', '+12025550101', true, 'test', now());

    BEGIN
        INSERT INTO gateway.accounts(application_id, tenant_id, ownership_state,
            phone_e164, reserved_by, activated_at)
        VALUES (app_b, tenant_b, 'active', '+12025550101', 'test', now());
        RAISE EXCEPTION 'Duplicate disconnected number was accepted';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO gateway.accounts(application_id, tenant_id, ownership_state, reserved_by, reserved_until)
        VALUES (app_b, tenant_a, 'reserved', 'test', now() + interval '5 minutes');
        RAISE EXCEPTION 'Cross-application account was accepted';
    EXCEPTION WHEN foreign_key_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO gateway.accounts(application_id, tenant_id, ownership_state, reserved_by)
        VALUES (app_a, tenant_a, 'reserved', 'test');
        RAISE EXCEPTION 'Reservation without expiration was accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO gateway.accounts(application_id, tenant_id, ownership_state, connection_state,
            phone_e164, reserved_by, activated_at, archived_at)
        VALUES (app_a, tenant_a, 'archived', 'connected', '+12025550102', 'test', now(), now());
        RAISE EXCEPTION 'Connected archive was accepted';
    EXCEPTION WHEN check_violation THEN NULL;
    END;
    BEGIN
        INSERT INTO gateway.accounts(application_id, tenant_id, ownership_state,
            phone_e164, is_primary, reserved_by, activated_at)
        VALUES (app_a, tenant_a, 'active', '+12025550103', true, 'test', now());
        RAISE EXCEPTION 'Duplicate primary account was accepted';
    EXCEPTION WHEN unique_violation THEN NULL;
    END;
    INSERT INTO gateway.accounts(application_id, tenant_id, ownership_state, reserved_by, reserved_until)
    VALUES (app_a, tenant_a, 'reserved', 'test', now() + interval '5 minutes');
    INSERT INTO gateway.accounts(application_id, tenant_id, ownership_state,
        phone_e164, reserved_by, activated_at, archived_at)
    VALUES (app_a, tenant_a, 'archived', '+12025550104', 'test', now(), now());
END;
$$;
ROLLBACK;
