package migrations

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"

	"github.com/golang-migrate/migrate/v4"
	pgxmigrate "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const (
	defaultLockTimeout      = 30 * time.Second
	defaultStatementTimeout = 30 * time.Second
)

//go:embed *.sql
var FS embed.FS

// Up applies all pending embedded SQL migrations to the target PostgreSQL database.
func Up(ctx context.Context, databaseURL string) error {
	return run(ctx, databaseURL, func(m *migrate.Migrate) error {
		return m.Up()
	})
}

// Down rolls back all applied embedded SQL migrations on the target PostgreSQL database.
func Down(ctx context.Context, databaseURL string) error {
	return run(ctx, databaseURL, func(m *migrate.Migrate) error {
		return m.Down()
	})
}

// Hash returns a deterministic SHA-256 digest of all embedded SQL migration files.
func Hash() (string, error) {
	entries, err := fs.ReadDir(FS, ".")
	if err != nil {
		return "", fmt.Errorf("read embedded migrations: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)

	h := sha256.New()
	for _, name := range names {
		data, err := fs.ReadFile(FS, name)
		if err != nil {
			return "", fmt.Errorf("read migration %s: %w", name, err)
		}
		if _, err := fmt.Fprintf(h, "%s\x00", name); err != nil {
			return "", fmt.Errorf("hash migration name %s: %w", name, err)
		}
		if _, err := h.Write(data); err != nil {
			return "", fmt.Errorf("hash migration data %s: %w", name, err)
		}
		if _, err := h.Write([]byte{'\x00'}); err != nil {
			return "", fmt.Errorf("hash migration separator %s: %w", name, err)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func run(ctx context.Context, databaseURL string, action func(*migrate.Migrate) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return fmt.Errorf("open migration db: %w", err)
	}
	if err := db.PingContext(ctx); err != nil {
		return errors.Join(fmt.Errorf("ping migration db: %w", err), db.Close())
	}

	dbDriver, err := pgxmigrate.WithInstance(db, &pgxmigrate.Config{
		StatementTimeout: defaultStatementTimeout,
	})
	if err != nil {
		return errors.Join(fmt.Errorf("init pgx migration driver: %w", err), db.Close())
	}

	srcDriver, err := iofs.New(FS, ".")
	if err != nil {
		return errors.Join(fmt.Errorf("init iofs migration source: %w", err), dbDriver.Close())
	}

	m, err := migrate.NewWithInstance("iofs", srcDriver, "pgx5", dbDriver)
	if err != nil {
		return errors.Join(fmt.Errorf("create migrator: %w", err), srcDriver.Close(), dbDriver.Close())
	}
	m.LockTimeout = defaultLockTimeout

	done := make(chan struct{})
	stopDone := make(chan struct{})
	go func() {
		defer close(stopDone)
		select {
		case <-ctx.Done():
			select {
			case m.GracefulStop <- true:
			default:
			}
		case <-done:
		}
	}()

	runErr := action(m)
	close(done)
	<-stopDone

	if errors.Is(runErr, migrate.ErrNoChange) {
		runErr = nil
	}

	srcErr, drvErr := m.Close()
	if err := errors.Join(runErr, srcErr, drvErr); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}
