package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/attendance"
	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/config"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/pgutil"
	"github.com/boobachad/elearning/internal/session"
	"github.com/boobachad/elearning/internal/storage"
	"github.com/boobachad/elearning/migrations"
)

const defaultSeedPassword = "elearn-seed-2026"

type seedDeps struct {
	pool           *pgxpool.Pool
	queries        *db.Queries
	personSvc      *person.Service
	academicSvc    *academic.Service
	attendanceSvc  *attendance.Service
	storageSvc     *storage.Service
	sessionSvc     *session.Service
	auditRec       *audit.Recorder
	httpClient     *http.Client
	password       string
	usedDevDefault bool
}

type seedCLIOptions struct {
	password       string
	usedDevDefault bool
	force          bool
}

type seedCounts struct {
	people             int
	groups             int
	subBatches         int
	specialGroups      int
	subjects           int
	sessions           int
	attendanceStatuses int
	attendanceTaken    int
	attendanceMarks    int
	auditLogs          int
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "seed failed: %v\n", err)
		os.Exit(1)
	}
}

func parseSeedCLIOptions() (seedCLIOptions, error) {
	passwordStdinFlag := flag.Bool("password-stdin", false, "Read Argon2id password (>= 12 chars) for seeded accounts from stdin")
	forceFlag := flag.Bool("force", false, "Allow seeding when non-demo person records already exist")
	allowDevDefaults := flag.Bool("allow-dev-defaults", false, "Allow default local development seed password when SEED_PASSWORD and --password-stdin are unset")
	flag.Parse()

	dotEnvVals, err := config.ReadOptionalDotEnv(".env")
	if err != nil {
		return seedCLIOptions{}, err
	}
	seedPassword := strings.TrimSpace(config.LookupEnv(dotEnvVals, "SEED_PASSWORD"))
	if *passwordStdinFlag {
		raw, readErr := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if readErr != nil {
			return seedCLIOptions{}, fmt.Errorf("read seed password from stdin: %w", readErr)
		}
		seedPassword = strings.TrimSpace(string(raw))
	}
	usedDevDefault := false
	if seedPassword == "" {
		if !*allowDevDefaults {
			return seedCLIOptions{}, errors.New("SEED_PASSWORD env var, --password-stdin, or --allow-dev-defaults is required")
		}
		seedPassword = defaultSeedPassword
		usedDevDefault = true
	}
	if utf8.RuneCountInString(seedPassword) < auth.MinPasswordLength {
		return seedCLIOptions{}, fmt.Errorf("seed password must be at least %d characters", auth.MinPasswordLength)
	}
	return seedCLIOptions{password: seedPassword, usedDevDefault: usedDevDefault, force: *forceFlag}, nil
}

func newSeedDeps(ctx context.Context, cfg config.Config, pool *pgxpool.Pool, opts seedCLIOptions) (*seedDeps, error) {
	minioClient, err := storage.NewMinIOClient(cfg)
	if err != nil {
		return nil, fmt.Errorf("initialize s3 client: %w", err)
	}
	storageSvc := storage.NewService(pool, minioClient, cfg.S3Bucket).WithMaxUploadBytes(cfg.MaxUploadBytes)
	if err := storageSvc.EnsureBucket(ctx); err != nil {
		return nil, fmt.Errorf("ensure s3 bucket: %w", err)
	}
	personSvc, err := person.NewService(pool, cfg.InstitutionLocation)
	if err != nil {
		return nil, fmt.Errorf("init person service: %w", err)
	}
	academicSvc := academic.NewService(pool, cfg.InstitutionLocation)
	attendanceSvc, err := attendance.NewService(pool, academicSvc)
	if err != nil {
		return nil, fmt.Errorf("init attendance service: %w", err)
	}
	sessionSvc, err := session.NewService(pool, storageSvc, cfg.InstitutionLocation)
	if err != nil {
		return nil, fmt.Errorf("init session service: %w", err)
	}
	return &seedDeps{
		pool:           pool,
		queries:        db.New(pool),
		personSvc:      personSvc,
		academicSvc:    academicSvc,
		attendanceSvc:  attendanceSvc,
		storageSvc:     storageSvc,
		sessionSvc:     sessionSvc,
		auditRec:       audit.NewRecorder(pool),
		httpClient:     &http.Client{Timeout: 15 * time.Second},
		password:       opts.password,
		usedDevDefault: opts.usedDevDefault,
	}, nil
}

