# Kiossku Backend

Go backend for Kiossku (Android client lives in `../Kiossku-Android`).

Stack: **Gin** + **ent** + **Atlas** (versioned migrations).

## Prerequisites

- Go 1.27+
- PostgreSQL 18+
- Atlas CLI
- Docker (for the disposable Atlas dev database)

## Project Structure

```
.
├── atlas.hcl                    # Atlas config: ent source, dev DB, manual-object excludes
├── cmd/
│   ├── api/main.go              # Composition root: config → database → router → serve
│   └── seed/main.go             # Idempotent reference-data seeder
├── ent/
│   ├── generate.go              # --feature intercept,sql/upsert
│   ├── schema/                  # Source of truth for tables, constraints, and indexes
│   │   ├── user.go
│   │   ├── property_type.go
│   │   ├── facility.go
│   │   ├── product.go
│   │   ├── product_image.go
│   │   ├── product_facility.go
│   │   └── types.go
│   ├── mixin/                   # Time and SoftDelete mixins
│   └── ...                      # Generated client code
├── migrations/                  # Atlas versioned migrations + atlas.sum
├── internal/
│   ├── auth/                    # Feature: guest, login, register, refresh, logout, profile
│   │   ├── handler.go           # HTTP boundary and request orchestration
│   │   ├── service.go           # Business rules / domain operations
│   │   ├── repository.go        # Persistence
│   │   ├── dto.go               # Request/response contracts + mapping
│   │   ├── routes.go            # Route registration for this feature
│   │   ├── errors.go            # Typed ErrorCode enum and domain errors
│   │   └── translator.go        # ErrorCode → HTTP status + user-facing message
│   ├── product/                 # Feature: list, detail, create listing, image handling
│   │   └── ...                  # Same file layout as auth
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
│       └── mailer/              # Verification email delivery
└── test/
    └── pact/                    # Pact provider verification against the Android contract
```

## Layer Responsibilities

Each feature package (`auth`, `product`) is organized by **layer as files**, not as
sub-packages. A single feature package keeps a change local while still separating
concerns by file name.

### `handler.go` — HTTP boundary and request orchestration

- Owns HTTP concerns: status codes, headers, body decoding, multipart parsing, and writing responses.
- Calls domain operations on the service and asks `translator.go` to map domain error codes to HTTP statuses and messages before writing the response with `platform/response`.
- Reads idempotency context helpers from `platform/middleware` (record ID, retry flag, skip-persistence flag) when needed; the idempotency lifecycle itself lives in the middleware.
- May depend on boundary infrastructure ports (for example limiters) wired in `main.go`; must not implement pure business rules or access `ent` directly for feature persistence.

### `service.go` — business rules and domain orchestration

- Implements use cases, authorization rules, and domain orchestration.
- Exposes small domain operations when a boundary workflow needs to coordinate them (for example `CheckUniqueness`, `SignUp`, `Reconcile`).
- Depends on repository interfaces and domain/provider ports (security, storage, mailer, Supabase Auth).
- Must not import `gin`, `ent`, `net/http`, `platform/idempotency`, or `platform/response`.
- Must not know about HTTP status codes, response envelopes, headers, or `Idempotency-Key`.
- Errors are typed domain errors (see `errors.go`), never `int` HTTP statuses.

### `repository.go` — persistence

- The only place that touches `*ent.Client` for this feature.
- Exposes domain-oriented methods (`FindByEmail`, `ListPublished`, `CreateWithImages`).
- Returns domain/ent models; no HTTP types.
- Transaction boundaries are owned here or by a `platform/database` helper.

### `dto.go` — API contracts

- Request and response structs with JSON/form/multipart tags.
- Explicit mapping to and from models. **Never serialize ent entities directly**.
- Mirrors the Android client contract: `{"data": ..., "message": ...}` on success,
  `{"errors": [{"type": ..., "message": ...}], "message": ...}` for validation errors.

### `routes.go` — route registration

- Registers the feature's routes and middleware on a `*gin.RouterGroup`.
- `cmd/api/main.go` stays a thin composition root that calls each feature's `RegisterRoutes`.

### `errors.go` — typed errors and ErrorCode enum

- Defines the typed `ErrorCode` string enum (the stable API error `type` values) and feature-specific sentinel/typed errors (validation codes, pending/rate-limited outcomes, etc.).
- Domain errors carry codes only: no HTTP status, no user-facing messages, no response envelope.
- Use typed string constants, not `iota` integers, so codes stay stable in JSON contracts and logs.

### `translator.go` — presentation translation

- The only place that maps `ErrorCode` values to HTTP status codes and user-facing messages.
- Converts domain errors (`ValidationError`, `ErrRateLimited`, `ErrRegistrationPending`) into HTTP error items for `platform/response`.
- Unknown codes fall back to `INTERNAL_ERROR`/500 without leaking internal details.
- Contains no `gin`, `ent`, or business rules; the handler remains responsible for writing and persisting the translated response.

### `platform/*` — shared infrastructure

- No business logic, reusable by any feature.
- `platform/idempotency` owns the generic `Store` contract and its ent-backed `Repository` for boundary-level request deduplication; feature services must not depend on it.
- `platform/requestctx` exists so features can read request-scoped values (user ID) without
  importing another feature's package.

### `cmd/api/main.go` — composition root

- Loads config, opens the database/ent client, builds the router, wires repositories → services →
  handlers, starts the server, and shuts it down gracefully.
