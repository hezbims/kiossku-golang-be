# Database Migration Testing Rules

This document defines how database migration tests are written and maintained in
this repository. It applies to every contributor and coding agent and complements
[Database migration rules](database-migrations.md) and
[Integration testing rules](integration-testing.md).

## 1. Mandatory Rule

Every **new** migration added to `migrations/` (Atlas) or `supabase/migrations/`
(Supabase CLI) **must** include at least one migration test.

This applies to:

- Table, column, constraint, index, view, enum, and type changes.
- Trigger, function, RLS policy, grant, and publication membership changes.
- Data migrations and backfills.
- Reference-data seed changes in `migrations/*_seed_reference_data.sql`.

Existing migrations are exempt: do not retroactively add tests for migrations
already in the history. Never modify an applied migration to add tests; create a
new migration when behavior must change.

A migration test is not a replacement for feature integration tests:

- **Feature integration tests** (`testutils.Postgres`) replay the full migration
  chain once and verify application behavior against the final schema.
- **Migration tests** (`testutils.MigrationDB`) isolate a single version boundary
  and prove that a specific migration produces the intended change.

A pull request that adds a migration without a migration test is incomplete.

## 2. Pattern: Observe, Migrate, Observe

Do **not** use the usual arrange → act → assert pattern. Instead, prove the
migration causally changes an observable database behavior:

1. **Observe (pre-state)** — start from a database at the version immediately
   before the target migration and assert the observable as it exists before the
   migration.
2. **Migrate** — apply the target migration.
3. **Observe (post-state)** — assert the observable matches the expected result.

The pre-state assertion is not decoration. It must be the opposite (or otherwise
clearly different) of the post-state expectation so that it fails if the
migration were already applied. This prevents vacuous tests that pass regardless
of the migration.

```go
db := testutils.MigrationDB(t)
db.ApplyMigrations(t, versionBeforeTarget)

// Observe (pre-state): assert the old observable.
assertObservable(t, db.DB, oldExpectation)

// Migrate: apply the target migration.
db.ApplyMigrations(t, targetVersion)

// Observe (post-state): assert the new observable.
assertObservable(t, db.DB, newExpectation)
```

## 3. Observable Behaviour

An observable is behavior or schema state that a database consumer can detect.
Pick observables that the migration is supposed to change, and assert each one.

| Migration change | Observable to assert | How to assert |
| --- | --- | --- |
| Column added, removed, or altered | Column exists and has the expected type, nullability, and default; invalid writes fail or valid writes succeed through real DML | Run `INSERT`/`UPDATE`/`SELECT` against PostgreSQL; use catalog queries only for schema shape |
| Constraint added or removed | Duplicate/invalid rows are rejected or accepted as expected | Attempt the DML and assert success or the specific SQLSTATE/error |
| Index added or removed | Index exists with the expected definition, and the behavior it guarantees (uniqueness, partial predicate, expression lookup) | Check `pg_indexes`/`pg_index` for existence when the index is the observable; exercise the guaranteed behavior with DML |
| Trigger or function added, replaced, or removed | Rows or errors produced when the event fires | Fire the real event (`INSERT`/`UPDATE`/auth fixture) and assert row effects or error codes; never assert function source text |
| RLS policy or grant changed | Which rows a role may read or write | Switch to the relevant role and assert allowed and denied operations |
| Data migration or backfill | Values and row counts after transforming existing data | Seed pre-migration rows, including null, duplicate, and already-valid edge cases, then assert transformed rows |
| Reference-data seed | Seeded rows and their values | Assert the expected rows exist with the expected values |
| Supabase-guarded object (`auth.users`, `supabase_realtime`, ...) | The branch that runs when the platform object exists, and the guard branch that skips it | Test both branches when feasible; at minimum test the Supabase-local branch |

Additional rules:

- Cover **every** observable the migration changes. If a migration changes more
  than one observable, write a separate test (or subtest with its own fresh
  database) per observable.
- Also assert behavior the migration must **preserve** (for example, permanent
  users still get validated profiles after changing the auth trigger).
- Assert behavior, not implementation details. Do not assert SQL text, function
  bodies, migration tracking tables (`atlas_schema_revisions`,
  `supabase_migrations`), or unrelated catalog rows.
- Do not assert that the query planner chooses a new index. Planner decisions
  depend on statistics and are not stable; assert index existence and the
  constraint/lookup behavior it provides instead.

