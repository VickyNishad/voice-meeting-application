-- Phase 3 product decisions (ADR-0002).

-- ---------------------------------------------------------------------------
-- ADR-0002 §3/§5: optional email; mobile numbers in E.164 (country code required).
-- ADR-0002 §4: permanent deletion = audited anonymisation with a neutral placeholder.
-- ---------------------------------------------------------------------------
ALTER TABLE users
    ADD COLUMN email citext,
    DROP CONSTRAINT users_mobile_format,
    DROP CONSTRAINT users_deleted_anonymised,
    ADD CONSTRAINT users_mobile_e164 CHECK (mobile_number ~ '^\+[1-9][0-9]{6,14}$'),
    ADD CONSTRAINT users_email_format CHECK (email IS NULL OR (length(email) <= 254 AND email ~ '^[^@\s]+@[^@\s]+\.[^@\s]+$')),
    ADD CONSTRAINT users_deleted_anonymised CHECK (
        status <> 'DELETED'
        OR (mobile_number IS NULL AND password_hash IS NULL AND email IS NULL AND display_name = 'Deleted User')
    );

-- ---------------------------------------------------------------------------
-- ADR-0002 §1: Super Admin may change any Admin's policy; a reason is mandatory
-- when the actor is not the owning Admin.
-- ---------------------------------------------------------------------------
ALTER TABLE recording_retention_policies
    ADD COLUMN change_reason text,
    ADD CONSTRAINT recording_retention_policies_reason_length CHECK (
        change_reason IS NULL OR length(change_reason) BETWEEN 3 AND 500
    ),
    ADD CONSTRAINT recording_retention_policies_reason_required CHECK (
        created_by_admin_id = admin_id OR change_reason IS NOT NULL
    );

-- created_by_admin_id/change_reason are part of the immutable version.
CREATE OR REPLACE FUNCTION retention_policies_before_update() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.admin_id <> OLD.admin_id
       OR NEW.retention_days <> OLD.retention_days
       OR NEW.created_by_admin_id <> OLD.created_by_admin_id
       OR NEW.change_reason IS DISTINCT FROM OLD.change_reason
       OR NEW.created_at <> OLD.created_at
       OR NOT (OLD.status = 'ACTIVE' AND NEW.status = 'SUPERSEDED') THEN
        RAISE EXCEPTION 'retention policy versions are immutable except ACTIVE -> SUPERSEDED'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'recording_retention_policies_immutable';
    END IF;
    RETURN NEW;
END;
$$;

-- ---------------------------------------------------------------------------
-- ADR-0002 §4: recording deletion reasons and storage-deletion tracking.
-- A row is marked DELETED first (access stops immediately); the object is then
-- removed from storage and storage_deleted_at is set. Rows with
-- status='DELETED' AND storage_deleted_at IS NULL are retried by a worker.
-- ---------------------------------------------------------------------------
ALTER TABLE recordings
    ADD COLUMN storage_deleted_at timestamptz,
    ADD COLUMN deletion_note text,
    DROP CONSTRAINT recordings_deletion_reason_check,
    DROP CONSTRAINT recordings_manual_deletion_actor,
    ADD CONSTRAINT recordings_deletion_reason_check CHECK (
        deletion_reason IS NULL OR deletion_reason IN ('MANUAL', 'RETENTION_EXPIRED', 'USER_DELETION', 'LEGAL_REQUEST')
    ),
    ADD CONSTRAINT recordings_deletion_actor CHECK (
        deletion_reason IS NULL OR deletion_reason = 'RETENTION_EXPIRED' OR deleted_by_admin_id IS NOT NULL
    ),
    ADD CONSTRAINT recordings_legal_request_note CHECK (
        deletion_reason IS DISTINCT FROM 'LEGAL_REQUEST' OR deletion_note IS NOT NULL
    ),
    ADD CONSTRAINT recordings_storage_deleted_only_when_deleted CHECK (
        storage_deleted_at IS NULL OR status = 'DELETED'
    );

CREATE INDEX recordings_storage_purge_idx ON recordings (deleted_at)
    WHERE status = 'DELETED' AND storage_key IS NOT NULL AND storage_deleted_at IS NULL;

-- ---------------------------------------------------------------------------
-- Session revoke reason for permanent deletion.
-- ---------------------------------------------------------------------------
ALTER TABLE sessions
    DROP CONSTRAINT sessions_revoke_reason,
    ADD CONSTRAINT sessions_revoke_reason CHECK (
        revoke_reason IS NULL OR revoke_reason IN
            ('LOGOUT', 'ROTATED', 'REUSE_DETECTED', 'ACCOUNT_DEACTIVATED', 'ACCOUNT_DELETED',
             'PASSWORD_CHANGED', 'PASSWORD_RESET', 'ADMIN_ACTION')
    );

-- ---------------------------------------------------------------------------
-- ADR-0002 §1: in-app notifications for Admins (e.g. Super Admin changed your
-- retention policy). Separate from User notifications (different recipients,
-- no push channel, no 30-day rule specified).
-- ---------------------------------------------------------------------------
CREATE TABLE admin_notifications (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id   uuid        NOT NULL REFERENCES admins (id) ON DELETE CASCADE,
    type       text        NOT NULL,
    title      text        NOT NULL,
    body       text        NOT NULL,
    metadata   jsonb       NOT NULL DEFAULT '{}'::jsonb,
    read_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT admin_notifications_type_check CHECK (type IN ('RETENTION_POLICY_CHANGED_BY_SUPER_ADMIN')),
    CONSTRAINT admin_notifications_title_length CHECK (length(title) BETWEEN 1 AND 200),
    CONSTRAINT admin_notifications_body_length CHECK (length(body) BETWEEN 1 AND 1000),
    CONSTRAINT admin_notifications_metadata_object CHECK (jsonb_typeof(metadata) = 'object')
);

CREATE INDEX admin_notifications_admin_created_idx ON admin_notifications (admin_id, created_at DESC);
