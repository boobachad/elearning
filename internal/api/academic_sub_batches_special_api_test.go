package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/api"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/person"
)

func TestSubBatchesPlacementsAndWorkspaceSummaryHTTP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv, pool := newAcademicTestServer(t)

	_, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu")
	if err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc, svcErr7 := person.NewService(pool, time.UTC)
	if svcErr7 != nil {
		panic(svcErr7)
	}
	acSvc := academic.NewService(pool, time.UTC)

	mgmt, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{Name: "Mgmt", Email: "mgmt@example.edu", Roles: []auth.Role{auth.RoleManagement}})
	if err != nil {
		t.Fatalf("create mgmt: %v", err)
	}
	facEmp := "EMP-FAC-SB"
	fac, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{Name: "Fac", Email: "faculty@example.edu", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &facEmp})
	if err != nil {
		t.Fatalf("create fac: %v", err)
	}
	guestEmp := "EMP-GST-SB"
	guest, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{Name: "Guest", Email: "guest@example.edu", Roles: []auth.Role{auth.RoleGuestInstructor}, EmployeeID: &guestEmp})
	if err != nil {
		t.Fatalf("create guest: %v", err)
	}
	enr1 := "ENR-SB-H1"
	stu1, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{Name: "Stu 1", Email: "student@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enr1})
	if err != nil {
		t.Fatalf("create stu1: %v", err)
	}

	_ = mgmt
	_ = guest

	mgmtC := signInRole(t, srv.URL, "mgmt-tok")
	facC := signInRole(t, srv.URL, "faculty-tok")
	guestC := signInRole(t, srv.URL, "guest-tok")
	stu1C := signInRole(t, srv.URL, "student-tok")

	// Reserved tier key "sub_batch" rejected with 400 INVALID_TIER_KEY via HTTP.
	res := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "batch", "label": "Batch", "is_required": true, "tier_role": "INTAKE"},
			{"position": 2, "key": "sub_batch", "label": "Sub Batch", "is_required": false},
		},
	}, &mgmtC)
	if res.status != http.StatusBadRequest {
		t.Fatalf("expected 400 for reserved sub_batch tier key, got %d (%s)", res.status, res.body)
	}
	errBody := decodeJSON[api.ErrorResponse](t, res.body)
	if errBody.Code != academic.ErrCodeInvalidTierKey {
		t.Fatalf("expected INVALID_TIER_KEY, got %+v", errBody)
	}

	if _, err := acSvc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
		{Position: 2, Key: "semester", Label: "Semester", IsRequired: true, TierRole: academic.TierRoleTerm},
	}); err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}
	past := time.Now().UTC().AddDate(0, -1, 0)
	b2025, s1Str, s2Str := "2025", "S1", "S2"
	ag1, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{"batch": &b2025, "semester": &s1Str}, EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create ag1: %v", err)
	}
	ag2, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{"batch": &b2025, "semester": &s2Str}, EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("create ag2: %v", err)
	}

	// Non-MANAGEMENT/ADMIN roles get 403 on sub-batch mutations.
	for _, cookies := range []authCookies{facC, guestC, stu1C} {
		c := cookies
		if r := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/"+ag1.Slug+"/sub-batches", map[string]any{"name": "A1"}, &c); r.status != http.StatusForbidden {
			t.Fatalf("expected 403 POST sub-batches, got %d", r.status)
		}
		if r := doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/academic-groups/"+ag1.Slug+"/sub-batches/"+uuid.New().String(), map[string]any{"name": "A1"}, &c); r.status != http.StatusForbidden {
			t.Fatalf("expected 403 PATCH sub-batches, got %d", r.status)
		}
		if r := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/"+ag1.Slug+"/sub-batches/memberships", map[string]any{"assignments": []map[string]any{{"student_id": stu1.ID}}}, &c); r.status != http.StatusForbidden {
			t.Fatalf("expected 403 POST memberships, got %d", r.status)
		}
	}

	// MGMT creates A1 & A2, renames A2 -> A2 Lab.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/"+ag1.Slug+"/sub-batches", map[string]any{"name": "A1"}, &mgmtC)
	if res.status != http.StatusCreated {
		t.Fatalf("create A1: %d (%s)", res.status, res.body)
	}
	sbA1 := decodeJSON[api.AcademicSubBatch](t, res.body)

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/"+ag1.Slug+"/sub-batches", map[string]any{"name": "A2"}, &mgmtC)
	if res.status != http.StatusCreated {
		t.Fatalf("create A2: %d (%s)", res.status, res.body)
	}
	sbA2 := decodeJSON[api.AcademicSubBatch](t, res.body)

	res = doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/academic-groups/"+ag1.Slug+"/sub-batches/"+sbA2.Id.String(), map[string]any{"name": "A2 Lab"}, &mgmtC)
	if res.status != http.StatusOK {
		t.Fatalf("patch A2: %d (%s)", res.status, res.body)
	}

	// Place stu1 into ag1/A1 via POST /roster with sub_batch_id.
	t1 := time.Now().UTC().AddDate(0, 0, -10).Truncate(time.Second)
	t2 := time.Now().UTC().AddDate(0, 0, -2).Truncate(time.Second)
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/"+ag1.Slug+"/roster", map[string]any{
		"student_id": stu1.ID, "started_at": t1.Format(time.RFC3339), "sub_batch_id": sbA1.Id,
	}, &mgmtC)
	if res.status != http.StatusCreated {
		t.Fatalf("add roster member with sub_batch_id: %d (%s)", res.status, res.body)
	}
	placed := decodeJSON[api.StudentPlacement](t, res.body)
	if placed.SubBatch == nil || placed.SubBatch.Id != sbA1.Id || placed.SubBatch.Name != "A1" {
		t.Fatalf("expected SubBatch A1 on placement response, got %+v", placed.SubBatch)
	}

	// GET /sub-batches visibility: fac & stu1 -> 200 on ag1; unallocated guest on ag1 & non-member stu1 on ag2 -> 403.
	if r := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag1.Slug+"/sub-batches", nil, &facC); r.status != http.StatusOK {
		t.Fatalf("expected 200 GET sub-batches for faculty, got %d", r.status)
	}
	if r := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag1.Slug+"/sub-batches", nil, &stu1C); r.status != http.StatusOK {
		t.Fatalf("expected 200 GET sub-batches for member stu1, got %d", r.status)
	}
	if r := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag1.Slug+"/sub-batches", nil, &guestC); r.status != http.StatusForbidden {
		t.Fatalf("expected 403 GET sub-batches for unallocated guest, got %d", r.status)
	}
	if r := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag2.Slug+"/sub-batches", nil, &stu1C); r.status != http.StatusForbidden {
		t.Fatalf("expected 403 GET sub-batches for non-member stu1 on ag2, got %d", r.status)
	}

	// Switch stu1 A1 -> A2 Lab at t2 via POST /sub-batches/memberships.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/"+ag1.Slug+"/sub-batches/memberships", map[string]any{
		"assignments":  []map[string]any{{"student_id": stu1.ID, "sub_batch_id": sbA2.Id}},
		"effective_at": t2.Format(time.RFC3339),
	}, &mgmtC)
	if res.status != http.StatusOK {
		t.Fatalf("assign sub-batch memberships: %d (%s)", res.status, res.body)
	}
	assignOut := decodeJSON[api.AssignSubBatchMembershipsResponse](t, res.body)
	if assignOut.UpdatedCount != 1 || assignOut.SkippedCount != 0 {
		t.Fatalf("unexpected assign response: %+v", assignOut)
	}

	// Verify audit logs for create, update, assign.
	for _, op := range []string{"academic_sub_batch.create", "academic_sub_batch.update", "academic_sub_batch.assign"} {
		var cnt int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE operation = $1 AND outcome = 'SUCCESS'`, op).Scan(&cnt); err != nil || cnt == 0 {
			t.Fatalf("expected audit_logs entry for %s, got cnt=%d err=%v", op, cnt, err)
		}
	}

	// GET /roster shows SubBatch A2 Lab on stu1, and GET /roster.csv includes sub_batch column.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag1.Slug+"/roster", nil, &mgmtC)
	if res.status != http.StatusOK {
		t.Fatalf("get roster: %d (%s)", res.status, res.body)
	}
	rosterResp := decodeJSON[api.AcademicGroupRosterResponse](t, res.body)
	if len(rosterResp.Members) != 1 || rosterResp.Members[0].SubBatch == nil || rosterResp.Members[0].SubBatch.Name != "A2 Lab" {
		t.Fatalf("expected roster member SubBatch A2 Lab, got %+v", rosterResp.Members)
	}
	csvRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag1.Slug+"/roster.csv", nil, &mgmtC)
	if csvRes.status != http.StatusOK || !strings.Contains(string(csvRes.body), ",sub_batch,") || !strings.Contains(string(csvRes.body), ",A2 Lab,") {
		t.Fatalf("expected sub_batch header and A2 Lab row in roster.csv, got %d (%s)", csvRes.status, string(csvRes.body))
	}

	// Workspace summary session_count enforces strict sub-batch tenure for stu1!
	subj, err := acSvc.CreateSubject(ctx, "CS401", "Networks")
	if err != nil {
		t.Fatalf("CreateSubject: %v", err)
	}
	if _, err := acSvc.MapSubjectToGroups(ctx, subj.ID, []uuid.UUID{ag1.ID}); err != nil {
		t.Fatalf("MapSubjectToGroups: %v", err)
	}
	tBetween := t1.Add(48 * time.Hour)
	var sA1, sA2Early uuid.UUID
	if err := pool.QueryRow(ctx, `INSERT INTO teaching_sessions (anchor_id, title, group_type, subject_id, instructor_id, started_at, created_at) VALUES ('ws_a1_01', 'A1 Past', 'ACADEMIC', $1, $2, $3, $3) RETURNING id`, subj.ID, fac.ID, tBetween).Scan(&sA1); err != nil {
		t.Fatalf("insert sA1: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO teaching_sessions (anchor_id, title, group_type, subject_id, instructor_id, started_at, created_at) VALUES ('ws_a2_02', 'A2 Pre-Switch', 'ACADEMIC', $1, $2, $3, $3) RETURNING id`, subj.ID, fac.ID, tBetween).Scan(&sA2Early); err != nil {
		t.Fatalf("insert sA2Early: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO session_groups (session_id, group_type, academic_group_id, sub_batch_id) VALUES ($1, 'ACADEMIC', $3, $4), ($2, 'ACADEMIC', $3, $5)`, sA1, sA2Early, ag1.ID, uuid.UUID(sbA1.Id), uuid.UUID(sbA2.Id)); err != nil {
		t.Fatalf("insert session_groups: %v", err)
	}
	wsRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/workspace-summary", nil, &stu1C)
	if wsRes.status != http.StatusOK {
		t.Fatalf("workspace-summary: %d (%s)", wsRes.status, wsRes.body)
	}
	ws := decodeJSON[api.WorkspaceSummaryResponse](t, wsRes.body)
	if ws.SessionCount != 1 {
		t.Fatalf("expected workspace-summary session_count=1 (excluding pre-switch A2), got %d", ws.SessionCount)
	}
	sessListRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/sessions", nil, &stu1C)
	if sessListRes.status != http.StatusOK {
		t.Fatalf("GET /sessions: %d (%s)", sessListRes.status, sessListRes.body)
	}
	sessList := decodeJSON[api.TeachingSessionListResponse](t, sessListRes.body)
	if ws.SessionCount != sessList.TotalCount {
		t.Fatalf("workspace-summary session_count=%d != /sessions total_count=%d", ws.SessionCount, sessList.TotalCount)
	}
}

