package middleware

import (
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"go-starter/internal/response"
)

// RequestID ensures every request has a unique X-Request-ID header and context value.
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := strings.TrimSpace(c.GetHeader(response.RequestIDHeader))
		if id == "" {
			id = uuid.NewString()
		}

		c.Set(response.RequestIDContextKey, id)
		c.Writer.Header().Set(response.RequestIDHeader, id)
		c.Next()
	}
}
