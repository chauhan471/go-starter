package server

import (
	"log/slog"

	"github.com/gin-gonic/gin"

	"go-starter/internal/apperror"
	"go-starter/internal/config"
	"go-starter/internal/database"
	"go-starter/internal/handler"
	"go-starter/internal/middleware"
	"go-starter/internal/response"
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

	// Health endpoints
	healthHandler := handler.NewHealthHandler(store)
	engine.GET("/health", healthHandler.Health)
	engine.GET("/health/ready", healthHandler.Ready)

	// Versioned API group — register domain routes here
	apiV1 := engine.Group("/api/v1")
	_ = apiV1

	return engine
}
