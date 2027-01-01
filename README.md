# Kiossku Backend

Go backend for Kiossku (Android client lives in `../Kiossku-Android`).

Stack: **Gin** + **ent** + **Supabase** (versioned SQL migrations).

## Prerequisites

- Go 1.27+
- PostgreSQL 17 (major version must match `db.major_version` in `supabase/config.jsonc` and the Supabase project)
- Supabase CLI (installed as a dev dependency; `pnpm install`)
- Docker (for integration tests)

## Project Structure

```
.
├── cmd/
│   └── api/main.go              # Composition root: config → database → router → serve
├── ent/
│   ├── generate.go              # --feature intercept,sql/upsert
│   ├── schema/                  # Ent entity model (migrations are manual SQL)
│   │   ├── user.go
│   │   ├── property_type.go
│   │   ├── facility.go
│   │   ├── product.go
│   │   ├── product_image.go
│   │   ├── product_facility.go
│   │   └── types.go
│   ├── mixin/                   # Time and SoftDelete mixins
│   └── ...                      # Generated client code
├── supabase/
│   ├── config.jsonc             # Supabase CLI configuration
│   ├── migrations/              # Sole migration history (regular + sbmigration files)
│   └── README.md
├── internal/
│   ├── auth/                    # Feature: register, login, refresh, logout, profile, ...
│   │   ├── shared/              # Code shared by multiple auth use cases (no Go files here)
│   │   │   ├── domain/          # ErrorCode enum, ValidationError, shared models/constants
│   │   │   │   └── errors.go
│   │   │   ├── presentation/    # ErrorCode → HTTP status + user-facing message
│   │   │   │   └── translator.go
│   │   │   └── repository/      # Persistence adapter shared by auth use cases
│   │   │       └── repository.go
│   │   ├── register/            # Use case: POST /auth/register
│   │   │   ├── handler.go       # HTTP boundary and request orchestration
│   │   │   ├── service.go       # Business rules / domain operations
│   │   │   ├── dto.go           # Request/response contracts + mapping
│   │   │   ├── validation.go    # Input validation and normalization
│   │   │   ├── errors.go        # Use-case-specific typed/sentinel errors
│   │   │   ├── middleware.go    # Use-case idempotency/rate-limit configuration
│   │   │   ├── translator.go    # Optional: use-case errors → ErrorCode translations
│   │   │   └── *_test.go
│   │   ├── login/               # Use case: login (same file layout as register)
│   │   ├── profile/             # Use case: profile (same file layout as register)
│   │   ├── routes.go            # Composition only: wires use-case routes + middleware
│   │   └── doc.go
│   ├── product/                 # Feature: create listing, list, detail
│   │   ├── shared/
│   │   │   ├── domain/
│   │   │   ├── presentation/
│   │   │   └── repository/
│   │   ├── create/              # Use case: create listing + image handling
│   │   ├── list/                # Use case: list products
│   │   ├── detail/              # Use case: product detail
│   │   ├── routes.go
│   │   └── doc.go
│   └── platform/                # Shared infrastructure — no business logic
│       ├── config/              # Env/config loading
│       ├── database/            # ent client, soft-delete registration, transactions
│       ├── httpserver/          # Gin engine, base router, graceful shutdown
│       ├── idempotency/         # Generic Store contract + ent persistence for boundary request deduplication
│       ├── middleware/          # Auth, request ID, logging, recovery, rate limiting
│       ├── requestctx/          # Neutral context keys (user ID, role) shared across features
│       ├── response/            # JSON success/error envelope writing and marshaling
│       ├── security/            # JWT issuing/verification, password hashing
│       ├── storage/             # Product image upload (local disk or object storage)
│       ├── worker/              # Periodic background job runner with graceful shutdown
│       │   └── jobs/            # One file per job constructor (idempotency cleanup, limiter sweep)
│       └── mailer/              # Verification email delivery
└── test/
    └── pact/                    # Pact provider verification against the Android contract
```

## Layer Responsibilities

Each feature (`auth`, `product`) is organized by **use-case packages**. A use-case
folder (`register`, `login`, `product/create`, ...) contains that use case's layers as
files, so a change to one flow stays local while layers are still separated by file
name. Code needed by more than one use case lives in the feature's `shared/`
subpackages (`domain`, `presentation`, `repository`). The feature root package is
composition only (`routes.go`, `doc.go`).

