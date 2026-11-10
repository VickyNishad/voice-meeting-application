-- Reverts 000015: hyphenated IDs again and international (E.164) mobiles.

ALTER TABLE admins DROP CONSTRAINT IF EXISTS admins_mobile_india;
ALTER TABLE admins ADD CONSTRAINT admins_mobile_e164
    CHECK (mobile_number IS NULL OR mobile_number ~ '^\+[1-9][0-9]{6,14}$');

CREATE OR REPLACE FUNCTION admins_assign_public_id() RETURNS trigger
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

ALTER TABLE admins DROP CONSTRAINT IF EXISTS admins_public_admin_id_format;
ALTER TABLE admins DISABLE TRIGGER admins_protect_public_id;
UPDATE admins
   SET username = CASE WHEN username::text = public_admin_id THEN regexp_replace(public_admin_id, '^ADM', 'ADM-') ELSE username END,
       public_admin_id = regexp_replace(public_admin_id, '^ADM', 'ADM-')
 WHERE public_admin_id ~ '^ADM[0-9]';
ALTER TABLE admins ENABLE TRIGGER admins_protect_public_id;
ALTER TABLE admins ADD CONSTRAINT admins_public_admin_id_format
    CHECK (public_admin_id IS NULL OR public_admin_id ~ '^ADM-[0-9]{6,}$');

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_mobile_india;
ALTER TABLE users ADD CONSTRAINT users_mobile_e164 CHECK (mobile_number ~ '^\+[1-9][0-9]{6,14}$');

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_public_user_id_format;
ALTER TABLE users DISABLE TRIGGER users_protect_identity;
UPDATE users SET public_user_id = regexp_replace(public_user_id, '^USR', 'USR-') WHERE public_user_id ~ '^USR[0-9]';
ALTER TABLE users ENABLE TRIGGER users_protect_identity;
ALTER TABLE users ALTER COLUMN public_user_id SET DEFAULT ('USR-' || nextval('user_public_id_seq')::text);
ALTER TABLE users ADD CONSTRAINT users_public_user_id_format CHECK (public_user_id ~ '^USR-[0-9]{6,}$');
