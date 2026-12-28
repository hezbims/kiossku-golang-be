# Database Migration Rules

This document defines how database changes are authored, versioned, applied, and
reviewed in this repository. It applies to every contributor and coding agent.
Migration test requirements are defined in
[Database migration testing rules](database-migration-testing.md).

## 1. Technology Stack

This project uses:

- **Go** as the backend programming language.
- **Ent** as the ORM and application database schema definition.
- **Atlas** as the application database migration tool.
- **Supabase** as the managed PostgreSQL platform and backend services provider.
- **Supabase CLI** for Supabase-specific configuration and resources.

The Supabase CLI configuration lives in `supabase/config.jsonc` (Supabase CLI v3).

## 2. Migration Ownership

Follow the single migration authority principle: each database object must have
exactly one migration owner.

### Atlas owns

Atlas is the sole migration authority for application-owned database objects.
This includes:

- Application tables in the `public` schema.
- Application columns and constraints.
- Primary keys and foreign keys.
- Indexes.
- Application enums and custom PostgreSQL types.
- Application database functions.
- Application triggers, including triggers attached to Supabase-managed tables.
- Application RLS policies on application tables.
- Realtime publication membership for application tables (for example adding
  `public.products` to the Supabase-managed `supabase_realtime` publication).
- Application views and materialized views.
- Application-specific database extensions, when applicable.

`ent/schema` must be the source of truth for application entities and their
supported schema definitions. Use custom SQL migrations for database objects that
cannot be represented through Ent, such as triggers, functions, and RLS policies.

### Supabase CLI owns

Supabase CLI owns Supabase platform-specific resources and configurations. This
includes:

- Supabase Storage bucket creation and configuration (limits, MIME types, public flag).
- RLS policies on `storage.objects`.
- Realtime platform configuration (enabled flag, settings) in `supabase/config.jsonc`.
- RLS policies on `realtime.messages` used for Broadcast/Presence authorization.
- Supabase-specific configuration in `supabase/config.jsonc`.
- Supabase Edge Functions and their deployment.
- Supabase-specific seed data and initialization.
- Other Supabase platform resources that require Supabase CLI management.

Auth provider settings, email configuration, anonymous sign-in, OAuth providers,
and other Auth settings are managed through supported Supabase configuration
mechanisms, not Atlas migrations. `supabase/config.jsonc` is the source of truth for
local development; hosted project settings must be applied through the Supabase
dashboard or supported CLI config push, and kept in sync with this document/repo.

### Ownership summary

| Object / resource | Owner | Notes / location |
| --- | --- | --- |
| Application tables in `public` (`users`, `products`, `product_images`, ...) | Atlas / Ent | `ent/schema/` → `migrations/` |
| `auth.users` (table) | Supabase | Atlas must not alter its structure; FK references and integration triggers/functions are allowed. |
| Trigger `auth.users` → `public.users` and integration functions | Atlas | Manual SQL in `migrations/`, guarded for the Atlas dev database, tested on Supabase local/staging. |
| PostgreSQL functions, types, enums, views, materialized views for the application in `public` | Atlas | Schema-qualified; excludes functions owned by `auth`/`storage`/extensions. |
| RLS and policies on application-owned tables in `public` | Atlas | Manual SQL in `migrations/`; list in `atlas.hcl` `migration.exclude` and test on Supabase local because they depend on `auth.uid()`/`auth.jwt()`. |
| RLS on Atlas/internal tracking tables | Tool-owned | Do not manually alter; use a non-exposed revision schema or RLS/grants to block client access. |
| Realtime platform configuration (enabled, settings) | Supabase config | `supabase/config.jsonc`. |
| Realtime publication membership for application tables (`supabase_realtime`) | Atlas | Guarded manual SQL in `migrations/`, in the same PR as the table change. See Realtime rules below. |
| RLS on `realtime.messages` (Broadcast/Presence authorization) | Supabase CLI | `supabase/migrations/`. |
| Storage buckets and bucket configuration | Supabase CLI | `supabase/migrations/`. |
| RLS on `storage.objects` | Supabase CLI | `supabase/migrations/`. |
| Auth configuration (anonymous sign-in, providers, email, hooks config) | Supabase config | `supabase/config.jsonc` for local; dashboard or supported config push for hosted. Hook functions in `public` are Atlas-owned. |
| Edge Functions (code and deployment) | Supabase CLI | `supabase/functions/`. Functions accessing application tables through PostgREST remain subject to Atlas-owned RLS. |
| Application reference data seeds | Atlas | `migrations/*_seed_reference_data.sql` (deployments) and `cmd/seed/` (local). |
| Supabase-specific seed data | Supabase CLI | Only when platform-specific seed data is needed. |
| Migration tracking tables (`atlas_schema_revisions`, `supabase_migrations`) | Tool-owned | Never modify manually. |