### Inside a use-case package (`internal/<feature>/<usecase>/`)

#### `handler.go` — HTTP boundary and request orchestration

- Owns HTTP concerns for that use case: status codes, headers, body decoding, multipart parsing, and writing responses.
- Calls domain operations on the use-case service and asks the translator (`shared/presentation`, plus an optional use-case translator for sentinel errors) to map domain error codes to HTTP statuses and messages before writing the response with `platform/response`. Transport-level failures (malformed/oversized body, invalid or conflicting idempotency key, rate limiting, unexpected internal errors) are not domain errors: write only the HTTP status with an empty body via `response.WriteStatus`.
- Reads idempotency context helpers from `platform/middleware` (record ID, retry flag, skip-persistence flag) when needed; the idempotency lifecycle itself lives in the middleware.
- May depend on boundary infrastructure ports (for example limiters) wired in `main.go`; must not implement pure business rules or access `ent` directly for feature persistence.

#### `service.go` — business rules and domain orchestration

- Implements that single use case: authorization rules and domain orchestration.
- Exposes small domain operations when the boundary workflow needs to coordinate them (for example `CheckUniqueness`, `SignUp`, `Reconcile`).
- Depends on narrow ports declared in the use-case package (repository and provider interfaces such as security, storage, mailer, Supabase Auth). The concrete repository adapter lives in `shared/repository` and is wired in `main.go`.
- Must not import `gin`, `ent`, `net/http`, `platform/idempotency`, `platform/response`, `shared/repository`, or another use-case package.
- Must not know about HTTP status codes, response envelopes, headers, or `Idempotency-Key`.
- Errors are typed domain errors (see `errors.go`), never `int` HTTP statuses.

#### `dto.go` — API contracts

- Request and response structs with JSON/form/multipart tags for this use case.
- Explicit mapping to and from models. **Never serialize ent entities directly**.
- Mirrors the Android client contract: `{"data": ..., "message": ...}` on success, and `{"errors": [{"type": ..., "message": ...}], "message": ...}` for domain validation errors. Transport-level failures carry no body.

#### `validation.go` — input validation and normalization

- Validates and normalizes this use case's request data and returns typed `ErrorCode` values only.
- Must not contain HTTP statuses, user-facing messages, or transport types.
- If validation/normalization is needed by a second use case, move it to `shared/domain` instead of importing another use case.

#### `errors.go` — use-case errors

- Defines use-case-specific sentinel/typed errors (for example `ErrRateLimited`, `ErrRegistrationPending`) and provider-error mapping for this flow.
- Domain errors carry codes only: no HTTP status, no user-facing messages, no response envelope. Transport outcomes such as rate limiting or internal failures are not domain error codes; sentinels like `ErrRateLimited` are mapped directly to a bare status by the handler.
- Use typed string constants, not `iota` integers, so codes stay stable in JSON contracts and logs.

#### `middleware.go` — use-case boundary middleware (optional)

- Configures use-case-specific boundary behavior on top of `platform/middleware`: idempotency scope/subject, `OnPending` reconciliation, and rate-limit identifier extraction.
- Belongs to the use case because it consumes that use case's request body/DTO and validation.
- Generic idempotency/rate-limit lifecycle stays in `platform/middleware`.

#### `translator.go` — use-case error mapping (optional)

- Maps use-case sentinel errors (for example `ErrRegistrationPending`) to `ErrorCode` values or to translated errors from `shared/presentation`. Errors with no domain code (rate limiting, internal failures) yield a bare HTTP status only.
- Does not define HTTP statuses or user-facing message strings; those belong exclusively to `shared/presentation`.

#### Tests (`*_test.go`)

- Live next to the use-case files they cover, with fakes implementing only the narrow ports that use case needs.
- Handler/middleware tests cover HTTP and idempotency behavior; service tests assert domain results and error codes only.

### Shared packages inside a feature (`internal/<feature>/shared/`)

`shared/` is a grouping folder only; it contains no Go files. Do not prefix it or
other folders with `_`: Go tools ignore directories beginning with `_` or `.` during
wildcard commands (`go test ./...`, `go vet ./...`), which silently skips their tests.

