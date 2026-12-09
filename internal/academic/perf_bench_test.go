//go:build perf

package academic_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/person"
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
	perfTemplateDB = "elearn_perf_template"
	perfAdminDB    = "postgres"
)

type perfCluster struct {
	ctr          *postgres.PostgresContainer
	adminConnStr string
	adminURL     *url.URL
	guestID      uuid.UUID
	studentID    uuid.UUID
	rolloverIDs  []uuid.UUID
}

var (
	clusterOnce sync.Once
	clusterInst *perfCluster
	clusterErr  error
)

func TestMain(m *testing.M) {
	code := m.Run()
	if clusterInst != nil && clusterInst.ctr != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := clusterInst.ctr.Terminate(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "terminate perf postgres container: %v\n", err)
		}
		cancel()
	}
	os.Exit(code)
}

func ensurePerfCluster(tb testing.TB) *perfCluster {
	tb.Helper()
	clusterOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()

		ctr, err := postgres.Run(
			ctx,
			"postgres:17-alpine",
			postgres.WithDatabase(perfAdminDB),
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
			clusterErr = fmt.Errorf("start constrained postgres:17-alpine container: %w", err)
			return
		}

		adminConnStr, err := ctr.ConnectionString(ctx, "sslmode=disable")
		if err != nil {
			clusterErr = fmt.Errorf("get postgres connection string: %w", err)
			return
		}
		parsedURL, err := url.Parse(adminConnStr)
		if err != nil {
			clusterErr = fmt.Errorf("parse postgres connection string: %w", err)
			return
		}

		inst := &perfCluster{
			ctr:          ctr,
			adminConnStr: adminConnStr,
			adminURL:     parsedURL,
		}
		if err := inst.initTemplateDB(ctx); err != nil {
			clusterErr = err
			return
		}
		clusterInst = inst
	})
	if clusterErr != nil {
		tb.Fatalf("ensurePerfCluster: %v", clusterErr)
	}
	return clusterInst
}

func (c *perfCluster) dbURL(dbName string) string {
	u := *c.adminURL
	u.Path = "/" + dbName
	return u.String()
}

func (c *perfCluster) initTemplateDB(ctx context.Context) error {
	adminPool, err := pgxpool.New(ctx, c.adminConnStr)
	if err != nil {
		return fmt.Errorf("connect admin pool: %w", err)
	}
	defer adminPool.Close()

	if _, err := adminPool.Exec(ctx, fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", perfTemplateDB)); err != nil {
		return fmt.Errorf("drop stale template db: %w", err)
	}
	if _, err := adminPool.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s", perfTemplateDB)); err != nil {
		return fmt.Errorf("create template db: %w", err)
	}

	tplConnStr := c.dbURL(perfTemplateDB)
	if err := migrations.Up(ctx, tplConnStr); err != nil {
		return fmt.Errorf("migrate template db: %w", err)
	}

	tplPool, err := pgxpool.New(ctx, tplConnStr)
	if err != nil {
		return fmt.Errorf("connect template pool: %w", err)
	}
	if _, err := tplPool.Exec(ctx, "CREATE EXTENSION IF NOT EXISTS pg_stat_statements"); err != nil {
		tplPool.Close()
		return fmt.Errorf("create pg_stat_statements: %w", err)
	}

	guestID, studentID, rolloverIDs, err := seedAcademicScaleFixture(ctx, tplPool)
	if err != nil {
		tplPool.Close()
		return fmt.Errorf("seed scale fixture: %w", err)
	}
	if _, err := tplPool.Exec(ctx, "VACUUM ANALYZE"); err != nil {
		tplPool.Close()
		return fmt.Errorf("vacuum analyze template db: %w", err)
	}
	tplPool.Close()

	c.guestID = guestID
	c.studentID = studentID
	c.rolloverIDs = rolloverIDs
	return nil
}

func (c *perfCluster) cloneDatabase(tb testing.TB, suffix string) *pgxpool.Pool {
	tb.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	dbName := fmt.Sprintf("perf_%s_%d", suffix, time.Now().UnixNano())
	adminPool, err := pgxpool.New(ctx, c.adminConnStr)
	if err != nil {
		tb.Fatalf("connect admin pool for clone: %v", err)
	}
	defer adminPool.Close()

	if _, err := adminPool.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s WITH TEMPLATE %s", dbName, perfTemplateDB)); err != nil {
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

func deterministicUUID(tag string, idx int) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("elearn-scale-fixture:%s:%d", tag, idx)))
}

type seededGroupMeta struct {
	id            uuid.UUID
	canonicalKey  string
	tiers         map[string]*string
	lifecycle     string
	effectiveFrom time.Time
	effectiveTo   *time.Time
}

