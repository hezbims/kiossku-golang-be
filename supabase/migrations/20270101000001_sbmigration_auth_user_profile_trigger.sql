-- Supabase-dependent integration: create the application profile automatically
-- when Supabase Auth creates a user. Anonymous Supabase users can only browse
-- and have no application profile; permanent users are validated and inserted.
-- to_jsonb(NEW) is used so the function works whether or not the deployed
-- GoTrue version exposes auth.users.is_anonymous.

CREATE OR REPLACE FUNCTION "public"."handle_new_auth_user"()
RETURNS trigger AS $$
DECLARE
  v_full_name text;
  v_phone_e164 text;
BEGIN
  IF COALESCE((to_jsonb(NEW) ->> 'is_anonymous')::boolean, false)
     OR COALESCE(NEW.raw_app_meta_data ->> 'provider', '') = 'anonymous' THEN
    RETURN NEW;
  END IF;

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

  INSERT INTO "public"."users" ("id", "full_name", "phone_e164", "created_at", "updated_at")
  VALUES (NEW.id, v_full_name, v_phone_e164, now(), now());
  RETURN NEW;
END;
$$ LANGUAGE plpgsql SECURITY DEFINER SET search_path = public;

REVOKE ALL ON FUNCTION "public"."handle_new_auth_user"() FROM PUBLIC;

ALTER TABLE "public"."users"
  ADD CONSTRAINT "users_id_auth_users_fk"
  FOREIGN KEY ("id") REFERENCES "auth"."users" ("id")
  ON DELETE CASCADE;

DROP TRIGGER IF EXISTS "on_auth_user_created" ON "auth"."users";
CREATE TRIGGER "on_auth_user_created"
  AFTER INSERT ON "auth"."users"
  FOR EACH ROW EXECUTE FUNCTION "public"."handle_new_auth_user"();
