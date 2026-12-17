package role

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"go-starter/internal/apperror"
	"go-starter/internal/audit"
	"go-starter/internal/db"
	"go-starter/internal/permission"
	"go-starter/internal/rbac"
	"go-starter/internal/response"
)

// CacheInvalidator invalidates cached permissions for a tenant on role/permission mutations.
type CacheInvalidator interface {
	InvalidateTenant(tenantID uuid.UUID)
}

// Service handles tenant-scoped role management and RBAC permission mapping.
type Service interface {
	Create(ctx context.Context, tenantID, actorID uuid.UUID, req CreateRoleRequest) (RoleDTO, error)
	GetByID(ctx context.Context, tenantID, roleID uuid.UUID) (RoleDTO, error)
	List(ctx context.Context, tenantID uuid.UUID, query ListRolesQuery) ([]RoleDTO, response.PageMeta, error)
	Update(ctx context.Context, tenantID, actorID, roleID uuid.UUID, req UpdateRoleRequest) (RoleDTO, error)
	Delete(ctx context.Context, tenantID, actorID, roleID uuid.UUID) error
	SetPermissions(ctx context.Context, tenantID, actorID, roleID uuid.UUID, req RolePermissionsRequest) (RoleDTO, error)
	GrantPermissions(ctx context.Context, tenantID, actorID, roleID uuid.UUID, req RolePermissionsRequest) (RoleDTO, error)
	RevokePermission(ctx context.Context, tenantID, actorID, roleID, permID uuid.UUID) error
}

type service struct {
	repo             Repository
	audit            audit.Recorder
	cacheInvalidator CacheInvalidator
}

// NewService constructs a role Service.
func NewService(repo Repository, auditRecorder audit.Recorder, invalidator CacheInvalidator) Service {
	return &service{
		repo:             repo,
		audit:            auditRecorder,
		cacheInvalidator: invalidator,
	}
}

func (s *service) Create(ctx context.Context, tenantID, actorID uuid.UUID, req CreateRoleRequest) (RoleDTO, error) {
	name := strings.TrimSpace(req.Name)
	desc := strings.TrimSpace(req.Description)
	permIDs := uniqueUUIDs(req.PermissionIDs)

	var created RoleDTO
	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		if err := q.LockTenantRBAC(ctx, tenantID); err != nil {
			return err
		}
		if err := s.validateGrants(ctx, q, tenantID, actorID, permIDs); err != nil {
			return err
		}

		var txErr error
		created, txErr = s.repo.Create(ctx, q, tenantID, name, desc)
		if txErr != nil {
			return txErr
		}

		for _, pid := range permIDs {
			if txErr := s.repo.GrantPermission(ctx, q, tenantID, created.ID, pid); txErr != nil {
				return txErr
			}
		}

		perms, txErr := s.repo.ListPermissions(ctx, q, tenantID, created.ID)
		if txErr != nil {
			return txErr
		}
		created.Permissions = perms

		if s.audit != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &tenantID,
				ActorID:    &actorID,
				Action:     "role.create",
				TargetType: "role",
				TargetID:   created.ID.String(),
				Metadata: map[string]any{
					"name":           created.Name,
					"permission_ids": uuidStrings(permIDs),
				},
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		return RoleDTO{}, err
	}

	return created, nil
}

func (s *service) GetByID(ctx context.Context, tenantID, roleID uuid.UUID) (RoleDTO, error) {
	item, err := s.repo.GetByID(ctx, nil, tenantID, roleID)
	if err != nil {
		return RoleDTO{}, err
	}
	perms, err := s.repo.ListPermissions(ctx, nil, tenantID, roleID)
	if err != nil {
		return RoleDTO{}, err
	}
	item.Permissions = perms
	return item, nil
}

func (s *service) List(ctx context.Context, tenantID uuid.UUID, query ListRolesQuery) ([]RoleDTO, response.PageMeta, error) {
	page, pageSize, limit, offset := query.Normalize()
	filter := ListFilter{
		TenantID: tenantID,
		Limit:    limit,
		Offset:   offset,
	}
	if v := strings.TrimSpace(query.Search); v != "" {
		filter.Search = &v
	}

	items, total, err := s.repo.List(ctx, filter)
	if err != nil {
		return nil, response.PageMeta{}, err
	}
	return items, response.NewPageMeta(page, pageSize, total), nil
}

