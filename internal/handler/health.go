package handler

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"go-starter/internal/apperror"
	"go-starter/internal/database"
	"go-starter/internal/progress"
	"go-starter/internal/response"
)

// HealthHandler handles liveness and dependency readiness endpoints.
type HealthHandler struct {
	store         database.Store
	progressStore progress.Store
}

// NewHealthHandler creates a HealthHandler.
func NewHealthHandler(store database.Store, progressStore progress.Store) *HealthHandler {
	return &HealthHandler{
		store:         store,
		progressStore: progressStore,
	}
}

// Health handles GET /health and confirms the HTTP server is running.
func (h *HealthHandler) Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status": "running",
	})
}

// Ready handles GET /health/ready and verifies PostgreSQL (and Redis if configured) connectivity.
func (h *HealthHandler) Ready(c *gin.Context) {
	if h.store == nil {
		response.Error(c, apperror.ServiceUnavailable("database is not configured", nil))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()

	if err := h.store.HealthCheck(ctx); err != nil {
		response.Error(c, apperror.ServiceUnavailable("database is unavailable", err))
		return
	}

	if h.progressStore != nil {
		if err := h.progressStore.Ping(ctx); err != nil {
			response.Error(c, apperror.ServiceUnavailable("redis is unavailable", err))
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"status": "ready",
	})
}
