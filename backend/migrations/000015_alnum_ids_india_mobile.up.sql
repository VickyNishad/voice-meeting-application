-- Product decision 2026-11-10:
--   * sign-in User IDs are letters and digits only: USR-100001 -> USR100001,
--     ADM-100001 -> ADM100001 (same numbers, hyphen removed). Login still accepts
--     the old hyphenated form (normalised in the service layer).
--   * mobile numbers (Users and Admins) must be Indian mobiles: +91 and 10 digits
--     starting with 6-9. Existing rows were checked before this migration (none
--     violated it); if any did, this migration fails instead of altering data.
--
-- The IDs are otherwise immutable: the protecting triggers are disabled only for
-- this one-time conversion, inside the migration's transaction.

-- ---- Users -------------------------------------------------------------------------
ALTER TABLE users DROP CONSTRAINT users_public_user_id_format;
ALTER TABLE users DISABLE TRIGGER users_protect_identity;
UPDATE users SET public_user_id = replace(public_user_id, '-', '') WHERE public_user_id LIKE 'USR-%';
ALTER TABLE users ENABLE TRIGGER users_protect_identity;
ALTER TABLE users ALTER COLUMN public_user_id SET DEFAULT ('USR' || nextval('user_public_id_seq')::text);
ALTER TABLE users ADD CONSTRAINT users_public_user_id_format CHECK (public_user_id ~ '^USR[0-9]{6,}$');

ALTER TABLE users DROP CONSTRAINT users_mobile_e164;
ALTER TABLE users ADD CONSTRAINT users_mobile_india CHECK (mobile_number ~ '^\+91[6-9][0-9]{9}$');

-- ---- Admins ------------------------------------------------------------------------
ALTER TABLE admins DROP CONSTRAINT admins_public_admin_id_format;
ALTER TABLE admins DISABLE TRIGGER admins_protect_public_id;
-- The internal username of a regular Admin mirrors its User ID when it was
-- assigned automatically; keep the two in step.
UPDATE admins
   SET username = CASE WHEN username::text = public_admin_id THEN replace(public_admin_id, '-', '') ELSE username END,
       public_admin_id = replace(public_admin_id, '-', '')
 WHERE public_admin_id LIKE 'ADM-%';
ALTER TABLE admins ENABLE TRIGGER admins_protect_public_id;
ALTER TABLE admins ADD CONSTRAINT admins_public_admin_id_format
    CHECK (public_admin_id IS NULL OR public_admin_id ~ '^ADM[0-9]{6,}$');

CREATE OR REPLACE FUNCTION admins_assign_public_id() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.role = 'ADMIN' AND NEW.public_admin_id IS NULL THEN
        NEW.public_admin_id := 'ADM' || nextval('admin_public_id_seq')::text;
        IF NEW.username IS NULL OR NEW.username = '' THEN
            NEW.username := NEW.public_admin_id;
        END IF;
    END IF;
    RETURN NEW;
END;
$$;

ALTER TABLE admins DROP CONSTRAINT admins_mobile_e164;
ALTER TABLE admins ADD CONSTRAINT admins_mobile_india
    CHECK (mobile_number IS NULL OR mobile_number ~ '^\+91[6-9][0-9]{9}$');
