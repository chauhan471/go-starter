package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"github.com/gin-gonic/gin"

	"go-starter/internal/config"
	"go-starter/internal/database"
	"go-starter/internal/handler"
	"go-starter/internal/logger"
	"go-starter/internal/mailer"
	"go-starter/internal/progress"
	"go-starter/internal/server"
	"go-starter/internal/service"
	"go-starter/internal/ws"
)

func main() {
	if err := run(); err != nil {
		slog.Error("application exited with error", slog.Any("error", err))
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := logger.New(cfg.Log)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := database.NewPool(ctx, cfg.Database)
	if err != nil {
		return err
	}
	defer pool.Close()

	log.Info("connected to PostgreSQL",
		slog.String("host", cfg.Database.Host),
		slog.String("port", cfg.Database.Port),
		slog.String("database", cfg.Database.Name),
	)

	redisClient, err := progress.NewRedisClient(ctx, cfg.Redis)
	if err != nil {
		return err
	}
	defer func() { _ = redisClient.Close() }()

	log.Info("connected to Redis", slog.String("addr", cfg.Redis.Addr()))

	if cfg.App.IsProduction() {
		gin.SetMode(gin.ReleaseMode)
	}

	store := database.NewStore(pool)
	progressStore := progress.NewRedisStore(redisClient, cfg.Email.ProgressTTL)
	hub := ws.NewHub(log)
	sender := mailer.NewSimulatedSender(cfg.Email.SendDelay, log)
	bulkSvc := service.NewBulkEmailService(ctx, store, progressStore, sender, hub, log, cfg.Email)
	bulkHandler := handler.NewBulkEmailHandler(bulkSvc, hub)

	router := server.NewRouter(cfg, log, server.Dependencies{
		Store:         store,
		ProgressStore: progressStore,
		BulkEmail:     bulkHandler,
	})

	srv := &http.Server{
		Addr:         cfg.App.Addr(),
		Handler:      router,
		ReadTimeout:  cfg.HTTP.ReadTimeout,
		WriteTimeout: cfg.HTTP.WriteTimeout,
		IdleTimeout:  cfg.HTTP.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Info("HTTP server listening",
			slog.String("app", cfg.App.Name),
			slog.String("env", cfg.App.Env),
			slog.String("addr", srv.Addr),
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		log.Info("shutting down HTTP server gracefully")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}

	bulkSvc.Wait()
	log.Info("server shutdown complete")
	return nil
}
