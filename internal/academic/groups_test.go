package academic_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/apperr"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
)

func TestAcademicGroupsPrefixQueryNoneAndBulkClose(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	seedHierarchy(t, svc)

	today := time.Now().UTC()
	past := today.AddDate(0, -6, 0)
	closedEnd := today.AddDate(0, -1, 0)
	future := today.AddDate(0, 1, 0)

	g1, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"degree":   new("B.Tech"),
			"branch":   new("CS-A"),
			"batch":    new("2023-2027"),
			"semester": new("S3"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create g1: %v", err)
	}
	if len(g1.AnchorID) != 8 {
		t.Fatalf("expected 8-char anchor_id, got %q", g1.AnchorID)
	}

	// Distinct punctuation ("CS A" vs "CS-A") must not collide.
	g2, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":        new("LIT"),
			"degree":         new("B.Tech"),
			"branch":         new("CS A"),
			"specialization": new("AI & ML"),
			"batch":          new("2023-2027"),
			"semester":       new("S3"),
		},
		EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create g2: %v", err)
	}

	// Case-insensitive duplicate must fail with 409.
	_, err = svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new(" lit "),
			"degree":   new("b.tech"),
			"branch":   new("cs-a"),
			"batch":    new("2023-2027"),
			"semester": new("s3"),
		},
		EffectiveFrom: past,
	})
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusConflict {
		t.Fatalf("expected 409 duplicate group, got %v", err)
	}

	// Closed group & NOT_STARTED group.
	gClosed, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("SOE"),
			"degree":   new("B.Tech"),
			"branch":   new("ME"),
			"batch":    new("2022-2026"),
			"semester": new("S2"),
		},
		EffectiveFrom: past,
		EffectiveTo:   &closedEnd,
	})
	if err != nil || gClosed.LifecycleState != academic.LifecycleClosed {
		t.Fatalf("expected CLOSED gClosed, got state=%s err=%v", gClosed.LifecycleState, err)
	}

	gFuture, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"degree":   new("B.Tech"),
			"branch":   new("CSE"),
			"batch":    new("2026-2030"),
			"semester": new("S1"),
		},
		EffectiveFrom: future,
	})
	if err != nil || gFuture.LifecycleState != academic.LifecycleNotStarted {
		t.Fatalf("expected NOT_STARTED gFuture, got state=%s err=%v", gFuture.LifecycleState, err)
	}

	viewer := adminPrincipal(uuid.New())

	// Sparse filter: college=lit + batch=2023-2027 + specialization=__none__ -> matches only g1.
	noneRes, err := svc.ListAcademicGroups(ctx, viewer, academic.ListAcademicGroupsFilter{
		Tiers: map[string]string{
			"college":        "LIT",
			"batch":          "2023-2027",
			"specialization": "(None)",
		},
	})
	if err != nil {
		t.Fatalf("ListAcademicGroups sparse none query: %v", err)
	}
	if len(noneRes.Items) != 1 || noneRes.Items[0].ID != g1.ID || noneRes.TotalCount != 1 {
		t.Fatalf("expected only g1 for (None) specialization filter, got %+v", noneRes)
	}

	// Tier options with college=LIT & batch=2023-2027 should report specialization has_none=true & ["AI & ML"].
	opts, err := svc.GetAcademicGroupTierOptions(ctx, viewer, academic.ListAcademicGroupsFilter{
		Tiers: map[string]string{
			"college": "LIT",
			"batch":   "2023-2027",
		},
	})
	if err != nil {
		t.Fatalf("GetAcademicGroupTierOptions failed: %v", err)
	}
	var specOpt academic.TierLevelOptions
	for _, o := range opts {
		if o.Key == "specialization" {
			specOpt = o
		}
	}
	if !specOpt.HasNone || specOpt.NoneCount != 1 || len(specOpt.Values) != 1 || specOpt.Values[0] != "AI & ML" || specOpt.ValueCounts["AI & ML"] != 1 {
		t.Fatalf("unexpected specialization tier options: %+v", specOpt)
	}

	// Resolve by canonical slug.
	fetched, err := svc.GetAcademicGroupBySlug(ctx, viewer, g2.Slug)
	if err != nil || fetched.ID != g2.ID {
		t.Fatalf("expected GetAcademicGroupBySlug(%s) to return g2, got err=%v id=%v", g2.Slug, err, fetched.ID)
	}

	// Lossless key-sorted canonical_key + search_text query with '&'.
	wantG1CK := "batch=2023-2027|branch=cs-a|college=lit|degree=b.tech|semester=s3"
	if g1.CanonicalKey != wantG1CK {
		t.Fatalf("expected lossless canonical_key %q, got %q", wantG1CK, g1.CanonicalKey)
	}
	searchMatches, err := svc.ListAcademicGroups(ctx, viewer, academic.ListAcademicGroupsFilter{
		Query:     "AI & ML",
		Lifecycle: academic.LifecycleOpen,
	})
	if err != nil {
		t.Fatalf("ListAcademicGroups search query failed: %v", err)
	}
	if len(searchMatches.Items) != 1 || searchMatches.Items[0].ID != g2.ID || searchMatches.TotalCount != 1 {
		t.Fatalf("expected only g2 for q='AI & ML', got %+v", searchMatches)
	}

	// Bulk close g1 (OPEN), gClosed (CLOSED), gFuture (NOT_STARTED) -> updates 1, skips 2.
	todayNorm := academic.NormalizeDate(today)
	tomorrow := todayNorm.AddDate(0, 0, 1)
	yesterday := todayNorm.AddDate(0, 0, -1)
	beforeG1From := academic.NormalizeDate(g1.EffectiveFrom).AddDate(0, 0, -1)

	if _, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{g1.ID}, false, &todayNorm); err == nil {
		t.Fatalf("expected 400 BAD_REQUEST when close_now=false with today")
	} else if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected 400 BAD_REQUEST, got %v", err)
	}
	if _, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{g1.ID}, false, &yesterday); err == nil {
		t.Fatalf("expected 400 BAD_REQUEST when close_now=false with yesterday")
	} else if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected 400 BAD_REQUEST, got %v", err)
	}
	if _, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{g1.ID}, true, &tomorrow); err == nil {
		t.Fatalf("expected 400 BAD_REQUEST when close_now=true with future effective_to")
	} else if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected 400 BAD_REQUEST, got %v", err)
	}
	if _, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{g1.ID}, true, &beforeG1From); err == nil {
		t.Fatalf("expected 400 INVALID_DATE_RANGE when effective_to < effective_from")
	} else if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidDateRange {
		t.Fatalf("expected 400 INVALID_DATE_RANGE, got %v", err)
	}

	bulkRes, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{g1.ID, gClosed.ID, gFuture.ID}, false, &tomorrow)
	if err != nil {
		t.Fatalf("BulkCloseAcademicGroups failed: %v", err)
	}
	if bulkRes.UpdatedCount != 1 || len(bulkRes.SkippedIDs) != 2 {
		t.Fatalf("expected 1 updated and 2 skipped, got %+v", bulkRes)
	}
}

