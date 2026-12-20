package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/boobachad/elearning/internal/config"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/migrations"
)

func main() {
	if err := run(); err != nil {
		slog.Error("bootstrap-admin failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	dotEnvVals, err := config.ReadOptionalDotEnv(".env")
	if err != nil {
		return err
	}
	lookupEnv := func(key string) string {
		return config.LookupEnv(dotEnvVals, key)
	}

	nameFlag := flag.String("name", lookupEnv("BOOTSTRAP_ADMIN_NAME"), "Full name for the initial ADMIN person")
	emailFlag := flag.String("email", lookupEnv("BOOTSTRAP_ADMIN_EMAIL"), "Institutional email for the initial ADMIN person")
	passwordStdinFlag := flag.Bool("password-stdin", false, "Read optional Argon2id password (>= 12 chars) from stdin")
	ifEmptyFlag := flag.Bool("if-empty", false, "Exit cleanly without error if the database already contains records")
	flag.Parse()

	name := strings.TrimSpace(*nameFlag)
	email := strings.TrimSpace(*emailFlag)
	if name == "" || email == "" {
		return errors.New("both --name/BOOTSTRAP_ADMIN_NAME and --email/BOOTSTRAP_ADMIN_EMAIL are required")
	}

	password := lookupEnv("BOOTSTRAP_ADMIN_PASSWORD")
	if *passwordStdinFlag {
		raw, readErr := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if readErr != nil {
			return fmt.Errorf("read password from stdin: %w", readErr)
		}
		password = strings.TrimSpace(string(raw))
	}

	databaseURL := lookupEnv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	port := 8080
	if rawPort := lookupEnv("PORT"); rawPort != "" {
		if parsed, parseErr := strconv.Atoi(rawPort); parseErr == nil && parsed > 0 && parsed <= 65535 {
			port = parsed
		}
	}
	logLevel := slog.LevelInfo
	if rawLevel := lookupEnv("LOG_LEVEL"); rawLevel != "" {
		_ = logLevel.UnmarshalText([]byte(strings.ToUpper(rawLevel)))
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: logLevel,
	}))

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	ctx, cancel := context.WithTimeout(sigCtx, 30*time.Second)
	defer cancel()

	pool, err := db.OpenPool(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	if err := migrations.Up(ctx, databaseURL); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}

	isEmpty, err := ensureCleanSlate(ctx, pool, *ifEmptyFlag)
	if err != nil {
		return err
	}
	if !isEmpty {
		logger.Info("database already populated; skipping bootstrap due to --if-empty")
		return nil
	}

	admin, err := person.BootstrapAdminWithPassword(ctx, pool, name, email, password)
	if err != nil {
		return fmt.Errorf("bootstrap admin: %w", err)
	}

	logger.Info("bootstrapped initial admin", "person_id", admin.ID.String(), "email", admin.Email)
	printBootstrapSummary(admin, password != "", port)
	return nil
}

func ensureCleanSlate(ctx context.Context, pool *pgxpool.Pool, skipIfPopulated bool) (bool, error) {
	existingCount, err := db.New(pool).CountCleanSlateRecords(ctx)
	if err != nil {
		return false, fmt.Errorf("check clean slate database: %w", err)
	}
	if existingCount > 0 {
		if skipIfPopulated {
			return false, nil
		}
		return false, fmt.Errorf(
			"database is not a clean slate (%d existing record(s) detected); a fresh clean slate is needed ('just dev-deps-reset' or 'docker compose down -v && docker compose up -d --wait')",
			existingCount,
		)
	}
	return true, nil
}

func printBootstrapSummary(admin person.PersonSummary, passwordConfigured bool, port int) {
	signInMode := "configured (redacted)"
	if !passwordConfigured {
		signInMode = "not set (Google SSO only; set BOOTSTRAP_ADMIN_PASSWORD or pass --password-stdin for password sign-in)"
	}
	fmt.Printf("\nClean-slate admin bootstrap complete:\n")
	fmt.Printf("  Name:     %s\n", admin.Name)
	fmt.Printf("  Email:    %s\n", admin.Email)
	fmt.Printf("  Role:     ADMIN\n")
	fmt.Printf("  Password: %s\n", signInMode)
	fmt.Printf("  Sign in:  Use \"Sign in with password\" at http://127.0.0.1:%d/login\n", port)
}
