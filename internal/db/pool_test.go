package db_test

import (
	"context"
	"testing"

	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/jackc/pgx/v5"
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

	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		v, qErr := queries.WithTx(tx).CheckReady(ctx)
		if qErr != nil {
			return qErr
		}
		if v != 1 {
			t.Fatalf("expected tx CheckReady=1, got %d", v)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithTx failed: %v", err)
	}
}
