-- Foundation: extensions and shared helper functions.

-- Case-insensitive text for usernames and emails.
CREATE EXTENSION IF NOT EXISTS citext;

-- Maintains updated_at on every UPDATE.
CREATE FUNCTION set_updated_at() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_at := now();
    RETURN NEW;
END;
$$;
