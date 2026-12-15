package tenant

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"go-starter/internal/apperror"
	"go-starter/internal/audit"
	"go-starter/internal/auth"
	"go-starter/internal/db"
	"go-starter/internal/middleware"
	"go-starter/internal/response"
)

var tenantCodePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}[a-z0-9]$`)

// Service handles tenant organization lifecycle and isolation checks.
type Service interface {
	Create(ctx context.Context, actor middleware.AuthContext, req CreateTenantRequest) (TenantDTO, error)
	GetByID(ctx context.Context, actor middleware.AuthContext, id uuid.UUID) (TenantDTO, error)
	GetCurrent(ctx context.Context, actor middleware.AuthContext) (TenantDTO, error)
	List(ctx context.Context, actor middleware.AuthContext, query ListTenantsQuery) ([]TenantDTO, response.PageMeta, error)
	Update(ctx context.Context, actor middleware.AuthContext, id uuid.UUID, req UpdateTenantRequest) (TenantDTO, error)
}

type service struct {
	repo        Repository
	audit       audit.Recorder
	statusCache *middleware.TenantStatusCache
	bcryptCost  int
}

// NewService constructs a tenant Service.
func NewService(repo Repository, auditRecorder audit.Recorder, statusCache *middleware.TenantStatusCache, bcryptCost int) Service {
	if bcryptCost < 4 || bcryptCost > 31 {
		bcryptCost = 10
	}
	return &service{
		repo:        repo,
		audit:       auditRecorder,
		statusCache: statusCache,
		bcryptCost:  bcryptCost,
	}
}

func (s *service) Create(ctx context.Context, actor middleware.AuthContext, req CreateTenantRequest) (TenantDTO, error) {
	name := strings.TrimSpace(req.Name)
	code := strings.ToLower(strings.TrimSpace(req.Code))
	if !tenantCodePattern.MatchString(code) {
		return TenantDTO{}, apperror.BadRequest("code must be 3-64 lowercase alphanumeric characters or hyphens, starting and ending with alphanumeric")
	}

	status := strings.ToLower(strings.TrimSpace(req.Status))
	if status == "" {
		status = StatusActive
	}

	var created TenantDTO
	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		var txErr error
		created, txErr = s.repo.Create(ctx, q, name, code, status)
		if txErr != nil {
			return txErr
		}

		adminRoleID, txErr := s.repo.SeedDefaultRoles(ctx, q, created.ID)
		if txErr != nil {
			return txErr
		}

		if req.AdminUser != nil {
			if txErr := s.provisionBootstrapAdmin(ctx, q, created.ID, adminRoleID, req.AdminUser); txErr != nil {
				return txErr
			}
		}

		if s.audit != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &created.ID,
				ActorID:    &actor.UserID,
				Action:     "tenant.create",
				TargetType: "tenant",
				TargetID:   created.ID.String(),
				Metadata: map[string]any{
					"name":   created.Name,
					"code":   created.Code,
					"status": created.Status,
				},
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		return TenantDTO{}, err
	}

	return created, nil
}

func (s *service) provisionBootstrapAdmin(
	ctx context.Context,
	q db.Querier,
	tenantID, adminRoleID uuid.UUID,
	adminReq *BootstrapAdminRequest,
) error {
	email := strings.ToLower(strings.TrimSpace(adminReq.Email))
	var userID uuid.UUID

	existing, err := q.GetUserByEmail(ctx, email)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if strings.TrimSpace(adminReq.Password) == "" {
			return apperror.ValidationFailed([]apperror.FieldError{
				{Field: "admin_user.password", Reason: "is required when creating a new admin user"},
			})
		}
		hash, hashErr := auth.HashPassword(adminReq.Password, s.bcryptCost)
		if hashErr != nil {
			return hashErr
		}
		u, createErr := q.CreateUser(ctx, db.CreateUserParams{
			Email:           email,
			PasswordHash:    hash,
			FullName:        strings.TrimSpace(adminReq.FullName),
			IsPlatformAdmin: false,
		})
		if createErr != nil {
			return createErr
		}
		userID = u.ID
	} else {
		userID = existing.ID
	}

	if _, err := q.UpsertTenantUser(ctx, db.UpsertTenantUserParams{
		TenantID: tenantID,
		UserID:   userID,
		Status:   StatusActive,
	}); err != nil {
		return err
	}

	return q.AssignUserRole(ctx, db.AssignUserRoleParams{
		TenantID: tenantID,
		UserID:   userID,
		RoleID:   adminRoleID,
	})
}

func (s *service) GetByID(ctx context.Context, actor middleware.AuthContext, id uuid.UUID) (TenantDTO, error) {
	if !actor.IsPlatformAdmin && id != actor.TenantID {
		return TenantDTO{}, apperror.NotFound("tenant not found")
	}
	return s.repo.GetByID(ctx, id)
}

func (s *service) GetCurrent(ctx context.Context, actor middleware.AuthContext) (TenantDTO, error) {
	return s.repo.GetByID(ctx, actor.TenantID)
}

func (s *service) List(ctx context.Context, actor middleware.AuthContext, query ListTenantsQuery) ([]TenantDTO, response.PageMeta, error) {
	page, pageSize, limit, offset := query.Normalize()
	if !actor.IsPlatformAdmin {
		current, err := s.repo.GetByID(ctx, actor.TenantID)
		if err != nil {
			return nil, response.PageMeta{}, err
		}
		items := []TenantDTO{}
		if matchesTenantFilter(current, query) {
			items = append(items, current)
		}
		return items, response.NewPageMeta(page, pageSize, int64(len(items))), nil
	}

	filter := ListFilter{
		Limit:  limit,
		Offset: offset,
	}
	if v := strings.ToLower(strings.TrimSpace(query.Status)); v != "" {
		filter.Status = &v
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

func (s *service) Update(ctx context.Context, actor middleware.AuthContext, id uuid.UUID, req UpdateTenantRequest) (TenantDTO, error) {
	if !actor.IsPlatformAdmin && id != actor.TenantID {
		return TenantDTO{}, apperror.NotFound("tenant not found")
	}
	if req.Name == nil && req.Status == nil {
		return TenantDTO{}, apperror.BadRequest("at least one field (name or status) must be provided")
	}

	var namePtr *string
	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		if len(trimmed) < 2 {
			return TenantDTO{}, apperror.BadRequest("name must be at least 2 characters")
		}
		namePtr = &trimmed
	}
	var statusPtr *string
	if req.Status != nil {
		trimmed := strings.ToLower(strings.TrimSpace(*req.Status))
		statusPtr = &trimmed
	}

	var updated TenantDTO
	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		var txErr error
		updated, txErr = s.repo.Update(ctx, q, id, namePtr, statusPtr)
		if txErr != nil {
			return txErr
		}

		if s.audit != nil {
			meta := map[string]any{}
			if namePtr != nil {
				meta["name"] = *namePtr
			}
			if statusPtr != nil {
				meta["status"] = *statusPtr
			}
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &updated.ID,
				ActorID:    &actor.UserID,
				Action:     "tenant.update",
				TargetType: "tenant",
				TargetID:   updated.ID.String(),
				Metadata:   meta,
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		return TenantDTO{}, err
	}

	if s.statusCache != nil {
		s.statusCache.Invalidate(updated.ID)
	}

	return updated, nil
}

func matchesTenantFilter(t TenantDTO, query ListTenantsQuery) bool {
	if s := strings.ToLower(strings.TrimSpace(query.Status)); s != "" && t.Status != s {
		return false
	}
	if q := strings.ToLower(strings.TrimSpace(query.Search)); q != "" {
		if !strings.Contains(strings.ToLower(t.Name), q) && !strings.Contains(strings.ToLower(t.Code), q) {
			return false
		}
	}
	return true
}
