-- Admin accounts (Super Admin and Admin/Host share one table; role distinguishes them).
-- Admin profile fields beyond username/email are an unresolved product decision and are
-- intentionally not modelled yet.

CREATE TABLE admins (
    id                   uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    role                 text        NOT NULL,
    username             citext      NOT NULL,
    email                citext      NOT NULL,
    -- NULL only while an invitation is pending (password not yet created).
    password_hash        text,
    status               text        NOT NULL,
    must_change_password boolean     NOT NULL DEFAULT false,
    password_changed_at  timestamptz,
    last_login_at        timestamptz,
    created_by_admin_id  uuid        REFERENCES admins (id) ON DELETE RESTRICT,
    deactivated_at       timestamptz,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT admins_username_key UNIQUE (username),
    CONSTRAINT admins_email_key UNIQUE (email),
    CONSTRAINT admins_role_check CHECK (role IN ('SUPER_ADMIN', 'ADMIN')),
    CONSTRAINT admins_status_check CHECK (status IN ('PENDING_INVITATION', 'ACTIVE', 'DEACTIVATED')),
    CONSTRAINT admins_username_format CHECK (username ~ '^[A-Za-z0-9._-]{3,64}$'),
    CONSTRAINT admins_email_format CHECK (length(email) <= 254 AND email ~ '^[^@\s]+@[^@\s]+\.[^@\s]+$'),
    CONSTRAINT admins_password_required CHECK (status = 'PENDING_INVITATION' OR password_hash IS NOT NULL),
    CONSTRAINT admins_deactivated_at CHECK ((status = 'DEACTIVATED') = (deactivated_at IS NOT NULL))
);

CREATE TRIGGER admins_set_updated_at BEFORE UPDATE ON admins
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Invitation-based Admin onboarding. Only a hash of the token is stored.
CREATE TABLE admin_invitations (
    id                  uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id            uuid        NOT NULL REFERENCES admins (id) ON DELETE CASCADE,
    token_hash          bytea       NOT NULL,
    created_by_admin_id uuid        NOT NULL REFERENCES admins (id) ON DELETE RESTRICT,
    expires_at          timestamptz NOT NULL,
    accepted_at         timestamptz,
    revoked_at          timestamptz,
    created_at          timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT admin_invitations_token_hash_key UNIQUE (token_hash),
    CONSTRAINT admin_invitations_expiry CHECK (expires_at > created_at),
    CONSTRAINT admin_invitations_single_outcome CHECK (accepted_at IS NULL OR revoked_at IS NULL)
);

-- At most one open (unaccepted, unrevoked) invitation per Admin.
CREATE UNIQUE INDEX admin_invitations_one_open
    ON admin_invitations (admin_id) WHERE accepted_at IS NULL AND revoked_at IS NULL;

-- Admin password resets: email link (token) or Super Admin-initiated (temporary password).
CREATE TABLE admin_password_resets (
    id                    uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id              uuid        NOT NULL REFERENCES admins (id) ON DELETE CASCADE,
    method                text        NOT NULL,
    token_hash            bytea,
    expires_at            timestamptz,
    initiated_by_admin_id uuid        REFERENCES admins (id) ON DELETE RESTRICT,
    used_at               timestamptz,
    created_at            timestamptz NOT NULL DEFAULT now(),

    CONSTRAINT admin_password_resets_token_hash_key UNIQUE (token_hash),
    CONSTRAINT admin_password_resets_method_check CHECK (method IN ('EMAIL_LINK', 'SUPER_ADMIN_RESET')),
    CONSTRAINT admin_password_resets_email_link_fields CHECK (
        (method = 'EMAIL_LINK' AND token_hash IS NOT NULL AND expires_at IS NOT NULL AND initiated_by_admin_id IS NULL)
        OR
        (method = 'SUPER_ADMIN_RESET' AND token_hash IS NULL AND expires_at IS NULL AND initiated_by_admin_id IS NOT NULL)
    )
);

CREATE INDEX admin_password_resets_admin_idx ON admin_password_resets (admin_id, created_at DESC);

-- Tenant-owned rows (Users, retention policies, meetings) must belong to a regular
-- ADMIN account, never to a SUPER_ADMIN. Used by BEFORE INSERT triggers.
CREATE FUNCTION assert_tenant_admin(p_admin_id uuid, p_constraint text) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE
    v_role text;
BEGIN
    SELECT role INTO v_role FROM admins WHERE id = p_admin_id;
    IF v_role IS DISTINCT FROM 'ADMIN' THEN
        RAISE EXCEPTION 'owner % must be an ADMIN account', p_admin_id
            USING ERRCODE = 'check_violation', CONSTRAINT = p_constraint;
    END IF;
END;
$$;

-- Role is fixed at creation: converting an ADMIN that owns Users/meetings into a
-- SUPER_ADMIN (or vice versa) would break tenant ownership invariants.
CREATE FUNCTION admins_protect_role() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.role <> OLD.role THEN
        RAISE EXCEPTION 'admin role is immutable' USING ERRCODE = 'check_violation',
            CONSTRAINT = 'admins_role_immutable';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER admins_protect_role BEFORE UPDATE ON admins
    FOR EACH ROW EXECUTE FUNCTION admins_protect_role();
