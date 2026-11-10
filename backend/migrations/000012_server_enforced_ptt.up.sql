-- ADR-0005: server-enforced Push-to-Talk.
--
-- A ptt_events row is a server-authorised publish lease. Users never hold
-- publish permission outside an open, granted row. The database is the last
-- line of defence (like the retention gate): an open segment cannot be created
-- for a meeting that is not LIVE, a participant session that has ended, a User
-- that is not ACTIVE, an individually muted User, or a globally muted meeting,
-- and every one of those events closes open segments in the same transaction.
--
-- Lock order (prevents grant/mute races): PTT start takes FOR SHARE on
-- meeting → participant → user; every terminating change takes a conflicting
-- lock on one of those rows, so it either waits for the start transaction
-- (which holds its LiveKit grant call inside the transaction) and then closes
-- the new segment, or commits first and makes the start fail validation.
-- Closed segments whose LiveKit revoke is not yet confirmed (revoked_at IS NULL)
-- form the revoke outbox processed by the backend.

-- Split rooms (ADR-0003): livekit_room_name is the LISTEN room; the TALK room is
-- where Users publish. Nullable until the Phase 6 meeting service creates both.
ALTER TABLE meetings
    ADD COLUMN livekit_talk_room_name text,
    ADD CONSTRAINT meetings_livekit_talk_room_name_key UNIQUE (livekit_talk_room_name),
    ADD CONSTRAINT meetings_rooms_distinct CHECK (livekit_talk_room_name IS DISTINCT FROM livekit_room_name);

-- clientSeq is monotonic per participant session (a rejoin starts a new session).
ALTER TABLE ptt_events
    DROP CONSTRAINT ptt_events_dedup_key,
    ADD CONSTRAINT ptt_events_participant_seq_key UNIQUE (participant_id, client_seq),
    ADD COLUMN granted_at       timestamptz,
    ADD COLUMN lease_expires_at timestamptz,
    ADD COLUMN revoked_at       timestamptz,
    DROP CONSTRAINT ptt_events_end_reason_check,
    ADD CONSTRAINT ptt_events_end_reason_check CHECK (
        end_reason IS NULL OR end_reason IN
            ('RELEASED', 'APP_BACKGROUNDED', 'DISCONNECTED', 'ERROR', 'MEETING_ENDED', 'HOST_MUTED',
             'GLOBAL_MUTED', 'LEASE_EXPIRED', 'GRANT_FAILED', 'CANCELLED', 'ACCOUNT_DEACTIVATED',
             'SUPERSEDED')
    ),
    ADD CONSTRAINT ptt_events_open_has_lease CHECK (ended_at IS NOT NULL OR lease_expires_at IS NOT NULL),
    ADD CONSTRAINT ptt_events_granted_order CHECK (
        granted_at IS NULL OR (granted_at >= started_at AND (ended_at IS NULL OR ended_at >= granted_at))
    ),
    ADD CONSTRAINT ptt_events_revoked_after_end CHECK (revoked_at IS NULL OR (ended_at IS NOT NULL AND revoked_at >= ended_at));

CREATE INDEX ptt_events_open_lease_idx ON ptt_events (lease_expires_at) WHERE ended_at IS NULL;
CREATE INDEX ptt_events_revoke_outbox_idx ON ptt_events (ended_at) WHERE ended_at IS NOT NULL AND revoked_at IS NULL;

-- Validation of a new open segment (ADR-0005 §2).
CREATE FUNCTION ptt_events_before_insert() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE
    v_meeting_status text;
    v_global_mute    boolean;
    v_left_at        timestamptz;
    v_user_status    text;
BEGIN
    IF NEW.ended_at IS NOT NULL THEN
        RETURN NEW; -- tombstone (e.g. CANCELLED): never grants anything
    END IF;

    SELECT status, global_mute INTO v_meeting_status, v_global_mute
      FROM meetings WHERE id = NEW.meeting_id AND admin_id = NEW.admin_id FOR SHARE;
    IF v_meeting_status IS DISTINCT FROM 'LIVE' THEN
        RAISE EXCEPTION 'PTT requires a LIVE meeting'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'ptt_meeting_live';
    END IF;

    SELECT left_at INTO v_left_at FROM meeting_participants
     WHERE id = NEW.participant_id AND meeting_id = NEW.meeting_id AND user_id = NEW.user_id FOR SHARE;
    IF NOT FOUND OR v_left_at IS NOT NULL THEN
        RAISE EXCEPTION 'PTT requires an open participant session'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'ptt_participant_open';
    END IF;

    SELECT status INTO v_user_status FROM users WHERE id = NEW.user_id AND admin_id = NEW.admin_id FOR SHARE;
    IF v_user_status IS DISTINCT FROM 'ACTIVE' THEN
        RAISE EXCEPTION 'PTT requires an ACTIVE user'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'ptt_user_active';
    END IF;

    IF v_global_mute THEN
        RAISE EXCEPTION 'meeting is globally muted'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'ptt_not_global_muted';
    END IF;

    IF EXISTS (SELECT 1 FROM meeting_user_mutes WHERE meeting_id = NEW.meeting_id AND user_id = NEW.user_id) THEN
        RAISE EXCEPTION 'user is muted by the Host'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'ptt_not_muted';
    END IF;

    IF NEW.lease_expires_at IS NULL OR NEW.lease_expires_at <= NEW.started_at THEN
        RAISE EXCEPTION 'open PTT segment needs a future lease expiry'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'ptt_events_open_has_lease';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER ptt_events_before_insert BEFORE INSERT ON ptt_events
    FOR EACH ROW EXECUTE FUNCTION ptt_events_before_insert();

