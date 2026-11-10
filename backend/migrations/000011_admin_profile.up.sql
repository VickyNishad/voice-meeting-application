-- Admin profile fields and verified email changes (ADR-0004).

ALTER TABLE admins
    ADD COLUMN display_name      text,
    ADD COLUMN mobile_number     text,
    ADD COLUMN organization_name text;

-- Backfill for rows created before display_name existed (development data only):
-- the username is the only existing human-readable identifier.
UPDATE admins SET display_name = username WHERE display_name IS NULL;

ALTER TABLE admins
    ALTER COLUMN display_name SET NOT NULL,
    ADD CONSTRAINT admins_display_name_length CHECK (length(display_name) BETWEEN 1 AND 100),
    ADD CONSTRAINT admins_mobile_e164 CHECK (mobile_number IS NULL OR mobile_number ~ '^\+[1-9][0-9]{6,14}$'),
    ADD CONSTRAINT admins_organization_name_length CHECK (
        organization_name IS NULL OR length(organization_name) BETWEEN 1 AND 200
    );

-- Pending email changes. The new address takes effect only after the single-use
-- token sent to it is confirmed. Only token hashes are stored.
CREATE TABLE admin_email_changes (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id     uuid        NOT NULL REFERENCES admins (id) ON DELETE CASCADE,
    new_email    citext      NOT NULL,
    token_hash   bytea       NOT NULL,
    expires_at   timestamptz NOT NULL,
    confirmed_at timestamptz,
    cancelled_at timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT admin_email_changes_token_hash_key UNIQUE (token_hash),
    CONSTRAINT admin_email_changes_email_format CHECK (
        length(new_email) <= 254 AND new_email ~ '^[^@\s]+@[^@\s]+\.[^@\s]+$'
    ),
    CONSTRAINT admin_email_changes_expiry CHECK (expires_at > created_at),
    CONSTRAINT admin_email_changes_single_outcome CHECK (confirmed_at IS NULL OR cancelled_at IS NULL)
);

-- At most one open (unconfirmed, uncancelled) change per Admin.
CREATE UNIQUE INDEX admin_email_changes_one_open
    ON admin_email_changes (admin_id) WHERE confirmed_at IS NULL AND cancelled_at IS NULL;
