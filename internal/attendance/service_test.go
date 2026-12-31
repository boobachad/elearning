package attendance_test

import (
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/apperr"
	"github.com/boobachad/elearning/internal/attendance"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/pgutil"
	"github.com/boobachad/elearning/internal/session"
)

type attendanceFixture struct {
	pool     *pgxpool.Pool
	attSvc   *attendance.Service
	sessSvc  *session.Service
	acSvc    *academic.Service
	admin    auth.SessionPrincipal
	mgmt     auth.SessionPrincipal
	facA     auth.SessionPrincipal
	facB     auth.SessionPrincipal
	stuA1    auth.SessionPrincipal
	stuA2    auth.SessionPrincipal
	stuB1    auth.SessionPrincipal
	stuLate  auth.SessionPrincipal
	ag1      academic.AcademicGroup
	ag2      academic.AcademicGroup
	sbA1     academic.AcademicSubBatch
	sbA2     academic.AcademicSubBatch
	sbB1     academic.AcademicSubBatch
	subCS101 academic.Subject
	sg1      academic.SpecialGroup
}

func setupAttendanceFixture(t *testing.T) attendanceFixture {
	t.Helper()
	ctx := t.Context()
	pool := pgtest.NewPool(t)
	acSvc := academic.NewService(pool, time.UTC)
	pSvc, err := person.NewService(pool, time.UTC)
	if err != nil {
		t.Fatalf("person.NewService: %v", err)
	}
	sessSvc, err := session.NewService(pool, nil, time.UTC)
	if err != nil {
		t.Fatalf("session.NewService: %v", err)
	}
	attSvc, err := attendance.NewService(pool, acSvc)
	if err != nil {
		t.Fatalf("attendance.NewService: %v", err)
	}

	mkPerson := func(name, email string, role auth.Role, affil string) auth.SessionPrincipal {
		in := person.CreatePersonInput{Name: name, Email: email, Roles: []auth.Role{role}}
		switch role {
		case auth.RoleStudent:
			in.EnrollmentNumber = &affil
		case auth.RoleFaculty, auth.RoleGuestInstructor:
			in.EmployeeID = &affil
		case auth.RoleAdmin, auth.RoleManagement:
		}
		p, pErr := pSvc.CreatePerson(ctx, auth.RoleAdmin, in)
		if pErr != nil {
			t.Fatalf("create %s: %v", email, pErr)
		}
		return auth.SessionPrincipal{PersonID: p.ID, ActiveRole: role, Name: p.Name, Email: p.Email}
	}

	admin := mkPerson("Admin", "admin@att.test", auth.RoleAdmin, "")
	mgmt := mkPerson("Mgmt", "mgmt@att.test", auth.RoleManagement, "")
	facA := mkPerson("Faculty A", "faca@att.test", auth.RoleFaculty, "FAC-ATT-A")
	facB := mkPerson("Faculty B", "facb@att.test", auth.RoleFaculty, "FAC-ATT-B")
	stuA1 := mkPerson("Alice A1", "alice@att.test", auth.RoleStudent, "ENR-ATT-1")
	stuA2 := mkPerson("Bob A2", "bob@att.test", auth.RoleStudent, "ENR-ATT-2")
	stuB1 := mkPerson("Charlie B1", "charlie@att.test", auth.RoleStudent, "ENR-ATT-3")
	stuLate := mkPerson("Dana Late", "dana@att.test", auth.RoleStudent, "ENR-ATT-4")

	if _, err := acSvc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "batch", Label: "Batch", IsRequired: true},
		{Position: 2, Key: "division", Label: "Division", IsRequired: true},
	}); err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}

	past := time.Now().UTC().AddDate(0, -2, 0)
	ag1, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{"batch": new("2026"), "division": new("A")}, EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create ag1: %v", err)
	}
	ag2, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{"batch": new("2026"), "division": new("B")}, EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create ag2: %v", err)
	}

	sbA1, err := acSvc.CreateSubBatch(ctx, ag1.Slug, "A1")
	if err != nil {
		t.Fatalf("CreateSubBatch A1: %v", err)
	}
	sbA2, err := acSvc.CreateSubBatch(ctx, ag1.Slug, "A2")
	if err != nil {
		t.Fatalf("CreateSubBatch A2: %v", err)
	}
	sbB1, err := acSvc.CreateSubBatch(ctx, ag2.Slug, "B1")
	if err != nil {
		t.Fatalf("CreateSubBatch B1: %v", err)
	}

	placedAt := time.Now().UTC().AddDate(0, 0, -10).Truncate(time.Second)
	if _, err := acSvc.CreateInitialPlacement(ctx, stuA1.PersonID, ag1.ID, placedAt, &sbA1.ID); err != nil {
		t.Fatalf("place stuA1: %v", err)
	}
	if _, err := acSvc.CreateInitialPlacement(ctx, stuA2.PersonID, ag1.ID, placedAt, &sbA2.ID); err != nil {
		t.Fatalf("place stuA2: %v", err)
	}
	if _, err := acSvc.CreateInitialPlacement(ctx, stuB1.PersonID, ag2.ID, placedAt, &sbB1.ID); err != nil {
		t.Fatalf("place stuB1: %v", err)
	}

	subCS101, err := acSvc.CreateSubject(ctx, "CS101", "Algorithms")
	if err != nil {
		t.Fatalf("CreateSubject: %v", err)
	}
	if _, err := acSvc.MapSubjectToGroups(ctx, subCS101.ID, []uuid.UUID{ag1.ID, ag2.ID}); err != nil {
		t.Fatalf("MapSubjectToGroups: %v", err)
	}

	sg1, err := acSvc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name: "AI Research", EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("CreateSpecialGroup: %v", err)
	}
	if _, err := acSvc.AddSpecialGroupInstructors(ctx, sg1.Slug, []uuid.UUID{facA.PersonID}); err != nil {
		t.Fatalf("AddSpecialGroupInstructors: %v", err)
	}

	return attendanceFixture{
		pool: pool, attSvc: attSvc, sessSvc: sessSvc, acSvc: acSvc,
		admin: admin, mgmt: mgmt, facA: facA, facB: facB,
		stuA1: stuA1, stuA2: stuA2, stuB1: stuB1, stuLate: stuLate,
		ag1: ag1, ag2: ag2, sbA1: sbA1, sbA2: sbA2, sbB1: sbB1,
		subCS101: subCS101, sg1: sg1,
	}
}