#### `shared/domain/` — shared domain types

- Defines the feature's `ErrorCode` string enum (the stable API error `type` values), `ValidationError`, and shared models/value objects/constants used by multiple use cases.
- Domain errors carry codes only: no HTTP status, no user-facing messages, no response envelope, no `gin`, `ent`, or platform transport packages.
- `ErrorCode` is reserved for domain/business failures only (validation, conflicts, pending/failed use-case outcomes). Transport-level outcomes — invalid/malformed request bodies, invalid or conflicting `Idempotency-Key`, request in progress, rate limiting, internal errors — must never be `ErrorCode` values.
- Must not import use-case packages, the feature root package, `shared/presentation`, or `shared/repository`.
- All `ErrorCode` values live here because `shared/presentation` translates them; do not define error codes inside use-case packages.

#### `shared/presentation/` — presentation translation

- The only place that maps domain `ErrorCode` values to HTTP status codes and user-facing messages.
- Converts domain errors (`ValidationError`, etc.) into HTTP error items for `platform/response`.
- Transport-level failures (400 malformed request, 400 invalid `Idempotency-Key`, 409 conflict/in-progress, 429 rate limited, 500 internal error) have no domain code and produce only an HTTP status with an empty body; middleware and handlers write them with `response.WriteStatus`.
- Unknown codes fall back to a bare 500 without leaking internal details.
- Contains no `gin`, `ent`, or business rules; the handler remains responsible for writing and persisting the translated response.
- Covered by the translator completeness test: every `ErrorCode` in `shared/domain` must have a translation.

#### `shared/repository/` — shared feature persistence

- The only place that touches `*ent.Client` and feature-specific SQL (for example `auth.users`) for this feature.
- Implements the narrow interfaces declared by use-case packages; exposes domain-oriented methods (`FindByEmail`, `ListPublished`, `CreateWithImages`).
- Returns `shared/domain` models or simple values to services; never exposes ent entities through service interfaces. No HTTP types.
- Transaction boundaries are owned here or by a `platform/database` helper.
- Must not import use-case packages or the feature root package.

### Feature root (`internal/<feature>/routes.go`, `doc.go`)

- `routes.go` is composition only: it registers the feature's routes and use-case middleware on a `*gin.RouterGroup` and wires use-case handlers, shared helpers, and platform middleware.
- Imports use-case packages and `shared/*`; contains no business rules, DTO/validation logic, or handler bodies.
- Use-case packages must never import the feature root package (that would create an import cycle, since the root imports the use cases).
- `cmd/api/main.go` stays a thin composition root that calls each feature's `RegisterRoutes`.

### `platform/*` — shared infrastructure

- No business logic, reusable by any feature.
- `platform/idempotency` owns the generic `Store` contract and its ent-backed `Repository` for boundary-level request deduplication; feature services must not depend on it.
- `platform/requestctx` exists so features can read request-scoped values (user ID) without
  importing another feature's package.
- `platform/worker` is a generic periodic job runner with per-run timeouts and graceful shutdown;
  concrete jobs live in `platform/worker/jobs` with one constructor per file
  (for example `jobs.CleanupIdempotency` and `jobs.CleanupRateLimiter`).

### `cmd/api/main.go` — composition root

- Loads config, opens the database/ent client, builds the router, wires `shared/repository` →
  use-case services → handlers → feature `RegisterRoutes`, starts the server, and shuts it down gracefully.
- Manual dependency injection only; no DI framework.

## Transport vs Domain Boundary Rules

Keep HTTP and idempotency concerns out of the domain layer:

