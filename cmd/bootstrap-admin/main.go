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
)

func main() {
	if err := run(); err != nil {
		slog.Error("bootstrap-admin failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
	nameFlag := flag.String("name", os.Getenv("BOOTSTRAP_ADMIN_NAME"), "Full name for the initial ADMIN person")
	emailFlag := flag.String("email", os.Getenv("BOOTSTRAP_ADMIN_EMAIL"), "Institutional email for the initial ADMIN person")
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

	admin, err := person.BootstrapAdmin(ctx, pool, name, email)
	if err != nil {
		return fmt.Errorf("bootstrap admin: %w", err)
	}

	logger.Info("bootstrapped initial admin", "person_id", admin.ID.String(), "email", admin.Email)
	return nil
}
