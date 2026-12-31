package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/api"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/person"
)

func TestAcademicHierarchyGroupsPlacementsAndVisibilityHTTP(t *testing.T) {
	t.Parallel()
	srv, pool := newAcademicTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc, svcErr1 := person.NewService(pool, time.UTC)
	if svcErr1 != nil {
		panic(svcErr1)
	}

	mgmt, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Mgmt User", Email: "mgmt@example.edu", Roles: []auth.Role{auth.RoleManagement},
	})
	if err != nil {
		t.Fatalf("create mgmt: %v", err)
	}
	empFac := "FAC-01"
	faculty, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Faculty User", Email: "faculty@example.edu", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &empFac,
	})
	if err != nil {
		t.Fatalf("create faculty: %v", err)
	}
	empGuest := "GST-01"
	guest, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Guest User", Email: "guest@example.edu", Roles: []auth.Role{auth.RoleGuestInstructor}, EmployeeID: &empGuest,
	})
	if err != nil {
		t.Fatalf("create guest: %v", err)
	}
	enrStu := "ENR-01"
	student, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student User", Email: "student@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrStu,
	})
	if err != nil {
		t.Fatalf("create student: %v", err)
	}
	_ = mgmt

	mgmtCookies := signInRole(t, srv.URL, "mgmt-tok")
	facCookies := signInRole(t, srv.URL, "faculty-tok")
	guestCookies := signInRole(t, srv.URL, "guest-tok")
	stuCookies := signInRole(t, srv.URL, "student-tok")

	// Student cannot configure hierarchy -> 403.
	res := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "batch", "label": "Batch", "is_required": true},
		},
	}, &stuCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 for student PutAcademicHierarchy, got %d (%s)", res.status, res.body)
	}

	// MANAGEMENT configures 5-tier hierarchy with optional specialization.
	res = doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "college", "label": "College", "is_required": true},
			{"position": 2, "key": "degree", "label": "Degree", "is_required": true},
			{"position": 3, "key": "specialization", "label": "Specialization", "is_required": false},
			{"position": 4, "key": "batch", "label": "Batch", "is_required": true},
			{"position": 5, "key": "semester", "label": "Semester", "is_required": true},
		},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 PutAcademicHierarchy, got %d (%s)", res.status, res.body)
	}

	// Create two OPEN academic groups (one without specialization, one with specialization).
	today := time.Now().UTC().Format("2006-01-02")
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups", map[string]any{
		"tiers": map[string]any{
			"college":  "LIT",
			"degree":   "B.Tech",
			"batch":    "2023-2027",
			"semester": "S3",
		},
		"effective_from": today,
	}, &mgmtCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("expected 201 create g1, got %d (%s)", res.status, res.body)
	}
	g1 := decodeJSON[api.AcademicGroup](t, res.body)

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups", map[string]any{
		"tiers": map[string]any{
			"college":        "LIT",
			"degree":         "B.Tech",
			"specialization": "Data Science",
			"batch":          "2023-2027",
			"semester":       "S4",
		},
		"effective_from": today,
	}, &mgmtCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("expected 201 create g2, got %d (%s)", res.status, res.body)
	}
	g2 := decodeJSON[api.AcademicGroup](t, res.body)

	// Removing used tier key must return 409 HIERARCHY_TIER_IN_USE.
	res = doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "college", "label": "College", "is_required": true},
			{"position": 2, "key": "batch", "label": "Batch", "is_required": true, "tier_role": "INTAKE"},
		},
	}, &mgmtCookies)
	if res.status != http.StatusConflict {
		t.Fatalf("expected 409 HIERARCHY_TIER_IN_USE, got %d (%s)", res.status, res.body)
	}
	errBody := decodeJSON[api.ErrorResponse](t, res.body)
	if errBody.Code != academic.ErrCodeHierarchyTierInUse {
		t.Fatalf("expected HIERARCHY_TIER_IN_USE code, got %+v", errBody)
	}

	// Tightening optional specialization with existing nulls must return 409 HIERARCHY_TIER_HAS_NULLS.
	res = doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "college", "label": "College", "is_required": true},
			{"position": 2, "key": "degree", "label": "Degree", "is_required": true},
			{"position": 3, "key": "specialization", "label": "Specialization", "is_required": true},
			{"position": 4, "key": "batch", "label": "Batch", "is_required": true, "tier_role": "INTAKE"},
			{"position": 5, "key": "semester", "label": "Semester", "is_required": true, "tier_role": "TERM"},
		},
	}, &mgmtCookies)
	if res.status != http.StatusConflict {
		t.Fatalf("expected 409 HIERARCHY_TIER_HAS_NULLS, got %d (%s)", res.status, res.body)
	}
	errBody = decodeJSON[api.ErrorResponse](t, res.body)
	if errBody.Code != academic.ErrCodeHierarchyTierHasNulls {
		t.Fatalf("expected HIERARCHY_TIER_HAS_NULLS code, got %+v", errBody)
	}

	// Missing INTAKE tier -> 400 INTAKE_TIER_REQUIRED.
	res = doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "college", "label": "College", "is_required": true, "tier_role": "STRUCTURAL"},
		},
	}, &mgmtCookies)
	if res.status != http.StatusBadRequest || decodeJSON[api.ErrorResponse](t, res.body).Code != academic.ErrCodeIntakeTierRequired {
		t.Fatalf("expected 400 INTAKE_TIER_REQUIRED, got %d (%s)", res.status, res.body)
	}

	// Multiple TERM tiers -> 400 MULTIPLE_TERM_TIERS.
	res = doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "batch", "label": "Batch", "is_required": true, "tier_role": "INTAKE"},
			{"position": 2, "key": "semester", "label": "Semester", "is_required": true, "tier_role": "TERM"},
			{"position": 3, "key": "term2", "label": "Term 2", "is_required": false, "tier_role": "TERM"},
		},
	}, &mgmtCookies)
	if res.status != http.StatusBadRequest || decodeJSON[api.ErrorResponse](t, res.body).Code != academic.ErrCodeMultipleTermTiers {
		t.Fatalf("expected 400 MULTIPLE_TERM_TIERS, got %d (%s)", res.status, res.body)
	}

	// Sparse + tiers[specialization]=__none__ HTTP query matches only g1.
	qURL := srv.URL + "/api/v1/academic-groups?tiers[college]=lit&tiers[specialization]=" + url.QueryEscape("__none__")
	res = doJSONRequest(t, http.MethodGet, qURL, nil, &facCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 listAcademicGroups, got %d (%s)", res.status, res.body)
	}
	listResp := decodeJSON[api.AcademicGroupListResponse](t, res.body)
	if len(listResp.Items) != 1 || uuid.UUID(listResp.Items[0].Id) != uuid.UUID(g1.Id) {
		t.Fatalf("expected only g1 from __none__ query, got %+v", listResp.Items)
	}

	// Tier-options endpoint reports specialization has_none=true and Data Science.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/tier-options?tier=college:lit", nil, &facCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 tier-options, got %d (%s)", res.status, res.body)
	}
	optsResp := decodeJSON[api.TierOptionsResponse](t, res.body)
	if len(optsResp.Levels) != 5 || !optsResp.Levels[2].HasNone || len(optsResp.Levels[2].Values) != 1 {
		t.Fatalf("unexpected tier options response: %+v", optsResp.Levels)
	}

	// Unallocated GUEST_INSTRUCTOR gets 403 on group detail & roster.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+g1.Slug, nil, &guestCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 for unallocated guest instructor, got %d (%s)", res.status, res.body)
	}

	// Bulk assign guest instructor to g1 -> 200 OK on g1 detail, still 403 on g2.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/bulk-assign-instructors", map[string]any{
		"academic_group_ids": []string{uuid.UUID(g1.Id).String()},
		"instructor_ids":     []string{guest.ID.String()},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 bulk-assign-instructors, got %d (%s)", res.status, res.body)
	}

	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+g1.Slug, nil, &guestCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 for allocated guest instructor, got %d (%s)", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+g2.Slug, nil, &guestCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 for unallocated g2, got %d (%s)", res.status, res.body)
	}

	// Place student in g1, then transition (Progression) to g2, then check /persons/{student.ID}.
	t1 := time.Date(2026, 2, 1, 8, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 7, 1, 8, 0, 0, 0, time.UTC)
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/"+g1.Slug+"/roster", map[string]any{
		"student_id": student.ID.String(),
		"started_at": t1.Format(time.RFC3339),
	}, &mgmtCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("expected 201 roster placement, got %d (%s)", res.status, res.body)
	}

	// Equal-timestamp transition rejected with 400.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/placements/transition", map[string]any{
		"student_id":               student.ID.String(),
		"target_academic_group_id": uuid.UUID(g2.Id).String(),
		"effective_at":             t1.Format(time.RFC3339),
	}, &mgmtCookies)
	if res.status != http.StatusBadRequest {
		t.Fatalf("expected 400 for equal-timestamp transition, got %d (%s)", res.status, res.body)
	}

	// Valid transition to g2.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/placements/transition", map[string]any{
		"student_id":               student.ID.String(),
		"target_academic_group_id": uuid.UUID(g2.Id).String(),
		"effective_at":             t2.Format(time.RFC3339),
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 progression transition, got %d (%s)", res.status, res.body)
	}

	// Student sees g1 (historical) detail (200), but is blocked (403 FORBIDDEN) from peer cohort roster.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+g1.Slug, nil, &stuCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 historical group detail for student, got %d (%s)", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+g1.Slug+"/roster", nil, &stuCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 group roster for student, got %d (%s)", res.status, res.body)
	}

	// Subject creation, SUBJECT_NAME_MISMATCH, map-groups, and bulk-close.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/subjects", map[string]any{
		"subject_code": "CS201",
		"name":         "Algorithms",
	}, &mgmtCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("expected 201 create subject, got %d (%s)", res.status, res.body)
	}
	subj := decodeJSON[api.Subject](t, res.body)

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/subjects", map[string]any{
		"subject_code": "cs201",
		"name":         "Different Name",
	}, &mgmtCookies)
	if res.status != http.StatusConflict {
		t.Fatalf("expected 409 SUBJECT_NAME_MISMATCH, got %d (%s)", res.status, res.body)
	}
	if decodeJSON[api.ErrorResponse](t, res.body).Code != academic.ErrCodeSubjectNameMismatch {
		t.Fatalf("expected SUBJECT_NAME_MISMATCH code, got %s", res.body)
	}

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/bulk-map-subjects", map[string]any{
		"subject_ids":        []string{uuid.UUID(subj.Id).String()},
		"academic_group_ids": []string{uuid.UUID(g1.Id).String(), uuid.UUID(g2.Id).String()},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 bulk-map-subjects, got %d (%s)", res.status, res.body)
	}

	// Special Group: FACULTY gets 403 until explicitly allocated; STUDENT gets 403 once removed.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/special-groups", map[string]any{
		"name":           "Robotics Guild",
		"effective_from": today,
	}, &mgmtCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("expected 201 special group, got %d (%s)", res.status, res.body)
	}
	sg := decodeJSON[api.SpecialGroup](t, res.body)

	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/special-groups/"+sg.Slug, nil, &facCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 for unallocated FACULTY on special group, got %d (%s)", res.status, res.body)
	}

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/special-groups/"+sg.Slug+"/instructors", map[string]any{
		"instructor_ids": []string{faculty.ID.String()},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 allocate faculty to special group, got %d (%s)", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/special-groups/"+sg.Slug, nil, &facCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 for allocated FACULTY on special group, got %d (%s)", res.status, res.body)
	}

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/special-groups/"+sg.Slug+"/members", map[string]any{
		"person_ids": []string{student.ID.String()},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 add student to special group, got %d (%s)", res.status, res.body)
	}

	// Active special-group STUDENT receives 200 on GET /api/v1/special-groups/{slug} with members: [] (privacy lockdown).
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/special-groups/"+sg.Slug, nil, &stuCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 for active STUDENT on special group, got %d (%s)", res.status, res.body)
	}
	sgStuDetail := decodeJSON[api.SpecialGroupDetail](t, res.body)
	if len(sgStuDetail.Members) != 0 {
		t.Fatalf("expected empty members list for STUDENT on special group, got %d", len(sgStuDetail.Members))
	}

	// Check student dashboard counts via GET /api/v1/persons/{id} (2 AcademicGroups, 1 SpecialGroup).
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/persons/"+student.ID.String(), nil, &facCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 GetPersonDashboard, got %d (%s)", res.status, res.body)
	}
	dash := decodeJSON[api.PersonDashboard](t, res.body)
	if dash.AcademicGroupCount != 2 || dash.SpecialGroupCount != 1 {
		t.Fatalf("expected student dashboard counts (2, 1), got (%d, %d)", dash.AcademicGroupCount, dash.SpecialGroupCount)
	}

	// Remove student from special group -> immediate 403 on special group detail & count drops to 0.
	res = doJSONRequest(t, http.MethodDelete, srv.URL+"/api/v1/special-groups/"+sg.Slug+"/members/"+student.ID.String(), nil, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 remove special group member, got %d (%s)", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/special-groups/"+sg.Slug, nil, &stuCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 after immediate special group removal, got %d (%s)", res.status, res.body)
	}

	// Bulk close negative cases and scheduled future close on g1 -> updated_count == 1, plus audit log check.
	tomorrow := time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")

	for _, tc := range []struct {
		name     string
		body     map[string]any
		wantCode string
	}{
		{
			name:     "close_now=false with today",
			body:     map[string]any{"academic_group_ids": []string{uuid.UUID(g1.Id).String()}, "close_now": false, "effective_to": today},
			wantCode: academic.ErrCodeBadRequest,
		},
		{
			name:     "close_now=false with yesterday",
			body:     map[string]any{"academic_group_ids": []string{uuid.UUID(g1.Id).String()}, "close_now": false, "effective_to": yesterday},
			wantCode: academic.ErrCodeBadRequest,
		},
		{
			name:     "close_now=true with tomorrow",
			body:     map[string]any{"academic_group_ids": []string{uuid.UUID(g1.Id).String()}, "close_now": true, "effective_to": tomorrow},
			wantCode: academic.ErrCodeBadRequest,
		},
		{
			name:     "effective_to before effective_from",
			body:     map[string]any{"academic_group_ids": []string{uuid.UUID(g1.Id).String()}, "close_now": true, "effective_to": yesterday},
			wantCode: academic.ErrCodeInvalidDateRange,
		},
	} {
		negRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/bulk-close", tc.body, &mgmtCookies)
		if negRes.status != http.StatusBadRequest {
			t.Fatalf("bulk-close %s: expected 400, got %d (%s)", tc.name, negRes.status, negRes.body)
		}
		if errBody := decodeJSON[api.ErrorResponse](t, negRes.body); errBody.Code != tc.wantCode {
			t.Fatalf("bulk-close %s: expected code %s, got %s", tc.name, tc.wantCode, negRes.body)
		}
	}

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/bulk-close", map[string]any{
		"academic_group_ids": []string{uuid.UUID(g1.Id).String()},
		"close_now":          false,
		"effective_to":       tomorrow,
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 bulk-close, got %d (%s)", res.status, res.body)
	}
	closeResp := decodeJSON[api.BulkCloseAcademicGroupsResponse](t, res.body)
	if closeResp.UpdatedCount != 1 {
		t.Fatalf("expected updated_count=1, got %+v", closeResp)
	}
	var bulkCloseAuditCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE operation = 'academic_group.bulk_close' AND target_type = 'academic_group' AND outcome = 'SUCCESS'`).Scan(&bulkCloseAuditCount); err != nil {
		t.Fatalf("query bulk_close audit_logs: %v", err)
	}
	if bulkCloseAuditCount != 1 {
		t.Fatalf("expected 1 academic_group.bulk_close audit log, got %d", bulkCloseAuditCount)
	}

	res = doJSONRequest(t, http.MethodDelete, srv.URL+"/api/v1/academic-groups/"+g1.Slug+"/instructors/"+guest.ID.String(), nil, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 revoke academic group instructor, got %d (%s)", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+g1.Slug, nil, &guestCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 for revoked guest instructor, got %d (%s)", res.status, res.body)
	}
}

func TestAcademicGroupsBatchCreateAndSearchHTTP(t *testing.T) {
	t.Parallel()
	srv, pool := newAcademicTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc, svcErr2 := person.NewService(pool, time.UTC)
	if svcErr2 != nil {
		panic(svcErr2)
	}
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Mgmt User", Email: "mgmt@example.edu", Roles: []auth.Role{auth.RoleManagement},
	}); err != nil {
		t.Fatalf("create mgmt: %v", err)
	}
	enrStu := "ENR-BATCH-1"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student User", Email: "student@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrStu,
	}); err != nil {
		t.Fatalf("create student: %v", err)
	}

	mgmtCookies := signInRole(t, srv.URL, "mgmt-tok")
	stuCookies := signInRole(t, srv.URL, "student-tok")

	res := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "college", "label": "College", "is_required": true},
			{"position": 2, "key": "degree", "label": "Degree", "is_required": true},
			{"position": 3, "key": "specialization", "label": "Specialization", "is_required": false},
			{"position": 4, "key": "batch", "label": "Batch", "is_required": true, "tier_role": "INTAKE"},
			{"position": 5, "key": "semester", "label": "Semester", "is_required": true, "tier_role": "TERM"},
		},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 PutAcademicHierarchy, got %d (%s)", res.status, res.body)
	}

	today := time.Now().UTC().Format("2006-01-02")

	// Student forbidden -> 403.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/batch-create", map[string]any{
		"fixed_tiers":    map[string]any{"college": "LIT", "degree": "B.Tech", "batch": "2024-2028"},
		"varying_tiers":  map[string][]string{"semester": {"S1"}},
		"effective_from": today,
	}, &stuCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 for student batch-create, got %d (%s)", res.status, res.body)
	}

	// > 200 combinations -> 400 BATCH_LIMIT_EXCEEDED.
	over := make([]string, 201)
	for i := range over {
		over[i] = fmt.Sprintf("S%03d", i+1)
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/batch-create", map[string]any{
		"fixed_tiers":    map[string]any{"college": "LIT", "degree": "B.Tech", "batch": "2024-2028"},
		"varying_tiers":  map[string][]string{"semester": over},
		"effective_from": today,
	}, &mgmtCookies)
	if res.status != http.StatusBadRequest || decodeJSON[api.ErrorResponse](t, res.body).Code != academic.ErrCodeBatchLimitExceeded {
		t.Fatalf("expected 400 BATCH_LIMIT_EXCEEDED, got %d (%s)", res.status, res.body)
	}

	// Batch create 2x2 = 4 cohorts including "AI & ML".
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/batch-create", map[string]any{
		"fixed_tiers": map[string]any{
			"college": "LIT",
			"degree":  "B.Tech",
			"batch":   "2024-2028",
		},
		"varying_tiers": map[string][]string{
			"specialization": {"AI & ML", "Data Science"},
			"semester":       {"S1", "S2"},
		},
		"effective_from": today,
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 batch-create, got %d (%s)", res.status, res.body)
	}
	batch1 := decodeJSON[api.BatchCreateAcademicGroupsResponse](t, res.body)
	if batch1.TotalCombinations != 4 || len(batch1.Created) != 4 || len(batch1.Existing) != 0 {
		t.Fatalf("unexpected batch1 result: %+v", batch1)
	}

	// Repeat with 1 new semester (2x3 = 6 total: 4 existing, 2 created).
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/batch-create", map[string]any{
		"fixed_tiers": map[string]any{
			"college": "LIT",
			"degree":  "B.Tech",
			"batch":   "2024-2028",
		},
		"varying_tiers": map[string][]string{
			"specialization": {"AI & ML", "Data Science"},
			"semester":       {"S1", "S2", "S3"},
		},
		"effective_from": today,
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 repeat batch-create, got %d (%s)", res.status, res.body)
	}
	batch2 := decodeJSON[api.BatchCreateAcademicGroupsResponse](t, res.body)
	if batch2.TotalCombinations != 6 || len(batch2.Created) != 2 || len(batch2.Existing) != 4 {
		t.Fatalf("unexpected batch2 result: %+v", batch2)
	}

	// Search q="AI & ML" with lifecycle=OPEN returns the 3 AI & ML groups.
	searchURL := srv.URL + "/api/v1/academic-groups?lifecycle=OPEN&q=" + url.QueryEscape("AI & ML")
	res = doJSONRequest(t, http.MethodGet, searchURL, nil, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 search q='AI & ML', got %d (%s)", res.status, res.body)
	}
	listResp := decodeJSON[api.AcademicGroupListResponse](t, res.body)
	if len(listResp.Items) != 3 {
		t.Fatalf("expected 3 AI & ML groups, got %d (%+v)", len(listResp.Items), listResp.Items)
	}

	// Hierarchy GET exposes tier_role and in_use_count.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-hierarchy", nil, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 get hierarchy, got %d (%s)", res.status, res.body)
	}
	hResp := decodeJSON[api.AcademicHierarchyResponse](t, res.body)
	if len(hResp.Levels) != 5 || hResp.Levels[3].TierRole == nil || *hResp.Levels[3].TierRole != api.INTAKE || hResp.Levels[3].InUseCount == nil || *hResp.Levels[3].InUseCount != 6 {
		t.Fatalf("expected batch level tier_role=INTAKE and in_use_count=6, got %+v", hResp.Levels)
	}
}

func TestAcademicGroupsResolvePaginationTierCountsAndSubjectsAPI(t *testing.T) {
	t.Parallel()
	srv, pool := newAcademicTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc, svcErr3 := person.NewService(pool, time.UTC)
	if svcErr3 != nil {
		panic(svcErr3)
	}
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Mgmt User", Email: "mgmt@example.edu", Roles: []auth.Role{auth.RoleManagement},
	}); err != nil {
		t.Fatalf("create mgmt: %v", err)
	}
	enrStu := "ENR-S1B"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student User", Email: "student@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrStu,
	}); err != nil {
		t.Fatalf("create student: %v", err)
	}

	mgmtCookies := signInRole(t, srv.URL, "mgmt-tok")
	stuCookies := signInRole(t, srv.URL, "student-tok")

	res := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "college", "label": "College", "is_required": true, "tier_role": "STRUCTURAL"},
			{"position": 2, "key": "branch", "label": "Branch", "is_required": false, "tier_role": "STRUCTURAL"},
			{"position": 3, "key": "batch", "label": "Batch", "is_required": true, "tier_role": "INTAKE"},
		},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("PutHierarchy: %d (%s)", res.status, res.body)
	}

	today := time.Now().UTC().Format("2006-01-02")
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups", map[string]any{
		"tiers":          map[string]any{"college": "LIT", "branch": "CSE", "batch": "2026"},
		"effective_from": today,
	}, &mgmtCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create g1: %d (%s)", res.status, res.body)
	}
	g1 := decodeJSON[api.AcademicGroup](t, res.body)

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups", map[string]any{
		"tiers":          map[string]any{"college": "LIT", "branch": nil, "batch": "2026"},
		"effective_from": today,
	}, &mgmtCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create g2: %d (%s)", res.status, res.body)
	}
	g2 := decodeJSON[api.AcademicGroup](t, res.body)

	// Pagination positive + negative tests.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups?limit=1&offset=1", nil, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("paginated list: %d (%s)", res.status, res.body)
	}
	page := decodeJSON[api.AcademicGroupListResponse](t, res.body)
	if page.TotalCount != 2 || len(page.Items) != 1 {
		t.Fatalf("expected total_count=2 len=1, got %+v", page)
	}

	for _, badQuery := range []string{"limit=0", "limit=501", "offset=-1"} {
		res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups?"+badQuery, nil, &mgmtCookies)
		if res.status != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got %d (%s)", badQuery, res.status, res.body)
		}
	}

	// Tier options returns value_counts and none_count.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/tier-options", nil, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("tier-options: %d (%s)", res.status, res.body)
	}
	tierOpts := decodeJSON[api.TierOptionsResponse](t, res.body)
	branchOpt := tierOpts.Levels[1]
	if branchOpt.NoneCount == nil || *branchOpt.NoneCount != 1 || branchOpt.ValueCounts == nil || (*branchOpt.ValueCounts)["CSE"] != 1 {
		t.Fatalf("expected branch none_count=1 and value_counts[CSE]=1, got %+v", branchOpt)
	}

	// Resolve: empty array, management resolve with missing ID, and student visibility enforcement.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/resolve", map[string]any{
		"academic_group_ids": []string{},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("resolve empty: %d (%s)", res.status, res.body)
	}
	emptyResolve := decodeJSON[api.ResolveAcademicGroupsResponse](t, res.body)
	if len(emptyResolve.Items) != 0 || len(emptyResolve.MissingIds) != 0 {
		t.Fatalf("expected empty resolve response, got %+v", emptyResolve)
	}

	missingID := uuid.New()
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/resolve", map[string]any{
		"academic_group_ids": []string{uuid.UUID(g1.Id).String(), missingID.String()},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("resolve mgmt: %d (%s)", res.status, res.body)
	}
	mgmtResolve := decodeJSON[api.ResolveAcademicGroupsResponse](t, res.body)
	if len(mgmtResolve.Items) != 1 || len(mgmtResolve.MissingIds) != 1 || uuid.UUID(mgmtResolve.MissingIds[0]) != missingID {
		t.Fatalf("unexpected mgmt resolve: %+v", mgmtResolve)
	}

	// Unallocated STUDENT cannot resolve g1 or g2 (both appear in missing_ids).
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/resolve", map[string]any{
		"academic_group_ids": []string{uuid.UUID(g1.Id).String(), uuid.UUID(g2.Id).String()},
	}, &stuCookies)
	if res.status != http.StatusOK {
		t.Fatalf("resolve student: %d (%s)", res.status, res.body)
	}
	stuResolve := decodeJSON[api.ResolveAcademicGroupsResponse](t, res.body)
	if len(stuResolve.Items) != 0 || len(stuResolve.MissingIds) != 2 {
		t.Fatalf("expected student resolve to hide unallocated groups in missing_ids, got %+v", stuResolve)
	}

	// Subjects: default omits academic_group_ids, includes mapped_group_count; ?include_group_ids=true populates it.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/subjects", map[string]any{
		"subject_code": "CS101",
		"name":         "Algorithms",
	}, &mgmtCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create subject: %d (%s)", res.status, res.body)
	}
	subj := decodeJSON[api.Subject](t, res.body)

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/bulk-map-subjects", map[string]any{
		"subject_ids":        []string{uuid.UUID(subj.Id).String()},
		"academic_group_ids": []string{uuid.UUID(g1.Id).String(), uuid.UUID(g2.Id).String()},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("bulk-map-subjects: %d (%s)", res.status, res.body)
	}

	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/subjects", nil, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("list subjects lightweight: %d (%s)", res.status, res.body)
	}
	var rawSubjects struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(res.body, &rawSubjects); err != nil || len(rawSubjects.Items) != 1 {
		t.Fatalf("decode raw subjects: %v (%s)", err, res.body)
	}
	if _, hasIDs := rawSubjects.Items[0]["academic_group_ids"]; hasIDs {
		t.Fatalf("expected academic_group_ids to be omitted by default, got %s", res.body)
	}
	if cnt, ok := rawSubjects.Items[0]["mapped_group_count"].(float64); !ok || int(cnt) != 2 {
		t.Fatalf("expected mapped_group_count=2, got %s", res.body)
	}

	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/subjects?include_group_ids=true", nil, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("list subjects with group ids: %d (%s)", res.status, res.body)
	}
	fullSubj := decodeJSON[api.SubjectListResponse](t, res.body)
	if len(fullSubj.Items) != 1 || fullSubj.Items[0].MappedGroupCount != 2 || fullSubj.Items[0].AcademicGroupIds == nil || len(*fullSubj.Items[0].AcademicGroupIds) != 2 {
		t.Fatalf("expected academic_group_ids populated with include_group_ids=true, got %+v", fullSubj)
	}

	// Filter GET /academic-groups and /academic-groups/tier-options by subject_id.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/subjects", map[string]any{
		"subject_code": "CS102",
		"name":         "Systems",
	}, &mgmtCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create subject CS102: %d (%s)", res.status, res.body)
	}
	subjOnly := decodeJSON[api.Subject](t, res.body)

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/bulk-map-subjects", map[string]any{
		"subject_ids":        []string{uuid.UUID(subjOnly.Id).String()},
		"academic_group_ids": []string{uuid.UUID(g1.Id).String()},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("bulk-map CS102: %d (%s)", res.status, res.body)
	}

	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups?subject_id="+uuid.UUID(subjOnly.Id).String(), nil, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("list academic groups by subject_id: %d (%s)", res.status, res.body)
	}
	filteredGroups := decodeJSON[api.AcademicGroupListResponse](t, res.body)
	if filteredGroups.TotalCount != 1 || len(filteredGroups.Items) != 1 || filteredGroups.Items[0].Id != g1.Id {
		t.Fatalf("expected only g1 for CS102, got %+v", filteredGroups)
	}

	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/tier-options?subject_id="+uuid.UUID(subjOnly.Id).String(), nil, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("tier options by subject_id: %d (%s)", res.status, res.body)
	}
	filteredOpts := decodeJSON[api.TierOptionsResponse](t, res.body)
	if len(filteredOpts.Levels) < 2 || filteredOpts.Levels[1].Key != "branch" || filteredOpts.Levels[1].HasNone {
		t.Fatalf("expected branch tier options scoped to g1 only, got %+v", filteredOpts)
	}
	// Unallocated student still sees 0 groups even when filtering by a valid subject_id.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups?subject_id="+uuid.UUID(subjOnly.Id).String(), nil, &stuCookies)
	if res.status != http.StatusOK {
		t.Fatalf("student list academic groups by subject_id: %d (%s)", res.status, res.body)
	}
	stuFiltered := decodeJSON[api.AcademicGroupListResponse](t, res.body)
	if stuFiltered.TotalCount != 0 || len(stuFiltered.Items) != 0 {
		t.Fatalf("expected 0 groups for unallocated student with subject_id filter, got %+v", stuFiltered)
	}

	// PATCH /subjects/{id} edits both code and title, and rejects duplicate code with 409.
	res = doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/subjects/"+uuid.UUID(subjOnly.Id).String(), map[string]any{
		"subject_code": "cs101",
		"name":         "Systems II",
	}, &mgmtCookies)
	if res.status != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate subject_code patch, got %d (%s)", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/subjects/"+uuid.UUID(subjOnly.Id).String(), map[string]any{
		"subject_code": "CS102A",
		"name":         "Systems II",
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 on subject code+title patch, got %d (%s)", res.status, res.body)
	}
	patchedSubj := decodeJSON[api.Subject](t, res.body)
	if patchedSubj.SubjectCode != "CS102A" || patchedSubj.Name != "Systems II" || patchedSubj.MappedGroupCount != 1 {
		t.Fatalf("unexpected patched subject: %+v", patchedSubj)
	}
}

func TestLifecycleCloseNowReopenActiveCountsAndWorkspaceSummaryHTTP(t *testing.T) {
	t.Parallel()
	srv, pool := newAcademicTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc, svcErr5 := person.NewService(pool, time.UTC)
	if svcErr5 != nil {
		panic(svcErr5)
	}
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Mgmt WS", Email: "mgmt@example.edu", Roles: []auth.Role{auth.RoleManagement},
	}); err != nil {
		t.Fatalf("create mgmt: %v", err)
	}
	empFac := "FAC-WS-1"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Faculty WS", Email: "faculty@example.edu", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &empFac,
	}); err != nil {
		t.Fatalf("create faculty: %v", err)
	}
	enrStu := "ENR-WS-1"
	stu, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student WS", Email: "student@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrStu,
	})
	if err != nil {
		t.Fatalf("create student: %v", err)
	}

	adminCookies := signInRole(t, srv.URL, "admin-tok")
	mgmtCookies := signInRole(t, srv.URL, "mgmt-tok")
	facCookies := signInRole(t, srv.URL, "faculty-tok")
	stuCookies := signInRole(t, srv.URL, "student-tok")

	// Unauthenticated workspace-summary -> 401.
	res := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/workspace-summary", nil, nil)
	if res.status != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthenticated workspace-summary, got %d (%s)", res.status, res.body)
	}

	// Day-0 workspace summary for ADMIN and MANAGEMENT before hierarchy configured.
	for _, cookies := range []authCookies{adminCookies, mgmtCookies} {
		wsRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/workspace-summary", nil, &cookies)
		if wsRes.status != http.StatusOK {
			t.Fatalf("workspace-summary admin/mgmt: %d (%s)", wsRes.status, wsRes.body)
		}
		sum := decodeJSON[api.WorkspaceSummaryResponse](t, wsRes.body)
		if sum.HierarchyConfigured || sum.SubjectCount == nil || sum.PersonCount == nil || *sum.PersonCount < 4 {
			t.Fatalf("unexpected admin/mgmt workspace summary: %+v", sum)
		}
	}

	// Non-management role gets explicit JSON subject_count: null and person_count: null.
	for _, cookies := range []authCookies{facCookies, stuCookies} {
		wsRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/workspace-summary", nil, &cookies)
		if wsRes.status != http.StatusOK {
			t.Fatalf("workspace-summary non-mgmt: %d (%s)", wsRes.status, wsRes.body)
		}
		var raw map[string]any
		if err := json.Unmarshal(wsRes.body, &raw); err != nil {
			t.Fatalf("decode raw workspace summary: %v", err)
		}
		subjVal, hasSubj := raw["subject_count"]
		persVal, hasPers := raw["person_count"]
		if !hasSubj || subjVal != nil || !hasPers || persVal != nil {
			t.Fatalf("expected explicit null subject_count/person_count in JSON, got %s", wsRes.body)
		}
	}

	// Configure hierarchy, create group & special group, place student.
	res = doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "college", "label": "College", "is_required": true, "tier_role": "STRUCTURAL"},
			{"position": 2, "key": "batch", "label": "Batch", "is_required": true, "tier_role": "INTAKE"},
			{"position": 3, "key": "semester", "label": "Semester", "is_required": true, "tier_role": "TERM"},
		},
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("put hierarchy: %d (%s)", res.status, res.body)
	}

	today := time.Now().UTC().Format("2006-01-02")
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups", map[string]any{
		"tiers":          map[string]string{"college": "LIT", "batch": "2026", "semester": "S1"},
		"effective_from": today,
	}, &adminCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create academic group: %d (%s)", res.status, res.body)
	}
	ag := decodeJSON[api.AcademicGroup](t, res.body)

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/placements", map[string]any{
		"student_id":        stu.ID.String(),
		"academic_group_id": uuid.UUID(ag.Id).String(),
	}, &adminCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("place student: %d (%s)", res.status, res.body)
	}

	// FACULTY cannot PATCH /academic-groups/{slug}.
	res = doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/academic-groups/"+ag.Slug, map[string]any{
		"close_now": true,
	}, &facCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 for FACULTY PATCH academic group, got %d (%s)", res.status, res.body)
	}

	tomorrow := time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")

	// Negative 400 cases for PATCH /academic-groups/{slug}.
	for _, tc := range []struct {
		name     string
		body     map[string]any
		wantCode string
	}{
		{"close_now + clear_closed_at", map[string]any{"close_now": true, "clear_closed_at": true}, academic.ErrCodeBadRequest},
		{"effective_to + clear_effective_to", map[string]any{"effective_to": today, "clear_effective_to": true}, academic.ErrCodeBadRequest},
		{"close_now + future effective_to", map[string]any{"close_now": true, "effective_to": tomorrow}, academic.ErrCodeBadRequest},
		{"effective_to < effective_from", map[string]any{"effective_to": yesterday}, academic.ErrCodeInvalidDateRange},
	} {
		negRes := doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/academic-groups/"+ag.Slug, tc.body, &adminCookies)
		if negRes.status != http.StatusBadRequest {
			t.Fatalf("PATCH academic group %s: expected 400, got %d (%s)", tc.name, negRes.status, negRes.body)
		}
		if errBody := decodeJSON[api.ErrorResponse](t, negRes.body); errBody.Code != tc.wantCode {
			t.Fatalf("PATCH academic group %s: expected code %s, got %s", tc.name, tc.wantCode, negRes.body)
		}
	}

	// ADMIN closes via PATCH /academic-groups/{slug}, verifies active_student_count=1 and has_active_students=true, then reopens.
	res = doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/academic-groups/"+ag.Slug, map[string]any{
		"close_now": true,
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("PATCH academic group close_now: %d (%s)", res.status, res.body)
	}
	closedAG := decodeJSON[api.AcademicGroup](t, res.body)
	if closedAG.LifecycleState != api.GroupLifecycleStateCLOSED || closedAG.ClosedAt == nil || closedAG.EffectiveTo != nil || closedAG.ActiveStudentCount != 1 {
		t.Fatalf("unexpected closed academic group: %+v", closedAG)
	}

	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups?lifecycle=CLOSED&has_active_students=true", nil, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("list closed with active students: %d (%s)", res.status, res.body)
	}
	listResp := decodeJSON[api.AcademicGroupListResponse](t, res.body)
	if listResp.TotalCount != 1 || len(listResp.Items) != 1 || listResp.Items[0].ActiveStudentCount != 1 {
		t.Fatalf("unexpected has_active_students=true response: %+v", listResp)
	}

	res = doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/academic-groups/"+ag.Slug, map[string]any{
		"clear_closed_at": true,
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("PATCH academic group reopen: %d (%s)", res.status, res.body)
	}
	reopenedAG := decodeJSON[api.AcademicGroup](t, res.body)
	if reopenedAG.LifecycleState != api.GroupLifecycleStateOPEN || reopenedAG.ClosedAt != nil {
		t.Fatalf("unexpected reopened academic group: %+v", reopenedAG)
	}

	// Special group close_now + clear_closed_at via PATCH, and legacy POST .../close is gone.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/special-groups", map[string]any{
		"name":           "Patch Close Guild",
		"effective_from": today,
	}, &adminCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create sg: %d (%s)", res.status, res.body)
	}
	sg := decodeJSON[api.SpecialGroup](t, res.body)

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/special-groups/"+sg.Slug+"/close", map[string]any{
		"effective_to": today,
	}, &adminCookies)
	if res.status != http.StatusNotFound && res.status != http.StatusMethodNotAllowed {
		t.Fatalf("expected legacy POST /special-groups/{slug}/close removed (404/405), got %d", res.status)
	}

	res = doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/special-groups/"+sg.Slug, map[string]any{
		"close_now": true,
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("PATCH special group close_now: %d (%s)", res.status, res.body)
	}
	closedSG := decodeJSON[api.SpecialGroup](t, res.body)
	if closedSG.LifecycleState != api.GroupLifecycleStateCLOSED || closedSG.ClosedAt == nil {
		t.Fatalf("unexpected closed special group: %+v", closedSG)
	}

	res = doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/special-groups/"+sg.Slug, map[string]any{
		"clear_closed_at": true,
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("PATCH special group reopen: %d (%s)", res.status, res.body)
	}
	reopenedSG := decodeJSON[api.SpecialGroup](t, res.body)
	if reopenedSG.LifecycleState != api.GroupLifecycleStateOPEN || reopenedSG.ClosedAt != nil {
		t.Fatalf("unexpected reopened special group: %+v", reopenedSG)
	}

	// Non-admin/mgmt roles cannot PATCH /special-groups/{slug} -> 403.
	for _, cookies := range []authCookies{facCookies, stuCookies} {
		forbRes := doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/special-groups/"+sg.Slug, map[string]any{
			"close_now": true,
		}, &cookies)
		if forbRes.status != http.StatusForbidden {
			t.Fatalf("expected 403 for non-admin/mgmt PATCH special group, got %d (%s)", forbRes.status, forbRes.body)
		}
	}

	// Negative 400 cases for PATCH /special-groups/{slug}.
	for _, tc := range []struct {
		name     string
		body     map[string]any
		wantCode string
	}{
		{"close_now + clear_closed_at", map[string]any{"close_now": true, "clear_closed_at": true}, academic.ErrCodeBadRequest},
		{"close_now + future effective_to", map[string]any{"close_now": true, "effective_to": tomorrow}, academic.ErrCodeBadRequest},
		{"effective_to + clear_effective_to", map[string]any{"effective_to": today, "clear_effective_to": true}, academic.ErrCodeBadRequest},
		{"effective_to < effective_from", map[string]any{"effective_to": yesterday}, academic.ErrCodeInvalidDateRange},
	} {
		negRes := doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/special-groups/"+sg.Slug, tc.body, &adminCookies)
		if negRes.status != http.StatusBadRequest {
			t.Fatalf("PATCH special group %s: expected 400, got %d (%s)", tc.name, negRes.status, negRes.body)
		}
		if errBody := decodeJSON[api.ErrorResponse](t, negRes.body); errBody.Code != tc.wantCode {
			t.Fatalf("PATCH special group %s: expected code %s, got %s", tc.name, tc.wantCode, negRes.body)
		}
	}

	// Audit logs emitted for academic_group.update and special_group.update.
	var agUpdateAudit, sgUpdateAudit int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE operation = 'academic_group.update' AND target_id = $1 AND outcome = 'SUCCESS'`, uuid.UUID(ag.Id).String()).Scan(&agUpdateAudit); err != nil {
		t.Fatalf("query academic_group.update audit_logs: %v", err)
	}
	if agUpdateAudit != 2 {
		t.Fatalf("expected 2 academic_group.update audit logs (close + reopen), got %d", agUpdateAudit)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE operation = 'special_group.update' AND target_id = $1 AND outcome = 'SUCCESS'`, uuid.UUID(sg.Id).String()).Scan(&sgUpdateAudit); err != nil {
		t.Fatalf("query special_group.update audit_logs: %v", err)
	}
	if sgUpdateAudit != 2 {
		t.Fatalf("expected 2 special_group.update audit logs (close + reopen), got %d", sgUpdateAudit)
	}
}
