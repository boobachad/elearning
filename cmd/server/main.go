package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/api"
	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/config"
	"github.com/boobachad/elearning/internal/csvimport"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/session"
	"github.com/boobachad/elearning/internal/storage"
	"github.com/boobachad/elearning/migrations"
	"github.com/boobachad/elearning/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("server startup failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	logger := slog.New(audit.NewRedactingHandler(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	})))
	logger.Info("configuration loaded", "config", cfg)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.OpenPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	if err := migrations.Up(ctx, cfg.DatabaseURL); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}

	minioClient, err := storage.NewMinIOClient(cfg)
	if err != nil {
		return fmt.Errorf("initialize s3 client: %w", err)
	}
	storageSvc := storage.NewService(pool, minioClient, cfg.S3Bucket)
	if err := storageSvc.EnsureBucket(ctx); err != nil {
		return fmt.Errorf("ensure s3 bucket: %w", err)
	}
	sessionSvc := session.NewService(pool, storageSvc, cfg.InstitutionLocation)

	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		storageSvc.StartOrphanCleanupWorker(ctx, time.Hour, 24*time.Hour, logger)
	}()

	academicSvc := academic.NewService(pool, cfg.InstitutionLocation)
	csvImportSvc := csvimport.NewService(pool, academicSvc, cfg.InstitutionLocation)
	auditRecorder := audit.NewRecorder(pool)

	router := api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               web.DistFS,
		Logger:              logger,
		InstitutionLocation: cfg.InstitutionLocation,
		S3Endpoint:          cfg.S3Endpoint,
		S3UseSSL:            cfg.S3UseSSL,
		AuthService: auth.NewService(pool, auth.Config{
			GoogleClientID:      cfg.GoogleClientID,
			SessionCookieSecure: cfg.SessionCookieSecure,
			SessionIdleTTL:      cfg.SessionIdleTTL,
			SessionMaxTTL:       cfg.SessionMaxTTL,
		}),
		PersonService:    person.NewService(pool, cfg.InstitutionLocation),
		AcademicService:  academicSvc,
		StorageService:   storageSvc,
		SessionService:   sessionSvc,
		CSVImportService: csvImportSvc,
		AuditRecorder:    auditRecorder,
	})

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("http server listening", "addr", srv.Addr)
		if serveErr := srv.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
			return
		}
		errCh <- nil
	}()

	select {
	case serveErr := <-errCh:
		stop()
		<-workerDone
		return serveErr
	case <-ctx.Done():
		logger.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if shutdownErr := srv.Shutdown(shutdownCtx); shutdownErr != nil {
			<-workerDone
			return fmt.Errorf("graceful shutdown: %w", shutdownErr)
		}
		<-workerDone
		return <-errCh
	}
}