func seedAcademicScaleFixture(ctx context.Context, pool *pgxpool.Pool) (uuid.UUID, uuid.UUID, []uuid.UUID, error) {
	svc := academic.NewService(pool, time.UTC)
	cfg, err := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "degree", Label: "Degree", IsRequired: true},
		{Position: 3, Key: "branch", Label: "Branch", IsRequired: false},
		{Position: 4, Key: "specialization", Label: "Specialization", IsRequired: false},
		{Position: 5, Key: "batch", Label: "Batch", IsRequired: true},
		{Position: 6, Key: "semester", Label: "Semester", IsRequired: false},
		{Position: 7, Key: "division", Label: "Division", IsRequired: false},
	})
	if err != nil {
		return uuid.Nil, uuid.Nil, nil, fmt.Errorf("put hierarchy: %w", err)
	}

	today := academic.NormalizeDate(time.Now().UTC())
	groups := generateScaleGroups(cfg.Levels, today)

	groupRows := make([][]any, 0, len(groups))
	openGroupIDs := make([]uuid.UUID, 0, 800)
	closedGroupIDs := make([]uuid.UUID, 0, 4000)

	for i, g := range groups {
		tiersDisplay, tiersLower, canonicalKey, buildErr := academic.BuildAcademicGroupTiers(cfg.Levels, g.tiers)
		if buildErr != nil {
			return uuid.Nil, uuid.Nil, nil, fmt.Errorf("build group %d tiers: %w", i, buildErr)
		}
		tiersBytes, mErr := json.Marshal(tiersDisplay)
		if mErr != nil {
			return uuid.Nil, uuid.Nil, nil, fmt.Errorf("marshal tiers: %w", mErr)
		}
		tiersLowerBytes, mErr := json.Marshal(tiersLower)
		if mErr != nil {
			return uuid.Nil, uuid.Nil, nil, fmt.Errorf("marshal tiers_lower: %w", mErr)
		}
		anchorID := fmt.Sprintf("sf%06x", i+1)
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
		return uuid.Nil, uuid.Nil, nil, fmt.Errorf("copy academic_groups: %w", err)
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
	guestIDs := make([]uuid.UUID, 0, activeGuests)

	for i := 0; i < totalPersons; i++ {
		pid := deterministicUUID("person", i)
		switch {
		case i < activeStudents:
			personRows = append(personRows, []any{
				pid,
				fmt.Sprintf("Student %05d", i),
				fmt.Sprintf("student.%05d@scale.edu", i),
				fmt.Sprintf("+91-98000%05d", i),
				"ACTIVE",
			})
			studentAffilRows = append(studentAffilRows, []any{pid, fmt.Sprintf("ENR2025%05d", i)})
			roleRows = append(roleRows, []any{pid, string(auth.RoleStudent)})
			activeStudentIDs = append(activeStudentIDs, pid)
		case i < activeStudents+activeFaculty:
			idx := i - activeStudents
			personRows = append(personRows, []any{
				pid,
				fmt.Sprintf("Faculty %04d", idx),
				fmt.Sprintf("faculty.%04d@scale.edu", idx),
				fmt.Sprintf("+91-97000%05d", idx),
				"ACTIVE",
			})
			employeeAffilRows = append(employeeAffilRows, []any{pid, fmt.Sprintf("FAC%05d", idx)})
			roleRows = append(roleRows, []any{pid, string(auth.RoleFaculty)})
		case i < activeStudents+activeFaculty+activeGuests:
			idx := i - activeStudents - activeFaculty
			personRows = append(personRows, []any{
				pid,
				fmt.Sprintf("Guest Instructor %03d", idx),
				fmt.Sprintf("guest.%03d@scale.edu", idx),
				fmt.Sprintf("+91-96000%05d", idx),
				"ACTIVE",
			})
			employeeAffilRows = append(employeeAffilRows, []any{pid, fmt.Sprintf("GST%05d", idx)})
			roleRows = append(roleRows, []any{pid, string(auth.RoleGuestInstructor)})
			guestIDs = append(guestIDs, pid)
		default:
			idx := i - activeStudents - activeFaculty - activeGuests
			personRows = append(personRows, []any{
				pid,
				fmt.Sprintf("Deactivated Student %04d", idx),
				fmt.Sprintf("deactivated.%04d@scale.edu", idx),
				nil,
				"DEACTIVATED",
			})
			studentAffilRows = append(studentAffilRows, []any{pid, fmt.Sprintf("ENR2018%05d", idx)})
			roleRows = append(roleRows, []any{pid, string(auth.RoleStudent)})
		}
	}

	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"persons"}, []string{"id", "name", "email", "phone", "account_status"}, pgx.CopyFromRows(personRows)); err != nil {
		return uuid.Nil, uuid.Nil, nil, fmt.Errorf("copy persons: %w", err)
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"student_affiliations"}, []string{"person_id", "enrollment_number"}, pgx.CopyFromRows(studentAffilRows)); err != nil {
		return uuid.Nil, uuid.Nil, nil, fmt.Errorf("copy student_affiliations: %w", err)
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"employee_affiliations"}, []string{"person_id", "employee_id"}, pgx.CopyFromRows(employeeAffilRows)); err != nil {
		return uuid.Nil, uuid.Nil, nil, fmt.Errorf("copy employee_affiliations: %w", err)
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"person_roles"}, []string{"person_id", "role"}, pgx.CopyFromRows(roleRows)); err != nil {
		return uuid.Nil, uuid.Nil, nil, fmt.Errorf("copy person_roles: %w", err)
	}

	// Seed 25,000 memberships: 9,500 active (3,200 across first 45 OPEN cohorts for rollover_45,
	// 6,300 across remaining 755 OPEN cohorts) + 15,500 closed non-overlapping historical intervals.
	const (
		rolloverCohortCount   = 45
		rolloverStudentTarget = 3200
		closedTargets         = 15500
	)
	rolloverIDs := slices.Clone(openGroupIDs[:rolloverCohortCount])

	membershipRows := make([][]any, 0, activeStudents+closedTargets)
	activeStart := today.AddDate(0, -3, 0)
	hist1Start := today.AddDate(-3, 0, 0)
	hist1End := today.AddDate(-2, 0, 0)
	hist2Start := today.AddDate(-2, 0, 0)
	hist2End := today.AddDate(-1, 0, 0)

	for i, sid := range activeStudentIDs {
		var targetGroup uuid.UUID
		if i < rolloverStudentTarget {
			targetGroup = rolloverIDs[i%rolloverCohortCount]
		} else {
			remIdx := i - rolloverStudentTarget
			targetGroup = openGroupIDs[rolloverCohortCount+(remIdx%(len(openGroupIDs)-rolloverCohortCount))]
		}
		membershipRows = append(membershipRows, []any{
			deterministicUUID("membership-active", i),
			targetGroup,
			sid,
			activeStart,
			nil,
		})
	}

	// Student #0 receives exactly 2 closed historical intervals + 1 active = 3 total visible groups.
	closedCount := 0
	for i := 0; i < activeStudents && closedCount < closedTargets; i++ {
		sid := activeStudentIDs[i]
		membershipRows = append(membershipRows, []any{
			deterministicUUID("membership-hist1", i),
			closedGroupIDs[(i*7)%len(closedGroupIDs)],
			sid,
			hist1Start,
			hist1End,
		})
		closedCount++
		if closedCount < closedTargets && i < 6000 {
			membershipRows = append(membershipRows, []any{
				deterministicUUID("membership-hist2", i),
				closedGroupIDs[(i*13+1)%len(closedGroupIDs)],
				sid,
				hist2Start,
				hist2End,
			})
			closedCount++
		}
	}

	if _, err := pool.CopyFrom(
		ctx,
		pgx.Identifier{"academic_group_memberships"},
		[]string{"id", "academic_group_id", "student_id", "started_at", "ended_at"},
		pgx.CopyFromRows(membershipRows),
	); err != nil {
		return uuid.Nil, uuid.Nil, nil, fmt.Errorf("copy academic_group_memberships: %w", err)
	}

	// Seed 400 subjects and 20,000 subject_academic_groups mappings (50 per subject).
	const (
		subjectCount        = 400
		groupsPerSubject    = 50
		sampleGuestGroupCnt = 25
	)
	subjectRows := make([][]any, 0, subjectCount)
	subjectMapRows := make([][]any, 0, subjectCount*groupsPerSubject)
	for s := 0; s < subjectCount; s++ {
		subID := deterministicUUID("subject", s)
		subjectRows = append(subjectRows, []any{
			subID,
			fmt.Sprintf("SUBJ%04d", s+1),
			fmt.Sprintf("Academic Subject %04d", s+1),
		})
		for g := 0; g < groupsPerSubject; g++ {
			grp := groups[(s*groupsPerSubject+g)%len(groups)]
			subjectMapRows = append(subjectMapRows, []any{subID, grp.id})
		}
	}

	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"subjects"}, []string{"id", "subject_code", "name"}, pgx.CopyFromRows(subjectRows)); err != nil {
		return uuid.Nil, uuid.Nil, nil, fmt.Errorf("copy subjects: %w", err)
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"subject_academic_groups"}, []string{"subject_id", "academic_group_id"}, pgx.CopyFromRows(subjectMapRows)); err != nil {
		return uuid.Nil, uuid.Nil, nil, fmt.Errorf("copy subject_academic_groups: %w", err)
	}

	allocRows := make([][]any, 0, sampleGuestGroupCnt+(len(guestIDs)-1)*10)
	for g := 0; g < sampleGuestGroupCnt; g++ {
		allocRows = append(allocRows, []any{openGroupIDs[g], guestIDs[0]})
	}
	for gi := 1; gi < len(guestIDs); gi++ {
		for g := 0; g < 10; g++ {
			allocRows = append(allocRows, []any{openGroupIDs[(gi*11+g)%len(openGroupIDs)], guestIDs[gi]})
		}
	}
	if _, err := pool.CopyFrom(ctx, pgx.Identifier{"academic_group_instructor_allocations"}, []string{"academic_group_id", "instructor_id"}, pgx.CopyFromRows(allocRows)); err != nil {
		return uuid.Nil, uuid.Nil, nil, fmt.Errorf("copy instructor allocations: %w", err)
	}

	return guestIDs[0], activeStudentIDs[0], rolloverIDs, nil
}

