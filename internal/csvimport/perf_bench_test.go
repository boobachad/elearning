//go:build perf

package csvimport_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/csvimport"
	"github.com/boobachad/elearning/migrations"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

const (
	csvPerfTemplateDB = "elearn_csv_perf_template"
	csvPerfAdminDB    = "postgres"
)

type csvPerfCluster struct {
	ctr          *postgres.PostgresContainer
	adminConnStr string
	adminURL     *url.URL
	levels       []academic.HierarchyLevel
	openGroups   []map[string]*string
}

var (
	csvClusterOnce sync.Once
	csvClusterInst *csvPerfCluster
	csvClusterErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if csvClusterInst != nil && csvClusterInst.ctr != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := csvClusterInst.ctr.Terminate(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "terminate csv perf postgres container: %v\n", err)
		}
		cancel()
	}
	os.Exit(code)
}

func ensureCSVPerfCluster(tb testing.TB) *csvPerfCluster {
	tb.Helper()
	csvClusterOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()

		ctr, err := postgres.Run(
			ctx,
			"postgres:17-alpine",
			postgres.WithDatabase(csvPerfAdminDB),
			postgres.WithUsername("postgres"),
			postgres.WithPassword("postgres"),
			postgres.BasicWaitStrategies(),
			testcontainers.WithHostConfigModifier(func(hc *container.HostConfig) {
				hc.NanoCPUs = 2_000_000_000
				hc.Memory = 1024 * 1024 * 1024
			}),
			testcontainers.WithCmdArgs(
				"-c", "shared_buffers=256MB",
				"-c", "work_mem=4MB",
				"-c", "random_page_cost=1.1",
				"-c", "shared_preload_libraries=pg_stat_statements",
			),
		)
		if err != nil {
			csvClusterErr = fmt.Errorf("start constrained postgres:17-alpine container: %w", err)
			return
		}

		adminConnStr, err := ctr.ConnectionString(ctx, "sslmode=disable")
		if err != nil {
			csvClusterErr = fmt.Errorf("get postgres connection string: %w", err)
			return
		}
		parsedURL, err := url.Parse(adminConnStr)
		if err != nil {
			csvClusterErr = fmt.Errorf("parse postgres connection string: %w", err)
			return
		}

		inst := &csvPerfCluster{
			ctr:          ctr,
			adminConnStr: adminConnStr,
			adminURL:     parsedURL,
		}
		if err := inst.initTemplateDB(ctx); err != nil {
			csvClusterErr = err
			return
		}
		csvClusterInst = inst
	})
	if csvClusterErr != nil {
		tb.Fatalf("ensureCSVPerfCluster: %v", csvClusterErr)
	}
	return csvClusterInst
}

func (c *csvPerfCluster) dbURL(dbName string) string {
	u := *c.adminURL
	u.Path = "/" + dbName
	return u.String()
}

func (c *csvPerfCluster) initTemplateDB(ctx context.Context) error {
	adminPool, err := pgxpool.New(ctx, c.adminConnStr)
	if err != nil {
		return fmt.Errorf("connect admin pool: %w", err)
	}
	defer adminPool.Close()

	if _, err := adminPool.Exec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", csvPerfTemplateDB)); err != nil {
		return fmt.Errorf("drop stale csv template db: %w", err)
	}
	if _, err := adminPool.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s", csvPerfTemplateDB)); err != nil {
		return fmt.Errorf("create csv template db: %w", err)
	}

	tplConnStr := c.dbURL(csvPerfTemplateDB)
	if err := migrations.Up(ctx, tplConnStr); err != nil {
		return fmt.Errorf("migrate csv template db: %w", err)
	}

	tplPool, err := pgxpool.New(ctx, tplConnStr)
	if err != nil {
		return fmt.Errorf("connect csv template pool: %w", err)
	}
	if _, err := tplPool.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS pg_stat_statements"); err != nil {
		tplPool.Close()
		return fmt.Errorf("create pg_stat_statements: %w", err)
	}

	levels, openGroups, err := seedCSVScaleFixture(ctx, tplPool)
	if err != nil {
		tplPool.Close()
		return fmt.Errorf("seed csv scale fixture: %w", err)
	}
	if _, err := tplPool.Exec(ctx, "VACUUM ANALYZE"); err != nil {
		tplPool.Close()
		return fmt.Errorf("vacuum analyze csv template db: %w", err)
	}
	tplPool.Close()

	c.levels = levels
	c.openGroups = openGroups
	return nil
}

func (c *csvPerfCluster) cloneDatabase(tb testing.TB, suffix string) *pgxpool.Pool {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	dbName := fmt.Sprintf("csv_perf_%s_%d", suffix, time.Now().UnixNano())
	adminPool, err := pgxpool.New(ctx, c.adminConnStr)
	if err != nil {
		tb.Fatalf("connect admin pool for clone: %v", err)
	}
	defer adminPool.Close()

	if _, err := adminPool.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s WITH TEMPLATE %s", dbName, csvPerfTemplateDB)); err != nil {
		tb.Fatalf("clone database %s: %v", dbName, err)
	}

	poolCfg, err := pgxpool.ParseConfig(c.dbURL(dbName))
	if err != nil {
		tb.Fatalf("parse clone pool config: %v", err)
	}
	poolCfg.MaxConns = 16
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		tb.Fatalf("connect cloned pool %s: %v", dbName, err)
	}

	tb.Cleanup(func() {
		pool.Close()
		dropCtx, dropCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer dropCancel()
		ap, aErr := pgxpool.New(dropCtx, c.adminConnStr)
		if aErr != nil {
			tb.Logf("cleanup admin pool %s: %v", dbName, aErr)
			return
		}
		defer ap.Close()
		if _, dErr := ap.Exec(dropCtx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", dbName)); dErr != nil {
			tb.Logf("drop cloned database %s: %v", dbName, dErr)
		}
	})
	return pool
}

