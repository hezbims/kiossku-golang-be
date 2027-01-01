# Supabase

This directory holds the local configuration for your Supabase project, along with the migrations, functions, and seed data you add over time. Commit it to version control, but leave out local CLI state such as `.temp/` and any file with secrets, like `functions/.env`.

Run `supabase --help` to see what the CLI can do, or read the [local development guide](https://supabase.com/docs/guides/local-development).

All database schema changes — application tables, functions, triggers, seeds, Supabase platform resources (Storage buckets, policies, Realtime, Edge Functions) — are versioned in `supabase/migrations/` and applied with the Supabase CLI. Regular migrations have no Supabase dependency; Supabase-dependent migrations are named `<timestamp>_sbmigration_<name>.sql`. See [Database migration rules](../docs/rules/database-migrations.md) before adding any SQL here.

[Supabase](https://supabase.com) is an open source Postgres development platform.

# My Notes
```
supabase start --exclude imgproxy,gotrue,realtime,inbucket,postgrest,postgres-meta,studio,edge-runtime,logflare,vector,supavisor
```

| Service	| Status  | Why it is kept or excluded |
| :--- | :---: | :---: |
| postgres | Running | Required for storage.buckets and `storage.objects` metadata. | 
| storage-api | Running | The core object storage server.
| kong | Running | Routes API and S3 requests to the storage container.
| gotrue | Excluded by default | Required for auth (including anonymous sign-in), RLS policies, and authenticated uploads; exclude only when not testing Auth.
| imgproxy | Excluded | image transformations (resizing/optimization).