func (s *service) Update(ctx context.Context, tenantID, actorID, roleID uuid.UUID, req UpdateRoleRequest) (RoleDTO, error) {
	if req.Name == nil && req.Description == nil {
		return RoleDTO{}, apperror.BadRequest("at least one field (name or description) must be provided")
	}

	var namePtr *string
	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if len(trimmed) < 2 {
			return RoleDTO{}, apperror.BadRequest("name must be at least 2 characters")
		}
		namePtr = &trimmed
	}
	var descPtr *string
	if req.Description != nil {
		trimmed := strings.TrimSpace(*req.Description)
		descPtr = &trimmed
	}

	var updated RoleDTO
	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		if err := q.LockTenantRBAC(ctx, tenantID); err != nil {
			return err
		}
		existing, txErr := s.repo.GetByID(ctx, q, tenantID, roleID)
		if txErr != nil {
			return txErr
		}
		if existing.IsSystem {
			return apperror.Forbidden("cannot modify or remove the system administrator role")
		}

		updated, txErr = s.repo.Update(ctx, q, tenantID, roleID, namePtr, descPtr)
		if txErr != nil {
			return txErr
		}
		perms, txErr := s.repo.ListPermissions(ctx, q, tenantID, roleID)
		if txErr != nil {
			return txErr
		}
		updated.Permissions = perms

		if s.audit != nil {
			meta := map[string]any{}
			if namePtr != nil {
				meta["name"] = *namePtr
			}
			if descPtr != nil {
				meta["description"] = *descPtr
			}
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &tenantID,
				ActorID:    &actorID,
				Action:     "role.update",
				TargetType: "role",
				TargetID:   updated.ID.String(),
				Metadata:   meta,
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		return RoleDTO{}, err
	}

	return updated, nil
}

func (s *service) Delete(ctx context.Context, tenantID, actorID, roleID uuid.UUID) error {
	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		if err := q.LockTenantRBAC(ctx, tenantID); err != nil {
			return err
		}
		existing, txErr := s.repo.GetByID(ctx, q, tenantID, roleID)
		if txErr != nil {
			return txErr
		}
		if existing.IsSystem {
			return apperror.Forbidden("cannot modify or remove the system administrator role")
		}

		deleted, txErr := s.repo.Delete(ctx, q, tenantID, roleID)
		if txErr != nil {
			return txErr
		}
		if deleted == 0 {
			return apperror.NotFound("role not found")
		}

		if s.audit != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &tenantID,
				ActorID:    &actorID,
				Action:     "role.delete",
				TargetType: "role",
				TargetID:   roleID.String(),
				Metadata: map[string]any{
					"name": existing.Name,
				},
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	if s.cacheInvalidator != nil {
		s.cacheInvalidator.InvalidateTenant(tenantID)
	}
	return nil
}

func (s *service) SetPermissions(ctx context.Context, tenantID, actorID, roleID uuid.UUID, req RolePermissionsRequest) (RoleDTO, error) {
	permIDs := uniqueUUIDs(req.PermissionIDs)
	var updated RoleDTO

	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		if err := q.LockTenantRBAC(ctx, tenantID); err != nil {
			return err
		}
		var txErr error
		updated, txErr = s.repo.GetByID(ctx, q, tenantID, roleID)
		if txErr != nil {
			return txErr
		}
		if updated.IsSystem {
			return apperror.Forbidden("cannot modify or remove the system administrator role")
		}

		if err := s.validateGrants(ctx, q, tenantID, actorID, permIDs); err != nil {
			return err
		}

		if txErr := s.repo.ClearPermissions(ctx, q, tenantID, roleID); txErr != nil {
			return txErr
		}
		for _, pid := range permIDs {
			if txErr := s.repo.GrantPermission(ctx, q, tenantID, roleID, pid); txErr != nil {
				return txErr
			}
		}

		perms, txErr := s.repo.ListPermissions(ctx, q, tenantID, roleID)
		if txErr != nil {
			return txErr
		}
		updated.Permissions = perms

		if s.audit != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &tenantID,
				ActorID:    &actorID,
				Action:     "role_permission.set",
				TargetType: "role",
				TargetID:   roleID.String(),
				Metadata: map[string]any{
					"permission_ids": uuidStrings(permIDs),
					"permissions":    permissionCodes(perms),
				},
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		return RoleDTO{}, err
	}

	if s.cacheInvalidator != nil {
		s.cacheInvalidator.InvalidateTenant(tenantID)
	}
	return updated, nil
}

