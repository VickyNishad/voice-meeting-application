-- Recording retention policies (ADR-0001 §2 and §7).
--
-- * Each Admin explicitly configures retention_days; there is no default.
-- * Rows are immutable versions. Changing the policy supersedes the ACTIVE
--   version and inserts a new one, so meetings and recordings keep a reference
--   to the exact policy that applied to them.
-- * At most one ACTIVE version per Admin.
-- * No legal minimum/maximum is enforced here (pending legal review). The upper
--   bound below is purely technical: it keeps created_at + retention_days within
--   PostgreSQL's timestamp range. Configurable business limits are enforced in the
--   service layer.

CREATE TABLE recording_retention_policies (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id            uuid        NOT NULL REFERENCES admins (id) ON DELETE RESTRICT,
    retention_days      integer     NOT NULL,
    status              text        NOT NULL DEFAULT 'ACTIVE',
    created_by_admin_id uuid        NOT NULL REFERENCES admins (id) ON DELETE RESTRICT,
    created_at          timestamptz NOT NULL DEFAULT now(),
    superseded_at       timestamptz,

    CONSTRAINT recording_retention_policies_admin_id_id_key UNIQUE (admin_id, id),
    CONSTRAINT recording_retention_policies_days_range CHECK (retention_days BETWEEN 1 AND 1000000),
    CONSTRAINT recording_retention_policies_status_check CHECK (status IN ('ACTIVE', 'SUPERSEDED')),
    CONSTRAINT recording_retention_policies_superseded_at CHECK ((status = 'SUPERSEDED') = (superseded_at IS NOT NULL))
);

CREATE UNIQUE INDEX recording_retention_policies_one_active
    ON recording_retention_policies (admin_id) WHERE status = 'ACTIVE';

CREATE FUNCTION retention_policies_before_insert() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    PERFORM assert_tenant_admin(NEW.admin_id, 'recording_retention_policies_owner_is_admin');
    IF NEW.status <> 'ACTIVE' THEN
        RAISE EXCEPTION 'new retention policy versions must be ACTIVE'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'recording_retention_policies_insert_active';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER retention_policies_before_insert BEFORE INSERT ON recording_retention_policies
    FOR EACH ROW EXECUTE FUNCTION retention_policies_before_insert();

-- Versions are immutable; the only permitted change is ACTIVE -> SUPERSEDED.
CREATE FUNCTION retention_policies_before_update() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.admin_id <> OLD.admin_id
       OR NEW.retention_days <> OLD.retention_days
       OR NEW.created_by_admin_id <> OLD.created_by_admin_id
       OR NEW.created_at <> OLD.created_at
       OR NOT (OLD.status = 'ACTIVE' AND NEW.status = 'SUPERSEDED') THEN
        RAISE EXCEPTION 'retention policy versions are immutable except ACTIVE -> SUPERSEDED'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'recording_retention_policies_immutable';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER retention_policies_before_update BEFORE UPDATE ON recording_retention_policies
    FOR EACH ROW EXECUTE FUNCTION retention_policies_before_update();

CREATE FUNCTION retention_policies_forbid_delete() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'retention policy history cannot be deleted'
        USING ERRCODE = 'check_violation', CONSTRAINT = 'recording_retention_policies_no_delete';
END;
$$;

CREATE TRIGGER retention_policies_forbid_delete BEFORE DELETE ON recording_retention_policies
    FOR EACH ROW EXECUTE FUNCTION retention_policies_forbid_delete();
