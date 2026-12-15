package permission

import (
	"github.com/gin-gonic/gin"

	"go-starter/internal/apperror"
	"go-starter/internal/middleware"
	"go-starter/internal/response"
)

// Handler handles HTTP endpoints for the RBAC permission catalog.
type Handler struct {
	svc Service
}

// NewHandler creates a permission HTTP handler.
func NewHandler(svc Service) *Handler {
	return &Handler{svc: svc}
}

// List handles GET /api/v1/permissions.
func (h *Handler) List(c *gin.Context) {
	var query ListPermissionsQuery
	if !response.BindQuery(c, &query) {
		return
	}

	items, meta, err := h.svc.List(c.Request.Context(), query)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OKPaginated(c, items, meta)
}

// Create handles POST /api/v1/permissions.
func (h *Handler) Create(c *gin.Context) {
	authCtx, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var req CreatePermissionRequest
	if !response.BindJSON(c, &req) {
		return
	}

	created, err := h.svc.Create(c.Request.Context(), authCtx.TenantID, authCtx.UserID, req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Created(c, created)
}
