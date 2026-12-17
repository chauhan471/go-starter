package user

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"go-starter/internal/apperror"
	"go-starter/internal/audit"
	"go-starter/internal/auth"
	"go-starter/internal/db"
	"go-starter/internal/rbac"
	"go-starter/internal/response"
)

// CacheInvalidator clears cached permissions for a user in a tenant.
type CacheInvalidator interface {
	InvalidateUser(tenantID, userID uuid.UUID)
}

// Service handles tenant-scoped user lifecycle and multi-role assignment.
type Service interface {
	Create(ctx context.Context, tenantID, actorID uuid.UUID, req CreateUserRequest) (UserDTO, error)
	GetByID(ctx context.Context, tenantID, userID uuid.UUID) (UserDTO, error)
	List(ctx context.Context, tenantID uuid.UUID, query ListUsersQuery) ([]UserDTO, response.PageMeta, error)
	Update(ctx context.Context, tenantID, actorID, userID uuid.UUID, req UpdateUserRequest) (UserDTO, error)
	Delete(ctx context.Context, tenantID, actorID, userID uuid.UUID) error
	GetRoles(ctx context.Context, tenantID, userID uuid.UUID) ([]RoleSummaryDTO, error)
	SetRoles(ctx context.Context, tenantID, actorID, userID uuid.UUID, req SetUserRolesRequest) ([]RoleSummaryDTO, error)
	AssignRoles(ctx context.Context, tenantID, actorID, userID uuid.UUID, req AssignUserRolesRequest) ([]RoleSummaryDTO, error)
	RevokeRole(ctx context.Context, tenantID, actorID, userID, roleID uuid.UUID) error
}

type service struct {
	repo             Repository
	audit            audit.Recorder
	cacheInvalidator CacheInvalidator
	bcryptCost       int
}

// NewService constructs a user Service.
func NewService(repo Repository, auditRecorder audit.Recorder, invalidator CacheInvalidator, bcryptCost int) Service {
	if bcryptCost < 4 || bcryptCost > 31 {
		bcryptCost = 10
	}
	return &service{
		repo:             repo,
		audit:            auditRecorder,
		cacheInvalidator: invalidator,
		bcryptCost:       bcryptCost,
	}
}

func (s *service) Create(ctx context.Context, tenantID, actorID uuid.UUID, req CreateUserRequest) (UserDTO, error) {
	email := strings.ToLower(strings.TrimSpace(req.Email))
	fullName := strings.TrimSpace(req.FullName)
	status := strings.ToLower(strings.TrimSpace(req.Status))
	if status == "" {
		status = StatusActive
	}
	roleIDs := uniqueUUIDs(req.RoleIDs)

	var created UserDTO
	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		if err := q.LockTenantRBAC(ctx, tenantID); err != nil {
			return err
		}
		if err := s.validateGrants(ctx, q, tenantID, actorID, roleIDs); err != nil {
			return err
		}

		var targetUserID uuid.UUID
		linkedExisting := false

		existing, txErr := s.repo.GetGlobalByEmail(ctx, q, email)
		if txErr != nil {
			if !errors.Is(txErr, pgx.ErrNoRows) {
				return txErr
			}
			if strings.TrimSpace(req.Password) == "" {
				return apperror.ValidationFailed([]apperror.FieldError{
					{Field: "password", Reason: "is required when creating a new user"},
				})
			}
			hash, hashErr := auth.HashPassword(req.Password, s.bcryptCost)
			if hashErr != nil {
				return hashErr
			}
			u, createErr := s.repo.CreateGlobal(ctx, q, email, hash, fullName, false)
			if createErr != nil {
				return createErr
			}
			targetUserID = u.ID
		} else {
			linkedExisting = true
			targetUserID = existing.ID

			_, memErr := s.repo.GetMembership(ctx, q, tenantID, targetUserID)
			if memErr == nil {
				return apperror.Conflict("user already exists in this tenant")
			}
			if !errors.Is(memErr, pgx.ErrNoRows) {
				return memErr
			}
			// Clear stale roles if a previously soft-deleted membership is being restored.
			if clearErr := s.repo.ClearUserRoles(ctx, q, tenantID, targetUserID); clearErr != nil {
				return clearErr
			}
		}

		if _, txErr := s.repo.UpsertMembership(ctx, q, tenantID, targetUserID, status); txErr != nil {
			return txErr
		}

		for _, rid := range roleIDs {
			if txErr := s.repo.AssignUserRole(ctx, q, tenantID, targetUserID, rid); txErr != nil {
				return txErr
			}
		}

		created, txErr = s.repo.GetByID(ctx, q, tenantID, targetUserID)
		if txErr != nil {
			return txErr
		}

		if s.audit != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &tenantID,
				ActorID:    &actorID,
				Action:     "user.create",
				TargetType: "user",
				TargetID:   created.ID.String(),
				Metadata: map[string]any{
					"email":           created.Email,
					"status":          created.Status,
					"linked_existing": linkedExisting,
				},
			}); txErr != nil {
				return txErr
			}

			if len(roleIDs) > 0 {
				if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
					TenantID:   &tenantID,
					ActorID:    &actorID,
					Action:     "user_role.assign",
					TargetType: "user",
					TargetID:   created.ID.String(),
					Metadata: map[string]any{
						"role_ids": uuidStrings(roleIDs),
					},
				}); txErr != nil {
					return txErr
				}
			}
		}
		return nil
	})
	if err != nil {
		return UserDTO{}, err
	}

	if s.cacheInvalidator != nil {
		s.cacheInvalidator.InvalidateUser(tenantID, created.ID)
	}
	return created, nil
}

