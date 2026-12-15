-- name: CreateUser :one
INSERT INTO users (email, password_hash, full_name, is_platform_admin)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetUserByEmail :one
SELECT *
FROM users
WHERE LOWER(email) = LOWER($1)
  AND deleted_at IS NULL;

-- name: GetUserByIDGlobal :one
SELECT *
FROM users
WHERE id = $1
  AND deleted_at IS NULL;

-- name: UpsertTenantUser :one
INSERT INTO tenant_users (tenant_id, user_id, status)
VALUES ($1, $2, $3)
ON CONFLICT (tenant_id, user_id) DO UPDATE
SET
    status     = EXCLUDED.status,
    deleted_at = NULL,
    updated_at = NOW()
RETURNING *;

-- name: GetTenantUserMembership :one
SELECT *
FROM tenant_users
WHERE tenant_id = $1
  AND user_id = $2
  AND deleted_at IS NULL;

-- name: GetTenantUserByID :one
SELECT
    u.id,
    u.email,
    u.full_name,
    u.is_platform_admin,
    tu.tenant_id,
    tu.status,
    tu.created_at,
    tu.updated_at
FROM tenant_users tu
JOIN users u ON u.id = tu.user_id
WHERE tu.tenant_id = $1
  AND tu.user_id = $2
  AND tu.deleted_at IS NULL
  AND u.deleted_at IS NULL;

-- name: ListTenantUsers :many
SELECT
    u.id,
    u.email,
    u.full_name,
    u.is_platform_admin,
    tu.tenant_id,
    tu.status,
    tu.created_at,
    tu.updated_at
FROM tenant_users tu
JOIN users u ON u.id = tu.user_id
WHERE tu.tenant_id = sqlc.arg('tenant_id')
  AND tu.deleted_at IS NULL
  AND u.deleted_at IS NULL
  AND (sqlc.narg('status')::text IS NULL OR tu.status = sqlc.narg('status')::text)
  AND (
      sqlc.narg('search')::text IS NULL
      OR u.email ILIKE '%' || sqlc.narg('search')::text || '%'
      OR u.full_name ILIKE '%' || sqlc.narg('search')::text || '%'
  )
  AND (
      sqlc.narg('role_id')::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM user_roles ur
          WHERE ur.tenant_id = tu.tenant_id
            AND ur.user_id = tu.user_id
            AND ur.role_id = sqlc.narg('role_id')::uuid
      )
  )
ORDER BY tu.created_at DESC
LIMIT sqlc.arg('limit_count') OFFSET sqlc.arg('offset_count');

-- name: CountTenantUsers :one
SELECT COUNT(*)::bigint
FROM tenant_users tu
JOIN users u ON u.id = tu.user_id
WHERE tu.tenant_id = sqlc.arg('tenant_id')
  AND tu.deleted_at IS NULL
  AND u.deleted_at IS NULL
  AND (sqlc.narg('status')::text IS NULL OR tu.status = sqlc.narg('status')::text)
  AND (
      sqlc.narg('search')::text IS NULL
      OR u.email ILIKE '%' || sqlc.narg('search')::text || '%'
      OR u.full_name ILIKE '%' || sqlc.narg('search')::text || '%'
  )
  AND (
      sqlc.narg('role_id')::uuid IS NULL
      OR EXISTS (
          SELECT 1
          FROM user_roles ur
          WHERE ur.tenant_id = tu.tenant_id
            AND ur.user_id = tu.user_id
            AND ur.role_id = sqlc.narg('role_id')::uuid
      )
  );

-- name: UpdateUserProfile :one
UPDATE users
SET
    full_name     = COALESCE(sqlc.narg('full_name')::varchar, full_name),
    password_hash = COALESCE(sqlc.narg('password_hash')::text, password_hash),
    updated_at    = NOW()
WHERE id = sqlc.arg('id')
  AND deleted_at IS NULL
RETURNING *;

-- name: UpdateTenantUserStatus :one
UPDATE tenant_users
SET
    status     = $3,
    updated_at = NOW()
WHERE tenant_id = $1
  AND user_id = $2
  AND deleted_at IS NULL
RETURNING *;

-- name: SoftDeleteTenantUser :one
UPDATE tenant_users
SET
    deleted_at = NOW(),
    updated_at = NOW()
WHERE tenant_id = $1
  AND user_id = $2
  AND deleted_at IS NULL
RETURNING *;

-- name: ListUserTenants :many
SELECT
    t.id,
    t.name,
    t.code,
    t.status AS tenant_status,
    tu.status AS membership_status,
    tu.created_at
FROM tenant_users tu
JOIN tenants t ON t.id = tu.tenant_id
WHERE tu.user_id = $1
  AND tu.deleted_at IS NULL
ORDER BY t.name ASC;
