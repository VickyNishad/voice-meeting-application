DROP TABLE IF EXISTS admin_email_changes;
ALTER TABLE admins
    DROP CONSTRAINT IF EXISTS admins_organization_name_length,
    DROP CONSTRAINT IF EXISTS admins_mobile_e164,
    DROP CONSTRAINT IF EXISTS admins_display_name_length,
    DROP COLUMN IF EXISTS organization_name,
    DROP COLUMN IF EXISTS mobile_number,
    DROP COLUMN IF EXISTS display_name;
