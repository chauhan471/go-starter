package rbac

import (
	"context"

	"github.com/google/uuid"

	"go-starter/internal/apperror"
	"go-starter/internal/db"
)

// RequireDelegation reads the actor's current grants after LockTenantRBAC.
// The middleware cache may predate another transaction's revocation.
func RequireDelegation(ctx context.Context, q db.Querier, tenant, actor uuid.UUID, roles, permissions []uuid.UUID) error {
	ok, err := q.CanDelegate(ctx, db.CanDelegateParams{TenantID: tenant, ActorID: actor, RoleIds: roles, PermissionIds: permissions})
	if err != nil {
		return err
	}
	if ok == nil || !*ok {
		return apperror.Forbidden("cannot grant permissions you do not hold")
	}
	return nil
}

// RequireAdmin checks the resulting state before commit so a failure rolls back the change.
func RequireAdmin(ctx context.Context, q db.Querier, tenant uuid.UUID) error {
	ok, err := q.HasActiveAdmin(ctx, tenant)
	if err != nil {
		return err
	}
	if !ok {
		return apperror.Conflict("tenant must retain an active administrator")
	}
	return nil
}
