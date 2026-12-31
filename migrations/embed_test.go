package migrations_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"testing/fstest"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/boobachad/elearning/migrations"
)

func startTestPostgres(t *testing.T, ctx context.Context, dbName string) string {
	t.Helper()
	if adminURL := os.Getenv("TEST_POSTGRES_ADMIN_URL"); adminURL != "" {
		uniqueDB := fmt.Sprintf("%s_%d", dbName, time.Now().UnixNano())
		adminDB, err := sql.Open("pgx", adminURL)
		if err != nil {
			t.Fatalf("open admin postgres: %v", err)
		}
		if _, err := adminDB.ExecContext(ctx, fmt.Sprintf(`CREATE DATABASE "%s"`, uniqueDB)); err != nil {
			_ = adminDB.Close()
			t.Fatalf("create temp database %s: %v", uniqueDB, err)
		}
		t.Cleanup(func() {
			cleanCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_, _ = adminDB.ExecContext(cleanCtx, fmt.Sprintf(`DROP DATABASE IF EXISTS "%s" WITH (FORCE)`, uniqueDB))
			_ = adminDB.Close()
		})
		u, err := url.Parse(adminURL)
		if err != nil {
			t.Fatalf("parse admin url: %v", err)
		}
		u.Path = "/" + uniqueDB
		return u.String()
	}
	ctr, err := postgres.Run(
		ctx,
		"postgres:17-alpine",
		postgres.WithDatabase(dbName),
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
	return connStr
}

func openTestDB(t *testing.T, connStr string) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", connStr)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close db: %v", err)
		}
	})
	return db
}

func TestMigrationsUpDownUpRoundTrip(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	connStr := startTestPostgres(t, ctx, "elearn_mig_test")
	db := openTestDB(t, connStr)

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

	verifyExtensions(t, ctx, db, 2)
	verifyInitialSchema(t, ctx, db, true)
	verifyAuditAppendOnlyTrigger(t, ctx, db)

	if err := migrations.Down(ctx, connStr); err != nil {
		t.Fatalf("Down failed: %v", err)
	}
	verifyExtensions(t, ctx, db, 0)
	verifyInitialSchema(t, ctx, db, false)

	if err := migrations.Up(ctx, connStr); err != nil {
		t.Fatalf("re-apply Up after Down failed: %v", err)
	}
	verifyExtensions(t, ctx, db, 2)
	verifyInitialSchema(t, ctx, db, true)
}

func TestMigrationsCanceledContextRollsBackAtomically(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	connStr := startTestPostgres(t, ctx, "elearn_mig_cancel_test")
	db := openTestDB(t, connStr)

	alreadyCanceled, cancelNow := context.WithCancel(ctx)
	cancelNow()
	if err := migrations.Up(alreadyCanceled, connStr); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled for pre-canceled Up, got %v", err)
	}

	slowFS := fstest.MapFS{
		"00001_slow.sql": {
			Data: []byte(`-- +goose Up
CREATE TABLE interrupted_migration_probe (id INT PRIMARY KEY);
SELECT pg_sleep(5);

-- +goose Down
DROP TABLE IF EXISTS interrupted_migration_probe;
`),
		},
	}

	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		t.Fatalf("create session locker: %v", err)
	}
	provider, err := goose.NewProvider(
		goose.DialectPostgres,
		db,
		slowFS,
		goose.WithSessionLocker(locker),
	)
	if err != nil {
		t.Fatalf("create test goose provider: %v", err)
	}

	midCtx, midCancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer midCancel()

	if _, err := provider.Up(midCtx); err == nil {
		t.Fatal("expected canceled/timed-out migration to return error")
	}

	var probeExists bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('public.interrupted_migration_probe') IS NOT NULL`).Scan(&probeExists); err != nil {
		t.Fatalf("check probe table: %v", err)
	}
	if probeExists {
		t.Fatal("expected interrupted DDL table to roll back atomically")
	}

	var appliedVersionOne bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM goose_db_version WHERE version_id = 1)`).Scan(&appliedVersionOne); err != nil {
		t.Fatalf("query goose_db_version: %v", err)
	}
	if appliedVersionOne {
		t.Fatal("expected zero goose_db_version row for rolled-back migration 1")
	}

	// Subsequent Up must succeed cleanly with zero dirty lockout.
	if err := migrations.Up(ctx, connStr); err != nil {
		t.Fatalf("subsequent Up after interrupted migration failed: %v", err)
	}
	verifyExtensions(t, ctx, db, 2)
	verifyInitialSchema(t, ctx, db, true)
}