func run() error {
	opts, err := parseSeedCLIOptions()
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}
	adminName, adminEmail, adminPassword, err := lookupBootstrapAdminConfig()
	if err != nil {
		return err
	}

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(sigCtx, 3*time.Minute)
	defer cancel()

	pool, err := db.OpenPool(ctx, cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	if err := migrations.Up(ctx, cfg.DatabaseURL); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	if err := ensureSafeSeedTarget(ctx, pool, adminEmail, opts.force); err != nil {
		return err
	}

	deps, err := newSeedDeps(ctx, cfg, pool, opts)
	if err != nil {
		return err
	}
	admin, err := ensureBootstrapAdmin(ctx, pool, cfg.InstitutionLocation, adminName, adminEmail, adminPassword)
	if err != nil {
		return err
	}
	return deps.seedAll(ctx, cfg.Port, admin)
}

func (d *seedDeps) seedAll(ctx context.Context, port int, admin person.PersonSummary) error {
	adminPrincipal := auth.SessionPrincipal{
		PersonID:   admin.ID,
		Name:       admin.Name,
		Email:      admin.Email,
		ActiveRole: auth.RoleAdmin,
	}
	if err := d.ensureHierarchy(ctx); err != nil {
		return err
	}
	people, err := d.ensurePeople(ctx, admin.ID)
	if err != nil {
		return err
	}
	groups, closeGroupIDs, err := d.ensureAcademicGroups(ctx, adminPrincipal)
	if err != nil {
		return err
	}
	if err := d.ensurePlacements(ctx, people, groups); err != nil {
		return err
	}
	if err := d.closePastAcademicGroups(ctx, closeGroupIDs); err != nil {
		return err
	}
	subBatches, subBatchCount, err := d.ensureSubBatches(ctx, adminPrincipal, people, groups)
	if err != nil {
		return err
	}
	if err := d.ensureSubBatchSwitches(ctx, people, groups, subBatches); err != nil {
		return err
	}
	if err := d.ensureGuestAllocations(ctx, people, groups); err != nil {
		return err
	}
	subjects, err := d.ensureSubjects(ctx, adminPrincipal, groups)
	if err != nil {
		return err
	}
	specialGroups, closeSpecialSlugs, err := d.ensureSpecialGroups(ctx, adminPrincipal, people)
	if err != nil {
		return err
	}
	sessionCount, err := d.ensureSessions(ctx, adminPrincipal, people, groups, subBatches, specialGroups, subjects)
	if err != nil {
		return err
	}
	if err := d.ensureSpecialGroupHistoricalRemovals(ctx, specialGroups, people); err != nil {
		return err
	}
	if err := d.closePastSpecialGroups(ctx, closeSpecialSlugs); err != nil {
		return err
	}
	attStatuses, err := d.ensureAttendanceStatuses(ctx, adminPrincipal)
	if err != nil {
		return err
	}
	takenCount, markCount, err := d.ensureAttendanceRecords(ctx, adminPrincipal, attStatuses)
	if err != nil {
		return err
	}
	counts := seedCounts{
		people:             len(people),
		groups:             len(groups),
		subBatches:         subBatchCount,
		specialGroups:      len(specialGroups),
		subjects:           len(subjects),
		sessions:           sessionCount,
		attendanceStatuses: len(attStatuses),
		attendanceTaken:    takenCount,
		attendanceMarks:    markCount,
	}
	auditCount, err := d.ensureAuditLogs(ctx, adminPrincipal, people, counts)
	if err != nil {
		return err
	}
	counts.auditLogs = auditCount
	printSummary(admin, port, counts, d.usedDevDefault)
	return nil
}

func lookupBootstrapAdminConfig() (name, email, password string, err error) {
	dotEnvVals, err := config.ReadOptionalDotEnv(".env")
	if err != nil {
		return "", "", "", err
	}
	lookup := func(key, fallback string) string {
		if v := config.LookupEnv(dotEnvVals, key); v != "" {
			return v
		}
		return fallback
	}
	name = lookup("BOOTSTRAP_ADMIN_NAME", "Local Admin")
	email = lookup("BOOTSTRAP_ADMIN_EMAIL", "admin@elearning.local")
	password = lookup("BOOTSTRAP_ADMIN_PASSWORD", "")
	if password == "" {
		return "", "", "", errors.New("BOOTSTRAP_ADMIN_PASSWORD is required (copy .env.example to .env and set BOOTSTRAP_ADMIN_PASSWORD to at least 12 characters)")
	}
	if utf8.RuneCountInString(password) < auth.MinPasswordLength {
		return "", "", "", fmt.Errorf("BOOTSTRAP_ADMIN_PASSWORD must be at least %d characters", auth.MinPasswordLength)
	}
	return name, email, password, nil
}

