-- Business audit log (separate from application logs).
--
-- * Append-only: UPDATE, DELETE and TRUNCATE are rejected by triggers.
-- * No foreign keys: audit history must survive changes to the audited rows.
-- * metadata must never contain passwords, tokens, reset links or other secrets,
--   and should reference entities by ID rather than copying personal data.
-- * Audit-log retention is not yet specified; any future purge requires an
--   explicit migration that changes these triggers.

CREATE TABLE audit_logs (
    id              bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    occurred_at     timestamptz NOT NULL DEFAULT now(),
    actor_type      text        NOT NULL,
    actor_admin_id  uuid,
    actor_user_id   uuid,
    -- Tenant the event belongs to (owning Admin); NULL for platform-level events.
    tenant_admin_id uuid,
    action          text        NOT NULL,
    target_type     text,
    target_id       text,
    outcome         text        NOT NULL,
    request_id      text,
    ip_address      inet,
    user_agent      text,
    metadata        jsonb       NOT NULL DEFAULT '{}'::jsonb,

    CONSTRAINT audit_logs_actor_type_check CHECK (actor_type IN ('SUPER_ADMIN', 'ADMIN', 'USER', 'SYSTEM', 'ANONYMOUS')),
    CONSTRAINT audit_logs_actor_fields CHECK (
        (actor_type IN ('SUPER_ADMIN', 'ADMIN') AND actor_admin_id IS NOT NULL AND actor_user_id IS NULL)
        OR (actor_type = 'USER' AND actor_user_id IS NOT NULL AND actor_admin_id IS NULL)
        OR (actor_type IN ('SYSTEM', 'ANONYMOUS') AND actor_admin_id IS NULL AND actor_user_id IS NULL)
    ),
    CONSTRAINT audit_logs_outcome_check CHECK (outcome IN ('SUCCESS', 'FAILURE')),
    CONSTRAINT audit_logs_action_format CHECK (action ~ '^[a-z][a-z0-9_.]{2,99}$'),
    CONSTRAINT audit_logs_metadata_object CHECK (jsonb_typeof(metadata) = 'object')
);

CREATE INDEX audit_logs_tenant_time_idx ON audit_logs (tenant_admin_id, occurred_at DESC);
CREATE INDEX audit_logs_action_time_idx ON audit_logs (action, occurred_at DESC);
CREATE INDEX audit_logs_actor_admin_idx ON audit_logs (actor_admin_id, occurred_at DESC) WHERE actor_admin_id IS NOT NULL;
CREATE INDEX audit_logs_actor_user_idx ON audit_logs (actor_user_id, occurred_at DESC) WHERE actor_user_id IS NOT NULL;

CREATE FUNCTION audit_logs_append_only() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'audit_logs is append-only'
        USING ERRCODE = 'check_violation', CONSTRAINT = 'audit_logs_append_only';
END;
$$;

CREATE TRIGGER audit_logs_no_update BEFORE UPDATE OR DELETE ON audit_logs
    FOR EACH ROW EXECUTE FUNCTION audit_logs_append_only();
CREATE TRIGGER audit_logs_no_truncate BEFORE TRUNCATE ON audit_logs
    FOR EACH STATEMENT EXECUTE FUNCTION audit_logs_append_only();
