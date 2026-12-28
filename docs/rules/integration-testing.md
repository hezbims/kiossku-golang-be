# Integration Testing Rules

This document defines how integration tests are written and maintained in this
repository. It applies to every contributor and coding agent. Migration-specific
tests are defined in
[Database migration testing rules](database-migration-testing.md).

## 1. Mandatory Rule

Every new feature or use case, and every behavior change that touches
persistence, database access, transactions, or an HTTP flow, **must** include at
least one integration test backed by a real PostgreSQL database started with
`testcontainers-go`.

- Do not consider a feature complete if it only has unit tests with fake
  repositories.
- Unit tests remain mandatory for pure domain logic, validation, translators,
  and handler/middleware behavior that does not need a database.
- Changes that are documentation-only, test-only, or pure refactors with no
  behavior change are exempt. The PR must state the reason when no integration
  test is added.

The purpose of this rule is to catch problems that fakes cannot: SQL and ent
query behavior, constraints and indexes, triggers, soft-delete filtering,
transaction boundaries, JSONB/enum handling, idempotency persistence, and
migration drift.

## 2. What Counts as an Integration Test

An integration test must:

- Start a real PostgreSQL instance via `testcontainers-go`.
- Apply the repository's real migrations from `migrations/` (see section 5).
- Use the real `shared/repository` adapter and ent client.
- Exercise the real HTTP boundary (`gin` router, handler, middleware) for any
  behavior exposed through HTTP.
- Replace only external providers (Supabase Auth, object storage, mailer, and
  similar) through the existing narrow ports with fakes.

It must **not**:

- Use fake or in-memory repositories.
- Use `client.Schema.Create` or any auto-migration in place of replaying
  `migrations/`.
- Hit live Supabase or other external services.
- Test only the service layer when the feature also has an HTTP flow; unit
  tests already cover the service in isolation.

### External Providers and Mocks

External services may — and normally should — be faked in integration tests.
This explicitly includes email/OTP delivery and phone OTP delivery.

Allowed to be faked (through the existing narrow ports):

- Supabase Auth, including signup and email/phone OTP requests.
- Email/SMTP delivery.
- SMS, WhatsApp, or other phone OTP providers.
- Object storage, push notifications, payment gateways, and other third-party
  HTTP APIs.

Must **not** be faked:

- PostgreSQL/testcontainers, migrations, or ent.
- `shared/repository` and persistence queries.
- The handler, router, middleware, or HTTP flow under test.
- Transactions, constraints, soft-delete behavior, or idempotency persistence.

Fake rules:

- Implement the narrow provider port already declared by the use case (or
  `shared/domain`). Do not monkey-patch or use a mocking framework that bypasses
  the port's types.
- Fakes should record calls (for example recipient email, OTP payload, attempt
  ID) so tests can assert the external action was requested.
- Fakes must be configurable to simulate failures (timeout, 5xx, rate limit) so
  tests can cover outcomes such as `ErrRateLimited`, pending states, or
  reconciliation.
- Integration tests must not make live network calls or require provider API
  keys or sandbox accounts. Results must be deterministic (fixed OTP/token
  values, no dependence on wall-clock timing).
- To test a provider adapter itself (for example an HTTP client to a provider),
  use `httptest` or a fake server in a separate adapter test; never hit the
  live provider.
- Reusable fakes shared across features may live in `test/testutils` (for
  example `test/testutils/fakes`). Fakes used by only one feature stay
  colocated with that feature's tests.

## 3. Minimum Coverage per Feature

At least the following scenarios must be covered when they apply to the
feature:

- Happy path end-to-end: HTTP request → handler → service → repository →
  PostgreSQL → response contract.
- Persistence-dependent failures: uniqueness/conflict errors, foreign-key or
  check constraints, soft-delete behavior, and transaction rollback.
- Authorization or ownership rules that depend on stored data.
- Idempotency persistence and replay behavior for use cases that configure
  idempotency middleware.
- Migrations: the test database is built from an empty database by replaying
  `migrations/`, so a broken migration fails the test suite. This full-chain
  replay is a composition smoke test; it does not replace the per-migration
  Observe → Migrate → Observe test required by
  [Database migration testing rules](database-migration-testing.md).
- Reference data that the flow depends on, as produced by the migrations and
  seeds.