func assertAppErr(t *testing.T, err error, status int, code string) {
	t.Helper()
	aErr, ok := apperr.As(err)
	if !ok {
		t.Fatalf("expected *apperr.Error(%d %s), got %v", status, code, err)
	}
	if aErr.Status != status || aErr.Code != code {
		t.Fatalf("expected (%d %s), got (%d %s): %s", status, code, aErr.Status, aErr.Code, aErr.Message)
	}
}

func TestComputeStatusPercentagesHamiltonMethod(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		in    []attendance.StatusCount
		denom int
		want  []int
	}{
		{
			name: "three_way_tie_sums_to_100_by_display_order",
			in: []attendance.StatusCount{
				{Code: "PRESENT", DisplayOrder: 1, Count: 1},
				{Code: "ABSENT", DisplayOrder: 2, Count: 1},
				{Code: "LATE", DisplayOrder: 3, Count: 1},
			},
			denom: 3,
			want:  []int{34, 33, 33},
		},
		{
			name: "exact_halves",
			in: []attendance.StatusCount{
				{Code: "PRESENT", DisplayOrder: 1, Count: 10},
				{Code: "ABSENT", DisplayOrder: 2, Count: 10},
			},
			denom: 20,
			want:  []int{50, 50},
		},
		{
			name: "zero_denominator_returns_zeros",
			in: []attendance.StatusCount{
				{Code: "PRESENT", DisplayOrder: 1, Count: 0},
				{Code: "ABSENT", DisplayOrder: 2, Count: 0},
			},
			denom: 0,
			want:  []int{0, 0},
		},
		{
			name: "code_tiebreaker_when_display_order_equal",
			in: []attendance.StatusCount{
				{Code: "ZETA", DisplayOrder: 10, Count: 1},
				{Code: "ALPHA", DisplayOrder: 10, Count: 1},
				{Code: "BETA", DisplayOrder: 10, Count: 1},
			},
			denom: 3,
			want:  []int{33, 34, 33},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := attendance.ComputeStatusPercentages(tc.in, tc.denom)
			if len(got) != len(tc.want) {
				t.Fatalf("len=%d, want %d", len(got), len(tc.want))
			}
			sum := 0
			for i := range got {
				if got[i].Percentage != tc.want[i] {
					t.Fatalf("index %d (%s): got %d%%, want %d%%", i, got[i].Code, got[i].Percentage, tc.want[i])
				}
				sum += got[i].Percentage
			}
			if tc.denom > 0 && sum != 100 {
				t.Fatalf("percentages sum=%d, want 100", sum)
			}
		})
	}
}

func TestAttendanceStatusesCRUDAndSystemProtection(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fx := setupAttendanceFixture(t)

	// Seeded system statuses PRESENT & ABSENT.
	seeded, err := fx.attSvc.ListStatuses(ctx, fx.stuA1, false)
	if err != nil || len(seeded) != 2 || seeded[0].Code != "PRESENT" || seeded[1].Code != "ABSENT" {
		t.Fatalf("unexpected seeded statuses: %+v err=%v", seeded, err)
	}

	// Non-Admin/Mgmt cannot create or update statuses.
	_, err = fx.attSvc.CreateStatus(ctx, fx.facA, attendance.CreateStatusInput{
		Code: "LATE", Label: "Late", Tone: attendance.ToneWarning,
	})
	assertAppErr(t, err, http.StatusForbidden, attendance.ErrCodeForbidden)

	// Invalid code / tone / label rejected.
	_, err = fx.attSvc.CreateStatus(ctx, fx.admin, attendance.CreateStatusInput{
		Code: "bad code!", Label: "Bad", Tone: attendance.ToneNeutral,
	})
	assertAppErr(t, err, http.StatusBadRequest, attendance.ErrCodeBadRequest)

	// Create custom status LATE; duplicate fails with 409.
	order := 3
	late, err := fx.attSvc.CreateStatus(ctx, fx.mgmt, attendance.CreateStatusInput{
		Code: "late", Label: "Late", Tone: attendance.ToneWarning, DisplayOrder: &order,
	})
	if err != nil || late.Code != "LATE" || late.IsSystem || !late.IsActive {
		t.Fatalf("unexpected created status: %+v err=%v", late, err)
	}
	_, err = fx.attSvc.CreateStatus(ctx, fx.admin, attendance.CreateStatusInput{
		Code: "LATE", Label: "Duplicate", Tone: attendance.ToneWarning,
	})
	assertAppErr(t, err, http.StatusConflict, attendance.ErrCodeStatusAlreadyExists)

	// Cannot deactivate system status PRESENT.
	_, err = fx.attSvc.UpdateStatus(ctx, fx.admin, seeded[0].ID, attendance.UpdateStatusInput{
		Label: "Present", Tone: attendance.TonePositive, DisplayOrder: 1, IsActive: false,
	})
	assertAppErr(t, err, http.StatusBadRequest, attendance.ErrCodeSystemStatusProtected)

	// Deactivate custom status LATE; faculty/student only see active even with includeInactive=true.
	deact, err := fx.attSvc.UpdateStatus(ctx, fx.admin, late.ID, attendance.UpdateStatusInput{
		Label: "Tardy", Tone: attendance.ToneWarning, DisplayOrder: 3, IsActive: false,
	})
	if err != nil || deact.IsActive || deact.Label != "Tardy" {
		t.Fatalf("unexpected updated status: %+v err=%v", deact, err)
	}
	facList, err := fx.attSvc.ListStatuses(ctx, fx.facA, true)
	if err != nil || len(facList) != 2 {
		t.Fatalf("expected 2 active statuses for faculty, got %d err=%v", len(facList), err)
	}
	adminList, err := fx.attSvc.ListStatuses(ctx, fx.admin, true)
	if err != nil || len(adminList) != 3 {
		t.Fatalf("expected 3 statuses (including inactive) for admin, got %d err=%v", len(adminList), err)
	}
}

