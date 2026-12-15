package middleware

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"go-starter/internal/apperror"
	"go-starter/internal/response"
)

const authContextKey = "auth_context"

// ErrTokenExpired indicates that a presented access token is past its expiration time.
var ErrTokenExpired = errors.New("access token expired")

// TokenValidator validates an access token string and returns extracted claims.
type TokenValidator interface {
	ValidateAccessToken(token string) (AuthContext, error)
}

// AuthContext holds the authenticated identity extracted strictly from a validated JWT.
type AuthContext struct {
	UserID          uuid.UUID
	TenantID        uuid.UUID
	Email           string
	IsPlatformAdmin bool
	TokenID         uuid.UUID
}

// TenantStatus describes whether a tenant exists and is currently active.
type TenantStatus struct {
	Exists bool
	Active bool
}

// TenantStatusChecker checks whether a tenant exists and is active.
type TenantStatusChecker interface {
	CheckTenantStatus(ctx context.Context, tenantID uuid.UUID) (TenantStatus, error)
}

// MembershipChecker checks whether a user still has an active membership in a tenant.
type MembershipChecker interface {
	IsMembershipActive(ctx context.Context, tenantID, userID uuid.UUID) (bool, error)
}

// PermissionChecker evaluates whether (tenantID, userID) holds a required permission code.
type PermissionChecker interface {
	HasPermission(ctx context.Context, tenantID, userID uuid.UUID, perm string) (bool, error)
}

// TenantStatusCache caches tenant active/suspended checks for short TTLs and supports invalidation.
type TenantStatusCache struct {
	ttl     time.Duration
	mu      sync.RWMutex
	entries map[uuid.UUID]tenantStatusEntry
	fetchFn func(ctx context.Context, tenantID uuid.UUID) (string, error)
}

type tenantStatusEntry struct {
	status    TenantStatus
	expiresAt time.Time
}

// NewTenantStatusCache creates a cached TenantStatusChecker backed by fetchFn.
func NewTenantStatusCache(ttl time.Duration, fetchFn func(ctx context.Context, tenantID uuid.UUID) (string, error)) *TenantStatusCache {
	return &TenantStatusCache{
		ttl:     ttl,
		entries: make(map[uuid.UUID]tenantStatusEntry),
		fetchFn: fetchFn,
	}
}

// CheckTenantStatus returns cached or fresh tenant existence and active status.
func (c *TenantStatusCache) CheckTenantStatus(ctx context.Context, tenantID uuid.UUID) (TenantStatus, error) {
	if c.ttl > 0 {
		now := time.Now()
		c.mu.RLock()
		entry, ok := c.entries[tenantID]
		c.mu.RUnlock()
		if ok && now.Before(entry.expiresAt) {
			return entry.status, nil
		}
	}

	statusStr, err := c.fetchFn(ctx, tenantID)
	var res TenantStatus
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			res = TenantStatus{Exists: false, Active: false}
		} else {
			return TenantStatus{}, err
		}
	} else {
		res = TenantStatus{Exists: true, Active: statusStr == "active"}
	}

	if c.ttl > 0 && res.Exists {
		c.mu.Lock()
		c.entries[tenantID] = tenantStatusEntry{
			status:    res,
			expiresAt: time.Now().Add(c.ttl),
		}
		c.mu.Unlock()
	}

	return res, nil
}

// Invalidate drops a cached tenant status entry immediately.
func (c *TenantStatusCache) Invalidate(tenantID uuid.UUID) {
	c.mu.Lock()
	delete(c.entries, tenantID)
	c.mu.Unlock()
}

// Authenticate validates the Bearer JWT access token and injects AuthContext into Gin context.
// Returns 401 for missing/invalid/expired tokens, and 403 if the tenant is suspended.
func Authenticate(tokens TokenValidator, tenantChecker TenantStatusChecker) gin.HandlerFunc {
	return func(c *gin.Context) {
		rawHeader := strings.TrimSpace(c.GetHeader("Authorization"))
		if rawHeader == "" {
			response.Error(c, apperror.Unauthorized("missing authorization header"))
			return
		}

		parts := strings.SplitN(rawHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
			response.Error(c, apperror.Unauthorized("invalid authorization header format"))
			return
		}

		claims, err := tokens.ValidateAccessToken(strings.TrimSpace(parts[1]))
		if err != nil {
			if errors.Is(err, ErrTokenExpired) {
				response.Error(c, apperror.Unauthorized("access token has expired"))
				return
			}
			response.Error(c, apperror.Unauthorized("invalid access token"))
			return
		}

		if tenantChecker != nil {
			ts, err := tenantChecker.CheckTenantStatus(c.Request.Context(), claims.TenantID)
			if err != nil {
				response.Error(c, apperror.Internal("failed to verify tenant status", err))
				return
			}
			if !ts.Exists {
				response.Error(c, apperror.Unauthorized("token tenant is no longer valid"))
				return
			}
			if !ts.Active && !claims.IsPlatformAdmin {
				response.Error(c, &apperror.AppError{
					Status:  403,
					Code:    "tenant_suspended",
					Message: "tenant organization is suspended",
				})
				return
			}
		}

		c.Set(authContextKey, claims)
		c.Next()
	}
}

// RequirePermission enforces RBAC permission checks for the authenticated user and tenant.
// Missing auth context yields 401; missing permission yields 403.
func RequirePermission(checker PermissionChecker, perm string) gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx, ok := GetAuthContext(c)
		if !ok {
			response.Error(c, apperror.Unauthorized("authentication required"))
			return
		}

		allowed, err := checker.HasPermission(c.Request.Context(), authCtx.TenantID, authCtx.UserID, perm)
		if err != nil {
			response.Error(c, apperror.Internal("failed to evaluate permissions", err))
			return
		}
		if !allowed {
			response.Error(c, apperror.Forbidden("insufficient permissions: requires "+perm))
			return
		}

		c.Next()
	}
}

// RequirePlatformAdmin restricts access to platform administrators.
func RequirePlatformAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		authCtx, ok := GetAuthContext(c)
		if !ok {
			response.Error(c, apperror.Unauthorized("authentication required"))
			return
		}
		if !authCtx.IsPlatformAdmin {
			response.Error(c, apperror.Forbidden("platform administrator privileges required"))
			return
		}
		c.Next()
	}
}

// GetAuthContext extracts the authenticated user and tenant identity from Gin context.
func GetAuthContext(c *gin.Context) (AuthContext, bool) {
	val, exists := c.Get(authContextKey)
	if !exists {
		return AuthContext{}, false
	}
	authCtx, ok := val.(AuthContext)
	return authCtx, ok
}
