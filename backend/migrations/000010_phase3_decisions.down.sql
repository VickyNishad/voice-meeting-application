DROP TABLE IF EXISTS admin_notifications;

ALTER TABLE sessions
    DROP CONSTRAINT sessions_revoke_reason,
    ADD CONSTRAINT sessions_revoke_reason CHECK (
        revoke_reason IS NULL OR revoke_reason IN
            ('LOGOUT', 'ROTATED', 'REUSE_DETECTED', 'ACCOUNT_DEACTIVATED', 'PASSWORD_CHANGED', 'PASSWORD_RESET', 'ADMIN_ACTION')
    );

DROP INDEX IF EXISTS recordings_storage_purge_idx;
ALTER TABLE recordings
    DROP CONSTRAINT recordings_storage_deleted_only_when_deleted,
    DROP CONSTRAINT recordings_legal_request_note,
    DROP CONSTRAINT recordings_deletion_actor,
    DROP CONSTRAINT recordings_deletion_reason_check,
    DROP COLUMN deletion_note,
    DROP COLUMN storage_deleted_at,
    ADD CONSTRAINT recordings_deletion_reason_check CHECK (
        deletion_reason IS NULL OR deletion_reason IN ('MANUAL', 'RETENTION_EXPIRED')
    ),
    ADD CONSTRAINT recordings_manual_deletion_actor CHECK (
        deletion_reason IS DISTINCT FROM 'MANUAL' OR deleted_by_admin_id IS NOT NULL
    );

CREATE OR REPLACE FUNCTION retention_policies_before_update() RETURNS trigger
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

ALTER TABLE recording_retention_policies
    DROP CONSTRAINT recording_retention_policies_reason_required,
    DROP CONSTRAINT recording_retention_policies_reason_length,
    DROP COLUMN change_reason;

ALTER TABLE users
    DROP CONSTRAINT users_deleted_anonymised,
    DROP CONSTRAINT users_email_format,
    DROP CONSTRAINT users_mobile_e164,
    DROP COLUMN email,
    ADD CONSTRAINT users_mobile_format CHECK (mobile_number ~ '^\+?[0-9]{6,15}$'),
    ADD CONSTRAINT users_deleted_anonymised CHECK (
        status <> 'DELETED' OR (mobile_number IS NULL AND password_hash IS NULL)
    );
