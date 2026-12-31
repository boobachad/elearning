package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/api"
	"github.com/boobachad/elearning/internal/attendance"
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
	healthcheckFlag := flag.Bool("healthcheck", false, "Probe local /health/live endpoint and exit 0 when healthy")
	flag.Parse()
	if *healthcheckFlag {
		if err := runHealthcheck(); err != nil {
			fmt.Fprintf(os.Stderr, "healthcheck failed: %v\n", err)
			os.Exit(1)
		}
		return
	}

	bootstrapLogger := slog.New(audit.NewRedactingHandler(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})))
	slog.SetDefault(bootstrapLogger)
	if err := run(); err != nil {
		bootstrapLogger.Error("server startup failed", "error", err)
		os.Exit(1)
	}
}

func runHealthcheck() error {
	port := 8080
	if rawPort := strings.TrimSpace(os.Getenv("PORT")); rawPort != "" {
		if parsed, err := strconv.Atoi(rawPort); err == nil && parsed > 0 && parsed <= 65535 {
			port = parsed
		}
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp", addr)
		},
	}
	defer transport.CloseIdleConnections()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1/health/live", nil)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout:   3 * time.Second,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	return nil
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	logger := slog.New(audit.NewRedactingHandler(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	})))
	slog.SetDefault(logger)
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
	storageSvc := storage.NewService(pool, minioClient, cfg.S3Bucket).WithMaxUploadBytes(cfg.MaxUploadBytes)
	if cfg.S3PublicEndpoint != cfg.S3Endpoint || cfg.S3PublicUseSSL != cfg.S3UseSSL {
		presignClient, presignErr := storage.NewMinIOPresignClient(cfg)
		if presignErr != nil {
			return fmt.Errorf("initialize s3 presign client: %w", presignErr)
		}
		storageSvc.SetPresignClient(presignClient)
	}
	if err := storageSvc.EnsureBucket(ctx); err != nil {
		return fmt.Errorf("ensure s3 bucket: %w", err)
	}
	sessionSvc, err := session.NewService(pool, storageSvc, cfg.InstitutionLocation)
	if err != nil {
		return fmt.Errorf("init session service: %w", err)
	}

	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		storageSvc.StartOrphanCleanupWorker(ctx, time.Hour, 24*time.Hour, logger)
	}()

	academicSvc := academic.NewService(pool, cfg.InstitutionLocation)
	attendanceSvc, err := attendance.NewService(pool, academicSvc)
	if err != nil {
		return fmt.Errorf("init attendance service: %w", err)
	}
	csvImportSvc, err := csvimport.NewService(pool, academicSvc, cfg.InstitutionLocation)
	if err != nil {
		return fmt.Errorf("init csvimport service: %w", err)
	}
	personSvc, err := person.NewService(pool, cfg.InstitutionLocation)
	if err != nil {
		return fmt.Errorf("init person service: %w", err)
	}
	auditRecorder := audit.NewRecorder(pool)

	router := api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               web.DistFS,
		Logger:              logger,
		InstitutionLocation: cfg.InstitutionLocation,
		S3Endpoint:          cfg.S3PublicEndpoint,
		S3UseSSL:            cfg.S3PublicUseSSL,
		TrustedProxies:      cfg.TrustedProxies,
		AuthService: auth.NewService(pool, auth.Config{
			GoogleClientID:      cfg.GoogleClientID,
			SessionCookieSecure: cfg.SessionCookieSecure,
			SessionIdleTTL:      cfg.SessionIdleTTL,
			SessionMaxTTL:       cfg.SessionMaxTTL,
		}),
		PersonService:     personSvc,
		AcademicService:   academicSvc,
		StorageService:    storageSvc,
		SessionService:    sessionSvc,
		AttendanceService: attendanceSvc,
		CSVImportService:  csvImportSvc,
		AuditRecorder:     auditRecorder,
	})

	srv := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           router,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	waitWorker := func() {
		select {
		case <-workerDone:
		case <-time.After(5 * time.Second):
			logger.Warn("background worker did not stop within shutdown timeout")
		}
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
		waitWorker()
		return serveErr
	case <-ctx.Done():
		logger.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if shutdownErr := srv.Shutdown(shutdownCtx); shutdownErr != nil {
			waitWorker()
			return fmt.Errorf("graceful shutdown: %w", shutdownErr)
		}
		waitWorker()
		return <-errCh
	}
}
