package academic_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/apperr"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/csvutil"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
)

func TestSubjectsSpecialGroupsAndPersonCounts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	pSvc, svcErr2 := person.NewService(pool, time.UTC)
	if svcErr2 != nil {
		panic(svcErr2)
	}
	seedHierarchy(t, svc)

	today := time.Now().UTC()
	g1, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"degree":   new("B.Tech"),
			"branch":   new("CSE"),
			"batch":    new("2024-2028"),
			"semester": new("S1"),
		},
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create g1: %v", err)
	}
	g2, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college":  new("LIT"),
			"degree":   new("B.Tech"),
			"branch":   new("ECE"),
			"batch":    new("2024-2028"),
			"semester": new("S1"),
		},
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create g2: %v", err)
	}

	// Subject global uniqueness + SUBJECT_NAME_MISMATCH + Update + Idempotent Map.
	subj, err := svc.CreateSubject(ctx, "CS101", "Data Structures")
	if err != nil {
		t.Fatalf("CreateSubject failed: %v", err)
	}
	_, err = svc.CreateSubject(ctx, "cs101", "Algorithms")
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodeSubjectNameMismatch {
		t.Fatalf("expected 409 SUBJECT_NAME_MISMATCH, got %v", err)
	}
	updatedSubj, err := svc.UpdateSubject(ctx, subj.ID, nil, "Data Structures & Algorithms")
	if err != nil || updatedSubj.SubjectCode != "CS101" || updatedSubj.Name != "Data Structures & Algorithms" {
		t.Fatalf("UpdateSubject name-only failed: %+v err=%v", updatedSubj, err)
	}
	otherSubj, err := svc.CreateSubject(ctx, "CS201", "Databases")
	if err != nil {
		t.Fatalf("CreateSubject CS201 failed: %v", err)
	}
	dupCode := "cs201"
	if _, err := svc.UpdateSubject(ctx, subj.ID, &dupCode, "Data Structures & Algorithms"); err == nil {
		t.Fatalf("expected 409 SUBJECT_ALREADY_EXISTS for duplicate subject_code")
	} else if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodeSubjectAlreadyExists {
		t.Fatalf("expected 409 SUBJECT_ALREADY_EXISTS, got %v", err)
	}
	emptyCode := "   "
	if _, err := svc.UpdateSubject(ctx, subj.ID, &emptyCode, "Data Structures & Algorithms"); err == nil {
		t.Fatalf("expected 400 BAD_REQUEST for empty subject_code")
	}
	recased := "cs101"
	if r, err := svc.UpdateSubject(ctx, subj.ID, &recased, "Data Structures & Algorithms"); err != nil || r.SubjectCode != "cs101" {
		t.Fatalf("expected case-only rename on self to succeed, got %+v err=%v", r, err)
	}
	newCode := "CS101A"
	if r, err := svc.UpdateSubject(ctx, subj.ID, &newCode, "Data Structures & Algorithms"); err != nil || r.SubjectCode != "CS101A" {
		t.Fatalf("expected subject_code rename to CS101A, got %+v err=%v", r, err)
	}
	_ = otherSubj
	mapRes, err := svc.MapSubjectToGroups(ctx, subj.ID, []uuid.UUID{g1.ID, g2.ID})
	if err != nil || mapRes.MappedCount != 2 || mapRes.TotalGroupCount != 2 {
		t.Fatalf("MapSubjectToGroups first call unexpected: %+v err=%v", mapRes, err)
	}
	mapRes2, err := svc.MapSubjectToGroups(ctx, subj.ID, []uuid.UUID{g1.ID, g2.ID})
	if err != nil || mapRes2.MappedCount != 0 || mapRes2.TotalGroupCount != 2 {
		t.Fatalf("MapSubjectToGroups idempotent call unexpected: %+v err=%v", mapRes2, err)
	}

	// Special group + allocations + immediate member removal.
	sg, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Competitive Programming Club",
		Description:   new("ICPC prep"),
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("CreateSpecialGroup failed: %v", err)
	}

	guest := seedPerson(t, pSvc, "Bob Guest", "bob@example.edu", auth.RoleGuestInstructor, "EMP-101")
	faculty := seedPerson(t, pSvc, "Carol Faculty", "carol@example.edu", auth.RoleFaculty, "EMP-102")
	student := seedPerson(t, pSvc, "Dan Student", "dan@example.edu", auth.RoleStudent, "ENR-103")

	if _, err := svc.BulkAssignInstructors(ctx, []uuid.UUID{g1.ID, g2.ID}, []uuid.UUID{guest.ID}); err != nil {
		t.Fatalf("BulkAssignInstructors failed: %v", err)
	}
	if err := svc.RevokeAcademicGroupInstructor(ctx, g2.Slug, guest.ID); err != nil {
		t.Fatalf("RevokeAcademicGroupInstructor failed: %v", err)
	}

	if _, err := svc.AddSpecialGroupInstructors(ctx, sg.Slug, []uuid.UUID{guest.ID, faculty.ID}); err != nil {
		t.Fatalf("AddSpecialGroupInstructors failed: %v", err)
	}
	if _, err := svc.AddSpecialGroupMembers(ctx, sg.Slug, []uuid.UUID{student.ID}); err != nil {
		t.Fatalf("AddSpecialGroupMembers failed: %v", err)
	}

	// Verify guest dashboard has 1 active AcademicGroup + 1 SpecialGroup.
	guestDash, err := pSvc.GetPersonDashboard(ctx, guest.ID, guest.ID, uuid.Nil)
	if err != nil {
		t.Fatalf("guest GetPersonDashboard failed: %v", err)
	}
	if guestDash.AcademicGroupCount != 1 || guestDash.SpecialGroupCount != 1 {
		t.Fatalf("expected guest counts (1, 1), got (%d, %d)", guestDash.AcademicGroupCount, guestDash.SpecialGroupCount)
	}

	// Removing student from special group revokes access immediately.
	if err := svc.RemoveSpecialGroupMember(ctx, sg.Slug, student.ID); err != nil {
		t.Fatalf("RemoveSpecialGroupMember failed: %v", err)
	}
	_, err = svc.GetSpecialGroupBySlug(ctx, auth.SessionPrincipal{PersonID: student.ID, ActiveRole: auth.RoleStudent}, sg.Slug)
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusForbidden {
		t.Fatalf("expected 403 after immediate special group removal, got %v", err)
	}

	// Special group search matches description as well as name.
	descMatches, err := svc.ListSpecialGroups(ctx, auth.SessionPrincipal{PersonID: guest.ID, ActiveRole: auth.RoleAdmin}, academic.ListSpecialGroupsFilter{Query: "ICPC prep"})
	if err != nil || len(descMatches.Items) != 1 || descMatches.Items[0].ID != sg.ID {
		t.Fatalf("expected ListSpecialGroups to match description, got %+v err=%v", descMatches, err)
	}

	// Closed special groups must be excluded from person dashboard Active Special Groups count/list,
	// and AddSpecialGroupMembers must reject CLOSED groups with 400 GROUP_NOT_OPEN.
	closedSG, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Past Workshop",
		EffectiveFrom: today.AddDate(0, -2, 0),
	})
	if err != nil {
		t.Fatalf("create special group: %v", err)
	}
	if _, err := svc.AddSpecialGroupMembers(ctx, closedSG.Slug, []uuid.UUID{student.ID}); err != nil {
		t.Fatalf("add student to open special group: %v", err)
	}
	closedSG, err = svc.UpdateSpecialGroup(ctx, closedSG.Slug, academic.UpdateSpecialGroupInput{
		CloseNow: true,
	})
	if err != nil || closedSG.LifecycleState != academic.LifecycleClosed {
		t.Fatalf("close special group: %+v err=%v", closedSG, err)
	}
	student2 := seedPerson(t, pSvc, "Eve Student", "eve@example.edu", auth.RoleStudent, "ENR-104")
	_, err = svc.AddSpecialGroupMembers(ctx, closedSG.Slug, []uuid.UUID{student2.ID})
	if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeGroupNotOpen {
		t.Fatalf("expected 400 GROUP_NOT_OPEN adding to closed special group, got %v", err)
	}
	studentDash, err := pSvc.GetPersonDashboard(ctx, student.ID, student.ID, uuid.Nil)
	if err != nil {
		t.Fatalf("student GetPersonDashboard failed: %v", err)
	}
	if studentDash.SpecialGroupCount != 0 || len(studentDash.SpecialGroups) != 0 {
		t.Fatalf("expected 0 active special groups for student in closed group, got count=%d groups=%+v", studentDash.SpecialGroupCount, studentDash.SpecialGroups)
	}
}

