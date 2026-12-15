-- name: CreateRole :one
INSERT INTO roles (tenant_id, name, description, is_system)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetRoleByID :one
SELECT *
FROM roles
WHERE id = $1
  AND tenant_id = $2;

-- name: GetRoleByName :one
SELECT *
FROM roles
WHERE tenant_id = $1
  AND name = $2;

-- name: ListRoles :many
SELECT *
FROM roles
WHERE tenant_id = sqlc.arg('tenant_id')
  AND (
      sqlc.narg('search')::text IS NULL
      OR name ILIKE '%' || sqlc.narg('search')::text || '%'
      OR description ILIKE '%' || sqlc.narg('search')::text || '%'
  )
ORDER BY created_at DESC
LIMIT sqlc.arg('limit_count') OFFSET sqlc.arg('offset_count');

-- name: CountRoles :one
SELECT COUNT(*)::bigint
FROM roles
WHERE tenant_id = sqlc.arg('tenant_id')
  AND (
      sqlc.narg('search')::text IS NULL
      OR name ILIKE '%' || sqlc.narg('search')::text || '%'
      OR description ILIKE '%' || sqlc.narg('search')::text || '%'
  );

-- name: CountRolesByIDsInTenant :one
SELECT COUNT(*)::bigint
FROM roles
WHERE tenant_id = $1
  AND id = ANY($2::uuid[]);

-- name: UpdateRole :one
UPDATE roles
SET
    name        = COALESCE(sqlc.narg('name')::varchar, name),
    description = COALESCE(sqlc.narg('description')::text, description),
    updated_at  = NOW()
WHERE id = sqlc.arg('id')
  AND tenant_id = sqlc.arg('tenant_id')
RETURNING *;

-- name: DeleteRole :execrows
DELETE FROM roles
WHERE id = $1
  AND tenant_id = $2;

-- name: AssignUserRole :exec
INSERT INTO user_roles (tenant_id, user_id, role_id)
VALUES ($1, $2, $3)
ON CONFLICT (tenant_id, user_id, role_id) DO NOTHING;

-- name: RevokeUserRole :execrows
DELETE FROM user_roles
WHERE tenant_id = $1
  AND user_id = $2
  AND role_id = $3;

-- name: ClearUserRoles :exec
DELETE FROM user_roles
WHERE tenant_id = $1
  AND user_id = $2;

-- name: ListUserRoles :many
SELECT r.*
FROM roles r
JOIN user_roles ur
  ON ur.role_id = r.id
 AND ur.tenant_id = r.tenant_id
WHERE ur.tenant_id = $1
  AND ur.user_id = $2
ORDER BY r.name ASC;

-- name: ListUsersRolesInTenant :many
SELECT
    ur.user_id,
    r.id,
    r.name,
    r.description,
    r.is_system
FROM user_roles ur
JOIN roles r
  ON r.id = ur.role_id
 AND r.tenant_id = ur.tenant_id
WHERE ur.tenant_id = $1
  AND ur.user_id = ANY($2::uuid[])
ORDER BY r.name ASC;