func TestAttendanceEligibilityBulkUpsertLockAndOverride(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fx := setupAttendanceFixture(t)

	statuses, err := fx.attSvc.ListStatuses(ctx, fx.admin, false)
	if err != nil {
		t.Fatalf("ListStatuses: %v", err)
	}
	presentID, absentID := statuses[0].ID, statuses[1].ID

	// Create inactive custom status to verify inactive rejection.
	inactive, err := fx.attSvc.CreateStatus(ctx, fx.admin, attendance.CreateStatusInput{
		Code: "EXCUSED", Label: "Excused", Tone: attendance.ToneNeutral,
	})
	if err != nil {
		t.Fatalf("CreateStatus EXCUSED: %v", err)
	}
	if _, err := fx.attSvc.UpdateStatus(ctx, fx.admin, inactive.ID, attendance.UpdateStatusInput{
		Label: "Excused", Tone: attendance.ToneNeutral, DisplayOrder: 100, IsActive: false,
	}); err != nil {
		t.Fatalf("deactivate EXCUSED: %v", err)
	}

	// Start cross-division session A1 + B1.
	sess, err := fx.sessSvc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Cross-Div Lab",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &fx.sbA1.ID},
			{AcademicGroupID: fx.ag2.ID, SubBatchID: &fx.sbB1.ID},
		},
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// Place stuLate into ag1/A1 AFTER session started -> must NOT be point-in-time eligible.
	if _, err := fx.acSvc.CreateInitialPlacement(ctx, fx.stuLate.PersonID, fx.ag1.ID, sess.StartedAt.Add(time.Minute), &fx.sbA1.ID); err != nil {
		t.Fatalf("place stuLate after start: %v", err)
	}

	// Peer faculty & student blocked from staff roll call.
	_, err = fx.attSvc.GetSessionAttendance(ctx, fx.facB, sess.ID)
	assertAppErr(t, err, http.StatusForbidden, attendance.ErrCodeForbidden)
	_, err = fx.attSvc.GetSessionAttendance(ctx, fx.stuA1, sess.ID)
	assertAppErr(t, err, http.StatusForbidden, attendance.ErrCodeForbidden)

	// Eligible roll-call union has exactly stuA1 and stuB1 (excludes stuA2 and stuLate).
	sheet, err := fx.attSvc.GetSessionAttendance(ctx, fx.facA, sess.ID)
	if err != nil {
		t.Fatalf("GetSessionAttendance: %v", err)
	}
	if sheet.State != attendance.StateNotTaken || len(sheet.Students) != 2 {
		t.Fatalf("expected NOT_TAKEN with 2 eligible students, got state=%s len=%d", sheet.State, len(sheet.Students))
	}

	// Before roll call: eligible student sees {Taken: false}; untaken session excluded from summary.
	myPre, err := fx.attSvc.GetMySessionAttendance(ctx, fx.stuA1, sess.ID)
	if err != nil || myPre.Taken {
		t.Fatalf("expected Taken=false pre-save, got %+v err=%v", myPre, err)
	}
	sumPre, err := fx.attSvc.GetMyAttendanceSummary(ctx, fx.stuA1, attendance.StudentAttendanceFilter{})
	if err != nil || sumPre.SessionsConducted != 0 {
		t.Fatalf("expected 0 conducted pre-save, got %+v err=%v", sumPre, err)
	}
	// Ineligible student (stuA2) gets 403 on my-attendance.
	_, err = fx.attSvc.GetMySessionAttendance(ctx, fx.stuA2, sess.ID)
	assertAppErr(t, err, http.StatusForbidden, attendance.ErrCodeForbidden)

	// Reject ineligible student and inactive status.
	_, err = fx.attSvc.SaveSessionAttendance(ctx, fx.facA, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks: []attendance.MarkInput{{StudentID: fx.stuA2.PersonID, StatusID: presentID}},
	})
	assertAppErr(t, err, http.StatusBadRequest, attendance.ErrCodeStudentNotEligible)

	_, err = fx.attSvc.SaveSessionAttendance(ctx, fx.facA, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks: []attendance.MarkInput{{StudentID: fx.stuA1.PersonID, StatusID: inactive.ID}},
	})
	assertAppErr(t, err, http.StatusBadRequest, attendance.ErrCodeStatusInactive)

	// Bulk upsert (with duplicate student_id -> deduplicated last-write-wins).
	saved, err := fx.attSvc.SaveSessionAttendance(ctx, fx.facA, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks: []attendance.MarkInput{
			{StudentID: fx.stuB1.PersonID, StatusID: absentID, Note: "Sick"},
			{StudentID: fx.stuA1.PersonID, StatusID: absentID},
			{StudentID: fx.stuA1.PersonID, StatusID: presentID, Note: "On time"},
		},
	})
	if err != nil || saved.WasOverride || saved.SavedCount != 2 || saved.Attendance.State != attendance.StateTaken {
		t.Fatalf("unexpected SaveSessionAttendance result: %+v err=%v", saved, err)
	}

	// Student self view & summary now reflect TAKEN session.
	myPost, err := fx.attSvc.GetMySessionAttendance(ctx, fx.stuA1, sess.ID)
	if err != nil || !myPost.Taken || myPost.Status == nil || myPost.Status.Code != "PRESENT" {
		t.Fatalf("unexpected my-attendance post-save: %+v err=%v", myPost, err)
	}
	sumPost, err := fx.attSvc.GetMyAttendanceSummary(ctx, fx.stuA1, attendance.StudentAttendanceFilter{})
	if err != nil || sumPost.SessionsConducted != 1 || len(sumPost.Sessions) != 1 || sumPost.StatusCounts[0].Percentage != 100 {
		t.Fatalf("unexpected student summary post-save: %+v err=%v", sumPost, err)
	}

	// Lock session (> 24h past end); backdate started_at too so ended_at >= started_at holds.
	lockStarted := time.Now().UTC().Add(-27 * time.Hour)
	lockEnded := time.Now().UTC().Add(-26 * time.Hour)
	if _, err := fx.pool.Exec(ctx, `UPDATE teaching_sessions SET started_at = $2, ended_at = $3 WHERE id = $1`, sess.ID, lockStarted, lockEnded); err != nil {
		t.Fatalf("backdate session lock window: %v", err)
	}

	// Faculty blocked with 409 SESSION_LOCKED.
	_, err = fx.attSvc.SaveSessionAttendance(ctx, fx.facA, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks: []attendance.MarkInput{{StudentID: fx.stuA1.PersonID, StatusID: absentID}},
	})
	assertAppErr(t, err, http.StatusConflict, attendance.ErrCodeSessionLocked)

	// Admin without override_reason or < 10 chars blocked with 400 OVERRIDE_REASON_REQUIRED.
	shortReason := "too short"
	_, err = fx.attSvc.SaveSessionAttendance(ctx, fx.admin, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks:          []attendance.MarkInput{{StudentID: fx.stuA1.PersonID, StatusID: absentID}},
		OverrideReason: &shortReason,
	})
	assertAppErr(t, err, http.StatusBadRequest, attendance.ErrCodeOverrideReasonRequired)

	// Admin with valid override_reason succeeds with WasOverride=true.
	validReason := "Corrected clerical error per faculty email"
	ovRes, err := fx.attSvc.SaveSessionAttendance(ctx, fx.admin, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks:          []attendance.MarkInput{{StudentID: fx.stuA1.PersonID, StatusID: absentID}},
		OverrideReason: &validReason,
	})
	if err != nil || !ovRes.WasOverride || ovRes.OverrideReason != validReason {
		t.Fatalf("expected override success, got %+v err=%v", ovRes, err)
	}

	// Multi-interval special_group_memberships point-in-time attendance eligibility:
	// stuA1 joins sg1 -> session starts -> stuA1 removed -> stuA1 re-added -> still eligible for earlier session!
	if _, err := fx.acSvc.AddSpecialGroupMembers(ctx, fx.sg1.Slug, []uuid.UUID{fx.stuA1.PersonID}); err != nil {
		t.Fatalf("add stuA1 to sg1: %v", err)
	}
	sgSess, err := fx.sessSvc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:           "AI Seminar",
		GroupType:       session.GroupTypeSpecial,
		SpecialGroupIDs: []uuid.UUID{fx.sg1.ID},
	})
	if err != nil {
		t.Fatalf("CreateSession special: %v", err)
	}
	if err := fx.acSvc.RemoveSpecialGroupMember(ctx, fx.sg1.Slug, fx.stuA1.PersonID); err != nil {
		t.Fatalf("remove stuA1 from sg1: %v", err)
	}
	if _, err := fx.acSvc.AddSpecialGroupMembers(ctx, fx.sg1.Slug, []uuid.UUID{fx.stuA1.PersonID}); err != nil {
		t.Fatalf("re-add stuA1 to sg1: %v", err)
	}
	sgSheet, err := fx.attSvc.GetSessionAttendance(ctx, fx.facA, sgSess.ID)
	if err != nil || len(sgSheet.Students) != 1 || sgSheet.Students[0].StudentID != fx.stuA1.PersonID {
		t.Fatalf("expected stuA1 point-in-time eligible after remove+re-add, got %+v err=%v", sgSheet.Students, err)
	}
}

