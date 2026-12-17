package config

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/spf13/viper"
)

// Config holds the application configuration loaded from environment variables.
type Config struct {
	App      AppConfig
	Log      LogConfig
	HTTP     HTTPConfig
	CORS     CORSConfig
	Database DatabaseConfig
	Auth     AuthConfig
	Cache    CacheConfig
}

// AuthConfig configures JWT signing, token lifetimes, and password hashing.
type AuthConfig struct {
	JWTSecret       string        `mapstructure:"JWT_SECRET"`
	JWTIssuer       string        `mapstructure:"JWT_ISSUER"`
	AccessTokenTTL  time.Duration `mapstructure:"JWT_ACCESS_TTL"`
	RefreshTokenTTL time.Duration `mapstructure:"JWT_REFRESH_TTL"`
	BcryptCost      int           `mapstructure:"BCRYPT_COST"`
}

// CacheConfig configures in-memory TTL caches for permissions and tenant status.
type CacheConfig struct {
	PermissionTTL   time.Duration `mapstructure:"PERMISSION_CACHE_TTL"`
	TenantStatusTTL time.Duration `mapstructure:"TENANT_STATUS_CACHE_TTL"`
}

// AppConfig defines core service metadata and listening port.
type AppConfig struct {
	Name string `mapstructure:"APP_NAME"`
	Env  string `mapstructure:"APP_ENV"`
	Port string `mapstructure:"APP_PORT"`
}

// LogConfig controls structured logging verbosity and output format.
type LogConfig struct {
	Level  string `mapstructure:"LOG_LEVEL"`
	Format string `mapstructure:"LOG_FORMAT"`
}

// HTTPConfig controls HTTP server timeouts.
type HTTPConfig struct {
	ReadTimeout     time.Duration `mapstructure:"HTTP_READ_TIMEOUT"`
	WriteTimeout    time.Duration `mapstructure:"HTTP_WRITE_TIMEOUT"`
	IdleTimeout     time.Duration `mapstructure:"HTTP_IDLE_TIMEOUT"`
	ShutdownTimeout time.Duration `mapstructure:"HTTP_SHUTDOWN_TIMEOUT"`
}

// CORSConfig configures allowed origins for cross-origin requests.
type CORSConfig struct {
	AllowedOrigins string `mapstructure:"CORS_ALLOWED_ORIGINS"`
}

// Origins returns the trimmed list of configured CORS origins.
func (c CORSConfig) Origins() []string {
	parts := strings.Split(c.AllowedOrigins, ",")
	origins := make([]string, 0, len(parts))
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			origins = append(origins, trimmed)
		}
	}
	return origins
}

// DatabaseConfig defines PostgreSQL connection and pool settings.
type DatabaseConfig struct {
	URL             string        `mapstructure:"DATABASE_URL"`
	Host            string        `mapstructure:"DB_HOST"`
	Port            string        `mapstructure:"DB_PORT"`
	User            string        `mapstructure:"DB_USER"`
	Password        string        `mapstructure:"DB_PASSWORD"`
	Name            string        `mapstructure:"DB_NAME"`
	SSLMode         string        `mapstructure:"DB_SSLMODE"`
	MaxConns        int32         `mapstructure:"DB_MAX_CONNS"`
	MinConns        int32         `mapstructure:"DB_MIN_CONNS"`
	MaxConnLifetime time.Duration `mapstructure:"DB_MAX_CONN_LIFETIME"`
	MaxConnIdleTime time.Duration `mapstructure:"DB_MAX_CONN_IDLE_TIME"`
}

// DSN builds a PostgreSQL connection URI from the database configuration.
func (d DatabaseConfig) DSN() string {
	if strings.TrimSpace(d.URL) != "" {
		return d.URL
	}

	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(d.User, d.Password),
		Host:   net.JoinHostPort(d.Host, d.Port),
		Path:   d.Name,
	}

	q := u.Query()
	if d.SSLMode != "" {
		q.Set("sslmode", d.SSLMode)
	}
	u.RawQuery = q.Encode()

	return u.String()
}

// IsProduction reports whether the service is running in production mode.
func (a AppConfig) IsProduction() bool {
	return strings.EqualFold(a.Env, "production") || strings.EqualFold(a.Env, "prod")
}

// Addr returns the HTTP listen address in ":<port>" form.
func (a AppConfig) Addr() string {
	return ":" + a.Port
}

