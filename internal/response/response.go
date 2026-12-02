package response

import (
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"go-starter/internal/apperror"
)

// RequestIDHeader and context key shared with middleware.
const (
	RequestIDContextKey = "request_id"
	RequestIDHeader     = "X-Request-ID"
)

// SuccessEnvelope wraps successful JSON payloads consistently.
type SuccessEnvelope struct {
	Data any `json:"data"`
}

// ErrorEnvelope wraps error JSON payloads consistently.
type ErrorEnvelope struct {
	Error     *apperror.AppError `json:"error"`
	RequestID string             `json:"request_id,omitempty"`
}

// OK writes a 200 JSON response with the provided payload wrapped in {"data": ...}.
func OK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, SuccessEnvelope{Data: data})
}

// Created writes a 201 JSON response with the provided payload wrapped in {"data": ...}.
func Created(c *gin.Context, data any) {
	c.JSON(http.StatusCreated, SuccessEnvelope{Data: data})
}

// NoContent writes a 204 No Content response.
func NoContent(c *gin.Context) {
	c.Status(http.StatusNoContent)
}

// BindJSON parses and validates the JSON request body into dst.
// On failure it writes a 400 error response and returns false.
func BindJSON(c *gin.Context, dst any) bool {
	if err := c.ShouldBindJSON(dst); err != nil {
		Error(c, err)
		return false
	}
	return true
}

// BindQuery parses and validates URL query parameters into dst.
// On failure it writes a 400 error response and returns false.
func BindQuery(c *gin.Context, dst any) bool {
	if err := c.ShouldBindQuery(dst); err != nil {
		Error(c, err)
		return false
	}
	return true
}

// BindURI parses and validates path parameters into dst.
// On failure it writes a 400 error response and returns false.
func BindURI(c *gin.Context, dst any) bool {
	if err := c.ShouldBindUri(dst); err != nil {
		Error(c, err)
		return false
	}
	return true
}

// Error converts err into an AppError, writes the JSON error response, and aborts the Gin chain.
func Error(c *gin.Context, err error) {
	appErr := apperror.FromError(err)
	WriteAppError(c, appErr)
}

// WriteAppError writes an AppError as JSON and aborts further handler execution.
func WriteAppError(c *gin.Context, appErr *apperror.AppError) {
	if appErr == nil {
		return
	}
	reqID := RequestID(c)
	if appErr.Status >= http.StatusInternalServerError && appErr.Err != nil {
		slog.Default().Error("request failed",
			slog.String("request_id", reqID),
			slog.String("method", c.Request.Method),
			slog.String("path", c.Request.URL.Path),
			slog.Int("status", appErr.Status),
			slog.String("code", appErr.Code),
			slog.Any("error", appErr.Err),
		)
	}

	c.AbortWithStatusJSON(appErr.Status, ErrorEnvelope{
		Error:     appErr,
		RequestID: reqID,
	})
}

// RequestID retrieves the request ID stored in the Gin context, if present.
func RequestID(c *gin.Context) string {
	if v, ok := c.Get(RequestIDContextKey); ok {
		if id, ok := v.(string); ok {
			return id
		}
	}
	return ""
}