### Realtime ownership

Realtime is split by concern so each object still has exactly one owner:

- **Platform configuration** (Realtime enabled, ports, settings) belongs to the Supabase
  CLI and `supabase/config.jsonc`.
- **Publication membership for application tables** belongs to Atlas. Adding or
  removing an application table from the `supabase_realtime` publication is tied to
  the lifecycle of that table, so it must be a guarded manual migration in
  `migrations/` and shipped in the same pull request as the table change. The
  `supabase_realtime` publication does not exist in the plain PostgreSQL Atlas dev
  database, so the SQL must be guarded and tested against Supabase local/staging.
- **Authorization policies for Realtime** (RLS on `realtime.messages` for
  Broadcast/Presence) belong to the Supabase CLI and live in `supabase/migrations/`,
  just like `storage.objects` policies.
- Never manage `supabase_realtime` publication membership through
  `supabase/migrations/`, and never manage `realtime.messages` policies through
  Atlas.

Guarded publication membership example:

```sql
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_publication WHERE pubname = 'supabase_realtime') THEN
    ALTER PUBLICATION supabase_realtime ADD TABLE public.products;
  END IF;
END $$;
```

If Atlas reports a manual publication membership as drift, add the object to
`atlas.hcl` `migration.exclude` instead of removing it from Atlas migrations.

## 3. Supabase Internal Schema Restrictions

- Never modify Supabase-managed internal tables directly unless explicitly required
  by the application architecture.
- Do not create, alter, or drop tables in `auth`, `storage`, `realtime`, or other
  Supabase-managed schemas through Atlas unless explicitly authorized.
- Do not modify the internal structure of `auth.users`.
- Application tables may reference `auth.users.id` through foreign keys when necessary.
- Application-owned triggers and functions may interact with Supabase-managed tables
  when required.
- Any Atlas migration that references `auth`, `storage`, or `realtime` objects, or
  Supabase-managed publications such as `supabase_realtime`, must be guarded so it is
  safe to replay on the plain PostgreSQL Atlas dev database, which does not have those
  schemas or publications. Use conditional DDL (for example `DO $$ ... IF
  to_regclass('auth.users') IS NOT NULL THEN ... END IF; END $$;` or a check against
  `pg_publication`) and schema-qualified object names.
- Guarded DDL is skipped during Atlas dev replay, so it is not validated there. Test
  such migrations against the Supabase local stack or a Supabase staging environment.

## 4. Cross-Schema Integration

When application logic requires integration with Supabase-managed tables, the
integration logic must be owned by Atlas.

Example: automatically creating an application user when Supabase Auth creates a new user.

- `auth.users` is owned by Supabase.
- `public.users` is owned by Atlas.
- The PostgreSQL function `public.handle_new_auth_user()` is owned by Atlas.
- The trigger attached to `auth.users` is owned by Atlas.

Use custom SQL migrations for these integrations. Ensure that:

- Functions use schema-qualified object names and an explicit, safe `search_path`.
- Functions run with least-privilege settings (`SECURITY DEFINER` only when needed,
  `REVOKE ALL ... FROM PUBLIC`, grant only to roles that need it).
- Triggers on Supabase-managed tables are created idempotently
  (`DROP TRIGGER IF EXISTS` followed by `CREATE TRIGGER`) because Supabase upgrades
  may recreate its internal tables.
- The trigger actually fires under Supabase Auth's database role; verify on the
  Supabase local stack or staging, not only on the Atlas dev database.

## 5. Migration Directory Structure

Maintain separate migration directories, one per tool:

```text
Kiossku-Golang-Be/
├── atlas.hcl                         # Atlas config: ent source, dev DB, exclude list
├── ent/
│   └── schema/                       # Ent schema (application source of truth)
├── migrations/                       # Atlas versioned migrations + atlas.sum
└── supabase/
    ├── config.jsonc                  # Supabase CLI configuration
    ├── migrations/                   # Supabase-specific SQL (created when first needed)
    └── functions/                    # Edge Functions (when needed)
```

- Atlas reads `migrations/`. The Supabase CLI reads `supabase/migrations/`. They are
  intentionally separate; never place application table DDL in `supabase/migrations/`
  or Storage/bucket/Realtime-message policy DDL in `migrations/`. Realtime publication
  membership for application tables belongs to Atlas and lives in `migrations/`.