// Load loads environment variables (optionally from .env files via godotenv)
// and parses them into Config using Viper without reading config files.
func Load(envFiles ...string) (Config, error) {
	if err := loadDotEnv(envFiles...); err != nil {
		return Config{}, err
	}

	v := viper.New()
	setDefaults(v)
	v.AutomaticEnv()

	var cfg Config
	if err := unmarshalSection(v, &cfg.App); err != nil {
		return Config{}, fmt.Errorf("load app config: %w", err)
	}
	if err := unmarshalSection(v, &cfg.Log); err != nil {
		return Config{}, fmt.Errorf("load log config: %w", err)
	}
	if err := unmarshalSection(v, &cfg.HTTP); err != nil {
		return Config{}, fmt.Errorf("load http config: %w", err)
	}
	if err := unmarshalSection(v, &cfg.CORS); err != nil {
		return Config{}, fmt.Errorf("load cors config: %w", err)
	}
	if err := unmarshalSection(v, &cfg.Database); err != nil {
		return Config{}, fmt.Errorf("load database config: %w", err)
	}
	if err := unmarshalSection(v, &cfg.Auth); err != nil {
		return Config{}, fmt.Errorf("load auth config: %w", err)
	}
	if err := unmarshalSection(v, &cfg.Cache); err != nil {
		return Config{}, fmt.Errorf("load cache config: %w", err)
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func loadDotEnv(envFiles ...string) error {
	if len(envFiles) == 0 {
		err := godotenv.Load()
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("load .env file: %w", err)
		}
		return nil
	}

	for _, file := range envFiles {
		if err := godotenv.Load(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("load env file %q: %w", file, err)
		}
	}
	return nil
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("APP_NAME", "go-starter")
	v.SetDefault("APP_ENV", "development")
	v.SetDefault("APP_PORT", "8080")

	v.SetDefault("LOG_LEVEL", "info")
	v.SetDefault("LOG_FORMAT", "text")

	v.SetDefault("HTTP_READ_TIMEOUT", 10*time.Second)
	v.SetDefault("HTTP_WRITE_TIMEOUT", 10*time.Second)
	v.SetDefault("HTTP_IDLE_TIMEOUT", 60*time.Second)
	v.SetDefault("HTTP_SHUTDOWN_TIMEOUT", 10*time.Second)

	v.SetDefault("CORS_ALLOWED_ORIGINS", "*")

	v.SetDefault("DATABASE_URL", "")
	v.SetDefault("DB_HOST", "localhost")
	v.SetDefault("DB_PORT", "5432")
	v.SetDefault("DB_USER", "go_starter_app")
	v.SetDefault("DB_PASSWORD", "")
	v.SetDefault("DB_NAME", "go_starter")
	v.SetDefault("DB_SSLMODE", "disable")
	v.SetDefault("DB_MAX_CONNS", int32(10))
	v.SetDefault("DB_MIN_CONNS", int32(2))
	v.SetDefault("DB_MAX_CONN_LIFETIME", 30*time.Minute)
	v.SetDefault("DB_MAX_CONN_IDLE_TIME", 5*time.Minute)

	v.SetDefault("JWT_SECRET", "dev-insecure-jwt-secret-change-in-production-32bytes")
	v.SetDefault("JWT_ISSUER", "go-starter")
	v.SetDefault("JWT_ACCESS_TTL", 15*time.Minute)
	v.SetDefault("JWT_REFRESH_TTL", 7*24*time.Hour)
	v.SetDefault("BCRYPT_COST", 10)

	v.SetDefault("PERMISSION_CACHE_TTL", 60*time.Second)
	v.SetDefault("TENANT_STATUS_CACHE_TTL", 30*time.Second)
}

func unmarshalSection(v *viper.Viper, target any) error {
	return v.Unmarshal(target)
}

// Validate checks required configuration values and bounds.
func (c Config) Validate() error {
	if err := validatePort("APP_PORT", c.App.Port); err != nil {
		return err
	}

	if strings.TrimSpace(c.Database.URL) == "" {
		if strings.TrimSpace(c.Database.Host) == "" {
			return errors.New("DB_HOST must not be empty")
		}
		if err := validatePort("DB_PORT", c.Database.Port); err != nil {
			return err
		}
		if strings.TrimSpace(c.Database.User) == "" {
			return errors.New("DB_USER must not be empty")
		}
		if strings.TrimSpace(c.Database.Name) == "" {
			return errors.New("DB_NAME must not be empty")
		}
	}

	if c.Database.MaxConns < 1 {
		return errors.New("DB_MAX_CONNS must be at least 1")
	}
	if c.Database.MinConns < 0 || c.Database.MinConns > c.Database.MaxConns {
		return errors.New("DB_MIN_CONNS must be between 0 and DB_MAX_CONNS")
	}

	if strings.TrimSpace(c.Auth.JWTSecret) == "" {
		return errors.New("JWT_SECRET must not be empty")
	}
	if c.App.IsProduction() && len(c.Auth.JWTSecret) < 32 {
		return errors.New("JWT_SECRET must be at least 32 characters in production")
	}
	if c.Auth.AccessTokenTTL <= 0 {
		return errors.New("JWT_ACCESS_TTL must be positive")
	}
	if c.Auth.RefreshTokenTTL <= 0 {
		return errors.New("JWT_REFRESH_TTL must be positive")
	}
	if c.Auth.BcryptCost < 4 || c.Auth.BcryptCost > 31 {
		return errors.New("BCRYPT_COST must be between 4 and 31")
	}
	if c.Cache.PermissionTTL < 0 {
		return errors.New("PERMISSION_CACHE_TTL must be non-negative")
	}
	if c.Cache.TenantStatusTTL < 0 {
		return errors.New("TENANT_STATUS_CACHE_TTL must be non-negative")
	}

	return nil
}

func validatePort(name, value string) error {
	p, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || p < 1 || p > 65535 {
		return fmt.Errorf("%s must be a valid TCP port (1-65535), got %q", name, value)
	}
	return nil
}