func TestListSubjectsCrossCohortVisibilityAndForSessionStart(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	pSvc, svcErr5 := person.NewService(pool, time.UTC)
	if svcErr5 != nil {
		panic(svcErr5)
	}
	seedHierarchy(t, svc)

	today := time.Now().UTC()
	ag1, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college": new("LIT"), "degree": new("B.Tech"), "branch": new("CSE"),
			"batch": new("2026-2030"), "semester": new("S1"),
		},
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create ag1: %v", err)
	}
	ag2, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{
			"college": new("LIT"), "degree": new("B.Tech"), "branch": new("ECE"),
			"batch": new("2026-2030"), "semester": new("S1"),
		},
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create ag2: %v", err)
	}

	sg1, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name: "AI Research Group", EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create sg1: %v", err)
	}

	faculty := seedPerson(t, pSvc, "Faculty Owner", "fac-subj@test.edu", auth.RoleFaculty, "EMP-S01")
	guest := seedPerson(t, pSvc, "Guest Special", "guest-subj@test.edu", auth.RoleGuestInstructor, "EMP-S02")
	student := seedPerson(t, pSvc, "Student Viewer", "stu-subj@test.edu", auth.RoleStudent, "ENR-S03")

	subjA, err := svc.CreateSubject(ctx, "CS101", "Algorithms")
	if err != nil {
		t.Fatalf("create subjA: %v", err)
	}
	subjB, err := svc.CreateSubject(ctx, "EC201", "Digital Signals")
	if err != nil {
		t.Fatalf("create subjB: %v", err)
	}
	subjC, err := svc.CreateSubject(ctx, "MA301", "Linear Algebra")
	if err != nil {
		t.Fatalf("create subjC: %v", err)
	}

	// Map subjA -> [ag1, ag2], subjB -> [ag2], subjC -> [ag2] (student only in ag1 + sg1!).
	if _, err := svc.MapSubjectToGroups(ctx, subjA.ID, []uuid.UUID{ag1.ID, ag2.ID}); err != nil {
		t.Fatalf("map subjA: %v", err)
	}
	if _, err := svc.MapSubjectToGroups(ctx, subjB.ID, []uuid.UUID{ag2.ID}); err != nil {
		t.Fatalf("map subjB: %v", err)
	}
	if _, err := svc.MapSubjectToGroups(ctx, subjC.ID, []uuid.UUID{ag2.ID}); err != nil {
		t.Fatalf("map subjC: %v", err)
	}

	// Place student in ag1 at T-10d, with sub-batch A1 [T-5d, T-2d) and A2 [T-2d, NULL).
	tMinus10 := today.AddDate(0, 0, -10)
	tMinus5 := today.AddDate(0, 0, -5)
	tMinus3 := today.AddDate(0, 0, -3)
	tMinus2 := today.AddDate(0, 0, -2)
	placement, err := svc.CreateInitialPlacement(ctx, student.ID, ag1.ID, tMinus10, nil)
	if err != nil {
		t.Fatalf("place student in ag1: %v", err)
	}
	var sbA1, sbA2 uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO academic_sub_batches (academic_group_id, anchor_id, name) VALUES ($1, 'subsba11', 'A1') RETURNING id`,
		ag1.ID,
	).Scan(&sbA1); err != nil {
		t.Fatalf("insert sub-batch A1: %v", err)
	}
	if err := pool.QueryRow(ctx,
		`INSERT INTO academic_sub_batches (academic_group_id, anchor_id, name) VALUES ($1, 'subsba22', 'A2') RETURNING id`,
		ag1.ID,
	).Scan(&sbA2); err != nil {
		t.Fatalf("insert sub-batch A2: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO academic_sub_batch_memberships (academic_group_id, sub_batch_id, parent_membership_id, student_id, started_at, ended_at)
		 VALUES ($1, $2, $3, $4, $5, $6), ($1, $7, $3, $4, $6, NULL)`,
		ag1.ID, sbA1, placement.ID, student.ID, tMinus5, tMinus2, sbA2,
	); err != nil {
		t.Fatalf("insert sub-batch memberships: %v", err)
	}
	if _, err := svc.AddSpecialGroupMembers(ctx, sg1.Slug, []uuid.UUID{student.ID}); err != nil {
		t.Fatalf("add student to sg1: %v", err)
	}

	// Allocate guest to sg1 (SpecialGroup) ONLY (no AcademicGroup allocation yet).
	if _, err := svc.AddSpecialGroupInstructors(ctx, sg1.Slug, []uuid.UUID{guest.ID}); err != nil {
		t.Fatalf("allocate guest to sg1: %v", err)
	}

	guestViewer := auth.SessionPrincipal{PersonID: guest.ID, ActiveRole: auth.RoleGuestInstructor}
	stuViewer := auth.SessionPrincipal{PersonID: student.ID, ActiveRole: auth.RoleStudent}

	// 1) Guest with ForSessionStart=false sees 0 subjects initially.
	gList, err := svc.ListSubjects(ctx, guestViewer, academic.ListSubjectsFilter{})
	if err != nil || len(gList.Items) != 0 {
		t.Fatalf("expected 0 subjects for guest without academic alloc or sessions, got %+v err=%v", gList, err)
	}

	// 2) Guest with ForSessionStart=true & IncludeGroupIDs=true sees all 3 subjects, with AcademicGroupIDs suppressed ([]).
	gStartList, err := svc.ListSubjects(ctx, guestViewer, academic.ListSubjectsFilter{
		IncludeGroupIDs: true,
		ForSessionStart: true,
	})
	if err != nil || len(gStartList.Items) != 3 {
		t.Fatalf("expected 3 subjects for sg1-allocated guest with ForSessionStart=true, got %+v err=%v", gStartList, err)
	}
	for _, subj := range gStartList.Items {
		if len(subj.AcademicGroupIDs) != 0 {
			t.Fatalf("expected suppressed academic_group_ids for guest ForSessionStart=true, got %+v", subj)
		}
	}

	// 3) Student with ForSessionStart=true MUST NOT bypass student visibility (only sees subjA from ag1, and only ag1.ID in AcademicGroupIDs).
	stuStartList, err := svc.ListSubjects(ctx, stuViewer, academic.ListSubjectsFilter{
		IncludeGroupIDs: true,
		ForSessionStart: true,
	})
	if err != nil || len(stuStartList.Items) != 1 || stuStartList.Items[0].ID != subjA.ID {
		t.Fatalf("expected student to see only subjA even with ForSessionStart=true, got %+v err=%v", stuStartList, err)
	}
	if len(stuStartList.Items[0].AcademicGroupIDs) != 1 || stuStartList.Items[0].AcademicGroupIDs[0] != ag1.ID {
		t.Fatalf("expected student academic_group_ids scoped to [ag1], got %+v", stuStartList.Items[0].AcademicGroupIDs)
	}

	// 4) Create a SPECIAL teaching_session on sg1 tagged with subjB (which is only mapped to unallocated ag2).
	var specSessID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO teaching_sessions (anchor_id, title, group_type, subject_id, instructor_id)
		 VALUES ('sessspec', 'Special Signals', 'SPECIAL', $1, $2) RETURNING id`,
		subjB.ID, guest.ID,
	).Scan(&specSessID); err != nil {
		t.Fatalf("insert special session: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO session_groups (session_id, group_type, special_group_id) VALUES ($1, 'SPECIAL', $2)`,
		specSessID, sg1.ID,
	); err != nil {
		t.Fatalf("insert special session group: %v", err)
	}

	// Now both guest (ForSessionStart=false) and student see subjB (cross-cohort!), while IncludeGroupIDs=true omits ag2.ID!
	gCross, err := svc.ListSubjects(ctx, guestViewer, academic.ListSubjectsFilter{IncludeGroupIDs: true})
	if err != nil || len(gCross.Items) != 1 || gCross.Items[0].ID != subjB.ID || len(gCross.Items[0].AcademicGroupIDs) != 0 {
		t.Fatalf("expected guest to see subjB with empty academic_group_ids, got %+v err=%v", gCross, err)
	}
	stuCross, err := svc.ListSubjects(ctx, stuViewer, academic.ListSubjectsFilter{IncludeGroupIDs: true})
	if err != nil || len(stuCross.Items) != 2 || stuCross.Items[0].ID != subjA.ID || stuCross.Items[1].ID != subjB.ID {
		t.Fatalf("expected student to see [subjA, subjB], got %+v err=%v", stuCross, err)
	}
	if len(stuCross.Items[1].AcademicGroupIDs) != 0 {
		t.Fatalf("expected subjB academic_group_ids empty for student not in ag2, got %+v", stuCross.Items[1].AcademicGroupIDs)
	}

	// 5) Sub-batch tenure on teaching_sessions: attach subjC to an A2 session created at T-3d (before student joined A2 at T-2d).
	var subSessID uuid.UUID
	if err := pool.QueryRow(ctx,
		`INSERT INTO teaching_sessions (anchor_id, title, group_type, subject_id, instructor_id, started_at, created_at)
		 VALUES ('sesssuba', 'Early A2 Lab', 'ACADEMIC', $1, $2, $3, $3) RETURNING id`,
		subjC.ID, faculty.ID, tMinus3,
	).Scan(&subSessID); err != nil {
		t.Fatalf("insert sub-batch session: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO session_groups (session_id, group_type, academic_group_id, sub_batch_id) VALUES ($1, 'ACADEMIC', $2, $3)`,
		subSessID, ag1.ID, sbA2,
	); err != nil {
		t.Fatalf("insert sub-batch session group: %v", err)
	}
	stuAfterSub, err := svc.ListSubjects(ctx, stuViewer, academic.ListSubjectsFilter{})
	if err != nil || len(stuAfterSub.Items) != 2 {
		t.Fatalf("expected student still excluded from subjC on pre-switch A2 session, got %+v err=%v", stuAfterSub, err)
	}

	// 6) Guest allocated to ag1 (not ag2) with IncludeGroupIDs=true sees [subjA, subjB, subjC]
	// (subjA via ag1 mapping, subjB via sg1 session, subjC via ag1 session), with AcademicGroupIDs=[ag1] on subjA and [] on subjB/subjC.
	if _, err := svc.BulkAssignInstructors(ctx, []uuid.UUID{ag1.ID}, []uuid.UUID{guest.ID}); err != nil {
		t.Fatalf("assign guest to ag1: %v", err)
	}
	gAlloc, err := svc.ListSubjects(ctx, guestViewer, academic.ListSubjectsFilter{IncludeGroupIDs: true})
	if err != nil || len(gAlloc.Items) != 3 || gAlloc.Items[0].ID != subjA.ID || gAlloc.Items[1].ID != subjB.ID || gAlloc.Items[2].ID != subjC.ID {
		t.Fatalf("expected guest to see [subjA, subjB, subjC], got %+v err=%v", gAlloc, err)
	}
	if len(gAlloc.Items[0].AcademicGroupIDs) != 1 || gAlloc.Items[0].AcademicGroupIDs[0] != ag1.ID {
		t.Fatalf("expected guest subjA academic_group_ids=[ag1], got %+v", gAlloc.Items[0].AcademicGroupIDs)
	}
	if len(gAlloc.Items[1].AcademicGroupIDs) != 0 || len(gAlloc.Items[2].AcademicGroupIDs) != 0 {
		t.Fatalf("expected unallocated ag2 omitted from subjB/subjC academic_group_ids, got %+v", gAlloc)
	}

	// 7) Revoke sg1 allocation and ag1 allocation -> ForSessionStart=true returns 0 subjects for unallocated guest.
	if err := svc.RevokeSpecialGroupInstructor(ctx, sg1.Slug, guest.ID); err != nil {
		t.Fatalf("revoke sg1: %v", err)
	}
	if err := svc.RevokeAcademicGroupInstructor(ctx, ag1.Slug, guest.ID); err != nil {
		t.Fatalf("revoke ag1: %v", err)
	}
	gRevoked, err := svc.ListSubjects(ctx, guestViewer, academic.ListSubjectsFilter{ForSessionStart: true})
	if err != nil || len(gRevoked.Items) != 0 {
		t.Fatalf("expected 0 subjects for unallocated guest even with ForSessionStart=true, got %+v err=%v", gRevoked, err)
	}
}

