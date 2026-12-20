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

func TestBulkPromoteConcludeMapAndRosterExportAPI(t *testing.T) {
	t.Parallel()
	srv, pool := newAcademicTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	adminCookies := signInRole(t, srv.URL, "admin-tok")

	pSvc, svcErr4 := person.NewService(pool, time.UTC)
	if svcErr4 != nil {
		panic(svcErr4)
	}
	aSvc := academic.NewService(pool, time.UTC)

	// Configure hierarchy with INTAKE + TERM.
	res := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "college", "label": "College", "is_required": true, "tier_role": "STRUCTURAL"},
			{"position": 2, "key": "batch", "label": "Batch", "is_required": true, "tier_role": "INTAKE"},
			{"position": 3, "key": "semester", "label": "Semester", "is_required": true, "tier_role": "TERM"},
		},
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("put hierarchy: %d (%s)", res.status, res.body)
	}

	effFrom := time.Now().UTC().AddDate(0, -1, 0).Format("2006-01-02")
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups", map[string]any{
		"tiers":          map[string]string{"college": "LIT", "batch": "2025-2029", "semester": "S1"},
		"effective_from": effFrom,
	}, &adminCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create S1: %d (%s)", res.status, res.body)
	}
	s1 := decodeJSON[api.AcademicGroup](t, res.body)

	enrStu := "ENR-BAPI-1"
	stu, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name:             "=HYPERLINK(\"http://evil\",\"Stu\")",
		Email:            "student@example.edu",
		Roles:            []auth.Role{auth.RoleStudent},
		EnrollmentNumber: &enrStu,
	})
	if err != nil {
		t.Fatalf("create student: %v", err)
	}
	empFac := "EMP-FAPI-1"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name:       "Faculty Bulk",
		Email:      "faculty@example.edu",
		Roles:      []auth.Role{auth.RoleFaculty},
		EmployeeID: &empFac,
	}); err != nil {
		t.Fatalf("create faculty: %v", err)
	}
	empGuest := "EMP-GAPI-1"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name:       "Guest Bulk",
		Email:      "guest@example.edu",
		Roles:      []auth.Role{auth.RoleGuestInstructor},
		EmployeeID: &empGuest,
	}); err != nil {
		t.Fatalf("create guest: %v", err)
	}

	startedAt := time.Now().UTC().Add(-48 * time.Hour)
	promoteAt := time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339)
	if _, err := aSvc.CreateInitialPlacement(ctx, stu.ID, uuid.UUID(s1.Id), startedAt, nil); err != nil {
		t.Fatalf("place student: %v", err)
	}

	stuCookies := signInRole(t, srv.URL, "student-tok")
	facCookies := signInRole(t, srv.URL, "faculty-tok")
	guestCookies := signInRole(t, srv.URL, "guest-tok")

	// Unauthorized roles (STUDENT, FACULTY, GUEST_INSTRUCTOR) must get 403 on all 7 endpoints.
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/api/v1/academic-groups/bulk-promote/preview", map[string]any{"source_group_ids": []string{uuid.UUID(s1.Id).String()}, "effective_at": promoteAt}},
		{http.MethodPost, "/api/v1/academic-groups/bulk-promote", map[string]any{"source_group_ids": []string{uuid.UUID(s1.Id).String()}, "effective_at": promoteAt}},
		{http.MethodPost, "/api/v1/academic-groups/bulk-conclude/preview", map[string]any{"source_group_ids": []string{uuid.UUID(s1.Id).String()}, "effective_at": promoteAt}},
		{http.MethodPost, "/api/v1/academic-groups/bulk-conclude", map[string]any{"source_group_ids": []string{uuid.UUID(s1.Id).String()}, "effective_at": promoteAt}},
		{http.MethodPost, "/api/v1/academic-groups/bulk-map-subjects", map[string]any{"subject_ids": []string{uuid.NewString()}, "academic_group_ids": []string{uuid.UUID(s1.Id).String()}}},
		{http.MethodPost, "/api/v1/academic-groups/roster-export.csv", map[string]any{"academic_group_ids": []string{uuid.UUID(s1.Id).String()}}},
		{http.MethodGet, "/api/v1/academic-groups/" + s1.Slug + "/roster.csv", nil},
	} {
		for _, roleCookies := range []authCookies{stuCookies, facCookies, guestCookies} {
			r := doJSONRequest(t, tc.method, srv.URL+tc.path, tc.body, &roleCookies)
			if r.status != http.StatusForbidden {
				t.Fatalf("expected 403 on %s %s, got %d (%s)", tc.method, tc.path, r.status, r.body)
			}
		}
	}

	// Bulk-promote preview -> WILL_CREATE S2.
	promoteBody := map[string]any{
		"source_group_ids": []string{uuid.UUID(s1.Id).String()},
		"tier_value_map": map[string]any{
			"tier_key": "semester",
			"mapping":  map[string]string{"S1": "S2"},
		},
		"effective_at": promoteAt,
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/bulk-promote/preview", promoteBody, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("bulk-promote preview: %d (%s)", res.status, res.body)
	}
	prevPromote := decodeJSON[api.BulkPromotePreviewResponse](t, res.body)
	if prevPromote.Totals.Eligible != 1 || len(prevPromote.AutoCreateGroups) != 1 {
		t.Fatalf("unexpected bulk-promote preview: %+v", prevPromote)
	}

	// Unconfirmed execute -> 409 AUTO_CREATE_CONFIRMATION_REQUIRED.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/bulk-promote", promoteBody, &adminCookies)
	if res.status != http.StatusConflict {
		t.Fatalf("expected 409 AUTO_CREATE_CONFIRMATION_REQUIRED, got %d (%s)", res.status, res.body)
	}

	// Confirmed execute -> 200 OK.
	promoteBody["confirm_auto_create_groups"] = true
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/bulk-promote", promoteBody, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("bulk-promote execute: %d (%s)", res.status, res.body)
	}
	execPromote := decodeJSON[api.BulkPromoteResponse](t, res.body)
	if execPromote.PromotedCount != 1 || len(execPromote.CreatedGroups) != 1 {
		t.Fatalf("unexpected bulk-promote result: %+v", execPromote)
	}
	s2 := execPromote.CreatedGroups[0]

	// Roster CSV exports (combined POST and single GET): UTF-8 BOM + OWASP formula neutralization.
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/api/v1/academic-groups/roster-export.csv", map[string]any{"academic_group_ids": []string{uuid.UUID(s2.Id).String()}}},
		{http.MethodGet, "/api/v1/academic-groups/" + s2.Slug + "/roster.csv", nil},
	} {
		csvRes := doJSONRequest(t, tc.method, srv.URL+tc.path, tc.body, &adminCookies)
		if csvRes.status != http.StatusOK {
			t.Fatalf("%s %s: %d (%s)", tc.method, tc.path, csvRes.status, csvRes.body)
		}
		csvText := string(csvRes.body)
		if !strings.HasPrefix(csvText, "\xEF\xBB\xBF") {
			t.Fatalf("expected UTF-8 BOM on %s %s", tc.method, tc.path)
		}
		if !strings.Contains(csvText, "'=HYPERLINK") {
			t.Fatalf("expected OWASP formula neutralization on %s %s, got %q", tc.method, tc.path, csvText)
		}
	}

	// Bulk map subjects.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/subjects", map[string]any{
		"subject_code": "CS301",
		"name":         "Compilers",
	}, &adminCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create subject: %d (%s)", res.status, res.body)
	}
	subj := decodeJSON[api.Subject](t, res.body)

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/bulk-map-subjects", map[string]any{
		"subject_ids":        []string{uuid.UUID(subj.Id).String()},
		"academic_group_ids": []string{uuid.UUID(s1.Id).String(), uuid.UUID(s2.Id).String()},
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("bulk-map-subjects: %d (%s)", res.status, res.body)
	}
	mapRes := decodeJSON[api.BulkMapSubjectsResponse](t, res.body)
	if mapRes.NewlyMappedCount != 2 || mapRes.TotalPairs != 2 {
		t.Fatalf("unexpected bulk-map-subjects response: %+v", mapRes)
	}

	// Bulk-conclude preview & execute on S2.
	concludeAt := time.Now().UTC().Add(-12 * time.Hour).Format(time.RFC3339)
	concludeBody := map[string]any{
		"source_group_ids":    []string{uuid.UUID(s2.Id).String()},
		"effective_at":        concludeAt,
		"close_source_groups": true,
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/bulk-conclude/preview", concludeBody, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("bulk-conclude preview: %d (%s)", res.status, res.body)
	}
	prevConc := decodeJSON[api.BulkConcludePreviewResponse](t, res.body)
	if prevConc.Totals.Eligible != 1 {
		t.Fatalf("unexpected bulk-conclude preview: %+v", prevConc)
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/bulk-conclude", concludeBody, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("bulk-conclude execute: %d (%s)", res.status, res.body)
	}
	execConc := decodeJSON[api.BulkConcludeResponse](t, res.body)
	if execConc.ConcludedCount != 1 || execConc.ClosedSourceCount != 1 {
		t.Fatalf("unexpected bulk-conclude result: %+v", execConc)
	}
}