func ensureSafeSeedTarget(ctx context.Context, pool *pgxpool.Pool, adminEmail string, force bool) error {
	if force {
		return nil
	}

	var nonDemoCount, adminCount, demoCount, instCount int64
	if err := pool.QueryRow(
		ctx,
		`SELECT
			(SELECT COUNT(*) FROM persons WHERE lower(email) <> lower($1) AND lower(email) NOT LIKE '%@demo.example.edu'),
			(SELECT COUNT(*) FROM persons WHERE lower(email) = lower($1)),
			(SELECT COUNT(*) FROM persons WHERE lower(email) LIKE '%@demo.example.edu'),
			(SELECT COUNT(*) FROM academic_hierarchy_levels) +
			(SELECT COUNT(*) FROM academic_groups) +
			(SELECT COUNT(*) FROM special_groups) +
			(SELECT COUNT(*) FROM subjects) +
			(SELECT COUNT(*) FROM teaching_sessions)`,
		adminEmail,
	).Scan(&nonDemoCount, &adminCount, &demoCount, &instCount); err != nil {
		return fmt.Errorf("verify seed target database: %w", err)
	}
	if nonDemoCount > 0 {
		return fmt.Errorf("refusing to seed database containing %d non-demo person record(s); a fresh clean slate is needed ('just dev-deps-reset' or 'docker compose down -v && docker compose up -d --wait'), or pass --force to override", nonDemoCount)
	}
	if demoCount == 0 && adminCount > 0 {
		return fmt.Errorf("database already contains a bootstrapped admin account (%s) without full demo seed data; a fresh clean slate is needed ('just dev-deps-reset' or 'docker compose down -v && docker compose up -d --wait'), or pass --force to seed into this database", adminEmail)
	}
	if demoCount == 0 && instCount > 0 {
		return fmt.Errorf("database already contains %d existing institutional record(s); a fresh clean slate is needed ('just dev-deps-reset' or 'docker compose down -v && docker compose up -d --wait'), or pass --force to override", instCount)
	}
	return nil
}

func ensureBootstrapAdmin(ctx context.Context, pool *pgxpool.Pool, loc *time.Location, name, email, password string) (person.PersonSummary, error) {
	row, err := db.New(pool).GetPersonByEmailExact(ctx, email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return person.BootstrapAdminWithPassword(ctx, pool, name, email, password)
		}
		return person.PersonSummary{}, fmt.Errorf("check bootstrap admin: %w", err)
	}
	matched := row.PasswordHash != nil
	if matched {
		ok, verifyErr := auth.VerifyPassword(password, *row.PasswordHash)
		matched = verifyErr == nil && ok
	}
	if !matched {
		fmt.Fprintf(os.Stderr, "WARNING: existing admin %s kept its previous password (differs from BOOTSTRAP_ADMIN_PASSWORD); reset to a fresh clean slate ('just dev-deps-reset') to apply the new password.\n", row.Email)
	}
	personID, err := pgutil.UUIDFromPG(row.ID)
	if err != nil {
		return person.PersonSummary{}, fmt.Errorf("parse bootstrap admin id: %w", err)
	}
	svc, err := person.NewService(pool, loc)
	if err != nil {
		return person.PersonSummary{}, err
	}
	return svc.GetPersonSummary(ctx, personID)
}

type auditSeedSpec struct {
	actorKey   string // empty for admin, "SYSTEM" or "ANONYMOUS" for non-person actors
	actorRole  string
	operation  string
	targetType string
	targetID   string
	outcome    string
	hoursAgo   int
	metadata   map[string]any
}

