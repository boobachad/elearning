package api_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/api"
	"github.com/boobachad/elearning/internal/attendance"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/session"
)

func TestAttendanceEndToEndRBACAndAuditHTTP(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	srv, pool := newAcademicTestServer(t)

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc, err := person.NewService(pool, time.UTC)
	if err != nil {
		t.Fatalf("person.NewService: %v", err)
	}
	acSvc := academic.NewService(pool, time.UTC)
	sessSvc, err := session.NewService(pool, nil, time.UTC)
	if err != nil {
		t.Fatalf("session.NewService: %v", err)
	}

	empFac := "EMP-FAC-ATT"
	fac, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Fac Att", Email: "faculty@example.edu", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &empFac,
	})
	if err != nil {
		t.Fatalf("create faculty: %v", err)
	}
	empGuest := "EMP-GST-ATT"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Guest Att", Email: "guest@example.edu", Roles: []auth.Role{auth.RoleGuestInstructor}, EmployeeID: &empGuest,
	}); err != nil {
		t.Fatalf("create guest: %v", err)
	}
	enr1 := "ENR-ATT-H1"
	stu1, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student Att 1", Email: "student@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enr1,
	})
	if err != nil {
		t.Fatalf("create stu1: %v", err)
	}

	adminC := signInRole(t, srv.URL, "admin-tok")
	facC := signInRole(t, srv.URL, "faculty-tok")
	guestC := signInRole(t, srv.URL, "guest-tok")
	stuC := signInRole(t, srv.URL, "student-tok")

	// 1. Attendance statuses CRUD + RBAC + audit logs.
	listRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/attendance/statuses", nil, &stuC)
	if listRes.status != http.StatusOK {
		t.Fatalf("GET statuses: %d (%s)", listRes.status, listRes.body)
	}
	statuses := decodeJSON[api.AttendanceStatusListResponse](t, listRes.body)
	if len(statuses.Items) != 2 {
		t.Fatalf("expected 2 seeded statuses, got %d", len(statuses.Items))
	}
	presentID := uuid.UUID(statuses.Items[0].Id)
	absentID := uuid.UUID(statuses.Items[1].Id)

	// Faculty & Student get 403 creating a custom status.
	for _, cookies := range []authCookies{facC, stuC} {
		c := cookies
		if r := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/attendance/statuses", map[string]any{
			"code": "LATE", "label": "Late", "tone": "warning",
		}, &c); r.status != http.StatusForbidden {
			t.Fatalf("expected 403 POST attendance status, got %d", r.status)
		}
	}

	createStRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/attendance/statuses", map[string]any{
		"code": "LATE", "label": "Late", "tone": "warning", "display_order": 3,
	}, &adminC)
	if createStRes.status != http.StatusCreated {
		t.Fatalf("POST attendance status: %d (%s)", createStRes.status, createStRes.body)
	}
	lateSt := decodeJSON[api.AttendanceStatus](t, createStRes.body)

	patchStRes := doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/attendance/statuses/"+lateSt.Id.String(), map[string]any{
		"label": "Arrived Late", "tone": "warning", "display_order": 3, "is_active": true,
	}, &adminC)
	if patchStRes.status != http.StatusOK {
		t.Fatalf("PATCH attendance status: %d (%s)", patchStRes.status, patchStRes.body)
	}

	// 2. Academic group + sub-batch + placement + session.
	if _, err := acSvc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "batch", Label: "Batch", IsRequired: true},
	}); err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}
	b2026 := "2026"
	ag, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{"batch": &b2026}, EffectiveFrom: time.Now().UTC().AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup: %v", err)
	}
	sbA1, err := acSvc.CreateSubBatch(ctx, ag.Slug, "A1")
	if err != nil {
		t.Fatalf("CreateSubBatch: %v", err)
	}
	placedAt := time.Now().UTC().AddDate(0, 0, -5).Truncate(time.Second)
	if _, err := acSvc.CreateInitialPlacement(ctx, stu1.ID, ag.ID, placedAt, &sbA1.ID); err != nil {
		t.Fatalf("CreateInitialPlacement: %v", err)
	}
	sub, err := acSvc.CreateSubject(ctx, "CS301", "Databases")
	if err != nil {
		t.Fatalf("CreateSubject: %v", err)
	}
	if _, err := acSvc.MapSubjectToGroups(ctx, sub.ID, []uuid.UUID{ag.ID}); err != nil {
		t.Fatalf("MapSubjectToGroups: %v", err)
	}
	sess, err := sessSvc.CreateSession(ctx, auth.SessionPrincipal{
		PersonID: fac.ID, ActiveRole: auth.RoleFaculty, Name: fac.Name, Email: fac.Email,
	}, session.CreateSessionInput{
		Title:     "SQL Indexing",
		GroupType: session.GroupTypeAcademic,
		SubjectID: &sub.ID,
		Audiences: []session.AcademicAudienceInput{{AcademicGroupID: ag.ID, SubBatchID: &sbA1.ID}},
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// 3. Student RBAC on staff attendance endpoints (403) and student self endpoints (200).
	if r := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/sessions/"+sess.ID.String()+"/attendance", nil, &stuC); r.status != http.StatusForbidden {
		t.Fatalf("expected 403 student GET session attendance, got %d", r.status)
	}
	if r := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/sessions/"+sess.ID.String()+"/attendance", map[string]any{
		"marks": []map[string]any{{"student_id": stu1.ID, "status_id": presentID}},
	}, &stuC); r.status != http.StatusForbidden {
		t.Fatalf("expected 403 student PUT session attendance, got %d", r.status)
	}
	if r := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag.Slug+"/attendance", nil, &stuC); r.status != http.StatusForbidden {
		t.Fatalf("expected 403 student GET cohort attendance, got %d", r.status)
	}

	// Pre-roll-call student my-attendance returns {taken: false}.
	myPreRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/sessions/"+sess.ID.String()+"/my-attendance", nil, &stuC)
	if myPreRes.status != http.StatusOK {
		t.Fatalf("GET my-attendance pre-save: %d (%s)", myPreRes.status, myPreRes.body)
	}
	myPre := decodeJSON[api.StudentSessionAttendanceResponse](t, myPreRes.body)
	if myPre.Taken {
		t.Fatalf("expected taken=false before roll call, got %+v", myPre)
	}

	// 4. Faculty saves roll call via PUT /sessions/{id}/attendance.
	saveRes := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/sessions/"+sess.ID.String()+"/attendance", map[string]any{
		"marks": []map[string]any{{"student_id": stu1.ID, "status_id": presentID, "note": "Active participation"}},
	}, &facC)
	if saveRes.status != http.StatusOK {
		t.Fatalf("PUT session attendance: %d (%s)", saveRes.status, saveRes.body)
	}
	savedSheet := decodeJSON[api.SessionAttendanceResponse](t, saveRes.body)
	if savedSheet.State != api.TAKEN || len(savedSheet.Students) != 1 || savedSheet.Students[0].StatusCode == nil || *savedSheet.Students[0].StatusCode != "PRESENT" {
		t.Fatalf("unexpected saved attendance sheet: %+v", savedSheet)
	}

	// Post-roll-call student my-attendance & /students/me/attendance.
	myPostRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/sessions/"+sess.ID.String()+"/my-attendance", nil, &stuC)
	if myPostRes.status != http.StatusOK {
		t.Fatalf("GET my-attendance post-save: %d (%s)", myPostRes.status, myPostRes.body)
	}
	myPost := decodeJSON[api.StudentSessionAttendanceResponse](t, myPostRes.body)
	if !myPost.Taken || myPost.Status == nil || myPost.Status.Code != "PRESENT" {
		t.Fatalf("unexpected post-save my-attendance: %+v", myPost)
	}

	sumRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/students/me/attendance?subject_id="+sub.ID.String(), nil, &stuC)
	if sumRes.status != http.StatusOK {
		t.Fatalf("GET /students/me/attendance: %d (%s)", sumRes.status, sumRes.body)
	}
	summary := decodeJSON[api.StudentAttendanceSummaryResponse](t, sumRes.body)
	if summary.SessionsConducted != 1 || len(summary.Sessions) != 1 {
		t.Fatalf("unexpected student summary: %+v", summary)
	}
	// Staff cannot call /students/me/attendance (403).
	if r := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/students/me/attendance", nil, &facC); r.status != http.StatusForbidden {
		t.Fatalf("expected 403 staff GET /students/me/attendance, got %d", r.status)
	}

	// 5. Cohort attendance matrix for faculty (allowed); unallocated guest rejected (403).
	unallocGuestRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag.Slug+"/attendance", nil, &guestC)
	if unallocGuestRes.status != http.StatusForbidden {
		t.Fatalf("expected 403 for unallocated guest cohort attendance, got %d (%s)", unallocGuestRes.status, unallocGuestRes.body)
	}
	if badLim := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag.Slug+"/attendance?limit=0", nil, &facC); badLim.status != http.StatusBadRequest {
		t.Fatalf("expected 400 for limit=0, got %d (%s)", badLim.status, badLim.body)
	}
	if badLimMax := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag.Slug+"/attendance?limit=201", nil, &facC); badLimMax.status != http.StatusBadRequest {
		t.Fatalf("expected 400 for limit=201, got %d (%s)", badLimMax.status, badLimMax.body)
	}
	if badOff := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag.Slug+"/attendance?offset=-1", nil, &facC); badOff.status != http.StatusBadRequest {
		t.Fatalf("expected 400 for offset=-1, got %d (%s)", badOff.status, badOff.body)
	}
	if badOffMax := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag.Slug+"/attendance?offset=2147483648", nil, &facC); badOffMax.status != http.StatusBadRequest {
		t.Fatalf("expected 400 for offset>MaxInt32, got %d (%s)", badOffMax.status, badOffMax.body)
	}
	cohortRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag.Slug+"/attendance?sub_batch_id="+sbA1.ID.String()+"&search=Student", nil, &facC)
	if cohortRes.status != http.StatusOK {
		t.Fatalf("GET cohort attendance: %d (%s)", cohortRes.status, cohortRes.body)
	}
	cohort := decodeJSON[api.CohortAttendanceResponse](t, cohortRes.body)
	if cohort.TotalCount != 1 || len(cohort.Items) != 1 || cohort.Items[0].SessionsConducted != 1 || cohort.UnassignedStudentCount != 0 {
		t.Fatalf("unexpected cohort attendance response: %+v", cohort)
	}

	// 6. Lock session past 24h -> faculty 409 SESSION_LOCKED, admin override with reason succeeds & logs attendance.record.override.
	if _, err := pool.Exec(ctx, `UPDATE teaching_sessions SET started_at = $2, ended_at = $3 WHERE id = $1`, sess.ID, time.Now().UTC().Add(-27*time.Hour), time.Now().UTC().Add(-26*time.Hour)); err != nil {
		t.Fatalf("lock session: %v", err)
	}
	lockedFacRes := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/sessions/"+sess.ID.String()+"/attendance", map[string]any{
		"marks": []map[string]any{{"student_id": stu1.ID, "status_id": absentID}},
	}, &facC)
	if lockedFacRes.status != http.StatusConflict {
		t.Fatalf("expected 409 SESSION_LOCKED for faculty, got %d (%s)", lockedFacRes.status, lockedFacRes.body)
	}
	if errBody := decodeJSON[api.ErrorResponse](t, lockedFacRes.body); errBody.Code != attendance.ErrCodeSessionLocked {
		t.Fatalf("expected SESSION_LOCKED code, got %+v", errBody)
	}

	shortOvRes := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/sessions/"+sess.ID.String()+"/attendance", map[string]any{
		"marks":           []map[string]any{{"student_id": stu1.ID, "status_id": absentID}},
		"override_reason": "too short",
	}, &adminC)
	if shortOvRes.status != http.StatusBadRequest {
		t.Fatalf("expected 400 for override_reason < 10 chars, got %d (%s)", shortOvRes.status, shortOvRes.body)
	}
	ovRes := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/sessions/"+sess.ID.String()+"/attendance", map[string]any{
		"marks":           []map[string]any{{"student_id": stu1.ID, "status_id": absentID}},
		"override_reason": "Approved correction after medical certificate",
	}, &adminC)
	if ovRes.status != http.StatusOK {
		t.Fatalf("admin override PUT session attendance: %d (%s)", ovRes.status, ovRes.body)
	}

	// Verify all 4 audit operations were recorded.
	for _, op := range []string{
		"attendance.status.create",
		"attendance.status.update",
		"attendance.record.save",
		"attendance.record.override",
	} {
		var cnt int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE operation = $1 AND outcome = 'SUCCESS'`, op).Scan(&cnt); err != nil || cnt == 0 {
			t.Fatalf("expected audit_logs entry for %s, got cnt=%d err=%v", op, cnt, err)
		}
	}
	var loggedReason string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(metadata->>'override_reason', '') FROM audit_logs WHERE operation = 'attendance.record.override' ORDER BY created_at DESC LIMIT 1`).Scan(&loggedReason); err != nil || loggedReason != "Approved correction after medical certificate" {
		t.Fatalf("expected override_reason in audit metadata, got %q err=%v", loggedReason, err)
	}

	// 7. No-op remove_student_ids on locked session must NOT emit an extra attendance.record.override audit row.
	var beforeOvCnt int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE operation = 'attendance.record.override'`).Scan(&beforeOvCnt); err != nil {
		t.Fatalf("count overrides before noop: %v", err)
	}
	noopRes := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/sessions/"+sess.ID.String()+"/attendance", map[string]any{
		"remove_student_ids": []uuid.UUID{uuid.New()},
		"override_reason":    "No-op removal verification test reason",
	}, &adminC)
	if noopRes.status != http.StatusOK {
		t.Fatalf("expected 200 on no-op remove, got %d (%s)", noopRes.status, noopRes.body)
	}
	var afterOvCnt int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE operation = 'attendance.record.override'`).Scan(&afterOvCnt); err != nil {
		t.Fatalf("count overrides after noop: %v", err)
	}
	if afterOvCnt != beforeOvCnt {
		t.Fatalf("expected no-op remove not to emit audit row: before=%d after=%d", beforeOvCnt, afterOvCnt)
	}

	// 8. Oversized non-import JSON body returns 400 REQUEST_BODY_TOO_LARGE (not CSV_LIMIT_EXCEEDED).
	hugeRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/attendance/statuses", map[string]any{
		"code":  "HUGE_TEST",
		"label": strings.Repeat("x", 1<<20+64),
		"tone":  "neutral",
	}, &adminC)
	if hugeRes.status != http.StatusBadRequest {
		t.Fatalf("expected 400 on oversized JSON body, got %d (%s)", hugeRes.status, hugeRes.body)
	}
	if errBody := decodeJSON[api.ErrorResponse](t, hugeRes.body); errBody.Code != "REQUEST_BODY_TOO_LARGE" {
		t.Fatalf("expected REQUEST_BODY_TOO_LARGE, got %+v", errBody)
	}
}
