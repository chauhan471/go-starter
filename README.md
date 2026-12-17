# Multi-tenant user management API

This Go REST API manages organizations, users, roles, permissions, and audit logs in PostgreSQL. A person can use one account across several tenants. Each membership has its own status and roles, and each login selects one tenant.

[Quick start](#quick-start) · [Try tenant isolation](#try-tenant-isolation) · [Access rules](#access-rules) · [API reference](#api-reference) · [Tests](#tests) · [Design](docs/design-doc.md) · [ER diagram](docs/er-diagram.md)

## Quick start

From the repository root, run Docker Compose with Linux containers. The first build downloads Go modules from `go.mod` and `go.sum`. You don't need a local Go installation or a `vendor/` directory.

```bash
docker compose up --build -d --wait
curl -fsS --retry 5 --retry-connrefused http://localhost:8080/health/ready
```

Expect `{"status":"ready"}` when the API can reach PostgreSQL. Open [Swagger UI](http://localhost:8080/docs) to try requests. If startup fails, check `docker compose logs api postgres`.

On a fresh volume, PostgreSQL 17 applies the [migrations](db/migrations), loads [demo data](db/seed/seed.sql), and creates the [restricted API login](db/runtime.sql). If you used an older version of this project, see [Existing databases](#existing-databases).

> **Local development only.** Compose uses public demo passwords and a development JWT secret. Keep the stack private. For a deployment, omit the demo seed, set unique credentials and `JWT_SECRET`, and restrict database network access.

## Try tenant isolation

All seeded users share the demo password `Password@123!`.

| Email | Tenant code and role |
|---|---|
| `admin@acme.test` | `acme` admin and platform administrator |
| `alice@example.com` | `acme` manager and `globex` viewer |
| `bob@globex.test` | `globex` admin |
| `carol@acme.test` | `acme` viewer. Login to `suspended-co` is blocked. |

Alice can read users in both tenants. Bob belongs only to Globex. Run this example with Bash, `curl`, and `jq` against the seeded database. It logs Alice into each tenant and looks up Bob using the same user ID.

```bash
api=http://localhost:8080/api/v1
bob=aaaaaaa3-aaaa-aaaa-aaaa-aaaaaaaaaaaa

for tenant in acme globex; do
  login=$(jq -n --arg code "$tenant" \
    '{email:"alice@example.com", password:"Password@123!", tenant_code:$code}')
  token=$(curl -fsS "$api/auth/login" \
    -H 'Content-Type: application/json' -d "$login" \
    | jq -er '.data.access_token') || break

  curl -sS -o /dev/null -w "$tenant -> %{http_code}\n" \
    -H "Authorization: Bearer $token" "$api/users/$bob"
done
```

Expected output

```text
acme -> 404
globex -> 200
```

The Acme lookup returns **404 by design**. The response gives Alice no indication that Bob exists in another tenant. The API reads the tenant from the verified access token and ignores `X-Tenant-ID`. Use `GET /api/v1/auth/me` to check the current tenant, roles, and effective permissions.

## Access rules

| HTTP status | When to expect it |
|---|---|
| `401 Unauthorized` | The access token is missing, invalid, or expired, or a revoked refresh token was reused. |
| `403 Forbidden` | The caller lacks a required permission, tries to grant permissions they lack, or attempts a prohibited action on their own account. |
| `404 Not Found` | The caller can perform the lookup, but the user or role does not exist in the token's tenant. |
| `409 Conflict` | An otherwise permitted change would remove the last active admin, or the user already belongs to the tenant. |

### Granting access

A user's effective permissions are the union of their roles in the current tenant. A caller must hold every permission they grant, including permissions carried by a role. For example, Alice has `role:assign` in Acme but cannot give herself the admin role because she lacks permissions such as `user:delete`.

The service checks current grants in PostgreSQL inside the write transaction. This applies during user and role creation, additions, and bulk replacements.

### Protecting admin access

- You cannot delete or suspend your own membership, replace your own role list, or revoke your own roles. These actions return `403`, even for an admin.
- The system admin role cannot be edited or deleted, and its permissions cannot be replaced or removed.
- If someone else tries to remove the last active admin, the API rolls back the change and returns `409`. A lock on the tenant row prevents concurrent requests from removing both remaining admins.

To hand over access, grant a second active member the admin role and have them revoke the first admin's role.

### Accounts and sessions

- Deleting a user soft-deletes their membership and revokes their refresh tokens in the current tenant. Other memberships are unaffected.
- Passwords are shared across memberships. Only the account owner with `user:update` can change their password through `PATCH /api/v1/users/:id`.
- Login accepts a tenant code or ID. Access tokens expire after 15 minutes by default. Refresh tokens expire after 7 days by default and rotate on use. Reusing a revoked refresh token triggers revocation of the user's refresh tokens in that tenant.

## API reference

[OpenAPI specification](docs/openapi.yaml) · [Postman collection](docs/postman_collection.json) · [Live OpenAPI YAML](http://localhost:8080/openapi.yaml)

All paths below use the prefix `/api/v1`. Send `Authorization: Bearer <access_token>` on protected routes. Login, refresh, and logout accept JSON without a bearer token.

| Resource | Routes |
|---|---|
| Sessions | `POST /auth/login`, `POST /auth/refresh`, `POST /auth/logout`, `GET /auth/me`, `GET /auth/tenants` |
| Tenants | `GET/POST /tenants`, `GET /tenants/current`, `GET/PATCH /tenants/:id` |
| Users | `GET/POST /users`, `GET/PATCH/DELETE /users/:id` |
| User roles | `GET/POST/PUT /users/:id/roles`, `DELETE /users/:id/roles/:roleId` |
| Roles | `GET/POST /roles`, `GET/PATCH/DELETE /roles/:id` |
| Role permissions | `POST/PUT /roles/:id/permissions`, `DELETE /roles/:id/permissions/:permissionId` |
| Permission catalog | `GET/POST /permissions` |
| Audit log | `GET /audit-logs` |

- **Tenant onboarding.** A platform administrator can include `admin_user` in `POST /tenants` to create or link the first administrator in the same transaction. Include it when the tenant needs immediate access.
- **Role and permission assignments.** `POST` adds to the existing set. `PUT` replaces the entire set. Use `role_ids` for a user and `permission_ids` for a role.
- **Pagination.** Paginated endpoints accept `page` and `page_size` (default 20, maximum 100). For example, `GET /users?status=active&page=1&page_size=10` returns `data` and `meta`.
- **Diagnostics.** Errors include `error.code`, `error.message`, and a request ID for tracing. Use `GET /health` for liveness and `GET /health/ready` for database readiness. Both are outside `/api/v1`.

## Database setup

Compose and `make run` use `go_starter_app` with `APP_DB_PASSWORD`. The bootstrap account (`DB_USER` and `DB_PASSWORD`) owns the schema and runs migrations. The API login can read and insert audit entries but cannot update or delete them. Tenant isolation still depends on tenant-scoped application queries.

### Existing databases

PostgreSQL runs initialization scripts only on an empty volume. **If your Compose volume predates the restricted login**, run the following once with the original bootstrap credentials. This preserves existing data. Skip this step if `go_starter_app` already exists and has its grants.

```bash
docker compose up -d --wait postgres
docker compose exec -T postgres sh -c 'psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -f /docker-entrypoint-initdb.d/04_runtime.sql'
docker compose up -d --build --wait api
```

Changing `APP_DB_PASSWORD` in `.env` after initialization requires updating the PostgreSQL role password to match.

### Run Go locally

Install Go 1.27.3 or later and Make. For a local API with PostgreSQL in Compose, start only the database. If the Compose API is already using port 8080, stop it with `docker compose stop api` first.

```bash
test -f .env || cp .env.example .env
docker compose up -d --wait postgres
make run
```

For a **fresh standalone PostgreSQL 15+ database**, configure [`.env.example`](.env.example) values in `.env`. Use an owner with `CREATEROLE` for `make migrate-up` and `make seed`. Apply [db/runtime.sql](db/runtime.sql) once with `psql` as that owner, exporting `APP_DB_PASSWORD` to the process. Then use `make run`.

When launching the binary directly, set `DB_USER=go_starter_app` and `DB_PASSWORD` to the runtime password. If set, `DATABASE_URL` overrides the individual database settings, including for `make run`.

## Tests

Run these commands from the repository root with Go, Make, and a C compiler for the race detector.

```bash
make test          # Unit tests with race detection
make vet           # Static analysis
make build         # Build bin/api
```

**Use a disposable database for integration tests.** The [test setup](internal/integration/api_integration_test.go) drops and recreates the entire `public` schema. Never point `TEST_DATABASE_URL` at the application database.

With the default Compose credentials and PostgreSQL running, create a separate test database once, then run the suite.

```bash
docker compose exec -T postgres createdb -U postgres go_starter_test
TEST_DATABASE_URL="postgres://postgres:postgres@localhost:5432/go_starter_test?sslmode=disable" make test-integration
```

The integration suite covers tenant onboarding, cross-tenant lookups, delegation limits, concurrent admin revocation, refresh token reuse, and audit isolation.

## Code guide

| Area | Where to look |
|---|---|
| HTTP routing and authorization | [Gin router](internal/server/router.go), [middleware](internal/middleware) |
| Tenant onboarding and authentication | [Tenant service](internal/tenant/service.go), [auth service](internal/auth/service.go) |
| Access changes | [User service](internal/user/service.go), [role service](internal/role/service.go), [shared guards](internal/rbac/guards.go), [guard queries](db/queries/guards.sql) |
| Caching and audit history | [Permission cache](internal/permission/cache.go), [audit package](internal/audit) |
| PostgreSQL | [Database schema](db/migrations), [queries](db/queries), [pgx transactions](internal/database/store.go) |

After editing SQL queries, run `make sqlc` with sqlc installed to regenerate [internal/db](internal/db). See the [design document](docs/design-doc.md) for the architecture, trade-offs, and scaling considerations.