func generateScaleGroups(levels []academic.HierarchyLevel, today time.Time) []seededGroupMeta {
	colleges := []string{"LIT", "SOE", "SOM", "SOL", "SOC"}
	btechBranches := []string{"CSE", "ECE", "ME", "CE"}
	btechSpecs := []string{"AI & ML", "Data Science", "Cyber Security", "Cloud Systems", "Core"}
	mbaSpecs := []string{"Finance", "Marketing", "Operations", "Analytics", "HR"}
	phdBranches := []string{"Computer Science", "AI & ML", "Applied Math", "Economics", "Physics"}
	divisions := []string{"A", "B", "C", "D"}
	sems := []string{"S1", "S2", "S3", "S4", "S5", "S6", "S7", "S8"}

	seenKeys := make(map[string]struct{}, 5000)
	out := make([]seededGroupMeta, 0, 5000)

	addGroup := func(tiers map[string]*string, lifecycle string, effFrom time.Time, effTo *time.Time) bool {
		_, _, key, err := academic.BuildAcademicGroupTiers(levels, tiers)
		if err != nil {
			return false
		}
		if _, exists := seenKeys[key]; exists {
			return false
		}
		seenKeys[key] = struct{}{}
		idx := len(out)
		out = append(out, seededGroupMeta{
			id:            deterministicUUID("group", idx),
			canonicalKey:  key,
			tiers:         tiers,
			lifecycle:     lifecycle,
			effectiveFrom: effFrom,
			effectiveTo:   effTo,
		})
		return true
	}

	sp := func(v string) *string { return &v }

	// OPEN groups (800) across ragged programs (B.Tech 7 tiers, BCA 5 tiers, MBA 5 tiers, PhD 4 tiers).
	openStart := today.AddDate(0, -2, 0)
	openEnd := today.AddDate(0, 6, 0)
	for seq := 0; len(out) < 800; seq++ {
		col := colleges[seq%len(colleges)]
		var tiers map[string]*string
		switch seq % 4 {
		case 0:
			// B.Tech: 7 tiers, explicitly including "AI & ML"
			br := btechBranches[(seq/4)%len(btechBranches)]
			spec := btechSpecs[(seq/16)%len(btechSpecs)]
			batch := fmt.Sprintf("%d", 2024+((seq/80)%2))
			sem := sems[(seq/160)%4]
			div := fmt.Sprintf("%s%d", divisions[(seq/640)%len(divisions)], (seq/640)+1)
			tiers = map[string]*string{
				"college":        sp(col),
				"degree":         sp("B.Tech"),
				"branch":         sp(br),
				"specialization": sp(spec),
				"batch":          sp(batch),
				"semester":       sp(sem),
				"division":       sp(div),
			}
		case 1:
			// BCA: 5 tiers (branch=nil, specialization=nil)
			batch := fmt.Sprintf("%d", 2024+((seq/20)%2))
			sem := sems[(seq/40)%6]
			div := fmt.Sprintf("%s%d", divisions[seq%len(divisions)], (seq/160)+1)
			tiers = map[string]*string{
				"college":  sp(col),
				"degree":   sp("BCA"),
				"batch":    sp(batch),
				"semester": sp(sem),
				"division": sp(div),
			}
		case 2:
			// MBA: 5 tiers (branch=nil, division=nil)
			spec := mbaSpecs[(seq/4)%len(mbaSpecs)]
			batch := fmt.Sprintf("%d", 2024+((seq/20)%4))
			sem := sems[(seq/80)%4]
			tiers = map[string]*string{
				"college":        sp(col),
				"degree":         sp("MBA"),
				"specialization": sp(spec),
				"batch":          sp(batch),
				"semester":       sp(sem),
			}
		default:
			// PhD: 4 tiers (specialization=nil, semester=nil, division=nil)
			br := phdBranches[(seq/4)%len(phdBranches)]
			batch := fmt.Sprintf("%d", 2020+((seq/20)%6))
			tiers = map[string]*string{
				"college": sp(col),
				"degree":  sp("PhD"),
				"branch":  sp(br),
				"batch":   sp(batch),
			}
		}
		var effTo *time.Time
		if seq%2 == 0 {
			effTo = &openEnd
		}
		addGroup(tiers, academic.LifecycleOpen, openStart, effTo)
	}

	// CLOSED groups (4,000) across 5 historical years.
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
			tiers = map[string]*string{
				"college":        sp(col),
				"degree":         sp("B.Tech"),
				"branch":         sp(br),
				"specialization": sp(spec),
				"batch":          sp(batchYear),
				"semester":       sp(sem),
				"division":       sp(div),
			}
		case 1:
			sem := sems[(seq/5)%len(sems)]
			div := fmt.Sprintf("B%d", (seq/40)+1)
			tiers = map[string]*string{
				"college":  sp(col),
				"degree":   sp("BCA"),
				"batch":    sp(batchYear),
				"semester": sp(sem),
				"division": sp(div),
			}
		case 2:
			spec := mbaSpecs[(seq/5)%len(mbaSpecs)]
			sem := sems[(seq/25)%len(sems)]
			batchTag := fmt.Sprintf("%s-T%d", batchYear, (seq/200)+1)
			tiers = map[string]*string{
				"college":        sp(col),
				"degree":         sp("MBA"),
				"specialization": sp(spec),
				"batch":          sp(batchTag),
				"semester":       sp(sem),
			}
		default:
			br := phdBranches[(seq/5)%len(phdBranches)]
			cohortTag := fmt.Sprintf("%s-R%d", batchYear, (seq/25)+1)
			tiers = map[string]*string{
				"college": sp(col),
				"degree":  sp("PhD"),
				"branch":  sp(br),
				"batch":   sp(cohortTag),
			}
		}
		addGroup(tiers, academic.LifecycleClosed, effFrom, &effTo)
	}

	// NOT_STARTED groups (200).
	nsFrom := today.AddDate(0, 1, 0)
	nsTo := today.AddDate(0, 7, 0)
	for seq := 0; len(out) < 5000; seq++ {
		col := colleges[seq%len(colleges)]
		br := btechBranches[(seq/5)%len(btechBranches)]
		spec := btechSpecs[(seq/20)%len(btechSpecs)]
		batch := fmt.Sprintf("%d-NS%d", today.Year()+1, (seq/100)+1)
		div := fmt.Sprintf("N%d", (seq%5)+1)
		tiers := map[string]*string{
			"college":        sp(col),
			"degree":         sp("B.Tech"),
			"branch":         sp(br),
			"specialization": sp(spec),
			"batch":          sp(batch),
			"semester":       sp("S1"),
			"division":       sp(div),
		}
		addGroup(tiers, academic.LifecycleNotStarted, nsFrom, &nsTo)
	}

	return out
}

type rollover45Cohort struct {
	groupID       uuid.UUID
	canonicalKey  string
	activeCount   int
	effectiveFrom time.Time
}