Do not duplicate every validation permutation from unit tests; focus on
behavior that requires a real database.

### Repository Method Coverage

Every exported method on a repository adapter that touches the database must
have at least one direct integration test against real PostgreSQL.

- Applies to repository adapters in `internal/<feature>/shared/repository/` and
  database-backed adapters in `platform/` (for example
  `platform/idempotency/repository.go`).
- The test case must call the repository method directly, not rely only on an
  incidental call through an end-to-end handler test.
- A single table-driven test function may cover several methods, but every
  method must have its own case that calls it.
- Cover the branches that apply to the method: found/not found, filters,
  ordering/pagination, soft delete, uniqueness/conflict errors, error mapping,
  and transaction rollback.
- Generated `ent/` code is out of scope.

Repository integration tests are colocated with the adapter, for example
`internal/<feature>/shared/repository/<file>_integration_test.go`.

### Database Trigger Coverage

Every database trigger installed by `migrations/` must have an integration test
that verifies its behavior against PostgreSQL after replaying the real
migrations.

- Test the observable behavior, not merely that the trigger exists in
  `pg_trigger`.
- Cover the trigger's error and edge-case branches, not only the happy path.
- When one trigger function is attached to multiple tables (for example the
  `set_updated_at` triggers on `users`, `property_types`, `facilities`,
  `products`, and `idempotency_records`), verify each attachment. A
  table-driven test is acceptable.
- Triggers attached to `auth.users` (for example `on_auth_user_created` /
  `handle_new_auth_user`) must cover the profile creation behavior and its
  guards: empty `full_name`, `full_name` over 100 characters, invalid phone
  number, and anonymous users being skipped.
- Trigger tests live under `test/integration/database/` because triggers are
  database objects that span features. Provision any required `auth.users`
  fixture through `test/testutils` before applying migrations.

## 4. Test Layout and Naming

Integration tests are colocated with the code they cover:

```
internal/<feature>/<usecase>/
  handler_test.go                 # unit tests, no Docker
  handler_integration_test.go     # integration tests
internal/<feature>/
  routes_integration_test.go      # feature-level flow across use cases
internal/<feature>/shared/repository/
  <file>_integration_test.go      # direct repository adapter tests
test/
  integration/database/           # trigger and database object tests
    migrations/                   # per-migration Observe → Migrate → Observe tests
  pact/                           # existing Pact provider test
  testutils/                      # shared integration-test helpers
```

Migration tests use the same naming, build tag, and external-package rules, but
live under `test/integration/database/migrations/` and use
`testutils.MigrationDB` instead of `testutils.Postgres` so each test controls the
exact migration version it runs against.

Rules:

- Integration test files use the `_integration_test.go` suffix and the build
  tag `//go:build integration` on the first line, followed by a blank line.
- Use an external test package (`package <usecase>_test`) for integration tests.
  This keeps tests against the public surface and avoids import cycles when the
  test needs the feature root package (`RegisterRoutes`).
- Use-case-specific tests live in the use-case directory. Tests that cover a
  flow spanning multiple use cases of the same feature live at the feature root.
- If a test genuinely spans multiple features, place it under `test/integration/`.
- Shared helpers live in `test/testutils/`. They are test-only infrastructure
  and must contain no feature business rules. Keep them generic: container
  startup, migration application, database reset, fixtures, and HTTP helpers.
  Feature-specific wiring stays in the feature's tests until it is reused, then
  it may be moved to `test/testutils`. Reusable provider fakes may live in
  `test/testutils/fakes`.
- `test/testutils` files do not need the `integration` build tag; only the test
  files importing it need the tag.

Example:

```go
//go:build integration

package register_test

import (
	"testing"

	"github.com/hezbims/kiossku-golang-be/test/testutils"
)

func TestRegister_Integration(t *testing.T) {
	db := testutils.Postgres(t)
	// wire ent client -> shared/repository -> service -> handler -> routes
	// with fake external providers, then exercise the HTTP endpoint.
	_ = db
}
```

## 5. Testcontainers and Database Setup

- Use `testcontainers-go` with its PostgreSQL module.
- Pin the PostgreSQL image tag to the Supabase project's major version declared
  in `supabase/config.jsonc` (`db.major_version`, currently `17`), so tests run
  against `postgres:17`. Keep the Atlas dev image in `atlas.hcl`
  (`postgres/17`) on the same major version. Update the Supabase config,
  `atlas.hcl`, and the testcontainers image together when upgrading.