- Transport concerns belong in use-case `handler.go` / `middleware.go`, `shared/presentation`, and `platform/middleware`: HTTP status codes, headers (`Idempotency-Key`), request hashing, rate limiting, response envelope rendering, and translating domain codes to HTTP statuses/messages.
- Domain code returns typed `ErrorCode` values only. User-facing error messages and status codes live exclusively in `shared/presentation`, not in `service.go`, `validation.go`, `errors.go`, or `shared/domain`.
- Only domain/validation failures use the `{"errors":[...]}` envelope. Transport-level failures (malformed body, invalid or conflicting `Idempotency-Key`, request still in progress, rate limiting, internal errors) return a bare HTTP status with an empty body and no `Content-Type`; they must not be added to the domain `ErrorCode` enum. Provider outcomes such as a throttled signup map to a use-case sentinel (for example `ErrRateLimited`) and the handler writes the bare status.
- The idempotency lifecycle belongs in `platform/middleware.Idempotency`, using the generic `idempotency.Store` port wired in `main.go`. The middleware owns `Find`, `Reserve`, request-hash conflict checks, replaying stored responses, `MarkSucceeded`/`MarkFailed`, TTLs, and grace periods. Features configure scope/subject and may supply an optional `OnPending` callback (for example registration reconciliation in `internal/auth/register/middleware.go`).
- Handlers can read `IdempotencyRecord`, `IsIdempotencyRetry`, and call `SkipIdempotencyPersistence` for local validation failures that should not consume the key.
- Idempotency records store the rendered HTTP response (status code plus optional JSON body). Transport failures are stored and replayed as status-only responses with an empty body. That representation is boundary-specific and must not be produced by the service.
- The service exposes domain operations and returns domain results or typed errors. When an external operation has an ambiguous outcome (timeout or 5xx), the service can return a domain error such as `ErrRegistrationPending` or expose a granular `Reconcile` operation; the handler or `OnPending` callback decides when to call it.
- Do not pass idempotency keys or idempotency records into service methods. If the provider needs a correlation marker, pass it as an opaque attempt ID that the domain treats as data, not as an orchestration concept.
- Service tests must not use idempotency fakes or assert HTTP status codes. Idempotency and HTTP behavior belong in handler/middleware tests.

Examples:

```go
// Wrong: HTTP status and idempotency key leaked into the domain service.
Register(ctx context.Context, key uuid.UUID, req RegisterRequest) (RegisterResult, error)

// Right: granular domain operations; the handler orchestrates them.
CheckUniqueness(ctx context.Context, input RegisterInput) ([]ErrorCode, error)
SignUp(ctx context.Context, input RegisterInput, attemptID uuid.UUID) (RegisterResult, error)
Reconcile(ctx context.Context, email string, attemptID uuid.UUID) (RegisterResult, bool, error)
```

Review red flags:

- `service.go` references `http.Status*`, `*gin.Context`, `Idempotency-Key`, `idempotency.Record`, JSON response bodies, or `json.RawMessage`.
- `service.go` imports `gin`, `ent`, `platform/idempotency`, `platform/response`, `shared/repository`, or another use-case package.
- A use-case `service.go`, `validation.go`, `errors.go`, `translator.go`, or `shared/domain` contains user-facing message strings or an HTTP status mapped to a domain code.
- A transport-level concern is modeled as an `ErrorCode` in `shared/domain` (for example `IDEMPOTENCY_KEY_INVALID`, `IDEMPOTENCY_KEY_CONFLICT`, `IDEMPOTENCY_IN_PROGRESS`, `INVALID_REQUEST`, `RATE_LIMITED`, `INTERNAL_ERROR`).
- A middleware or handler writes a JSON error envelope for a transport-level failure instead of a bare status with an empty body.
- A new `ErrorCode` in `shared/domain` has no entry in `shared/presentation/translator.go` (covered by the translator completeness test).
- A service test needs an idempotency fake or checks an HTTP status code.
- `handler.go` contains pure business rules or touches `ent` directly.
- A use case imports another use case, the feature root package, or `shared/repository` directly from a service instead of declaring a narrow port.
- A `shared/*` package imports a use-case package or the feature root package.
- Feature `routes.go` contains business rules, DTO/validation logic, or handler bodies.
- A shared folder inside a feature is added as a single mixed package (for example `shared/repository.go` + `shared/translator.go`) or prefixed with `_`.

## Data Model

| Table | Notes |
|---|---|
| `users` | UUID v7 PK, soft delete, profile data (`full_name`); auth identity is managed by Supabase Auth |
| `property_types` | `code` PK, seeded |
| `facilities` | `code` PK, seeded |
| `products` | UUID v7 PK, JSONB region payloads, enum/check constraints |
| `product_images` | UUID v7 PK, ordered per product, cascade delete |
| `product_facilities` | Composite PK `(product_id, facility_code)` via ent edge schema |