-- Ended segments are final: no reopening, no rewriting of authoritative times.
CREATE FUNCTION ptt_events_before_update() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.ended_at IS NOT NULL AND (
         NEW.ended_at IS DISTINCT FROM OLD.ended_at OR NEW.end_reason IS DISTINCT FROM OLD.end_reason
      OR NEW.granted_at IS DISTINCT FROM OLD.granted_at OR NEW.lease_expires_at IS DISTINCT FROM OLD.lease_expires_at) THEN
        RAISE EXCEPTION 'ended PTT segment is immutable'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'ptt_events_ended_immutable';
    END IF;
    IF OLD.granted_at IS NOT NULL AND NEW.granted_at IS DISTINCT FROM OLD.granted_at THEN
        RAISE EXCEPTION 'granted_at is immutable'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'ptt_events_ended_immutable';
    END IF;
    IF NEW.id <> OLD.id OR NEW.participant_id <> OLD.participant_id OR NEW.client_seq <> OLD.client_seq
       OR NEW.started_at <> OLD.started_at OR NEW.user_id <> OLD.user_id OR NEW.meeting_id <> OLD.meeting_id THEN
        RAISE EXCEPTION 'PTT segment identity is immutable'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'ptt_events_ended_immutable';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER ptt_events_before_update BEFORE UPDATE ON ptt_events
    FOR EACH ROW EXECUTE FUNCTION ptt_events_before_update();

-- Terminating events close open segments in the same transaction.
CREATE FUNCTION ptt_close_open(p_meeting uuid, p_user uuid, p_participant uuid, p_reason text) RETURNS void
LANGUAGE sql AS $$
    UPDATE ptt_events SET ended_at = clock_timestamp(), end_reason = p_reason
     WHERE ended_at IS NULL
       AND (p_meeting IS NULL OR meeting_id = p_meeting)
       AND (p_user IS NULL OR user_id = p_user)
       AND (p_participant IS NULL OR participant_id = p_participant);
$$;

CREATE FUNCTION ptt_on_user_muted() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    -- Conflicts with the FOR SHARE taken by a concurrent PTT start.
    PERFORM 1 FROM users WHERE id = NEW.user_id FOR NO KEY UPDATE;
    PERFORM ptt_close_open(NEW.meeting_id, NEW.user_id, NULL, 'HOST_MUTED');
    RETURN NEW;
END;
$$;

CREATE TRIGGER meeting_user_mutes_close_ptt AFTER INSERT ON meeting_user_mutes
    FOR EACH ROW EXECUTE FUNCTION ptt_on_user_muted();

CREATE FUNCTION ptt_on_meeting_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status = 'LIVE' AND NEW.status <> 'LIVE' THEN
        PERFORM ptt_close_open(NEW.id, NULL, NULL, 'MEETING_ENDED');
    ELSIF NEW.global_mute AND NOT OLD.global_mute THEN
        PERFORM ptt_close_open(NEW.id, NULL, NULL, 'GLOBAL_MUTED');
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER meetings_close_ptt AFTER UPDATE OF status, global_mute ON meetings
    FOR EACH ROW EXECUTE FUNCTION ptt_on_meeting_change();

CREATE FUNCTION ptt_on_participant_left() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.left_at IS NULL AND NEW.left_at IS NOT NULL THEN
        PERFORM ptt_close_open(NULL, NULL, NEW.id,
            CASE NEW.leave_reason
                WHEN 'MEETING_ENDED' THEN 'MEETING_ENDED'
                WHEN 'ACCOUNT_DEACTIVATED' THEN 'ACCOUNT_DEACTIVATED'
                ELSE 'DISCONNECTED'
            END);
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER meeting_participants_close_ptt AFTER UPDATE OF left_at ON meeting_participants
    FOR EACH ROW EXECUTE FUNCTION ptt_on_participant_left();

CREATE FUNCTION ptt_on_user_status() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.status = 'ACTIVE' AND NEW.status <> 'ACTIVE' THEN
        PERFORM ptt_close_open(NULL, NEW.id, NULL, 'ACCOUNT_DEACTIVATED');
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER users_close_ptt AFTER UPDATE OF status ON users
    FOR EACH ROW EXECUTE FUNCTION ptt_on_user_status();
