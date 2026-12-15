-- name: CreatePermission :one
INSERT INTO permissions (resource, action, code, description)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetPermissionByID :one
SELECT *
FROM permissions
WHERE id = $1;

-- name: GetPermissionByCode :one
SELECT *
FROM permissions
WHERE code = $1;

-- name: ListPermissions :many
SELECT *
FROM permissions
WHERE (sqlc.narg('resource')::text IS NULL OR resource = sqlc.narg('resource')::text)
  AND (sqlc.narg('action')::text IS NULL OR action = sqlc.narg('action')::text)
  AND (
      sqlc.narg('search')::text IS NULL
      OR code ILIKE '%' || sqlc.narg('search')::text || '%'
      OR description ILIKE '%' || sqlc.narg('search')::text || '%'
  )
ORDER BY code ASC
LIMIT sqlc.arg('limit_count') OFFSET sqlc.arg('offset_count');

-- name: CountPermissions :one
SELECT COUNT(*)::bigint
FROM permissions
WHERE (sqlc.narg('resource')::text IS NULL OR resource = sqlc.narg('resource')::text)
  AND (sqlc.narg('action')::text IS NULL OR action = sqlc.narg('action')::text)
  AND (
      sqlc.narg('search')::text IS NULL
      OR code ILIKE '%' || sqlc.narg('search')::text || '%'
      OR description ILIKE '%' || sqlc.narg('search')::text || '%'
  );

-- name: CountPermissionsByIDs :one
SELECT COUNT(*)::bigint
FROM permissions
WHERE id = ANY($1::uuid[]);

-- name: GrantRolePermission :exec
INSERT INTO role_permissions (tenant_id, role_id, permission_id)
VALUES ($1, $2, $3)
ON CONFLICT (role_id, permission_id) DO NOTHING;

-- name: RevokeRolePermission :execrows
DELETE FROM role_permissions
WHERE tenant_id = $1
  AND role_id = $2
  AND permission_id = $3;

-- name: ClearRolePermissions :exec
DELETE FROM role_permissions
WHERE tenant_id = $1
  AND role_id = $2;

-- name: ListRolePermissions :many
SELECT p.*
FROM permissions p
JOIN role_permissions rp ON rp.permission_id = p.id
WHERE rp.tenant_id = $1
  AND rp.role_id = $2
ORDER BY p.code ASC;

-- name: ListUserEffectivePermissions :many
SELECT DISTINCT p.code
FROM permissions p
JOIN role_permissions rp ON rp.permission_id = p.id
JOIN user_roles ur
  ON ur.role_id = rp.role_id
 AND ur.tenant_id = rp.tenant_id
JOIN tenant_users tu
  ON tu.tenant_id = ur.tenant_id
 AND tu.user_id = ur.user_id
WHERE ur.tenant_id = $1
  AND ur.user_id = $2
  AND tu.deleted_at IS NULL
  AND tu.status = 'active'
ORDER BY p.code ASC;
