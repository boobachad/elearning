package migrations_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/boobachad/elearning/migrations"
	"github.com/golang-migrate/migrate/v4"
	pgxmigrate "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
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

func TestMigration0005TaxonomyBackfillAndRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	ctr, err := postgres.Run(
		ctx,
		"postgres:17-alpine",
		postgres.WithDatabase("elearn_mig0005_test"),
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

	db, err := sql.Open("pgx", connStr)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close db: %v", err)
		}
	}()

	drv, err := pgxmigrate.WithInstance(db, &pgxmigrate.Config{})
	if err != nil {
		t.Fatalf("pgxmigrate driver: %v", err)
	}
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		t.Fatalf("iofs source: %v", err)
	}
	m, err := migrate.NewWithInstance("iofs", src, "pgx5", drv)
	if err != nil {
		t.Fatalf("create migrator: %v", err)
	}
	if err := m.Migrate(4); err != nil {
		t.Fatalf("migrate to v4: %v", err)
	}

	// Seed pre-0005 hierarchy and academic_groups rows.
	if _, err := db.ExecContext(ctx, `
		INSERT INTO academic_hierarchy_levels (position, key, label, is_required) VALUES
			(1, 'college', 'College', true),
			(2, 'degree', 'Degree', true),
			(3, 'specialization', 'Specialization', false),
			(4, 'batch', 'Batch', true),
			(5, 'semester', 'Semester', true);

		INSERT INTO academic_groups (anchor_id, canonical_key, tiers, tiers_lower, effective_from) VALUES
			(
				'a1b2c3d4',
				'college=lit|degree=b.tech|specialization=ai+%26+ml|batch=2023-2027|semester=s3',
				'{"college":"LIT","degree":"B.Tech","specialization":"AI & ML","batch":"2023-2027","semester":"S3"}',
				'{"college":"lit","degree":"b.tech","specialization":"ai & ml","batch":"2023-2027","semester":"s3"}',
				'2025-01-01'
			),
			(
				'b2c3d4e5',
				'college=lit|degree=b.tech|specialization=|batch=2023-2027|semester=s4',
				'{"college":"LIT","degree":"B.Tech","specialization":null,"batch":"2023-2027","semester":"S4"}',
				'{"college":"lit","degree":"b.tech","specialization":null,"batch":"2023-2027","semester":"s4"}',
				'2025-01-01'
			);
	`); err != nil {
		t.Fatalf("seed pre-0005 rows: %v", err)
	}

	if err := migrations.Up(ctx, connStr); err != nil {
		t.Fatalf("apply migration 0005 Up: %v", err)
	}

	var batchRole, collegeRole string
	if err := db.QueryRowContext(ctx, `SELECT tier_role FROM academic_hierarchy_levels WHERE key = 'batch'`).Scan(&batchRole); err != nil {
		t.Fatalf("query batch tier_role: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT tier_role FROM academic_hierarchy_levels WHERE key = 'college'`).Scan(&collegeRole); err != nil {
		t.Fatalf("query college tier_role: %v", err)
	}
	if batchRole != "INTAKE" || collegeRole != "STRUCTURAL" {
		t.Fatalf("unexpected tier_roles batch=%q college=%q", batchRole, collegeRole)
	}

	var ck1, st1, ck2, st2 string
	if err := db.QueryRowContext(ctx, `SELECT canonical_key, search_text FROM academic_groups WHERE anchor_id = 'a1b2c3d4'`).Scan(&ck1, &st1); err != nil {
		t.Fatalf("query group 1: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT canonical_key, search_text FROM academic_groups WHERE anchor_id = 'b2c3d4e5'`).Scan(&ck2, &st2); err != nil {
		t.Fatalf("query group 2: %v", err)
	}
	wantCK1 := "batch=2023-2027|college=lit|degree=b.tech|semester=s3|specialization=ai+%26+ml"
	wantST1 := "lit b.tech ai & ml 2023-2027 s3 a1b2c3d4"
	wantCK2 := "batch=2023-2027|college=lit|degree=b.tech|semester=s4"
	wantST2 := "lit b.tech 2023-2027 s4 b2c3d4e5"
	if ck1 != wantCK1 || st1 != wantST1 {
		t.Fatalf("group 1 backfill mismatch:\n got ck=%q st=%q\nwant ck=%q st=%q", ck1, st1, wantCK1, wantST1)
	}
	if ck2 != wantCK2 || st2 != wantST2 {
		t.Fatalf("group 2 backfill mismatch:\n got ck=%q st=%q\nwant ck=%q st=%q", ck2, st2, wantCK2, wantST2)
	}

	for _, idxName := range []string{
		"uq_academic_hierarchy_intake",
		"uq_academic_hierarchy_term",
		"idx_academic_groups_search_trgm",
		"idx_academic_groups_open_indefinite",
		"idx_academic_groups_eff_bounds",
		"idx_person_roles_role",
	} {
		var exists bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND indexname = $1)`, idxName).Scan(&exists); err != nil {
			t.Fatalf("check index %s: %v", idxName, err)
		}
		if !exists {
			t.Fatalf("expected index %s to exist after 0005 Up", idxName)
		}
	}

	var oldIdxExists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND indexname = 'idx_academic_groups_canonical_trgm')`).Scan(&oldIdxExists); err != nil {
		t.Fatalf("check old index: %v", err)
	}
	if oldIdxExists {
		t.Fatalf("expected idx_academic_groups_canonical_trgm to be dropped after 0005 Up")
	}

	// Clean Down -> Up round-trip.
	if err := migrations.Down(ctx, connStr); err != nil {
		t.Fatalf("Down failed: %v", err)
	}
	verifyMigration0006Schema(t, ctx, db, false)
	if err := migrations.Up(ctx, connStr); err != nil {
		t.Fatalf("re-apply Up failed: %v", err)
	}

	verifyMigration0006Schema(t, ctx, db, true)
}

func verifyMigration0006Schema(t *testing.T, ctx context.Context, db *sql.DB, expected bool) {
	t.Helper()
	for _, tbl := range []string{"academic_sub_batches", "academic_sub_batch_memberships"} {
		var exists bool
		if err := db.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+tbl).Scan(&exists); err != nil {
			t.Fatalf("check table %s: %v", tbl, err)
		}
		if exists != expected {
			t.Fatalf("table %s exists=%v, expected=%v", tbl, exists, expected)
		}
	}
	for _, col := range []struct{ tbl, col string }{
		{"academic_groups", "closed_at"},
		{"special_groups", "closed_at"},
		{"teaching_sessions", "sub_batch_id"},
	} {
		var exists bool
		if err := db.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2
			)`, col.tbl, col.col).Scan(&exists); err != nil {
			t.Fatalf("check column %s.%s: %v", col.tbl, col.col, err)
		}
		if exists != expected {
			t.Fatalf("column %s.%s exists=%v, expected=%v", col.tbl, col.col, exists, expected)
		}
	}
	for _, idxName := range []string{
		"idx_academic_group_memberships_active_group",
		"uq_academic_sub_batches_group_name_lower",
		"uq_academic_sub_batch_memberships_active",
		"idx_academic_sub_batch_memberships_tenure",
		"idx_academic_sub_batch_memberships_parent",
		"idx_teaching_sessions_sub_batch",
		"idx_teaching_sessions_started_at",
		"idx_teaching_sessions_ended_at",
	} {
		var exists bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND indexname = $1)`, idxName).Scan(&exists); err != nil {
			t.Fatalf("check index %s: %v", idxName, err)
		}
		if exists != expected {
			t.Fatalf("index %s exists=%v, expected=%v", idxName, exists, expected)
		}
	}
}
