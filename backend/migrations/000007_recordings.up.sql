-- Recording metadata. Audio files live in object storage (local FS / S3); only the
-- opaque storage key is stored here and it is never exposed to clients.
--
-- Pipeline tables (egress/recorder jobs, PTT segment composition) are deliberately
-- deferred until the recording PoC selects the final approach (Master Prompt §11).
--
-- Retention (ADR-0001 §7): retention_policy_id, retention_days and expires_at are
-- derived by trigger from the meeting's policy snapshot at insert time and are
-- immutable afterwards, so later policy changes never alter existing expiries.

CREATE TABLE recordings (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id            uuid        NOT NULL,
    meeting_id          uuid        NOT NULL,
    type                text        NOT NULL,
    user_id             uuid,
    ptt_event_id        uuid,
    retention_policy_id uuid        NOT NULL,
    retention_days      integer     NOT NULL,
    status              text        NOT NULL DEFAULT 'PENDING',
    storage_key         text,
    content_type        text,
    duration_ms         bigint,
    size_bytes          bigint,
    started_at          timestamptz,
    ended_at            timestamptz,
    expires_at          timestamptz NOT NULL,
    failure_reason      text,
    deleted_at          timestamptz,
    deleted_by_admin_id uuid        REFERENCES admins (id) ON DELETE RESTRICT,
    deletion_reason     text,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT recordings_meeting_fk FOREIGN KEY (admin_id, meeting_id)
        REFERENCES meetings (admin_id, id) ON DELETE RESTRICT,
    CONSTRAINT recordings_user_fk FOREIGN KEY (admin_id, user_id)
        REFERENCES users (admin_id, id) ON DELETE RESTRICT,
    CONSTRAINT recordings_ptt_event_fk FOREIGN KEY (meeting_id, user_id, ptt_event_id)
        REFERENCES ptt_events (meeting_id, user_id, id) ON DELETE RESTRICT,
    CONSTRAINT recordings_retention_policy_fk FOREIGN KEY (admin_id, retention_policy_id)
        REFERENCES recording_retention_policies (admin_id, id) ON DELETE RESTRICT,
    CONSTRAINT recordings_storage_key_key UNIQUE (storage_key),
    CONSTRAINT recordings_type_check CHECK (type IN ('COMPLETE', 'PTT')),
    CONSTRAINT recordings_ptt_fields CHECK (
        (type = 'PTT' AND user_id IS NOT NULL AND ptt_event_id IS NOT NULL)
        OR (type = 'COMPLETE' AND user_id IS NULL AND ptt_event_id IS NULL)
    ),
    CONSTRAINT recordings_status_check CHECK (status IN ('PENDING', 'PROCESSING', 'COMPLETED', 'FAILED', 'DELETED')),
    CONSTRAINT recordings_completed_fields CHECK (
        status <> 'COMPLETED' OR (storage_key IS NOT NULL AND size_bytes IS NOT NULL AND content_type IS NOT NULL)
    ),
    CONSTRAINT recordings_deletion_reason_check CHECK (
        deletion_reason IS NULL OR deletion_reason IN ('MANUAL', 'RETENTION_EXPIRED')
    ),
    CONSTRAINT recordings_deleted_fields CHECK (
        (status = 'DELETED') = (deleted_at IS NOT NULL AND deletion_reason IS NOT NULL)
    ),
    CONSTRAINT recordings_manual_deletion_actor CHECK (
        deletion_reason IS DISTINCT FROM 'MANUAL' OR deleted_by_admin_id IS NOT NULL
    ),
    CONSTRAINT recordings_non_negative CHECK (
        (duration_ms IS NULL OR duration_ms >= 0) AND (size_bytes IS NULL OR size_bytes >= 0)
    ),
    CONSTRAINT recordings_time_order CHECK (ended_at IS NULL OR started_at IS NULL OR ended_at >= started_at),
    CONSTRAINT recordings_expiry_after_creation CHECK (expires_at > created_at)
);

-- One complete recording per meeting; one recording per PTT segment.
CREATE UNIQUE INDEX recordings_one_complete_per_meeting ON recordings (meeting_id) WHERE type = 'COMPLETE';
CREATE UNIQUE INDEX recordings_one_per_ptt_event ON recordings (ptt_event_id) WHERE type = 'PTT';

CREATE INDEX recordings_admin_created_idx ON recordings (admin_id, created_at DESC);
CREATE INDEX recordings_user_created_idx ON recordings (user_id, created_at DESC) WHERE type = 'PTT';
CREATE INDEX recordings_meeting_idx ON recordings (meeting_id);
-- Drives the retention cleanup job.
CREATE INDEX recordings_expiry_idx ON recordings (expires_at) WHERE status <> 'DELETED';

CREATE TRIGGER recordings_set_updated_at BEFORE UPDATE ON recordings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Derive retention snapshot and expiry from the meeting's policy. Caller-supplied
-- values are overwritten: the database is the single source of truth.
CREATE FUNCTION recordings_before_insert() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_policy_id uuid;
    v_days      integer;
BEGIN
    SELECT m.retention_policy_id, p.retention_days
      INTO v_policy_id, v_days
      FROM meetings m
      JOIN recording_retention_policies p ON p.id = m.retention_policy_id
     WHERE m.id = NEW.meeting_id AND m.admin_id = NEW.admin_id;

    IF NOT FOUND THEN
        RAISE EXCEPTION 'recording meeting % not found for admin %', NEW.meeting_id, NEW.admin_id
            USING ERRCODE = 'foreign_key_violation', CONSTRAINT = 'recordings_meeting_fk';
    END IF;

    NEW.created_at          := COALESCE(NEW.created_at, now());
    NEW.retention_policy_id := v_policy_id;
    NEW.retention_days      := v_days;
    NEW.expires_at          := NEW.created_at + make_interval(days => v_days);
    RETURN NEW;
END;
$$;

CREATE TRIGGER recordings_before_insert BEFORE INSERT ON recordings
    FOR EACH ROW EXECUTE FUNCTION recordings_before_insert();

CREATE FUNCTION recordings_before_update() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.admin_id <> OLD.admin_id
       OR NEW.meeting_id <> OLD.meeting_id
       OR NEW.type <> OLD.type
       OR NEW.user_id IS DISTINCT FROM OLD.user_id
       OR NEW.ptt_event_id IS DISTINCT FROM OLD.ptt_event_id
       OR NEW.created_at <> OLD.created_at THEN
        RAISE EXCEPTION 'recording ownership fields are immutable'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'recordings_identity_immutable';
    END IF;
    IF NEW.retention_policy_id <> OLD.retention_policy_id
       OR NEW.retention_days <> OLD.retention_days
       OR NEW.expires_at <> OLD.expires_at THEN
        RAISE EXCEPTION 'recording retention and expiry are immutable'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'recordings_expiry_immutable';
    END IF;
    IF OLD.status = 'DELETED' AND NEW.status <> 'DELETED' THEN
        RAISE EXCEPTION 'deleted recordings cannot be restored'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'recordings_deleted_terminal';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER recordings_before_update BEFORE UPDATE ON recordings
    FOR EACH ROW EXECUTE FUNCTION recordings_before_update();