func TestBatchCreateAcademicGroups(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	seedHierarchy(t, svc)

	today := academic.NormalizeDate(time.Now().UTC())
	yesterday := today.AddDate(0, 0, -1)

	// Invalid date range.
	_, err := svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
		FixedTiers:    map[string]*string{"college": new("LIT"), "degree": new("B.Tech"), "batch": new("2023-2027")},
		VaryingTiers:  map[string][]string{"branch": {"CSE"}, "semester": {"S1"}},
		EffectiveFrom: today,
		EffectiveTo:   &yesterday,
	})
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeInvalidDateRange {
		t.Fatalf("expected 400 INVALID_DATE_RANGE, got %v", err)
	}

	// Empty varying combinations -> 400 BAD_REQUEST.
	_, err = svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
		FixedTiers:    map[string]*string{"college": new("LIT"), "degree": new("B.Tech"), "batch": new("2023-2027")},
		VaryingTiers:  map[string][]string{},
		EffectiveFrom: today,
	})
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected 400 BAD_REQUEST for empty varying_tiers, got %v", err)
	}

	// Overlapping key in fixed_tiers and varying_tiers -> 400 BAD_REQUEST.
	_, err = svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
		FixedTiers:    map[string]*string{"college": new("LIT"), "degree": new("B.Tech"), "branch": new("CSE"), "batch": new("2023-2027")},
		VaryingTiers:  map[string][]string{"branch": {"ECE"}, "semester": {"S1"}},
		EffectiveFrom: today,
	})
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected 400 BAD_REQUEST for overlapping key, got %v", err)
	}

	// > 200 combinations -> 400 BATCH_LIMIT_EXCEEDED prior to DB write.
	over := make([]string, 201)
	for i := range over {
		over[i] = fmt.Sprintf("S%03d", i+1)
	}
	_, err = svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
		FixedTiers:    map[string]*string{"college": new("LIT"), "degree": new("B.Tech"), "branch": new("CSE"), "batch": new("2023-2027")},
		VaryingTiers:  map[string][]string{"semester": over},
		EffectiveFrom: today,
	})
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBatchLimitExceeded {
		t.Fatalf("expected 400 BATCH_LIMIT_EXCEEDED, got %v", err)
	}

	// Create 2x3 = 6 combinations.
	res1, err := svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
		FixedTiers: map[string]*string{
			"college": new("LIT"),
			"degree":  new("B.Tech"),
			"batch":   new("2024-2028"),
		},
		VaryingTiers: map[string][]string{
			"branch":   {"CSE", "ECE"},
			"semester": {"S1", "S2", "S3"},
		},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("first BatchCreateAcademicGroups failed: %v", err)
	}
	if res1.TotalCombinations != 6 || len(res1.Created) != 6 || len(res1.Existing) != 0 {
		t.Fatalf("expected 6 created / 0 existing, got total=%d created=%d existing=%d", res1.TotalCombinations, len(res1.Created), len(res1.Existing))
	}

	// Idempotent overlap: 2x4 = 8 combinations -> 6 existing, 2 newly created.
	res2, err := svc.BatchCreateAcademicGroups(ctx, academic.BatchCreateAcademicGroupsInput{
		FixedTiers: map[string]*string{
			"college": new("LIT"),
			"degree":  new("B.Tech"),
			"batch":   new("2024-2028"),
		},
		VaryingTiers: map[string][]string{
			"branch":   {"cse", "ECE"},
			"semester": {"S1", "S2", "S3", "S4"},
		},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("second BatchCreateAcademicGroups failed: %v", err)
	}
	if res2.TotalCombinations != 8 || len(res2.Created) != 2 || len(res2.Existing) != 6 {
		t.Fatalf("expected 2 created / 6 existing / 8 total, got total=%d created=%d existing=%d", res2.TotalCombinations, len(res2.Created), len(res2.Existing))
	}
}

