package permission

import (
	"context"
	"regexp"
	"sort"
	"strings"

	"github.com/google/uuid"

	"go-starter/internal/apperror"
	"go-starter/internal/audit"
	"go-starter/internal/db"
	"go-starter/internal/response"
)

var tokenSegmentPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,63}$`)

// Service handles permission catalog operations and cached RBAC checks.
type Service interface {
	Create(ctx context.Context, tenantID, actorID uuid.UUID, req CreatePermissionRequest) (PermissionDTO, error)
	List(ctx context.Context, query ListPermissionsQuery) ([]PermissionDTO, response.PageMeta, error)
	HasPermission(ctx context.Context, tenantID, userID uuid.UUID, perm string) (bool, error)
	GetUserPermissions(ctx context.Context, tenantID, userID uuid.UUID) ([]string, error)
	InvalidateUser(tenantID, userID uuid.UUID)
	InvalidateTenant(tenantID uuid.UUID)
}

type service struct {
	repo  Repository
	cache Cache
	audit audit.Recorder
}

// NewService constructs a permission Service.
func NewService(repo Repository, cache Cache, auditRecorder audit.Recorder) Service {
	if cache == nil {
		cache = NewMemoryCache(0)
	}
	return &service{
		repo:  repo,
		cache: cache,
		audit: auditRecorder,
	}
}

func (s *service) Create(ctx context.Context, tenantID, actorID uuid.UUID, req CreatePermissionRequest) (PermissionDTO, error) {
	resource := strings.ToLower(strings.TrimSpace(req.Resource))
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if !tokenSegmentPattern.MatchString(resource) {
		return PermissionDTO{}, apperror.BadRequest("resource must be lowercase alphanumeric (with '_' or '-') starting with a letter")
	}
	if !tokenSegmentPattern.MatchString(action) {
		return PermissionDTO{}, apperror.BadRequest("action must be lowercase alphanumeric (with '_' or '-') starting with a letter")
	}
	code := resource + ":" + action
	desc := strings.TrimSpace(req.Description)

	var created PermissionDTO
	err := s.repo.ExecTx(ctx, func(q db.Querier) error {
		var txErr error
		created, txErr = s.repo.Create(ctx, q, resource, action, code, desc)
		if txErr != nil {
			return txErr
		}
		if s.audit != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &tenantID,
				ActorID:    &actorID,
				Action:     "permission.create",
				TargetType: "permission",
				TargetID:   created.ID.String(),
				Metadata: map[string]any{
					"code":        created.Code,
					"resource":    created.Resource,
					"action":      created.Action,
					"description": created.Description,
				},
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		return PermissionDTO{}, err
	}
	return created, nil
}

func (s *service) List(ctx context.Context, query ListPermissionsQuery) ([]PermissionDTO, response.PageMeta, error) {
	page, pageSize, limit, offset := query.Normalize()
	filter := ListFilter{
		Limit:  limit,
		Offset: offset,
	}
	if v := strings.ToLower(strings.TrimSpace(query.Resource)); v != "" {
		filter.Resource = &v
	}
	if v := strings.ToLower(strings.TrimSpace(query.Action)); v != "" {
		filter.Action = &v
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

func (s *service) HasPermission(ctx context.Context, tenantID, userID uuid.UUID, perm string) (bool, error) {
	return s.cache.HasPermission(ctx, tenantID, userID, perm, s.repo.ListUserEffectiveCodes)
}

func (s *service) GetUserPermissions(ctx context.Context, tenantID, userID uuid.UUID) ([]string, error) {
	set, err := s.cache.GetPermissions(ctx, tenantID, userID, s.repo.ListUserEffectiveCodes)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(set))
	for code := range set {
		out = append(out, code)
	}
	sort.Strings(out)
	return out, nil
}

func (s *service) InvalidateUser(tenantID, userID uuid.UUID) {
	s.cache.InvalidateUser(tenantID, userID)
}

func (s *service) InvalidateTenant(tenantID uuid.UUID) {
	s.cache.InvalidateTenant(tenantID)
}
