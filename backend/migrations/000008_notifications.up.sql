-- Push device registrations, in-app notifications and push delivery tracking.
-- In-app read state (notifications.read_at) and push delivery state
-- (notification_deliveries) are tracked separately (Master Prompt §13).

CREATE TABLE device_tokens (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id     uuid        NOT NULL,
    user_id      uuid        NOT NULL,
    platform     text        NOT NULL,
    channel      text        NOT NULL,
    -- FCM/APNs registration token, or the Web Push endpoint URL.
    token        text        NOT NULL,
    -- Web Push only: subscription keys (p256dh, auth).
    web_push_keys jsonb,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    revoked_at   timestamptz,

    CONSTRAINT device_tokens_user_fk FOREIGN KEY (admin_id, user_id)
        REFERENCES users (admin_id, id) ON DELETE CASCADE,
    CONSTRAINT device_tokens_channel_token_key UNIQUE (channel, token),
    CONSTRAINT device_tokens_platform_check CHECK (platform IN ('ANDROID', 'IOS', 'WEB')),
    CONSTRAINT device_tokens_channel_check CHECK (channel IN ('FCM', 'APNS', 'WEB_PUSH')),
    CONSTRAINT device_tokens_web_push_keys CHECK ((channel = 'WEB_PUSH') = (web_push_keys IS NOT NULL)),
    CONSTRAINT device_tokens_token_length CHECK (length(token) BETWEEN 1 AND 4096)
);

CREATE INDEX device_tokens_user_active_idx ON device_tokens (user_id) WHERE revoked_at IS NULL;

CREATE TABLE notifications (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id   uuid        NOT NULL,
    user_id    uuid        NOT NULL,
    type       text        NOT NULL,
    meeting_id uuid,
    title      text        NOT NULL,
    body       text        NOT NULL,
    read_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT notifications_user_fk FOREIGN KEY (admin_id, user_id)
        REFERENCES users (admin_id, id) ON DELETE CASCADE,
    CONSTRAINT notifications_meeting_fk FOREIGN KEY (admin_id, meeting_id)
        REFERENCES meetings (admin_id, id) ON DELETE RESTRICT,
    CONSTRAINT notifications_type_check CHECK (
        type IN ('MEETING_STARTED', 'MEETING_ENDED', 'ACCOUNT_DEACTIVATED', 'ACCOUNT_REACTIVATED')
    ),
    CONSTRAINT notifications_meeting_required CHECK (
        (type IN ('MEETING_STARTED', 'MEETING_ENDED')) = (meeting_id IS NOT NULL)
    ),
    CONSTRAINT notifications_title_length CHECK (length(title) BETWEEN 1 AND 200),
    CONSTRAINT notifications_body_length CHECK (length(body) BETWEEN 1 AND 1000)
);

CREATE INDEX notifications_user_created_idx ON notifications (user_id, created_at DESC);
CREATE INDEX notifications_user_unread_idx ON notifications (user_id) WHERE read_at IS NULL;
-- Drives the 30-day purge job.
CREATE INDEX notifications_created_idx ON notifications (created_at);

CREATE TABLE notification_deliveries (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    notification_id uuid        NOT NULL REFERENCES notifications (id) ON DELETE CASCADE,
    device_token_id uuid        REFERENCES device_tokens (id) ON DELETE SET NULL,
    channel         text        NOT NULL,
    status          text        NOT NULL DEFAULT 'PENDING',
    attempts        integer     NOT NULL DEFAULT 0,
    last_error      text,
    sent_at         timestamptz,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT notification_deliveries_channel_check CHECK (channel IN ('FCM', 'APNS', 'WEB_PUSH')),
    CONSTRAINT notification_deliveries_status_check CHECK (status IN ('PENDING', 'SENT', 'FAILED', 'INVALID_TOKEN')),
    CONSTRAINT notification_deliveries_attempts_check CHECK (attempts >= 0),
    CONSTRAINT notification_deliveries_sent_fields CHECK ((status = 'SENT') = (sent_at IS NOT NULL))
);

CREATE INDEX notification_deliveries_pending_idx ON notification_deliveries (created_at) WHERE status = 'PENDING';
CREATE INDEX notification_deliveries_notification_idx ON notification_deliveries (notification_id);

CREATE TRIGGER notification_deliveries_set_updated_at BEFORE UPDATE ON notification_deliveries
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
