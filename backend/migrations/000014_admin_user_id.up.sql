-- Regular Admins sign in with a system-generated User ID (ADM-100001, ...) and a
-- password only. Email is never used for Admin authentication or recovery and
-- Admins have no email (product decision 2026-11-08). The Super Admin keeps its
-- username + email based authentication unchanged.

CREATE SEQUENCE admin_public_id_seq START WITH 100001;

ALTER TABLE admins ADD COLUMN public_admin_id text;

-- Existing Admins get IDs in creation order.
UPDATE admins a SET public_admin_id = 'ADM-' || nextval('admin_public_id_seq')::text
  FROM (SELECT id FROM admins WHERE role = 'ADMIN' ORDER BY created_at, id) o
 WHERE a.id = o.id;

ALTER TABLE admins
    ADD CONSTRAINT admins_public_admin_id_key UNIQUE (public_admin_id),
    ADD CONSTRAINT admins_public_admin_id_format CHECK (public_admin_id IS NULL OR public_admin_id ~ '^ADM-[0-9]{6,}$'),
    -- Exactly the regular Admins have a User ID.
    ADD CONSTRAINT admins_public_admin_id_role CHECK ((role = 'ADMIN') = (public_admin_id IS NOT NULL));

-- Email: required for the Super Admin only. Existing Admin emails are kept but
-- never used or shown.
ALTER TABLE admins ALTER COLUMN email DROP NOT NULL;
ALTER TABLE admins ADD CONSTRAINT admins_super_admin_email CHECK (role <> 'SUPER_ADMIN' OR email IS NOT NULL);

-- New Admins: assign the next User ID; the internal username (unused for
-- Admin sign-in) mirrors it.
CREATE FUNCTION admins_assign_public_id() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.role = 'ADMIN' AND NEW.public_admin_id IS NULL THEN
        NEW.public_admin_id := 'ADM-' || nextval('admin_public_id_seq')::text;
        IF NEW.username IS NULL OR NEW.username = '' THEN
            NEW.username := NEW.public_admin_id;
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER admins_assign_public_id BEFORE INSERT ON admins
    FOR EACH ROW EXECUTE FUNCTION admins_assign_public_id();

-- The User ID never changes.
CREATE FUNCTION admins_protect_public_id() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.public_admin_id IS DISTINCT FROM OLD.public_admin_id THEN
        RAISE EXCEPTION 'public_admin_id is immutable' USING ERRCODE = 'check_violation',
            CONSTRAINT = 'admins_public_admin_id_immutable';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER admins_protect_public_id BEFORE UPDATE ON admins
    FOR EACH ROW EXECUTE FUNCTION admins_protect_public_id();