func buildRollover45Dataset(ctx context.Context, pool *pgxpool.Pool) ([]rollover45Cohort, int, error) {
	rows, err := pool.Query(ctx, `
		SELECT ag.id, ag.canonical_key, ag.effective_from, count(agm.id)::int AS active_cnt
		FROM academic_groups ag
		JOIN academic_group_memberships agm ON agm.academic_group_id = ag.id AND agm.ended_at IS NULL
		WHERE ag.effective_from <= (now() AT TIME ZONE 'UTC')::date
		  AND (ag.effective_to IS NULL OR ag.effective_to >= (now() AT TIME ZONE 'UTC')::date)
		GROUP BY ag.id, ag.canonical_key, ag.effective_from
		ORDER BY active_cnt DESC, ag.canonical_key ASC
		LIMIT 45
	`)
	if err != nil {
		return nil, 0, fmt.Errorf("query rollover_45 cohorts: %w", err)
	}
	defer rows.Close()

	cohorts := make([]rollover45Cohort, 0, 45)
	totalActive := 0
	for rows.Next() {
		var c rollover45Cohort
		if err := rows.Scan(&c.groupID, &c.canonicalKey, &c.effectiveFrom, &c.activeCount); err != nil {
			return nil, 0, fmt.Errorf("scan rollover_45 cohort: %w", err)
		}
		totalActive += c.activeCount
		cohorts = append(cohorts, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate rollover_45 cohorts: %w", err)
	}
	return cohorts, totalActive, nil
}

func findRepoRoot() (string, error) {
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

func writeLockedSectionLog(tb testing.TB, relPath, sectionKey, body string) {
	tb.Helper()
	root, err := findRepoRoot()
	if err != nil {
		tb.Fatalf("findRepoRoot: %v", err)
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

func resetStatStatements(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, "SELECT pg_stat_statements_reset()")
	return err
}

func sumStatCalls(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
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
	cluster := ensurePerfCluster(t)
	pool := cluster.cloneDatabase(t, "academic_baseline")
	ctx := context.Background()

	var sharedBuffers, workMem, randomPageCost, preload string
	if err := pool.QueryRow(ctx, "SHOW shared_buffers").Scan(&sharedBuffers); err != nil {
		t.Fatalf("SHOW shared_buffers: %v", err)
	}
	if err := pool.QueryRow(ctx, "SHOW work_mem").Scan(&workMem); err != nil {
		t.Fatalf("SHOW work_mem: %v", err)
	}
	if err := pool.QueryRow(ctx, "SHOW random_page_cost").Scan(&randomPageCost); err != nil {
		t.Fatalf("SHOW random_page_cost: %v", err)
	}
	if err := pool.QueryRow(ctx, "SHOW shared_preload_libraries").Scan(&preload); err != nil {
		t.Fatalf("SHOW shared_preload_libraries: %v", err)
	}

	var groupCount, openCount, closedCount, notStartedCount, activePersons, deactivatedPersons, totalMemberships, activeMemberships, subjectCount, subjectMappings int
	if err := pool.QueryRow(ctx, `
		SELECT
			count(*)::int,
			count(*) FILTER (WHERE effective_from <= (now() AT TIME ZONE 'UTC')::date AND (effective_to IS NULL OR effective_to >= (now() AT TIME ZONE 'UTC')::date))::int,
			count(*) FILTER (WHERE effective_to IS NOT NULL AND effective_to < (now() AT TIME ZONE 'UTC')::date)::int,
			count(*) FILTER (WHERE effective_from > (now() AT TIME ZONE 'UTC')::date)::int
		FROM academic_groups
	`).Scan(&groupCount, &openCount, &closedCount, &notStartedCount); err != nil {
		t.Fatalf("verify group counts: %v", err)
	}
	if groupCount != 5000 || openCount != 800 || closedCount != 4000 || notStartedCount != 200 {
		t.Fatalf("unexpected group counts: total=%d open=%d closed=%d not_started=%d", groupCount, openCount, closedCount, notStartedCount)
	}

	if err := pool.QueryRow(ctx, `
		SELECT
			count(*) FILTER (WHERE account_status = 'ACTIVE')::int,
			count(*) FILTER (WHERE account_status = 'DEACTIVATED')::int
		FROM persons
	`).Scan(&activePersons, &deactivatedPersons); err != nil {
		t.Fatalf("verify person counts: %v", err)
	}
	if activePersons != 10000 || deactivatedPersons != 1000 {
		t.Fatalf("unexpected person counts: active=%d deactivated=%d", activePersons, deactivatedPersons)
	}

	if err := pool.QueryRow(ctx, `
		SELECT count(*)::int, count(*) FILTER (WHERE ended_at IS NULL)::int
		FROM academic_group_memberships
	`).Scan(&totalMemberships, &activeMemberships); err != nil {
		t.Fatalf("verify membership counts: %v", err)
	}
	if totalMemberships != 25000 || activeMemberships != 9500 {
		t.Fatalf("unexpected membership counts: total=%d active=%d", totalMemberships, activeMemberships)
	}

	if err := pool.QueryRow(ctx, `
		SELECT (SELECT count(*)::int FROM subjects), (SELECT count(*)::int FROM subject_academic_groups)
	`).Scan(&subjectCount, &subjectMappings); err != nil {
		t.Fatalf("verify subject counts: %v", err)
	}
	if subjectCount != 400 || subjectMappings != 20000 {
		t.Fatalf("unexpected subject counts: subjects=%d mappings=%d", subjectCount, subjectMappings)
	}

	rolloverCohorts, rolloverActive, err := buildRollover45Dataset(ctx, pool)
	if err != nil {
		t.Fatalf("buildRollover45Dataset: %v", err)
	}
	if len(rolloverCohorts) != 45 || rolloverActive != 3200 {
		t.Fatalf("unexpected rollover_45 dataset: cohorts=%d active_students=%d", len(rolloverCohorts), rolloverActive)
	}

	acadSvc := academic.NewService(pool, time.UTC)
	personSvc := person.NewService(pool, time.UTC)
	admin := auth.SessionPrincipal{PersonID: deterministicUUID("admin", 0), ActiveRole: auth.RoleAdmin}
	guest := auth.SessionPrincipal{PersonID: cluster.guestID, ActiveRole: auth.RoleGuestInstructor}
	student := auth.SessionPrincipal{PersonID: cluster.studentID, ActiveRole: auth.RoleStudent}

	type measurement struct {
		name      string
		elapsedMS float64
		sqlCalls  int64
		allocKB   float64
		jsonBytes int
		rowCount  int
	}

	measure := func(name string, fn func() (int, any, error)) measurement {
		runtime.GC()
		if rErr := resetStatStatements(ctx, pool); rErr != nil {
			t.Fatalf("%s reset pg_stat_statements: %v", name, rErr)
		}
		var mBefore, mAfter runtime.MemStats
		runtime.ReadMemStats(&mBefore)
		start := time.Now()
		rowCnt, payload, fnErr := fn()
		elapsed := time.Since(start)
		runtime.ReadMemStats(&mAfter)
		if fnErr != nil {
			t.Fatalf("%s failed: %v", name, fnErr)
		}
		calls, cErr := sumStatCalls(ctx, pool)
		if cErr != nil {
			t.Fatalf("%s sumStatCalls: %v", name, cErr)
		}
		rawJSON, jErr := json.Marshal(payload)
		if jErr != nil {
			t.Fatalf("%s json.Marshal: %v", name, jErr)
		}
		return measurement{
			name:      name,
			elapsedMS: float64(elapsed.Microseconds()) / 1000.0,
			sqlCalls:  calls,
			allocKB:   float64(mAfter.TotalAlloc-mBefore.TotalAlloc) / 1024.0,
			jsonBytes: len(rawJSON),
			rowCount:  rowCnt,
		}
	}

	results := []measurement{
		measure("GetAcademicGroupTierOptions(ADMIN, OPEN)", func() (int, any, error) {
			opts, gErr := acadSvc.GetAcademicGroupTierOptions(ctx, admin, academic.ListAcademicGroupsFilter{Lifecycle: academic.LifecycleOpen})
			return len(opts), opts, gErr
		}),
		measure("GetAcademicGroupTierOptions(ADMIN, ALL)", func() (int, any, error) {
			opts, gErr := acadSvc.GetAcademicGroupTierOptions(ctx, admin, academic.ListAcademicGroupsFilter{Lifecycle: academic.LifecycleAll})
			return len(opts), opts, gErr
		}),
		measure("GetAcademicGroupTierOptions(GUEST_INSTRUCTOR, ALL)", func() (int, any, error) {
			opts, gErr := acadSvc.GetAcademicGroupTierOptions(ctx, guest, academic.ListAcademicGroupsFilter{Lifecycle: academic.LifecycleAll})
			return len(opts), opts, gErr
		}),
		measure("GetAcademicGroupTierOptions(STUDENT, ALL)", func() (int, any, error) {
			opts, gErr := acadSvc.GetAcademicGroupTierOptions(ctx, student, academic.ListAcademicGroupsFilter{Lifecycle: academic.LifecycleAll})
			return len(opts), opts, gErr
		}),
		measure("ListAcademicGroups(ADMIN, q='AI & ML')", func() (int, any, error) {
			groups, lErr := acadSvc.ListAcademicGroups(ctx, admin, academic.ListAcademicGroupsFilter{Query: "AI & ML", Lifecycle: academic.LifecycleAll})
			return len(groups.Items), groups, lErr
		}),
		measure("ListAcademicGroups(ADMIN, lifecycle='OPEN')", func() (int, any, error) {
			groups, lErr := acadSvc.ListAcademicGroups(ctx, admin, academic.ListAcademicGroupsFilter{Lifecycle: academic.LifecycleOpen})
			return len(groups.Items), groups, lErr
		}),
		measure("person.Service.ListPeople(status='ACTIVE')", func() (int, any, error) {
			people, pErr := personSvc.ListPeople(ctx, "", "ACTIVE")
			return len(people), people, pErr
		}),
		measure("ListSubjects(ADMIN, all)", func() (int, any, error) {
			subjects, sErr := acadSvc.ListSubjects(ctx, admin, academic.ListSubjectsFilter{})
			return len(subjects), subjects, sErr
		}),
	}

	var sb strings.Builder
	sb.WriteString("## [academic] Baseline Measurements on ScaleFixture\n")
	fmt.Fprintf(&sb, "- Timestamp: %s\n", time.Now().UTC().Format(time.RFC3339))
	fmt.Fprintf(&sb, "- PG17 Config: shared_buffers=%s work_mem=%s random_page_cost=%s shared_preload_libraries=%s\n", sharedBuffers, workMem, randomPageCost, preload)
	fmt.Fprintf(&sb, "- Fixture Counts: academic_groups=%d (OPEN=%d, CLOSED=%d, NOT_STARTED=%d), persons_active=%d, persons_deactivated=%d, memberships=%d (active=%d), subjects=%d (mappings=%d), rollover_45=%d cohorts / %d active students\n\n",
		groupCount, openCount, closedCount, notStartedCount, activePersons, deactivatedPersons, totalMemberships, activeMemberships, subjectCount, subjectMappings, len(rolloverCohorts), rolloverActive)
	sb.WriteString("| Operation | Rows | Elapsed (ms) | SQL Calls | Heap Alloc (KiB) | JSON Bytes |\n")
	sb.WriteString("| :--- | ---: | ---: | ---: | ---: | ---: |\n")
	for _, r := range results {
		line := fmt.Sprintf("| `%s` | %d | %.2f | %d | %.1f | %d |", r.name, r.rowCount, r.elapsedMS, r.sqlCalls, r.allocKB, r.jsonBytes)
		sb.WriteString(line + "\n")
		t.Log(line)
	}

	writeLockedSectionLog(t, ".scratch/academic-taxonomy-onboarding-v2/baseline-before.log", "academic", sb.String())
}

type explainNode struct {
	NodeType          string        `json:"Node Type"`
	RelationName      string        `json:"Relation Name"`
	IndexName         string        `json:"Index Name"`
	SharedHitBlocks   int64         `json:"Shared Hit Blocks"`
	SharedReadBlocks  int64         `json:"Shared Read Blocks"`
	ActualRows        float64       `json:"Actual Rows"`
	Plans             []explainNode `json:"Plans"`
}

type explainRoot struct {
	Plan          explainNode `json:"Plan"`
	ExecutionTime float64     `json:"Execution Time"`
	PlanningTime  float64     `json:"Planning Time"`
}

func runExplainJSON(ctx context.Context, pool *pgxpool.Pool, query string, args ...any) (explainRoot, string, error) {
	explainSQL := "EXPLAIN (FORMAT JSON, ANALYZE, BUFFERS) " + query
	var raw string
	if err := pool.QueryRow(ctx, explainSQL, args...).Scan(&raw); err != nil {
		return explainRoot{}, "", fmt.Errorf("explain query: %w", err)
	}
	var parsed []explainRoot
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return explainRoot{}, raw, fmt.Errorf("unmarshal explain json: %w", err)
	}
	if len(parsed) == 0 {
		return explainRoot{}, raw, errors.New("empty explain json")
	}
	return parsed[0], raw, nil
}

func collectNodeSummary(n explainNode, nodeTypes *[]string, indexes *[]string, seqScanRelations *[]string) {
	*nodeTypes = append(*nodeTypes, n.NodeType)
	if n.IndexName != "" {
		*indexes = append(*indexes, n.IndexName)
	}
	if n.NodeType == "Seq Scan" {
		*seqScanRelations = append(*seqScanRelations, n.RelationName)
	}
	for _, child := range n.Plans {
		collectNodeSummary(child, nodeTypes, indexes, seqScanRelations)
	}
}

func summarizeExplain(root explainRoot) (nodes []string, indexes []string, seqScans []string, sharedBuffers int64) {
	collectNodeSummary(root.Plan, &nodes, &indexes, &seqScans)
	sharedBuffers = root.Plan.SharedHitBlocks + root.Plan.SharedReadBlocks
	return nodes, indexes, seqScans, sharedBuffers
}

func TestExplainPlans(t *testing.T) {
	cluster := ensurePerfCluster(t)
	pool := cluster.cloneDatabase(t, "explain")
	ctx := context.Background()

	var logBuf strings.Builder
	logBuf.WriteString("# Empirical Step 0 EXPLAIN (FORMAT JSON, ANALYZE, BUFFERS) Report\n")
	fmt.Fprintf(&logBuf, "- Timestamp: %s\n\n", time.Now().UTC().Format(time.RFC3339))

	recordPlan := func(label, sqlText string, args ...any) explainRoot {
		root, rawJSON, err := runExplainJSON(ctx, pool, sqlText, args...)
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		nodes, indexes, seqScans, sharedBufs := summarizeExplain(root)
		line := fmt.Sprintf("- **%s**: exec=%.2fms plan=%.2fms shared_buffers=%d actual_rows=%.0f nodes=%v indexes=%v seq_scans=%v",
			label, root.ExecutionTime, root.PlanningTime, sharedBufs, root.Plan.ActualRows, nodes, indexes, seqScans)
		t.Log(line)
		logBuf.WriteString(line + "\n")
		logBuf.WriteString("```json\n" + strings.TrimSpace(rawJSON) + "\n```\n\n")
		return root
	}

	logBuf.WriteString("## 1. BEFORE Baseline Plans (Unmodified Schema)\n\n")

	beforeOpenFilteredSQL := `
		SELECT ag.id, ag.canonical_key
		FROM academic_groups ag
		WHERE ag.tiers_lower @> $1::jsonb
		  AND (
			CASE
				WHEN (now() AT TIME ZONE 'UTC')::date < ag.effective_from THEN 'NOT_STARTED'
				WHEN ag.effective_to IS NOT NULL AND (now() AT TIME ZONE 'UTC')::date > ag.effective_to THEN 'CLOSED'
				ELSE 'OPEN'
			END
		  ) = 'OPEN'
		ORDER BY ag.canonical_key ASC, ag.created_at ASC
	`
	recordPlan("BEFORE (a) lifecycle='OPEN' + tiers_lower @> college:lit", beforeOpenFilteredSQL, `{"college":"lit"}`)

	beforeSearchSQL := `
		SELECT ag.id, ag.canonical_key
		FROM academic_groups ag
		WHERE ag.canonical_key ILIKE $1 ESCAPE '\'
		ORDER BY ag.canonical_key ASC, ag.created_at ASC
	`
	beforeSearchRoot := recordPlan("BEFORE (b) q='AI & ML' via canonical_key ILIKE", beforeSearchSQL, `%ai & ml%`)
	if beforeSearchRoot.Plan.ActualRows != 0 {
		t.Fatalf("expected 0 rows for BEFORE canonical_key ILIKE '%%ai & ml%%' due to URL encoding, got %.0f", beforeSearchRoot.Plan.ActualRows)
	}

	beforeOpenUnfilteredSQL := `
		SELECT ag.id, ag.canonical_key
		FROM academic_groups ag
		WHERE (
			CASE
				WHEN (now() AT TIME ZONE 'UTC')::date < ag.effective_from THEN 'NOT_STARTED'
				WHEN ag.effective_to IS NOT NULL AND (now() AT TIME ZONE 'UTC')::date > ag.effective_to THEN 'CLOSED'
				ELSE 'OPEN'
			END
		) = 'OPEN'
		ORDER BY ag.canonical_key ASC, ag.created_at ASC
	`
	beforeOpenRoot := recordPlan("BEFORE (c) lifecycle='OPEN' unfiltered (CASE WHEN)", beforeOpenUnfilteredSQL)
	_, _, _, beforeOpenBuffers := summarizeExplain(beforeOpenRoot)

	beforeRoleSQL := `
		SELECT p.id, p.name, p.email
		FROM persons p
		JOIN person_roles pr ON pr.person_id = p.id
		WHERE p.account_status = 'ACTIVE'
		  AND pr.role = $1
		ORDER BY lower(p.name) ASC
	`
	recordPlan("BEFORE (d) person_roles ?role=GUEST_INSTRUCTOR (no role index)", beforeRoleSQL, "GUEST_INSTRUCTOR")

	// Apply candidate Step 0 DDL: search_text + GIN trigram + idx_person_roles_role.
	svc := academic.NewService(pool, time.UTC)
	cfg, err := svc.GetHierarchy(ctx)
	if err != nil {
		t.Fatalf("GetHierarchy: %v", err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE academic_groups ADD COLUMN search_text TEXT NOT NULL DEFAULT ''`); err != nil {
		t.Fatalf("add search_text column: %v", err)
	}
	rows, err := pool.Query(ctx, `SELECT id, tiers FROM academic_groups`)
	if err != nil {
		t.Fatalf("select groups for search_text backfill: %v", err)
	}
	type backfillRow struct {
		id         uuid.UUID
		searchText string
	}
	backfills := make([]backfillRow, 0, 5000)
	for rows.Next() {
		var id uuid.UUID
		var rawTiers []byte
		if scanErr := rows.Scan(&id, &rawTiers); scanErr != nil {
			rows.Close()
			t.Fatalf("scan backfill row: %v", scanErr)
		}
		var tiers map[string]*string
		if uErr := json.Unmarshal(rawTiers, &tiers); uErr != nil {
			rows.Close()
			t.Fatalf("unmarshal tiers for backfill: %v", uErr)
		}
		backfills = append(backfills, backfillRow{id: id, searchText: academic.FormatGroupLabel(cfg.Levels, tiers)})
	}
	if rErr := rows.Err(); rErr != nil {
		rows.Close()
		t.Fatalf("iterate backfill rows: %v", rErr)
	}
	rows.Close()

	ids := make([]uuid.UUID, len(backfills))
	texts := make([]string, len(backfills))
	for i, b := range backfills {
		ids[i] = b.id
		texts[i] = b.searchText
	}
	if _, err := pool.Exec(ctx, `
		UPDATE academic_groups ag
		SET search_text = v.search_text
		FROM unnest($1::uuid[], $2::text[]) AS v(id, search_text)
		WHERE ag.id = v.id
	`, ids, texts); err != nil {
		t.Fatalf("bulk backfill search_text: %v", err)
	}

	for _, stmt := range []string{
		`CREATE INDEX idx_academic_groups_search_trgm ON academic_groups USING GIN (search_text gin_trgm_ops)`,
		`CREATE INDEX idx_person_roles_role ON person_roles (role, person_id)`,
		`VACUUM ANALYZE academic_groups`,
		`VACUUM ANALYZE person_roles`,
	} {
		if _, err := pool.Exec(ctx, stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}

	logBuf.WriteString("## 2. AFTER Candidate Indexed Plans\n\n")

	sargableOpenFilteredSQL := `
		SELECT ag.id, ag.search_text
		FROM academic_groups ag
		WHERE ag.tiers_lower @> $1::jsonb
		  AND ag.effective_from <= (now() AT TIME ZONE 'UTC')::date
		  AND (ag.effective_to IS NULL OR ag.effective_to >= (now() AT TIME ZONE 'UTC')::date)
		ORDER BY ag.search_text ASC, ag.created_at ASC
	`
	recordPlan("AFTER (a) lifecycle='OPEN' (sargable) + tiers_lower @> college:lit", sargableOpenFilteredSQL, `{"college":"lit"}`)

	afterSearchSQL := `
		SELECT ag.id, ag.search_text
		FROM academic_groups ag
		WHERE ag.search_text ILIKE $1 ESCAPE '\'
		ORDER BY ag.search_text ASC, ag.created_at ASC
	`
	afterSearchRoot := recordPlan("AFTER (b) q='AI & ML' via search_text ILIKE", afterSearchSQL, `%ai & ml%`)
	_, searchIndexes, searchSeqScans, _ := summarizeExplain(afterSearchRoot)
	if len(searchSeqScans) > 0 {
		t.Fatalf("expected zero Seq Scan on search_text trigram query, got seq_scans=%v", searchSeqScans)
	}
	if !slices.Contains(searchIndexes, "idx_academic_groups_search_trgm") {
		t.Fatalf("expected idx_academic_groups_search_trgm in EXPLAIN indexes, got %v", searchIndexes)
	}
	if afterSearchRoot.Plan.ActualRows == 0 {
		t.Fatalf("expected >0 rows for search_text ILIKE '%%ai & ml%%', got 0")
	}

	afterRoleRoot := recordPlan("AFTER (d) person_roles ?role=GUEST_INSTRUCTOR via idx_person_roles_role", beforeRoleSQL, "GUEST_INSTRUCTOR")
	_, roleIndexes, roleSeqScans, _ := summarizeExplain(afterRoleRoot)
	for _, rel := range roleSeqScans {
		if rel == "person_roles" || rel == "persons" {
			t.Fatalf("expected zero Seq Scan on person_roles/persons lookup, got seq_scans=%v", seqScanErrDetail(roleSeqScans))
		}
	}
	if !slices.Contains(roleIndexes, "idx_person_roles_role") {
		t.Fatalf("expected idx_person_roles_role in EXPLAIN indexes, got %v", roleIndexes)
	}

	// (e) Position ordering check: ORDER BY ag.search_text ASC, ag.created_at ASC.
	orderSQL := `
		SELECT ag.id, ag.search_text, ag.canonical_key
		FROM academic_groups ag
		ORDER BY ag.search_text ASC, ag.created_at ASC
		LIMIT 200
	`
	recordPlan("AFTER (e) ORDER BY ag.search_text ASC, ag.created_at ASC", orderSQL)

	orderRows, err := pool.Query(ctx, `SELECT search_text FROM academic_groups ORDER BY search_text ASC, created_at ASC`)
	if err != nil {
		t.Fatalf("verify position ordering query: %v", err)
	}
	defer orderRows.Close()
	var prevSearchText string
	for orderRows.Next() {
		var cur string
		if sErr := orderRows.Scan(&cur); sErr != nil {
			t.Fatalf("scan search_text: %v", sErr)
		}
		if cur == "" {
			t.Fatalf("empty search_text found")
		}
		if prevSearchText != "" && cur < prevSearchText {
			t.Fatalf("non-monotonic search_text ordering: %q < %q", cur, prevSearchText)
		}
		prevSearchText = cur
	}
	if err := orderRows.Err(); err != nil {
		t.Fatalf("iterate search_text ordering: %v", err)
	}

	// (c) Compete lifecycle indexes: no index vs daterange GiST vs split partial B-tree.
	logBuf.WriteString("## 3. Lifecycle Index Competition (c) lifecycle='OPEN' Unfiltered\n\n")

	sargableOpenNoIdxSQL := `
		SELECT ag.id, ag.search_text
		FROM academic_groups ag
		WHERE ag.effective_from <= (now() AT TIME ZONE 'UTC')::date
		  AND (ag.effective_to IS NULL OR ag.effective_to >= (now() AT TIME ZONE 'UTC')::date)
		ORDER BY ag.search_text ASC, ag.created_at ASC
	`
	noIdxRoot := recordPlan("AFTER (c0) Sargable predicate (NO lifecycle index)", sargableOpenNoIdxSQL)
	_, _, _, noIdxBuffers := summarizeExplain(noIdxRoot)

	for _, stmt := range []string{
		`CREATE INDEX idx_academic_groups_lifecycle_gist ON academic_groups USING GIST (daterange(effective_from, effective_to, '[]'))`,
		`VACUUM ANALYZE academic_groups`,
	} {
		if _, err := pool.Exec(ctx, stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	gistSQL := `
		SELECT ag.id, ag.search_text
		FROM academic_groups ag
		WHERE daterange(ag.effective_from, ag.effective_to, '[]') @> (now() AT TIME ZONE 'UTC')::date
		ORDER BY ag.search_text ASC, ag.created_at ASC
	`
	gistRoot := recordPlan("AFTER (c1) daterange(effective_from, effective_to, '[]') GiST", gistSQL)
	_, gistIndexes, gistSeq, gistBuffers := summarizeExplain(gistRoot)

	for _, stmt := range []string{
		`DROP INDEX idx_academic_groups_lifecycle_gist`,
		`CREATE INDEX idx_academic_groups_open_indefinite ON academic_groups (effective_from) WHERE effective_to IS NULL`,
		`CREATE INDEX idx_academic_groups_eff_bounds ON academic_groups (effective_from, effective_to) WHERE effective_to IS NOT NULL`,
		`VACUUM ANALYZE academic_groups`,
	} {
		if _, err := pool.Exec(ctx, stmt); err != nil {
			t.Fatalf("exec %q: %v", stmt, err)
		}
	}
	splitBtreeSQL := `
		SELECT ag.id, ag.search_text
		FROM academic_groups ag
		WHERE (ag.effective_to IS NULL AND ag.effective_from <= (now() AT TIME ZONE 'UTC')::date)
		   OR (ag.effective_to IS NOT NULL AND ag.effective_from <= (now() AT TIME ZONE 'UTC')::date AND ag.effective_to >= (now() AT TIME ZONE 'UTC')::date)
		ORDER BY ag.search_text ASC, ag.created_at ASC
	`
	splitRoot := recordPlan("AFTER (c2) Split partial B-tree indexes", splitBtreeSQL)
	_, splitIndexes, splitSeq, splitBuffers := summarizeExplain(splitRoot)

	pctReduction := func(before, after int64) float64 {
		if before == 0 {
			return 0
		}
		return (float64(before-after) / float64(before)) * 100.0
	}

	gistReduction := pctReduction(beforeOpenBuffers, gistBuffers)
	splitReduction := pctReduction(beforeOpenBuffers, splitBuffers)

	decision := "OMIT_LIFECYCLE_INDEX"
	if len(splitSeq) == 0 && splitReduction >= 60.0 && splitBuffers <= gistBuffers {
		decision = "SPLIT_PARTIAL_BTREE"
	} else if len(gistSeq) == 0 && gistReduction >= 60.0 {
		decision = "DATERANGE_GIST"
	}

	summary := fmt.Sprintf(
		"## 4. Lifecycle Index Decision Summary\n\n"+
			"- BEFORE (`CASE ... END = 'OPEN'`): shared_buffers=%d, exec=%.2fms\n"+
			"- Sargable without lifecycle index: shared_buffers=%d (%.1f%% delta), exec=%.2fms\n"+
			"- `daterange` GiST: shared_buffers=%d (%.1f%% reduction), indexes=%v, seq_scans=%v, exec=%.2fms\n"+
			"- Split partial B-tree: shared_buffers=%d (%.1f%% reduction), indexes=%v, seq_scans=%v, exec=%.2fms\n"+
			"- **Step 0 Decision (`>= 60%%` buffer reduction + index scan gate):** `%s`\n",
		beforeOpenBuffers, beforeOpenRoot.ExecutionTime,
		noIdxBuffers, pctReduction(beforeOpenBuffers, noIdxBuffers), noIdxRoot.ExecutionTime,
		gistBuffers, gistReduction, gistIndexes, gistSeq, gistRoot.ExecutionTime,
		splitBuffers, splitReduction, splitIndexes, splitSeq, splitRoot.ExecutionTime,
		decision,
	)
	t.Log("\n" + summary)
	logBuf.WriteString(summary)

	root, err := findRepoRoot()
	if err != nil {
		t.Fatalf("findRepoRoot: %v", err)
	}
	explainLogPath := filepath.Join(root, ".scratch", "academic-taxonomy-onboarding-v2", "explain-plans.log")
	if err := os.WriteFile(explainLogPath, []byte(logBuf.String()), 0o644); err != nil {
		t.Fatalf("write explain-plans.log: %v", err)
	}
}

func seqScanErrDetail(rels []string) []string {
	return rels
}

type tierOptionWithCounts struct {
	academic.TierLevelOptions
	NoneCount   int
	ValueCounts map[string]int
}

type lateralSpec struct {
	Key      string            `json:"key"`
	Contain  map[string]string `json:"contain,omitempty"`
	NoneKeys []string          `json:"none_keys"`
}

func normalizeBenchmarkFilters(raw map[string]string) map[string]string {
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		lk := strings.ToLower(strings.TrimSpace(k))
		tv := strings.TrimSpace(v)
		if lk == "" || tv == "" {
			continue
		}
		if strings.EqualFold(tv, academic.NoneTierSentinel) || strings.EqualFold(tv, "(none)") {
			out[lk] = academic.NoneTierSentinel
		} else {
			out[lk] = strings.ToLower(tv)
		}
	}
	return out
}

func getTierOptionsCandidateALateral(
	ctx context.Context,
	pool *pgxpool.Pool,
	levels []academic.HierarchyLevel,
	viewer auth.SessionPrincipal,
	filter academic.ListAcademicGroupsFilter,
) ([]tierOptionWithCounts, error) {
	if len(levels) == 0 {
		return []tierOptionWithCounts{}, nil
	}
	normFilters := normalizeBenchmarkFilters(filter.Tiers)
	specs := make([]lateralSpec, 0, len(levels))
	for _, lvl := range levels {
		contain := make(map[string]string)
		noneKeys := make([]string, 0)
		for k, v := range normFilters {
			if k == lvl.Key {
				continue
			}
			if v == academic.NoneTierSentinel {
				noneKeys = append(noneKeys, k)
			} else {
				contain[k] = v
			}
		}
		sort.Strings(noneKeys)
		spec := lateralSpec{
			Key:      lvl.Key,
			NoneKeys: noneKeys,
		}
		if len(contain) > 0 {
			spec.Contain = contain
		}
		specs = append(specs, spec)
	}
	specJSON, err := json.Marshal(specs)
	if err != nil {
		return nil, err
	}

	var lifecycleArg *string
	if trimmed := strings.TrimSpace(filter.Lifecycle); trimmed != "" && trimmed != academic.LifecycleAll {
		lifecycleArg = &trimmed
	}

	rows, err := pool.Query(ctx, `
		SELECT spec.key, agg.val, agg.cnt
		FROM jsonb_to_recordset($1::jsonb) AS spec(key text, contain jsonb, none_keys text[])
		CROSS JOIN LATERAL (
			SELECT
				NULLIF(btrim(ag.tiers ->> spec.key), '') AS val,
				count(*)::int AS cnt
			FROM academic_groups ag
			WHERE (
				$2::text IS NULL
				OR ($2::text = 'OPEN' AND ag.effective_from <= (now() AT TIME ZONE 'UTC')::date AND (ag.effective_to IS NULL OR ag.effective_to >= (now() AT TIME ZONE 'UTC')::date))
				OR ($2::text = 'CLOSED' AND ag.effective_to IS NOT NULL AND ag.effective_to < (now() AT TIME ZONE 'UTC')::date)
				OR ($2::text = 'NOT_STARTED' AND ag.effective_from > (now() AT TIME ZONE 'UTC')::date)
			)
			AND (
				$3::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
				OR (
					$3::text = 'GUEST_INSTRUCTOR'
					AND EXISTS (
						SELECT 1 FROM academic_group_instructor_allocations agia
						WHERE agia.academic_group_id = ag.id
						  AND agia.instructor_id = $4::uuid
						  AND agia.revoked_at IS NULL
					)
				)
				OR (
					$3::text = 'STUDENT'
					AND EXISTS (
						SELECT 1 FROM academic_group_memberships agm
						WHERE agm.academic_group_id = ag.id
						  AND agm.student_id = $4::uuid
					)
				)
			)
			AND (spec.contain IS NULL OR ag.tiers_lower @> spec.contain)
			AND (
				spec.none_keys IS NULL
				OR cardinality(spec.none_keys) = 0
				OR NOT EXISTS (
					SELECT 1 FROM unnest(spec.none_keys) AS nk(k)
					WHERE ag.tiers_lower ->> nk.k IS NOT NULL
				)
			)
			GROUP BY NULLIF(btrim(ag.tiers ->> spec.key), '')
		) agg
	`, specJSON, lifecycleArg, string(viewer.ActiveRole), viewer.PersonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type levelBucket struct {
		noneCount    int
		lowerDisplay map[string]string
		counts       map[string]int
	}
	buckets := make(map[string]*levelBucket, len(levels))
	for _, lvl := range levels {
		buckets[lvl.Key] = &levelBucket{
			lowerDisplay: make(map[string]string),
			counts:       make(map[string]int),
		}
	}

	for rows.Next() {
		var key string
		var val *string
		var cnt int
		if sErr := rows.Scan(&key, &val, &cnt); sErr != nil {
			return nil, sErr
		}
		b := buckets[key]
		if val == nil {
			b.noneCount += cnt
			continue
		}
		lower := strings.ToLower(*val)
		display, exists := b.lowerDisplay[lower]
		if !exists {
			display = *val
			b.lowerDisplay[lower] = display
		}
		b.counts[display] += cnt
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]tierOptionWithCounts, 0, len(levels))
	for _, lvl := range levels {
		b := buckets[lvl.Key]
		values := make([]string, 0, len(b.lowerDisplay))
		for _, disp := range b.lowerDisplay {
			values = append(values, disp)
		}
		sortTierValues(values)
		out = append(out, tierOptionWithCounts{
			TierLevelOptions: academic.TierLevelOptions{
				Key:        lvl.Key,
				Label:      lvl.Label,
				Position:   lvl.Position,
				IsRequired: lvl.IsRequired,
				HasNone:    b.noneCount > 0,
				Values:     values,
			},
			NoneCount:   b.noneCount,
			ValueCounts: b.counts,
		})
	}
	return out, nil
}

func getTierOptionsCandidateBLeanGo(
	ctx context.Context,
	pool *pgxpool.Pool,
	levels []academic.HierarchyLevel,
	viewer auth.SessionPrincipal,
	filter academic.ListAcademicGroupsFilter,
) ([]tierOptionWithCounts, error) {
	if len(levels) == 0 {
		return []tierOptionWithCounts{}, nil
	}
	normFilters := normalizeBenchmarkFilters(filter.Tiers)

	var lifecycleArg *string
	if trimmed := strings.TrimSpace(filter.Lifecycle); trimmed != "" && trimmed != academic.LifecycleAll {
		lifecycleArg = &trimmed
	}

	rows, err := pool.Query(ctx, `
		SELECT ag.tiers
		FROM academic_groups ag
		WHERE (
			$1::text IS NULL
			OR ($1::text = 'OPEN' AND ag.effective_from <= (now() AT TIME ZONE 'UTC')::date AND (ag.effective_to IS NULL OR ag.effective_to >= (now() AT TIME ZONE 'UTC')::date))
			OR ($1::text = 'CLOSED' AND ag.effective_to IS NOT NULL AND ag.effective_to < (now() AT TIME ZONE 'UTC')::date)
			OR ($1::text = 'NOT_STARTED' AND ag.effective_from > (now() AT TIME ZONE 'UTC')::date)
		)
		AND (
			$2::text IN ('ADMIN', 'MANAGEMENT', 'FACULTY')
			OR (
				$2::text = 'GUEST_INSTRUCTOR'
				AND EXISTS (
					SELECT 1 FROM academic_group_instructor_allocations agia
					WHERE agia.academic_group_id = ag.id
					  AND agia.instructor_id = $3::uuid
					  AND agia.revoked_at IS NULL
				)
			)
			OR (
				$2::text = 'STUDENT'
				AND EXISTS (
					SELECT 1 FROM academic_group_memberships agm
					WHERE agm.academic_group_id = ag.id
					  AND agm.student_id = $3::uuid
				)
			)
		)
	`, lifecycleArg, string(viewer.ActiveRole), viewer.PersonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	levelCount := len(levels)
	levelIndex := make(map[string]int, levelCount)
	for i, lvl := range levels {
		levelIndex[lvl.Key] = i
	}

	// Track active filter expectations per level index and any unknown filter key.
	type activeFilter struct {
		idx    int
		key    string
		want   string
		isNone bool
	}
	activeFilters := make([]activeFilter, 0, len(normFilters))
	var fullMask uint64
	unknownMismatch := false
	for k, want := range normFilters {
		idx, ok := levelIndex[k]
		if !ok {
			if want != academic.NoneTierSentinel {
				unknownMismatch = true
			}
			continue
		}
		fullMask |= uint64(1) << idx
		activeFilters = append(activeFilters, activeFilter{
			idx:    idx,
			key:    k,
			want:   want,
			isNone: want == academic.NoneTierSentinel,
		})
	}

	noneCounts := make([]int, levelCount)
	distinctLower := make([]map[string]string, levelCount)
	valueCounts := make([]map[string]int, levelCount)
	for i := 0; i < levelCount; i++ {
		distinctLower[i] = make(map[string]string)
		valueCounts[i] = make(map[string]int)
	}

	rowTiers := make(map[string]string, levelCount)
	for rows.Next() {
		var raw []byte
		if sErr := rows.Scan(&raw); sErr != nil {
			return nil, sErr
		}
		if unknownMismatch {
			continue
		}
		clear(rowTiers)
		if uErr := json.Unmarshal(raw, &rowTiers); uErr != nil {
			return nil, uErr
		}

		var matchMask uint64
		for _, af := range activeFilters {
			got := strings.TrimSpace(rowTiers[af.key])
			var matched bool
			if af.isNone {
				matched = got == ""
			} else {
				matched = got != "" && strings.EqualFold(got, af.want)
			}
			if matched {
				matchMask |= uint64(1) << af.idx
			}
		}

		for i, lvl := range levels {
			requiredMask := fullMask &^ (uint64(1) << i)
			if (matchMask & requiredMask) != requiredMask {
				continue
			}
			val := strings.TrimSpace(rowTiers[lvl.Key])
			if val == "" {
				noneCounts[i]++
				continue
			}
			lower := strings.ToLower(val)
			display, exists := distinctLower[i][lower]
			if !exists {
				display = val
				distinctLower[i][lower] = display
			}
			valueCounts[i][display]++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]tierOptionWithCounts, 0, levelCount)
	for i, lvl := range levels {
		values := make([]string, 0, len(distinctLower[i]))
		for _, disp := range distinctLower[i] {
			values = append(values, disp)
		}
		sortTierValues(values)
		out = append(out, tierOptionWithCounts{
			TierLevelOptions: academic.TierLevelOptions{
				Key:        lvl.Key,
				Label:      lvl.Label,
				Position:   lvl.Position,
				IsRequired: lvl.IsRequired,
				HasNone:    noneCounts[i] > 0,
				Values:     values,
			},
			NoneCount:   noneCounts[i],
			ValueCounts: valueCounts[i],
		})
	}
	return out, nil
}

func sortTierValues(values []string) {
	sort.Slice(values, func(i, j int) bool {
		li, lj := strings.ToLower(values[i]), strings.ToLower(values[j])
		if li == lj {
			return values[i] < values[j]
		}
		return li < lj
	})
}

func assertTierOptionsMatch(b *testing.B, name string, want []academic.TierLevelOptions, got []tierOptionWithCounts) {
	b.Helper()
	if len(want) != len(got) {
		b.Fatalf("%s level count mismatch: want %d, got %d", name, len(want), len(got))
	}
	for i := range want {
		if want[i].Key != got[i].Key || want[i].HasNone != got[i].HasNone || !slices.Equal(want[i].Values, got[i].Values) {
			b.Fatalf("%s level %s mismatch: want(hasNone=%v, values=%v) got(hasNone=%v, values=%v)",
				name, want[i].Key, want[i].HasNone, want[i].Values, got[i].HasNone, got[i].Values)
		}
	}
}

func BenchmarkGetTierOptions(b *testing.B) {
	cluster := ensurePerfCluster(b)
	pool := cluster.cloneDatabase(b, "tier_opts_bench")
	ctx := context.Background()
	svc := academic.NewService(pool, time.UTC)

	cfg, err := svc.GetHierarchy(ctx)
	if err != nil {
		b.Fatalf("GetHierarchy: %v", err)
	}

	admin := auth.SessionPrincipal{PersonID: deterministicUUID("admin", 0), ActiveRole: auth.RoleAdmin}
	guest := auth.SessionPrincipal{PersonID: cluster.guestID, ActiveRole: auth.RoleGuestInstructor}
	student := auth.SessionPrincipal{PersonID: cluster.studentID, ActiveRole: auth.RoleStudent}

	scenarios := []struct {
		name      string
		viewer    auth.SessionPrincipal
		lifecycle string
	}{
		{name: "ADMIN_OPEN_800", viewer: admin, lifecycle: academic.LifecycleOpen},
		{name: "ADMIN_ALL_5000", viewer: admin, lifecycle: academic.LifecycleAll},
		{name: "GUEST_ALL_25", viewer: guest, lifecycle: academic.LifecycleAll},
		{name: "STUDENT_ALL_3", viewer: student, lifecycle: academic.LifecycleAll},
	}

	filterSets := []struct {
		name  string
		tiers map[string]string
	}{
		{name: "0_filters", tiers: nil},
		{name: "2_filters", tiers: map[string]string{"college": "LIT", "degree": "B.Tech"}},
		{name: "4_filters", tiers: map[string]string{"college": "LIT", "degree": "B.Tech", "branch": "CSE", "specialization": "AI & ML"}},
	}

	for _, sc := range scenarios {
		for _, fs := range filterSets {
			filter := academic.ListAcademicGroupsFilter{
				Lifecycle: sc.lifecycle,
				Tiers:     fs.tiers,
			}

			// Pre-flight parity check across Baseline, Candidate A, and Candidate B.
			want, err := svc.GetAcademicGroupTierOptions(ctx, sc.viewer, filter)
			if err != nil {
				b.Fatalf("parity baseline (%s/%s): %v", sc.name, fs.name, err)
			}
			gotA, err := getTierOptionsCandidateALateral(ctx, pool, cfg.Levels, sc.viewer, filter)
			if err != nil {
				b.Fatalf("parity CandidateA (%s/%s): %v", sc.name, fs.name, err)
			}
			assertTierOptionsMatch(b, "CandidateA/"+sc.name+"/"+fs.name, want, gotA)
			gotB, err := getTierOptionsCandidateBLeanGo(ctx, pool, cfg.Levels, sc.viewer, filter)
			if err != nil {
				b.Fatalf("parity CandidateB (%s/%s): %v", sc.name, fs.name, err)
			}
			assertTierOptionsMatch(b, "CandidateB/"+sc.name+"/"+fs.name, want, gotB)

			prefix := sc.name + "/" + fs.name

			b.Run(prefix+"/Baseline", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					res, runErr := svc.GetAcademicGroupTierOptions(ctx, sc.viewer, filter)
					if runErr != nil {
						b.Fatalf("Baseline: %v", runErr)
					}
					if len(res) != len(cfg.Levels) {
						b.Fatalf("unexpected len %d", len(res))
					}
				}
				b.StopTimer()
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/1e6, "ms/op")
			})

			b.Run(prefix+"/CandidateA_SQL_Lateral", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					res, runErr := getTierOptionsCandidateALateral(ctx, pool, cfg.Levels, sc.viewer, filter)
					if runErr != nil {
						b.Fatalf("CandidateA: %v", runErr)
					}
					if len(res) != len(cfg.Levels) {
						b.Fatalf("unexpected len %d", len(res))
					}
				}
				b.StopTimer()
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/1e6, "ms/op")
			})

			b.Run(prefix+"/CandidateB_LeanGo", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					res, runErr := getTierOptionsCandidateBLeanGo(ctx, pool, cfg.Levels, sc.viewer, filter)
					if runErr != nil {
						b.Fatalf("CandidateB: %v", runErr)
					}
					if len(res) != len(cfg.Levels) {
						b.Fatalf("unexpected len %d", len(res))
					}
				}
				b.StopTimer()
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N)/1e6, "ms/op")
			})
		}
	}
}

func TestThroughputTargets(t *testing.T) {
	c := ensurePerfCluster(t)
	pool := c.cloneDatabase(t, "throughput_targets")
	ctx := context.Background()
	svc := academic.NewService(pool, time.UTC)

	rolloverCohorts, rolloverActive, err := buildRollover45Dataset(ctx, pool)
	if err != nil {
		t.Fatalf("buildRollover45Dataset: %v", err)
	}
	if len(rolloverCohorts) != 45 || rolloverActive != 3200 {
		t.Fatalf("unexpected rollover_45 dataset: cohorts=%d active=%d", len(rolloverCohorts), rolloverActive)
	}

	sourceIDs := make([]uuid.UUID, 0, len(rolloverCohorts))
	for _, rc := range rolloverCohorts {
		sourceIDs = append(sourceIDs, rc.groupID)
	}

	viewer := auth.SessionPrincipal{PersonID: uuid.New(), ActiveRole: auth.RoleAdmin}
	promoteAt := time.Now().UTC().Add(-1 * time.Hour)
	input := academic.BulkPromoteInput{
		SourceGroupIDs: sourceIDs,
		TierOverrides: map[string]*string{
			"semester": strPtr("S9"),
		},
		EffectiveAt:             promoteAt,
		ConfirmAutoCreateGroups: true,
	}

	prevStart := time.Now()
	prev, err := svc.PreviewBulkPromote(ctx, viewer, input)
	prevDur := time.Since(prevStart)
	if err != nil {
		t.Fatalf("PreviewBulkPromote: %v", err)
	}
	if len(prev.Cohorts) != 45 || prev.Totals.Eligible != 3200 {
		t.Fatalf("unexpected preview counts: cohorts=%d eligible=%d", len(prev.Cohorts), prev.Totals.Eligible)
	}
	prevBytes, err := json.Marshal(prev)
	if err != nil {
		t.Fatalf("marshal preview: %v", err)
	}
	t.Logf("rollover_45 PreviewBulkPromote: duration=%s payload=%d bytes", prevDur, len(prevBytes))
	if prevDur > 200*time.Millisecond {
		t.Fatalf("PreviewBulkPromote exceeded 200ms target: %s", prevDur)
	}
	if len(prevBytes) > 100*1024 {
		t.Fatalf("PreviewBulkPromote payload exceeded 100 KiB target: %d bytes", len(prevBytes))
	}

	execStart := time.Now()
	execRes, err := svc.BulkPromoteCohorts(ctx, viewer, input)
	execDur := time.Since(execStart)
	if err != nil {
		t.Fatalf("BulkPromoteCohorts: %v", err)
	}
	t.Logf("rollover_45 BulkPromoteCohorts: duration=%s promoted=%d failed=%d created_groups=%d",
		execDur, execRes.PromotedCount, execRes.FailedCount, len(execRes.CreatedGroups))
	if execRes.PromotedCount != 3200 || execRes.FailedCount != 0 {
		t.Fatalf("unexpected BulkPromoteCohorts counts: %+v", execRes)
	}
	if execDur > 2000*time.Millisecond {
		t.Fatalf("BulkPromoteCohorts exceeded 2,000ms target: %s", execDur)
	}

	var dupCount int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*)::int FROM (
			SELECT student_id
			FROM academic_group_memberships
			WHERE ended_at IS NULL
			GROUP BY student_id
			HAVING COUNT(*) > 1
		) dups
	`).Scan(&dupCount); err != nil {
		t.Fatalf("check duplicate active memberships: %v", err)
	}
	if dupCount != 0 {
		t.Fatalf("expected 0 duplicate active memberships, got %d", dupCount)
	}
}