### Soft delete

- `users.deleted_at` is `NULL` for active users.
- Queries through the ent user client automatically add `deleted_at IS NULL`.
- Delete mutations are converted into updates that set `deleted_at`.
- Use `mixin.SkipSoftDelete(ctx)` to include or permanently delete soft-deleted rows.

## Database & Migrations

- `supabase/migrations/` is the sole migration authority and single timeline for all database objects.
- `ent/schema/` remains the Go entity model and generated code source, but migrations are written manually as SQL.
- Migrations are split into two classes:
  - Regular migration: `<timestamp>_<name>.sql`, no Supabase dependency, must run on plain PostgreSQL.
  - Supabase-dependent migration: `<timestamp>_sbmigration_<name>.sql`, for anything referencing Supabase-managed schemas, roles, functions, publications, or platform objects.
- `sbmigration` may depend on regular migrations, but a regular migration must never depend on a `sbmigration`. If Supabase is replaced, only the `sbmigration` files need to be skipped or rewritten.
- Full rules, naming, dependency direction, and workflow are defined in [Database migration rules](docs/rules/database-migrations.md).
- Every new migration must include a migration test that follows Observe → Migrate → Observe. See [Database migration testing rules](docs/rules/database-migration-testing.md).

Quick reference:

```sh
go generate ./ent
supabase migration new <name>                 # regular migration
supabase migration new sbmigration_<name>    # Supabase-dependent migration
supabase db reset                            # rebuild local Supabase database from scratch
supabase db push                             # apply pending migrations to hosted project
```

- Do not use `client.Schema.Create` (auto-migrate) in production.
- Reference-data seeds live in the regular baseline migration (`20270101000000_init_schema.sql`); there is no separate seeder to keep in sync.
- The baseline has two migrations: `20270101000000_init_schema.sql` (application schema, functions, triggers, seeds) and `20270101000001_sbmigration_auth_user_profile_trigger.sql` (Auth profile trigger, `auth.users` FK, and trigger on `auth.users`).

## Testing

- **Every new feature or use case, and every behavior change touching persistence, transactions, or an HTTP flow, MUST include an integration test backed by a real PostgreSQL database via `testcontainers-go`.** A feature with only unit tests and fake repositories is not complete.
- Integration tests must replay the real `supabase/migrations/` files in order (never `client.Schema.Create`), use the real `shared/repository`, and exercise the real HTTP handler/router. Only external providers (Supabase Auth, storage, mailer, email/phone OTP delivery) are faked through their ports.
- Integration tests run PostgreSQL 17 (`postgres:17`) via `testcontainers-go`, matching `db.major_version` in `supabase/config.jsonc` and the Supabase project. Update the testcontainers image when upgrading the Supabase PostgreSQL major version.
- Every exported repository adapter method must have at least one direct integration test case, and every database trigger installed by `supabase/migrations/` must have a behavior integration test (`test/integration/database/`).
- Every new migration in `supabase/migrations/` must have a migration test under `test/integration/database/migrations/` using `testutils.MigrationDB` (isolated database per test, version-pinned via `ApplyMigrations`), not the full-chain `testutils.Postgres` database. Full rules are in [Database migration testing rules](docs/rules/database-migration-testing.md).
- Unit tests remain mandatory for pure domain logic, validation, translators, and handler/middleware behavior. They must not require Docker.
- Integration tests are colocated with the code (`*_integration_test.go`), behind the `integration` build tag, and use an external test package (`package <usecase>_test`). Shared test helpers live in `test/testutils/`.
- Run unit tests with `go test ./...` and integration tests (Docker required) with `go test -tags=integration ./...`. CI must run the integration suite and must not silently skip it when Docker is unavailable.
- Full rules, lifecycle, naming, and review checklist are defined in [Integration testing rules](docs/rules/integration-testing.md).

## Dependency Rules