func (s *service) GrantPermissions(ctx context.Context, tenantID, actorID, roleID uuid.UUID, req RolePermissionsRequest) (RoleDTO, error) {
	permIDs := uniqueUUIDs(req.PermissionIDs)
	if len(permIDs) == 0 {
		return RoleDTO{}, apperror.BadRequest("permission_ids must contain at least one permission ID")
	}

	var updated RoleDTO
	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		if err := q.LockTenantRBAC(ctx, tenantID); err != nil {
			return err
		}
		var txErr error
		updated, txErr = s.repo.GetByID(ctx, q, tenantID, roleID)
		if txErr != nil {
			return txErr
		}

		if err := s.validateGrants(ctx, q, tenantID, actorID, permIDs); err != nil {
			return err
		}

		for _, pid := range permIDs {
			if txErr := s.repo.GrantPermission(ctx, q, tenantID, roleID, pid); txErr != nil {
				return txErr
			}
		}

		perms, txErr := s.repo.ListPermissions(ctx, q, tenantID, roleID)
		if txErr != nil {
			return txErr
		}
		updated.Permissions = perms

		if s.audit != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &tenantID,
				ActorID:    &actorID,
				Action:     "role_permission.grant",
				TargetType: "role",
				TargetID:   roleID.String(),
				Metadata: map[string]any{
					"granted_permission_ids": uuidStrings(permIDs),
				},
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		return RoleDTO{}, err
	}

	if s.cacheInvalidator != nil {
		s.cacheInvalidator.InvalidateTenant(tenantID)
	}
	return updated, nil
}

func (s *service) RevokePermission(ctx context.Context, tenantID, actorID, roleID, permID uuid.UUID) error {
	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		if err := q.LockTenantRBAC(ctx, tenantID); err != nil {
			return err
		}
		existing, txErr := s.repo.GetByID(ctx, q, tenantID, roleID)
		if txErr != nil {
			return txErr
		}
		if existing.IsSystem {
			return apperror.Forbidden("cannot modify or remove the system administrator role")
		}

		rows, txErr := s.repo.RevokePermission(ctx, q, tenantID, roleID, permID)
		if txErr != nil {
			return txErr
		}
		if rows == 0 {
			return apperror.NotFound("role permission mapping not found")
		}

		if s.audit != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &tenantID,
				ActorID:    &actorID,
				Action:     "role_permission.revoke",
				TargetType: "role",
				TargetID:   roleID.String(),
				Metadata: map[string]any{
					"revoked_permission_id": permID.String(),
				},
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	if s.cacheInvalidator != nil {
		s.cacheInvalidator.InvalidateTenant(tenantID)
	}
	return nil
}

func (s *service) validateGrants(ctx context.Context, q db.Querier, tenantID, actorID uuid.UUID, permIDs []uuid.UUID) error {
	if len(permIDs) == 0 {
		return nil
	}
	count, err := s.repo.CountPermissionsByIDs(ctx, q, permIDs)
	if err != nil {
		return err
	}
	if int(count) != len(permIDs) {
		return apperror.BadRequest("one or more permission_ids do not exist")
	}
	return rbac.RequireDelegation(ctx, q, tenantID, actorID, nil, permIDs)
}

func uniqueUUIDs(in []uuid.UUID) []uuid.UUID {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[uuid.UUID]struct{}, len(in))
	out := make([]uuid.UUID, 0, len(in))
	for _, id := range in {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func uuidStrings(ids []uuid.UUID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}

func permissionCodes(perms []permission.PermissionDTO) []string {
	out := make([]string, 0, len(perms))
	for _, p := range perms {
		out = append(out, p.Code)
	}
	return out
}