func deterministicCSVUUID(tag string, idx int) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("elearn-csv-scale-fixture:%s:%d", tag, idx)))
}

type seededCSVGroup struct {
	id            uuid.UUID
	tiers         map[string]*string
	lifecycle     string
	effectiveFrom time.Time
	effectiveTo   *time.Time
}

func seedCSVScaleFixture(ctx context.Context, pool *pgxpool.Pool) ([]academic.HierarchyLevel, []map[string]*string, error) {
	acadSvc := academic.NewService(pool, time.UTC)
	cfg, err := acadSvc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "degree", Label: "Degree", IsRequired: true},
		{Position: 3, Key: "branch", Label: "Branch", IsRequired: false},
		{Position: 4, Key: "specialization", Label: "Specialization", IsRequired: false},
		{Position: 5, Key: "batch", Label: "Batch", IsRequired: true},
		{Position: 6, Key: "semester", Label: "Semester", IsRequired: false},
		{Position: 7, Key: "division", Label: "Division", IsRequired: false},
	})
	if err != nil {
		return nil, nil, fmt.Errorf("put hierarchy: %w", err)
	}

	today := academic.NormalizeDate(time.Now().UTC())
	groups := generateCSVScaleGroups(cfg.Levels, today)

	groupRows := make([][]any, 0, len(groups))
	openGroupIDs := make([]uuid.UUID, 0, 800)
	openGroupTiers := make([]map[string]*string, 0, 800)
	closedGroupIDs := make([]uuid.UUID, 0, 4000)

	for i, g := range groups {
		tiersDisplay, tiersLower, canonicalKey, buildErr := academic.BuildAcademicGroupTiers(cfg.Levels, g.tiers)
		if buildErr != nil {
			return nil, nil, fmt.Errorf("build group %d tiers: %w", i, buildErr)
		}
		tiersBytes, mErr := json.Marshal(tiersDisplay)
		if mErr != nil {
			return nil, nil, fmt.Errorf("marshal tiers: %w", mErr)
		}
		tiersLowerBytes, mErr := json.Marshal(tiersLower)
		if mErr != nil {
			return nil, nil, fmt.Errorf("marshal tiers_lower: %w", mErr)
		}
		anchorID := fmt.Sprintf("cf%06x", i+1)
		groupRows = append(groupRows, []any{
			g.id,
			anchorID,
			canonicalKey,
			tiersBytes,
			tiersLowerBytes,
			g.effectiveFrom,
			g.effectiveTo,
		})
		switch g.lifecycle {
		case academic.LifecycleOpen:
			openGroupIDs = append(openGroupIDs, g.id)
			openGroupTiers = append(openGroupTiers, g.tiers)
		case academic.LifecycleClosed:
			closedGroupIDs = append(closedGroupIDs, g.id)
		}
	}

	if _, err := pool.CopyFrom(
		ctx,
		pgx.Identifier{"academic_groups"},
		[]string{"id", "anchor_id", "canonical_key", "tiers", "tiers_lower", "effective_from", "effective_to"},
		pgx.CopyFromRows(groupRows),
	); err != nil {
		return nil, nil, fmt.Errorf("copy academic_groups: %w", err)
	}

	const (
		activeStudents   = 9500
		activeFaculty    = 450
		activeGuests     = 50
		deactivatedUsers = 1000
		totalPersons     = activeStudents + activeFaculty + activeGuests + deactivatedUsers
	)

	personRows := make([][]any, 0, totalPersons)
	studentAffilRows := make([][]any, 0, activeStudents+deactivatedUsers)
	employeeAffilRows := make([][]any, 0, activeFaculty+activeGuests)
	roleRows := make([][]any, 0, totalPersons)
	activeStudentIDs := make([]uuid.UUID, 0, activeStudents)

	for i := 0; i < totalPersons; i++ {
		pid := deterministicCSVUUID("person", i)
		switch {
		case i < activeStudents:
			personRows = append(personRows, []any{pid, fmt.Sprintf("Student %05d", i), fmt.Sprintf("student.%05d@scale.edu", i), fmt.Sprintf("+91-98000%05d", i), "ACTIVE"})
			studentAffilRows = append(studentAffilRows, []any{pid, fmt.Sprintf("ENR2025%05d", i)})
			roleRows = append(roleRows, []any{pid, string(auth.RoleStudent)})
			activeStudentIDs = append(activeStudentIDs, pid)
		case i < activeStudents+activeFaculty:
			idx := i - activeStudents
			personRows = append(personRows, []any{pid, fmt.Sprintf("Faculty %04d", idx), fmt.Sprintf("faculty.%04d@scale.edu", idx), fmt.Sprintf("+91-97000%05d", idx), "ACTIVE"})
			employeeAffilRows = append(employeeAffilRows, []any{pid, fmt.Sprintf("FAC%05d", idx)})
			roleRows = append(roleRows, []any{pid, string(auth.RoleFaculty)})
		case i < activeStudents+activeFaculty+activeGuests:
			idx := i - activeStudents - activeFaculty
			personRows = append(personRows, []any{pid, fmt.Sprintf("Guest Instructor %03d", idx), fmt.Sprintf("guest.%03d@scale.edu", idx), fmt.Sprintf("+91-96000%05d", idx), "ACTIVE"})
			employeeAffilRows = append(employeeAffilRows, []any{pid, fmt.Sprintf("GST%05d", idx)})
			roleRows = append(roleRows, []any{pid, string(auth.RoleGuestInstructor)})
		default:
			idx := i - activeStudents - activeFaculty - activeGuests
			personRows = append(personRows, []any{pid, fmt.Sprintf("Deactivated Student %04d", idx), fmt.Sprintf("deactivated.%04d@scale.edu", idx), nil, "DEACTIVATED"})
			studentAffilRows = append(studentAffilRows, []any{pid, fmt.Sprintf("ENR2018%05d", idx)})
			roleRows = append(roleRows, []any{pid, string(auth.RoleStudent)})
		}
	}

	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"persons"}, []string{"id", "name", "email", "phone", "account_status"}, pgx.CopyFromRows(personRows)); err != nil {
		return nil, nil, fmt.Errorf("copy persons: %w", err)
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"student_affiliations"}, []string{"person_id", "enrollment_number"}, pgx.CopyFromRows(studentAffilRows)); err != nil {
		return nil, nil, fmt.Errorf("copy student_affiliations: %w", err)
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"employee_affiliations"}, []string{"person_id", "employee_id"}, pgx.CopyFromRows(employeeAffilRows)); err != nil {
		return nil, nil, fmt.Errorf("copy employee_affiliations: %w", err)
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"person_roles"}, []string{"person_id", "role"}, pgx.CopyFromRows(roleRows)); err != nil {
		return nil, nil, fmt.Errorf("copy person_roles: %w", err)
	}

	membershipRows := make([][]any, 0, 25000)
	activeStart := today.AddDate(0, -3, 0)
	hist1Start := today.AddDate(-3, 0, 0)
	hist1End := today.AddDate(-2, 0, 0)
	hist2Start := today.AddDate(-2, 0, 0)
	hist2End := today.AddDate(-1, 0, 0)

	for i, sid := range activeStudentIDs {
		membershipRows = append(membershipRows, []any{
			deterministicCSVUUID("membership-active", i),
			openGroupIDs[i%len(openGroupIDs)],
			sid,
			activeStart,
			nil,
		})
	}
	closedCount := 0
	for i := 0; i < activeStudents && closedCount < 15500; i++ {
		sid := activeStudentIDs[i]
		membershipRows = append(membershipRows, []any{
			deterministicCSVUUID("membership-hist1", i),
			closedGroupIDs[(i*7)%len(closedGroupIDs)],
			sid,
			hist1Start,
			hist1End,
		})
		closedCount++
		if closedCount < 15500 && i < 6000 {
			membershipRows = append(membershipRows, []any{
				deterministicCSVUUID("membership-hist2", i),
				closedGroupIDs[(i*13+1)%len(closedGroupIDs)],
				sid,
				hist2Start,
				hist2End,
			})
			closedCount++
		}
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"academic_group_memberships"}, []string{"id", "academic_group_id", "student_id", "started_at", "ended_at"}, pgx.CopyFromRows(membershipRows)); err != nil {
		return nil, nil, fmt.Errorf("copy academic_group_memberships: %w", err)
	}

	subjectRows := make([][]any, 0, 400)
	subjectMapRows := make([][]any, 0, 20000)
	for s := 0; s < 400; s++ {
		subID := deterministicCSVUUID("subject", s)
		subjectRows = append(subjectRows, []any{subID, fmt.Sprintf("SUBJ%04d", s+1), fmt.Sprintf("Academic Subject %04d", s+1)})
		for g := 0; g < 50; g++ {
			grp := groups[(s*50+g)%len(groups)]
			subjectMapRows = append(subjectMapRows, []any{subID, grp.id})
		}
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"subjects"}, []string{"id", "subject_code", "name"}, pgx.CopyFromRows(subjectRows)); err != nil {
		return nil, nil, fmt.Errorf("copy subjects: %w", err)
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"subject_academic_groups"}, []string{"subject_id", "academic_group_id"}, pgx.CopyFromRows(subjectMapRows)); err != nil {
		return nil, nil, fmt.Errorf("copy subject_academic_groups: %w", err)
	}

	return cfg.Levels, slices.Clone(openGroupTiers[:20]), nil
}

