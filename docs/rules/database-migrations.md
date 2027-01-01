# Database Migration Rules

This document defines how database changes are authored, versioned, applied, and
reviewed in this repository. It applies to every contributor and coding agent.
Migration test requirements are defined in
[Database migration testing rules](database-migration-testing.md).

## 1. Technology Stack

This project uses:

- **Go** as the backend programming language.
- **Ent** as the ORM and application entity model.
- **Supabase** as the managed PostgreSQL platform and backend services provider.
- **Supabase CLI** as the single database migration tool.

The Supabase CLI configuration lives in `supabase/config.jsonc` (Supabase CLI v3).
Atlas is no longer used in this repository.

## 2. Single Migration Authority

`supabase/migrations/` is the only migration history and the only source of
database schema changes. Every database object — application tables, indexes,
constraints, functions, triggers, RLS policies, Storage buckets/policies,
Realtime publication membership and policies, and reference-data seeds — is
created or changed through versioned SQL files in `supabase/migrations/`.

There is exactly one migration timeline. Do not introduce another migration
directory or another migration tool.

`ent/schema/` remains the Go source of truth for application entities and
generated ent code, but it does not generate or own migrations. When an
application entity changes:

1. Update `ent/schema/`.
2. Regenerate ent code with `go generate ./ent`.
3. Write the matching SQL migration in `supabase/migrations/`.

## 3. Two Migration Classes: Regular and `sbmigration`

Every migration belongs to exactly one class:

### Regular migration (no Supabase dependency)

Filename format:

```text
<timestamp>_<name>.sql
```

Examples:

```text
20270101000000_init_schema.sql
20270201090000_add_product_views.sql
```

Rules:

- Must run on a plain PostgreSQL 17 database with no Supabase-managed schemas,
  roles, extensions, or publications present.
- Must not reference objects in `auth`, `storage`, `realtime`, or any other
  Supabase-managed schema.
- Must not reference Supabase roles (`anon`, `authenticated`, `service_role`,
  `supabase_admin`, ...), Supabase functions (`auth.uid()`, `auth.jwt()`, ...),
  or the `supabase_realtime` publication.
- Must not depend on an object created or changed by a `sbmigration`. If a regular
  migration would need such an object, move that object into a regular migration
  or redesign the dependency.

### Supabase-dependent migration (`sbmigration`)

Filename format:

```text
<timestamp>_sbmigration_<name>.sql
```

Examples:

```text
20270101000001_sbmigration_auth_user_profile_trigger.sql
20270301120000_sbmigration_add_storage_product_images_bucket.sql
20270301120001_sbmigration_add_realtime_product_policy.sql
```

Rules:

- Used whenever the migration references or modifies Supabase-managed schemas,
  roles, functions, platform publications, or Supabase platform SQL objects
  (including `storage.buckets`, `storage.objects` policies, `realtime.messages`
  policies, and triggers attached to `auth.users`).
- May depend on regular migrations and on Supabase-managed objects.
- Dependency direction is one-way: a `sbmigration` may depend on a regular
  migration, but a regular migration must never depend on a `sbmigration`.
- `sbmigration` is a dependency marker in the migration name, not a separate
  ordering track. Both classes share one timeline ordered by timestamp. A
  `sbmigration` timestamp must be later than the regular migrations it depends
  on.
- Do not add `to_regclass('auth.users')`-style guards to hide a missing Supabase
  object. The `sbmigration` name marks the dependency explicitly. Tests must
  provision the minimal Supabase fixture (for example `auth.users`) before
  replaying a `sbmigration`; without Supabase, `sbmigration` files are skipped.

### Why the classes are separated

If Supabase is ever replaced (for example by another auth provider), every
regular migration remains directly runnable on a plain PostgreSQL database.
Only the migrations marked `sbmigration` need to be skipped or rewritten. Keeping
the dependency direction one-way guarantees that a regular migration never
depends on a `sbmigration`.

The timestamp must stay at the start of the filename because the Supabase CLI
uses it as the migration version and ordering key. `sbmigration` is placed after
the timestamp, as the first part of the migration name. Use
`supabase migration new sbmigration_<name>` so the CLI generates the correct
filename.

### Current baseline

The repository starts with two baseline migrations:

- `supabase/migrations/20270101000000_init_schema.sql` — all application tables,
  constraints, indexes, functions, `updated_at` triggers, and reference-data
  seeds. It has no Supabase dependency.
- `supabase/migrations/20270101000001_sbmigration_auth_user_profile_trigger.sql` —
  the `users.id -> auth.users.id` foreign key, `public.handle_new_auth_user()`,
  and the `on_auth_user_created` trigger on `auth.users`.

## 4. Supabase Internal Schema Restrictions

- Never modify Supabase-managed internal tables directly unless explicitly
  required by the application architecture.
- Do not create, alter, or drop tables in `auth`, `storage`, `realtime`, or other
  Supabase-managed schemas unless explicitly authorized as a platform
  integration.
- Do not modify the internal structure of `auth.users`.
- Application tables may reference `auth.users.id` through foreign keys when
  necessary; this belongs in a `sbmigration`.
