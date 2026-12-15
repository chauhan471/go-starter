package server

import (
	"errors"
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"go-starter/docs"
	"go-starter/internal/apperror"
	"go-starter/internal/audit"
	"go-starter/internal/auth"
	"go-starter/internal/config"
	"go-starter/internal/database"
	"go-starter/internal/handler"
	"go-starter/internal/middleware"
	"go-starter/internal/permission"
	"go-starter/internal/response"
	"go-starter/internal/role"
	"go-starter/internal/tenant"
	"go-starter/internal/user"
)

// NewRouter builds and configures the Gin engine with global middleware and routes.
func NewRouter(cfg config.Config, log *slog.Logger, store database.Store) *gin.Engine {
	engine := gin.New()
	engine.HandleMethodNotAllowed = true
	_ = engine.SetTrustedProxies(nil)

	// Global middleware stack
	engine.Use(
		middleware.RequestID(),
		middleware.RequestLogger(log),
		middleware.Recovery(log),
		middleware.CORS(cfg.CORS.Origins()),
		middleware.ErrorHandler(log),
	)

	// Consistent JSON responses for unmatched routes and methods
	engine.NoRoute(func(c *gin.Context) {
		response.Error(c, apperror.NotFound("route not found"))
	})
	engine.NoMethod(func(c *gin.Context) {
		response.WriteAppError(c, &apperror.AppError{
			Status:  405,
			Code:    "method_not_allowed",
			Message: "method not allowed",
		})
	})

	// Health & API documentation endpoints
	healthHandler := handler.NewHealthHandler(store)
	engine.GET("/health", healthHandler.Health)
	engine.GET("/health/ready", healthHandler.Ready)
	engine.GET("/openapi.yaml", docs.ServeOpenAPI)
	engine.GET("/docs", docs.ServeSwaggerUI)

	// Apply safe defaults if Router is instantiated in lightweight tests without config.Load().
	jwtSecret := cfg.Auth.JWTSecret
	if jwtSecret == "" {
		jwtSecret = "test-only-insecure-jwt-secret"
	}
	jwtIssuer := cfg.Auth.JWTIssuer
	if jwtIssuer == "" {
		jwtIssuer = "go-starter"
	}
	accessTTL := cfg.Auth.AccessTokenTTL
	if accessTTL <= 0 {
		accessTTL = 15 * time.Minute
	}
	refreshTTL := cfg.Auth.RefreshTokenTTL
	if refreshTTL <= 0 {
		refreshTTL = 7 * 24 * time.Hour
	}

	// Domain dependencies
	tokenMgr := auth.NewTokenManager(jwtSecret, jwtIssuer, accessTTL, refreshTTL)
	permCache := permission.NewMemoryCache(cfg.Cache.PermissionTTL)

	auditRepo := audit.NewRepository(store)
	auditSvc := audit.NewService(auditRepo)
	auditHandler := audit.NewHandler(auditSvc)

	permRepo := permission.NewRepository(store)
	permSvc := permission.NewService(permRepo, permCache, auditSvc)
	permHandler := permission.NewHandler(permSvc)

	tenantRepo := tenant.NewRepository(store)
	tenantStatusCache := middleware.NewTenantStatusCache(cfg.Cache.TenantStatusTTL, tenantRepo.GetStatusByID)
	tenantSvc := tenant.NewService(tenantRepo, auditSvc, tenantStatusCache, cfg.Auth.BcryptCost)
	tenantHandler := tenant.NewHandler(tenantSvc)

	roleRepo := role.NewRepository(store)
	roleSvc := role.NewService(roleRepo, auditSvc, permSvc)
	roleHandler := role.NewHandler(roleSvc)

	userRepo := user.NewRepository(store)
	userSvc := user.NewService(userRepo, auditSvc, permSvc, cfg.Auth.BcryptCost)
	userHandler := user.NewHandler(userSvc)

	authRepo := auth.NewRepository(store)
	authSvc := auth.NewService(authRepo, tokenMgr, permSvc, auditSvc)
	authHandler := auth.NewHandler(authSvc, func(c *gin.Context) (uuid.UUID, uuid.UUID, bool) {
		ac, ok := middleware.GetAuthContext(c)
		if !ok {
			return uuid.Nil, uuid.Nil, false
		}
		return ac.UserID, ac.TenantID, true
	})

	apiV1 := engine.Group("/api/v1")

	// Public authentication endpoints
	authPublic := apiV1.Group("/auth")
	authPublic.POST("/login", authHandler.Login)
	authPublic.POST("/refresh", authHandler.Refresh)
	authPublic.POST("/logout", authHandler.Logout)

	// Protected endpoints (JWT required; tenant_id extracted strictly from token)
	protected := apiV1.Group("")
	protected.Use(middleware.Authenticate(tokenValidatorAdapter{tokens: tokenMgr}, tenantStatusCache))

	protected.GET("/auth/me", authHandler.Me)
	protected.GET("/auth/tenants", authHandler.ListMyTenants)

	// Tenants
	tenants := protected.Group("/tenants")
	tenants.POST("", middleware.RequirePlatformAdmin(), tenantHandler.Create)
	tenants.GET("", middleware.RequirePermission(permSvc, "tenant:read"), tenantHandler.List)
	tenants.GET("/current", middleware.RequirePermission(permSvc, "tenant:read"), tenantHandler.GetCurrent)
	tenants.GET("/:id", middleware.RequirePermission(permSvc, "tenant:read"), tenantHandler.GetByID)
	tenants.PATCH("/:id", middleware.RequirePermission(permSvc, "tenant:update"), tenantHandler.Update)

	// Users & per-tenant user role assignments
	users := protected.Group("/users")
	users.POST("", middleware.RequirePermission(permSvc, "user:create"), userHandler.Create)
	users.GET("", middleware.RequirePermission(permSvc, "user:read"), userHandler.List)
	users.GET("/:id", middleware.RequirePermission(permSvc, "user:read"), userHandler.GetByID)
	users.PATCH("/:id", middleware.RequirePermission(permSvc, "user:update"), userHandler.Update)
	users.DELETE("/:id", middleware.RequirePermission(permSvc, "user:delete"), userHandler.Delete)
	users.GET("/:id/roles", middleware.RequirePermission(permSvc, "user:read"), userHandler.GetRoles)
	users.PUT("/:id/roles", middleware.RequirePermission(permSvc, "role:assign"), userHandler.SetRoles)
	users.POST("/:id/roles", middleware.RequirePermission(permSvc, "role:assign"), userHandler.AssignRoles)
	users.DELETE("/:id/roles/:roleId", middleware.RequirePermission(permSvc, "role:assign"), userHandler.RevokeRole)

	// Roles & role permission mappings
	roles := protected.Group("/roles")
	roles.POST("", middleware.RequirePermission(permSvc, "role:create"), roleHandler.Create)
	roles.GET("", middleware.RequirePermission(permSvc, "role:read"), roleHandler.List)
	roles.GET("/:id", middleware.RequirePermission(permSvc, "role:read"), roleHandler.GetByID)
	roles.PATCH("/:id", middleware.RequirePermission(permSvc, "role:update"), roleHandler.Update)
	roles.DELETE("/:id", middleware.RequirePermission(permSvc, "role:delete"), roleHandler.Delete)
	roles.PUT("/:id/permissions", middleware.RequirePermission(permSvc, "permission:assign"), roleHandler.SetPermissions)
	roles.POST("/:id/permissions", middleware.RequirePermission(permSvc, "permission:assign"), roleHandler.GrantPermissions)
	roles.DELETE("/:id/permissions/:permissionId", middleware.RequirePermission(permSvc, "permission:assign"), roleHandler.RevokePermission)

	// Permissions
	permissions := protected.Group("/permissions")
	permissions.GET("", middleware.RequirePermission(permSvc, "permission:read"), permHandler.List)
	permissions.POST("", middleware.RequirePermission(permSvc, "permission:create"), permHandler.Create)

	// Audit logs
	protected.GET("/audit-logs", middleware.RequirePermission(permSvc, "audit:read"), auditHandler.List)

	return engine
}

type tokenValidatorAdapter struct {
	tokens *auth.TokenManager
}

func (a tokenValidatorAdapter) ValidateAccessToken(raw string) (middleware.AuthContext, error) {
	claims, err := a.tokens.ParseAndValidate(raw, auth.TokenTypeAccess)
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