func TestPaginationResolveTierCountsAndSubjectsLightweight(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)

	svc := academic.NewService(pool, time.UTC)
	viewer := auth.SessionPrincipal{PersonID: uuid.New(), ActiveRole: auth.RoleManagement}
	student := auth.SessionPrincipal{PersonID: uuid.New(), ActiveRole: auth.RoleStudent}
	today := time.Now().UTC().Truncate(24 * time.Hour)

	if _, err := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true, TierRole: academic.TierRoleStructural},
		{Position: 2, Key: "branch", Label: "Branch", IsRequired: false, TierRole: academic.TierRoleStructural},
		{Position: 3, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
	}); err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}

	g1, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": new("LIT"), "branch": new("CSE"), "batch": new("2026")},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup g1: %v", err)
	}
	g2, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": new("LIT"), "branch": nil, "batch": new("2026")},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup g2: %v", err)
	}
	g3, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": new("SOE"), "branch": new("ECE"), "batch": new("2026")},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup g3: %v", err)
	}

	// Pagination: limit=2 offset=0, limit=2 offset=2, limit=2 offset=10 (beyond end).
	p1, err := svc.ListAcademicGroups(ctx, viewer, academic.ListAcademicGroupsFilter{Limit: 2, Offset: 0})
	if err != nil || p1.TotalCount != 3 || len(p1.Items) != 2 {
		t.Fatalf("expected total=3 len=2, got %+v err=%v", p1, err)
	}
	p2, err := svc.ListAcademicGroups(ctx, viewer, academic.ListAcademicGroupsFilter{Limit: 2, Offset: 2})
	if err != nil || p2.TotalCount != 3 || len(p2.Items) != 1 {
		t.Fatalf("expected total=3 len=1, got %+v err=%v", p2, err)
	}
	p3, err := svc.ListAcademicGroups(ctx, viewer, academic.ListAcademicGroupsFilter{Limit: 2, Offset: 10})
	if err != nil || p3.TotalCount != 3 || len(p3.Items) != 0 {
		t.Fatalf("expected total=3 len=0 for offset beyond end, got %+v err=%v", p3, err)
	}

	// Tier options: value_counts & none_count.
	opts, err := svc.GetAcademicGroupTierOptions(ctx, viewer, academic.ListAcademicGroupsFilter{
		Tiers: map[string]string{"college": "LIT"},
	})
	if err != nil {
		t.Fatalf("GetAcademicGroupTierOptions: %v", err)
	}
	if opts[1].Key != "branch" || !opts[1].HasNone || opts[1].NoneCount != 1 || opts[1].ValueCounts["CSE"] != 1 {
		t.Fatalf("unexpected branch tier options: %+v", opts[1])
	}

	// ResolveAcademicGroupsByIDs: empty input, mixed valid + missing, and student visibility enforcement.
	emptyRes, err := svc.ResolveAcademicGroupsByIDs(ctx, viewer, nil)
	if err != nil || len(emptyRes.Items) != 0 || len(emptyRes.MissingIDs) != 0 {
		t.Fatalf("expected empty resolve result, got %+v err=%v", emptyRes, err)
	}
	missingID := uuid.New()
	resAdmin, err := svc.ResolveAcademicGroupsByIDs(ctx, viewer, []uuid.UUID{g1.ID, missingID, g2.ID, g1.ID})
	if err != nil || len(resAdmin.Items) != 2 || len(resAdmin.MissingIDs) != 1 || resAdmin.MissingIDs[0] != missingID {
		t.Fatalf("unexpected admin resolve result: %+v err=%v", resAdmin, err)
	}
	resStu, err := svc.ResolveAcademicGroupsByIDs(ctx, student, []uuid.UUID{g1.ID, g3.ID})
	if err != nil || len(resStu.Items) != 0 || len(resStu.MissingIDs) != 2 {
		t.Fatalf("expected unallocated student to see 0 items and 2 missing_ids, got %+v err=%v", resStu, err)
	}

	// Subjects lightweight vs include_group_ids=true.
	subj, err := svc.CreateSubject(ctx, "CS101", "Algorithms")
	if err != nil {
		t.Fatalf("CreateSubject: %v", err)
	}
	if _, err := svc.MapSubjectToGroups(ctx, subj.ID, []uuid.UUID{g1.ID, g2.ID}); err != nil {
		t.Fatalf("MapSubjectToGroups: %v", err)
	}
	light, err := svc.ListSubjects(ctx, viewer, academic.ListSubjectsFilter{})
	if err != nil || len(light.Items) != 1 || light.Items[0].MappedGroupCount != 2 || light.Items[0].AcademicGroupIDs != nil {
		t.Fatalf("expected mapped_group_count=2 and nil academic_group_ids, got %+v err=%v", light, err)
	}
	full, err := svc.ListSubjects(ctx, viewer, academic.ListSubjectsFilter{IncludeGroupIDs: true})
	if err != nil || len(full.Items) != 1 || full.Items[0].MappedGroupCount != 2 || len(full.Items[0].AcademicGroupIDs) != 2 {
		t.Fatalf("expected mapped_group_count=2 and 2 academic_group_ids, got %+v err=%v", full, err)
	}

	// Filtering academic groups and tier options by subject_id returns only cohorts mapped to that subject.
	subjOnly, err := svc.CreateSubject(ctx, "CS102", "Systems")
	if err != nil {
		t.Fatalf("CreateSubject CS102: %v", err)
	}
	if _, err := svc.MapSubjectToGroups(ctx, subjOnly.ID, []uuid.UUID{g1.ID}); err != nil {
		t.Fatalf("MapSubjectToGroups CS102: %v", err)
	}
	bySubj, err := svc.ListAcademicGroups(ctx, viewer, academic.ListAcademicGroupsFilter{
		SubjectID: &subjOnly.ID,
	})
	if err != nil || bySubj.TotalCount != 1 || len(bySubj.Items) != 1 || bySubj.Items[0].ID != g1.ID {
		t.Fatalf("expected only g1 for CS102, got %+v err=%v", bySubj, err)
	}
	bySubjOpts, err := svc.GetAcademicGroupTierOptions(ctx, viewer, academic.ListAcademicGroupsFilter{
		SubjectID: &subjOnly.ID,
	})
	if err != nil || bySubjOpts[1].Key != "branch" || bySubjOpts[1].HasNone || bySubjOpts[1].ValueCounts["CSE"] != 1 {
		t.Fatalf("expected branch tier options scoped to g1 only for CS102, got %+v err=%v", bySubjOpts, err)
	}
	unmappedSubjID := uuid.New()
	emptyBySubj, err := svc.ListAcademicGroups(ctx, viewer, academic.ListAcademicGroupsFilter{
		SubjectID: &unmappedSubjID,
	})
	if err != nil || emptyBySubj.TotalCount != 0 || len(emptyBySubj.Items) != 0 {
		t.Fatalf("expected 0 groups for unmapped subject_id, got %+v err=%v", emptyBySubj, err)
	}
}