func generateCSVScaleGroups(levels []academic.HierarchyLevel, today time.Time) []seededCSVGroup {
	colleges := []string{"LIT", "SOE", "SOM", "SOL", "SOC"}
	btechBranches := []string{"CSE", "ECE", "ME", "CE"}
	btechSpecs := []string{"AI & ML", "Data Science", "Cyber Security", "Cloud Systems", "Core"}
	mbaSpecs := []string{"Finance", "Marketing", "Operations", "Analytics", "HR"}
	phdBranches := []string{"Computer Science", "AI & ML", "Applied Math", "Economics", "Physics"}
	divisions := []string{"A", "B", "C", "D"}
	sems := []string{"S1", "S2", "S3", "S4", "S5", "S6", "S7", "S8"}

	seenKeys := make(map[string]struct{}, 5000)
	out := make([]seededCSVGroup, 0, 5000)
	sp := func(v string) *string { return &v }

	addGroup := func(tiers map[string]*string, lifecycle string, effFrom time.Time, effTo *time.Time) {
		_, _, key, err := academic.BuildAcademicGroupTiers(levels, tiers)
		if err != nil {
			return
		}
		if _, exists := seenKeys[key]; exists {
			return
		}
		seenKeys[key] = struct{}{}
		idx := len(out)
		out = append(out, seededCSVGroup{
			id:            deterministicCSVUUID("group", idx),
			tiers:         tiers,
			lifecycle:     lifecycle,
			effectiveFrom: effFrom,
			effectiveTo:   effTo,
		})
	}

	openStart := today.AddDate(0, -2, 0)
	openEnd := today.AddDate(0, 6, 0)
	for seq := 0; len(out) < 800; seq++ {
		col := colleges[seq%len(colleges)]
		var tiers map[string]*string
		switch seq % 4 {
		case 0:
			br := btechBranches[(seq/4)%len(btechBranches)]
			spec := btechSpecs[(seq/16)%len(btechSpecs)]
			batch := fmt.Sprintf("%d", 2024+((seq/80)%2))
			sem := sems[(seq/160)%4]
			div := fmt.Sprintf("%s%d", divisions[(seq/640)%len(divisions)], (seq/640)+1)
			tiers = map[string]*string{"college": sp(col), "degree": sp("B.Tech"), "branch": sp(br), "specialization": sp(spec), "batch": sp(batch), "semester": sp(sem), "division": sp(div)}
		case 1:
			batch := fmt.Sprintf("%d", 2024+((seq/20)%2))
			sem := sems[(seq/40)%6]
			div := fmt.Sprintf("%s%d", divisions[seq%len(divisions)], (seq/160)+1)
			tiers = map[string]*string{"college": sp(col), "degree": sp("BCA"), "batch": sp(batch), "semester": sp(sem), "division": sp(div)}
		case 2:
			spec := mbaSpecs[(seq/4)%len(mbaSpecs)]
			batch := fmt.Sprintf("%d", 2024+((seq/20)%4))
			sem := sems[(seq/80)%4]
			tiers = map[string]*string{"college": sp(col), "degree": sp("MBA"), "specialization": sp(spec), "batch": sp(batch), "semester": sp(sem)}
		default:
			br := phdBranches[(seq/4)%len(phdBranches)]
			batch := fmt.Sprintf("%d", 2020+((seq/20)%6))
			tiers = map[string]*string{"college": sp(col), "degree": sp("PhD"), "branch": sp(br), "batch": sp(batch)}
		}
		var effTo *time.Time
		if seq%2 == 0 {
			effTo = &openEnd
		}
		addGroup(tiers, academic.LifecycleOpen, openStart, effTo)
	}

	for seq := 0; len(out) < 4800; seq++ {
		histYearOffset := (seq % 5) + 1
		effFrom := today.AddDate(-histYearOffset, -6, 0)
		effTo := today.AddDate(-histYearOffset, -1, 0)
		col := colleges[seq%len(colleges)]
		batchYear := fmt.Sprintf("%d", today.Year()-histYearOffset)

		var tiers map[string]*string
		switch seq % 4 {
		case 0:
			br := btechBranches[(seq/5)%len(btechBranches)]
			spec := btechSpecs[(seq/20)%len(btechSpecs)]
			sem := sems[(seq/100)%len(sems)]
			div := fmt.Sprintf("D%d", (seq/800)+1)
			tiers = map[string]*string{"college": sp(col), "degree": sp("B.Tech"), "branch": sp(br), "specialization": sp(spec), "batch": sp(batchYear), "semester": sp(sem), "division": sp(div)}
		case 1:
			sem := sems[(seq/5)%len(sems)]
			div := fmt.Sprintf("B%d", (seq/40)+1)
			tiers = map[string]*string{"college": sp(col), "degree": sp("BCA"), "batch": sp(batchYear), "semester": sp(sem), "division": sp(div)}
		case 2:
			spec := mbaSpecs[(seq/5)%len(mbaSpecs)]
			sem := sems[(seq/25)%len(sems)]
			batchTag := fmt.Sprintf("%s-T%d", batchYear, (seq/200)+1)
			tiers = map[string]*string{"college": sp(col), "degree": sp("MBA"), "specialization": sp(spec), "batch": sp(batchTag), "semester": sp(sem)}
		default:
			br := phdBranches[(seq/5)%len(phdBranches)]
			cohortTag := fmt.Sprintf("%s-R%d", batchYear, (seq/25)+1)
			tiers = map[string]*string{"college": sp(col), "degree": sp("PhD"), "branch": sp(br), "batch": sp(cohortTag)}
		}
		addGroup(tiers, academic.LifecycleClosed, effFrom, &effTo)
	}

	nsFrom := today.AddDate(0, 1, 0)
	nsTo := today.AddDate(0, 7, 0)
	for seq := 0; len(out) < 5000; seq++ {
		col := colleges[seq%len(colleges)]
		br := btechBranches[(seq/5)%len(btechBranches)]
		spec := btechSpecs[(seq/20)%len(btechSpecs)]
		batch := fmt.Sprintf("%d-NS%d", today.Year()+1, (seq/100)+1)
		div := fmt.Sprintf("N%d", (seq%5)+1)
		tiers := map[string]*string{"college": sp(col), "degree": sp("B.Tech"), "branch": sp(br), "specialization": sp(spec), "batch": sp(batch), "semester": sp("S1"), "division": sp(div)}
		addGroup(tiers, academic.LifecycleNotStarted, nsFrom, &nsTo)
	}
	return out
}

