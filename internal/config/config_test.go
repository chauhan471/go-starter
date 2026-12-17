package config_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"go-starter/internal/config"
)

func TestLoad_Defaults(t *testing.T) {
	// Make exports .env values, including the bootstrap database user.
	// Viper treats empty environment values as unset.
	for _, key := range []string{
		"APP_NAME", "APP_ENV", "APP_PORT", "HTTP_READ_TIMEOUT",
		"DATABASE_URL", "DB_HOST", "DB_PORT", "DB_USER", "DB_NAME",
	} {
		t.Setenv(key, "")
	}

	cfg, err := config.Load(filepath.Join(t.TempDir(), "nonexistent.env"))
	require.NoError(t, err)

	assert.Equal(t, "go-starter", cfg.App.Name)
	assert.Equal(t, "development", cfg.App.Env)
	assert.Equal(t, "8080", cfg.App.Port)
	assert.Equal(t, ":8080", cfg.App.Addr())
	assert.Equal(t, "localhost", cfg.Database.Host)
	assert.Equal(t, "5432", cfg.Database.Port)
	assert.Equal(t, "go_starter_app", cfg.Database.User)
	assert.Equal(t, "go_starter", cfg.Database.Name)
	assert.Equal(t, 10*time.Second, cfg.HTTP.ReadTimeout)
}

func TestLoad_FromEnvVars(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("APP_PORT", "9090")
	t.Setenv("APP_ENV", "production")
	t.Setenv("JWT_SECRET", "prod-secret-key-with-more-than-32-chars")
	t.Setenv("DB_HOST", "db.internal")
	t.Setenv("DB_PORT", "5433")
	t.Setenv("DB_USER", "appuser")
	t.Setenv("DB_PASSWORD", "s3cr3t")
	t.Setenv("DB_NAME", "prod_db")
	t.Setenv("DB_SSLMODE", "require")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://app.example.com, https://admin.example.com")

	cfg, err := config.Load(filepath.Join(t.TempDir(), "nonexistent.env"))
	require.NoError(t, err)

	assert.True(t, cfg.App.IsProduction())
	assert.Equal(t, "9090", cfg.App.Port)
	assert.Equal(t, "postgres://appuser:s3cr3t@db.internal:5433/prod_db?sslmode=require", cfg.Database.DSN())
	assert.Equal(t, []string{"https://app.example.com", "https://admin.example.com"}, cfg.CORS.Origins())
}

func TestLoad_FromDotEnvFile(t *testing.T) {
	for _, k := range []string{"APP_NAME", "APP_PORT", "DB_NAME"} {
		orig, had := os.LookupEnv(k)
		_ = os.Unsetenv(k)
		t.Cleanup(func() {
			if had {
				_ = os.Setenv(k, orig)
			} else {
				_ = os.Unsetenv(k)
			}
		})
	}

	envPath := filepath.Join(t.TempDir(), ".env")
	err := os.WriteFile(envPath, []byte("APP_NAME=custom-api\nAPP_PORT=7070\nDB_NAME=custom_db\n"), 0o600)
	require.NoError(t, err)

	cfg, err := config.Load(envPath)
	require.NoError(t, err)

	assert.Equal(t, "custom-api", cfg.App.Name)
	assert.Equal(t, "7070", cfg.App.Port)
	assert.Equal(t, "custom_db", cfg.Database.Name)
}

func TestLoad_ValidationErrors(t *testing.T) {
	t.Setenv("APP_PORT", "not-a-port")

	_, err := config.Load(filepath.Join(t.TempDir(), "nonexistent.env"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "APP_PORT")
}

func TestLoad_AuthAndCacheValidation(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("JWT_SECRET", "too-short")

	_, err := config.Load(filepath.Join(t.TempDir(), "nonexistent.env"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "JWT_SECRET")
}
