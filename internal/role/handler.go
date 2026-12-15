package role

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"go-starter/internal/apperror"
	"go-starter/internal/middleware"
	"go-starter/internal/response"
)

// Handler handles HTTP endpoints for tenant-scoped roles and role permissions.
type Handler struct {
	svc Service
}

// NewHandler creates a role HTTP handler.
func NewHandler(svc Service) *Handler {
	return &Handler{svc: svc}
}

type roleIDURI struct {
	ID string `uri:"id" binding:"required,uuid"`
}

type rolePermURI struct {
	ID           string `uri:"id" binding:"required,uuid"`
	PermissionID string `uri:"permissionId" binding:"required,uuid"`
}

// Create handles POST /api/v1/roles.
func (h *Handler) Create(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var req CreateRoleRequest
	if !response.BindJSON(c, &req) {
		return
	}

	created, err := h.svc.Create(c.Request.Context(), actor.TenantID, actor.UserID, req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.Created(c, created)
}

// List handles GET /api/v1/roles.
func (h *Handler) List(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var query ListRolesQuery
	if !response.BindQuery(c, &query) {
		return
	}

	items, meta, err := h.svc.List(c.Request.Context(), actor.TenantID, query)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OKPaginated(c, items, meta)
}

// GetByID handles GET /api/v1/roles/:id.
func (h *Handler) GetByID(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri roleIDURI
	if !response.BindURI(c, &uri) {
		return
	}

	item, err := h.svc.GetByID(c.Request.Context(), actor.TenantID, uuid.MustParse(uri.ID))
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, item)
}

// Update handles PATCH /api/v1/roles/:id.
func (h *Handler) Update(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri roleIDURI
	if !response.BindURI(c, &uri) {
		return
	}

	var req UpdateRoleRequest
	if !response.BindJSON(c, &req) {
		return
	}

	updated, err := h.svc.Update(c.Request.Context(), actor.TenantID, actor.UserID, uuid.MustParse(uri.ID), req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, updated)
}

// Delete handles DELETE /api/v1/roles/:id.
func (h *Handler) Delete(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri roleIDURI
	if !response.BindURI(c, &uri) {
		return
	}

	if err := h.svc.Delete(c.Request.Context(), actor.TenantID, actor.UserID, uuid.MustParse(uri.ID)); err != nil {
		response.Error(c, err)
		return
	}
	response.NoContent(c)
}

// SetPermissions handles PUT /api/v1/roles/:id/permissions.
func (h *Handler) SetPermissions(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri roleIDURI
	if !response.BindURI(c, &uri) {
		return
	}

	var req RolePermissionsRequest
	if !response.BindJSON(c, &req) {
		return
	}

	updated, err := h.svc.SetPermissions(c.Request.Context(), actor.TenantID, actor.UserID, uuid.MustParse(uri.ID), req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, updated)
}

// GrantPermissions handles POST /api/v1/roles/:id/permissions.
func (h *Handler) GrantPermissions(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri roleIDURI
	if !response.BindURI(c, &uri) {
		return
	}

	var req RolePermissionsRequest
	if !response.BindJSON(c, &req) {
		return
	}

	updated, err := h.svc.GrantPermissions(c.Request.Context(), actor.TenantID, actor.UserID, uuid.MustParse(uri.ID), req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, updated)
}

// RevokePermission handles DELETE /api/v1/roles/:id/permissions/:permissionId.
func (h *Handler) RevokePermission(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri rolePermURI
	if !response.BindURI(c, &uri) {
		return
	}

	err := h.svc.RevokePermission(
		c.Request.Context(),
		actor.TenantID,
		actor.UserID,
		uuid.MustParse(uri.ID),
		uuid.MustParse(uri.PermissionID),
	)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.NoContent(c)
}
