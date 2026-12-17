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
│   │   ├── handler.go           # HTTP boundary
│   │   ├── service.go           # Business rules / use cases
│   │   ├── repository.go        # Persistence
│   │   ├── dto.go               # Request/response contracts + mapping
│   │   ├── routes.go            # Route registration for this feature
│   │   └── errors.go            # Feature-specific typed errors
│   ├── product/                 # Feature: list, detail, create listing, image handling
│   │   └── ...                  # Same file layout as auth
│   └── platform/                # Shared infrastructure — no business logic
│       ├── config/              # Env/config loading
│       ├── database/            # ent client, soft-delete registration, transactions
│       ├── httpserver/          # Gin engine, base router, graceful shutdown
│       ├── middleware/          # Auth, request ID, logging, recovery, rate limiting
│       ├── requestctx/          # Neutral context keys (user ID, role) shared across features
│       ├── response/            # JSON envelope + error → HTTP mapping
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

### `handler.go` — HTTP boundary

- Binds and validates the request (`dto.go`, Gin binding), calls the service, writes the response.
- No business rules, no `ent`, no direct database access.
- Owns HTTP concerns only: status codes, headers, multipart parsing.

### `service.go` — business rules

- Implements use cases, authorization rules, and orchestration.
- Depends on repository interfaces and `platform` services (security, storage, mailer).
- Must not import `gin` or `ent`.
- Knows nothing about HTTP; errors are typed (see `errors.go`), not status codes.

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

### `errors.go` — typed errors

- Feature-specific sentinel/typed errors (not found, conflict, invalid credentials, etc.).
- Mapped to HTTP responses centrally in `platform/response`.

### `platform/*` — shared infrastructure

- No business logic, reusable by any feature.
- `platform/requestctx` exists so features can read request-scoped values (user ID) without
  importing another feature's package.

### `cmd/api/main.go` — composition root

- Loads config, opens the database/ent client, builds the router, wires repositories → services →
  handlers, starts the server, and shuts it down gracefully.
- Manual dependency injection only; no DI framework.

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
        ├── handler   → service
        ├── service   → repository, platform/*
        └── repository → ent, platform/database
```

- Dependencies point **inward**: handler → service → repository → database.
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
