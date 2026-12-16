-- Session state is managed independently from account ownership.
CREATE INDEX accounts_sessions_to_restore ON gateway.accounts(application_id, tenant_id, id)
    WHERE ownership_state = 'active' AND connection_state <> 'logged_out';