## 4. Isolated Database Harness

Migration tests must run against a database that is isolated to the test and can
be stopped at an arbitrary version.

Use `testutils.MigrationDB(t)`:

- Creates a fresh database on the shared PostgreSQL 17 test container, separate
  from the database used by `testutils.Postgres`.
- Creates the minimal `auth.users` fixture before any migration is applied, so
  migrations guarded on Supabase-managed objects execute their real branch.
- Applies **no** migrations. The database is dropped when the test finishes.
- Exposes `db.ApplyMigrations(t, version)` to apply Atlas migrations through
  `version` (inclusive); an empty version applies all pending migrations.
- Exposes `db.ApplySupabaseMigrations(t, filename)` to apply
  `supabase/migrations/*.sql` files through `filename` (inclusive); an empty
  filename applies all files.

Rules:

- Never use `testutils.Postgres(t)` for migration tests. It applies the full
  migration chain once to a shared database and cannot represent a pre-migration
  state.
- Never create application tables with `client.Schema.Create`, ad-hoc DDL, or
  hand-written copies of the schema. Replay the real migration files.
- To test a guard branch where a Supabase-managed object is absent (for example
  `auth.users` missing), remove the fixture schema explicitly in the test
  (`DROP SCHEMA auth CASCADE`) before applying the migration.
- Do not call `t.Parallel()` in migration tests; they create and drop databases
  on the shared container.
- Use the same pinned PostgreSQL major version as the rest of the integration
  suite (`postgres:17`).

## 5. Layout and Naming

Migration tests live under `test/integration/database/migrations/` because
migrations and database objects span features.

```text
test/
  integration/database/
    migrations/
      migration_<version>_<name>_test.go
```

- Use the `integration` build tag (`//go:build integration` on the first line,
  followed by a blank line).
- Use an external test package (`package migrations_test`) and call
  `os.Exit(testutils.Main(m))` from `TestMain`.
- One test file per migration. Prefix the file with `migration_`; filenames must
  not start with a digit.
- Name tests `TestMigration_<version>_<observable>` so failures identify the
  migration and the behavior under test.
- Every test requiring a clean pre-state calls `testutils.MigrationDB(t)` itself,
  so each test and subtest gets its own database.

## 6. Example

See
`test/integration/database/migrations/migration_20261227000000_skip_anonymous_users_in_profile_trigger_test.go`
for a complete example. The essential shape is:

```go
func TestMigration_20261227000000_SkipsAnonymousUserProfiles(t *testing.T) {
	ctx := context.Background()
	db := testutils.MigrationDB(t)
	db.ApplyMigrations(t, "20261217040400")

	// Observe (pre-state): the old trigger creates a profile.
	beforeID := testutils.MustInsertAuthUser(t, db.DB, anonymousUser)
	assertProfileCount(t, db.DB, ctx, beforeID, 1)

	// Migrate.
	db.ApplyMigrations(t, "20261227000000")

	// Observe (post-state): the new trigger skips anonymous users.
	afterID := testutils.MustInsertAuthUser(t, db.DB, anonymousUser)
	assertProfileCount(t, db.DB, ctx, afterID, 0)
}
```

## 7. Anti-Patterns

- Only asserting that `atlas migrate apply` / `supabase db push` exits without
  error.
- Pre-state assertion that already passes after the migration (no causal proof).
- Asserting only the pre-state or only the post-state.
- Testing only one of several observables changed by the migration.
- Asserting function source text or generated SQL instead of behavior.
- Using the full-chain `testutils.Postgres` database to simulate a pre-state.
- Recreating schema by hand instead of replaying real migrations.
- Treating a migration test as a substitute for feature integration tests or for
  the existing trigger behavior tests.
- Skipping the migration test when Docker is unavailable in CI.

## 8. Review Checklist

- [ ] The PR adds a migration test for every new file in `migrations/` or
      `supabase/migrations/`.
- [ ] The test follows Observe → Migrate → Observe.
- [ ] The pre-state assertion would fail if the migration were already applied.
- [ ] Every observable changed by the migration is covered, plus behavior that
      must be preserved.
- [ ] Supabase-guarded migrations cover both the applied and skipped branches
      when feasible.
- [ ] The test uses `testutils.MigrationDB(t)`, the real migration files, and a
      fresh database per observable.
- [ ] The test is behind the `integration` build tag and passes with
      `go test -tags=integration ./...`.