func generateOnboard3000CSV(tb testing.TB, levels []academic.HierarchyLevel, existingOpen []map[string]*string) string {
	tb.Helper()
	if len(existingOpen) < 20 {
		tb.Fatalf("expected at least 20 existing open cohorts, got %d", len(existingOpen))
	}

	sp := func(v string) *string { return &v }
	cohorts := make([]map[string]*string, 0, 30)
	cohorts = append(cohorts, existingOpen[:20]...)
	for i := 0; i < 10; i++ {
		cohorts = append(cohorts, map[string]*string{
			"college":        sp("LIT"),
			"degree":         sp("B.Tech"),
			"branch":         sp("CSE"),
			"specialization": sp("AI & ML"),
			"batch":          sp(fmt.Sprintf("2026-ONB-%02d", i+1)),
			"semester":       sp("S1"),
			"division":       sp("A"),
		})
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	headers := make([]string, 0, len(levels)+7)
	headers = append(headers, "name", "email", "phone", "enrollment_number")
	for _, lvl := range levels {
		headers = append(headers, lvl.Key)
	}
	headers = append(headers, "started_at", "effective_from", "effective_to")
	if err := w.Write(headers); err != nil {
		tb.Fatalf("write csv header: %v", err)
	}

	today := academic.NormalizeDate(time.Now().UTC())
	startedAt := today.Format("2006-01-02")
	effFrom := today.AddDate(0, -1, 0).Format("2006-01-02")
	effTo := today.AddDate(0, 6, 0).Format("2006-01-02")

	tierVal := func(m map[string]*string, key string) string {
		if v := m[key]; v != nil {
			return *v
		}
		return ""
	}

	for i := 0; i < 3000; i++ {
		cohort := cohorts[i%len(cohorts)]
		name := fmt.Sprintf("Onboard Student %04d", i+1)
		email := fmt.Sprintf("onboard3k.%04d@scale.edu", i+1)
		phone := fmt.Sprintf("+91-99000%05d", i+1)
		enr := fmt.Sprintf("ENR3K%05d", i+1)
		collegeVal := tierVal(cohort, "college")

		// Inject 30 intentionally malformed/duplicate rows against existing cohorts (rows 2970..2999).
		if i >= 2970 {
			cohort = cohorts[i%20]
			collegeVal = tierVal(cohort, "college")
			badIdx := i - 2970
			switch {
			case badIdx < 10:
				email = fmt.Sprintf("not-an-email-%d", badIdx)
			case badIdx < 20:
				enr = fmt.Sprintf("ENR3K%05d", badIdx-10+1)
			default:
				collegeVal = ""
			}
		}

		rec := make([]string, 0, len(headers))
		rec = append(rec, name, email, phone, enr)
		for _, lvl := range levels {
			if lvl.Key == "college" {
				rec = append(rec, collegeVal)
			} else {
				rec = append(rec, tierVal(cohort, lvl.Key))
			}
		}
		rec = append(rec, startedAt, effFrom, effTo)
		if err := w.Write(rec); err != nil {
			tb.Fatalf("write csv row %d: %v", i, err)
		}
	}

	w.Flush()
	if err := w.Error(); err != nil {
		tb.Fatalf("flush onboard_3000.csv: %v", err)
	}
	return buf.String()
}

func findCSVRepoRoot() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("getwd: %w", err)
	}
	dir := wd
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("could not locate go.mod from %s", wd)
		}
		dir = parent
	}
}

