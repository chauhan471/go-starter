package auth

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"go-starter/internal/apperror"
	"go-starter/internal/response"
)

// AuthContextReader abstracts reading authenticated identity without creating an import cycle with middleware.
type AuthContextReader func(c *gin.Context) (userID uuid.UUID, tenantID uuid.UUID, ok bool)

// Handler handles HTTP endpoints for authentication and current-user context.
type Handler struct {
	svc        Service
	readAuthFn AuthContextReader
}

// NewHandler creates an auth HTTP handler.
func NewHandler(svc Service, readAuthFn AuthContextReader) *Handler {
	return &Handler{
		svc:        svc,
		readAuthFn: readAuthFn,
	}
}

// Login handles POST /api/v1/auth/login.
func (h *Handler) Login(c *gin.Context) {
	var req LoginRequest
	if !response.BindJSON(c, &req) {
		return
	}

	res, err := h.svc.Login(c.Request.Context(), req, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, res)
}

// Refresh handles POST /api/v1/auth/refresh.
func (h *Handler) Refresh(c *gin.Context) {
	var req RefreshRequest
	if !response.BindJSON(c, &req) {
		return
	}

	res, err := h.svc.Refresh(c.Request.Context(), req, c.ClientIP(), c.Request.UserAgent())
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, res)
}

// Logout handles POST /api/v1/auth/logout.
func (h *Handler) Logout(c *gin.Context) {
	var req LogoutRequest
	if !response.BindJSON(c, &req) {
		return
	}

	var actorID, tenantID *uuid.UUID
	if h.readAuthFn != nil {
		if uid, tid, ok := h.readAuthFn(c); ok {
			actorID = &uid
			tenantID = &tid
		}
	}

	if err := h.svc.Logout(c.Request.Context(), req, actorID, tenantID); err != nil {
		response.Error(c, err)
		return
	}
	response.NoContent(c)
}

// Me handles GET /api/v1/auth/me.
func (h *Handler) Me(c *gin.Context) {
	userID, tenantID, ok := h.readAuth(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	res, err := h.svc.Me(c.Request.Context(), tenantID, userID)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, res)
}

// ListMyTenants handles GET /api/v1/auth/tenants.
func (h *Handler) ListMyTenants(c *gin.Context) {
	userID, _, ok := h.readAuth(c)
	if !ok {
		response.Error(c, apperror.Unauthorized("authentication required"))
		return
	}

	items, err := h.svc.ListMyTenants(c.Request.Context(), userID)
	if err != nil {
		response.Error(c, err)
		return
	}
	response.OK(c, items)
}

func (h *Handler) readAuth(c *gin.Context) (uuid.UUID, uuid.UUID, bool) {
	if h.readAuthFn == nil {
		return uuid.Nil, uuid.Nil, false
	}
	return h.readAuthFn(c)
}