func TestAttendanceConcurrentSaveNoDeadlocks(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fx := setupAttendanceFixture(t)

	statuses, err := fx.attSvc.ListStatuses(ctx, fx.admin, false)
	if err != nil {
		t.Fatalf("ListStatuses: %v", err)
	}
	presentID, absentID := statuses[0].ID, statuses[1].ID

	sess, err := fx.sessSvc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Concurrent Roll Call",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{
			{AcademicGroupID: fx.ag1.ID, SubBatchID: &fx.sbA1.ID},
			{AcademicGroupID: fx.ag2.ID, SubBatchID: &fx.sbB1.ID},
		},
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		deadlocks []error
		otherErrs []error
	)

	runWorker := func(first, second uuid.UUID, stA, stB uuid.UUID) {
		for range 12 {
			_, sErr := fx.attSvc.SaveSessionAttendance(ctx, fx.facA, sess.ID, attendance.SaveSessionAttendanceInput{
				Marks: []attendance.MarkInput{
					{StudentID: first, StatusID: stA},
					{StudentID: second, StatusID: stB},
				},
			})
			if sErr == nil {
				continue
			}
			var pgErr *pgconn.PgError
			mu.Lock()
			if errors.As(sErr, &pgErr) && pgErr.Code == pgutil.ErrCodeDeadlockDetected {
				deadlocks = append(deadlocks, sErr)
			} else {
				otherErrs = append(otherErrs, sErr)
			}
			mu.Unlock()
		}
	}

	wg.Go(func() { runWorker(fx.stuA1.PersonID, fx.stuB1.PersonID, presentID, absentID) })
	wg.Go(func() { runWorker(fx.stuB1.PersonID, fx.stuA1.PersonID, absentID, presentID) })
	wg.Wait()

	if len(deadlocks) > 0 {
		t.Fatalf("detected %d deadlock(s): %v", len(deadlocks), deadlocks)
	}
	if len(otherErrs) > 0 {
		t.Fatalf("detected %d unexpected error(s): %v", len(otherErrs), otherErrs)
	}
}