func TestSpecialGroupRosterOverhaulHTTP(t *testing.T) {
	t.Parallel()
	srv, pool := newAcademicTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc, svcErr8 := person.NewService(pool, time.UTC)
	if svcErr8 != nil {
		panic(svcErr8)
	}
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Mgmt SG", Email: "mgmt@example.edu", Roles: []auth.Role{auth.RoleManagement},
	}); err != nil {
		t.Fatalf("create mgmt: %v", err)
	}
	empFac := "FAC-SGO-1"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Fac SG", Email: "faculty@example.edu", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &empFac,
	}); err != nil {
		t.Fatalf("create faculty: %v", err)
	}
	enrStu1 := "ENR-SGO-1"
	stu1, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Stu One", Email: "student@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrStu1,
	})
	if err != nil {
		t.Fatalf("create stu1: %v", err)
	}
	enrStu2 := "ENR-SGO-2"
	stu2, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Stu Two", Email: "stu2@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrStu2,
	})
	if err != nil {
		t.Fatalf("create stu2: %v", err)
	}
	enrDeact := "ENR-SGO-DEACT"
	deactStu, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Stu Deact", Email: "deact@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrDeact,
	})
	if err != nil {
		t.Fatalf("create deactStu: %v", err)
	}
	if _, err := pSvc.DeactivatePerson(ctx, uuid.New(), auth.RoleAdmin, deactStu.ID); err != nil {
		t.Fatalf("deactivate deactStu: %v", err)
	}

	mgmtCookies := signInRole(t, srv.URL, "mgmt-tok")
	facCookies := signInRole(t, srv.URL, "faculty-tok")
	stuCookies := signInRole(t, srv.URL, "student-tok")

	acSvc := academic.NewService(pool, time.UTC)
	today := time.Now().UTC()
	sg1, err := acSvc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name: "HTTP Robotics", EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create sg1: %v", err)
	}
	sg2, err := acSvc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name: "HTTP Debate", EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create sg2: %v", err)
	}

	// Non-ADMIN/MANAGEMENT receives 403 FORBIDDEN on both endpoints.
	for _, cookies := range []authCookies{facCookies, stuCookies} {
		for _, path := range []string{
			"/api/v1/special-groups/roster-overhaul/preview",
			"/api/v1/special-groups/roster-overhaul/apply",
		} {
			res := doJSONRequest(t, http.MethodPost, srv.URL+path, map[string]any{
				"expected_revision": "dummy",
				"adds":              []map[string]any{{"special_group_id": sg1.ID.String(), "person_id": stu1.ID.String()}},
			}, &cookies)
			if res.status != http.StatusForbidden {
				t.Fatalf("expected 403 for %s, got %d (%s)", path, res.status, res.body)
			}
		}
	}

	// Apply with row_errors returns 400 BAD_REQUEST with details.row_errors.
	badPrevRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/special-groups/roster-overhaul/preview", map[string]any{
		"target_rosters": []map[string]any{
			{"special_group_id": sg1.ID.String(), "identifiers": []string{enrDeact}},
		},
	}, &mgmtCookies)
	if badPrevRes.status != http.StatusOK {
		t.Fatalf("preview with row error: %d (%s)", badPrevRes.status, badPrevRes.body)
	}
	badPrev := decodeJSON[api.PreviewSpecialGroupRosterOverhaulResponse](t, badPrevRes.body)
	if len(badPrev.RowErrors) != 1 || badPrev.RowErrors[0].ErrorCode != academic.ErrCodePersonDeactivated {
		t.Fatalf("expected PERSON_DEACTIVATED row error, got %+v", badPrev.RowErrors)
	}
	badApplyRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/special-groups/roster-overhaul/apply", map[string]any{
		"expected_revision": badPrev.Revision,
		"target_rosters": []map[string]any{
			{"special_group_id": sg1.ID.String(), "identifiers": []string{enrDeact}},
		},
	}, &mgmtCookies)
	if badApplyRes.status != http.StatusBadRequest {
		t.Fatalf("expected 400 on apply with row_errors, got %d (%s)", badApplyRes.status, badApplyRes.body)
	}
	badApplyErr := decodeJSON[api.ErrorResponse](t, badApplyRes.body)
	if badApplyErr.Details == nil || (*badApplyErr.Details)["row_errors"] == nil {
		t.Fatalf("expected ErrorResponse.details.row_errors, got %+v", badApplyErr)
	}

	// Preview -> concurrent single-group add -> Apply gets 409 REVISION_CONFLICT.
	prevRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/special-groups/roster-overhaul/preview", map[string]any{
		"target_rosters": []map[string]any{
			{"special_group_id": sg1.ID.String(), "identifiers": []string{stu1.Email}},
			{"special_group_id": sg2.ID.String(), "identifiers": []string{enrStu2}},
		},
	}, &mgmtCookies)
	if prevRes.status != http.StatusOK {
		t.Fatalf("preview: %d (%s)", prevRes.status, prevRes.body)
	}
	prev := decodeJSON[api.PreviewSpecialGroupRosterOverhaulResponse](t, prevRes.body)

	// Concurrent single-group mutation via POST /special-groups/{slug}/members.
	concRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/special-groups/"+sg1.Slug+"/members", map[string]any{
		"person_ids": []string{stu2.ID.String()},
	}, &mgmtCookies)
	if concRes.status != http.StatusOK {
		t.Fatalf("concurrent add member: %d (%s)", concRes.status, concRes.body)
	}

	conflictRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/special-groups/roster-overhaul/apply", map[string]any{
		"expected_revision": prev.Revision,
		"target_rosters": []map[string]any{
			{"special_group_id": sg1.ID.String(), "identifiers": []string{stu1.Email}},
			{"special_group_id": sg2.ID.String(), "identifiers": []string{enrStu2}},
		},
	}, &mgmtCookies)
	if conflictRes.status != http.StatusConflict {
		t.Fatalf("expected 409 REVISION_CONFLICT, got %d (%s)", conflictRes.status, conflictRes.body)
	}
	if errResp := decodeJSON[api.ErrorResponse](t, conflictRes.body); errResp.Code != academic.ErrCodeRevisionConflict {
		t.Fatalf("expected REVISION_CONFLICT code, got %s", errResp.Code)
	}

	// Re-preview and apply (moves stu2 from sg1 -> sg2 and adds stu1 to sg1).
	prevRes2 := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/special-groups/roster-overhaul/preview", map[string]any{
		"target_rosters": []map[string]any{
			{"special_group_id": sg1.ID.String(), "identifiers": []string{stu1.Email}},
			{"special_group_id": sg2.ID.String(), "identifiers": []string{enrStu2}},
		},
	}, &mgmtCookies)
	if prevRes2.status != http.StatusOK {
		t.Fatalf("re-preview: %d (%s)", prevRes2.status, prevRes2.body)
	}
	prev2 := decodeJSON[api.PreviewSpecialGroupRosterOverhaulResponse](t, prevRes2.body)

	applyRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/special-groups/roster-overhaul/apply", map[string]any{
		"expected_revision": prev2.Revision,
		"target_rosters": []map[string]any{
			{"special_group_id": sg1.ID.String(), "identifiers": []string{stu1.Email}},
			{"special_group_id": sg2.ID.String(), "identifiers": []string{enrStu2}},
		},
	}, &mgmtCookies)
	if applyRes.status != http.StatusOK {
		t.Fatalf("apply: %d (%s)", applyRes.status, applyRes.body)
	}
	applied := decodeJSON[api.ApplySpecialGroupRosterOverhaulResponse](t, applyRes.body)
	if applied.AppliedMoves != 1 || applied.AppliedAdds != 1 || applied.AppliedRemoves != 0 {
		t.Fatalf("unexpected apply response: %+v", applied)
	}

	var auditCnt int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE operation = 'special_group.roster_overhaul' AND target_type = 'special_group' AND target_id = 'bulk' AND outcome = 'SUCCESS'`).Scan(&auditCnt); err != nil || auditCnt != 1 {
		t.Fatalf("expected 1 special_group.roster_overhaul audit log, got cnt=%d err=%v", auditCnt, err)
	}
}

func TestStudentSpecialGroupMembersRedactedAndUnassignedCountHTTP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv, pool := newAcademicTestServer(t)

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc, err := person.NewService(pool, time.UTC)
	if err != nil {
		t.Fatalf("person.NewService: %v", err)
	}
	acSvc := academic.NewService(pool, time.UTC)

	empFac := "EMP-FAC-RBAC"
	fac, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Fac Viewer", Email: "faculty@example.edu", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &empFac,
	})
	if err != nil {
		t.Fatalf("create faculty: %v", err)
	}
	enr1 := "ENR-RBAC-1"
	stu1, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student One", Email: "student@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enr1,
	})
	if err != nil {
		t.Fatalf("create stu1: %v", err)
	}
	enr2 := "ENR-RBAC-2"
	stu2, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Peer Student", Email: "peer@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enr2,
	})
	if err != nil {
		t.Fatalf("create stu2: %v", err)
	}

	adminC := signInRole(t, srv.URL, "admin-tok")
	facC := signInRole(t, srv.URL, "faculty-tok")
	stu1C := signInRole(t, srv.URL, "student-tok")

	past := time.Now().UTC().AddDate(0, -1, 0)
	sg, err := acSvc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name: "Honors Club", EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("CreateSpecialGroup: %v", err)
	}
	if _, err := acSvc.AddSpecialGroupInstructors(ctx, sg.Slug, []uuid.UUID{fac.ID}); err != nil {
		t.Fatalf("AddSpecialGroupInstructors: %v", err)
	}
	if _, err := acSvc.AddSpecialGroupMembers(ctx, sg.Slug, []uuid.UUID{stu1.ID, stu2.ID}); err != nil {
		t.Fatalf("AddSpecialGroupMembers: %v", err)
	}

	// STUDENT member gets 200 on GET /special-groups/{slug} with members redacted to empty slice [].
	stuSGRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/special-groups/"+sg.Slug, nil, &stu1C)
	if stuSGRes.status != http.StatusOK {
		t.Fatalf("student GET special-group: %d (%s)", stuSGRes.status, stuSGRes.body)
	}
	stuSG := decodeJSON[api.SpecialGroupDetail](t, stuSGRes.body)
	if len(stuSG.Members) != 0 {
		t.Fatalf("expected student special-group members to be empty [], got %+v", stuSG.Members)
	}
	if strings.Contains(string(stuSGRes.body), "peer@example.edu") || strings.Contains(string(stuSGRes.body), "Peer Student") {
		t.Fatalf("student special-group response leaked peer PII: %s", stuSGRes.body)
	}

	// ADMIN and FACULTY still receive full members list.
	for _, tc := range []struct {
		name    string
		cookies authCookies
	}{
		{"admin", adminC},
		{"faculty", facC},
	} {
		c := tc.cookies
		r := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/special-groups/"+sg.Slug, nil, &c)
		if r.status != http.StatusOK {
			t.Fatalf("%s GET special-group: %d (%s)", tc.name, r.status, r.body)
		}
		detail := decodeJSON[api.SpecialGroupDetail](t, r.body)
		if len(detail.Members) != 2 {
			t.Fatalf("%s expected 2 special-group members, got %d", tc.name, len(detail.Members))
		}
	}

	// HTTP verification of unassigned_student_count (0 -> 2 -> 0).
	if _, err := acSvc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "batch", Label: "Batch", IsRequired: true, TierRole: academic.TierRoleIntake},
	}); err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}
	b2026 := "2026"
	ag, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{"batch": &b2026}, EffectiveFrom: past,
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup: %v", err)
	}
	t1 := time.Now().UTC().AddDate(0, 0, -5).Truncate(time.Second)
	if _, err := acSvc.CreateInitialPlacement(ctx, stu1.ID, ag.ID, t1, nil); err != nil {
		t.Fatalf("place stu1: %v", err)
	}
	if _, err := acSvc.CreateInitialPlacement(ctx, stu2.ID, ag.ID, t1, nil); err != nil {
		t.Fatalf("place stu2: %v", err)
	}

	checkHTTPUnassigned := func(stage string, want int) {
		t.Helper()
		r1 := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag.Slug, nil, &adminC)
		if r1.status != http.StatusOK {
			t.Fatalf("%s GET group: %d (%s)", stage, r1.status, r1.body)
		}
		gd := decodeJSON[api.AcademicGroupDetail](t, r1.body)
		if gd.UnassignedStudentCount != want {
			t.Fatalf("%s GET group unassigned_student_count=%d, want %d", stage, gd.UnassignedStudentCount, want)
		}
		r2 := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+ag.Slug+"/sub-batches", nil, &adminC)
		if r2.status != http.StatusOK {
			t.Fatalf("%s GET sub-batches: %d (%s)", stage, r2.status, r2.body)
		}
		sbl := decodeJSON[api.AcademicSubBatchListResponse](t, r2.body)
		if sbl.UnassignedStudentCount != want {
			t.Fatalf("%s GET sub-batches unassigned_student_count=%d, want %d", stage, sbl.UnassignedStudentCount, want)
		}
	}

	checkHTTPUnassigned("before_sub_batch", 0)
	sbA1, err := acSvc.CreateSubBatch(ctx, ag.Slug, "A1")
	if err != nil {
		t.Fatalf("CreateSubBatch: %v", err)
	}
	checkHTTPUnassigned("after_sub_batch_created", 2)

	t2 := time.Now().UTC().AddDate(0, 0, -2).Truncate(time.Second)
	if _, err := acSvc.AssignSubBatchMemberships(ctx, ag.Slug, []academic.SubBatchAssignmentItem{
		{StudentID: stu1.ID, SubBatchID: &sbA1.ID},
		{StudentID: stu2.ID, SubBatchID: &sbA1.ID},
	}, &t2); err != nil {
		t.Fatalf("AssignSubBatchMemberships: %v", err)
	}
	checkHTTPUnassigned("after_all_assigned", 0)
}
