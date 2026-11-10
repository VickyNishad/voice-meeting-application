DROP TRIGGER IF EXISTS users_close_ptt ON users;
DROP FUNCTION IF EXISTS ptt_on_user_status();
DROP TRIGGER IF EXISTS meeting_participants_close_ptt ON meeting_participants;
DROP FUNCTION IF EXISTS ptt_on_participant_left();
DROP TRIGGER IF EXISTS meetings_close_ptt ON meetings;
DROP FUNCTION IF EXISTS ptt_on_meeting_change();
DROP TRIGGER IF EXISTS meeting_user_mutes_close_ptt ON meeting_user_mutes;
DROP FUNCTION IF EXISTS ptt_on_user_muted();
DROP FUNCTION IF EXISTS ptt_close_open(uuid, uuid, uuid, text);
DROP TRIGGER IF EXISTS ptt_events_before_update ON ptt_events;
DROP FUNCTION IF EXISTS ptt_events_before_update();
DROP TRIGGER IF EXISTS ptt_events_before_insert ON ptt_events;
DROP FUNCTION IF EXISTS ptt_events_before_insert();
DROP INDEX IF EXISTS ptt_events_revoke_outbox_idx;
DROP INDEX IF EXISTS ptt_events_open_lease_idx;

-- Rows using reasons introduced here cannot be represented by the old schema.
DELETE FROM ptt_events WHERE end_reason IN
    ('LEASE_EXPIRED', 'GRANT_FAILED', 'CANCELLED', 'ACCOUNT_DEACTIVATED', 'SUPERSEDED');

ALTER TABLE ptt_events
    DROP CONSTRAINT IF EXISTS ptt_events_revoked_after_end,
    DROP CONSTRAINT IF EXISTS ptt_events_granted_order,
    DROP CONSTRAINT IF EXISTS ptt_events_open_has_lease,
    DROP CONSTRAINT IF EXISTS ptt_events_end_reason_check,
    ADD CONSTRAINT ptt_events_end_reason_check CHECK (
        end_reason IS NULL OR end_reason IN
            ('RELEASED', 'APP_BACKGROUNDED', 'DISCONNECTED', 'ERROR', 'MEETING_ENDED', 'HOST_MUTED', 'GLOBAL_MUTED')
    ),
    DROP COLUMN IF EXISTS revoked_at,
    DROP COLUMN IF EXISTS lease_expires_at,
    DROP COLUMN IF EXISTS granted_at,
    DROP CONSTRAINT IF EXISTS ptt_events_participant_seq_key,
    ADD CONSTRAINT ptt_events_dedup_key UNIQUE (meeting_id, user_id, client_seq);

ALTER TABLE meetings
    DROP CONSTRAINT IF EXISTS meetings_rooms_distinct,
    DROP CONSTRAINT IF EXISTS meetings_livekit_talk_room_name_key,
    DROP COLUMN IF EXISTS livekit_talk_room_name;