func (s *service) GetByID(ctx context.Context, tenantID, userID uuid.UUID) (UserDTO, error) {
	return s.repo.GetByID(ctx, nil, tenantID, userID)
}

func (s *service) List(ctx context.Context, tenantID uuid.UUID, query ListUsersQuery) ([]UserDTO, response.PageMeta, error) {
	page, pageSize, limit, offset := query.Normalize()
	filter := ListFilter{
		TenantID: tenantID,
		Limit:    limit,
		Offset:   offset,
	}

	if v := strings.ToLower(strings.TrimSpace(query.Status)); v != "" {
		filter.Status = &v
	}
	if v := strings.TrimSpace(query.Search); v != "" {
		filter.Search = &v
	}
	if v := strings.TrimSpace(query.RoleID); v != "" {
		rid, err := uuid.Parse(v)
		if err != nil {
			return nil, response.PageMeta{}, apperror.BadRequest("role_id must be a valid UUID")
		}
		filter.RoleID = &rid
	}

	items, total, err := s.repo.List(ctx, filter)
	if err != nil {
		return nil, response.PageMeta{}, err
	}
	return items, response.NewPageMeta(page, pageSize, total), nil
}

func (s *service) Update(ctx context.Context, tenantID, actorID, userID uuid.UUID, req UpdateUserRequest) (UserDTO, error) {
	if req.FullName == nil && req.Password == nil && req.Status == nil {
		return UserDTO{}, apperror.BadRequest("at least one field (full_name, password, or status) must be provided")
	}

	var namePtr *string
	if req.FullName != nil {
		trimmed := strings.TrimSpace(*req.FullName)
		if len(trimmed) < 2 {
			return UserDTO{}, apperror.BadRequest("full_name must be at least 2 characters")
		}
		namePtr = &trimmed
	}

	var hashPtr *string
	if req.Password != nil {
		hash, err := auth.HashPassword(*req.Password, s.bcryptCost)
		if err != nil {
			return UserDTO{}, err
		}
		hashPtr = &hash
	}

	var statusPtr *string
	if req.Status != nil {
		sVal := strings.ToLower(strings.TrimSpace(*req.Status))
		statusPtr = &sVal
	}

	var updated UserDTO
	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		if err := q.LockTenantRBAC(ctx, tenantID); err != nil {
			return err
		}
		// Ensure target user has an active/non-deleted membership in caller's tenant first (404 otherwise).
		if _, txErr := s.repo.GetMembership(ctx, q, tenantID, userID); txErr != nil {
			return txErr
		}

		if hashPtr != nil && actorID != userID {
			return apperror.Forbidden("only the account owner can change their global password")
		}
		if namePtr != nil || hashPtr != nil {
			if _, txErr := s.repo.UpdateGlobalProfile(ctx, q, userID, namePtr, hashPtr); txErr != nil {
				return txErr
			}
		}

		if statusPtr != nil {
			if *statusPtr == StatusSuspended && actorID == userID {
				return apperror.Forbidden("cannot remove your own access")
			}
			if _, txErr := s.repo.UpdateMembershipStatus(ctx, q, tenantID, userID, *statusPtr); txErr != nil {
				return txErr
			}
			if *statusPtr == StatusSuspended {
				if err := rbac.RequireAdmin(ctx, q, tenantID); err != nil {
					return err
				}

				if txErr := s.repo.RevokeTenantTokens(ctx, q, tenantID, userID); txErr != nil {
					return txErr
				}
			}
		}

		var txErr error
		updated, txErr = s.repo.GetByID(ctx, q, tenantID, userID)
		if txErr != nil {
			return txErr
		}

		if s.audit != nil {
			meta := map[string]any{}
			if namePtr != nil {
				meta["full_name"] = *namePtr
			}
			if hashPtr != nil {
				meta["password_updated"] = true
			}
			if statusPtr != nil {
				meta["status"] = *statusPtr
			}
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &tenantID,
				ActorID:    &actorID,
				Action:     "user.update",
				TargetType: "user",
				TargetID:   userID.String(),
				Metadata:   meta,
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		return UserDTO{}, err
	}

	if s.cacheInvalidator != nil && statusPtr != nil {
		s.cacheInvalidator.InvalidateUser(tenantID, userID)
	}
	return updated, nil
}

