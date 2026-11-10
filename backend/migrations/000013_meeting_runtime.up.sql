-- Phase 6: meeting runtime (ADR-0003 split rooms, ADR-0005 PTT).

-- Every meeting has both rooms. Development rows created before Phase 6 get a
-- derived TALK room name (rooms are recreated by the reconciler only for LIVE meetings).
UPDATE meetings SET livekit_talk_room_name = livekit_room_name || '-talk' WHERE livekit_talk_room_name IS NULL;
ALTER TABLE meetings
    ALTER COLUMN livekit_talk_room_name SET NOT NULL,
    -- When both LiveKit rooms were confirmed deleted after the meeting ended
    -- (NULL on an ENDED meeting = the reconciler still has to delete them).
    ADD COLUMN livekit_rooms_closed_at timestamptz;

-- LiveKit identities are per participant session and never reused.
CREATE UNIQUE INDEX meeting_participants_identity_key ON meeting_participants (livekit_identity);

-- The TALK room name is as immutable as the LISTEN room name.
CREATE OR REPLACE FUNCTION meetings_before_update() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.admin_id <> OLD.admin_id
       OR NEW.retention_policy_id <> OLD.retention_policy_id
       OR NEW.livekit_room_name <> OLD.livekit_room_name
       OR NEW.livekit_talk_room_name IS DISTINCT FROM OLD.livekit_talk_room_name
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
