package middleware_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-starter/internal/auth"
	"go-starter/internal/middleware"
	"go-starter/internal/response"
)

func init() {
	gin.SetMode(gin.TestMode)
}

type stubTokenValidator struct {
	tokens *auth.TokenManager
}

func (s stubTokenValidator) ValidateAccessToken(raw string) (middleware.AuthContext, error) {
	claims, err := s.tokens.ParseAndValidate(raw, auth.TokenTypeAccess)
	if err != nil {
		if errors.Is(err, auth.ErrExpiredToken) {
			return middleware.AuthContext{}, middleware.ErrTokenExpired
		}
		return middleware.AuthContext{}, err
	}
	return middleware.AuthContext{
		UserID:          claims.Subject,
		TenantID:        claims.TenantID,
		Email:           claims.Email,
		IsPlatformAdmin: claims.IsPlatformAdmin,
		TokenID:         claims.JWTID,
	}, nil
}

type stubTenantChecker struct {
	statuses map[uuid.UUID]middleware.TenantStatus
}

func (s stubTenantChecker) CheckTenantStatus(_ context.Context, tenantID uuid.UUID) (middleware.TenantStatus, error) {
	st, ok := s.statuses[tenantID]
	if !ok {
		return middleware.TenantStatus{Exists: false, Active: false}, nil
	}
	return st, nil
}

type stubPermChecker struct {
	allowed map[string]bool
}

func (s stubPermChecker) HasPermission(_ context.Context, tenantID, userID uuid.UUID, perm string) (bool, error) {
	return s.allowed[tenantID.String()+":"+userID.String()+":"+perm], nil
}

func TestAuthenticateAndRequirePermission_401vs403(t *testing.T) {
	tokenMgr := auth.NewTokenManager("test-secret-32-bytes-minimum-len", "go-starter", 15*time.Minute, time.Hour)
	tenantA := uuid.New()
	tenantSuspended := uuid.New()
	userID := uuid.New()

	tenantChecker := stubTenantChecker{
		statuses: map[uuid.UUID]middleware.TenantStatus{
			tenantA:         {Exists: true, Active: true},
			tenantSuspended: {Exists: true, Active: false},
		},
	}
	permChecker := stubPermChecker{
		allowed: map[string]bool{
			tenantA.String() + ":" + userID.String() + ":user:read": true,
		},
	}

	router := gin.New()
	protected := router.Group("/api/v1")
	protected.Use(middleware.Authenticate(stubTokenValidator{tokens: tokenMgr}, tenantChecker))
	protected.GET("/users", middleware.RequirePermission(permChecker, "user:read"), func(c *gin.Context) {
		ac, _ := middleware.GetAuthContext(c)
		response.OK(c, gin.H{"tenant_id": ac.TenantID.String(), "user_id": ac.UserID.String()})
	})
	protected.POST("/users", middleware.RequirePermission(permChecker, "user:create"), func(c *gin.Context) {
		response.Created(c, gin.H{"ok": true})
	})

	t.Run("missing token returns 401", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("malformed bearer header returns 401", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
		req.Header.Set("Authorization", "Basic abc")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("invalid token returns 401", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
		req.Header.Set("Authorization", "Bearer not.a.jwt")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("suspended tenant returns 403", func(t *testing.T) {
		tok, _, err := tokenMgr.GenerateAccessToken(userID, tenantSuspended, "u@example.com", false)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusForbidden, rec.Code)

		var env response.ErrorEnvelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
		assert.Equal(t, "tenant_suspended", env.Error.Code)
	})

	t.Run("valid token lacking permission returns 403", func(t *testing.T) {
		tok, _, err := tokenMgr.GenerateAccessToken(userID, tenantA, "u@example.com", false)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/api/v1/users", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("valid token with permission succeeds and ignores X-Tenant-ID header", func(t *testing.T) {
		tok, _, err := tokenMgr.GenerateAccessToken(userID, tenantA, "u@example.com", false)
		require.NoError(t, err)

		req := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("X-Tenant-ID", uuid.NewString())
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusOK, rec.Code)

		var body struct {
			Data map[string]string `json:"data"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, tenantA.String(), body.Data["tenant_id"])
	})
}