func (s *service) Delete(ctx context.Context, tenantID, actorID, userID uuid.UUID) error {
	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		if err := q.LockTenantRBAC(ctx, tenantID); err != nil {
			return err
		}
		existing, txErr := s.repo.GetByID(ctx, q, tenantID, userID)
		if txErr != nil {
			return txErr
		}

		if actorID == userID {
			return apperror.Forbidden("cannot remove your own access")
		}
		if _, txErr := s.repo.SoftDeleteMembership(ctx, q, tenantID, userID); txErr != nil {
			return txErr
		}
		if txErr := s.repo.RevokeTenantTokens(ctx, q, tenantID, userID); txErr != nil {
			return txErr
		}

		if err := rbac.RequireAdmin(ctx, q, tenantID); err != nil {
			return err
		}
		if s.audit != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &tenantID,
				ActorID:    &actorID,
				Action:     "user.delete",
				TargetType: "user",
				TargetID:   userID.String(),
				Metadata: map[string]any{
					"email": existing.Email,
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
		s.cacheInvalidator.InvalidateUser(tenantID, userID)
	}
	return nil
}

func (s *service) GetRoles(ctx context.Context, tenantID, userID uuid.UUID) ([]RoleSummaryDTO, error) {
	if _, err := s.repo.GetMembership(ctx, nil, tenantID, userID); err != nil {
		return nil, err
	}
	return s.repo.ListUserRoles(ctx, nil, tenantID, userID)
}

