package middleware

import (
	"log/slog"

	"github.com/gin-gonic/gin"

	"go-starter/internal/apperror"
	"go-starter/internal/response"
)

// ErrorHandler catches errors attached via c.Error(err) when no response has been written yet.
func ErrorHandler(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()

		if len(c.Errors) == 0 || c.Writer.Written() {
			return
		}

		lastErr := c.Errors.Last().Err
		appErr := apperror.FromError(lastErr)
		if appErr.Status >= 500 && appErr.Err != nil {
			log.Error("unhandled request error",
				slog.String("request_id", response.RequestID(c)),
				slog.String("method", c.Request.Method),
				slog.String("path", c.Request.URL.Path),
				slog.Any("error", appErr.Err),
			)
		}

		c.AbortWithStatusJSON(appErr.Status, response.ErrorEnvelope{
			Error:     appErr,
			RequestID: response.RequestID(c),
		})
	}
}
