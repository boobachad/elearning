package academic_test

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/apperr"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
)

func TestStudentPlacementsProgressionCorrectionConcludeAndBtreeGist(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	pSvc, svcErr1 := person.NewService(pool, time.UTC)
	if svcErr1 != nil {
		panic(svcErr1)
	}
	seedHierarchy(t, svc)

	today := time.Now().UTC()
	past := today.AddDate(0, -3, 0)

	gS3, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"degree":   new("B.Tech"),
			"branch":   new("CSE"),
			"batch":    new("2023-2027"),
			"semester": new("S3"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create gS3: %v", err)
	}
	gS3TypoFix, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"degree":   new("B.Tech"),
			"branch":   new("IT"),
			"batch":    new("2023-2027"),
			"semester": new("S3"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create gS3TypoFix: %v", err)
	}
	gS4, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"degree":   new("B.Tech"),
			"branch":   new("IT"),
			"batch":    new("2023-2027"),
			"semester": new("S4"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create gS4: %v", err)
	}

	student := seedPerson(t, pSvc, "Alice Student", "alice@example.edu", auth.RoleStudent, "ENR-001")

	t1 := time.Date(2026, 1, 10, 9, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 6, 1, 9, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	initial, err := svc.CreateInitialPlacement(ctx, student.ID, gS3.ID, t1, nil)
	if err != nil {
		t.Fatalf("CreateInitialPlacement failed: %v", err)
	}
	if !initial.StartedAt.Equal(t1) || initial.EndedAt != nil {
		t.Fatalf("unexpected initial placement: %+v", initial)
	}

	// Correction preserves started_at in-place.
	corrected, err := svc.CorrectionPlacement(ctx, student.ID, gS3TypoFix.ID, academic.CorrectionPlacementOptions{})
	if err != nil {
		t.Fatalf("CorrectionPlacement failed: %v", err)
	}
	if corrected.ID != initial.ID || corrected.AcademicGroupID != gS3TypoFix.ID || !corrected.StartedAt.Equal(t1) {
		t.Fatalf("expected correction in-place preserving started_at=%v, got %+v", t1, corrected)
	}

	// Equal-timestamp transition [t1, t1) must be rejected by CHECK constraint.
	_, err = svc.TransitionPlacement(ctx, student.ID, gS4.ID, t1, nil)
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidPlacementInterval {
		t.Fatalf("expected 400 INVALID_PLACEMENT_INTERVAL for equal timestamp, got %v", err)
	}

	// Progression at exact handoff timestamp t2: [t1, t2) -> [t2, NULL).
	progressed, err := svc.TransitionPlacement(ctx, student.ID, gS4.ID, t2, nil)
	if err != nil {
		t.Fatalf("TransitionPlacement failed: %v", err)
	}
	if progressed.AcademicGroupID != gS4.ID || !progressed.StartedAt.Equal(t2) || progressed.EndedAt != nil {
		t.Fatalf("unexpected progressed placement: %+v", progressed)
	}

	// Historical overlap insertion into PostgreSQL must trigger 23P01 exclusion violation -> 409 PLACEMENT_OVERLAP.
	if err := testInsertOverlappingMembership(ctx, pool, student.ID, gS3.ID, t1.Add(24*time.Hour)); err != nil {
		t.Fatalf("overlap check helper failed: %v", err)
	}

	// Conclude at t3.
	concluded, err := svc.ConcludePlacement(ctx, student.ID, t3)
	if err != nil {
		t.Fatalf("ConcludePlacement failed: %v", err)
	}
	if concluded.EndedAt == nil || !concluded.EndedAt.Equal(t3) {
		t.Fatalf("expected concluded ended_at=%v, got %+v", t3, concluded)
	}

	// Overlapping new placement inside [t1, t3) must fail with 409 PLACEMENT_OVERLAP.
	_, err = svc.CreateInitialPlacement(ctx, student.ID, gS3.ID, t2.Add(time.Hour), nil)
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodePlacementOverlap {
		t.Fatalf("expected 409 PLACEMENT_OVERLAP, got %v", err)
	}

	// Student still sees both historical gS3TypoFix and gS4 via dashboard!
	dash, err := pSvc.GetPersonDashboard(ctx, student.ID, student.ID, uuid.Nil)
	if err != nil {
		t.Fatalf("GetPersonDashboard failed: %v", err)
	}
	if dash.AcademicGroupCount != 2 || len(dash.AcademicGroups) != 2 {
		t.Fatalf("expected 2 academic groups on student dashboard, got count=%d groups=%+v", dash.AcademicGroupCount, dash.AcademicGroups)
	}
}

func TestBulkPromoteConcludeMapAndRosterExportService(t *testing.T) {
	t.Parallel()
	pool := pgtest.NewPool(t)
	ctx := context.Background()
	svc := academic.NewService(pool, time.UTC)
	pSvc, svcErr3 := person.NewService(pool, time.UTC)
	if svcErr3 != nil {
		panic(svcErr3)
	}

	_, err := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true, TierRole: academic.TierRoleStructural},
		{Position: 2, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 3, Key: "semester", Label: "Semester", IsRequired: true, TierRole: academic.TierRoleTerm},
	})
	if err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}

	admin := seedPerson(t, pSvc, "Admin", "admin-bulk@test.edu", auth.RoleAdmin, "EMP-B01")
	viewer := auth.SessionPrincipal{PersonID: admin.ID, ActiveRole: auth.RoleAdmin}

	effFrom := time.Now().UTC().AddDate(0, -1, 0)
	s1, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"batch":    new("2025-2029"),
			"semester": new("S1"),
		},
		EffectiveFrom: effFrom,
	})
	if err != nil {
		t.Fatalf("create S1: %v", err)
	}
	s3, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"batch":    new("2024-2028"),
			"semester": new("S3"),
		},
		EffectiveFrom: effFrom,
	})
	if err != nil {
		t.Fatalf("create S3: %v", err)
	}

	// Seed 55 students in S1 so chunking (50 + 5) and mid-chunk fallback are exercised.
	startedAt := time.Now().UTC().Add(-48 * time.Hour)
	promoteAt := time.Now().UTC().Add(-24 * time.Hour)
	students := make([]person.PersonSummary, 55)
	for i := range 55 {
		name := fmt.Sprintf("Student %02d", i)
		if i == 0 {
			name = "=CMD('calc')"
		}
		stu := seedPerson(t, pSvc, name, fmt.Sprintf("stu-%02d@test.edu", i), auth.RoleStudent, fmt.Sprintf("ENR-%03d", i))
		students[i] = stu
		stuStart := startedAt
		if i == 54 {
			// Make student 54 ineligible for promoteAt (startedAt >= promoteAt).
			stuStart = promoteAt.Add(1 * time.Hour)
		}
		if _, pErr := svc.CreateInitialPlacement(ctx, stu.ID, s1.ID, stuStart, nil); pErr != nil {
			t.Fatalf("place student %d: %v", i, pErr)
		}
	}

	// Negative preview: TARGET_MAPPING_MISSING when S3 is omitted or mapped to blank "".
	prevMissing, err := svc.PreviewBulkPromote(ctx, viewer, academic.BulkPromoteInput{
		SourceGroupIDs: []uuid.UUID{s1.ID, s3.ID},
		TierValueMap: &academic.TierValueMapRule{
			TierKey: "semester",
			Mapping: map[string]string{"S1": "", "S3": "S4"},
		},
		EffectiveAt: promoteAt,
	})
	if err != nil {
		t.Fatalf("PreviewBulkPromote missing/blank: %v", err)
	}
	if prevMissing.Cohorts[0].TargetStatus != academic.BulkPromoteTargetInvalid ||
		prevMissing.Cohorts[0].ErrorCode == nil || *prevMissing.Cohorts[0].ErrorCode != academic.ErrCodeTargetMappingMissing {
		t.Fatalf("expected TARGET_MAPPING_MISSING on blank S1 mapping, got %+v", prevMissing.Cohorts[0])
	}
	prevOmitted, err := svc.PreviewBulkPromote(ctx, viewer, academic.BulkPromoteInput{
		SourceGroupIDs: []uuid.UUID{s1.ID, s3.ID},
		TierValueMap: &academic.TierValueMapRule{
			TierKey: "semester",
			Mapping: map[string]string{"S1": "S2"},
		},
		EffectiveAt: promoteAt,
	})
	if err != nil {
		t.Fatalf("PreviewBulkPromote missing: %v", err)
	}
	if prevOmitted.Cohorts[1].TargetStatus != academic.BulkPromoteTargetInvalid ||
		prevOmitted.Cohorts[1].ErrorCode == nil || *prevOmitted.Cohorts[1].ErrorCode != academic.ErrCodeTargetMappingMissing {
		t.Fatalf("expected TARGET_MAPPING_MISSING on S3, got %+v", prevOmitted.Cohorts[1])
	}

	// Negative preview: ALREADY_IN_TARGET_GROUP when S1 maps to S1.
	prevSame, err := svc.PreviewBulkPromote(ctx, viewer, academic.BulkPromoteInput{
		SourceGroupIDs: []uuid.UUID{s1.ID},
		TierValueMap: &academic.TierValueMapRule{
			TierKey: "semester",
			Mapping: map[string]string{"S1": "S1"},
		},
		EffectiveAt: promoteAt,
	})
	if err != nil {
		t.Fatalf("PreviewBulkPromote same: %v", err)
	}
	if prevSame.Cohorts[0].ErrorCode == nil || *prevSame.Cohorts[0].ErrorCode != academic.ErrCodeAlreadyInTargetGroup {
		t.Fatalf("expected ALREADY_IN_TARGET_GROUP, got %+v", prevSame.Cohorts[0])
	}

	// Negative preview: INVALID_DATE_RANGE when source_close_date < source.effective_from.
	prevBadDate, err := svc.PreviewBulkPromote(ctx, viewer, academic.BulkPromoteInput{
		SourceGroupIDs:    []uuid.UUID{s1.ID},
		TierOverrides:     map[string]*string{"semester": new("S2")},
		EffectiveAt:       promoteAt,
		CloseSourceGroups: true,
		SourceCloseDate:   func() *time.Time { d := effFrom.AddDate(0, 0, -5); return &d }(),
	})
	if err != nil {
		t.Fatalf("PreviewBulkPromote bad date: %v", err)
	}
	if prevBadDate.Cohorts[0].ErrorCode == nil || *prevBadDate.Cohorts[0].ErrorCode != academic.ErrCodeInvalidDateRange {
		t.Fatalf("expected INVALID_DATE_RANGE, got %+v", prevBadDate.Cohorts[0])
	}

	// Valid preview with 1 excluded student (student 1) and 1 ineligible student (student 54).
	prev, err := svc.PreviewBulkPromote(ctx, viewer, academic.BulkPromoteInput{
		SourceGroupIDs: []uuid.UUID{s1.ID},
		TierValueMap: &academic.TierValueMapRule{
			TierKey: "semester",
			Mapping: map[string]string{"S1": "S2"},
		},
		EffectiveAt:        promoteAt,
		ExcludedStudentIDs: []uuid.UUID{students[1].ID},
	})
	if err != nil {
		t.Fatalf("PreviewBulkPromote valid: %v", err)
	}
	if prev.Totals.Cohorts != 1 || prev.Totals.Eligible != 53 || prev.Totals.Excluded != 1 || prev.Totals.Ineligible != 1 {
		t.Fatalf("unexpected preview totals: %+v", prev.Totals)
	}
	if len(prev.IneligibleStudents) != 1 || prev.IneligibleStudents[0].StudentID != students[54].ID {
		t.Fatalf("expected only student 54 in ineligible_students, got %+v", prev.IneligibleStudents)
	}
	if len(prev.AutoCreateGroups) != 1 {
		t.Fatalf("expected 1 auto_create_group, got %d", len(prev.AutoCreateGroups))
	}

	// Execute without confirm_auto_create_groups -> 409 AUTO_CREATE_CONFIRMATION_REQUIRED.
	_, err = svc.BulkPromoteCohorts(ctx, viewer, academic.BulkPromoteInput{
		SourceGroupIDs: []uuid.UUID{s1.ID},
		TierValueMap: &academic.TierValueMapRule{
			TierKey: "semester",
			Mapping: map[string]string{"S1": "S2"},
		},
		EffectiveAt:             promoteAt,
		ExcludedStudentIDs:      []uuid.UUID{students[1].ID},
		ConfirmAutoCreateGroups: false,
	})
	if domErr, ok := apperr.As(err); !ok || domErr.Code != academic.ErrCodeAutoCreateConfirmationRequired || domErr.Status != http.StatusConflict {
		t.Fatalf("expected 409 AUTO_CREATE_CONFIRMATION_REQUIRED, got %v", err)
	}

	// Execute with confirm_auto_create_groups=true: hold hierarchy advisory lock while concluding
	// student 12 after plan build so chunk 1 hits a mid-chunk conflict, rolls back chunk 1,
	// replays 50 rows in independent TXs (0 SAVEPOINTs), promotes 52 total, excludes 1, and
	// records 2 failures (student 54 ineligible + student 12 concurrent conclude).
	lockConn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire lock conn: %v", err)
	}
	if _, err := lockConn.Exec(ctx, `SELECT pg_advisory_lock(hashtext('academic_hierarchy_levels'))`); err != nil {
		lockConn.Release()
		t.Fatalf("acquire session advisory lock: %v", err)
	}

	type promoteOutcome struct {
		res academic.BulkPromoteResult
		err error
	}
	outcomeCh := make(chan promoteOutcome, 1)
	go func() {
		r, e := svc.BulkPromoteCohorts(ctx, viewer, academic.BulkPromoteInput{
			SourceGroupIDs: []uuid.UUID{s1.ID},
			TierValueMap: &academic.TierValueMapRule{
				TierKey: "semester",
				Mapping: map[string]string{"S1": "S2"},
			},
			EffectiveAt:             promoteAt,
			ExcludedStudentIDs:      []uuid.UUID{students[1].ID},
			ConfirmAutoCreateGroups: true,
		})
		outcomeCh <- promoteOutcome{res: r, err: e}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting int
		if qErr := pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM pg_locks WHERE locktype = 'advisory' AND NOT granted`).Scan(&waiting); qErr != nil {
			lockConn.Release()
			t.Fatalf("poll pg_locks: %v", qErr)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			lockConn.Release()
			t.Fatalf("timed out waiting for BulkPromoteCohorts to block on advisory lock")
		}
		time.Sleep(5 * time.Millisecond)
	}

	if _, err := svc.ConcludePlacement(ctx, students[12].ID, promoteAt.Add(-1*time.Hour)); err != nil {
		lockConn.Release()
		t.Fatalf("concurrent ConcludePlacement on student 12: %v", err)
	}
	if _, err := lockConn.Exec(ctx, `SELECT pg_advisory_unlock(hashtext('academic_hierarchy_levels'))`); err != nil {
		lockConn.Release()
		t.Fatalf("release session advisory lock: %v", err)
	}
	lockConn.Release()

	outcome := <-outcomeCh
	if outcome.err != nil {
		t.Fatalf("BulkPromoteCohorts execute: %v", outcome.err)
	}
	execRes := outcome.res
	if execRes.PromotedCount != 52 || execRes.ExcludedCount != 1 || execRes.FailedCount != 2 || len(execRes.CreatedGroups) != 1 {
		t.Fatalf("unexpected promote result: %+v", execRes)
	}
	s2 := execRes.CreatedGroups[0]

	// ExportRostersCSV on S2: verify UTF-8 BOM, OWASP formula neutralization on student 0, and PROGRESSION-ready headers.
	csvBody, err := svc.ExportRostersCSV(ctx, viewer, []uuid.UUID{s2.ID})
	if err != nil {
		t.Fatalf("ExportRostersCSV: %v", err)
	}
	if !strings.HasPrefix(csvBody, "\xEF\xBB\xBF") {
		t.Fatalf("expected UTF-8 BOM prefix on exported CSV")
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(csvBody, "\xEF\xBB\xBF"))).ReadAll()
	if err != nil {
		t.Fatalf("parse exported CSV: %v", err)
	}
	if len(records) != 53 {
		t.Fatalf("expected header + 52 active students = 53 CSV rows, got %d", len(records))
	}
	wantHeader := []string{"enrollment_number", "email", "name", "college", "batch", "semester", "sub_batch", "effective_at", "effective_from", "effective_to"}
	if strings.Join(records[0], ",") != strings.Join(wantHeader, ",") {
		t.Fatalf("unexpected CSV header: %v", records[0])
	}
	foundSanitized := false
	for _, rec := range records[1:] {
		if rec[0] == "ENR-000" {
			if rec[2] != "'=CMD('calc')" {
				t.Fatalf("expected OWASP formula neutralization on name, got %q", rec[2])
			}
			foundSanitized = true
		}
	}
	if !foundSanitized {
		t.Fatalf("did not find ENR-000 in exported roster CSV")
	}

	// BulkConcludeCohorts on S2: exclude student 2, conclude remaining 51, and close S2.
	concludeAt := promoteAt.Add(12 * time.Hour)
	concRes, err := svc.BulkConcludeCohorts(ctx, viewer, academic.BulkConcludeInput{
		SourceGroupIDs:     []uuid.UUID{s2.ID},
		EffectiveAt:        concludeAt,
		ExcludedStudentIDs: []uuid.UUID{students[2].ID},
		CloseSourceGroups:  true,
	})
	if err != nil {
		t.Fatalf("BulkConcludeCohorts: %v", err)
	}
	if concRes.ConcludedCount != 51 || concRes.ExcludedCount != 1 || concRes.FailedCount != 0 || concRes.ClosedSourceCount != 1 {
		t.Fatalf("unexpected conclude result: %+v", concRes)
	}

	// BulkMapSubjectsToGroups: map 2 subjects onto 2 groups, then re-run idempotently.
	sub1, err := svc.CreateSubject(ctx, "CS201", "Data Structures")
	if err != nil {
		t.Fatalf("CreateSubject 1: %v", err)
	}
	sub2, err := svc.CreateSubject(ctx, "CS202", "Operating Systems")
	if err != nil {
		t.Fatalf("CreateSubject 2: %v", err)
	}
	map1, err := svc.BulkMapSubjectsToGroups(ctx, []uuid.UUID{sub1.ID, sub2.ID}, []uuid.UUID{s1.ID, s2.ID})
	if err != nil || map1.NewlyMappedCount != 4 || map1.TotalPairs != 4 {
		t.Fatalf("unexpected first BulkMapSubjectsToGroups: %+v err=%v", map1, err)
	}
	map2, err := svc.BulkMapSubjectsToGroups(ctx, []uuid.UUID{sub1.ID, sub2.ID}, []uuid.UUID{s1.ID, s2.ID})
	if err != nil || map2.NewlyMappedCount != 0 || map2.TotalPairs != 4 {
		t.Fatalf("unexpected second BulkMapSubjectsToGroups: %+v err=%v", map2, err)
	}
}
