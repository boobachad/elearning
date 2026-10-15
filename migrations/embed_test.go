package migrations_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/boobachad/elearning/migrations"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

func TestMigrationsUpDownUpRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	ctr, err := postgres.Run(
		ctx,
		"postgres:17-alpine",
		postgres.WithDatabase("elearn_mig_test"),
		postgres.WithUsername("postgres"),
		postgres.WithPassword("postgres"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("start postgres container: %v", err)
	}
	t.Cleanup(func() {
		if err := testcontainers.TerminateContainer(ctr); err != nil {
			t.Errorf("terminate postgres container: %v", err)
		}
	})

	connStr, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}

	hash, err := migrations.Hash()
	if err != nil || len(hash) != 64 {
		t.Fatalf("expected 64-char sha256 migration hash, got %q err=%v", hash, err)
	}

	if err := migrations.Up(ctx, connStr); err != nil {
		t.Fatalf("initial Up failed: %v", err)
	}
	// Idempotent second Up must succeed.
	if err := migrations.Up(ctx, connStr); err != nil {
		t.Fatalf("idempotent Up failed: %v", err)
	}

	verifyExtensions(t, ctx, connStr, 3)

	if err := migrations.Down(ctx, connStr); err != nil {
		t.Fatalf("Down failed: %v", err)
	}
	verifyExtensions(t, ctx, connStr, 0)

	if err := migrations.Up(ctx, connStr); err != nil {
		t.Fatalf("re-apply Up after Down failed: %v", err)
	}
	verifyExtensions(t, ctx, connStr, 3)
}

func verifyExtensions(t *testing.T, ctx context.Context, connStr string, expected int) {
	t.Helper()
	db, err := sql.Open("pgx", connStr)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close db: %v", err)
		}
	}()

	var count int
	err = db.QueryRowContext(
		ctx,
		`SELECT count(*) FROM pg_extension WHERE extname IN ('pgcrypto', 'btree_gist', 'pg_trgm')`,
	).Scan(&count)
	if err != nil {
		t.Fatalf("query pg_extension: %v", err)
	}
	if count != expected {
		t.Fatalf("expected %d extensions, got %d", expected, count)
	}
}
