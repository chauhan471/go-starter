# Multi-Tenant User Management System (Go + PostgreSQL)

A production-structured, multi-tenant User Management & RBAC System built on Go (`Gin`), PostgreSQL (`pgxpool` + `sqlc`), bcrypt password hashing, tenant-scoped JWT authentication with refresh token rotation, cached permission evaluation, and immutable audit logging.

---

## Key Features

- **Tenants**: Create and manage organizations (`name`, unique `code`, `active`/`suspended` status). Suspending a tenant immediately blocks logins and active API access.
- **Multi-Tenant Users**: Create, update, soft-delete, and list users with pagination and filtering. One global user identity (`email`) can belong to multiple tenants with independent memberships and roles; deleting a user in one tenant preserves their memberships in other tenants.
- **Tenant-Specific RBAC**: Create roles per tenant, assign multiple roles per user per tenant, and map `resource:action` permissions (e.g., `user:create`, `role:assign`, `audit:read`) to roles.
- **Authentication & Refresh Rotation**: Email/password login (`bcrypt`), HS256 JWT access tokens + revocable SHA-256-hashed refresh tokens scoped to one tenant, automatic token rotation, and reuse detection.
- **Authorization (`401` vs `403`)**: Middleware validates JWT (`401`) and enforces required permissions (`403`) using a stampede-protected (`singleflight`) in-memory TTL cache with immediate invalidation on role/permission mutations.
- **Strict Tenant Isolation (`404`)**: `tenant_id` is extracted exclusively from the verified JWT—request headers/params cannot override it. Cross-tenant resource access returns `404 Not Found`. Composite foreign keys enforce tenant boundaries in PostgreSQL as well.
- **Audit Logging**: Immutable, tenant-scoped trail tracking `auth.login`, `auth.login_failed`, `auth.refresh`, `auth.logout`, `tenant.*`, `user.*`, `role.*`, `user_role.*`, `role_permission.*`, and `permission.create`.

---

## Project Structure

```text
.
├── cmd/api/main.go                     # Entry point & graceful HTTP shutdown
├── db/
│   ├── migrations/                     # SQL schema migrations (also sqlc schema)
│   ├── queries/                        # sqlc query definitions per domain
│   └── seed/seed.sql                   # Idempotent sample tenants, users, roles
├── docs/
│   ├── design-doc.md                   # 1–2 page architecture & design document
│   ├── er-diagram.md                   # Database ER diagram (Mermaid) & index summary
│   ├── openapi.yaml                    # OpenAPI 3.0.3 API specification
│   ├── embed.go                        # Embedded OpenAPI & Swagger UI handlers
│   └── postman_collection.json         # Postman v2.1 collection
├── internal/
│   ├── apperror/                       # Structured HTTP errors & PG/validation mapping
│   ├── audit/                          # Audit logging (repository, service, handler)
│   ├── auth/                           # JWT, bcrypt, login/refresh/logout/me
│   ├── config/                         # Viper + godotenv configuration
│   ├── database/                       # pgxpool & Store (ExecTx)
│   ├── db/                             # sqlc-generated models & Querier
│   ├── handler/                        # Health & readiness handlers
│   ├── integration/                    # PostgreSQL end-to-end integration tests
│   ├── logger/                         # slog logger
│   ├── middleware/                     # RequestID, Logger, Recovery, CORS, Authenticate, RequirePermission
│   ├── permission/                     # Permission catalog & singleflight TTL cache
│   ├── response/                       # Consistent JSON & pagination envelopes
│   ├── role/                           # Tenant role CRUD & role-permission mappings
│   ├── server/                         # Gin router & Swagger routes
│   ├── tenant/                         # Tenant CRUD & status cache invalidation
│   └── user/                           # Multi-tenant user CRUD & role assignment
├── Dockerfile
├── docker-compose.yml                  # PostgreSQL + API with auto-migrations & seed
├── Makefile
└── sqlc.yaml
```

---

## Quick Start

### Option A: Docker Compose (Recommended)

Starts PostgreSQL 17 (automatically running migrations + `db/seed/seed.sql` on initial boot) and the Go API server on port `8080`:

```bash
docker compose up --build -d
```

Verify health and open Swagger UI:

```bash
curl http://localhost:8080/health/ready
# {"status":"ready"}

# Interactive Swagger UI: http://localhost:8080/docs
# Raw OpenAPI YAML:     http://localhost:8080/openapi.yaml
```

