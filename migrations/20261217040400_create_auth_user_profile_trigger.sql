-- Create the application profile automatically when Supabase Auth creates a user.
-- The auth.users guard lets Atlas' plain PostgreSQL dev database replay this
-- migration without the Supabase-managed auth schema.
CREATE OR REPLACE FUNCTION "handle_new_auth_user"()
RETURNS trigger AS $$
DECLARE
  v_full_name text;
  v_phone_e164 text;
BEGIN
  v_full_name := btrim(coalesce(NEW.raw_user_meta_data->>'full_name', ''));
  IF v_full_name = '' THEN
    RAISE EXCEPTION 'FULL_NAME_EMPTY' USING ERRCODE = 'P0001';
  END IF;
  IF char_length(v_full_name) > 100 THEN
    RAISE EXCEPTION 'FULL_NAME_INVALID' USING ERRCODE = 'P0001';
  END IF;

  v_phone_e164 := btrim(coalesce(NEW.raw_user_meta_data->>'phone_e164', ''));
  IF v_phone_e164 !~ '^\+[0-9]{7,15}$' THEN
    RAISE EXCEPTION 'PHONE_NUMBER_INVALID' USING ERRCODE = 'P0001';
  END IF;

  INSERT INTO "users" ("id", "full_name", "phone_e164", "created_at", "updated_at")
  VALUES (NEW.id, v_full_name, v_phone_e164, now(), now());
  RETURN NEW;
END;
$$ LANGUAGE plpgsql SECURITY DEFINER SET search_path = public;

REVOKE ALL ON FUNCTION "handle_new_auth_user"() FROM PUBLIC;

DROP TRIGGER IF EXISTS "idempotency_records_set_updated_at" ON "idempotency_records";
CREATE TRIGGER "idempotency_records_set_updated_at"
BEFORE UPDATE ON "idempotency_records"
FOR EACH ROW EXECUTE FUNCTION "set_updated_at"();

DO $$
BEGIN
  IF to_regclass('auth.users') IS NOT NULL THEN
    IF NOT EXISTS (
      SELECT 1
      FROM pg_constraint
      WHERE conname = 'users_id_auth_users_fk'
        AND conrelid = 'public.users'::regclass
    ) THEN
      ALTER TABLE "users"
        ADD CONSTRAINT "users_id_auth_users_fk"
        FOREIGN KEY ("id") REFERENCES "auth.users" ("id")
        ON DELETE CASCADE;
    END IF;

    DROP TRIGGER IF EXISTS "on_auth_user_created" ON "auth.users";
    CREATE TRIGGER "on_auth_user_created"
      AFTER INSERT ON "auth.users"
      FOR EACH ROW EXECUTE FUNCTION "handle_new_auth_user"();
  END IF;
END $$;
