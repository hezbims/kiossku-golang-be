-- Supabase-dependent integration: periodically delete anonymous Supabase Auth
-- users that have been inactive for 30 days. Anonymous users have no profile in
-- public.users, so deleting the auth user only cascades through the auth schema.
--
-- The stored procedure lives in the private (non-exposed) schema and is only
-- callable by the database owner / pg_cron. pg_cron runs the job daily at
-- 20:00 UTC (03:00 WIB).

CREATE SCHEMA IF NOT EXISTS "private";
REVOKE ALL ON SCHEMA "private" FROM PUBLIC;

CREATE OR REPLACE PROCEDURE "private"."cleanup_anonymous_users"(
  IN "retention_days" integer DEFAULT 30,
  IN "batch_size" integer DEFAULT 5000
)
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = ''
AS $$
DECLARE
  v_cutoff timestamptz;
  v_deleted bigint;
BEGIN
  IF retention_days IS NULL OR retention_days < 1 THEN
    RAISE EXCEPTION 'retention_days must be at least 1' USING ERRCODE = '22023';
  END IF;
  IF batch_size IS NULL OR batch_size < 1 THEN
    RAISE EXCEPTION 'batch_size must be at least 1' USING ERRCODE = '22023';
  END IF;

  v_cutoff := now() - make_interval(days => retention_days);

  WITH candidates AS (
    SELECT u.id
    FROM auth.users u
    WHERE (
        COALESCE((to_jsonb(u) ->> 'is_anonymous')::boolean, false)
        OR COALESCE(u.raw_app_meta_data ->> 'provider', '') = 'anonymous'
      )
      AND NOT EXISTS (
        SELECT 1
        FROM public.users pu
        WHERE pu.id = u.id
      )
      AND GREATEST(
        COALESCE(
          (
            SELECT max(
              COALESCE(
                (to_jsonb(s) ->> 'refreshed_at')::timestamp AT TIME ZONE 'UTC',
                s.updated_at,
                s.created_at
              )
            )
            FROM auth.sessions s
            WHERE s.user_id = u.id
          ),
          '-infinity'::timestamptz
        ),
        COALESCE(u.last_sign_in_at, '-infinity'::timestamptz),
        u.created_at
      ) < v_cutoff
    ORDER BY u.created_at
    LIMIT batch_size
    FOR UPDATE SKIP LOCKED
  )
  DELETE FROM auth.users u
  USING candidates c
  WHERE u.id = c.id
    AND (
      COALESCE((to_jsonb(u) ->> 'is_anonymous')::boolean, false)
      OR COALESCE(u.raw_app_meta_data ->> 'provider', '') = 'anonymous'
    );

  GET DIAGNOSTICS v_deleted = ROW_COUNT;
  RAISE LOG 'cleanup_anonymous_users deleted % anonymous users inactive for at least % days',
    v_deleted, retention_days;
END;
$$;

REVOKE ALL ON PROCEDURE "private"."cleanup_anonymous_users"(integer, integer) FROM PUBLIC;

-- Enable pg_cron when the platform provides it. The Supabase test fixture
-- provisions a minimal cron schema instead of the extension.
DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM pg_available_extensions WHERE name = 'pg_cron'
  ) AND NOT EXISTS (
    SELECT 1 FROM pg_extension WHERE extname = 'pg_cron'
  ) THEN
    CREATE EXTENSION pg_cron WITH SCHEMA pg_catalog;
  END IF;
END;
$$;

GRANT USAGE ON SCHEMA cron TO postgres;
GRANT ALL PRIVILEGES ON ALL TABLES IN SCHEMA cron TO postgres;

SELECT cron.schedule(
  'cleanup-anonymous-users',
  '0 20 * * *',
  'CALL private.cleanup_anonymous_users()'
);
