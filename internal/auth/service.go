package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"go-starter/internal/apperror"
	"go-starter/internal/audit"
	"go-starter/internal/db"
)

// PermissionResolver resolves effective permissions for a user in a tenant.
type PermissionResolver interface {
	GetUserPermissions(ctx context.Context, tenantID, userID uuid.UUID) ([]string, error)
}

// Service handles authentication, refresh token rotation, logout, and identity lookup.
type Service interface {
	Login(ctx context.Context, req LoginRequest, clientIP, userAgent string) (LoginResponse, error)
	Refresh(ctx context.Context, req RefreshRequest, clientIP, userAgent string) (TokenPair, error)
	Logout(ctx context.Context, req LogoutRequest, actorID, tenantID *uuid.UUID) error
	Me(ctx context.Context, tenantID, userID uuid.UUID) (MeResponse, error)
	ListMyTenants(ctx context.Context, userID uuid.UUID) ([]UserTenantDTO, error)
}

type service struct {
	repo   Repository
	tokens *TokenManager
	perms  PermissionResolver
	audit  audit.Recorder
}

// NewService constructs an authentication Service.
func NewService(repo Repository, tokens *TokenManager, perms PermissionResolver, auditRecorder audit.Recorder) Service {
	return &service{
		repo:   repo,
		tokens: tokens,
		perms:  perms,
		audit:  auditRecorder,
	}
}

func (s *service) Login(ctx context.Context, req LoginRequest, clientIP, userAgent string) (LoginResponse, error) {
	tenantCode := strings.ToLower(strings.TrimSpace(req.TenantCode))
	tenantIDStr := strings.TrimSpace(req.TenantID)
	if tenantCode == "" && tenantIDStr == "" {
		return LoginResponse{}, apperror.BadRequest("either tenant_code or tenant_id is required")
	}

	var t db.Tenant
	var err error
	if tenantIDStr != "" {
		tid, parseErr := uuid.Parse(tenantIDStr)
		if parseErr != nil {
			return LoginResponse{}, apperror.BadRequest("tenant_id must be a valid UUID")
		}
		t, err = s.repo.GetTenantByID(ctx, tid)
	} else {
		t, err = s.repo.GetTenantByCode(ctx, tenantCode)
	}
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return LoginResponse{}, apperror.Unauthorized("invalid email, password, or tenant")
		}
		return LoginResponse{}, err
	}

	if t.Status != "active" {
		return LoginResponse{}, &apperror.AppError{
			Status:  http.StatusForbidden,
			Code:    "tenant_suspended",
			Message: "tenant organization is suspended",
		}
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	u, err := s.repo.GetUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return LoginResponse{}, apperror.Unauthorized("invalid email, password, or tenant")
		}
		return LoginResponse{}, err
	}

	membership, err := s.repo.GetMembership(ctx, t.ID, u.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return LoginResponse{}, apperror.Unauthorized("invalid email, password, or tenant")
		}
		return LoginResponse{}, err
	}

	if membership.Status != "active" {
		return LoginResponse{}, &apperror.AppError{
			Status:  http.StatusForbidden,
			Code:    "user_suspended",
			Message: "user account is suspended in this tenant",
		}
	}

	if err := VerifyPassword(u.PasswordHash, req.Password); err != nil {
		if s.audit != nil {
			_ = s.audit.Record(ctx, audit.RecordInput{
				TenantID:   &t.ID,
				ActorID:    &u.ID,
				Action:     "auth.login_failed",
				TargetType: "user",
				TargetID:   u.ID.String(),
				Metadata: map[string]any{
					"reason":     "invalid_password",
					"ip":         clientIP,
					"user_agent": userAgent,
				},
			})
		}
		return LoginResponse{}, apperror.Unauthorized("invalid email, password, or tenant")
	}

	accessToken, _, err := s.tokens.GenerateAccessToken(u.ID, t.ID, u.Email, u.IsPlatformAdmin)
	if err != nil {
		return LoginResponse{}, err
	}

	refreshID := uuid.New()
	refreshToken, refreshClaims, err := s.tokens.GenerateRefreshToken(refreshID, u.ID, t.ID, u.Email, u.IsPlatformAdmin)
	if err != nil {
		return LoginResponse{}, err
	}

	err = s.repo.ExecTx(ctx, func(q db.Querier) error {
		if _, txErr := s.repo.CreateRefreshToken(
			ctx, q,
			refreshID,
			t.ID,
			u.ID,
			HashToken(refreshToken),
			time.Unix(refreshClaims.ExpiresAt, 0).UTC(),
		); txErr != nil {
			return txErr
		}

		if s.audit != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &t.ID,
				ActorID:    &u.ID,
				Action:     "auth.login",
				TargetType: "user",
				TargetID:   u.ID.String(),
				Metadata: map[string]any{
					"ip":         clientIP,
					"user_agent": userAgent,
				},
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		return LoginResponse{}, err
	}

	return LoginResponse{
		TokenPair: TokenPair{
			AccessToken:  accessToken,
			RefreshToken: refreshToken,
			TokenType:    "Bearer",
			ExpiresIn:    int64(s.tokens.AccessTTL().Seconds()),
		},
		User: UserSummary{
			ID:              u.ID,
			Email:           u.Email,
			FullName:        u.FullName,
			Status:          membership.Status,
			IsPlatformAdmin: u.IsPlatformAdmin,
		},
		Tenant: TenantSummary{
			ID:     t.ID,
			Name:   t.Name,
			Code:   t.Code,
			Status: t.Status,
		},
	}, nil
}

