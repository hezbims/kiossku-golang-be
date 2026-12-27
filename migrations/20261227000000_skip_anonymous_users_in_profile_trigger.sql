-- Anonymous Supabase users can only browse and have no application profile.
-- Skip profile creation for them; permanent users keep the existing validation
-- and insert behavior. to_jsonb(NEW) is used so the function works whether or
-- not the deployed GoTrue version exposes auth.users.is_anonymous.
CREATE OR REPLACE FUNCTION "handle_new_auth_user"()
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

  INSERT INTO "users" ("id", "full_name", "phone_e164", "created_at", "updated_at")
  VALUES (NEW.id, v_full_name, v_phone_e164, now(), now());
  RETURN NEW;
END;
$$ LANGUAGE plpgsql SECURITY DEFINER SET search_path = public;

REVOKE ALL ON FUNCTION "handle_new_auth_user"() FROM PUBLIC;
