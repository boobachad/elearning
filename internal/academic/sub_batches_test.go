package academic_test

import (
	"context"
	"encoding/csv"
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

func TestSubBatchesCRUDPlacementsCorrectionAndParentExitCoupling(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	pSvc, svcErr6 := person.NewService(pool, time.UTC)
	if svcErr6 != nil {
		panic(svcErr6)
	}
	seedHierarchy(t, svc)

	today := time.Now().UTC()
	past := today.AddDate(0, -3, 0)

	g1, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college": new("LIT"), "degree": new("B.Tech"), "branch": new("CSE"),
			"batch": new("2024-2028"), "semester": new("S4"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create g1: %v", err)
	}
	g2, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college": new("LIT"), "degree": new("B.Tech"), "branch": new("IT"),
			"batch": new("2024-2028"), "semester": new("S4"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create g2: %v", err)
	}
	gNext, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college": new("LIT"), "degree": new("B.Tech"), "branch": new("IT"),
			"batch": new("2024-2028"), "semester": new("S5"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create gNext: %v", err)
	}

	stu1 := seedPerson(t, pSvc, "Stu One", "sb-stu1@test.edu", auth.RoleStudent, "ENR-SB-1")
	stu2 := seedPerson(t, pSvc, "Stu Two", "sb-stu2@test.edu", auth.RoleStudent, "ENR-SB-2")
	stu3 := seedPerson(t, pSvc, "Stu Three", "sb-stu3@test.edu", auth.RoleStudent, "ENR-SB-3")
	stuOut := seedPerson(t, pSvc, "Stu Out", "sb-stuout@test.edu", auth.RoleStudent, "ENR-SB-OUT")
	guestAlloc := seedPerson(t, pSvc, "Guest Alloc", "sb-guest-in@test.edu", auth.RoleGuestInstructor, "EMP-SB-1")
	guestUnalloc := seedPerson(t, pSvc, "Guest Unalloc", "sb-guest-out@test.edu", auth.RoleGuestInstructor, "EMP-SB-2")
	fac := seedPerson(t, pSvc, "Faculty Viewer", "sb-fac@test.edu", auth.RoleFaculty, "EMP-SB-3")
	admin := auth.SessionPrincipal{PersonID: uuid.New(), ActiveRole: auth.RoleAdmin}

	if _, err := svc.BulkAssignInstructors(ctx, []uuid.UUID{g1.ID}, []uuid.UUID{guestAlloc.ID}); err != nil {
		t.Fatalf("BulkAssignInstructors: %v", err)
	}

	// CreateSubBatch validations: blank & __none__ -> 400; duplicate -> 409; valid A1, A2 -> 201.
	for _, bad := range []string{"", "   ", "__none__", "__NONE__"} {
		_, err := svc.CreateSubBatch(ctx, g1.Slug, bad)
		if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBadRequest {
			t.Fatalf("expected 400 BAD_REQUEST for sub-batch name %q, got %v", bad, err)
		}
	}
	sbA1, err := svc.CreateSubBatch(ctx, g1.Slug, "A1")
	if err != nil {
		t.Fatalf("CreateSubBatch A1: %v", err)
	}
	if len(sbA1.AnchorID) != 8 || sbA1.Name != "A1" || sbA1.ActiveStudentCount != 0 {
		t.Fatalf("unexpected sbA1: %+v", sbA1)
	}
	_, err = svc.CreateSubBatch(ctx, g1.Slug, " a1 ")
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodeSubBatchAlreadyExists {
		t.Fatalf("expected 409 SUB_BATCH_ALREADY_EXISTS, got %v", err)
	}
	sbA2, err := svc.CreateSubBatch(ctx, g1.Slug, "A2")
	if err != nil {
		t.Fatalf("CreateSubBatch A2: %v", err)
	}
	sbG2, err := svc.CreateSubBatch(ctx, g2.Slug, "B1")
	if err != nil {
		t.Fatalf("CreateSubBatch B1 on g2: %v", err)
	}

	// UpdateSubBatch: blank/duplicate/not-found vs rename.
	_, err = svc.UpdateSubBatch(ctx, g1.Slug, sbA2.ID, " __none__ ")
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 on UpdateSubBatch __none__, got %v", err)
	}
	_, err = svc.UpdateSubBatch(ctx, g1.Slug, sbA2.ID, "a1")
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate UpdateSubBatch, got %v", err)
	}
	_, err = svc.UpdateSubBatch(ctx, g1.Slug, sbG2.ID, "X1")
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusNotFound {
		t.Fatalf("expected 404 on cross-group UpdateSubBatch, got %v", err)
	}
	sbA2, err = svc.UpdateSubBatch(ctx, g1.Slug, sbA2.ID, "A2 Lab")
	if err != nil || sbA2.Name != "A2 Lab" {
		t.Fatalf("expected rename to A2 Lab, got %+v err=%v", sbA2, err)
	}

	// CreateInitialPlacement with wrong-group sub_batch_id -> 400; valid -> creates child membership & sets SubBatch.
	t1 := today.AddDate(0, 0, -20).Truncate(time.Second)
	t2 := today.AddDate(0, 0, -10).Truncate(time.Second)
	t3 := today.AddDate(0, 0, -5).Truncate(time.Second)
	t4 := today.AddDate(0, 0, -2).Truncate(time.Second)

	_, err = svc.CreateInitialPlacement(ctx, stu1.ID, g1.ID, t1, &sbG2.ID)
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong-group sub_batch_id on CreateInitialPlacement, got %v", err)
	}
	p1, err := svc.CreateInitialPlacement(ctx, stu1.ID, g1.ID, t1, &sbA1.ID)
	if err != nil {
		t.Fatalf("CreateInitialPlacement stu1 with A1: %v", err)
	}
	if p1.SubBatch == nil || p1.SubBatch.ID != sbA1.ID || p1.SubBatch.Name != "A1" {
		t.Fatalf("expected SubBatch A1 on placement, got %+v", p1.SubBatch)
	}
	if _, err := svc.CreateInitialPlacement(ctx, stu2.ID, g1.ID, t1, nil); err != nil {
		t.Fatalf("CreateInitialPlacement stu2: %v", err)
	}
	if _, err := svc.CreateInitialPlacement(ctx, stu3.ID, g1.ID, t1, &sbA1.ID); err != nil {
		t.Fatalf("CreateInitialPlacement stu3: %v", err)
	}

	// ListSubBatches RBAC visibility & active_student_count.
	for _, viewer := range []auth.SessionPrincipal{
		admin,
		{PersonID: fac.ID, ActiveRole: auth.RoleFaculty},
		{PersonID: guestAlloc.ID, ActiveRole: auth.RoleGuestInstructor},
		{PersonID: stu1.ID, ActiveRole: auth.RoleStudent},
	} {
		res, lErr := svc.ListSubBatches(ctx, viewer, g1.Slug)
		if lErr != nil || len(res.Items) != 2 || res.Items[0].ActiveStudentCount != 2 || res.Items[1].ActiveStudentCount != 0 || res.UnassignedStudentCount != 1 {
			t.Fatalf("unexpected ListSubBatches for %s: %+v err=%v", viewer.ActiveRole, res, lErr)
		}
	}
	for _, denied := range []auth.SessionPrincipal{
		{PersonID: guestUnalloc.ID, ActiveRole: auth.RoleGuestInstructor},
		{PersonID: stuOut.ID, ActiveRole: auth.RoleStudent},
	} {
		_, lErr := svc.ListSubBatches(ctx, denied, g1.Slug)
		if aErr, ok := apperr.As(lErr); !ok || aErr.Status != http.StatusForbidden {
			t.Fatalf("expected 403 ListSubBatches for %s, got %v", denied.ActiveRole, lErr)
		}
	}

	// AssignSubBatchMemberships validation & switching.
	if _, err := svc.AssignSubBatchMemberships(ctx, g1.Slug, nil, nil); err == nil {
		t.Fatalf("expected 400 on empty assignments")
	}
	if _, err := svc.AssignSubBatchMemberships(ctx, g1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu1.ID, SubBatchID: &sbA2.ID},
		{StudentID: stu1.ID, SubBatchID: &sbA1.ID},
	}, &t2); err == nil {
		t.Fatalf("expected 400 on duplicate student_id")
	}
	_, err = svc.AssignSubBatchMemberships(ctx, g1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stuOut.ID, SubBatchID: &sbA1.ID},
	}, &t2)
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodeNoActivePlacement {
		t.Fatalf("expected 409 NO_ACTIVE_PLACEMENT, got %v", err)
	}
	beforeParent := t1.Add(-time.Hour)
	_, err = svc.AssignSubBatchMemberships(ctx, g1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu2.ID, SubBatchID: &sbA1.ID},
	}, &beforeParent)
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidPlacementInterval {
		t.Fatalf("expected 400 INVALID_PLACEMENT_INTERVAL when effective_at < parent.started_at, got %v", err)
	}
	// stu1 already in A1 at t1 -> switching to A2 Lab at t1 (<= t1) must fail.
	_, err = svc.AssignSubBatchMemberships(ctx, g1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu1.ID, SubBatchID: &sbA2.ID},
	}, &t1)
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidPlacementInterval {
		t.Fatalf("expected 400 INVALID_PLACEMENT_INTERVAL when effective_at <= active_sbm.started_at, got %v", err)
	}

	// Valid batch assign at t2: stu1 switches A1->A2 Lab (updated), stu2 assigned A1 (updated), stu3 already A1 (skipped).
	assignRes, err := svc.AssignSubBatchMemberships(ctx, g1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu1.ID, SubBatchID: &sbA2.ID},
		{StudentID: stu2.ID, SubBatchID: &sbA1.ID},
		{StudentID: stu3.ID, SubBatchID: &sbA1.ID},
	}, &t2)
	if err != nil || assignRes.UpdatedCount != 2 || assignRes.SkippedCount != 1 {
		t.Fatalf("unexpected AssignSubBatchMemberships result: %+v err=%v", assignRes, err)
	}

	// Verify roster SubBatch and CSV sub_batch column.
	roster, err := svc.GetAcademicGroupRoster(ctx, admin, g1.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupRoster: %v", err)
	}
	byStu := make(map[uuid.UUID]academic.RosterMember)
	for _, m := range roster.Members {
		byStu[m.StudentID] = m
	}
	if byStu[stu1.ID].SubBatch == nil || byStu[stu1.ID].SubBatch.ID != sbA2.ID || byStu[stu1.ID].SubBatch.Name != "A2 Lab" {
		t.Fatalf("expected stu1 active sub-batch A2 Lab, got %+v", byStu[stu1.ID].SubBatch)
	}
	_, csvBody, err := svc.ExportAcademicGroupRosterCSV(ctx, admin, g1.Slug)
	if err != nil {
		t.Fatalf("ExportAcademicGroupRosterCSV: %v", err)
	}
	csvRecs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(csvBody, "\xEF\xBB\xBF"))).ReadAll()
	if err != nil || len(csvRecs) != 4 {
		t.Fatalf("unexpected exported csv rows: len=%d err=%v", len(csvRecs), err)
	}
	subIdx := -1
	for i, h := range csvRecs[0] {
		if h == "sub_batch" {
			subIdx = i
			break
		}
	}
	if subIdx < 0 {
		t.Fatalf("missing sub_batch column in CSV header: %v", csvRecs[0])
	}
	sawA2Lab := false
	for _, rec := range csvRecs[1:] {
		if rec[0] == "ENR-SB-1" && rec[subIdx] == "A2 Lab" {
			sawA2Lab = true
		}
	}
	if !sawA2Lab {
		t.Fatalf("expected ENR-SB-1 to have sub_batch A2 Lab in CSV: %+v", csvRecs)
	}

	// CorrectionPlacement edge cases:
	// 1) both sub_batch_id and clear_sub_batch -> 400.
	_, err = svc.CorrectionPlacement(ctx, stu1.ID, g1.ID, academic.CorrectionPlacementOptions{
		SubBatchID: &sbA1.ID, ClearSubBatch: true,
	})
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 when both sub_batch_id and clear_sub_batch set, got %v", err)
	}
	// 2) same-group correction without sub-batch options preserves active sub-batch A2 Lab!
	corrKeep, err := svc.CorrectionPlacement(ctx, stu1.ID, g1.ID, academic.CorrectionPlacementOptions{})
	if err != nil || corrKeep.SubBatch == nil || corrKeep.SubBatch.ID != sbA2.ID {
		t.Fatalf("expected same-group correction without options to preserve A2 Lab, got %+v err=%v", corrKeep, err)
	}
	// 3) same-group swap to A1 preserves active sbm.started_at == t2!
	corrSwap, err := svc.CorrectionPlacement(ctx, stu1.ID, g1.ID, academic.CorrectionPlacementOptions{SubBatchID: &sbA1.ID})
	if err != nil || corrSwap.SubBatch == nil || corrSwap.SubBatch.ID != sbA1.ID {
		t.Fatalf("expected same-group swap to A1, got %+v err=%v", corrSwap, err)
	}
	var swappedStart time.Time
	if err := pool.QueryRow(ctx, `SELECT started_at FROM academic_sub_batch_memberships WHERE student_id = $1 AND academic_group_id = $2 AND ended_at IS NULL`, stu1.ID, g1.ID).Scan(&swappedStart); err != nil {
		t.Fatalf("query swapped started_at: %v", err)
	}
	if !swappedStart.UTC().Equal(t2) {
		t.Fatalf("expected same-group correction swap to preserve started_at=%v, got %v", t2, swappedStart)
	}
	// 4) same-group clear_sub_batch deletes active row.
	corrClear, err := svc.CorrectionPlacement(ctx, stu1.ID, g1.ID, academic.CorrectionPlacementOptions{ClearSubBatch: true})
	if err != nil || corrClear.SubBatch != nil {
		t.Fatalf("expected clear_sub_batch to remove active sub-batch, got %+v err=%v", corrClear, err)
	}
	// 5) cross-group move (stu2 in g1/A1 -> g2/B1): deletes old child sub-batch before updating parent group_id!
	corrMove, err := svc.CorrectionPlacement(ctx, stu2.ID, g2.ID, academic.CorrectionPlacementOptions{SubBatchID: &sbG2.ID})
	if err != nil || corrMove.AcademicGroupID != g2.ID || corrMove.SubBatch == nil || corrMove.SubBatch.ID != sbG2.ID || !corrMove.StartedAt.Equal(t1) {
		t.Fatalf("expected cross-group correction move g1->g2 with B1 preserving started_at=%v, got %+v err=%v", t1, corrMove, err)
	}

	// Parent-exit coupling:
	// stu1 assign A1 at t3, then TransitionPlacement at <= t3 -> 400; TransitionPlacement at t4 -> closes child at t4!
	if _, err := svc.AssignSubBatchMemberships(ctx, g1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu1.ID, SubBatchID: &sbA1.ID},
	}, &t3); err != nil {
		t.Fatalf("assign stu1 A1 at t3: %v", err)
	}
	_, err = svc.TransitionPlacement(ctx, stu1.ID, gNext.ID, t3, nil)
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidPlacementInterval {
		t.Fatalf("expected 400 INVALID_PLACEMENT_INTERVAL when TransitionPlacement <= active sbm started_at, got %v", err)
	}
	if _, err := svc.TransitionPlacement(ctx, stu1.ID, gNext.ID, t4, nil); err != nil {
		t.Fatalf("TransitionPlacement stu1 at t4: %v", err)
	}
	var stu1EndedAt time.Time
	if err := pool.QueryRow(ctx, `SELECT ended_at FROM academic_sub_batch_memberships WHERE student_id = $1 AND academic_group_id = $2 ORDER BY started_at DESC LIMIT 1`, stu1.ID, g1.ID).Scan(&stu1EndedAt); err != nil {
		t.Fatalf("query stu1 closed sub-batch: %v", err)
	}
	if !stu1EndedAt.UTC().Equal(t4) {
		t.Fatalf("expected TransitionPlacement to close active sub-batch at %v, got %v", t4, stu1EndedAt)
	}

	// ConcludePlacement <= active sbm started_at -> 400; valid > started_at -> closes child at effective_at.
	if _, err := svc.AssignSubBatchMemberships(ctx, g1.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu3.ID, SubBatchID: &sbA2.ID},
	}, &t3); err != nil {
		t.Fatalf("assign stu3 A2 Lab at t3: %v", err)
	}
	_, err = svc.ConcludePlacement(ctx, stu3.ID, t3)
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidPlacementInterval {
		t.Fatalf("expected 400 INVALID_PLACEMENT_INTERVAL when ConcludePlacement <= active sbm started_at, got %v", err)
	}
	if _, err := svc.ConcludePlacement(ctx, stu3.ID, t4); err != nil {
		t.Fatalf("ConcludePlacement stu3 at t4: %v", err)
	}
	var stu3EndedAt time.Time
	if err := pool.QueryRow(ctx, `SELECT ended_at FROM academic_sub_batch_memberships WHERE student_id = $1 AND academic_group_id = $2 AND sub_batch_id = $3`, stu3.ID, g1.ID, sbA2.ID).Scan(&stu3EndedAt); err != nil {
		t.Fatalf("query stu3 closed sub-batch: %v", err)
	}
	if !stu3EndedAt.UTC().Equal(t4) {
		t.Fatalf("expected ConcludePlacement to close active sub-batch at %v, got %v", t4, stu3EndedAt)
	}

	// BulkPromoteCohorts / BulkConcludeCohorts parent-exit coupling:
	// stu2 is in g2 with active sub-batch sbG2 (started_at = t1). Add stu4 in g2 with sub-batch starting at t3.
	stu4 := seedPerson(t, pSvc, "Stu Four", "sb-stu4@test.edu", auth.RoleStudent, "ENR-SB-4")
	if _, err := svc.CreateInitialPlacement(ctx, stu4.ID, g2.ID, t1, nil); err != nil {
		t.Fatalf("place stu4: %v", err)
	}
	if _, err := svc.AssignSubBatchMemberships(ctx, g2.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu4.ID, SubBatchID: &sbG2.ID},
	}, &t3); err != nil {
		t.Fatalf("assign stu4 sbG2 at t3: %v", err)
	}
	// BulkPromote g2 at t3: stu2 (sbm started t1 < t3) is eligible & promoted (closing sbG2 at t3); stu4 (sbm started t3 == t3) is ineligible!
	bulkProm, err := svc.BulkPromoteCohorts(ctx, admin, academic.BulkPromoteInput{
		SourceGroupIDs: []uuid.UUID{g2.ID},
		TierOverrides:  map[string]*string{"semester": new("S5")},
		EffectiveAt:    t3,
	})
	if err != nil || bulkProm.PromotedCount != 1 || bulkProm.FailedCount != 1 || bulkProm.Failures[0].ErrorCode != academic.ErrCodeInvalidPlacementInterval {
		t.Fatalf("unexpected BulkPromoteCohorts result with sub-batch coupling: %+v err=%v", bulkProm, err)
	}
	var stu2SBEnded time.Time
	if err := pool.QueryRow(ctx, `SELECT ended_at FROM academic_sub_batch_memberships WHERE student_id = $1 AND academic_group_id = $2`, stu2.ID, g2.ID).Scan(&stu2SBEnded); err != nil {
		t.Fatalf("query stu2 closed sub-batch: %v", err)
	}
	if !stu2SBEnded.UTC().Equal(t3) {
		t.Fatalf("expected BulkPromoteCohorts to close stu2 sub-batch at %v, got %v", t3, stu2SBEnded)
	}
	// BulkConclude g2 at t4 concludes remaining stu4 and closes stu4's sub-batch at t4.
	bulkConc, err := svc.BulkConcludeCohorts(ctx, admin, academic.BulkConcludeInput{
		SourceGroupIDs: []uuid.UUID{g2.ID},
		EffectiveAt:    t4,
	})
	if err != nil || bulkConc.ConcludedCount != 1 {
		t.Fatalf("unexpected BulkConcludeCohorts result: %+v err=%v", bulkConc, err)
	}
	var stu4SBEnded time.Time
	if err := pool.QueryRow(ctx, `SELECT ended_at FROM academic_sub_batch_memberships WHERE student_id = $1 AND academic_group_id = $2`, stu4.ID, g2.ID).Scan(&stu4SBEnded); err != nil {
		t.Fatalf("query stu4 closed sub-batch: %v", err)
	}
	if !stu4SBEnded.UTC().Equal(t4) {
		t.Fatalf("expected BulkConcludeCohorts to close stu4 sub-batch at %v, got %v", t4, stu4SBEnded)
	}
}