func (s *service) Refresh(ctx context.Context, req RefreshRequest, clientIP, userAgent string) (TokenPair, error) {
	claims, err := s.tokens.ParseAndValidate(strings.TrimSpace(req.RefreshToken), TokenTypeRefresh)
	if err != nil {
		if errors.Is(err, ErrExpiredToken) {
			return TokenPair{}, apperror.Unauthorized("refresh token has expired")
		}
		return TokenPair{}, apperror.Unauthorized("invalid refresh token")
	}

	tokenHash := HashToken(strings.TrimSpace(req.RefreshToken))
	stored, err := s.repo.GetRefreshTokenByHash(ctx, tokenHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TokenPair{}, apperror.Unauthorized("refresh token not found")
		}
		return TokenPair{}, err
	}

	if stored.RevokedAt != nil {
		// Potential token reuse attack: revoke all active sessions for (tenant_id, user_id).
		_ = s.repo.RevokeUserTenantRefreshTokens(ctx, nil, stored.TenantID, stored.UserID)
		return TokenPair{}, apperror.Unauthorized("refresh token has been revoked")
	}
	if time.Now().UTC().After(stored.ExpiresAt) {
		return TokenPair{}, apperror.Unauthorized("refresh token has expired")
	}

	t, err := s.repo.GetTenantByID(ctx, stored.TenantID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TokenPair{}, apperror.Unauthorized("tenant not found")
		}
		return TokenPair{}, err
	}
	if t.Status != "active" {
		return TokenPair{}, &apperror.AppError{
			Status:  http.StatusForbidden,
			Code:    "tenant_suspended",
			Message: "tenant organization is suspended",
		}
	}

	u, err := s.repo.GetUserByID(ctx, stored.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TokenPair{}, apperror.Unauthorized("user no longer active")
		}
		return TokenPair{}, err
	}

	membership, err := s.repo.GetMembership(ctx, stored.TenantID, stored.UserID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TokenPair{}, apperror.Unauthorized("user membership is no longer active")
		}
		return TokenPair{}, err
	}
	if membership.Status != "active" {
		return TokenPair{}, &apperror.AppError{
			Status:  http.StatusForbidden,
			Code:    "user_suspended",
			Message: "user account is suspended in this tenant",
		}
	}

	accessToken, _, err := s.tokens.GenerateAccessToken(u.ID, t.ID, u.Email, u.IsPlatformAdmin)
	if err != nil {
		return TokenPair{}, err
	}
	newRefreshID := uuid.New()
	newRefreshToken, newRefreshClaims, err := s.tokens.GenerateRefreshToken(newRefreshID, u.ID, t.ID, u.Email, u.IsPlatformAdmin)
	if err != nil {
		return TokenPair{}, err
	}

	err = s.repo.ExecTx(ctx, func(q db.Querier) error {
		if _, txErr := s.repo.CreateRefreshToken(
			ctx, q,
			newRefreshID,
			t.ID,
			u.ID,
			HashToken(newRefreshToken),
			time.Unix(newRefreshClaims.ExpiresAt, 0).UTC(),
		); txErr != nil {
			return txErr
		}

		updatedRows, txErr := s.repo.RevokeRefreshToken(ctx, q, stored.ID, &newRefreshID)
		if txErr != nil {
			return txErr
		}
		if updatedRows == 0 {
			return apperror.Unauthorized("refresh token has already been used")
		}

		if s.audit != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   &t.ID,
				ActorID:    &u.ID,
				Action:     "auth.refresh",
				TargetType: "refresh_token",
				TargetID:   claims.JWTID.String(),
				Metadata: map[string]any{
					"ip":         clientIP,
					"user_agent": userAgent,
				},
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
	if err != nil {
		return TokenPair{}, err
	}

	return TokenPair{
		AccessToken:  accessToken,
		RefreshToken: newRefreshToken,
		TokenType:    "Bearer",
		ExpiresIn:    int64(s.tokens.AccessTTL().Seconds()),
	}, nil
}

func (s *service) Logout(ctx context.Context, req LogoutRequest, actorID, tenantID *uuid.UUID) error {
	rawToken := strings.TrimSpace(req.RefreshToken)
	tokenHash := HashToken(rawToken)

	// Best-effort extraction of tenant/user from token if not passed via access token.
	if claims, err := s.tokens.ParseAndValidate(rawToken, TokenTypeRefresh); err == nil {
		if actorID == nil {
			id := claims.Subject
			actorID = &id
		}
		if tenantID == nil {
			tid := claims.TenantID
			tenantID = &tid
		}
	}

	return s.repo.ExecTx(ctx, func(q db.Querier) error {
		rows, txErr := s.repo.RevokeRefreshTokenByHash(ctx, q, tokenHash)
		if txErr != nil {
			return txErr
		}
		if rows > 0 && s.audit != nil && tenantID != nil {
			if txErr := s.audit.RecordTx(ctx, q, audit.RecordInput{
				TenantID:   tenantID,
				ActorID:    actorID,
				Action:     "auth.logout",
				TargetType: "user",
				TargetID:   uuidOrEmpty(actorID),
				Metadata:   map[string]any{},
			}); txErr != nil {
				return txErr
			}
		}
		return nil
	})
}

func (s *service) Me(ctx context.Context, tenantID, userID uuid.UUID) (MeResponse, error) {
	t, err := s.repo.GetTenantByID(ctx, tenantID)
	if err != nil {
		return MeResponse{}, err
	}
	u, err := s.repo.GetUserByID(ctx, userID)
	if err != nil {
		return MeResponse{}, err
	}
	membership, err := s.repo.GetMembership(ctx, tenantID, userID)
	if err != nil {
		return MeResponse{}, err
	}

	roleRows, err := s.repo.ListUserRoles(ctx, tenantID, userID)
	if err != nil {
		return MeResponse{}, err
	}
	roles := make([]RoleSummary, 0, len(roleRows))
	for _, r := range roleRows {
		roles = append(roles, RoleSummary{
			ID:          r.ID,
			Name:        r.Name,
			Description: r.Description,
		})
	}

	var perms []string
	if s.perms != nil {
		perms, err = s.perms.GetUserPermissions(ctx, tenantID, userID)
		if err != nil {
			return MeResponse{}, err
		}
	}
	if perms == nil {
		perms = []string{}
	}

	return MeResponse{
		User: UserSummary{
			ID:              u.ID,
			Email:           u.Email,
			FullName:        u.FullName,
			Status:          membership.Status,
			IsPlatformAdmin: u.IsPlatformAdmin,
		},
		Tenant: TenantSummary{
			ID:     t.ID,
			Name:   t.Name,
			Code:   t.Code,
			Status: t.Status,
		},
		Roles:       roles,
		Permissions: perms,
	}, nil
}

func (s *service) ListMyTenants(ctx context.Context, userID uuid.UUID) ([]UserTenantDTO, error) {
	rows, err := s.repo.ListUserTenants(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]UserTenantDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, UserTenantDTO{
			ID:               row.ID,
			Name:             row.Name,
			Code:             row.Code,
			TenantStatus:     row.TenantStatus,
			MembershipStatus: row.MembershipStatus,
			JoinedAt:         row.CreatedAt,
		})
	}
	return out, nil
}

func uuidOrEmpty(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}
