-- Refresh-token sessions for Admins and Users.
-- Only a hash of each refresh token is stored. Tokens rotate on every use; all
-- tokens in a rotation family share family_id so reuse of an old token can
-- revoke the whole family.

CREATE TABLE sessions (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    subject_type   text        NOT NULL,
    admin_id       uuid        REFERENCES admins (id) ON DELETE CASCADE,
    user_id        uuid        REFERENCES users (id) ON DELETE CASCADE,
    family_id      uuid        NOT NULL,
    token_hash     bytea       NOT NULL,
    replaced_by_id uuid        REFERENCES sessions (id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    expires_at     timestamptz NOT NULL,
    last_used_at   timestamptz,
    revoked_at     timestamptz,
    revoke_reason  text,
    user_agent     text,
    ip_address     inet,

    CONSTRAINT sessions_token_hash_key UNIQUE (token_hash),
    CONSTRAINT sessions_subject_type_check CHECK (subject_type IN ('ADMIN', 'USER')),
    CONSTRAINT sessions_subject_fk_check CHECK (
        (subject_type = 'ADMIN' AND admin_id IS NOT NULL AND user_id IS NULL)
        OR (subject_type = 'USER' AND user_id IS NOT NULL AND admin_id IS NULL)
    ),
    CONSTRAINT sessions_expiry CHECK (expires_at > created_at),
    CONSTRAINT sessions_revoke_reason CHECK (
        revoke_reason IS NULL OR revoke_reason IN
            ('LOGOUT', 'ROTATED', 'REUSE_DETECTED', 'ACCOUNT_DEACTIVATED', 'PASSWORD_CHANGED', 'PASSWORD_RESET', 'ADMIN_ACTION')
    ),
    CONSTRAINT sessions_revoked_consistency CHECK ((revoked_at IS NULL) = (revoke_reason IS NULL))
);

CREATE INDEX sessions_admin_active_idx ON sessions (admin_id) WHERE revoked_at IS NULL;
CREATE INDEX sessions_user_active_idx ON sessions (user_id) WHERE revoked_at IS NULL;
CREATE INDEX sessions_family_idx ON sessions (family_id);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);