func TestUnmarkedBucketAndFacultyCohortAllocation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fx := setupAttendanceFixture(t)

	statuses, err := fx.attSvc.ListStatuses(ctx, fx.admin, false)
	if err != nil {
		t.Fatalf("ListStatuses: %v", err)
	}
	var presentID uuid.UUID
	for _, st := range statuses {
		if st.Code == "PRESENT" {
			presentID = st.ID
		}
	}

	// Create two sessions for ag1 (stuA1 & stuA2 both eligible).
	s1, err := fx.sessSvc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Lecture 1",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	})
	if err != nil {
		t.Fatalf("CreateSession s1: %v", err)
	}
	if _, err := fx.sessSvc.EndSession(ctx, fx.facA, s1.Slug); err != nil {
		t.Fatalf("EndSession s1: %v", err)
	}
	s2, err := fx.sessSvc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Lecture 2",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	})
	if err != nil {
		t.Fatalf("CreateSession s2: %v", err)
	}

	// Mark both students in s1; mark only stuA1 in s2 (leave stuA2 unmarked in a TAKEN session).
	if _, err := fx.attSvc.SaveSessionAttendance(ctx, fx.facA, s1.ID, attendance.SaveSessionAttendanceInput{
		Marks: []attendance.MarkInput{
			{StudentID: fx.stuA1.PersonID, StatusID: presentID},
			{StudentID: fx.stuA2.PersonID, StatusID: presentID},
		},
	}); err != nil {
		t.Fatalf("SaveSessionAttendance s1: %v", err)
	}
	if _, err := fx.attSvc.SaveSessionAttendance(ctx, fx.facA, s2.ID, attendance.SaveSessionAttendanceInput{
		Marks: []attendance.MarkInput{
			{StudentID: fx.stuA1.PersonID, StatusID: presentID},
		},
	}); err != nil {
		t.Fatalf("SaveSessionAttendance s2: %v", err)
	}

	// Option B: stuA2 has 1 Present + 1 UNMARKED out of 2 conducted => 50% + 50% = 100%.
	sumA2, err := fx.attSvc.GetMyAttendanceSummary(ctx, fx.stuA2, attendance.StudentAttendanceFilter{})
	if err != nil {
		t.Fatalf("GetMyAttendanceSummary stuA2: %v", err)
	}
	if sumA2.SessionsConducted != 2 {
		t.Fatalf("expected 2 conducted sessions, got %d", sumA2.SessionsConducted)
	}
	var pctSum, unmarkedCount int
	for _, sc := range sumA2.StatusCounts {
		pctSum += sc.Percentage
		if sc.Code == "UNMARKED" {
			unmarkedCount = sc.Count
		}
	}
	var presentPct, unmarkedPct int
	for _, sc := range sumA2.StatusCounts {
		switch sc.Code {
		case "PRESENT":
			presentPct = sc.Percentage
		case "UNMARKED":
			unmarkedPct = sc.Percentage
		}
	}
	if unmarkedCount != 1 || pctSum != 100 || presentPct != 50 || unmarkedPct != 50 {
		t.Fatalf("expected UNMARKED=1 (50%%) and PRESENT (50%%) with pctSum=100, got unmarked=%d pctSum=%d counts=%+v", unmarkedCount, pctSum, sumA2.StatusCounts)
	}

	// Cohort row for stuA2 also includes UNMARKED=1 and pctSum=100.
	cohort, err := fx.attSvc.GetCohortAttendance(ctx, fx.facA, fx.ag1.Slug, attendance.CohortAttendanceFilter{})
	if err != nil {
		t.Fatalf("GetCohortAttendance allocated facA: %v", err)
	}
	var foundA2 bool
	for _, row := range cohort.Items {
		if row.StudentID != fx.stuA2.PersonID {
			continue
		}
		foundA2 = true
		rowPct := 0
		rowUnmarked := 0
		for _, sc := range row.StatusCounts {
			rowPct += sc.Percentage
			if sc.Code == "UNMARKED" {
				rowUnmarked = sc.Count
			}
		}
		if rowUnmarked != 1 || rowPct != 100 {
			t.Fatalf("expected cohort stuA2 UNMARKED=1 pctSum=100, got unmarked=%d pctSum=%d counts=%+v", rowUnmarked, rowPct, row.StatusCounts)
		}
	}
	if !foundA2 {
		t.Fatalf("stuA2 not found in cohort matrix: %+v", cohort.Items)
	}
}

func TestAttendanceRemoveResetTakenAtPreservationAndNoteSanitization(t *testing.T) {
	t.Parallel()
	fx := setupAttendanceFixture(t)
	ctx := t.Context()
	statuses, err := fx.attSvc.ListStatuses(ctx, fx.admin, false)
	if err != nil {
		t.Fatalf("ListStatuses: %v", err)
	}
	var presentID, absentID uuid.UUID
	for _, st := range statuses {
		switch st.Code {
		case "PRESENT":
			presentID = st.ID
		case "ABSENT":
			absentID = st.ID
		}
	}

	sess, err := fx.sessSvc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
		Title:     "Edge Case Session",
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// NUL byte and invalid UTF-8 in note must be rejected with 400.
	_, err = fx.attSvc.SaveSessionAttendance(ctx, fx.facA, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks: []attendance.MarkInput{{StudentID: fx.stuA1.PersonID, StatusID: presentID, Note: "bad\x00note"}},
	})
	assertAppErr(t, err, http.StatusBadRequest, attendance.ErrCodeBadRequest)
	_, err = fx.attSvc.SaveSessionAttendance(ctx, fx.facA, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks: []attendance.MarkInput{{StudentID: fx.stuA1.PersonID, StatusID: presentID, Note: string([]byte{0xff, 0xfe})}},
	})
	assertAppErr(t, err, http.StatusBadRequest, attendance.ErrCodeBadRequest)

	// Save initial mark -> state becomes TAKEN with taken_at set.
	saved1, err := fx.attSvc.SaveSessionAttendance(ctx, fx.facA, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks: []attendance.MarkInput{{StudentID: fx.stuA1.PersonID, StatusID: presentID}},
	})
	if err != nil {
		t.Fatalf("SaveSessionAttendance initial: %v", err)
	}
	if saved1.Attendance.State != attendance.StateTaken || saved1.Attendance.TakenAt == nil {
		t.Fatalf("expected TAKEN with taken_at, got %+v", saved1.Attendance)
	}
	origTakenAt := *saved1.Attendance.TakenAt

	// Subsequent edit preserves taken_at.
	saved2, err := fx.attSvc.SaveSessionAttendance(ctx, fx.facA, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks: []attendance.MarkInput{{StudentID: fx.stuA1.PersonID, StatusID: absentID}},
	})
	if err != nil {
		t.Fatalf("SaveSessionAttendance edit: %v", err)
	}
	if saved2.Attendance.TakenAt == nil || !saved2.Attendance.TakenAt.Equal(origTakenAt) {
		t.Fatalf("expected taken_at preserved (%v), got %v", origTakenAt, saved2.Attendance.TakenAt)
	}

	// Removing the last mark resets state to NOT_TAKEN.
	saved3, err := fx.attSvc.SaveSessionAttendance(ctx, fx.facA, sess.ID, attendance.SaveSessionAttendanceInput{
		RemoveStudentIDs: []uuid.UUID{fx.stuA1.PersonID},
	})
	if err != nil {
		t.Fatalf("SaveSessionAttendance remove last: %v", err)
	}
	if saved3.Attendance.State != attendance.StateNotTaken || saved3.RemovedCount != 1 || saved3.Attendance.TakenAt != nil {
		t.Fatalf("expected NOT_TAKEN with nil taken_at after removing last mark, got state=%s removed=%d taken_at=%v", saved3.Attendance.State, saved3.RemovedCount, saved3.Attendance.TakenAt)
	}
}