- Manual dependency injection only; no DI framework.

## Transport vs Domain Boundary Rules

Keep HTTP and idempotency concerns out of the domain layer:

- Transport concerns belong in `handler.go`, `translator.go`, and `platform/middleware`: HTTP status codes, headers (`Idempotency-Key`), request hashing, rate limiting, response envelope rendering, and translating domain codes to HTTP statuses/messages.
- Domain code returns typed `ErrorCode` values only. User-facing error messages and status codes live exclusively in `translator.go`, not in `service.go`, `validation.go`, or `errors.go`.
- The idempotency lifecycle belongs in `platform/middleware.Idempotency`, using the generic `idempotency.Store` port wired in `main.go`. The middleware owns `Find`, `Reserve`, request-hash conflict checks, replaying stored responses, `MarkSucceeded`/`MarkFailed`, TTLs, and grace periods. Features configure scope/subject and may supply an optional `OnPending` callback (for example registration reconciliation in `auth/middleware.go`).
- Handlers can read `IdempotencyRecord`, `IsIdempotencyRetry`, and call `SkipIdempotencyPersistence` for local validation failures that should not consume the key.
- Idempotency records store the rendered HTTP response (status code and JSON body). That representation is boundary-specific and must not be produced by the service.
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
- `service.go` imports `platform/idempotency` or `platform/response`.
- `service.go`, `validation.go`, or `errors.go` contains user-facing message strings or an HTTP status mapped to a domain code.
- A new `ErrorCode` has no entry in `translator.go` (covered by the translator completeness test).
- A service test needs an idempotency fake or checks an HTTP status code.
- `handler.go` contains pure business rules or touches `ent` directly.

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

- `ent/schema` is the source of truth for tables, columns, constraints, and regular indexes.
- Generate ent code with:

  ```sh
  go generate ./ent
  ```

- Generate a migration with:

  ```sh
  atlas migrate diff <name> --env local
  ```

- Apply migrations with:

  ```sh
  atlas migrate apply --env local --url "$DATABASE_URL"
  ```

- Do not use `client.Schema.Create` (auto-migrate) in production.

### Manual migration objects

`migrations/*_add_functional_indexes_and_triggers.sql` contains objects ent cannot express:

- `(province->>'name')`, city, district, and village expression indexes
- `set_updated_at()` and the `updated_at` triggers for `users`, `property_types`,
  `facilities`, and `products`
- `ON UPDATE CASCADE` on lookup-code foreign keys

These object names are listed in `atlas.hcl` under `migration.exclude` so `atlas migrate diff`
does not drop them. If one of these objects changes, add a new manual migration and keep the
exclude list in sync. The functional indexes and triggers are intentionally outside the ent
schema.

### Reference data

Reference-data seeds exist in two places:

- `migrations/*_seed_reference_data.sql` for deployments
- `cmd/seed/main.go` for local/development runs

Run the Go seeder with:

```sh
DATABASE_URL="postgres://..." go run ./cmd/seed
```

Keep the seed values in both places in sync.

## Dependency Rules

```
cmd/api
  └── internal/<feature>
        ├── handler   → service, boundary infrastructure (limiter, response, middleware context helpers)
        ├── service   → repository interfaces, provider/domain ports
        └── repository → ent, platform/database
```

- Dependencies point **inward**: handler → service → repository → database.
- Feature routes configure platform middleware (rate limiting, idempotency) with ports such as `idempotency.Store` whose implementations are wired in `main.go`; handlers must not access `ent` directly for feature persistence.
- The service must not import `gin`, `ent`, `net/http`, `platform/idempotency`, or `platform/response`.
- A feature must **not import another feature**. If cross-feature access is needed, define a small
  interface in the consumer and wire the implementation in `main.go`.
- Shared request-scoped values live in `platform/requestctx`, not in `auth`.
- Layer separation inside a feature is enforced by convention (one Go package). If a hard boundary
  is ever needed, split that feature into sub-packages later.

## API Base Path

The Android client uses `.../be-api/v1/` with `auth/` and `product/` sub-paths. Keep the router
prefix configurable so local, staging, and production base URLs can differ.

## Registration API

`POST /api/auth/register` validates registration data and signs the user up through Supabase Auth. The request requires an `Idempotency-Key` UUID v4 header and accepts `email`, `full_name`, `password`, `phone_country_code`, and `phone_number`.

Idempotency handling for registration is configured in `middleware.go` using `platform/middleware.Idempotency`, with an `OnPending` callback that reconciles pending signups; the service exposes domain operations and must remain unaware of HTTP and idempotency records.

Configuration is documented in `.env.example`. In particular, the server needs `SUPABASE__PUBLISHABLE_KEY` (or `SUPABASE__ANON_KEY`) for signup and `DATABASE_URL` for profile/attempt storage and `auth.users` lookups.

Phone verification via Supabase is intentionally deferred; phone is stored as `public.users.phone_e164` for now.

### Pact provider verification

The provider contract test is behind the `pact` build tag because it requires the Pact FFI library:

```sh
go run github.com/pact-foundation/pact-go/v2 install
go test -tags=pact ./test/pact
```

## Next Steps

1. Implement `auth` login/profile features and backend Supabase JWT verification.
2. Implement `product` (list, detail, create) and image storage.
3. Add refresh-token and email-verification token tables for revocation and one-time use if needed alongside Supabase Auth.
4. Add phone verification flow when required.