func writeLockedCSVSectionLog(tb testing.TB, relPath, sectionKey, body string) {
	tb.Helper()
	root, err := findCSVRepoRoot()
	if err != nil {
		tb.Fatalf("findCSVRepoRoot: %v", err)
	}
	fullPath := filepath.Join(root, relPath)
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		tb.Fatalf("mkdir %s: %v", filepath.Dir(fullPath), err)
	}

	f, err := os.OpenFile(fullPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		tb.Fatalf("open log %s: %v", fullPath, err)
	}
	defer func() {
		if closeErr := f.Close(); closeErr != nil {
			tb.Fatalf("close log %s: %v", fullPath, closeErr)
		}
	}()

	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		tb.Fatalf("flock %s: %v", fullPath, err)
	}
	defer func() {
		if unlockErr := syscall.Flock(int(f.Fd()), syscall.LOCK_UN); unlockErr != nil {
			tb.Fatalf("funlock %s: %v", fullPath, unlockErr)
		}
	}()

	existingBytes, err := os.ReadFile(fullPath)
	if err != nil {
		tb.Fatalf("read log %s: %v", fullPath, err)
	}

	startMarker := fmt.Sprintf("<!-- BEGIN %s -->", sectionKey)
	endMarker := fmt.Sprintf("<!-- END %s -->", sectionKey)
	newSection := startMarker + "\n" + strings.TrimSpace(body) + "\n" + endMarker

	existing := string(existingBytes)
	var updated string
	if startIdx := strings.Index(existing, startMarker); startIdx >= 0 {
		if endIdx := strings.Index(existing[startIdx:], endMarker); endIdx >= 0 {
			endAbs := startIdx + endIdx + len(endMarker)
			updated = existing[:startIdx] + newSection + existing[endAbs:]
		} else {
			updated = existing + "\n" + newSection + "\n"
		}
	} else if strings.TrimSpace(existing) == "" {
		updated = "# Empirical Step 0 Baseline Log (Constrained PG 17: 2 vCPU, 1 GiB RAM)\n\n" + newSection + "\n"
	} else {
		updated = strings.TrimRight(existing, "\n") + "\n\n" + newSection + "\n"
	}

	if err := f.Truncate(0); err != nil {
		tb.Fatalf("truncate %s: %v", fullPath, err)
	}
	if _, err := f.Seek(0, 0); err != nil {
		tb.Fatalf("seek %s: %v", fullPath, err)
	}
	if _, err := f.WriteString(updated); err != nil {
		tb.Fatalf("write %s: %v", fullPath, err)
	}
	if err := f.Sync(); err != nil {
		tb.Fatalf("sync %s: %v", fullPath, err)
	}
}