- `supabase/migrations/` is created only when there is a Supabase-specific change to
  version. Do not create empty placeholder migrations.
- `atlas.sum` is part of the Atlas migration history and must be committed whenever
  Atlas migration files change.

## 6. Migration Workflow

### Application database changes (Atlas)

For application schema changes:

1. Modify the appropriate Ent schema.
2. Regenerate Ent code: `go generate ./ent`.
3. Generate an Atlas migration: `atlas migrate diff <name> --env local`.
4. Review the generated SQL.
5. Add custom SQL when necessary for unsupported PostgreSQL features:
   - Create a new empty versioned migration with
     `atlas migrate new <name> --dir file://migrations` and write the SQL there.
   - Never put unsupported objects into the Ent-generated migration if it can be
     avoided; a separate manual migration is easier to review and re-run.
6. Keep `atlas.hcl` `migration.exclude` in sync for every manual object Ent cannot
   represent. After adding or changing manual migrations, run
   `atlas migrate hash --dir file://migrations` to refresh `atlas.sum`.
7. Verify there is no drift: run `atlas migrate validate --dir file://migrations` and
   confirm `atlas migrate diff` produces no pending changes after the migration is
   replayed.
8. Add a migration test following
   [Database migration testing rules](database-migration-testing.md)
   (Observe → Migrate → Observe). Every new migration must have one.
9. Test the migration against a development database. If it touches `auth`, `storage`,
   or `realtime` objects, Supabase-managed publications, or RLS policies that depend on
   Supabase functions, also test it against the Supabase local stack or staging.
10. Commit Ent schema changes, generated code, Atlas migrations, `atlas.sum`,
    `atlas.hcl`, and the migration test together.

When summarizing or reviewing generated SQL, check for destructive changes
(`DROP TABLE`, `DROP COLUMN`, type changes) and run `atlas migrate lint` where
supported.

### Supabase platform changes (Supabase CLI)

For Supabase-specific resource changes:

1. Modify the appropriate Supabase configuration or create a versioned SQL migration
   with `supabase migration new <name>` under `supabase/migrations/`.
2. Use schema-qualified SQL and make bucketing DDL idempotent where practical
   (for example `ON CONFLICT (id) DO NOTHING` for `storage.buckets`).
3. Add a migration test following
   [Database migration testing rules](database-migration-testing.md)
   (Observe → Migrate → Observe). Every new migration must have one.
4. Test against a Supabase local stack (with the services required by the change, for
   example GoTrue, Storage API, and Realtime for auth/storage/realtime policies) or a
   Supabase branching environment.
5. Commit Supabase configuration, migrations, and the migration test together.
6. Apply to the hosted project with `supabase db push` after Atlas migrations have
   been applied (see apply order below).

### Apply order

Both migration pipelines must be applied in a fixed, documented order:

1. Atlas: `atlas migrate apply --env <env> --url "$DATABASE_URL"`
2. Supabase: `supabase db push` (when `supabase/migrations/` has pending changes)

Keep this sequence in a single runbook/script for every environment.

- `supabase start` / `supabase db reset` only replays `supabase/migrations/`; they do
  not run Atlas migrations. Never run `supabase db reset` against a database that is
  managed by Atlas (local shared DB, staging, production) without re-applying Atlas
  migrations afterwards.
- Run migrations over a direct/session database connection, not the transaction
  pooler. The migration role must have privileges for the objects it touches (for
  example creating a trigger on `auth.users`).
- Coordinate dependencies when an Atlas migration references a Supabase-managed
  object, or a Supabase migration references an application object. If the dependency
  direction conflicts with the order above, stop and clarify ownership before merging.
- Realtime publication membership for application tables is applied by Atlas, not by
  `supabase db push`. Realtime platform configuration and `realtime.messages` policies
  are applied by the Supabase CLI.
- Hosted Auth settings (for example enabling anonymous sign-ins) are applied through
  the Supabase dashboard or supported CLI config push, not through migrations.

### Existing databases and revision tracking

- A database that already has the schema before Atlas adoption must be baselined once
  with `atlas migrate apply --baseline <version>` instead of replaying migrations.
- Preserve migration history and never manually modify migration tracking tables.
- Atlas keeps its revision table in the database (by default in `public`). Because
  Supabase's Data API exposes `public` tables by default, configure a non-exposed
  revision schema for Atlas or make sure RLS/grants prevent client access to tracking
  tables. Supabase CLI history lives in `supabase_migrations` and is owned by the CLI.
