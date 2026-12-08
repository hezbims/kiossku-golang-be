# Kiossku Backend

Go backend for Kiossku (Android client lives in `../Kiossku-Android`).

Stack: **Gin** + **ent** + **Atlas** (versioned migrations).

## Project Structure

```
.
├── cmd/
│   └── api/
│       └── main.go              # Composition root: config → database → router → serve → graceful shutdown
├── ent/
│   ├── generate.go              # go:generate directive for ent code generation
│   └── schema/                  # ent schemas — the single source of truth for the database
├── migrations/                  # Atlas versioned migrations (.sql + atlas.sum)
├── internal/
│   ├── auth/                    # Feature: guest, login, register, refresh, logout, email verification, profile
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
│       ├── database/            # ent client + transaction helpers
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

- Implements use cases, authorization rules, and orchestration (e.g. "guest may read, user may create").
- Depends on repository interfaces and `platform` services (security, storage, mailer).
- Must not import `gin` or `ent`.
- Knows nothing about HTTP; errors are typed (see `errors.go`), not status codes.

### `repository.go` — persistence

- The only place that touches `*ent.Client` for this feature.
- Exposes domain-oriented methods (`FindByEmail`, `ListPublished`, `CreateWithImages`), not a generic CRUD wrapper.
- Returns domain/ent models; no HTTP types.
- Transaction boundaries are owned here or by a `platform/database` helper, not by handlers.

### `dto.go` — API contracts

- Request and response structs with JSON/form/multipart tags.
- Explicit mapping to and from models. **Never serialize ent entities directly** — it leaks edges,
  internal fields, and makes the API unstable.
- Mirrors the Android client contract: `{"data": ..., "message": ...}` on success,
  `{"errors": [{"type": ..., "message": ...}], "message": ...}` for validation errors.

### `routes.go` — route registration

- Registers the feature's routes and middleware on a `*gin.RouterGroup`.
- Keeps the route table next to the handlers instead of one global route file.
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

## Database & Migrations

- `ent/schema` is the source of truth. Do **not** maintain hand-written database entities.
- Generate code with `go generate ./ent` (see `ent/generate.go`).
- Generate versioned migrations with Atlas:

  ```sh
  atlas migrate diff <name> \
    --dir "file://migrations" \
    --to "ent://ent/schema" \
    --dev-url "docker://<dialect>/<version>/<db>"
  ```

- Apply migrations with `atlas migrate apply`, not `client.Schema.Create` (auto-migrate) in production.
- Add `atlas migrate lint` to CI to catch destructive or data-dependent changes.

## API Base Path

The Android client uses `.../be-api/v1/` with `auth/` and `product/` sub-paths. Keep the router
prefix configurable so local, staging, and production base URLs can differ.

## Next Steps

1. Add `atlas.hcl` once the database dialect is decided.
2. Define `ent/schema` for `User`, `Product`, and `ProductImage`.
3. Wire `cmd/api/main.go` and add a `/healthz` endpoint.
4. Implement `auth` (guest + login + refresh) against the existing Pact contract.
5. Add Pact provider verification under `test/pact`.