func (s *service) SetRoles(ctx context.Context, tenantID, actorID, userID uuid.UUID, req SetUserRolesRequest) ([]RoleSummaryDTO, error) {
	roleIDs := uniqueUUIDs(req.RoleIDs)
	var roles []RoleSummaryDTO

	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		if err := q.LockTenantRBAC(ctx, tenantID); err != nil {
			return err
		}
		if _, txErr := s.repo.GetMembership(ctx, q, tenantID, userID); txErr != nil {
			return txErr
		}

		if err := s.validateGrants(ctx, q, tenantID, actorID, roleIDs); err != nil {
			return err
		}

		if actorID == userID {
			return apperror.Forbidden("cannot remove your own access")
		}
		if txErr := s.repo.ClearUserRoles(ctx, q, tenantID, userID); txErr != nil {
			return txErr
		}
		for _, rid := range roleIDs {
			if txErr := s.repo.AssignUserRole(ctx, q, tenantID, userID, rid); txErr != nil {
				return txErr
			}
		}

		var txErr error
		roles, txErr = s.repo.ListUserRoles(ctx, q, tenantID, userID)
		if txErr != nil {
			return txErr
		}

		if err := rbac.RequireAdmin(ctx, q, tenantID); err != nil {
			return err
		}
		if s.audit != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &tenantID,
				ActorID:    &actorID,
				Action:     "user_role.set",
				TargetType: "user",
				TargetID:   userID.String(),
				Metadata: map[string]any{
					"role_ids": uuidStrings(roleIDs),
				},
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if s.cacheInvalidator != nil {
		s.cacheInvalidator.InvalidateUser(tenantID, userID)
	}
	return roles, nil
}

func (s *service) AssignRoles(ctx context.Context, tenantID, actorID, userID uuid.UUID, req AssignUserRolesRequest) ([]RoleSummaryDTO, error) {
	roleIDs := uniqueUUIDs(req.RoleIDs)
	if len(roleIDs) == 0 {
		return nil, apperror.BadRequest("role_ids must contain at least one role ID")
	}

	var roles []RoleSummaryDTO
	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		if err := q.LockTenantRBAC(ctx, tenantID); err != nil {
			return err
		}
		if _, txErr := s.repo.GetMembership(ctx, q, tenantID, userID); txErr != nil {
			return txErr
		}

		if err := s.validateGrants(ctx, q, tenantID, actorID, roleIDs); err != nil {
			return err
		}

		for _, rid := range roleIDs {
			if txErr := s.repo.AssignUserRole(ctx, q, tenantID, userID, rid); txErr != nil {
				return txErr
			}
		}

		var txErr error
		roles, txErr = s.repo.ListUserRoles(ctx, q, tenantID, userID)
		if txErr != nil {
			return txErr
		}

		if s.audit != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &tenantID,
				ActorID:    &actorID,
				Action:     "user_role.assign",
				TargetType: "user",
				TargetID:   userID.String(),
				Metadata: map[string]any{
					"assigned_role_ids": uuidStrings(roleIDs),
				},
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if s.cacheInvalidator != nil {
		s.cacheInvalidator.InvalidateUser(tenantID, userID)
	}
	return roles, nil
}

func (s *service) RevokeRole(ctx context.Context, tenantID, actorID, userID, roleID uuid.UUID) error {
	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		if err := q.LockTenantRBAC(ctx, tenantID); err != nil {
			return err
		}
		if _, txErr := s.repo.GetMembership(ctx, q, tenantID, userID); txErr != nil {
			return txErr
		}

		if actorID == userID {
			return apperror.Forbidden("cannot remove your own access")
		}
		rows, txErr := s.repo.RevokeUserRole(ctx, q, tenantID, userID, roleID)
		if txErr != nil {
			return txErr
		}
		if rows == 0 {
			return apperror.NotFound("user role assignment not found")
		}

		if err := rbac.RequireAdmin(ctx, q, tenantID); err != nil {
			return err
		}
		if s.audit != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &tenantID,
				ActorID:    &actorID,
				Action:     "user_role.revoke",
				TargetType: "user",
				TargetID:   userID.String(),
				Metadata: map[string]any{
					"revoked_role_id": roleID.String(),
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
		s.cacheInvalidator.InvalidateUser(tenantID, userID)
	}
	return nil
}

func (s *service) validateGrants(ctx context.Context, q db.Querier, tenantID, actorID uuid.UUID, roleIDs []uuid.UUID) error {
	if len(roleIDs) == 0 {
		return nil
	}
	count, err := s.repo.CountRolesInTenant(ctx, q, tenantID, roleIDs)
	if err != nil {
		return err
	}
	if int(count) != len(roleIDs) {
		return apperror.NotFound("one or more roles not found")
	}
	return rbac.RequireDelegation(ctx, q, tenantID, actorID, roleIDs, nil)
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