func TestCloseNowReopenActiveCountsOriginIntakeAndTimezoneBoundary(t *testing.T) {
	t.Parallel()
	pool := pgtest.NewPool(t)
	ctx := context.Background()

	svc := academic.NewService(pool, time.UTC)
	pSvc, svcErr4 := person.NewService(pool, time.UTC)
	if svcErr4 != nil {
		panic(svcErr4)
	}

	_, err := svc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true, TierRole: academic.TierRoleStructural},
		{Position: 2, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 3, Key: "semester", Label: "Semester", IsRequired: true, TierRole: academic.TierRoleTerm},
	})
	if err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}

	admin := seedPerson(t, pSvc, "Admin", "admin-close@test.edu", auth.RoleAdmin, "EMP-C1")
	viewer := auth.SessionPrincipal{PersonID: admin.ID, ActiveRole: auth.RoleAdmin}

	today := academic.NormalizeDate(time.Now().UTC())
	tomorrow := today.AddDate(0, 0, 1)
	yesterday := today.AddDate(0, 0, -1)

	gSameDay, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"batch":    new("2025-2029"),
			"semester": new("S1"),
		},
		EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("create gSameDay: %v", err)
	}
	gTarget, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"batch":    new("2026-2030"),
			"semester": new("S1"),
		},
		EffectiveFrom: yesterday,
	})
	if err != nil {
		t.Fatalf("create gTarget: %v", err)
	}
	gFuture, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"batch":    new("2027-2031"),
			"semester": new("S1"),
		},
		EffectiveFrom: tomorrow,
	})
	if err != nil {
		t.Fatalf("create gFuture: %v", err)
	}

	detainedStu := seedPerson(t, pSvc, "Detained Stu", "detained@test.edu", auth.RoleStudent, "ENR-DET-1")
	sameIntakeStu := seedPerson(t, pSvc, "Same Intake Stu", "same-intake@test.edu", auth.RoleStudent, "ENR-SAM-1")

	if _, err := svc.CreateInitialPlacement(ctx, detainedStu.ID, gSameDay.ID, time.Now().UTC().Add(-2*time.Hour), nil); err != nil {
		t.Fatalf("place detainedStu: %v", err)
	}
	if _, err := svc.CreateInitialPlacement(ctx, sameIntakeStu.ID, gTarget.ID, time.Now().UTC().Add(-2*time.Hour), nil); err != nil {
		t.Fatalf("place sameIntakeStu: %v", err)
	}

	// Reject close_now=true with future effective_to, and close_now=false without effective_to.
	if _, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{gSameDay.ID}, true, &tomorrow); err == nil {
		t.Fatalf("expected 400 for close_now=true with future effective_to")
	} else if aErr, ok := apperr.As(err); !ok || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected BAD_REQUEST for BulkCloseAcademicGroups close_now=true with future effective_to, got %v", err)
	}
	if _, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{gSameDay.ID}, false, nil); err == nil {
		t.Fatalf("expected 400 for close_now=false without effective_to")
	} else if aErr, ok := apperr.As(err); !ok || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected BAD_REQUEST for BulkCloseAcademicGroups close_now=false without effective_to, got %v", err)
	}

	// Close gSameDay on effective_from == today with close_now=true and nil effective_to.
	closeRes, err := svc.BulkCloseAcademicGroups(ctx, []uuid.UUID{gSameDay.ID}, true, nil)
	if err != nil || closeRes.UpdatedCount != 1 {
		t.Fatalf("expected close_now=true to close gSameDay, got %+v err=%v", closeRes, err)
	}

	// Verify closed_at != nil, effective_to == nil, lifecycle_state == CLOSED, active_student_count == 1 (membership untouched).
	detail, err := svc.GetAcademicGroupBySlug(ctx, viewer, gSameDay.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupBySlug: %v", err)
	}
	if detail.LifecycleState != academic.LifecycleClosed || detail.ClosedAt == nil || detail.EffectiveTo != nil || detail.ActiveStudentCount != 1 {
		t.Fatalf("unexpected closed gSameDay detail: %+v", detail)
	}

	// Filter CLOSED cohorts with has_active_students=true vs false.
	hasTrue := true
	withActive, err := svc.ListAcademicGroups(ctx, viewer, academic.ListAcademicGroupsFilter{
		Lifecycle:         academic.LifecycleClosed,
		HasActiveStudents: &hasTrue,
	})
	if err != nil || len(withActive.Items) != 1 || withActive.Items[0].ID != gSameDay.ID || withActive.TotalCount != 1 {
		t.Fatalf("expected 1 CLOSED group with active students, got %+v err=%v", withActive, err)
	}

	// UpdateAcademicGroup: close NOT_STARTED group, reject contradictory flags & invalid range, reopen gSameDay.
	if _, err := svc.UpdateAcademicGroup(ctx, gFuture.Slug, academic.UpdateAcademicGroupInput{
		CloseNow: true, ClearClosedAt: true,
	}); err == nil {
		t.Fatalf("expected 400 for contradictory close_now + clear_closed_at")
	}
	if _, err := svc.UpdateAcademicGroup(ctx, gFuture.Slug, academic.UpdateAcademicGroupInput{
		EffectiveTo: &today,
	}); err == nil {
		t.Fatalf("expected 400 INVALID_DATE_RANGE when effective_to < effective_from")
	} else if aErr, ok := apperr.As(err); !ok || aErr.Code != academic.ErrCodeInvalidDateRange {
		t.Fatalf("expected INVALID_DATE_RANGE, got %v", err)
	}
	if _, err := svc.UpdateAcademicGroup(ctx, gFuture.Slug, academic.UpdateAcademicGroupInput{
		CloseNow: true, EffectiveTo: &tomorrow,
	}); err == nil {
		t.Fatalf("expected 400 BAD_REQUEST when close_now=true and effective_to is in the future")
	} else if aErr, ok := apperr.As(err); !ok || aErr.Code != academic.ErrCodeBadRequest {
		t.Fatalf("expected BAD_REQUEST for close_now + future effective_to, got %v", err)
	}
	closedFuture, err := svc.UpdateAcademicGroup(ctx, gFuture.Slug, academic.UpdateAcademicGroupInput{CloseNow: true})
	if err != nil || closedFuture.LifecycleState != academic.LifecycleClosed || closedFuture.ClosedAt == nil {
		t.Fatalf("expected gFuture closed via UpdateAcademicGroup, got %+v err=%v", closedFuture, err)
	}

	// Closing immediately on an OPEN cohort/special group that already has a future effective_to must succeed when effective_to is omitted.
	gScheduled, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"batch":    new("2031-2035"),
			"semester": new("S1"),
		},
		EffectiveFrom: today,
		EffectiveTo:   &tomorrow,
	})
	if err != nil {
		t.Fatalf("create gScheduled: %v", err)
	}
	closedSched, err := svc.UpdateAcademicGroup(ctx, gScheduled.Slug, academic.UpdateAcademicGroupInput{CloseNow: true})
	if err != nil || closedSched.LifecycleState != academic.LifecycleClosed || closedSched.ClosedAt == nil || closedSched.EffectiveTo == nil || !closedSched.EffectiveTo.Equal(tomorrow) {
		t.Fatalf("expected gScheduled closed via close_now keeping existing effective_to, got %+v err=%v", closedSched, err)
	}
	sgSched, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Scheduled Guild",
		EffectiveFrom: today,
		EffectiveTo:   &tomorrow,
	})
	if err != nil {
		t.Fatalf("create sgSched: %v", err)
	}
	closedSGSched, err := svc.UpdateSpecialGroup(ctx, sgSched.Slug, academic.UpdateSpecialGroupInput{CloseNow: true})
	if err != nil || closedSGSched.LifecycleState != academic.LifecycleClosed || closedSGSched.ClosedAt == nil || closedSGSched.EffectiveTo == nil || !closedSGSched.EffectiveTo.Equal(tomorrow) {
		t.Fatalf("expected sgSched closed via close_now keeping existing effective_to, got %+v err=%v", closedSGSched, err)
	}

	// Reopen gSameDay, then close again with EffectiveTo=nil so BulkPromoteCohorts preservation is verified.
	reopened, err := svc.UpdateAcademicGroup(ctx, gSameDay.Slug, academic.UpdateAcademicGroupInput{ClearClosedAt: true})
	if err != nil || reopened.LifecycleState != academic.LifecycleOpen || reopened.ClosedAt != nil {
		t.Fatalf("expected gSameDay reopened, got %+v err=%v", reopened, err)
	}
	if _, err := svc.UpdateAcademicGroup(ctx, gSameDay.Slug, academic.UpdateAcademicGroupInput{
		ClearEffectiveTo: true, CloseNow: true,
	}); err != nil {
		t.Fatalf("re-close gSameDay with effective_to=nil: %v", err)
	}

	// BulkPromoteCohorts from CLOSED gSameDay into OPEN gTarget (batch 2025-2029 -> 2026-2030) with CloseSourceGroups=true
	// must succeed and preserve gSameDay's existing nil effective_to.
	promRes, err := svc.BulkPromoteCohorts(ctx, viewer, academic.BulkPromoteInput{
		SourceGroupIDs:    []uuid.UUID{gSameDay.ID},
		TierOverrides:     map[string]*string{"batch": new("2026-2030")},
		EffectiveAt:       time.Now().UTC().Add(-30 * time.Minute),
		CloseSourceGroups: true,
		SourceCloseDate:   &today,
	})
	if err != nil || promRes.PromotedCount != 1 {
		t.Fatalf("expected BulkPromoteCohorts from CLOSED source to promote 1 detained student, got %+v err=%v", promRes, err)
	}
	gSameDayAfter, err := svc.GetAcademicGroupBySlug(ctx, viewer, gSameDay.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupBySlug(gSameDay) after promote: %v", err)
	}
	if gSameDayAfter.EffectiveTo != nil {
		t.Fatalf("expected CLOSED gSameDay effective_to to remain nil after BulkPromoteCohorts, got %v", gSameDayAfter.EffectiveTo)
	}

	// Verify CloseAcademicGroupsEffectiveToBatch preservation on BulkConcludeCohorts when source cohort is already CLOSED.
	gConcClosed, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"batch":    new("2024-2028"),
			"semester": new("S1"),
		},
		EffectiveFrom: yesterday.AddDate(0, 0, -5),
	})
	if err != nil {
		t.Fatalf("create gConcClosed: %v", err)
	}
	concStu := seedPerson(t, pSvc, "Conclude Closed Stu", "conc-closed@test.edu", auth.RoleStudent, "ENR-CONC-1")
	if _, err := svc.CreateInitialPlacement(ctx, concStu.ID, gConcClosed.ID, time.Now().UTC().Add(-2*time.Hour), nil); err != nil {
		t.Fatalf("place concStu: %v", err)
	}
	if _, err := svc.UpdateAcademicGroup(ctx, gConcClosed.Slug, academic.UpdateAcademicGroupInput{
		EffectiveTo: &yesterday, CloseNow: true,
	}); err != nil {
		t.Fatalf("close gConcClosed with effective_to=yesterday: %v", err)
	}
	concRes, err := svc.BulkConcludeCohorts(ctx, viewer, academic.BulkConcludeInput{
		SourceGroupIDs:    []uuid.UUID{gConcClosed.ID},
		EffectiveAt:       time.Now().UTC().Add(-30 * time.Minute),
		CloseSourceGroups: true,
		SourceCloseDate:   &today,
	})
	if err != nil || concRes.ConcludedCount != 1 {
		t.Fatalf("expected BulkConcludeCohorts to conclude 1 student, got %+v err=%v", concRes, err)
	}
	gConcClosedAfter, err := svc.GetAcademicGroupBySlug(ctx, viewer, gConcClosed.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupBySlug(gConcClosed) after conclude: %v", err)
	}
	if gConcClosedAfter.EffectiveTo == nil || !gConcClosedAfter.EffectiveTo.Equal(yesterday) {
		t.Fatalf("expected CLOSED gConcClosed effective_to preserved as %s, got %v", yesterday.Format("2006-01-02"), gConcClosedAfter.EffectiveTo)
	}

	// Check origin_intake on gTarget roster: detainedStu -> "2025-2029", sameIntakeStu -> nil.
	roster, err := svc.GetAcademicGroupRoster(ctx, viewer, gTarget.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupRoster: %v", err)
	}
	originByStudent := map[uuid.UUID]*string{}
	for _, m := range roster.Members {
		originByStudent[m.StudentID] = m.OriginIntake
	}
	if originByStudent[detainedStu.ID] == nil || *originByStudent[detainedStu.ID] != "2025-2029" {
		t.Fatalf("expected detainedStu origin_intake='2025-2029', got %v", originByStudent[detainedStu.ID])
	}
	if originByStudent[sameIntakeStu.ID] != nil {
		t.Fatalf("expected sameIntakeStu origin_intake=nil, got %v", *originByStudent[sameIntakeStu.ID])
	}

	// Non-UTC timezone boundary check: compare Pacific/Kiritimati (UTC+14) vs Pacific/Niue (UTC-11) which are 25h apart.
	locPlus14, _ := time.LoadLocation("Pacific/Kiritimati")
	locMinus11, _ := time.LoadLocation("Pacific/Niue")
	todayPlus14 := academic.NormalizeDate(time.Now().In(locPlus14))
	todayMinus11 := academic.NormalizeDate(time.Now().In(locMinus11))
	if todayPlus14.Equal(todayMinus11) {
		t.Fatalf("expected Pacific/Kiritimati and Pacific/Niue calendar dates to differ")
	}
	svcPlus14 := academic.NewService(pool, locPlus14)
	svcMinus11 := academic.NewService(pool, locMinus11)
	gEdge, err := svcPlus14.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"batch":    new("2028-2032"),
			"semester": new("S1"),
		},
		EffectiveFrom: todayPlus14,
	})
	if err != nil {
		t.Fatalf("create gEdge: %v", err)
	}
	if gEdge.LifecycleState != academic.LifecycleOpen {
		t.Fatalf("expected gEdge OPEN in Pacific/Kiritimati, got %s", gEdge.LifecycleState)
	}
	gEdgeFromMinus11, err := svcMinus11.GetAcademicGroupBySlug(ctx, viewer, gEdge.Slug)
	if err != nil {
		t.Fatalf("get gEdge in Pacific/Niue: %v", err)
	}
	if gEdgeFromMinus11.LifecycleState != academic.LifecycleNotStarted {
		t.Fatalf("expected gEdge NOT_STARTED in Pacific/Niue, got %s", gEdgeFromMinus11.LifecycleState)
	}

	// Pure calendar DATE inputs parsed at midnight UTC must not shift backward 1 day in negative-UTC-offset timezones.
	exactFrom := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	exactTo := time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)
	gNegTZ, err := svcMinus11.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"batch":    new("2029-2033"),
			"semester": new("S1"),
		},
		EffectiveFrom: exactFrom,
		EffectiveTo:   &exactTo,
	})
	if err != nil {
		t.Fatalf("create gNegTZ in Pacific/Niue: %v", err)
	}
	if gNegTZ.EffectiveFrom.Format("2006-01-02") != "2026-06-15" || gNegTZ.EffectiveTo == nil || gNegTZ.EffectiveTo.Format("2006-01-02") != "2026-06-20" {
		t.Fatalf("expected exact YYYY-MM-DD preserved in Pacific/Niue create, got from=%s to=%v", gNegTZ.EffectiveFrom.Format("2006-01-02"), gNegTZ.EffectiveTo)
	}
	updatedFrom := time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC)
	updatedTo := time.Date(2026, 6, 25, 0, 0, 0, 0, time.UTC)
	gNegTZUpd, err := svcMinus11.UpdateAcademicGroup(ctx, gNegTZ.Slug, academic.UpdateAcademicGroupInput{
		EffectiveFrom: &updatedFrom,
		EffectiveTo:   &updatedTo,
	})
	if err != nil {
		t.Fatalf("update gNegTZ in Pacific/Niue: %v", err)
	}
	if gNegTZUpd.EffectiveFrom.Format("2006-01-02") != "2026-06-16" || gNegTZUpd.EffectiveTo == nil || gNegTZUpd.EffectiveTo.Format("2006-01-02") != "2026-06-25" {
		t.Fatalf("expected exact YYYY-MM-DD preserved in Pacific/Niue update, got from=%s to=%v", gNegTZUpd.EffectiveFrom.Format("2006-01-02"), gNegTZUpd.EffectiveTo)
	}
}