func resetCSVStatStatements(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, "SELECT pg_stat_statements_reset()")
	return err
}

func sumCSVStatCalls(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	var total int64
	err := pool.QueryRow(ctx, `
		SELECT COALESCE(sum(calls), 0)::bigint
		FROM pg_stat_statements
		WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())
		  AND query NOT LIKE '%pg_stat_statements%'
	`).Scan(&total)
	return total, err
}

func TestScaleBaseline(t *testing.T) {
	cluster := ensureCSVPerfCluster(t)
	pool := cluster.cloneDatabase(t, "baseline")
	ctx := context.Background()

	acadSvc := academic.NewService(pool, time.UTC)
	csvSvc := csvimport.NewService(pool, acadSvc, time.UTC)
	csvPayload := generateOnboard3000CSV(t, cluster.levels, cluster.openGroups)

	// Measure Preflight.
	runtime.GC()
	if err := resetCSVStatStatements(ctx, pool); err != nil {
		t.Fatalf("reset pg_stat_statements before Preflight: %v", err)
	}
	var preBefore, preAfter runtime.MemStats
	runtime.ReadMemStats(&preBefore)
	preStart := time.Now()
	preflightRes, err := csvSvc.Preflight(ctx, auth.RoleAdmin, csvimport.OpStudentOnboarding, csvPayload, nil, csvimport.ImportOptions{})
	preElapsed := time.Since(preStart)
	runtime.ReadMemStats(&preAfter)
	if err != nil {
		t.Fatalf("Preflight onboard_3000.csv: %v", err)
	}
	preCalls, err := sumCSVStatCalls(ctx, pool)
	if err != nil {
		t.Fatalf("sumCSVStatCalls Preflight: %v", err)
	}
	preJSON, err := json.Marshal(preflightRes)
	if err != nil {
		t.Fatalf("json.Marshal PreflightResult: %v", err)
	}

	if preflightRes.TotalRows != 3000 || preflightRes.ValidRows != 2970 || preflightRes.InvalidRows != 30 || len(preflightRes.AutoCreateGroups) != 10 {
		t.Fatalf("unexpected preflight counts: total=%d valid=%d invalid=%d auto_create=%d",
			preflightRes.TotalRows, preflightRes.ValidRows, preflightRes.InvalidRows, len(preflightRes.AutoCreateGroups))
	}

	// Measure Execute.
	runtime.GC()
	if err := resetCSVStatStatements(ctx, pool); err != nil {
		t.Fatalf("reset pg_stat_statements before Execute: %v", err)
	}
	var execBefore, execAfter runtime.MemStats
	runtime.ReadMemStats(&execBefore)
	execStart := time.Now()
	execRes, err := csvSvc.Execute(ctx, auth.RoleAdmin, csvimport.OpStudentOnboarding, csvPayload, nil, true, false, csvimport.ImportOptions{})
	execElapsed := time.Since(execStart)
	runtime.ReadMemStats(&execAfter)
	if err != nil {
		t.Fatalf("Execute onboard_3000.csv: %v", err)
	}
	execCalls, err := sumCSVStatCalls(ctx, pool)
	if err != nil {
		t.Fatalf("sumCSVStatCalls Execute: %v", err)
	}
	execJSON, err := json.Marshal(execRes)
	if err != nil {
		t.Fatalf("json.Marshal ExecuteResult: %v", err)
	}

	if execRes.TotalRows != 3000 || execRes.SucceededRows != 2970 || execRes.FailedRows != 30 || len(execRes.CreatedGroups) != 10 || execRes.ErrorCSV == nil {
		t.Fatalf("unexpected execute counts: total=%d succeeded=%d failed=%d created_groups=%d has_error_csv=%v",
			execRes.TotalRows, execRes.SucceededRows, execRes.FailedRows, len(execRes.CreatedGroups), execRes.ErrorCSV != nil)
	}

	preMS := float64(preElapsed.Microseconds()) / 1000.0
	execMS := float64(execElapsed.Microseconds()) / 1000.0
	preAllocMiB := float64(preAfter.TotalAlloc-preBefore.TotalAlloc) / (1024.0 * 1024.0)
	execAllocMiB := float64(execAfter.TotalAlloc-execBefore.TotalAlloc) / (1024.0 * 1024.0)

	var sb strings.Builder
	sb.WriteString("## [csvimport] Baseline Measurements (`onboard_3000.csv`)\n")
	fmt.Fprintf(&sb, "- Timestamp: %s\n", time.Now().UTC().Format(time.RFC3339))
	fmt.Fprintf(&sb, "- Payload: %d bytes (`3,000` rows, `30` cohorts [`10` auto-created], `30` invalid/duplicate)\n\n", len(csvPayload))
	sb.WriteString("| Operation | Rows (Valid/Invalid) | Elapsed (ms) | SQL Calls | TotalAlloc Delta (MiB) | Response JSON Bytes |\n")
	sb.WriteString("| :--- | :--- | ---: | ---: | ---: | ---: |\n")
	preLine := fmt.Sprintf("| `Preflight(onboard_3000.csv)` | %d / %d (10 auto-create) | %.2f | %d | %.2f | %d |",
		preflightRes.ValidRows, preflightRes.InvalidRows, preMS, preCalls, preAllocMiB, len(preJSON))
	execLine := fmt.Sprintf("| `Execute(onboard_3000.csv, confirm=true)` | %d / %d (10 created) | %.2f | %d | %.2f | %d |",
		execRes.SucceededRows, execRes.FailedRows, execMS, execCalls, execAllocMiB, len(execJSON))
	sb.WriteString(preLine + "\n" + execLine + "\n")
	t.Log(preLine)
	t.Log(execLine)

	writeLockedCSVSectionLog(t, ".scratch/academic-taxonomy-onboarding-v2/baseline-before.log", "csvimport", sb.String())
}

