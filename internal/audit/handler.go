package audit

import (
	"github.com/gin-gonic/gin"

	"go-starter/internal/apperror"
	"go-starter/internal/middleware"
	"go-starter/internal/response"
)

// Handler handles HTTP endpoints for querying tenant audit logs.
type Handler struct {
	svc Service
}

// NewHandler creates an audit HTTP handler.
func NewHandler(svc Service) *Handler {
	return &Handler{svc: svc}
}

// List handles GET /api/v1/audit-logs.
func (h *Handler) List(c *gin.Context) {
	authCtx, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var query ListQuery
	if !response.BindQuery(c, &query) {
		return
	}

	items, meta, err := h.svc.List(c.Request.Context(), authCtx.TenantID, query)
	if err != nil {
		response.Error(c, err)
		return
	}

	response.OKPaginated(c, items, meta)
}
