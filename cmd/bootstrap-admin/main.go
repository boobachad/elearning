package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/boobachad/elearning/internal/config"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/migrations"
)

func main() {
	if err := run(); err != nil {
		slog.Error("bootstrap-admin failed", "error", err)
		os.Exit(1)
	}
}

func run() error {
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

	okVal, err := db.New(pool).CheckReady(ctx)
	if err != nil {
		return fmt.Errorf("verify database readiness: %w", err)
	}
	if okVal != 1 {
		return fmt.Errorf("unexpected readiness value: %d", okVal)
	}

	logger.Info("database ready for admin bootstrap")
	return nil
}
