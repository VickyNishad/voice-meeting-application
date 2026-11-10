-- Users. Every User belongs to exactly one Admin.

-- Backs the globally unique, stable public User ID (USR-100001, USR-100002, ...).
-- Sequence values are never reused, even after rollback or deletion.
CREATE SEQUENCE user_public_id_seq START WITH 100001 MINVALUE 100001 NO CYCLE;

CREATE TABLE users (
    id                      uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id                uuid        NOT NULL REFERENCES admins (id) ON DELETE RESTRICT,
    public_user_id          text        NOT NULL DEFAULT ('USR-' || nextval('user_public_id_seq')::text),
    -- NULL only for permanently deleted (anonymised) Users.
    mobile_number           text,
    display_name            text,
    password_hash           text,
    status                  text        NOT NULL DEFAULT 'ACTIVE',
    must_change_password    boolean     NOT NULL DEFAULT true,
    password_changed_at     timestamptz,
    last_login_at           timestamptz,
    created_by_admin_id     uuid        NOT NULL REFERENCES admins (id) ON DELETE RESTRICT,
    deactivated_at          timestamptz,
    deactivated_by_admin_id uuid        REFERENCES admins (id) ON DELETE RESTRICT,
    deleted_at              timestamptz,
    deleted_by_admin_id     uuid        REFERENCES admins (id) ON DELETE RESTRICT,
    created_at              timestamptz NOT NULL DEFAULT now(),
    updated_at              timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT users_public_user_id_key UNIQUE (public_user_id),
    -- Mobile numbers are unique per Admin, not globally.
    CONSTRAINT users_admin_mobile_key UNIQUE (admin_id, mobile_number),
    -- Target for composite foreign keys that enforce tenant consistency.
    CONSTRAINT users_admin_id_id_key UNIQUE (admin_id, id),
    CONSTRAINT users_public_user_id_format CHECK (public_user_id ~ '^USR-[0-9]{6,}$'),
    CONSTRAINT users_status_check CHECK (status IN ('ACTIVE', 'DEACTIVATED', 'DELETED')),
    -- Normalised digits with optional leading '+'. Normalisation happens in the service layer.
    CONSTRAINT users_mobile_format CHECK (mobile_number ~ '^\+?[0-9]{6,15}$'),
    CONSTRAINT users_display_name_length CHECK (display_name IS NULL OR length(display_name) BETWEEN 1 AND 100),
    CONSTRAINT users_live_fields CHECK (
        status = 'DELETED' OR (mobile_number IS NOT NULL AND password_hash IS NOT NULL AND display_name IS NOT NULL)
    ),
    CONSTRAINT users_deleted_fields CHECK (
        (status = 'DELETED') = (deleted_at IS NOT NULL AND deleted_by_admin_id IS NOT NULL)
    ),
    CONSTRAINT users_deleted_anonymised CHECK (
        status <> 'DELETED' OR (mobile_number IS NULL AND password_hash IS NULL)
    ),
    CONSTRAINT users_deactivated_fields CHECK (
        (status = 'DEACTIVATED') = (deactivated_at IS NOT NULL)
    )
);

CREATE INDEX users_admin_status_idx ON users (admin_id, status, created_at DESC);

CREATE TRIGGER users_set_updated_at BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- The public User ID is stable for the lifetime of the account.
CREATE FUNCTION users_protect_identity() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.public_user_id <> OLD.public_user_id THEN
        RAISE EXCEPTION 'public_user_id is immutable' USING ERRCODE = 'check_violation',
            CONSTRAINT = 'users_public_user_id_immutable';
    END IF;
    IF NEW.admin_id <> OLD.admin_id THEN
        RAISE EXCEPTION 'users cannot change owning admin' USING ERRCODE = 'check_violation',
            CONSTRAINT = 'users_admin_id_immutable';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER users_protect_identity BEFORE UPDATE ON users
    FOR EACH ROW EXECUTE FUNCTION users_protect_identity();

-- Audit trail of Admin-initiated User password resets (no self-service recovery exists).
CREATE TABLE user_password_resets (
    id                    uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id              uuid        NOT NULL,
    user_id               uuid        NOT NULL,
    initiated_by_admin_id uuid        NOT NULL REFERENCES admins (id) ON DELETE RESTRICT,
    created_at            timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT user_password_resets_user_fk FOREIGN KEY (admin_id, user_id)
        REFERENCES users (admin_id, id) ON DELETE CASCADE
);

CREATE INDEX user_password_resets_user_idx ON user_password_resets (user_id, created_at DESC);

-- One permanent access link per User. The link is an entry point, never a credential.
CREATE TABLE user_access_links (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id   uuid        NOT NULL,
    user_id    uuid        NOT NULL,
    -- URL-safe random code with at least 128 bits of entropy (22+ base64url chars).
    link_code  text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT user_access_links_user_key UNIQUE (user_id),
    CONSTRAINT user_access_links_code_key UNIQUE (link_code),
    CONSTRAINT user_access_links_code_format CHECK (link_code ~ '^[A-Za-z0-9_-]{22,64}$'),
    CONSTRAINT user_access_links_user_fk FOREIGN KEY (admin_id, user_id)
        REFERENCES users (admin_id, id) ON DELETE CASCADE
);

CREATE FUNCTION users_require_tenant_admin() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    PERFORM assert_tenant_admin(NEW.admin_id, 'users_owner_is_admin');
    RETURN NEW;
END;
$$;

CREATE TRIGGER users_require_tenant_admin BEFORE INSERT ON users
    FOR EACH ROW EXECUTE FUNCTION users_require_tenant_admin();
