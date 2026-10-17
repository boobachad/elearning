package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/boobachad/elearning/internal/config"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/migrations"
	"github.com/joho/godotenv"
)

func main() {
	if err := run(); err != nil {
		slog.Error("bootstrap-admin failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	dotEnvVals := map[string]string{}
	info, statErr := os.Stat(".env")
	if statErr == nil {
		if info.IsDir() {
			return errors.New(".env is a directory, expected a file")
		}
		loaded, readErr := godotenv.Read(".env")
		if readErr != nil {
			return fmt.Errorf("parse .env: %w", readErr)
		}
		dotEnvVals = loaded
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return fmt.Errorf("stat .env: %w", statErr)
	}
	lookupEnv := func(key string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		return dotEnvVals[key]
	}

	nameFlag := flag.String("name", lookupEnv("BOOTSTRAP_ADMIN_NAME"), "Full name for the initial ADMIN person")
	emailFlag := flag.String("email", lookupEnv("BOOTSTRAP_ADMIN_EMAIL"), "Institutional email for the initial ADMIN person")
	passwordFlag := flag.String("password", lookupEnv("BOOTSTRAP_ADMIN_PASSWORD"), "Optional Argon2id password (>= 12 chars) for local sign-in")
	flag.Parse()

	name := strings.TrimSpace(*nameFlag)
	email := strings.TrimSpace(*emailFlag)
	if name == "" || email == "" {
		return errors.New("both --name/BOOTSTRAP_ADMIN_NAME and --email/BOOTSTRAP_ADMIN_EMAIL are required")
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}))

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := db.OpenPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	if err := migrations.Up(ctx, cfg.DatabaseURL); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}

	admin, err := person.BootstrapAdminWithPassword(ctx, pool, name, email, *passwordFlag)
	if err != nil {
		return fmt.Errorf("bootstrap admin: %w", err)
	}

	logger.Info("bootstrapped initial admin", "person_id", admin.ID.String(), "email", admin.Email)
	return nil
}
