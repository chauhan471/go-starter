# Design Document: Multi-Tenant User Management System

## 1. Architecture Overview

The service is built in Go using a layered, domain-modular clean architecture (`handler → service → repository`) backed by PostgreSQL (`pgxpool` + `sqlc`).

- **HTTP & Middleware Layer (`internal/server`, `internal/middleware`, `internal/*/handler.go`)**:
  - Gin handles routing, request binding/validation (`validator/v10`), request ID propagation, structured logging (`slog`), panic recovery, CORS, and uniform JSON error formatting (`internal/apperror` + `internal/response`).
  - Authentication (`Authenticate`) and RBAC enforcement (`RequirePermission`, `RequirePlatformAdmin`) run as composable middleware before domain handlers.
- **Service Layer (`internal/*/service.go`)**:
  - Owns business rules, multi-step PostgreSQL transactions (`store.ExecTx`), bcrypt password hashing, JWT signing/rotation, cache invalidation, and transactional audit logging (`audit.Recorder.RecordTx`).
- **Repository Layer (`internal/*/repository.go`, `internal/db`, `internal/database`)**:
  - Thin, interface-driven wrappers over `sqlc`-generated type-safe `pgx/v5` queries. Every service depends on repository interfaces, enabling fast mocked unit tests alongside real PostgreSQL integration tests.

```text
HTTP Request
   │
   ▼
[RequestID → Logger → Recovery → CORS → ErrorHandler]
   │
   ▼
[Authenticate (JWT → 401 / Suspended Tenant → 403)]
   │
   ▼
[RequirePermission("resource:action") (Cached RBAC → 403)]
   │
   ▼
[Domain Handler] ──► [Domain Service + ExecTx] ──► [Repository (sqlc)] ──► PostgreSQL
                             │                             ▲
                             ├──► [Permission / Tenant Cache]
                             └──► [Audit Log (RecordTx)]
```

---

## 2. Tenant Isolation Strategy

The system uses a **Shared Database, Shared Schema** model discriminated by `tenant_id`:

1. **Token-Only Tenant Resolution**: `Authenticate` extracts `TenantID` (`tid`) strictly from the verified HS256 JWT signature. Request headers (`X-Tenant-ID`), query parameters, and request body fields are never trusted as tenant selectors on authenticated routes.
2. **Scoped Repository Queries**: Every tenant-owned query (`tenant_users`, `roles`, `role_permissions`, `user_roles`, `refresh_tokens`, `audit_logs`) filters with `WHERE tenant_id = $1` using the token's `TenantID`.
3. **404 on Cross-Tenant Access**: When a caller in Tenant A requests a user ID, role ID, or tenant ID belonging to Tenant B, the `tenant_id`-scoped query returns zero rows (`pgx.ErrNoRows`), which maps to **`404 Not Found`**—preventing resource existence leakage across tenants.
4. **Database-Level Composite Foreign Keys**: `roles` defines `UNIQUE (id, tenant_id)`, and `user_roles` / `role_permissions` enforce composite foreign keys `(tenant_id, user_id)` and `(role_id, tenant_id)`. Even a programming bug cannot link a user in Tenant A to a role in Tenant B inside PostgreSQL.
5. **Multi-Tenant User Soft-Delete**: Because `users` is a global identity table (`email`, `password_hash`) joined via `tenant_users`, `DELETE /api/v1/users/:id` soft-deletes only the `(tenant_id, user_id)` membership row (`tenant_users.deleted_at = NOW()`) and revokes that tenant's refresh tokens, leaving the user's memberships in other tenants unaffected.

---

## 3. RBAC and Token Design

### RBAC Model
- **Permissions** follow a canonical `resource:action` format (e.g., `user:create`, `role:assign`, `audit:read`). Core permissions are seeded in migrations, and custom permissions can be added via `POST /api/v1/permissions`.
- **Roles** are strictly tenant-specific (`UNIQUE (tenant_id, name)`). Users can hold multiple roles per tenant (`user_roles`).
- **Database access**. Compose provisions the schema and demo records as the bootstrap owner. The API login has table-specific DML grants, including only SELECT and INSERT on audit logs. It still has access across tenants, so tenant isolation depends on application queries. A compromised runtime login could read other tenants or insert false audit events.
- **Delegation**. User and role writes lock the tenant row before checking grants against live database permissions. Any requested permission absent from the actor's effective set returns 403, including permissions inherited through requested roles. This serializes writes within a tenant, while separate tenants can proceed concurrently.
- **Admin continuity**. The system role identifies an administrator independently of its name. The API protects this role from deletion, edits and permission removal. Self-deletion, suspension, role replacement and revocation return 403. Changes leaving no active administrator roll back with 409. Only the account owner can change a shared password through user updates.
- **Effective permissions** for `(tenant_id, user_id)` are computed as the union (`SELECT DISTINCT p.code`) of permissions across all roles assigned to the user in that tenant, provided `tenant_users.deleted_at IS NULL AND tenant_users.status = 'active'`.