- Do not apply schema changes directly to production; always use versioned migrations.

## 7. Important Rules

- Never manage the same database object through both Atlas and Supabase migrations.
- Never generate application table migrations through Supabase CLI.
- Never generate Supabase Storage migrations through Atlas.
- Never modify an already-applied versioned migration. Create a new migration instead.
- Every new migration in `migrations/` or `supabase/migrations/` must include a
  migration test following
  [Database migration testing rules](database-migration-testing.md). The test must
  assert observable database behavior before and after the migration, not merely
  that the migration runs.
- Never execute schema changes directly against production without a versioned migration.
- Always review generated SQL before applying migrations.
- Ensure migrations are safe to execute in CI/CD environments (non-interactive,
  guarded against missing Supabase schemas, idempotent where practical).
- Preserve migration history and avoid manually modifying migration tracking tables.
- Coordinate dependencies when an Atlas migration references a Supabase-managed object.
- Test migrations against the same PostgreSQL version and Supabase capabilities used in
  production. Keep the Atlas dev database PostgreSQL major version aligned with the
  Supabase project's major version in `supabase/config.jsonc` (`db.major_version`,
  currently `17`; `atlas.hcl` uses `postgres/17`). Update `supabase/config.jsonc`,
  `atlas.hcl`, and the integration-test container image together when upgrading.
- Every manual object Ent cannot represent that is visible in the Atlas dev database
  must be listed in `atlas.hcl` `migration.exclude`. Verify `atlas migrate diff`
  produces no drift after adding manual SQL.
- Auth/platform settings are never modeled as Atlas migrations.
- Realtime: publication membership for application tables is owned by Atlas (guarded
  manual SQL); Realtime platform configuration and `realtime.messages` policies are
  owned by the Supabase CLI. Never manage publication membership through
  `supabase/migrations/`.
- Every pull request touching `migrations/` or `supabase/migrations/` must pass:
  `atlas migrate validate`, `atlas migrate lint` (when available in CI), a clean
  `atlas migrate diff` check against Ent, the migration test(s) under
  `go test -tags=integration ./...`, and Supabase config/SQL validation when
  Supabase resources change. A migration test is required for every new migration.

## 8. Decision Rule

When deciding which migration tool to use, ask:

1. Is this an application-owned database object? Use Atlas.
2. Is this a Supabase platform resource or configuration? Use Supabase CLI.
3. Is this application logic interacting with a Supabase-managed database object?
   Use Atlas for the integration logic, while preserving Supabase ownership of the
   underlying object.
4. Is ownership ambiguous? Do not create the migration until ownership has been
   clarified.

**Core principle: Atlas owns application database schema and logic. Supabase owns its
platform infrastructure and configuration. Each database object must have exactly one
migration authority.**

## 9. Repository Notes

### Current manual migration objects

The following manual objects exist because Ent cannot express them:

- `migrations/*_add_functional_indexes_and_triggers.sql`:
  - `(province->>'name')`, city, district, and village expression indexes
  - `set_updated_at()` and the `updated_at` triggers for `users`, `property_types`,
    `facilities`, and `products`
  - `ON UPDATE CASCADE` on lookup-code foreign keys
- `migrations/*_create_auth_user_profile_trigger.sql`:
  - `public.handle_new_auth_user()` and the `on_auth_user_created` trigger on
    `auth.users`, guarded by `to_regclass('auth.users')`
  - the `users.id -> auth.users.id` foreign key, also guarded
- `migrations/*_skip_anonymous_users_in_profile_trigger.sql`:
  - replaces `public.handle_new_auth_user()` so anonymous Supabase users (who can
    only browse) get no `public.users` profile; permanent users keep the existing
    validation and insert

Manual objects visible to Atlas dev replay are listed in `atlas.hcl` under
`migration.exclude`. If one of these objects changes, add a new manual migration and
keep the exclude list in sync. Objects that only exist inside Supabase-managed schemas
(such as a trigger on `auth.users`) are skipped by the dev-DB guard and therefore do
not need an exclude entry, but they are still owned by Atlas and must be documented
here.

### Reference data

Reference-data seeds exist in two places:

- `migrations/*_seed_reference_data.sql` for deployments
- `cmd/seed/main.go` for local/development runs

Run the Go seeder with:

```sh
DATABASE_URL="postgres://..." go run ./cmd/seed
```

Keep the seed values in both places in sync.