func TestRemovedSpecialGroupMemberBlockedOnSessionMyAttendanceButKeepsHistory(t *testing.T) {
	t.Parallel()
	fx := setupAttendanceFixture(t)
	ctx := t.Context()

	statuses, err := fx.attSvc.ListStatuses(ctx, fx.admin, false)
	if err != nil {
		t.Fatalf("ListStatuses: %v", err)
	}
	var presentID uuid.UUID
	for _, st := range statuses {
		if st.Code == "PRESENT" {
			presentID = st.ID
		}
	}

	if _, err := fx.acSvc.AddSpecialGroupMembers(ctx, fx.sg1.Slug, []uuid.UUID{fx.stuA1.PersonID}); err != nil {
		t.Fatalf("AddSpecialGroupMembers: %v", err)
	}
	specSess, err := fx.sessSvc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:           "Special Group Lab",
		GroupType:       session.GroupTypeSpecial,
		SpecialGroupIDs: []uuid.UUID{fx.sg1.ID},
	})
	if err != nil {
		t.Fatalf("CreateSession special: %v", err)
	}
	if _, err := fx.attSvc.SaveSessionAttendance(ctx, fx.facA, specSess.ID, attendance.SaveSessionAttendanceInput{
		Marks: []attendance.MarkInput{{StudentID: fx.stuA1.PersonID, StatusID: presentID}},
	}); err != nil {
		t.Fatalf("SaveSessionAttendance special: %v", err)
	}

	// While active member, /sessions/{id}/my-attendance returns 200 taken=true.
	before, err := fx.attSvc.GetMySessionAttendance(ctx, fx.stuA1, specSess.ID)
	if err != nil || !before.Taken || before.Status == nil || before.Status.Code != "PRESENT" {
		t.Fatalf("expected taken PRESENT before removal, got %+v err=%v", before, err)
	}

	// Remove student from special group.
	if err := fx.acSvc.RemoveSpecialGroupMember(ctx, fx.sg1.Slug, fx.stuA1.PersonID); err != nil {
		t.Fatalf("RemoveSpecialGroupMember: %v", err)
	}

	// Removed SG member is blocked on /sessions/{id}/my-attendance (403)...
	_, err = fx.attSvc.GetMySessionAttendance(ctx, fx.stuA1, specSess.ID)
	assertAppErr(t, err, http.StatusForbidden, attendance.ErrCodeForbidden)
	// ...but still sees their historical attendance record on /students/me/attendance.
	sum, err := fx.attSvc.GetMyAttendanceSummary(ctx, fx.stuA1, attendance.StudentAttendanceFilter{})
	if err != nil {
		t.Fatalf("GetMyAttendanceSummary after SG removal: %v", err)
	}
	if sum.SessionsConducted != 1 || len(sum.Sessions) != 1 || sum.Sessions[0].SessionID != specSess.ID {
		t.Fatalf("expected historical SG session in /students/me/attendance, got %+v", sum)
	}
}