type csvStatMetrics struct {
	totalCalls        int64
	savepointCalls    int64
	advisoryLockCalls int64
}

func queryCSVStatMetrics(ctx context.Context, pool *pgxpool.Pool) (csvStatMetrics, error) {
	var m csvStatMetrics
	err := pool.QueryRow(ctx, `
		SELECT
			COALESCE(sum(calls), 0)::bigint,
			COALESCE(sum(calls) FILTER (WHERE upper(query) LIKE '%SAVEPOINT%'), 0)::bigint,
			COALESCE(sum(calls) FILTER (WHERE query LIKE '%pg_advisory_xact_lock%'), 0)::bigint
		FROM pg_stat_statements
		WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())
		  AND query NOT LIKE '%pg_stat_statements%'
	`).Scan(&m.totalCalls, &m.savepointCalls, &m.advisoryLockCalls)
	return m, err
}

func measurePeakHeapDelta(fn func()) (elapsed time.Duration, peakHeapDelta uint64, totalAllocDelta uint64) {
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	var peakAlloc atomic.Uint64
	peakAlloc.Store(before.HeapAlloc)
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		ticker := time.NewTicker(2 * time.Millisecond)
		defer ticker.Stop()
		var sample runtime.MemStats
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				runtime.ReadMemStats(&sample)
				for {
					cur := peakAlloc.Load()
					if sample.HeapAlloc <= cur || peakAlloc.CompareAndSwap(cur, sample.HeapAlloc) {
						break
					}
				}
			}
		}
	}()

	start := time.Now()
	fn()
	elapsed = time.Since(start)

	close(stopCh)
	<-doneCh
	runtime.ReadMemStats(&after)

	if after.HeapAlloc > peakAlloc.Load() {
		peakAlloc.Store(after.HeapAlloc)
	}
	if peak := peakAlloc.Load(); peak > before.HeapAlloc {
		peakHeapDelta = peak - before.HeapAlloc
	}
	totalAllocDelta = after.TotalAlloc - before.TotalAlloc
	return elapsed, peakHeapDelta, totalAllocDelta
}