- Application-owned triggers and functions may interact with Supabase-managed
  tables when required; this also belongs in a `sbmigration`.
- Supabase Auth settings, providers, email configuration, and other platform
  configuration belong in `supabase/config.jsonc` (local) and the Supabase
  dashboard/CLI config push (hosted), not in migrations.

## 5. Cross-Schema Integration

When application logic integrates with Supabase-managed tables, keep the
integration SQL in a `sbmigration`.

Example: creating an application user when Supabase Auth creates a user.

- `auth.users` is owned by Supabase.
- `public.users` is owned by this application.
- `public.handle_new_auth_user()` and the trigger on `auth.users` live in
  `20270101000001_sbmigration_auth_user_profile_trigger.sql`.

Integration SQL must:

- Use schema-qualified object names and an explicit, safe `search_path`.
- Run with least privilege (`SECURITY DEFINER` only when needed,
  `REVOKE ALL ... FROM PUBLIC`, grant only to roles that need it).
- Create triggers on Supabase-managed tables idempotently
  (`DROP TRIGGER IF EXISTS` followed by `CREATE TRIGGER`) because Supabase
  upgrades may recreate internal tables.
- Be tested against PostgreSQL with the required minimal Supabase fixture, and
  against the Supabase local stack when the behavior depends on Supabase
  services (Auth, Storage, Realtime).

## 6. Directory Structure

```text
Kiossku-Golang-Be/
├── ent/
│   └── schema/                     # Ent entity model (Go source of truth)
├── supabase/
│   ├── config.jsonc                # Supabase CLI configuration
│   ├── migrations/                 # Sole migration history and authority
│   │   ├── <timestamp>_<name>.sql
│   │   └── <timestamp>_sbmigration_<name>.sql
│   └── functions/                  # Edge Functions (when needed)
└── test/
    └── integration/database/
        └── migrations/             # Per-migration Observe -> Migrate -> Observe tests
```

- Never create a top-level `migrations/` directory or an Atlas config.
- Never manage the same database object outside `supabase/migrations/`.

## 7. Migration Workflow

1. Modify `ent/schema/` when the change affects application entities.
2. Regenerate ent code: `go generate ./ent`.
3. Create the migration:
   - Regular migration: `supabase migration new <name>`
   - Supabase-dependent migration:
     `supabase migration new sbmigration_<name>`
4. Write the SQL manually in the generated file. Classify the migration
   correctly before writing SQL: any reference to a Supabase-managed schema,
   role, function, publication, or platform object requires the `sbmigration`
   prefix.
5. Review the SQL for correctness and destructive changes (`DROP TABLE`,
   `DROP COLUMN`, type changes). Migrations are forward-only; there are no down
   migrations.
6. Add a migration test following
   [Database migration testing rules](database-migration-testing.md)
   (Observe -> Migrate -> Observe). Every new migration must have one.
7. Apply locally:
   - Full stack: `supabase db reset`
   - Plain PostgreSQL / integration tests: the test harness replays
     `supabase/migrations/*.sql` in filename order after provisioning the minimal
     `auth.users` fixture.
8. Apply to hosted environments with `supabase db push` over a direct/session
   connection (not the transaction pooler). Never apply schema changes directly
   to production outside versioned migrations.
9. Commit `ent/schema/`, generated ent code, the new migration, and its
   migration test together.

## 8. Important Rules

- `supabase/migrations/` is the only migration authority and the only timeline.
- Never modify an already-applied migration. Create a new migration instead.
- Never rename a migration after it has been applied to any persistent
  environment; filename timestamps are the migration version.
- Always use a timestamp-first filename. Never start a filename with
  `sbmigration_`; the timestamp must come first.
- Any migration that depends on Supabase gets `sbmigration` in its name.
- Never let a regular migration depend on a `sbmigration`.
- Never add guards that silently skip a `sbmigration` when Supabase objects are
  missing; the filename is the skip signal.
- Never manage the same object twice or create a second migration directory.
- Never execute schema changes directly against production without a versioned
  migration.
- Always review SQL before applying migrations.
- Ensure migrations are safe to execute in CI/CD (non-interactive).
- Test migrations against the same PostgreSQL major version used in production.
  Keep `supabase/config.jsonc` (`db.major_version`, currently `17`) and the
  integration-test container image (`postgres:17`) aligned. Update them together
  when upgrading.
- Every manual object (including triggers and functions that ent cannot express)
  is written directly in the migration SQL; there is no separate exclude list.
- Auth/platform configuration settings are never modeled as migrations.
- Every pull request touching `supabase/migrations/` must include a migration
  test under `test/integration/database/migrations/` and pass
  `go test -tags=integration ./...`; Supabase config/SQL validation must pass
  when Supabase resources change.

## 9. Reference Data

Reference data is stored as a regular migration (currently inside
`20270101000000_init_schema.sql`). It must be idempotent (`ON CONFLICT ... DO
NOTHING`) so it is safe across fresh environments and replayed databases.

Do not maintain a second copy of reference data in application code or a
standalone seeder. Changes to reference data are new regular migrations, tested
by asserting the seeded rows and their values.