func TestAttendanceRound3ValidationAndHistoricalStatusPreservation(t *testing.T) {
	t.Parallel()
	fx := setupAttendanceFixture(t)
	ctx := t.Context()

	// Label NUL byte and invalid UTF-8 rejected with 400.
	_, err := fx.attSvc.CreateStatus(ctx, fx.admin, attendance.CreateStatusInput{
		Code: "BAD_NUL", Label: "Bad\x00Label", Tone: "neutral",
	})
	assertAppErr(t, err, http.StatusBadRequest, attendance.ErrCodeBadRequest)
	_, err = fx.attSvc.CreateStatus(ctx, fx.admin, attendance.CreateStatusInput{
		Code: "BAD_UTF", Label: string([]byte{0xff, 0xfe}), Tone: "neutral",
	})
	assertAppErr(t, err, http.StatusBadRequest, attendance.ErrCodeBadRequest)

	// Create custom status, mark student, then deactivate status -> historical marks preserved everywhere.
	custom, err := fx.attSvc.CreateStatus(ctx, fx.mgmt, attendance.CreateStatusInput{
		Code: "FIELD_TRIP", Label: "Field Trip", Tone: "positive", DisplayOrder: new(50),
	})
	if err != nil {
		t.Fatalf("CreateStatus FIELD_TRIP: %v", err)
	}
	sess, err := fx.sessSvc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Field Trip Session",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID, SubBatchID: &fx.sbA1.ID}},
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// Overlapping student_id in marks and remove_student_ids rejected with 400.
	_, err = fx.attSvc.SaveSessionAttendance(ctx, fx.facA, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks:            []attendance.MarkInput{{StudentID: fx.stuA1.PersonID, StatusID: custom.ID}},
		RemoveStudentIDs: []uuid.UUID{fx.stuA1.PersonID},
	})
	assertAppErr(t, err, http.StatusBadRequest, attendance.ErrCodeBadRequest)

	// Mark stuA1 with FIELD_TRIP, then deactivate FIELD_TRIP via MANAGEMENT.
	if _, err := fx.attSvc.SaveSessionAttendance(ctx, fx.facA, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks: []attendance.MarkInput{{StudentID: fx.stuA1.PersonID, StatusID: custom.ID}},
	}); err != nil {
		t.Fatalf("SaveSessionAttendance custom: %v", err)
	}
	if _, err := fx.attSvc.UpdateStatus(ctx, fx.mgmt, custom.ID, attendance.UpdateStatusInput{
		Label: "Field Trip", Tone: "positive", DisplayOrder: 50, IsActive: false,
	}); err != nil {
		t.Fatalf("UpdateStatus deactivate: %v", err)
	}

	// Historical mark remains visible in session sheet, student self session, student summary, and cohort matrix.
	sheet, err := fx.attSvc.GetSessionAttendance(ctx, fx.facA, sess.ID)
	if err != nil || len(sheet.Students) != 1 || sheet.Students[0].StatusCode == nil || *sheet.Students[0].StatusCode != "FIELD_TRIP" {
		t.Fatalf("expected historical FIELD_TRIP on session sheet, got %+v err=%v", sheet.Students, err)
	}
	selfSess, err := fx.attSvc.GetMySessionAttendance(ctx, fx.stuA1, sess.ID)
	if err != nil || !selfSess.Taken || selfSess.Status == nil || selfSess.Status.Code != "FIELD_TRIP" {
		t.Fatalf("expected historical FIELD_TRIP on my-attendance, got %+v err=%v", selfSess, err)
	}
	sum, err := fx.attSvc.GetMyAttendanceSummary(ctx, fx.stuA1, attendance.StudentAttendanceFilter{})
	if err != nil || sum.SessionsConducted != 1 {
		t.Fatalf("expected 1 conducted session in summary, got %+v err=%v", sum, err)
	}
	var foundSumHist bool
	for _, sc := range sum.StatusCounts {
		if sc.Code == "FIELD_TRIP" && sc.Count == 1 && sc.Percentage == 100 {
			foundSumHist = true
		}
	}
	if !foundSumHist {
		t.Fatalf("expected historical FIELD_TRIP (count=1, pct=100) in summary, got %+v", sum.StatusCounts)
	}
	cohort, err := fx.attSvc.GetCohortAttendance(ctx, fx.mgmt, fx.ag1.Slug, attendance.CohortAttendanceFilter{})
	if err != nil {
		t.Fatalf("GetCohortAttendance mgmt: %v", err)
	}
	var foundHist bool
	for _, row := range cohort.Items {
		if row.StudentID == fx.stuA1.PersonID {
			for _, sc := range row.StatusCounts {
				if sc.Code == "FIELD_TRIP" && sc.Count == 1 {
					foundHist = true
				}
			}
		}
	}
	if !foundHist {
		t.Fatalf("expected historical FIELD_TRIP in cohort attendance, got %+v", cohort.Items)
	}

	// Mid-session audience promotion (A1 -> Whole A): stuA2 becomes eligible and stuA1 mark is preserved.
	if _, err := fx.sessSvc.UpdateParticipants(ctx, fx.facA, sess.Slug, session.UpdateParticipantsInput{
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	}); err != nil {
		t.Fatalf("UpdateParticipants promote to Whole A: %v", err)
	}
	promotedSheet, err := fx.attSvc.GetSessionAttendance(ctx, fx.facA, sess.ID)
	if err != nil || len(promotedSheet.Students) != 2 {
		t.Fatalf("expected 2 eligible students after Whole A promotion, got %d err=%v", len(promotedSheet.Students), err)
	}
	for _, row := range promotedSheet.Students {
		switch row.StudentID {
		case fx.stuA1.PersonID:
			if row.StatusCode == nil || *row.StatusCode != "FIELD_TRIP" {
				t.Fatalf("expected stuA1 mark FIELD_TRIP preserved after promotion, got %+v", row)
			}
		case fx.stuA2.PersonID:
			if row.StatusCode != nil {
				t.Fatalf("expected stuA2 unmarked after promotion, got %+v", row)
			}
		}
	}

	// Lock session > 24h: MANAGEMENT override rejects NUL byte in override_reason with 400 and succeeds with valid reason.
	if _, err := fx.pool.Exec(ctx, `UPDATE teaching_sessions SET started_at = $2, ended_at = $3 WHERE id = $1`,
		sess.ID, time.Now().UTC().Add(-27*time.Hour), time.Now().UTC().Add(-26*time.Hour)); err != nil {
		t.Fatalf("lock session: %v", err)
	}
	statuses, err := fx.attSvc.ListStatuses(ctx, fx.admin, false)
	if err != nil {
		t.Fatalf("ListStatuses: %v", err)
	}
	var presentID uuid.UUID
	for _, st := range statuses {
		if st.Code == "PRESENT" {
			presentID = st.ID
		}
	}
	badReason := "Valid length\x00with NUL"
	_, err = fx.attSvc.SaveSessionAttendance(ctx, fx.mgmt, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks:          []attendance.MarkInput{{StudentID: fx.stuA2.PersonID, StatusID: presentID}},
		OverrideReason: &badReason,
	})
	assertAppErr(t, err, http.StatusBadRequest, attendance.ErrCodeBadRequest)
	badUTF8Reason := "Valid length " + string([]byte{0xff, 0xfe})
	_, err = fx.attSvc.SaveSessionAttendance(ctx, fx.mgmt, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks:          []attendance.MarkInput{{StudentID: fx.stuA2.PersonID, StatusID: presentID}},
		OverrideReason: &badUTF8Reason,
	})
	assertAppErr(t, err, http.StatusBadRequest, attendance.ErrCodeBadRequest)

	goodReason := "Management approved late attendance correction"
	ovRes, err := fx.attSvc.SaveSessionAttendance(ctx, fx.mgmt, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks:          []attendance.MarkInput{{StudentID: fx.stuA2.PersonID, StatusID: presentID}},
		OverrideReason: &goodReason,
	})
	if err != nil || !ovRes.WasOverride {
		t.Fatalf("expected MANAGEMENT override success, got %+v err=%v", ovRes, err)
	}
}