func TestSubjectsCrossCohortVisibilityAndForSessionStartHTTP(t *testing.T) {
	t.Parallel()
	srv, pool := newAcademicTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc, svcErr6 := person.NewService(pool, time.UTC)
	if svcErr6 != nil {
		panic(svcErr6)
	}
	empGuest := "GST-SUBJ-1"
	guest, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Guest Subj", Email: "guest@example.edu", Roles: []auth.Role{auth.RoleGuestInstructor}, EmployeeID: &empGuest,
	})
	if err != nil {
		t.Fatalf("create guest: %v", err)
	}
	enrStu := "ENR-SUBJ-1"
	stu, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student Subj", Email: "student@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrStu,
	})
	if err != nil {
		t.Fatalf("create student: %v", err)
	}

	acSvc := academic.NewService(pool, time.UTC)
	if _, err := acSvc.PutHierarchy(ctx, []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "batch", Label: "Batch", IsRequired: true},
	}); err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}
	today := time.Now().UTC()
	c1, b1 := "SOE", "2026"
	ag1, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{"college": &c1, "batch": &b1}, EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create ag1: %v", err)
	}
	b2 := "2027"
	ag2, err := acSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers: map[string]*string{"college": &c1, "batch": &b2}, EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create ag2: %v", err)
	}
	sg, err := acSvc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name: "Cross Cohort Studio", EffectiveFrom: today.AddDate(0, -1, 0),
	})
	if err != nil {
		t.Fatalf("create sg: %v", err)
	}

	subj1, err := acSvc.CreateSubject(ctx, "CS101", "Systems")
	if err != nil {
		t.Fatalf("create subj1: %v", err)
	}
	subj2, err := acSvc.CreateSubject(ctx, "DES201", "Design Thinking")
	if err != nil {
		t.Fatalf("create subj2: %v", err)
	}
	if _, err := acSvc.MapSubjectToGroups(ctx, subj1.ID, []uuid.UUID{ag1.ID}); err != nil {
		t.Fatalf("map subj1: %v", err)
	}
	if _, err := acSvc.MapSubjectToGroups(ctx, subj2.ID, []uuid.UUID{ag2.ID}); err != nil {
		t.Fatalf("map subj2: %v", err)
	}
	if _, err := acSvc.CreateInitialPlacement(ctx, stu.ID, ag1.ID, today.AddDate(0, -1, 0), nil); err != nil {
		t.Fatalf("place student in ag1: %v", err)
	}
	if _, err := acSvc.AddSpecialGroupMembers(ctx, sg.Slug, []uuid.UUID{stu.ID}); err != nil {
		t.Fatalf("add student to sg: %v", err)
	}

	guestC := signInRole(t, srv.URL, "guest-tok")
	stuC := signInRole(t, srv.URL, "student-tok")

	// Unallocated guest with for_session_start=true gets 0 subjects.
	res := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/subjects?for_session_start=true&include_group_ids=true", nil, &guestC)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 unallocated guest subjects, got %d (%s)", res.status, res.body)
	}
	if got := decodeJSON[api.SubjectListResponse](t, res.body); len(got.Items) != 0 {
		t.Fatalf("expected 0 subjects for unallocated guest, got %+v", got)
	}

	// Allocate guest to SpecialGroup sg -> for_session_start=true returns both subjects with academic_group_ids empty/omitted.
	if _, err := acSvc.AddSpecialGroupInstructors(ctx, sg.Slug, []uuid.UUID{guest.ID}); err != nil {
		t.Fatalf("allocate guest to sg: %v", err)
	}
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/subjects?for_session_start=true&include_group_ids=true", nil, &guestC)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 sg-allocated guest subjects, got %d (%s)", res.status, res.body)
	}
	guestStart := decodeJSON[api.SubjectListResponse](t, res.body)
	if len(guestStart.Items) != 2 {
		t.Fatalf("expected 2 subjects for sg-allocated guest, got %+v", guestStart)
	}
	for _, item := range guestStart.Items {
		if item.AcademicGroupIds != nil && len(*item.AcademicGroupIds) != 0 {
			t.Fatalf("expected empty/omitted academic_group_ids for guest for_session_start=true, got %+v", item)
		}
	}

	// Student with for_session_start=true still only sees subj1 (not subj2).
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/subjects?for_session_start=true&include_group_ids=true", nil, &stuC)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 student subjects, got %d (%s)", res.status, res.body)
	}
	stuStart := decodeJSON[api.SubjectListResponse](t, res.body)
	if len(stuStart.Items) != 1 || uuid.UUID(stuStart.Items[0].Id) != subj1.ID {
		t.Fatalf("expected student to see only subj1, got %+v", stuStart)
	}

	// Guest starts a SPECIAL session on sg tagged with subj2 -> student now sees subj2 too, with academic_group_ids empty!
	sessRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions", map[string]any{
		"title":             "Cross Cohort Design",
		"group_type":        "SPECIAL",
		"subject_id":        subj2.ID,
		"special_group_ids": []uuid.UUID{sg.ID},
	}, &guestC)
	if sessRes.status != http.StatusCreated {
		t.Fatalf("expected 201 special session with subject_id, got %d (%s)", sessRes.status, sessRes.body)
	}

	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/subjects?include_group_ids=true", nil, &stuC)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 student cross-cohort subjects, got %d (%s)", res.status, res.body)
	}
	stuCross := decodeJSON[api.SubjectListResponse](t, res.body)
	if len(stuCross.Items) != 2 || uuid.UUID(stuCross.Items[1].Id) != subj2.ID {
		t.Fatalf("expected student to see [subj1, subj2], got %+v", stuCross)
	}
	if stuCross.Items[1].AcademicGroupIds != nil && len(*stuCross.Items[1].AcademicGroupIds) != 0 {
		t.Fatalf("expected non-member ag2 omitted from subj2 academic_group_ids, got %+v", stuCross.Items[1])
	}
}
