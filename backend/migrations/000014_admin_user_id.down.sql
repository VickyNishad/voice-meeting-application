DROP TRIGGER IF EXISTS admins_protect_public_id ON admins;
DROP FUNCTION IF EXISTS admins_protect_public_id();
DROP TRIGGER IF EXISTS admins_assign_public_id ON admins;
DROP FUNCTION IF EXISTS admins_assign_public_id();
ALTER TABLE admins DROP CONSTRAINT IF EXISTS admins_super_admin_email;
-- Admins created without an email cannot satisfy NOT NULL again: give them a
-- non-routable placeholder so the down migration is lossless for everyone else.
UPDATE admins SET email = lower(public_admin_id) || '@no-email.invalid' WHERE email IS NULL;
ALTER TABLE admins ALTER COLUMN email SET NOT NULL;
ALTER TABLE admins DROP CONSTRAINT IF EXISTS admins_public_admin_id_role;
ALTER TABLE admins DROP CONSTRAINT IF EXISTS admins_public_admin_id_format;
ALTER TABLE admins DROP CONSTRAINT IF EXISTS admins_public_admin_id_key;
ALTER TABLE admins DROP COLUMN IF EXISTS public_admin_id;
DROP SEQUENCE IF EXISTS admin_public_id_seq;
