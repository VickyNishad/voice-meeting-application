CREATE OR REPLACE FUNCTION meetings_before_update() RETURNS trigger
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
DROP INDEX IF EXISTS meeting_participants_identity_key;
ALTER TABLE meetings DROP COLUMN IF EXISTS livekit_rooms_closed_at,
    ALTER COLUMN livekit_talk_room_name DROP NOT NULL;
