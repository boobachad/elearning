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

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed *.sql
var FS embed.FS

// Up applies all pending embedded SQL migrations to the target PostgreSQL database.
func Up(ctx context.Context, databaseURL string) error {
	return runWithURL(ctx, databaseURL, func(p *goose.Provider) error {
		_, err := p.Up(ctx)
		return err
	})
}

// UpWithDB applies all pending embedded SQL migrations using an existing *sql.DB pool.
// Callers retain ownership of db; UpWithDB does not close it.
func UpWithDB(ctx context.Context, db *sql.DB) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p, err := newProvider(db, FS)
	if err != nil {
		return err
	}
	if _, err := p.Up(ctx); err != nil {
		return err
	}
	return ctx.Err()
}

// Down rolls back all applied embedded SQL migrations on the target PostgreSQL database.
func Down(ctx context.Context, databaseURL string) error {
	return runWithURL(ctx, databaseURL, func(p *goose.Provider) error {
		_, err := p.DownTo(ctx, 0)
		return err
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

func runWithURL(ctx context.Context, databaseURL string, action func(*goose.Provider) error) error {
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

	p, err := newProvider(db, FS)
	if err != nil {
		return errors.Join(err, db.Close())
	}

	runErr := action(p)
	closeErr := p.Close()
	dbCloseErr := db.Close()
	if err := errors.Join(runErr, closeErr, dbCloseErr); err != nil {
		return err
	}
	return ctx.Err()
}

func newProvider(db *sql.DB, fsys fs.FS) (*goose.Provider, error) {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return nil, fmt.Errorf("create postgres session locker: %w", err)
	}
	p, err := goose.NewProvider(
		goose.DialectPostgres,
		db,
		fsys,
		goose.WithSessionLocker(locker),
	)
	if err != nil {
		return nil, fmt.Errorf("create goose provider: %w", err)
	}
	return p, nil
}