func buildAuditSeedSpecs(c seedCounts) []auditSeedSpec {
	return []auditSeedSpec{
		{actorRole: "ADMIN", operation: "academic_hierarchy.update", targetType: "academic_hierarchy", targetID: "institutional-7-tier", outcome: audit.OutcomeSuccess, hoursAgo: 720, metadata: map[string]any{"levels": 7, "source": "cmd/seed"}},
		{actorRole: "ADMIN", operation: "academic_group.batch_create", targetType: "academic_group", targetID: "eng-btech-2024", outcome: audit.OutcomeSuccess, hoursAgo: 696, metadata: map[string]any{"groups_seeded": c.groups}},
		{actorRole: "ADMIN", operation: "person.seed_directory", targetType: "person", targetID: "institutional-roster", outcome: audit.OutcomeSuccess, hoursAgo: 672, metadata: map[string]any{"people_seeded": c.people}},
		{actorKey: "admin_registrar", actorRole: "ADMIN", operation: "subject.bulk_map", targetType: "subject", targetID: "curriculum-mappings", outcome: audit.OutcomeSuccess, hoursAgo: 648, metadata: map[string]any{"subjects_seeded": c.subjects, "unmapped": 2}},
		{actorKey: "mgmt_dean", actorRole: "MANAGEMENT", operation: "academic_group.bulk_close", targetType: "academic_group", targetID: "past-terms-2025", outcome: audit.OutcomeSuccess, hoursAgo: 620, metadata: map[string]any{"closed_groups": 6}},
		{actorKey: "mgmt_coord", actorRole: "MANAGEMENT", operation: "placement.bulk_transition", targetType: "placement", targetID: "rollover-s3-to-s4", outcome: audit.OutcomeSuccess, hoursAgo: 590, metadata: map[string]any{"from_term": "S3", "to_term": "S4", "students": 6}},
		{actorKey: "mgmt_exam", actorRole: "MANAGEMENT", operation: "placement.conclude", targetType: "placement", targetID: "graduating-2022-2026", outcome: audit.OutcomeSuccess, hoursAgo: 560, metadata: map[string]any{"concluded_students": 3}},
		{actorKey: "dual_fac_mgmt_meenakshi", actorRole: "MANAGEMENT", operation: "sub_batch.create", targetType: "academic_sub_batch", targetID: "eng-aiml-s4-a", outcome: audit.OutcomeSuccess, hoursAgo: 530, metadata: map[string]any{"sub_batches": []string{"A1", "A2", "A3"}}},
		{actorKey: "dual_fac_mgmt_harish", actorRole: "MANAGEMENT", operation: "sub_batch.assign", targetType: "academic_sub_batch", targetID: "eng-aiml-s4-b", outcome: audit.OutcomeSuccess, hoursAgo: 500, metadata: map[string]any{"assigned": 7}},
		{actorKey: "admin_registrar", actorRole: "ADMIN", operation: "person.deactivate", targetType: "person", targetID: "2303031050099", outcome: audit.OutcomeSuccess, hoursAgo: 480, metadata: map[string]any{"reason": "program_withdrawal"}},
		{actorKey: "admin_registrar", actorRole: "ADMIN", operation: "person.deactivate", targetType: "person", targetID: "ramesh.choudhary", outcome: audit.OutcomeSuccess, hoursAgo: 460, metadata: map[string]any{"reason": "contract_ended"}},
		{actorKey: "mgmt_acad", actorRole: "MANAGEMENT", operation: "special_group.create", targetType: "special_group", targetID: "sg-tp-cell", outcome: audit.OutcomeSuccess, hoursAgo: 430, metadata: map[string]any{"members": 10, "instructors": 3}},
		{actorKey: "mgmt_coord", actorRole: "MANAGEMENT", operation: "special_group.overhaul", targetType: "special_group", targetID: "sg-nep-ethics", outcome: audit.OutcomeSuccess, hoursAgo: 410, metadata: map[string]any{"added": 3, "removed": 0}},
		{actorKey: "mgmt_dean", actorRole: "MANAGEMENT", operation: "import.execute", targetType: "import", targetID: "csv-eng-s4-roster", outcome: audit.OutcomeSuccess, hoursAgo: 380, metadata: map[string]any{"rows_total": 42, "rows_created": 38, "rows_skipped": 4}},
		{actorKey: "mgmt_coord", actorRole: "MANAGEMENT", operation: "import.execute", targetType: "import", targetID: "xlsx-bad-headers", outcome: audit.OutcomeFailure, hoursAgo: 360, metadata: map[string]any{"error_code": "MISSING_REQUIRED_COLUMN", "column": "enrollment_number"}},
		{actorKey: "ANONYMOUS", actorRole: "ANONYMOUS", operation: "auth.login", targetType: "auth", targetID: "unknown@demo.example.edu", outcome: audit.OutcomeFailure, hoursAgo: 340, metadata: map[string]any{"reason": "invalid_credentials"}},
		{actorKey: "ANONYMOUS", actorRole: "ANONYMOUS", operation: "auth.login", targetType: "auth", targetID: "2303031050099@demo.example.edu", outcome: audit.OutcomeFailure, hoursAgo: 310, metadata: map[string]any{"reason": "account_deactivated"}},
		{actorKey: "fac_arjun", actorRole: "FACULTY", operation: "auth.login", targetType: "auth", targetID: "arjun.mehta@demo.example.edu", outcome: audit.OutcomeSuccess, hoursAgo: 280, metadata: map[string]any{"method": "password"}},
		{actorKey: "fac_priya", actorRole: "FACULTY", operation: "teaching_session.create", targetType: "teaching_session", targetID: "multi-head-attention", outcome: audit.OutcomeSuccess, hoursAgo: 168, metadata: map[string]any{"group_count": 2}},
		{actorKey: "fac_priya", actorRole: "FACULTY", operation: "teaching_session.end", targetType: "teaching_session", targetID: "multi-head-attention", outcome: audit.OutcomeSuccess, hoursAgo: 166, metadata: map[string]any{"duration_min": 120}},
		{actorKey: "guest_kiran", actorRole: "GUEST_INSTRUCTOR", operation: "file_object.complete", targetType: "file_object", targetID: "echo_latency.csv", outcome: audit.OutcomeSuccess, hoursAgo: 215, metadata: map[string]any{"content_type": "text/csv", "sha256_verified": true}},
		{actorKey: "guest_rohan", actorRole: "GUEST_INSTRUCTOR", operation: "file_object.presign", targetType: "file_object", targetID: "macro-sheet.xlsm", outcome: audit.OutcomeFailure, hoursAgo: 190, metadata: map[string]any{"error_code": "PROHIBITED_EXTENSION"}},
		{actorKey: "fac_vikram", actorRole: "FACULTY", operation: "teaching_session.create", targetType: "teaching_session", targetID: "virtual-memory-tlb", outcome: audit.OutcomeSuccess, hoursAgo: 290, metadata: map[string]any{"group_type": "ACADEMIC"}},
		{actorKey: "fac_arjun", actorRole: "FACULTY", operation: "teaching_session.create", targetType: "teaching_session", targetID: "raft-consensus", outcome: audit.OutcomeSuccess, hoursAgo: 98, metadata: map[string]any{"subject_code": "303105310"}},
		{actorKey: "fac_arjun", actorRole: "FACULTY", operation: "file_object.complete", targetType: "file_object", targetID: "raft-consensus-notes.pdf", outcome: audit.OutcomeSuccess, hoursAgo: 97, metadata: map[string]any{"content_type": "application/pdf"}},
		{actorKey: "dual_aditya", actorRole: "GUEST_INSTRUCTOR", operation: "teaching_session.create", targetType: "teaching_session", targetID: "tarjan-scc", outcome: audit.OutcomeSuccess, hoursAgo: 912, metadata: map[string]any{"active_role": "GUEST_INSTRUCTOR"}},
		{actorKey: "stu_aarav", actorRole: "STUDENT", operation: "auth.login", targetType: "auth", targetID: "2403031050001@demo.example.edu", outcome: audit.OutcomeSuccess, hoursAgo: 72, metadata: map[string]any{"method": "password"}},
		{actorKey: "stu_kabir", actorRole: "STUDENT", operation: "file_object.download", targetType: "file_object", targetID: "raft-consensus-notes.pdf", outcome: audit.OutcomeFailure, hoursAgo: 60, metadata: map[string]any{"error_code": "FORBIDDEN_TENURE"}},
		{actorKey: "mgmt_coord", actorRole: "MANAGEMENT", operation: "sub_batch.switch", targetType: "academic_sub_batch", targetID: "stu_kabir:A1->A2", outcome: audit.OutcomeSuccess, hoursAgo: 48, metadata: map[string]any{"from": "A1", "to": "A2"}},
		{actorKey: "mgmt_coord", actorRole: "MANAGEMENT", operation: "sub_batch.switch", targetType: "academic_sub_batch", targetID: "stu_tanvi:B1->B2", outcome: audit.OutcomeSuccess, hoursAgo: 36, metadata: map[string]any{"from": "B1", "to": "B2"}},
		{actorKey: "SYSTEM", actorRole: "SYSTEM", operation: "storage.orphan_sweep", targetType: "file_object", targetID: "maintenance-gc", outcome: audit.OutcomeSuccess, hoursAgo: 24, metadata: map[string]any{"removed_pending": 0, "swept_orphans": 0}},
		{actorKey: "SYSTEM", actorRole: "SYSTEM", operation: "session.auto_lock_check", targetType: "teaching_session", targetID: "lifecycle-24h-window", outcome: audit.OutcomeSuccess, hoursAgo: 12, metadata: map[string]any{"sessions_seeded": c.sessions, "locked_count": 17}},
		{actorKey: "fac_ananya", actorRole: "FACULTY", operation: "teaching_session.end", targetType: "teaching_session", targetID: "upi-settlement-rails", outcome: audit.OutcomeSuccess, hoursAgo: 8, metadata: map[string]any{"subject_code": "402101201"}},
		{actorKey: "fac_arjun", actorRole: "FACULTY", operation: "teaching_session.create", targetType: "teaching_session", targetID: "lecture-12-combined", outcome: audit.OutcomeSuccess, hoursAgo: 1, metadata: map[string]any{"groups": []string{"eng_aiml_s4_a", "sci_cse_s4_a"}}},
		{actorKey: "fac_arjun", actorRole: "FACULTY", operation: "file_object.complete", targetType: "file_object", targetID: "lecture-12-heaps-priority-queues.pdf", outcome: audit.OutcomeSuccess, hoursAgo: 1, metadata: map[string]any{"pages": 3, "sha256_verified": true}},
		{actorKey: "guest_rohan", actorRole: "GUEST_INSTRUCTOR", operation: "teaching_session.create", targetType: "teaching_session", targetID: "system-design-drill", outcome: audit.OutcomeSuccess, hoursAgo: 1, metadata: map[string]any{"group_type": "SPECIAL"}},
		{actorKey: "admin_registrar", actorRole: "ADMIN", operation: "attendance.status.create", targetType: "attendance_status", targetID: "LATE", outcome: audit.OutcomeSuccess, hoursAgo: 140, metadata: map[string]any{"code": "LATE", "tone": "warning", "display_order": 30}},
		{actorKey: "admin_registrar", actorRole: "ADMIN", operation: "attendance.status.create", targetType: "attendance_status", targetID: "UNMARKED", outcome: audit.OutcomeFailure, hoursAgo: 138, metadata: map[string]any{"error_code": "BAD_REQUEST", "reason": "reserved_status_code"}},
		{actorKey: "admin_registrar", actorRole: "ADMIN", operation: "attendance.status.update", targetType: "attendance_status", targetID: "EXCUSED_LEGACY", outcome: audit.OutcomeSuccess, hoursAgo: 70, metadata: map[string]any{"is_active": false}},
		{actorKey: "fac_arjun", actorRole: "FACULTY", operation: "attendance.record.save", targetType: "teaching_session", targetID: "raft-consensus", outcome: audit.OutcomeFailure, hoursAgo: 40, metadata: map[string]any{"error_code": "SESSION_LOCKED"}},
		{actorRole: "ADMIN", operation: "attendance.record.override", targetType: "teaching_session", targetID: "raft-consensus", outcome: audit.OutcomeSuccess, hoursAgo: 38, metadata: map[string]any{"override_reason": "Verified late medical certificate submitted to academic office", "saved_count": 3}},
		{actorKey: "fac_arjun", actorRole: "FACULTY", operation: "attendance.record.save", targetType: "teaching_session", targetID: "lecture-12-combined", outcome: audit.OutcomeSuccess, hoursAgo: 1, metadata: map[string]any{"saved_count": 14, "state": "TAKEN"}},
	}
}

