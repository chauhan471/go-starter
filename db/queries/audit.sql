-- name: CreateAuditLog :one
INSERT INTO audit_logs (tenant_id, actor_id, action, target_type, target_id, metadata)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: ListAuditLogs :many
SELECT
    al.id,
    al.tenant_id,
    al.actor_id,
    COALESCE(u.email, '')::text AS actor_email,
    al.action,
    al.target_type,
    al.target_id,
    al.metadata,
    al.created_at
FROM audit_logs al
LEFT JOIN users u ON u.id = al.actor_id
WHERE al.tenant_id = sqlc.arg('tenant_id')::uuid
  AND (sqlc.narg('actor_id')::uuid IS NULL OR al.actor_id = sqlc.narg('actor_id')::uuid)
  AND (sqlc.narg('action')::text IS NULL OR al.action = sqlc.narg('action')::text)
  AND (sqlc.narg('target_type')::text IS NULL OR al.target_type = sqlc.narg('target_type')::text)
  AND (sqlc.narg('target_id')::text IS NULL OR al.target_id = sqlc.narg('target_id')::text)
  AND (sqlc.narg('from_time')::timestamptz IS NULL OR al.created_at >= sqlc.narg('from_time')::timestamptz)
  AND (sqlc.narg('to_time')::timestamptz IS NULL OR al.created_at <= sqlc.narg('to_time')::timestamptz)
ORDER BY al.created_at DESC
LIMIT sqlc.arg('limit_count') OFFSET sqlc.arg('offset_count');

-- name: CountAuditLogs :one
SELECT COUNT(*)::bigint
FROM audit_logs al
WHERE al.tenant_id = sqlc.arg('tenant_id')::uuid
  AND (sqlc.narg('actor_id')::uuid IS NULL OR al.actor_id = sqlc.narg('actor_id')::uuid)
  AND (sqlc.narg('action')::text IS NULL OR al.action = sqlc.narg('action')::text)
  AND (sqlc.narg('target_type')::text IS NULL OR al.target_type = sqlc.narg('target_type')::text)
  AND (sqlc.narg('target_id')::text IS NULL OR al.target_id = sqlc.narg('target_id')::text)
  AND (sqlc.narg('from_time')::timestamptz IS NULL OR al.created_at >= sqlc.narg('from_time')::timestamptz)
  AND (sqlc.narg('to_time')::timestamptz IS NULL OR al.created_at <= sqlc.narg('to_time')::timestamptz);
