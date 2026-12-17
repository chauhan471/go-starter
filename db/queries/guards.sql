-- Serialize RBAC changes before reading permissions or checking admin survival.
-- name: LockTenantRBAC :exec
SELECT id FROM tenants WHERE id = $1 FOR NO KEY UPDATE;

-- name: CanDelegate :one
SELECT NOT EXISTS (
    SELECT rp.permission_id FROM role_permissions rp
    WHERE rp.tenant_id = sqlc.arg(tenant_id)
      AND rp.role_id = ANY(sqlc.arg(role_ids)::uuid[])
    UNION
    SELECT unnest(sqlc.arg(permission_ids)::uuid[])
    EXCEPT
    SELECT held.permission_id FROM role_permissions held
    JOIN user_roles ur USING (tenant_id, role_id)
    JOIN tenant_users tu USING (tenant_id, user_id)
    WHERE held.tenant_id = sqlc.arg(tenant_id)
      AND ur.user_id = sqlc.arg(actor_id)::uuid
      AND tu.status = 'active' AND tu.deleted_at IS NULL
)::boolean;

-- name: HasActiveAdmin :one
SELECT EXISTS (
    SELECT 1 FROM roles r
    JOIN user_roles ur ON ur.tenant_id = r.tenant_id AND ur.role_id = r.id
    JOIN tenant_users tu ON tu.tenant_id = ur.tenant_id AND tu.user_id = ur.user_id
    JOIN users u ON u.id = tu.user_id
    WHERE r.tenant_id = $1 AND r.is_system
      AND tu.status = 'active' AND tu.deleted_at IS NULL AND u.deleted_at IS NULL
)::boolean;
