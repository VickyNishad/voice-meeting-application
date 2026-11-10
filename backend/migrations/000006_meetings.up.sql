-- Meetings, participants, mute state and PTT events.
-- Composite foreign keys on (admin_id, ...) make cross-tenant references impossible.

CREATE TABLE meetings (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id            uuid        NOT NULL REFERENCES admins (id) ON DELETE RESTRICT,
    -- The retention policy version in force when the meeting started (ADR-0001 §7).
    retention_policy_id uuid        NOT NULL,
    status              text        NOT NULL DEFAULT 'LIVE',
    livekit_room_name   text        NOT NULL,
    max_participants    integer     NOT NULL DEFAULT 300,
    global_mute         boolean     NOT NULL DEFAULT false,
    started_at          timestamptz NOT NULL DEFAULT now(),
    ending_at           timestamptz,
    ended_at            timestamptz,
    end_reason          text,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT meetings_admin_id_id_key UNIQUE (admin_id, id),
    CONSTRAINT meetings_livekit_room_name_key UNIQUE (livekit_room_name),
    CONSTRAINT meetings_retention_policy_fk FOREIGN KEY (admin_id, retention_policy_id)
        REFERENCES recording_retention_policies (admin_id, id) ON DELETE RESTRICT,
    CONSTRAINT meetings_status_check CHECK (status IN ('LIVE', 'ENDING', 'ENDED')),
    CONSTRAINT meetings_max_participants_range CHECK (max_participants BETWEEN 1 AND 300),
    CONSTRAINT meetings_end_reason_check CHECK (end_reason IS NULL OR end_reason IN ('HOST_ENDED', 'SYSTEM_RECOVERY')),
    CONSTRAINT meetings_ending_fields CHECK (status = 'LIVE' OR ending_at IS NOT NULL),
    CONSTRAINT meetings_ended_fields CHECK ((status = 'ENDED') = (ended_at IS NOT NULL AND end_reason IS NOT NULL)),
    CONSTRAINT meetings_time_order CHECK (
        (ending_at IS NULL OR ending_at >= started_at) AND (ended_at IS NULL OR ended_at >= started_at)
    )
);

-- One active meeting per Admin.
CREATE UNIQUE INDEX meetings_one_active_per_admin ON meetings (admin_id) WHERE status IN ('LIVE', 'ENDING');
CREATE INDEX meetings_admin_started_idx ON meetings (admin_id, started_at DESC);

CREATE TRIGGER meetings_set_updated_at BEFORE UPDATE ON meetings
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Retention gate (ADR-0001 §7). Enforced in the database so no code path,
-- including Super Admin paths, can create a meeting without an ACTIVE policy.
-- FOR SHARE blocks while a concurrent transaction is superseding the policy and
-- then re-reads the committed row, so the check cannot race a policy change.
CREATE FUNCTION meetings_before_insert() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_admin_status  text;
    v_policy_status text;
BEGIN
    PERFORM assert_tenant_admin(NEW.admin_id, 'meetings_owner_is_admin');

    SELECT status INTO v_admin_status FROM admins WHERE id = NEW.admin_id;
    IF v_admin_status IS DISTINCT FROM 'ACTIVE' THEN
        RAISE EXCEPTION 'meeting owner must be an ACTIVE admin'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'meetings_owner_active';
    END IF;

    SELECT status INTO v_policy_status
      FROM recording_retention_policies
     WHERE id = NEW.retention_policy_id AND admin_id = NEW.admin_id
       FOR SHARE;
    IF v_policy_status IS DISTINCT FROM 'ACTIVE' THEN
        RAISE EXCEPTION 'an ACTIVE recording retention policy is required to start a meeting'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'meetings_retention_policy_active';
    END IF;

    IF NEW.status <> 'LIVE' THEN
        RAISE EXCEPTION 'meetings must start LIVE'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'meetings_insert_live';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER meetings_before_insert BEFORE INSERT ON meetings
    FOR EACH ROW EXECUTE FUNCTION meetings_before_insert();

-- Ownership, policy and start time are immutable; status only moves forward.
CREATE FUNCTION meetings_before_update() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.admin_id <> OLD.admin_id
       OR NEW.retention_policy_id <> OLD.retention_policy_id
       OR NEW.livekit_room_name <> OLD.livekit_room_name
       OR NEW.started_at <> OLD.started_at THEN
        RAISE EXCEPTION 'meeting identity fields are immutable'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'meetings_identity_immutable';
    END IF;
    IF NEW.status <> OLD.status AND NOT (
           (OLD.status = 'LIVE' AND NEW.status IN ('ENDING', 'ENDED'))
        OR (OLD.status = 'ENDING' AND NEW.status = 'ENDED')
    ) THEN
        RAISE EXCEPTION 'invalid meeting status transition % -> %', OLD.status, NEW.status
            USING ERRCODE = 'check_violation', CONSTRAINT = 'meetings_status_transition';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER meetings_before_update BEFORE UPDATE ON meetings
    FOR EACH ROW EXECUTE FUNCTION meetings_before_update();