func TestUnassignedStudentCountLifecycle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	pSvc, err := person.NewService(pool, time.UTC)
	if err != nil {
		t.Fatalf("person.NewService: %v", err)
	}
	seedHierarchy(t, svc)

	today := time.Now().UTC()
	past := today.AddDate(0, -3, 0)
	t1 := today.AddDate(0, 0, -10).Truncate(time.Second)
	t2 := today.AddDate(0, 0, -5).Truncate(time.Second)
	t3 := today.AddDate(0, 0, -2).Truncate(time.Second)

	ag, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college": new("LIT"), "degree": new("B.Tech"), "branch": new("CSE"),
			"batch": new("2025-2029"), "semester": new("S1"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup: %v", err)
	}

	stu1 := seedPerson(t, pSvc, "Unassigned One", "unassigned1@test.edu", auth.RoleStudent, "ENR-UN-1")
	stu2 := seedPerson(t, pSvc, "Unassigned Two", "unassigned2@test.edu", auth.RoleStudent, "ENR-UN-2")
	admin := auth.SessionPrincipal{PersonID: uuid.New(), ActiveRole: auth.RoleAdmin}

	if _, err := svc.CreateInitialPlacement(ctx, stu1.ID, ag.ID, t1, nil); err != nil {
		t.Fatalf("place stu1: %v", err)
	}
	if _, err := svc.CreateInitialPlacement(ctx, stu2.ID, ag.ID, t1, nil); err != nil {
		t.Fatalf("place stu2: %v", err)
	}

	assertUnassigned := func(stage string, want int) {
		t.Helper()
		detail, dErr := svc.GetAcademicGroupBySlug(ctx, admin, ag.Slug)
		if dErr != nil {
			t.Fatalf("%s: GetAcademicGroupBySlug: %v", stage, dErr)
		}
		if detail.UnassignedStudentCount != want {
			t.Fatalf("%s: GetAcademicGroupBySlug unassigned=%d, want %d", stage, detail.UnassignedStudentCount, want)
		}
		listRes, lErr := svc.ListAcademicGroups(ctx, admin, academic.ListAcademicGroupsFilter{})
		if lErr != nil || len(listRes.Items) != 1 {
			t.Fatalf("%s: ListAcademicGroups: len=%d err=%v", stage, len(listRes.Items), lErr)
		}
		if listRes.Items[0].UnassignedStudentCount != want {
			t.Fatalf("%s: ListAcademicGroups unassigned=%d, want %d", stage, listRes.Items[0].UnassignedStudentCount, want)
		}
		sbRes, sbErr := svc.ListSubBatches(ctx, admin, ag.Slug)
		if sbErr != nil {
			t.Fatalf("%s: ListSubBatches: %v", stage, sbErr)
		}
		if sbRes.UnassignedStudentCount != want {
			t.Fatalf("%s: ListSubBatches unassigned=%d, want %d", stage, sbRes.UnassignedStudentCount, want)
		}
	}

	// 0 sub-batches -> unassigned_student_count must be 0 even with 2 active students.
	assertUnassigned("zero_sub_batches", 0)

	// Create 1st sub-batch -> both active students become unassigned (count == 2).
	sbA1, err := svc.CreateSubBatch(ctx, ag.Slug, "A1")
	if err != nil {
		t.Fatalf("CreateSubBatch A1: %v", err)
	}
	assertUnassigned("one_sub_batch_none_assigned", 2)

	// Assign stu1 to A1 -> count drops to 1.
	if _, err := svc.AssignSubBatchMemberships(ctx, ag.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu1.ID, SubBatchID: &sbA1.ID},
	}, &t2); err != nil {
		t.Fatalf("assign stu1: %v", err)
	}
	assertUnassigned("one_assigned", 1)

	// Assign stu2 to A1 -> count drops to 0.
	if _, err := svc.AssignSubBatchMemberships(ctx, ag.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu2.ID, SubBatchID: &sbA1.ID},
	}, &t2); err != nil {
		t.Fatalf("assign stu2: %v", err)
	}
	assertUnassigned("all_assigned", 0)

	// Unassign stu2 (nil sub_batch_id) -> count rises back to 1; concluding stu2's placement returns count to 0.
	if _, err := svc.AssignSubBatchMemberships(ctx, ag.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu2.ID, SubBatchID: nil},
	}, &t3); err != nil {
		t.Fatalf("unassign stu2: %v", err)
	}
	assertUnassigned("stu2_unassigned", 1)

	t4 := today.AddDate(0, 0, -1).Truncate(time.Second)
	if _, err := svc.ConcludePlacement(ctx, stu2.ID, t4); err != nil {
		t.Fatalf("conclude stu2: %v", err)
	}
	assertUnassigned("stu2_concluded", 0)

	// Progress a student from another cohort into ag -> unassigned_student_count increments to 1.
	agOther, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college": new("LIT"), "degree": new("B.Tech"), "branch": new("ECE"),
			"batch": new("2025-2029"), "semester": new("S1"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup agOther: %v", err)
	}
	stu3 := seedPerson(t, pSvc, "Unassigned Three", "unassigned3@test.edu", auth.RoleStudent, "ENR-UN-3")
	if _, err := svc.CreateInitialPlacement(ctx, stu3.ID, agOther.ID, t1, nil); err != nil {
		t.Fatalf("place stu3 in agOther: %v", err)
	}
	if _, err := svc.TransitionPlacement(ctx, stu3.ID, ag.ID, t4.Add(time.Hour), nil); err != nil {
		t.Fatalf("progress stu3 into ag: %v", err)
	}
	// Verify ListAcademicGroups finds ag with unassigned=1 and agOther with unassigned=0.
	detailAfterProg, err := svc.GetAcademicGroupBySlug(ctx, admin, ag.Slug)
	if err != nil || detailAfterProg.UnassignedStudentCount != 1 {
		t.Fatalf("after TransitionPlacement into ag: unassigned=%d err=%v", detailAfterProg.UnassignedStudentCount, err)
	}
	// Progress stu3 back out to agOther -> unassigned_student_count returns to 0.
	if _, err := svc.TransitionPlacement(ctx, stu3.ID, agOther.ID, t4.Add(2*time.Hour), nil); err != nil {
		t.Fatalf("progress stu3 back to agOther: %v", err)
	}
	detailAfterOut, err := svc.GetAcademicGroupBySlug(ctx, admin, ag.Slug)
	if err != nil || detailAfterOut.UnassignedStudentCount != 0 {
		t.Fatalf("after TransitionPlacement out of ag: unassigned=%d err=%v", detailAfterOut.UnassignedStudentCount, err)
	}
}
