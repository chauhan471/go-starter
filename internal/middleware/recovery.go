package middleware

import (
	"fmt"
	"log/slog"
	"runtime/debug"

	"github.com/gin-gonic/gin"

	"go-starter/internal/apperror"
	"go-starter/internal/response"
)

// Recovery recovers from panics in HTTP handlers, logs the stack trace,
// and returns a structured 500 JSON error response.
func Recovery(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Error("panic recovered",
					slog.String("request_id", response.RequestID(c)),
					slog.String("method", c.Request.Method),
					slog.String("path", c.Request.URL.Path),
					slog.String("panic", fmt.Sprintf("%v", rec)),
					slog.String("stack", string(debug.Stack())),
				)

				appErr := apperror.Internal("internal server error", nil)
				c.AbortWithStatusJSON(appErr.Status, response.ErrorEnvelope{
					Error:     appErr,
					RequestID: response.RequestID(c),
				})
			}
		}()

		c.Next()
	}
}
