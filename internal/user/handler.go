package user

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"go-starter/internal/apperror"
	"go-starter/internal/middleware"
	"go-starter/internal/response"
)

// Handler handles HTTP endpoints for tenant-scoped user management and role assignment.
type Handler struct {
	svc Service
}

// NewHandler creates a user HTTP handler.
func NewHandler(svc Service) *Handler {
	return &Handler{svc: svc}
}

type userIDURI struct {
	ID string `uri:"id" binding:"required,uuid"`
}

type userRoleURI struct {
	ID     string `uri:"id" binding:"required,uuid"`
	RoleID string `uri:"roleId" binding:"required,uuid"`
}

// Create handles POST /api/v1/users.
func (h *Handler) Create(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var req CreateUserRequest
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

// List handles GET /api/v1/users.
func (h *Handler) List(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var query ListUsersQuery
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

// GetByID handles GET /api/v1/users/:id.
func (h *Handler) GetByID(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri userIDURI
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

// Update handles PATCH /api/v1/users/:id.
func (h *Handler) Update(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri userIDURI
	if !response.BindURI(c, &uri) {
		return
	}

	var req UpdateUserRequest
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

// Delete handles DELETE /api/v1/users/:id.
func (h *Handler) Delete(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri userIDURI
	if !response.BindURI(c, &uri) {
		return
	}

	if err := h.svc.Delete(c.Request.Context(), actor.TenantID, actor.UserID, uuid.MustParse(uri.ID)); err != nil {
		response.Error(c, err)
		return
	}
	response.NoContent(c)
}

// GetRoles handles GET /api/v1/users/:id/roles.
func (h *Handler) GetRoles(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri userIDURI
	if !response.BindURI(c, &uri) {
		return
	}

	roles, err := h.svc.GetRoles(c.Request.Context(), actor.TenantID, uuid.MustParse(uri.ID))
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, roles)
}

// SetRoles handles PUT /api/v1/users/:id/roles.
func (h *Handler) SetRoles(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri userIDURI
	if !response.BindURI(c, &uri) {
		return
	}

	var req SetUserRolesRequest
	if !response.BindJSON(c, &req) {
		return
	}

	roles, err := h.svc.SetRoles(c.Request.Context(), actor.TenantID, actor.UserID, uuid.MustParse(uri.ID), req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, roles)
}

// AssignRoles handles POST /api/v1/users/:id/roles.
func (h *Handler) AssignRoles(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri userIDURI
	if !response.BindURI(c, &uri) {
		return
	}

	var req AssignUserRolesRequest
	if !response.BindJSON(c, &req) {
		return
	}

	roles, err := h.svc.AssignRoles(c.Request.Context(), actor.TenantID, actor.UserID, uuid.MustParse(uri.ID), req)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, roles)
}

// RevokeRole handles DELETE /api/v1/users/:id/roles/:roleId.
func (h *Handler) RevokeRole(c *gin.Context) {
	actor, ok := middleware.GetAuthContext(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	var uri userRoleURI
	if !response.BindURI(c, &uri) {
		return
	}

	err := h.svc.RevokeRole(
		c.Request.Context(),
		actor.TenantID,
		actor.UserID,
		uuid.MustParse(uri.ID),
		uuid.MustParse(uri.RoleID),
	)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.NoContent(c)
}
