package server

import (
	"log/slog"

	"github.com/gin-gonic/gin"

	"go-starter/internal/apperror"
	"go-starter/internal/config"
	"go-starter/internal/database"
	"go-starter/internal/handler"
	"go-starter/internal/middleware"
	"go-starter/internal/progress"
	"go-starter/internal/response"
)

// Dependencies groups optional/required handlers and stores wired into the HTTP router.
type Dependencies struct {
	Store         database.Store
	ProgressStore progress.Store
	BulkEmail     *handler.BulkEmailHandler
}

// NewRouter builds and configures the Gin engine with global middleware and routes.
func NewRouter(cfg config.Config, log *slog.Logger, deps Dependencies) *gin.Engine {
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
	healthHandler := handler.NewHealthHandler(deps.Store, deps.ProgressStore)
	engine.GET("/health", healthHandler.Health)
	engine.GET("/health/ready", healthHandler.Ready)

	// Bulk email APIs & WebSocket progress endpoints
	if deps.BulkEmail != nil {
		engine.POST("/send-bulk-emails", deps.BulkEmail.SendBulkEmails)
		engine.GET("/jobs/:job_id", deps.BulkEmail.GetJob)
		engine.GET("/ws/jobs/:job_id", deps.BulkEmail.StreamJobProgress)
		engine.GET("/ws/dashboard", deps.BulkEmail.StreamDashboard)
	}

	// Versioned API group — register additional domain routes here
	apiV1 := engine.Group("/api/v1")
	_ = apiV1

	return engine
}