- Start one container per package/test binary through `TestMain` or a cached
  helper in `test/testutils`, not one container per test function.
- Wait for database readiness using the container wait strategy; never use
  `time.Sleep`.
- Read the DSN from the container's mapped port; never use a developer's local
  `DATABASE_URL`.
- Apply the real migration directory with Atlas (`atlas migrate apply --url "$DSN"`,
  or the equivalent Atlas Go migration engine) as part of test setup. Do not
  hand-create application tables in test code.
- After Atlas migrations, apply `supabase/migrations/*.sql` in filename order
  when the directory exists. Atlas stays the authority for application tables;
  Supabase CLI migrations are replayed afterwards for Supabase-specific objects
  (Storage buckets and policies, `realtime.messages` policies, and similar).
  Failure in any Supabase migration must fail test setup and name the file. If
  `supabase/migrations/` does not exist yet, this step is a no-op.
- Some migrations are guarded on the Supabase-managed `auth.users` table. When a
  test needs those integration objects (for example the profile trigger),
  provision a minimal `auth.users` fixture explicitly in `test/testutils`
  before applying migrations. Keep the fixture minimal and test-only. If a
  Supabase CLI migration later references other Supabase-managed schemas (for
  example `storage` or `realtime`), add the minimal fixture needed in
  `test/testutils` before applying that migration; never skip the migration.
- Isolate tests by resetting application tables between tests (for example
  truncating feature tables in dependency order or per-test schema/data
  cleanup). Never truncate Atlas migration tracking tables.
- Migration tests must not share the full-chain database from
  `testutils.Postgres`. Use `testutils.MigrationDB(t)`, which provisions an
  isolated database per test, applies the minimal auth fixture, lets the test
  apply migrations up to and through specific versions, and drops the database
  on cleanup. See
  [Database migration testing rules](database-migration-testing.md).
- Rely on testcontainers cleanup (including Ryuk) to remove containers when the
  test binary finishes.

## 6. Wiring

Integration tests must assemble real dependencies in the same order as
`cmd/api/main.go`:

1. ent client connected to the testcontainer database.
2. `shared/repository` adapters.
3. Use-case services with real repository ports and fake external providers.
4. Handlers and middleware.
5. Feature `RegisterRoutes` on a Gin engine, or the minimal router needed for
   the use case.

Tests own their configuration and fakes. They must not call `main()`, load
developer `.env` files, bind production ports, or open real network connections.

## 7. Running Locally and in CI

Docker is required for integration tests.

```sh
# Unit tests only (no Docker required)
go test ./...

# Integration tests (build tag + Docker required)
go test -tags=integration ./...
```

- Integration tests must not be silently skipped when Docker is unavailable in
  CI. When a run fails to start a container, fail with a clear error.
- CI must run `go test -tags=integration ./...` in a job where Docker is
  available.
- Tests must be deterministic: no dependency on execution order, wall-clock
  timing, or data left by another test.
- Tests inside one package usually share the package database container, so do
  not call `t.Parallel()` on tests that mutate shared database state unless they
  use isolated data.

## 8. Review Checklist

Red flags:

- A feature or persistence change with no `*_integration_test.go` file.
- An exported repository adapter method has no direct integration test case.
- A database trigger created by `migrations/` has no behavior test.
- Integration test uses a fake repository or asserts only on mocked calls.
- Integration test creates tables with `Schema.Create` or raw ad-hoc DDL instead
  of applying `migrations/`.
- Integration test calls live Supabase, storage, mailer, or email/phone OTP
  services.
- Integration test fakes PostgreSQL, the repository, the handler/router, or
  other internal components instead of only external provider ports.
- Integration test is not behind the `integration` build tag.
- Integration test is skipped in CI because Docker is missing.
- Shared test helpers contain feature business logic or are placed in production
  packages instead of `test/testutils`.
- Migration change is not exercised by the integration suite.
- A new migration in `migrations/` or `supabase/migrations/` has no migration
  test under `test/integration/database/migrations/` that asserts observable
  behavior before and after the migration.
- A migration test uses `testutils.Postgres` (full chain) or only asserts that
  the migration runs without error instead of using Observe → Migrate → Observe.