```
cmd/api
  └── internal/<feature>                     (root package: routes.go, doc.go)
        ├── routes            → use cases, shared/*, platform/*
        ├── <usecase>/
        │     ├── handler     → service, translators, boundary infrastructure
        │     ├── service     → use-case ports (declared locally), shared/domain
        │     └── dto/validation/errors/middleware (stay in the use-case package)
        └── shared/
              ├── domain       → stdlib only
              ├── presentation → shared/domain, platform/response
              └── repository   → shared/domain, ent, platform/database
```

- Dependencies point **inward**: handler → service → ports ← repository implementation;
  the concrete `shared/repository` adapter is wired in `main.go`, not imported by services.
- Feature root routes configure platform middleware (rate limiting, idempotency) with ports such as
  `idempotency.Store` whose implementations are wired in `main.go`; handlers must not access `ent`
  directly for feature persistence.
- A use-case service must not import `gin`, `ent`, `net/http`, `platform/idempotency`,
  `platform/response`, `shared/repository`, or another use case.
- Use cases inside the same feature must **not import each other**. If logic is shared by multiple
  use cases, move pure logic to `shared/domain` and persistence to `shared/repository` (with narrow
  interfaces declared in each use-case package).
- `shared/*` packages must **not import use-case packages or the feature root package**. Use-case
  packages must **not import the feature root package** either; the root imports use cases, never the
  reverse.
- A feature must **not import another feature**. If cross-feature access is needed, define a small
  interface in the consumer and wire the implementation in `main.go`.
- Shared request-scoped values live in `platform/requestctx`, not in `auth`.
- Layer separation between use cases and shared packages is enforced by Go packages; inside a
  use-case package, layers are separated by file name (`handler.go`, `service.go`, etc.) — do not
  create nested layer sub-packages inside a use case.
- Inside `shared/`, keep separate packages per concern (`domain`, `presentation`, `repository`) and
  not one mixed `shared` package: in Go, importing one file's package pulls in all dependencies of
  that package.
- Do not use `utils`/`common` packages, and do not prefix feature sub-folders with `_` (Go tooling
  ignores `_`/`.` directories in `./...` patterns). Use the `shared/<concern>` grouping instead.

## API Base Path

The Android client uses `.../be-api/v1/` with `auth/` and `product/` sub-paths. Keep the router
prefix configurable so local, staging, and production base URLs can differ.

## Registration API

`POST /api/auth/register` validates registration data and signs the user up through Supabase Auth. The request requires an `Idempotency-Key` UUID v4 header and accepts `email`, `full_name`, `password`, `phone_country_code`, and `phone_number`.

Idempotency handling for registration is configured in `internal/auth/register/middleware.go` using `platform/middleware.Idempotency`, with an `OnPending` callback that reconciles pending signups; the service exposes domain operations and must remain unaware of HTTP and idempotency records.

Configuration is documented in `.env.example`. In particular, the server needs `SUPABASE__PUBLISHABLE_KEY` (or `SUPABASE__ANON_KEY`) for signup and `DATABASE_URL` for profile/attempt storage and `auth.users` lookups.

Phone verification via Supabase is intentionally deferred; phone is stored as `public.users.phone_e164` for now.

### Pact provider verification

The provider contract test is behind the `pact` build tag because it requires the Pact FFI library.

Installing system-wide writes to `/usr/local/lib` and therefore needs root/sudo:

```sh
sudo env "PATH=$PATH" go run github.com/pact-foundation/pact-go/v2 install
go test -tags=pact ./test/pact
```

To install to a user-writable location instead (no sudo needed):

```sh
export PACT_GO_LIB_DOWNLOAD_PATH="$HOME/.pact/lib"
mkdir -p "$PACT_GO_LIB_DOWNLOAD_PATH"
go run github.com/pact-foundation/pact-go/v2 install --libDir "$PACT_GO_LIB_DOWNLOAD_PATH"
export CGO_LDFLAGS="-L$PACT_GO_LIB_DOWNLOAD_PATH -Wl,-rpath,$PACT_GO_LIB_DOWNLOAD_PATH"
go test -tags=pact ./test/pact
```

`CGO_LDFLAGS` lets the linker find `libpact_ffi` and embeds an rpath so the
compiled test binary can load it at runtime. Set it in each shell (or your shell
profile) whenever running the Pact test. On Linux, `LD_LIBRARY_PATH` can be used
at runtime instead of the rpath.
