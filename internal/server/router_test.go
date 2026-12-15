package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-starter/internal/apperror"
	"go-starter/internal/config"
	"go-starter/internal/response"
	"go-starter/internal/server"
)

func init() {
	gin.SetMode(gin.TestMode)
}

func testEngine() *gin.Engine {
	discardLog := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{
		App:  config.AppConfig{Name: "test", Env: "test", Port: "8080"},
		CORS: config.CORSConfig{AllowedOrigins: "*"},
	}
	return server.NewRouter(cfg, discardLog, nil)
}

func TestRouter_RequestIDAndErrors(t *testing.T) {
	engine := testEngine()

	engine.GET("/api/v1/test-panic", func(c *gin.Context) {
		panic("unexpected boom")
	})

	engine.GET("/api/v1/test-error", func(c *gin.Context) {
		_ = c.Error(apperror.Conflict("duplicate record"))
	})

	engine.POST("/api/v1/test-validate", func(c *gin.Context) {
		var req struct {
			Email string `json:"email" binding:"required,email"`
		}
		if !response.BindJSON(c, &req) {
			return
		}
		response.Created(c, req)
	})

	t.Run("generates X-Request-ID and returns 404 JSON on unknown route", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/does-not-exist", nil)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusNotFound, rec.Code)
		assert.NotEmpty(t, rec.Header().Get("X-Request-ID"))

		var env response.ErrorEnvelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
		require.NotNil(t, env.Error)
		assert.Equal(t, "not_found", env.Error.Code)
		assert.Equal(t, rec.Header().Get("X-Request-ID"), env.RequestID)
	})

	t.Run("returns 405 JSON on unsupported method", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/health", nil)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
		var env response.ErrorEnvelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
		require.NotNil(t, env.Error)
		assert.Equal(t, "method_not_allowed", env.Error.Code)
	})

	t.Run("recovers from panic with 500 JSON error", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/test-panic", nil)
		req.Header.Set("X-Request-ID", "req-123")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.Equal(t, "req-123", rec.Header().Get("X-Request-ID"))

		var env response.ErrorEnvelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
		require.NotNil(t, env.Error)
		assert.Equal(t, "internal_error", env.Error.Code)
		assert.Equal(t, "req-123", env.RequestID)
	})

	t.Run("ErrorHandler formats attached c.Error", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/test-error", nil)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusConflict, rec.Code)
		var env response.ErrorEnvelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
		require.NotNil(t, env.Error)
		assert.Equal(t, "conflict", env.Error.Code)
		assert.Equal(t, "duplicate record", env.Error.Message)
	})

	t.Run("BindJSON returns structured validation error", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/test-validate", bytes.NewBufferString(`{"email":"invalid"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
		var env response.ErrorEnvelope
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &env))
		require.NotNil(t, env.Error)
		assert.Equal(t, "validation_error", env.Error.Code)
		assert.NotNil(t, env.Error.Details)
	})

	t.Run("CORS preflight returns 204 with headers", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodOptions, "/health", nil)
		req.Header.Set("Origin", "http://localhost:3000")
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusNoContent, rec.Code)
		assert.Equal(t, "*", rec.Header().Get("Access-Control-Allow-Origin"))
	})

	t.Run("serves OpenAPI YAML and Swagger UI", func(t *testing.T) {
		reqSpec := httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil)
		recSpec := httptest.NewRecorder()
		engine.ServeHTTP(recSpec, reqSpec)
		assert.Equal(t, http.StatusOK, recSpec.Code)
		assert.Contains(t, recSpec.Body.String(), "openapi: 3.0.3")

		reqUI := httptest.NewRequest(http.MethodGet, "/docs", nil)
		recUI := httptest.NewRecorder()
		engine.ServeHTTP(recUI, reqUI)
		assert.Equal(t, http.StatusOK, recUI.Code)
		assert.Contains(t, recUI.Body.String(), "SwaggerUIBundle")
	})

	t.Run("protected route rejects unauthenticated request with 401", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/users", nil)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})
}