func runOnboard3000ThroughputCheck(tb testing.TB, pool *pgxpool.Pool, levels []academic.HierarchyLevel, openGroups []map[string]*string) (preMS, execMS float64, preStats, execStats csvStatMetrics, execJSONLen int, peakHeapBytes uint64) {
	tb.Helper()
	ctx := context.Background()
	acadSvc := academic.NewService(pool, time.UTC)
	csvSvc := csvimport.NewService(pool, acadSvc, time.UTC)
	csvPayload := generateOnboard3000CSV(tb, levels, openGroups)

	if err := resetCSVStatStatements(ctx, pool); err != nil {
		tb.Fatalf("reset pg_stat_statements before Preflight: %v", err)
	}
	var preflightRes csvimport.PreflightResult
	var preErr error
	preElapsed, _, _ := measurePeakHeapDelta(func() {
		preflightRes, preErr = csvSvc.Preflight(ctx, auth.RoleAdmin, csvimport.OpStudentOnboarding, csvPayload, nil, csvimport.ImportOptions{})
	})
	if preErr != nil {
		tb.Fatalf("Preflight onboard_3000.csv: %v", preErr)
	}
	preStats, err := queryCSVStatMetrics(ctx, pool)
	if err != nil {
		tb.Fatalf("queryCSVStatMetrics Preflight: %v", err)
	}
	if preflightRes.TotalRows != 3000 || preflightRes.ValidRows != 2970 || preflightRes.InvalidRows != 30 || len(preflightRes.AutoCreateGroups) != 10 {
		tb.Fatalf("unexpected preflight counts: total=%d valid=%d invalid=%d auto_create=%d",
			preflightRes.TotalRows, preflightRes.ValidRows, preflightRes.InvalidRows, len(preflightRes.AutoCreateGroups))
	}
	if !preflightRes.PreviewTruncated || len(preflightRes.Rows) != 230 {
		tb.Fatalf("expected PreviewTruncated=true and 230 capped preview rows (200 valid + 30 invalid), got truncated=%v len=%d",
			preflightRes.PreviewTruncated, len(preflightRes.Rows))
	}
	for _, r := range preflightRes.Rows {
		if r.Status == csvimport.PreflightValid && r.Values != nil {
			tb.Fatalf("expected omitted Values on VALID preflight row %d", r.RowNumber)
		}
	}

	if err := resetCSVStatStatements(ctx, pool); err != nil {
		tb.Fatalf("reset pg_stat_statements before Execute: %v", err)
	}
	var execRes csvimport.ExecuteResult
	var execErr error
	execElapsed, execPeakHeap, execTotalAlloc := measurePeakHeapDelta(func() {
		execRes, execErr = csvSvc.Execute(ctx, auth.RoleAdmin, csvimport.OpStudentOnboarding, csvPayload, nil, true, false, csvimport.ImportOptions{})
	})
	if execErr != nil {
		tb.Fatalf("Execute onboard_3000.csv: %v", execErr)
	}
	execStats, err = queryCSVStatMetrics(ctx, pool)
	if err != nil {
		tb.Fatalf("queryCSVStatMetrics Execute: %v", err)
	}
	execJSON, err := json.Marshal(execRes)
	if err != nil {
		tb.Fatalf("json.Marshal ExecuteResult: %v", err)
	}
	if execRes.TotalRows != 3000 || execRes.SucceededRows != 2970 || execRes.FailedRows != 30 || len(execRes.CreatedGroups) != 10 || execRes.ErrorCSV == nil {
		tb.Fatalf("unexpected execute counts: total=%d succeeded=%d failed=%d created_groups=%d has_error_csv=%v",
			execRes.TotalRows, execRes.SucceededRows, execRes.FailedRows, len(execRes.CreatedGroups), execRes.ErrorCSV != nil)
	}
	for _, r := range execRes.Results {
		if r.Status == csvimport.ExecuteSucceeded && r.Values != nil {
			tb.Fatalf("expected omitted Values on SUCCEEDED execute row %d", r.RowNumber)
		}
	}

	preMS = float64(preElapsed.Microseconds()) / 1000.0
	execMS = float64(execElapsed.Microseconds()) / 1000.0
	execJSONLen = len(execJSON)
	peakHeapBytes = execPeakHeap

	tb.Logf("onboard_3000 Preflight: %.2f ms, sql_calls=%d", preMS, preStats.totalCalls)
	tb.Logf("onboard_3000 Execute: %.2f ms, sql_calls=%d, savepoints=%d, advisory_locks=%d, json_bytes=%d, peak_heap_mib=%.2f, total_alloc_mib=%.2f",
		execMS, execStats.totalCalls, execStats.savepointCalls, execStats.advisoryLockCalls, execJSONLen,
		float64(peakHeapBytes)/(1024*1024), float64(execTotalAlloc)/(1024*1024))

	if preElapsed > 250*time.Millisecond {
		tb.Fatalf("Preflight exceeded 250 ms budget: %.2f ms", preMS)
	}
	if preStats.totalCalls > 10 {
		tb.Fatalf("Preflight exceeded 10 SQL calls budget: %d", preStats.totalCalls)
	}
	if execElapsed > 2500*time.Millisecond {
		tb.Fatalf("Execute exceeded 2,500 ms budget: %.2f ms", execMS)
	}
	if execStats.totalCalls > 150 {
		tb.Fatalf("Execute exceeded 150 SQL calls budget: %d", execStats.totalCalls)
	}
	if execStats.savepointCalls != 0 {
		tb.Fatalf("Execute emitted %d SAVEPOINT statements (budget: 0)", execStats.savepointCalls)
	}
	if execStats.advisoryLockCalls != 1 {
		tb.Fatalf("Execute acquired %d advisory locks (budget: 1)", execStats.advisoryLockCalls)
	}
	if execJSONLen > 500*1024 {
		tb.Fatalf("Execute JSON response exceeded 500 KiB budget: %d bytes", execJSONLen)
	}
	if peakHeapBytes > 64*1024*1024 {
		tb.Fatalf("Execute peak Go heap delta exceeded 64 MiB budget: %d bytes", peakHeapBytes)
	}
	return preMS, execMS, preStats, execStats, execJSONLen, peakHeapBytes
}

func TestThroughputTargets(t *testing.T) {
	cluster := ensureCSVPerfCluster(t)
	pool := cluster.cloneDatabase(t, "throughput_targets")
	runOnboard3000ThroughputCheck(t, pool, cluster.levels, cluster.openGroups)
}

func BenchmarkCSVImport3000Students(b *testing.B) {
	cluster := ensureCSVPerfCluster(b)
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		pool := cluster.cloneDatabase(b, fmt.Sprintf("bench_%d", i))
		b.StartTimer()
		preMS, execMS, preStats, execStats, execJSONLen, peakHeapBytes := runOnboard3000ThroughputCheck(b, pool, cluster.levels, cluster.openGroups)
		b.ReportMetric(preMS, "preflight_ms")
		b.ReportMetric(float64(preStats.totalCalls), "preflight_calls")
		b.ReportMetric(execMS, "execute_ms")
		b.ReportMetric(float64(execStats.totalCalls), "execute_calls")
		b.ReportMetric(float64(execJSONLen), "execute_json_bytes")
		b.ReportMetric(float64(peakHeapBytes)/(1024*1024), "peak_heap_mib")
	}
}
