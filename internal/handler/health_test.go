package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-starter/internal/config"
	"go-starter/internal/database"
	"go-starter/internal/db"
	"go-starter/internal/server"
)

func init() {
	gin.SetMode(gin.TestMode)
}

type mockStore struct {
	db.Querier
	healthErr error
}

func (m *mockStore) Ping(context.Context) (int32, error) {
	if m.healthErr != nil {
		return 0, m.healthErr
	}
	return 1, nil
}

func (m *mockStore) HealthCheck(context.Context) error {
	return m.healthErr
}

func (m *mockStore) ExecTx(_ context.Context, fn func(db.Querier) error) error {
	return fn(m)
}

var _ database.Store = (*mockStore)(nil)

func newTestRouter(store database.Store) *gin.Engine {
	discardLog := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := config.Config{
		App:  config.AppConfig{Name: "test", Env: "test", Port: "8080"},
		CORS: config.CORSConfig{AllowedOrigins: "*"},
	}
	return server.NewRouter(cfg, discardLog, server.Dependencies{Store: store})
}

func TestHealthEndpoint(t *testing.T) {
	router := newTestRouter(nil)

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)

	var body map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, map[string]string{"status": "running"}, body)
}

func TestReadyEndpoint(t *testing.T) {
	t.Run("returns 200 when database is healthy", func(t *testing.T) {
		router := newTestRouter(&mockStore{})

		req := httptest.NewRequest(http.MethodGet, "/health/ready", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)

		var body map[string]string
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, map[string]string{"status": "ready"}, body)
	})

	t.Run("returns 503 when database check fails", func(t *testing.T) {
		router := newTestRouter(&mockStore{healthErr: errors.New("connection refused")})

		req := httptest.NewRequest(http.MethodGet, "/health/ready", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	})

	t.Run("returns 503 when store is nil", func(t *testing.T) {
		router := newTestRouter(nil)

		req := httptest.NewRequest(http.MethodGet, "/health/ready", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	})
}
