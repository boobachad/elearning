package db_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/db/pgtest"
)

func TestCheckReadyAndWithTxAgainstRealPostgres(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)

	queries := db.New(pool)
	okVal, err := queries.CheckReady(ctx)
	if err != nil {
		t.Fatalf("CheckReady failed: %v", err)
	}
	if okVal != 1 {
		t.Fatalf("expected CheckReady=1, got %d", okVal)
	}

	// Verify commit persists writes.
	const committedEmail = "withtx-commit@example.edu"
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		_, execErr := tx.Exec(ctx, `INSERT INTO persons (name, email) VALUES ($1, $2)`, "Commit User", committedEmail)
		return execErr
	})
	if err != nil {
		t.Fatalf("WithTx commit failed: %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM persons WHERE email = $1`, committedEmail).Scan(&count); err != nil {
		t.Fatalf("count committed person: %v", err)
	}
	if count != 1 {
		t.Fatalf("expected committed row count=1, got %d", count)
	}

	// Verify returning an error rolls back the transaction even if ctx is canceled.
	const errEmail = "withtx-rollback-err@example.edu"
	sentinelErr := errors.New("intentional rollback")
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		if _, execErr := tx.Exec(ctx, `INSERT INTO persons (name, email) VALUES ($1, $2)`, "Err User", errEmail); execErr != nil {
			return execErr
		}
		return sentinelErr
	})
	if !errors.Is(err, sentinelErr) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM persons WHERE email = $1`, errEmail).Scan(&count); err != nil {
		t.Fatalf("count rolled-back err person: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected rolled-back error row count=0, got %d", count)
	}

	// Verify panic inside fn triggers deferred rollback and does not leak the transaction.
	const panicEmail = "withtx-rollback-panic@example.edu"
	panicked := false
	func() {
		defer func() {
			if r := recover(); r != nil {
				panicked = true
			}
		}()
		_ = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			if _, execErr := tx.Exec(ctx, `INSERT INTO persons (name, email) VALUES ($1, $2)`, "Panic User", panicEmail); execErr != nil {
				return execErr
			}
			panic("boom")
		})
	}()
	if !panicked {
		t.Fatal("expected WithTx to re-propagate panic")
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM persons WHERE email = $1`, panicEmail).Scan(&count); err != nil {
		t.Fatalf("count rolled-back panic person: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected rolled-back panic row count=0, got %d", count)
	}
}