func TestAttendanceGuestInstructorRBACAndMultiSpecialGroupDeduplication(t *testing.T) {
	t.Parallel()
	fx := setupAttendanceFixture(t)
	ctx := t.Context()

	pSvc, err := person.NewService(fx.pool, time.UTC)
	if err != nil {
		t.Fatalf("person.NewService: %v", err)
	}
	allocEmp := "GST-ALLOC-1"
	unallocEmp := "GST-UNALLOC-1"
	pAlloc, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Guest Alloc", Email: "galloc@att.test", Roles: []auth.Role{auth.RoleGuestInstructor}, EmployeeID: &allocEmp,
	})
	if err != nil {
		t.Fatalf("create alloc guest: %v", err)
	}
	pUnalloc, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Guest Unalloc", Email: "gunalloc@att.test", Roles: []auth.Role{auth.RoleGuestInstructor}, EmployeeID: &unallocEmp,
	})
	if err != nil {
		t.Fatalf("create unalloc guest: %v", err)
	}
	guestAlloc := auth.SessionPrincipal{PersonID: pAlloc.ID, ActiveRole: auth.RoleGuestInstructor, Name: pAlloc.Name, Email: pAlloc.Email}
	guestUnalloc := auth.SessionPrincipal{PersonID: pUnalloc.ID, ActiveRole: auth.RoleGuestInstructor, Name: pUnalloc.Name, Email: pUnalloc.Email}

	if _, err := fx.acSvc.BulkAssignInstructors(ctx, []uuid.UUID{fx.ag1.ID}, []uuid.UUID{guestAlloc.PersonID}); err != nil {
		t.Fatalf("AllocateInstructorToAcademicGroup guest: %v", err)
	}
	sess, err := fx.sessSvc.CreateSession(ctx, guestAlloc, session.CreateSessionInput{
		Title:     "Guest Lecture",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID, SubBatchID: &fx.sbA1.ID}},
	})
	if err != nil {
		t.Fatalf("CreateSession guestAlloc: %v", err)
	}
	statuses, err := fx.attSvc.ListStatuses(ctx, fx.admin, false)
	if err != nil {
		t.Fatalf("ListStatuses: %v", err)
	}
	var presentID uuid.UUID
	for _, st := range statuses {
		if st.Code == "PRESENT" {
			presentID = st.ID
		}
	}

	// Unallocated guest gets 403 on GetSessionAttendance and SaveSessionAttendance.
	_, err = fx.attSvc.GetSessionAttendance(ctx, guestUnalloc, sess.ID)
	assertAppErr(t, err, http.StatusForbidden, attendance.ErrCodeForbidden)
	_, err = fx.attSvc.SaveSessionAttendance(ctx, guestUnalloc, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks: []attendance.MarkInput{{StudentID: fx.stuA1.PersonID, StatusID: presentID}},
	})
	assertAppErr(t, err, http.StatusForbidden, attendance.ErrCodeForbidden)

	// Allocated guest succeeds on SaveSessionAttendance, GetSessionAttendance, and GetCohortAttendance.
	if _, err := fx.attSvc.SaveSessionAttendance(ctx, guestAlloc, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks: []attendance.MarkInput{{StudentID: fx.stuA1.PersonID, StatusID: presentID}},
	}); err != nil {
		t.Fatalf("SaveSessionAttendance guestAlloc: %v", err)
	}
	if _, err := fx.attSvc.GetSessionAttendance(ctx, guestAlloc, sess.ID); err != nil {
		t.Fatalf("GetSessionAttendance guestAlloc: %v", err)
	}
	if _, err := fx.attSvc.GetCohortAttendance(ctx, guestAlloc, fx.ag1.Slug, attendance.CohortAttendanceFilter{}); err != nil {
		t.Fatalf("GetCohortAttendance guestAlloc: %v", err)
	}

	// Multi-special-group deduplication (DISTINCT ON): stuA1 belongs to sg1 and sg2 in the same session -> appears once.
	sg2, err := fx.acSvc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{Name: "Debate Club", EffectiveFrom: time.Now().UTC().AddDate(0, -1, 0)})
	if err != nil {
		t.Fatalf("CreateSpecialGroup sg2: %v", err)
	}
	if _, err := fx.acSvc.AddSpecialGroupInstructors(ctx, sg2.Slug, []uuid.UUID{fx.facA.PersonID}); err != nil {
		t.Fatalf("AllocateInstructorToSpecialGroup sg2: %v", err)
	}
	if _, err := fx.acSvc.AddSpecialGroupMembers(ctx, fx.sg1.Slug, []uuid.UUID{fx.stuA1.PersonID}); err != nil {
		t.Fatalf("AddSpecialGroupMembers sg1: %v", err)
	}
	if _, err := fx.acSvc.AddSpecialGroupMembers(ctx, sg2.Slug, []uuid.UUID{fx.stuA1.PersonID}); err != nil {
		t.Fatalf("AddSpecialGroupMembers sg2: %v", err)
	}
	multiSG, err := fx.sessSvc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:           "Combined Clubs",
		GroupType:       session.GroupTypeSpecial,
		SpecialGroupIDs: []uuid.UUID{fx.sg1.ID, sg2.ID},
	})
	if err != nil {
		t.Fatalf("CreateSession multiSG: %v", err)
	}
	sheet, err := fx.attSvc.GetSessionAttendance(ctx, fx.facA, multiSG.ID)
	if err != nil || len(sheet.Students) != 1 || sheet.Students[0].StudentID != fx.stuA1.PersonID {
		t.Fatalf("expected stuA1 deduplicated to 1 row across sg1+sg2, got %+v err=%v", sheet.Students, err)
	}
}

func TestAttendanceHardeningEdgeCases(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	fx := setupAttendanceFixture(t)

	// 1. Reserved status code UNMARKED rejected (case-insensitive).
	_, err := fx.attSvc.CreateStatus(ctx, fx.admin, attendance.CreateStatusInput{
		Code:  "unmarked",
		Label: "Unmarked",
		Tone:  attendance.ToneNeutral,
	})
	assertAppErr(t, err, http.StatusBadRequest, attendance.ErrCodeBadRequest)

	// 2. No-op remove_student_ids on NOT_TAKEN session keeps state == NOT_TAKEN and taken_at == nil.
	sess, err := fx.sessSvc.CreateSession(ctx, fx.facA, session.CreateSessionInput{
		Title:     "Hardening Attendance Session",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &fx.subCS101.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: fx.ag1.ID}},
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	noopRes, err := fx.attSvc.SaveSessionAttendance(ctx, fx.facA, sess.ID, attendance.SaveSessionAttendanceInput{
		RemoveStudentIDs: []uuid.UUID{fx.stuA1.PersonID},
	})
	if err != nil {
		t.Fatalf("no-op remove SaveSessionAttendance: %v", err)
	}
	if noopRes.RemovedCount != 0 || noopRes.SavedCount != 0 || noopRes.Attendance.State != attendance.StateNotTaken || noopRes.Attendance.TakenAt != nil {
		t.Fatalf("expected NOT_TAKEN & nil TakenAt after no-op remove, got %+v", noopRes)
	}

	// 3. Locked session override_reason > 500 chars rejected with 400 BAD_REQUEST.
	statuses, err := fx.attSvc.ListStatuses(ctx, fx.admin, false)
	if err != nil {
		t.Fatalf("ListStatuses: %v", err)
	}
	var presentID uuid.UUID
	for _, st := range statuses {
		if st.Code == "PRESENT" {
			presentID = st.ID
			break
		}
	}
	if presentID == uuid.Nil {
		t.Fatalf("PRESENT status not found")
	}
	if _, err := fx.pool.Exec(ctx, `UPDATE teaching_sessions SET started_at = $2, ended_at = $3 WHERE id = $1`, sess.ID, time.Now().UTC().Add(-27*time.Hour), time.Now().UTC().Add(-26*time.Hour)); err != nil {
		t.Fatalf("lock session: %v", err)
	}
	tooLong := strings.Repeat("a", 501)
	_, err = fx.attSvc.SaveSessionAttendance(ctx, fx.admin, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks:          []attendance.MarkInput{{StudentID: fx.stuA1.PersonID, StatusID: presentID}},
		OverrideReason: &tooLong,
	})
	assertAppErr(t, err, http.StatusBadRequest, attendance.ErrCodeBadRequest)
}