func (d *seedDeps) ensureAuditLogs(
	ctx context.Context,
	admin auth.SessionPrincipal,
	people map[string]person.PersonSummary,
	counts seedCounts,
) (int, error) {
	existing, err := d.auditRec.List(ctx, audit.ListFilter{Limit: 10})
	if err != nil {
		return 0, fmt.Errorf("check audit logs: %w", err)
	}
	specs := buildAuditSeedSpecs(counts)
	if existing.Total >= int64(len(specs)) {
		return int(existing.Total), nil
	}

	now := time.Now().UTC()
	for i, spec := range specs {
		actorID, actorName, actorEmail := resolveAuditActor(spec.actorKey, admin, people)
		metaBytes, err := json.Marshal(spec.metadata)
		if err != nil {
			return 0, fmt.Errorf("marshal audit metadata %s: %w", spec.operation, err)
		}
		var pgActorID pgtype.UUID
		if actorID != nil {
			pgActorID = pgutil.UUID(*actorID)
		}
		createdAt := now.Add(-time.Duration(spec.hoursAgo) * time.Hour)
		reqID := fmt.Sprintf("seed-%03d-%s", i+1, spec.operation)
		if _, err := d.pool.Exec(
			ctx,
			`INSERT INTO audit_logs (
				actor_id, actor_name, actor_email, actor_active_role,
				operation, target_type, target_id, outcome, metadata, request_id, created_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb, $10, $11)`,
			pgActorID,
			actorName,
			actorEmail,
			spec.actorRole,
			spec.operation,
			spec.targetType,
			spec.targetID,
			spec.outcome,
			string(metaBytes),
			reqID,
			pgtype.Timestamptz{Time: createdAt, Valid: true},
		); err != nil {
			return 0, fmt.Errorf("insert audit log %s: %w", spec.operation, err)
		}
	}
	return len(specs), nil
}