-- One row per User connection session (rejoining creates a new row).
-- The Host is the meeting's Admin and is not stored here.
CREATE TABLE meeting_participants (
    id               uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id         uuid        NOT NULL,
    meeting_id       uuid        NOT NULL,
    user_id          uuid        NOT NULL,
    livekit_identity text        NOT NULL,
    joined_at        timestamptz NOT NULL DEFAULT now(),
    left_at          timestamptz,
    leave_reason     text,

    CONSTRAINT meeting_participants_meeting_fk FOREIGN KEY (admin_id, meeting_id)
        REFERENCES meetings (admin_id, id) ON DELETE RESTRICT,
    CONSTRAINT meeting_participants_user_fk FOREIGN KEY (admin_id, user_id)
        REFERENCES users (admin_id, id) ON DELETE RESTRICT,
    CONSTRAINT meeting_participants_meeting_user_id_key UNIQUE (meeting_id, user_id, id),
    CONSTRAINT meeting_participants_leave_reason_check CHECK (
        leave_reason IS NULL OR leave_reason IN ('LEFT', 'DISCONNECTED', 'MEETING_ENDED', 'ACCOUNT_DEACTIVATED', 'ERROR')
    ),
    CONSTRAINT meeting_participants_left_fields CHECK ((left_at IS NULL) = (leave_reason IS NULL)),
    CONSTRAINT meeting_participants_time_order CHECK (left_at IS NULL OR left_at >= joined_at)
);

-- A User has at most one open session per meeting.
CREATE UNIQUE INDEX meeting_participants_one_open_session
    ON meeting_participants (meeting_id, user_id) WHERE left_at IS NULL;
CREATE INDEX meeting_participants_user_idx ON meeting_participants (user_id, joined_at DESC);

-- Current individual mute state (row present = muted by Host). Survives rejoin.
CREATE TABLE meeting_user_mutes (
    meeting_id        uuid        NOT NULL,
    user_id           uuid        NOT NULL,
    admin_id          uuid        NOT NULL,
    muted_by_admin_id uuid        NOT NULL REFERENCES admins (id) ON DELETE RESTRICT,
    muted_at          timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (meeting_id, user_id),
    CONSTRAINT meeting_user_mutes_meeting_fk FOREIGN KEY (admin_id, meeting_id)
        REFERENCES meetings (admin_id, id) ON DELETE CASCADE,
    CONSTRAINT meeting_user_mutes_user_fk FOREIGN KEY (admin_id, user_id)
        REFERENCES users (admin_id, id) ON DELETE CASCADE
);

-- Mute/unmute history (individual and global).
CREATE TABLE participant_mute_events (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id       uuid        NOT NULL,
    meeting_id     uuid        NOT NULL,
    user_id        uuid,
    scope          text        NOT NULL,
    action         text        NOT NULL,
    actor_admin_id uuid        NOT NULL REFERENCES admins (id) ON DELETE RESTRICT,
    created_at     timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT participant_mute_events_meeting_fk FOREIGN KEY (admin_id, meeting_id)
        REFERENCES meetings (admin_id, id) ON DELETE RESTRICT,
    CONSTRAINT participant_mute_events_user_fk FOREIGN KEY (admin_id, user_id)
        REFERENCES users (admin_id, id) ON DELETE RESTRICT,
    CONSTRAINT participant_mute_events_scope_check CHECK (scope IN ('INDIVIDUAL', 'GLOBAL')),
    CONSTRAINT participant_mute_events_action_check CHECK (action IN ('MUTE', 'UNMUTE')),
    CONSTRAINT participant_mute_events_scope_user CHECK ((scope = 'GLOBAL') = (user_id IS NULL))
);

CREATE INDEX participant_mute_events_meeting_idx ON participant_mute_events (meeting_id, created_at);

-- Push-to-Talk segments. Timestamp source (client vs. LiveKit track events) is
-- finalised by the recording PoC; columns are source-agnostic.
CREATE TABLE ptt_events (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id       uuid        NOT NULL,
    meeting_id     uuid        NOT NULL,
    user_id        uuid        NOT NULL,
    participant_id uuid        NOT NULL,
    -- Monotonic per-User sequence from the client; deduplicates retried events.
    client_seq     bigint      NOT NULL,
    started_at     timestamptz NOT NULL,
    ended_at       timestamptz,
    end_reason     text,
    created_at     timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT ptt_events_meeting_fk FOREIGN KEY (admin_id, meeting_id)
        REFERENCES meetings (admin_id, id) ON DELETE RESTRICT,
    CONSTRAINT ptt_events_user_fk FOREIGN KEY (admin_id, user_id)
        REFERENCES users (admin_id, id) ON DELETE RESTRICT,
    CONSTRAINT ptt_events_participant_fk FOREIGN KEY (meeting_id, user_id, participant_id)
        REFERENCES meeting_participants (meeting_id, user_id, id) ON DELETE RESTRICT,
    CONSTRAINT ptt_events_dedup_key UNIQUE (meeting_id, user_id, client_seq),
    CONSTRAINT ptt_events_meeting_user_id_key UNIQUE (meeting_id, user_id, id),
    CONSTRAINT ptt_events_client_seq_check CHECK (client_seq >= 0),
    CONSTRAINT ptt_events_end_reason_check CHECK (
        end_reason IS NULL OR end_reason IN
            ('RELEASED', 'APP_BACKGROUNDED', 'DISCONNECTED', 'ERROR', 'MEETING_ENDED', 'HOST_MUTED', 'GLOBAL_MUTED')
    ),
    CONSTRAINT ptt_events_end_fields CHECK ((ended_at IS NULL) = (end_reason IS NULL)),
    CONSTRAINT ptt_events_time_order CHECK (ended_at IS NULL OR ended_at >= started_at)
);

-- A participant session has at most one open PTT segment.
CREATE UNIQUE INDEX ptt_events_one_open_per_participant ON ptt_events (participant_id) WHERE ended_at IS NULL;
CREATE INDEX ptt_events_meeting_idx ON ptt_events (meeting_id, started_at);