func TestSpecialGroupRosterOverhaulService(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	pSvc, svcErr7 := person.NewService(pool, time.UTC)
	if svcErr7 != nil {
		panic(svcErr7)
	}

	today := time.Now().UTC()
	sgA, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Alpha Club",
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create sgA: %v", err)
	}
	sgB, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Beta Club",
		EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create sgB: %v", err)
	}
	sgFuture, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Future Workshop",
		EffectiveFrom: today.AddDate(0, 0, 5),
	})
	if err != nil {
		t.Fatalf("create sgFuture: %v", err)
	}
	sgClosed, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Closed Archive",
		EffectiveFrom: today.AddDate(0, -2, 0),
	})
	if err != nil {
		t.Fatalf("create sgClosed: %v", err)
	}
	sgClosed, err = svc.UpdateSpecialGroup(ctx, sgClosed.Slug, academic.UpdateSpecialGroupInput{CloseNow: true})
	if err != nil {
		t.Fatalf("close sgClosed: %v", err)
	}

	p1 := seedPerson(t, pSvc, "Alice", "sg-alice@test.edu", auth.RoleStudent, "ENR-SG-1")
	p2 := seedPerson(t, pSvc, "Bob", "sg-bob@test.edu", auth.RoleStudent, "ENR-SG-2")
	p3 := seedPerson(t, pSvc, "Carol", "sg-carol@test.edu", auth.RoleFaculty, "EMP-SG-3")
	pDeact := seedPerson(t, pSvc, "Deact", "sg-deact@test.edu", auth.RoleStudent, "ENR-SG-4")
	if _, err := pSvc.DeactivatePerson(ctx, uuid.New(), auth.RoleAdmin, pDeact.ID); err != nil {
		t.Fatalf("deactivate pDeact: %v", err)
	}

	// Seed p1 in sgA, and also seed pDeact in sgA while open or via direct SQL so we test cleanup + unchanged.
	if _, err := svc.AddSpecialGroupMembers(ctx, sgA.Slug, []uuid.UUID{p1.ID}); err != nil {
		t.Fatalf("seed p1 in sgA: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO special_group_memberships (special_group_id, person_id, ended_at) VALUES ($1, $2, NULL) ON CONFLICT (special_group_id, person_id) WHERE ended_at IS NULL DO NOTHING`, sgA.ID, pDeact.ID); err != nil {
		t.Fatalf("seed pDeact in sgA: %v", err)
	}

	// Structural 400 validations.
	for _, tc := range []struct {
		name string
		in   academic.SpecialGroupRosterOverhaulInput
	}{
		{"empty request", academic.SpecialGroupRosterOverhaulInput{}},
		{"mix target_rosters with adds", academic.SpecialGroupRosterOverhaulInput{
			Adds:          []academic.SpecialGroupRosterMemberOp{{SpecialGroupID: sgA.ID, PersonID: p2.ID}},
			TargetRosters: []academic.SpecialGroupTargetRosterInput{{SpecialGroupID: sgA.ID, Identifiers: []string{p2.Email}}},
		}},
		{"duplicate add", academic.SpecialGroupRosterOverhaulInput{
			Adds: []academic.SpecialGroupRosterMemberOp{
				{SpecialGroupID: sgA.ID, PersonID: p2.ID},
				{SpecialGroupID: sgA.ID, PersonID: p2.ID},
			},
		}},
		{"contradictory add and remove", academic.SpecialGroupRosterOverhaulInput{
			Adds:    []academic.SpecialGroupRosterMemberOp{{SpecialGroupID: sgA.ID, PersonID: p2.ID}},
			Removes: []academic.SpecialGroupRosterMemberOp{{SpecialGroupID: sgA.ID, PersonID: p2.ID}},
		}},
		{"self move", academic.SpecialGroupRosterOverhaulInput{
			Moves: []academic.SpecialGroupRosterMoveOp{{PersonID: p1.ID, FromSpecialGroupID: sgA.ID, ToSpecialGroupID: sgA.ID}},
		}},
		{"invalid move not in from", academic.SpecialGroupRosterOverhaulInput{
			Moves: []academic.SpecialGroupRosterMoveOp{{PersonID: p2.ID, FromSpecialGroupID: sgA.ID, ToSpecialGroupID: sgB.ID}},
		}},
		{"invalid move already in to", academic.SpecialGroupRosterOverhaulInput{
			Moves: []academic.SpecialGroupRosterMoveOp{{PersonID: p1.ID, FromSpecialGroupID: sgB.ID, ToSpecialGroupID: sgA.ID}},
		}},
	} {
		_, err := svc.PreviewSpecialGroupRosterOverhaul(ctx, tc.in)
		if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest || aErr.Code != academic.ErrCodeBadRequest {
			t.Fatalf("%s: expected 400 BAD_REQUEST, got %v", tc.name, err)
		}
	}

	// Exceeding 5000 ops cap -> 400 BAD_REQUEST.
	overCap := make([]academic.SpecialGroupRosterMemberOp, 5001)
	for i := range overCap {
		overCap[i] = academic.SpecialGroupRosterMemberOp{SpecialGroupID: sgA.ID, PersonID: uuid.New()}
	}
	if _, err := svc.PreviewSpecialGroupRosterOverhaul(ctx, academic.SpecialGroupRosterOverhaulInput{Adds: overCap}); err == nil {
		t.Fatalf("expected 400 for >5000 ops")
	} else if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusBadRequest {
		t.Fatalf("expected 400 for >5000 ops, got %v", err)
	}

	// Delta error accumulation: adds/moves targeting CLOSED group and DEACTIVATED person.
	errPreview, err := svc.PreviewSpecialGroupRosterOverhaul(ctx, academic.SpecialGroupRosterOverhaulInput{
		Adds: []academic.SpecialGroupRosterMemberOp{
			{SpecialGroupID: sgClosed.ID, PersonID: p2.ID},
			{SpecialGroupID: sgB.ID, PersonID: pDeact.ID},
		},
		Moves: []academic.SpecialGroupRosterMoveOp{
			{PersonID: p1.ID, FromSpecialGroupID: sgA.ID, ToSpecialGroupID: sgClosed.ID},
		},
	})
	if err != nil {
		t.Fatalf("preview with row_errors failed: %v", err)
	}
	if len(errPreview.RowErrors) != 3 {
		t.Fatalf("expected 3 accumulated row_errors, got %+v", errPreview.RowErrors)
	}
	_, applyErr := svc.ApplySpecialGroupRosterOverhaul(ctx, academic.SpecialGroupRosterOverhaulInput{
		ExpectedRevision: errPreview.Revision,
		Adds: []academic.SpecialGroupRosterMemberOp{
			{SpecialGroupID: sgClosed.ID, PersonID: p2.ID},
			{SpecialGroupID: sgB.ID, PersonID: pDeact.ID},
		},
		Moves: []academic.SpecialGroupRosterMoveOp{
			{PersonID: p1.ID, FromSpecialGroupID: sgA.ID, ToSpecialGroupID: sgClosed.ID},
		},
	})
	if rErr, ok := errors.AsType[*academic.RosterValidationError](applyErr); !ok || rErr.Err.Status != http.StatusBadRequest || len(rErr.RowErrors) != 3 {
		t.Fatalf("expected 400 with 3 RowErrors on apply, got %v", applyErr)
	}

	// Valid delta ops: move p1 (sgA -> sgB), add p2 (sgFuture NOT_STARTED), and remove deactivated pDeact.
	deltaInput := academic.SpecialGroupRosterOverhaulInput{
		Adds: []academic.SpecialGroupRosterMemberOp{
			{SpecialGroupID: sgFuture.ID, PersonID: p2.ID},
			{SpecialGroupID: sgB.ID, PersonID: p3.ID},
		},
		Removes: []academic.SpecialGroupRosterMemberOp{
			{SpecialGroupID: sgA.ID, PersonID: pDeact.ID},
			{SpecialGroupID: sgB.ID, PersonID: p2.ID}, // absent -> idempotent unchanged
		},
		Moves: []academic.SpecialGroupRosterMoveOp{
			{PersonID: p1.ID, FromSpecialGroupID: sgA.ID, ToSpecialGroupID: sgB.ID},
		},
	}
	deltaPrev, err := svc.PreviewSpecialGroupRosterOverhaul(ctx, deltaInput)
	if err != nil {
		t.Fatalf("delta preview: %v", err)
	}
	if len(deltaPrev.RowErrors) != 0 {
		t.Fatalf("unexpected delta row_errors: %+v", deltaPrev.RowErrors)
	}
	deltaInput.ExpectedRevision = deltaPrev.Revision
	deltaRes, err := svc.ApplySpecialGroupRosterOverhaul(ctx, deltaInput)
	if err != nil {
		t.Fatalf("delta apply: %v", err)
	}
	if deltaRes.AppliedAdds != 2 || deltaRes.AppliedRemoves != 1 || deltaRes.AppliedMoves != 1 {
		t.Fatalf("unexpected delta apply counts: %+v", deltaRes)
	}

	// Target-rosters mode: case-insensitive email/enrollment/employee resolution, cross-group move decomposition,
	// existing DEACTIVATED unchanged vs newly added DEACTIVATED rejected, and revision conflict detection.
	if _, err := pool.Exec(ctx, `INSERT INTO special_group_memberships (special_group_id, person_id, ended_at) VALUES ($1, $2, NULL) ON CONFLICT (special_group_id, person_id) WHERE ended_at IS NULL DO NOTHING`, sgA.ID, pDeact.ID); err != nil {
		t.Fatalf("re-seed pDeact in sgA: %v", err)
	}
	targetWithErrs := academic.SpecialGroupRosterOverhaulInput{
		TargetRosters: []academic.SpecialGroupTargetRosterInput{
			{SpecialGroupID: sgA.ID, Identifiers: []string{"  enr-sg-4 ", "unknown@test.edu"}},
			{SpecialGroupID: sgB.ID, Identifiers: []string{"ENR-SG-4", "emp-sg-3"}},
		},
	}
	trErrPrev, err := svc.PreviewSpecialGroupRosterOverhaul(ctx, targetWithErrs)
	if err != nil {
		t.Fatalf("target_rosters error preview: %v", err)
	}
	if len(trErrPrev.RowErrors) != 2 {
		t.Fatalf("expected 2 target_rosters row_errors (unknown + newly added DEACTIVATED), got %+v", trErrPrev.RowErrors)
	}

	// Clean target_rosters: move p3 (sgB -> sgA), keep pDeact in sgA (unchanged), remove p1 from sgB, add p2 to sgB.
	cleanTarget := academic.SpecialGroupRosterOverhaulInput{
		TargetRosters: []academic.SpecialGroupTargetRosterInput{
			{SpecialGroupID: sgA.ID, Identifiers: []string{"enr-sg-4", "EMP-SG-3"}},
			{SpecialGroupID: sgB.ID, Identifiers: []string{"SG-BOB@TEST.EDU"}},
		},
	}
	trPrev, err := svc.PreviewSpecialGroupRosterOverhaul(ctx, cleanTarget)
	if err != nil {
		t.Fatalf("clean target_rosters preview: %v", err)
	}
	if len(trPrev.RowErrors) != 0 || len(trPrev.Groups) != 2 {
		t.Fatalf("unexpected clean target preview: %+v", trPrev)
	}
	// Alpha Club (sgA): pDeact unchanged (1), p3 moved_in (1), final_count 2.
	// Beta Club (sgB): p3 moved_out (1), p1 removed (1), p2 added (1), unchanged 0, final_count 1.
	if trPrev.Groups[0].Name != "Alpha Club" || trPrev.Groups[0].Unchanged != 1 || trPrev.Groups[0].MovedIn != 1 || trPrev.Groups[0].FinalCount != 2 {
		t.Fatalf("unexpected Alpha Club diff: %+v", trPrev.Groups[0])
	}
	if trPrev.Groups[1].Name != "Beta Club" || trPrev.Groups[1].MovedOut != 1 || trPrev.Groups[1].Removed != 1 || trPrev.Groups[1].Added != 1 || trPrev.Groups[1].FinalCount != 1 {
		t.Fatalf("unexpected Beta Club diff: %+v", trPrev.Groups[1])
	}

	// Concurrent metadata update causes 409 REVISION_CONFLICT on Apply!
	if _, err := svc.UpdateSpecialGroup(ctx, sgA.Slug, academic.UpdateSpecialGroupInput{
		EffectiveFrom: new(today.AddDate(0, -1, -1)),
	}); err != nil {
		t.Fatalf("concurrent UpdateSpecialGroup: %v", err)
	}
	cleanTarget.ExpectedRevision = trPrev.Revision
	if _, err := svc.ApplySpecialGroupRosterOverhaul(ctx, cleanTarget); err == nil {
		t.Fatalf("expected 409 REVISION_CONFLICT after concurrent UpdateSpecialGroup")
	} else if aErr, ok := apperr.As(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != academic.ErrCodeRevisionConflict {
		t.Fatalf("expected 409 REVISION_CONFLICT, got %v", err)
	}

	// Re-preview and Apply succeeds.
	trPrev2, err := svc.PreviewSpecialGroupRosterOverhaul(ctx, cleanTarget)
	if err != nil {
		t.Fatalf("re-preview: %v", err)
	}
	cleanTarget.ExpectedRevision = trPrev2.Revision
	trApply, err := svc.ApplySpecialGroupRosterOverhaul(ctx, cleanTarget)
	if err != nil {
		t.Fatalf("apply after re-preview: %v", err)
	}
	if trApply.AppliedMoves != 1 || trApply.AppliedRemoves != 1 || trApply.AppliedAdds != 1 {
		t.Fatalf("unexpected target apply counts: %+v", trApply)
	}
}

func TestListSubjectsMappedGroupCountAllRolesAndSanitizeCSVCell(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	pSvc, svcErr8 := person.NewService(pool, time.UTC)
	if svcErr8 != nil {
		panic(svcErr8)
	}
	seedHierarchy(t, svc)

	admin, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "subj-admin@example.edu")
	if err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	mgmt, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Mgmt", Email: "subj-mgmt@example.edu", Roles: []auth.Role{auth.RoleManagement},
	})
	if err != nil {
		t.Fatalf("create mgmt: %v", err)
	}
	empF, empG, enrS := "EMP-SF1", "EMP-SG1", "ENR-SS1"
	fac, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Faculty", Email: "subj-fac@example.edu", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &empF,
	})
	if err != nil {
		t.Fatalf("create fac: %v", err)
	}
	guest, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Guest", Email: "subj-guest@example.edu", Roles: []auth.Role{auth.RoleGuestInstructor}, EmployeeID: &empG,
	})
	if err != nil {
		t.Fatalf("create guest: %v", err)
	}
	stu, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student", Email: "subj-stu@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrS,
	})
	if err != nil {
		t.Fatalf("create stu: %v", err)
	}

	today := time.Now().UTC()
	ag1, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{"college": new("IIT"), "degree": new("BTech"), "branch": new("CS"), "batch": new("2028"), "semester": new("1")}, EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("create ag1: %v", err)
	}
	ag2, err := svc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{"college": new("IIT"), "degree": new("BTech"), "branch": new("CS"), "batch": new("2028"), "semester": new("2")}, EffectiveFrom: today,
	})
	if err != nil {
		t.Fatalf("create ag2: %v", err)
	}
	subj, err := svc.CreateSubject(ctx, "CS505", "Distributed Systems")
	if err != nil {
		t.Fatalf("CreateSubject: %v", err)
	}
	if _, err := svc.MapSubjectToGroups(ctx, subj.ID, []uuid.UUID{ag1.ID, ag2.ID}); err != nil {
		t.Fatalf("MapSubjectToGroups: %v", err)
	}
	if _, err := svc.CreateInitialPlacement(ctx, stu.ID, ag1.ID, today, nil); err != nil {
		t.Fatalf("place student in ag1: %v", err)
	}
	if _, err := svc.BulkAssignInstructors(ctx, []uuid.UUID{ag1.ID}, []uuid.UUID{guest.ID}); err != nil {
		t.Fatalf("assign guest to ag1: %v", err)
	}

	assertCount := func(viewer auth.SessionPrincipal, want int) {
		t.Helper()
		res, lErr := svc.ListSubjects(ctx, viewer, academic.ListSubjectsFilter{})
		if lErr != nil || len(res.Items) != 1 || res.Items[0].MappedGroupCount != want {
			t.Fatalf("role %s: expected mapped_group_count=%d, got %+v err=%v", viewer.ActiveRole, want, res.Items, lErr)
		}
	}
	assertCount(auth.SessionPrincipal{PersonID: admin.ID, ActiveRole: auth.RoleAdmin}, 2)
	assertCount(auth.SessionPrincipal{PersonID: mgmt.ID, ActiveRole: auth.RoleManagement}, 2)
	assertCount(auth.SessionPrincipal{PersonID: fac.ID, ActiveRole: auth.RoleFaculty}, 2)
	assertCount(auth.SessionPrincipal{PersonID: guest.ID, ActiveRole: auth.RoleGuestInstructor}, 1)
	assertCount(auth.SessionPrincipal{PersonID: stu.ID, ActiveRole: auth.RoleStudent}, 1)

	// A7b CSV formula injection neutralization cases.
	cases := []struct {
		in   string
		want string
	}{
		{"plain", "plain"},
		{"-42", "'-42"},
		{"\n=cmd()", "'\n=cmd()"},
		{"\u00A0+SUM(A1)", "'\u00A0+SUM(A1)"},
		{"\uFF1D1+1", "'\uFF1D1+1"},
		{"\uFF0B1", "'\uFF0B1"},
		{"\uFF0D1", "'\uFF0D1"},
		{"\uFF20SUM(1,2)", "'\uFF20SUM(1,2)"},
	}
	for _, tc := range cases {
		if got := csvutil.SanitizeCSVCell(tc.in); got != tc.want {
			t.Fatalf("SanitizeCSVCell(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

//go:fix inline

func TestSpecialGroupMembershipMultiIntervalReAddHistory(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	pool := pgtest.NewPool(t)
	svc := academic.NewService(pool, time.UTC)
	pSvc, err := person.NewService(pool, time.UTC)
	if err != nil {
		t.Fatalf("person.NewService: %v", err)
	}

	stu := seedPerson(t, pSvc, "ReAdd Student", "sg-readd@test.edu", auth.RoleStudent, "ENR-SG-READD")
	sg, err := svc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Multi-Interval Club",
		EffectiveFrom: time.Now().UTC().AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("CreateSpecialGroup: %v", err)
	}

	// Interval 1: add -> remove (soft-end).
	if _, err := svc.AddSpecialGroupMembers(ctx, sg.Slug, []uuid.UUID{stu.ID}); err != nil {
		t.Fatalf("first add: %v", err)
	}
	// Duplicate add while active must be idempotent (still 1 row).
	if _, err := svc.AddSpecialGroupMembers(ctx, sg.Slug, []uuid.UUID{stu.ID}); err != nil {
		t.Fatalf("idempotent active add: %v", err)
	}
	if err := svc.RemoveSpecialGroupMember(ctx, sg.Slug, stu.ID); err != nil {
		t.Fatalf("remove member: %v", err)
	}

	// Interval 2: re-add -> must preserve interval 1 row and insert a new active row.
	if _, err := svc.AddSpecialGroupMembers(ctx, sg.Slug, []uuid.UUID{stu.ID}); err != nil {
		t.Fatalf("re-add member: %v", err)
	}

	var totalRows, endedRows, activeRows int
	if err := pool.QueryRow(ctx, `
		SELECT
			count(*),
			count(*) FILTER (WHERE ended_at IS NOT NULL AND ended_at > joined_at),
			count(*) FILTER (WHERE ended_at IS NULL)
		FROM special_group_memberships
		WHERE special_group_id = $1 AND person_id = $2`,
		sg.ID, stu.ID,
	).Scan(&totalRows, &endedRows, &activeRows); err != nil {
		t.Fatalf("query membership intervals: %v", err)
	}
	if totalRows != 2 || endedRows != 1 || activeRows != 1 {
		t.Fatalf("expected 2 intervals (1 ended, 1 active) after remove+re-add, got total=%d ended=%d active=%d", totalRows, endedRows, activeRows)
	}
}
