-- name: CreateTenant :one
INSERT INTO tenants (name, code, status)
VALUES ($1, $2, $3)
RETURNING *;

-- name: GetTenantByID :one
SELECT *
FROM tenants
WHERE id = $1;

-- name: GetTenantByCode :one
SELECT *
FROM tenants
WHERE code = $1;

-- name: ListTenants :many
SELECT *
FROM tenants
WHERE (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status')::text)
  AND (
      sqlc.narg('search')::text IS NULL
      OR name ILIKE '%' || sqlc.narg('search')::text || '%'
      OR code ILIKE '%' || sqlc.narg('search')::text || '%'
  )
ORDER BY created_at DESC
LIMIT sqlc.arg('limit_count') OFFSET sqlc.arg('offset_count');

-- name: CountTenants :one
SELECT COUNT(*)::bigint
FROM tenants
WHERE (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status')::text)
  AND (
      sqlc.narg('search')::text IS NULL
      OR name ILIKE '%' || sqlc.narg('search')::text || '%'
      OR code ILIKE '%' || sqlc.narg('search')::text || '%'
  );

-- name: UpdateTenant :one
UPDATE tenants
SET
    name       = COALESCE(sqlc.narg('name')::varchar, name),
    status     = COALESCE(sqlc.narg('status')::varchar, status),
    updated_at = NOW()
WHERE id = sqlc.arg('id')
RETURNING *;