### Token Lifecycle & `401` vs `403`
- **Single-Tenant Login (`POST /api/v1/auth/login`)**: Requires `email`, `password`, and `tenant_code` (or `tenant_id`). Verifies `bcrypt` hash, active tenant status, and active membership.
- **Access Token**: Short-lived (default `15m`) stateless HS256 JWT carrying `sub` (user ID), `tid` (tenant ID), `email`, `is_platform_admin`, `typ: "access"`, `jti`, and `exp`.
- **Refresh Token**: Long-lived (default `7d`) HS256 JWT (`typ: "refresh"`) whose SHA-256 hash is persisted in `refresh_tokens`. `POST /api/v1/auth/refresh` performs **single-use token rotation** (`replaced_by_id`) inside a transaction. Presenting an already-revoked refresh token triggers **reuse detection**, revoking all active refresh tokens for `(tenant_id, user_id)` and returning `401`.
- **Status Codes**:
  - `401 Unauthorized`: Missing, malformed, invalid-signature, expired, or unknown-tenant JWT.
  - `403 Forbidden`: Valid JWT where the tenant is `suspended` (`tenant_suspended`), the user lacks the required `resource:action` permission, or a non-platform-admin calls platform-only endpoints.

---

## 4. Scaling Approach & High-Volume Considerations

1. **Tenant-First Composite & Partial Indexes**: All high-traffic queries lead with `tenant_id` (`(tenant_id, status, created_at DESC) WHERE deleted_at IS NULL`, `(tenant_id, created_at DESC)` on `audit_logs`, `(tenant_id, user_id)` on `user_roles`).
2. **Connection Pooling**: `pgxpool.Pool` is configured via `DB_MAX_CONNS`, `DB_MIN_CONNS`, `DB_MAX_CONN_LIFETIME`, and `DB_MAX_CONN_IDLE_TIME`.
3. **Cached Permission Checks with Stampede Protection**: `permission.MemoryCache` caches effective permission sets per `(tenant_id, user_id)` for `PERMISSION_CACHE_TTL` (default `60s`) using `golang.org/x/sync/singleflight` so concurrent burst requests coalesce into a single DB query.
   - **Targeted Invalidation**: Assigning/revoking user roles calls `InvalidateUser(tenantID, userID)`; modifying role permissions or deleting a role bumps an O(1) `tenantVersion[tenantID]` epoch via `InvalidateTenant(tenantID)`.
   - **Tenant Status Cache**: `TenantStatusCache` caches `active`/`suspended` lookups for `TENANT_STATUS_CACHE_TTL` and invalidates immediately on `PATCH /api/v1/tenants/:id`.
4. **No N+1 Queries**: User listing batches role lookups across the page's user IDs (`ListUsersRolesInTenant` with `ANY($2::uuid[])`).

---

## 5. Key Trade-Offs and Next Steps

| Decision | Trade-Off | Next Step at Scale |
|---|---|---|
| **In-memory permission & tenant status cache** | Zero external infra dependency and sub-microsecond lookups, but multi-instance deployments have up to `TTL` (60s) staleness across nodes. | Implement `permission.Cache` backed by Redis (`go-redis`) + Pub/Sub invalidation broadcasts (Redis is easy to swap behind the `permission.Cache` interface). |
| **Shared DB & schema (`tenant_id`)** | Maximizes connection pooling efficiency and operational simplicity, while requiring query discipline and noisy-neighbor care. | Enable PostgreSQL Row-Level Security (RLS) via `SET LOCAL app.tenant_id` inside `ExecTx` as defense-in-depth, and partition `audit_logs` monthly by `created_at`. |
| **HS256 symmetric JWT** | Simple, fast signing/verification for a single auth service; requires sharing `JWT_SECRET` if other microservices verify tokens. | Migrate to RS256/EdDSA asymmetric signing with a `/.well-known/jwks.json` endpoint when splitting into microservices. |
| **Synchronous transactional audit logs** | Guarantees every state mutation has an atomic audit record (`RecordTx`), adding one lightweight `INSERT` per write transaction. | Offload high-volume read/login audit events to an async outbox / worker queue if write throughput requires it. |
