package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/api"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/web"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/api/idtoken"
)

func newAcademicTestServer(t *testing.T) (*httptest.Server, *pgxpool.Pool) {
	t.Helper()
	pool := pgtest.NewPool(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	authSvc := auth.NewService(pool, auth.Config{
		GoogleClientID: "test-google-client",
		SessionIdleTTL: 14 * 24 * time.Hour,
		SessionMaxTTL:  30 * 24 * time.Hour,
	})
	authSvc.ValidateIDToken = func(_ context.Context, token, _ string) (*idtoken.Payload, error) {
		emails := map[string]struct{ sub, email string }{
			"admin-tok":   {sub: "sub-admin", email: "admin@example.edu"},
			"mgmt-tok":    {sub: "sub-mgmt", email: "mgmt@example.edu"},
			"faculty-tok": {sub: "sub-faculty", email: "faculty@example.edu"},
			"guest-tok":   {sub: "sub-guest", email: "guest@example.edu"},
			"student-tok": {sub: "sub-student", email: "student@example.edu"},
		}
		if entry, ok := emails[token]; ok {
			return &idtoken.Payload{
				Subject: entry.sub,
				Claims:  map[string]any{"email": entry.email, "email_verified": true},
			}, nil
		}
		return nil, errors.New("bad token")
	}

	router := api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               web.DistFS,
		Logger:              logger,
		InstitutionLocation: time.UTC,
		AuthService:         authSvc,
		PersonService:       person.NewService(pool, time.UTC),
		AcademicService:     academic.NewService(pool, time.UTC),
	})

	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return srv, pool
}

func decodeJSON[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode JSON (%s): %v", string(raw), err)
	}
	return out
}

func signInRole(t *testing.T, baseURL, tok string) authCookies {
	t.Helper()
	res := googleSignIn(t, baseURL, tok, true)
	if res.status != http.StatusOK {
		t.Fatalf("signInRole(%s) failed: %d (%s)", tok, res.status, res.body)
	}
	return extractAuthCookies(t, res.cookies)
}

func TestAcademicHierarchyGroupsPlacementsAndVisibilityHTTP(t *testing.T) {
	t.Parallel()
	srv, pool := newAcademicTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc := person.NewService(pool, time.UTC)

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
		"student_id":              student.ID.String(),
		"target_academic_group_id": uuid.UUID(g2.Id).String(),
		"effective_at":            t1.Format(time.RFC3339),
	}, &mgmtCookies)
	if res.status != http.StatusBadRequest {
		t.Fatalf("expected 400 for equal-timestamp transition, got %d (%s)", res.status, res.body)
	}

	// Valid transition to g2.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/placements/transition", map[string]any{
		"student_id":              student.ID.String(),
		"target_academic_group_id": uuid.UUID(g2.Id).String(),
		"effective_at":            t2.Format(time.RFC3339),
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 progression transition, got %d (%s)", res.status, res.body)
	}

	// Student sees both g1 (historical) and g2 (active) in detail and /persons/me.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/"+g1.Slug+"/roster", nil, &stuCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 historical group roster for student, got %d (%s)", res.status, res.body)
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

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/subjects/"+uuid.UUID(subj.Id).String()+"/map-groups", map[string]any{
		"academic_group_ids": []string{uuid.UUID(g1.Id).String(), uuid.UUID(g2.Id).String()},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 map-groups, got %d (%s)", res.status, res.body)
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
	pSvc := person.NewService(pool, time.UTC)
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
	pSvc := person.NewService(pool, time.UTC)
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

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/subjects/"+uuid.UUID(subj.Id).String()+"/map-groups", map[string]any{
		"academic_group_ids": []string{uuid.UUID(g1.Id).String(), uuid.UUID(g2.Id).String()},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("map-groups: %d (%s)", res.status, res.body)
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
}

func TestBulkPromoteConcludeMapAndRosterExportAPI(t *testing.T) {
	t.Parallel()
	srv, pool := newAcademicTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	adminCookies := signInRole(t, srv.URL, "admin-tok")

	pSvc := person.NewService(pool, time.UTC)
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

func TestLifecycleCloseNowReopenActiveCountsAndWorkspaceSummaryHTTP(t *testing.T) {
	t.Parallel()
	srv, pool := newAcademicTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc := person.NewService(pool, time.UTC)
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

func TestSubjectsCrossCohortVisibilityAndForSessionStartHTTP(t *testing.T) {
	t.Parallel()
	srv, pool := newAcademicTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc := person.NewService(pool, time.UTC)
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
		"title":            "Cross Cohort Design",
		"group_type":       "SPECIAL",
		"subject_id":       subj2.ID,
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

func TestSubBatchesPlacementsAndWorkspaceSummaryHTTP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	srv, pool := newAcademicTestServer(t)

	_, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu")
	if err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc := person.NewService(pool, time.UTC)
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
	if err := pool.QueryRow(ctx, `INSERT INTO teaching_sessions (anchor_id, title, group_type, subject_id, sub_batch_id, instructor_id, started_at, created_at) VALUES ('ws_a1_01', 'A1 Past', 'ACADEMIC', $1, $2, $3, $4, $4) RETURNING id`, subj.ID, uuid.UUID(sbA1.Id), fac.ID, tBetween).Scan(&sA1); err != nil {
		t.Fatalf("insert sA1: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO teaching_sessions (anchor_id, title, group_type, subject_id, sub_batch_id, instructor_id, started_at, created_at) VALUES ('ws_a2_02', 'A2 Pre-Switch', 'ACADEMIC', $1, $2, $3, $4, $4) RETURNING id`, subj.ID, uuid.UUID(sbA2.Id), fac.ID, tBetween).Scan(&sA2Early); err != nil {
		t.Fatalf("insert sA2Early: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO session_groups (session_id, group_type, academic_group_id) VALUES ($1, 'ACADEMIC', $3), ($2, 'ACADEMIC', $3)`, sA1, sA2Early, ag1.ID); err != nil {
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
}

func TestSpecialGroupRosterOverhaulHTTP(t *testing.T) {
	t.Parallel()
	srv, pool := newAcademicTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pSvc := person.NewService(pool, time.UTC)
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