func resolveAuditActor(actorKey string, admin auth.SessionPrincipal, people map[string]person.PersonSummary) (*uuid.UUID, string, string) {
	switch actorKey {
	case "":
		id := admin.PersonID
		return &id, admin.Name, admin.Email
	case "SYSTEM":
		return nil, "System", "system@elearning.local"
	case "ANONYMOUS":
		return nil, "Anonymous", ""
	default:
		p := people[actorKey]
		id := p.ID
		return &id, p.Name, p.Email
	}
}

func printSummary(admin person.PersonSummary, port int, c seedCounts, usedDevDefault bool) {
	seedPasswordNote := "password: redacted; from SEED_PASSWORD/--password-stdin"
	if usedDevDefault {
		seedPasswordNote = fmt.Sprintf("password: %s (local dev default)", defaultSeedPassword)
	}
	fmt.Printf("Seed complete:\n")
	fmt.Printf("  People:          %d (+ bootstrap admin %s)\n", c.people, admin.Email)
	fmt.Printf("  Academic groups: %d (%d sub-batches)\n", c.groups, c.subBatches)
	fmt.Printf("  Special groups:  %d (OPEN, CLOSED, NOT_STARTED)\n", c.specialGroups)
	fmt.Printf("  Subjects:        %d (incl. 2 unmapped)\n", c.subjects)
	fmt.Printf("  Sessions:        %d (LIVE, ENDED, LOCKED)\n", c.sessions)
	fmt.Printf("  Attendance:      %d statuses, %d taken sessions (%d student marks)\n", c.attendanceStatuses, c.attendanceTaken, c.attendanceMarks)
	fmt.Printf("  Audit logs:      %d (SUCCESS + FAILURE across 7 roles)\n", c.auditLogs)
	fmt.Printf("\nSign in with password at http://127.0.0.1:%d/login:\n", port)
	fmt.Printf("  ADMIN:            %s  (password: redacted; from BOOTSTRAP_ADMIN_PASSWORD)\n", admin.Email)
	fmt.Printf("\nSeeded role accounts (%s):\n", seedPasswordNote)
	fmt.Printf("  ADMIN+MANAGEMENT: kavita.deshmukh@demo.example.edu\n")
	fmt.Printf("  MANAGEMENT:       rajesh.nair@demo.example.edu\n")
	fmt.Printf("  FACULTY+MGMT:     meenakshi.rao@demo.example.edu\n")
	fmt.Printf("  FACULTY:          arjun.mehta@demo.example.edu\n")
	fmt.Printf("  GUEST_INSTRUCTOR: rohan.kapoor@demo.example.edu\n")
	fmt.Printf("  DUAL (STU+GUEST): aditya.rao@demo.example.edu\n")
	fmt.Printf("  STUDENT (switch): 2403031050003@demo.example.edu (A1 -> A2 48h ago)\n")
	fmt.Printf("  STUDENT:          2403031050001@demo.example.edu\n")
	fmt.Printf("  UNPLACED STUDENT: 2603031050001@demo.example.edu\n")
}