Compose downloads Go modules using `go.mod` and `go.sum`. The API connects as `go_starter_app` using `APP_DB_PASSWORD`. The bootstrap account (`DB_USER` and `DB_PASSWORD`) runs migrations and seeds. Replace the demo credentials before exposing the service.

**Existing Compose volumes** skip initialization. Once per existing database, create the runtime login before starting the updated API. This preserves existing data.

```bash
docker compose up -d --wait postgres
docker compose exec -T postgres sh -c 'psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -f /docker-entrypoint-initdb.d/04_runtime.sql'
docker compose up -d --build api
```

### Option B: Local Go with PostgreSQL

Install Go 1.27.3 or later. To run only PostgreSQL in Compose and start the API locally, use

```bash
cp .env.example .env
docker compose up -d --wait postgres
make run
```

For a fresh standalone PostgreSQL 15+ database, configure the bootstrap connection in `.env`. Run `make migrate-up` and `make seed`, then apply `db/runtime.sql` with psql as the database owner with `CREATEROLE` and `APP_DB_PASSWORD` exported. Start with `make run`. When running the binary directly, supply the restricted login via `DB_USER` and `DB_PASSWORD` or `DATABASE_URL`, which takes precedence.

---

## Seeded Demo Credentials

All seeded users in [db/seed/seed.sql](file:///home/mukesh/projects/go-starter/db/seed/seed.sql) use the password `Password@123!`:

| Email | Tenant Code(s) | Role(s) | Notes |
|---|---|---|---|
| `admin@acme.test` | `acme` | `admin` | Platform super-admin (`is_platform_admin = true`) |
| `alice@example.com` | `acme`, `globex` | `manager` (acme), `viewer` (globex) | Multi-tenant user example |
| `bob@globex.test` | `globex` | `admin` | Globex tenant admin |
| `carol@acme.test` | `acme`, `suspended-co` | `viewer` | Demonstrates suspended-tenant rejection on `suspended-co` |

Example login:

```bash
curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"admin@acme.test","password":"Password@123!","tenant_code":"acme"}'
```

---

## API Overview & Documentation

- **Swagger UI**: `GET /docs`
- **OpenAPI 3.0 Spec**: `GET /openapi.yaml` ([docs/openapi.yaml](file:///home/mukesh/projects/go-starter/docs/openapi.yaml))
- **Postman Collection**: [docs/postman_collection.json](file:///home/mukesh/projects/go-starter/docs/postman_collection.json)

| Group | Endpoints |
|---|---|
| **Auth** | `POST /api/v1/auth/login`, `POST /api/v1/auth/refresh`, `POST /api/v1/auth/logout`, `GET /api/v1/auth/me`, `GET /api/v1/auth/tenants` |
| **Tenants** | `POST /api/v1/tenants`, `GET /api/v1/tenants`, `GET /api/v1/tenants/current`, `GET /api/v1/tenants/:id`, `PATCH /api/v1/tenants/:id` |
| **Users** | `POST /api/v1/users`, `GET /api/v1/users`, `GET /api/v1/users/:id`, `PATCH /api/v1/users/:id`, `DELETE /api/v1/users/:id`, `GET/PUT/POST /api/v1/users/:id/roles`, `DELETE /api/v1/users/:id/roles/:roleId` |
| **Roles** | `POST /api/v1/roles`, `GET /api/v1/roles`, `GET /api/v1/roles/:id`, `PATCH /api/v1/roles/:id`, `DELETE /api/v1/roles/:id`, `PUT/POST /api/v1/roles/:id/permissions`, `DELETE /api/v1/roles/:id/permissions/:permissionId` |
| **Permissions** | `GET /api/v1/permissions`, `POST /api/v1/permissions` |
| **Audit Logs** | `GET /api/v1/audit-logs` |

---

## Running Tests

```bash
# Unit tests (with race detector)
make test

# End-to-end PostgreSQL integration tests (requires running PostgreSQL; defaults to go_starter_test)
TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/go_starter_test?sslmode=disable" make test-integration

# Static analysis & binary build
make vet
make build
```

---

## Design & Architecture Docs

- **Database ER Diagram**: [docs/er-diagram.md](file:///home/mukesh/projects/go-starter/docs/er-diagram.md)
- **System Design Document**: [docs/design-doc.md](file:///home/mukesh/projects/go-starter/docs/design-doc.md)
