package tenant

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"go-starter/internal/apperror"
	"go-starter/internal/middleware"
	"go-starter/internal/response"
)

// Handler handles HTTP endpoints for tenant management.
type Handler struct {
	svc Service
}

// NewHandler creates a tenant HTTP handler.
func NewHandler(svc Service) *Handler {
	return &Handler{svc: svc}
}

type tenantIDURI struct {
	ID string `uri:"id" binding:"required,uuid"`
}

// Create handles POST /api/v1/tenants.
func (h *Handler) Create(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var req CreateTenantRequest
	if !response.BindJSON(c, &req) {
		return
	}

	created, err := h.svc.Create(c.Request.Context(), actor, req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Created(c, created)
}

// List handles GET /api/v1/tenants.
func (h *Handler) List(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var query ListTenantsQuery
	if !response.BindQuery(c, &query) {
		return
	}

	items, meta, err := h.svc.List(c.Request.Context(), actor, query)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OKPaginated(c, items, meta)
}

// GetCurrent handles GET /api/v1/tenants/current.
func (h *Handler) GetCurrent(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	item, err := h.svc.GetCurrent(c.Request.Context(), actor)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, item)
}

// GetByID handles GET /api/v1/tenants/:id.
func (h *Handler) GetByID(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri tenantIDURI
	if !response.BindURI(c, &uri) {
		return
	}
	id := uuid.MustParse(uri.ID)

	item, err := h.svc.GetByID(c.Request.Context(), actor, id)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, item)
}

// Update handles PATCH /api/v1/tenants/:id.
func (h *Handler) Update(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri tenantIDURI
	if !response.BindURI(c, &uri) {
		return
	}
	id := uuid.MustParse(uri.ID)

	var req UpdateTenantRequest
	if !response.BindJSON(c, &req) {
		return
	}

	updated, err := h.svc.Update(c.Request.Context(), actor, id, req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, updated)
}
