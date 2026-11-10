DROP TABLE IF EXISTS user_access_links;
DROP TABLE IF EXISTS user_password_resets;
DROP TABLE IF EXISTS users;
DROP FUNCTION IF EXISTS users_protect_identity();
DROP FUNCTION IF EXISTS users_require_tenant_admin();
DROP SEQUENCE IF EXISTS user_public_id_seq;