func verifyExtensions(t *testing.T, ctx context.Context, db *sql.DB, expected int) {
	t.Helper()
	var count int
	err := db.QueryRowContext(
		ctx,
		`SELECT count(*) FROM pg_extension WHERE extname IN ('btree_gist', 'pg_trgm')`,
	).Scan(&count)
	if err != nil {
		t.Fatalf("query pg_extension: %v", err)
	}
	if count != expected {
		t.Fatalf("expected %d extensions, got %d", expected, count)
	}
}

func verifyInitialSchema(t *testing.T, ctx context.Context, db *sql.DB, expected bool) {
	t.Helper()
	tables := []string{
		"persons",
		"student_affiliations",
		"employee_affiliations",
		"person_roles",
		"person_sessions",
		"academic_hierarchy_levels",
		"academic_groups",
		"academic_group_memberships",
		"academic_sub_batches",
		"academic_sub_batch_memberships",
		"academic_group_instructor_allocations",
		"special_groups",
		"special_group_memberships",
		"special_group_instructor_allocations",
		"subjects",
		"subject_academic_groups",
		"teaching_sessions",
		"session_groups",
		"attendance_statuses",
		"session_attendance_states",
		"session_attendance",
		"session_text_blocks",
		"material_sections",
		"file_objects",
		"audit_logs",
	}
	for _, tbl := range tables {
		var exists bool
		if err := db.QueryRowContext(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+tbl).Scan(&exists); err != nil {
			t.Fatalf("check table %s: %v", tbl, err)
		}
		if exists != expected {
			t.Fatalf("table %s exists=%v, expected=%v", tbl, exists, expected)
		}
	}

	cols := []struct{ tbl, col string }{
		{"academic_hierarchy_levels", "tier_role"},
		{"academic_groups", "search_text"},
		{"academic_groups", "closed_at"},
		{"special_groups", "closed_at"},
		{"session_groups", "sub_batch_id"},
		{"special_group_memberships", "ended_at"},
		{"audit_logs", "search_text"},
	}
	for _, col := range cols {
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

	indexes := []string{
		"uq_academic_hierarchy_intake",
		"uq_academic_hierarchy_term",
		"idx_academic_groups_search_trgm",
		"idx_academic_groups_open_indefinite",
		"idx_academic_groups_eff_bounds",
		"idx_person_roles_role",
		"uq_academic_group_memberships_active_student",
		"idx_academic_group_memberships_active_group",
		"uq_special_group_memberships_active",
		"idx_file_objects_uploaded_by",
		"idx_file_objects_replace_file_id",
		"idx_audit_logs_operation_pattern",
		"uq_academic_sub_batches_group_name_lower",
		"uq_academic_sub_batch_memberships_active",
		"idx_academic_sub_batch_memberships_tenure",
		"idx_academic_sub_batch_memberships_parent",
		"uq_session_groups_academic_whole",
		"uq_session_groups_academic_sub_batch",
		"uq_session_groups_special",
		"idx_session_groups_academic_active",
		"idx_special_group_memberships_active",
		"idx_session_attendance_student",
		"idx_session_attendance_status",
		"idx_teaching_sessions_started_at",
		"idx_teaching_sessions_ended_at",
		"idx_persons_name_trgm",
		"idx_persons_email_trgm",
		"idx_student_affiliations_enrollment_trgm",
		"idx_employee_affiliations_employee_id_trgm",
		"idx_special_groups_name_trgm",
		"idx_subjects_code_name_trgm",
		"idx_session_text_blocks_content_trgm",
		"idx_file_objects_filename_complete_trgm",
		"idx_audit_logs_search_trgm",
		"idx_audit_logs_operation_created",
		"idx_audit_logs_outcome_created",
		"idx_audit_logs_actor_created",
		"idx_person_sessions_prune",
		"idx_file_objects_failed_created",
		"idx_session_groups_special_group",
	}
	for _, idxName := range indexes {
		var exists bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE schemaname = 'public' AND indexname = $1)`, idxName).Scan(&exists); err != nil {
			t.Fatalf("check index %s: %v", idxName, err)
		}
		if exists != expected {
			t.Fatalf("index %s exists=%v, expected=%v", idxName, exists, expected)
		}
	}

	var sizeCheckExists bool
	if err := db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM pg_constraint c
			JOIN pg_class t ON c.conrelid = t.oid
			WHERE t.relname = 'file_objects' AND c.conname = 'file_objects_size_bytes_check'
		)`).Scan(&sizeCheckExists); err != nil {
		t.Fatalf("check file_objects_size_bytes_check: %v", err)
	}
	if sizeCheckExists != expected {
		t.Fatalf("constraint file_objects_size_bytes_check exists=%v, expected=%v", sizeCheckExists, expected)
	}

	for _, tgName := range []string{"trg_audit_logs_append_only", "trg_audit_logs_no_truncate"} {
		var triggerExists bool
		if err := db.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM pg_trigger
				WHERE tgname = $1 AND NOT tgisinternal
			)`, tgName).Scan(&triggerExists); err != nil {
			t.Fatalf("check %s: %v", tgName, err)
		}
		if triggerExists != expected {
			t.Fatalf("trigger %s exists=%v, expected=%v", tgName, triggerExists, expected)
		}
	}

	if expected {
		var legacySubBatchCol bool
		if err := db.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM information_schema.columns
				WHERE table_schema = 'public' AND table_name = 'teaching_sessions' AND column_name = 'sub_batch_id'
			)`).Scan(&legacySubBatchCol); err != nil {
			t.Fatalf("check legacy teaching_sessions.sub_batch_id: %v", err)
		}
		if legacySubBatchCol {
			t.Fatal("expected legacy column teaching_sessions.sub_batch_id to be removed")
		}

		var seedCount int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM attendance_statuses WHERE code IN ('PRESENT', 'ABSENT') AND is_system = TRUE AND is_active = TRUE`).Scan(&seedCount); err != nil {
			t.Fatalf("check attendance_statuses seeds: %v", err)
		}
		if seedCount != 2 {
			t.Fatalf("expected 2 built-in attendance_statuses seeds, got %d", seedCount)
		}
	}
}

func verifyAuditAppendOnlyTrigger(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	var id string
	if err := db.QueryRowContext(ctx, `
		INSERT INTO audit_logs (actor_active_role, operation, target_type, target_id, outcome)
		VALUES ('ADMIN', 'TEST_OP', 'SYSTEM', 'test-1', 'SUCCESS')
		RETURNING id::text
	`).Scan(&id); err != nil {
		t.Fatalf("insert audit_log: %v", err)
	}

	if _, err := db.ExecContext(ctx, `UPDATE audit_logs SET operation = 'MUTATED' WHERE id = $1::uuid`, id); err == nil {
		t.Fatal("expected UPDATE on audit_logs to fail due to append-only trigger")
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM audit_logs WHERE id = $1::uuid`, id); err == nil {
		t.Fatal("expected DELETE on audit_logs to fail due to append-only trigger")
	}
	if _, err := db.ExecContext(ctx, `TRUNCATE audit_logs`); err == nil {
		t.Fatal("expected TRUNCATE on audit_logs to fail due to BEFORE TRUNCATE trigger")
	}
}
