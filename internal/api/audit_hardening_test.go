package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/api/idtoken"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/api"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/storage"
	"github.com/boobachad/elearning/web"
)

func TestAuditTrailAcrossAllDomainsReadsNeverAuditedAndRoleIsolation(t *testing.T) {
	t.Parallel()
	srv, pool, _ := newSessionStorageTestServer(t)
	ctx := context.Background()

	admin, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu")
	if err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	personSvc, svcErr1 := person.NewService(pool, time.UTC)
	if svcErr1 != nil {
		panic(svcErr1)
	}
	mgmt, err := personSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name:  "Mgmt One",
		Email: "mgmt@example.edu",
		Roles: []auth.Role{auth.RoleManagement},
	})
	if err != nil {
		t.Fatalf("create management: %v", err)
	}
	empFac := "EMP-AUD-1"
	if _, err := personSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name:       "Fac One",
		Email:      "faculty@example.edu",
		Roles:      []auth.Role{auth.RoleFaculty},
		EmployeeID: &empFac,
	}); err != nil {
		t.Fatalf("create faculty: %v", err)
	}
	empGuest := "EMP-AUD-2"
	guest, err := personSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name:       "Guest One",
		Email:      "guest@example.edu",
		Roles:      []auth.Role{auth.RoleGuestInstructor},
		EmployeeID: &empGuest,
	})
	if err != nil {
		t.Fatalf("create guest: %v", err)
	}
	enrStu := "ENR-AUD-1"
	student, err := personSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name:             "Student One",
		Email:            "student@example.edu",
		Roles:            []auth.Role{auth.RoleStudent},
		EnrollmentNumber: &enrStu,
	})
	if err != nil {
		t.Fatalf("create student: %v", err)
	}

	// Sign in Admin (audits auth.google SUCCESS) + set password + wrong password attempt (audits auth.password.update FAILURE/SUCCESS and auth.login FAILURE).
	res := googleSignIn(t, srv.URL, "admin-tok", false)
	if res.status != http.StatusOK {
		t.Fatalf("admin google sign in: %d (%s)", res.status, res.body)
	}
	adminCookies := extractAuthCookies(t, res.cookies)

	// Set password -> SUCCESS
	res = doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/auth/password", map[string]any{
		"new_password": "correct-horse-battery-staple",
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("put password: %d (%s)", res.status, res.body)
	}

	// Logout -> SUCCESS, then failed password login -> FAILURE, then valid password login -> SUCCESS
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/auth/logout", nil, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("logout: %d (%s)", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/auth/login", map[string]any{
		"email":    "admin@example.edu",
		"password": "wrong-password-1234",
		"force":    false,
	}, nil)
	if res.status != http.StatusUnauthorized {
		t.Fatalf("expected 401 bad login, got %d", res.status)
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/auth/login", map[string]any{
		"email":    "admin@example.edu",
		"password": "correct-horse-battery-staple",
		"force":    false,
	}, nil)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 password login, got %d (%s)", res.status, res.body)
	}
	adminCookies = extractAuthCookies(t, res.cookies)

	// Person mutation: add role + remove role
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/persons/"+admin.ID.String()+"/roles", map[string]any{
		"role": "MANAGEMENT",
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("add role: %d (%s)", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/auth/switch-context", map[string]any{
		"role": "MANAGEMENT",
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("switch context: %d (%s)", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/auth/switch-context", map[string]any{
		"role": "ADMIN",
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("switch back to admin: %d (%s)", res.status, res.body)
	}

	// Academic hierarchy + group + subject + mapping + special group
	res = doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "batch", "label": "Batch", "is_required": true},
		},
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("put hierarchy: %d (%s)", res.status, res.body)
	}

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups", map[string]any{
		"tiers":          map[string]string{"batch": "2026"},
		"effective_from": "2026-01-01",
	}, &adminCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create academic group: %d (%s)", res.status, res.body)
	}
	var ag api.AcademicGroup
	if err := json.Unmarshal(res.body, &ag); err != nil {
		t.Fatalf("decode academic group: %v", err)
	}

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/subjects", map[string]any{
		"subject_code": "CS501",
		"name":         "Distributed Systems",
	}, &adminCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create subject: %d (%s)", res.status, res.body)
	}
	var subj api.Subject
	if err := json.Unmarshal(res.body, &subj); err != nil {
		t.Fatalf("decode subject: %v", err)
	}

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/bulk-map-subjects", map[string]any{
		"subject_ids":        []uuid.UUID{subj.Id},
		"academic_group_ids": []uuid.UUID{ag.Id},
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("bulk map subject: %d (%s)", res.status, res.body)
	}

	// CSV Import execute -> csv_import.execute; preflight -> NOT audited
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/preflight", map[string]any{
		"operation": "SUBJECT_CONTEXT_ASSIGNMENT",
		"csv_text":  "subject_code,subject_name\nCS502,Compilers",
		"academic_group_ids": []uuid.UUID{
			ag.Id,
		},
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("preflight csv: %d (%s)", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/execute", map[string]any{
		"operation":                  "SUBJECT_CONTEXT_ASSIGNMENT",
		"csv_text":                   "subject_code,subject_name\nCS502,Compilers",
		"academic_group_ids":         []uuid.UUID{ag.Id},
		"confirm_auto_create_groups": false,
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("execute csv: %d (%s)", res.status, res.body)
	}

	// Faculty session + block + section + presign + complete + file delete + end session
	res = googleSignIn(t, srv.URL, "faculty-tok", false)
	if res.status != http.StatusOK {
		t.Fatalf("faculty sign in: %d (%s)", res.status, res.body)
	}
	facultyCookies := extractAuthCookies(t, res.cookies)

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions", map[string]any{
		"title":              "Consensus Lecture",
		"group_type":         "ACADEMIC",
		"subject_id":         subj.Id,
		"academic_group_ids": []uuid.UUID{ag.Id},
	}, &facultyCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create session: %d (%s)", res.status, res.body)
	}
	var sess api.TeachingSessionDetail
	if err := json.Unmarshal(res.body, &sess); err != nil {
		t.Fatalf("decode session: %v", err)
	}

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions/"+sess.Slug+"/blocks", map[string]any{
		"content": "## Raft Consensus",
	}, &facultyCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create block: %d (%s)", res.status, res.body)
	}

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions/"+sess.Slug+"/sections", map[string]any{
		"name": "Slides",
	}, &facultyCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create section: %d (%s)", res.status, res.body)
	}
	var sec api.MaterialSection
	if err := json.Unmarshal(res.body, &sec); err != nil {
		t.Fatalf("decode section: %v", err)
	}

	pdfBytes := []byte("%PDF-1.4\n%audit-test\n")
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/files/presign", map[string]any{
		"session_id":          sess.Id,
		"material_section_id": sec.Id,
		"filename":            "raft.pdf",
		"content_type":        "application/pdf",
		"size_bytes":          len(pdfBytes),
		"sha256_hex":          apiSHA256Hex(pdfBytes),
	}, &facultyCookies)
	if res.status != http.StatusOK {
		t.Fatalf("presign upload: %d (%s)", res.status, res.body)
	}
	var presigned api.PresignUploadResponse
	if err := json.Unmarshal(res.body, &presigned); err != nil {
		t.Fatalf("decode presign: %v", err)
	}
	apiPutPresigned(t, presigned.UploadUrl, pdfBytes, "application/pdf")

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/files/complete", map[string]any{
		"file_id": presigned.FileId,
	}, &facultyCookies)
	if res.status != http.StatusOK {
		t.Fatalf("complete upload: %d (%s)", res.status, res.body)
	}

	// Verify role isolation: FACULTY and STUDENT get 403 on GET /api/v1/audit-logs.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/audit-logs", nil, &facultyCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 for FACULTY on /audit-logs, got %d (%s)", res.status, res.body)
	}

	res = googleSignIn(t, srv.URL, "student-tok", false)
	if res.status != http.StatusOK {
		t.Fatalf("student sign in: %d (%s)", res.status, res.body)
	}
	studentCookies := extractAuthCookies(t, res.cookies)
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/audit-logs", nil, &studentCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 for STUDENT on /audit-logs, got %d (%s)", res.status, res.body)
	}

	// Also verify GUEST_INSTRUCTOR gets 403 on GET /api/v1/audit-logs.
	if _, err := pool.Exec(ctx, `UPDATE persons SET password_hash = $2 WHERE id = $1`, guest.ID, func() string {
		h, hErr := auth.HashPassword("guest-password-1234")
		if hErr != nil {
			t.Fatalf("hash guest pw: %v", hErr)
		}
		return h
	}()); err != nil {
		t.Fatalf("set guest pw: %v", err)
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/auth/login", map[string]any{
		"email":    "guest@example.edu",
		"password": "guest-password-1234",
		"force":    false,
	}, nil)
	if res.status != http.StatusOK {
		t.Fatalf("guest login: %d (%s)", res.status, res.body)
	}
	guestCookies := extractAuthCookies(t, res.cookies)
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/audit-logs", nil, &guestCookies)
	if res.status != http.StatusForbidden {
		t.Fatalf("expected 403 for GUEST_INSTRUCTOR on /audit-logs, got %d (%s)", res.status, res.body)
	}

	// Verify MANAGEMENT can read /api/v1/audit-logs (200 OK).
	if _, err := pool.Exec(ctx, `UPDATE persons SET password_hash = $2 WHERE id = $1`, mgmt.ID, func() string {
		h, hErr := auth.HashPassword("mgmt-password-1234")
		if hErr != nil {
			t.Fatalf("hash mgmt pw: %v", hErr)
		}
		return h
	}()); err != nil {
		t.Fatalf("set mgmt pw: %v", err)
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/auth/login", map[string]any{
		"email":    "mgmt@example.edu",
		"password": "mgmt-password-1234",
		"force":    false,
	}, nil)
	if res.status != http.StatusOK {
		t.Fatalf("mgmt login: %d (%s)", res.status, res.body)
	}
	mgmtCookies := extractAuthCookies(t, res.cookies)
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/audit-logs?limit=200", nil, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200 for MANAGEMENT on /audit-logs, got %d (%s)", res.status, res.body)
	}

	// Count audit logs BEFORE executing read endpoints.
	var countBeforeReads int64
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs`).Scan(&countBeforeReads); err != nil {
		t.Fatalf("count audit_logs before reads: %v", err)
	}

	readPaths := []string{
		"/health/live",
		"/health/ready",
		"/api/v1/persons/me",
		"/api/v1/people",
		"/api/v1/persons/" + student.ID.String(),
		"/api/v1/academic-hierarchy",
		"/api/v1/academic-groups",
		"/api/v1/academic-groups/" + ag.Slug,
		"/api/v1/special-groups",
		"/api/v1/subjects",
		"/api/v1/sessions",
		"/api/v1/sessions/" + sess.Slug,
		"/api/v1/files/" + presigned.FileId.String() + "/download",
		"/api/v1/imports/templates",
		"/api/v1/audit-logs",
	}
	for _, p := range readPaths {
		rRes := doJSONRequest(t, http.MethodGet, srv.URL+p, nil, &adminCookies)
		if rRes.status != http.StatusOK {
			t.Fatalf("read %s failed with %d (%s)", p, rRes.status, rRes.body)
		}
	}

	var countAfterReads int64
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_logs`).Scan(&countAfterReads); err != nil {
		t.Fatalf("count audit_logs after reads: %v", err)
	}
	if countAfterReads != countBeforeReads {
		t.Fatalf("read endpoints must emit 0 audit_logs rows: before=%d after=%d", countBeforeReads, countAfterReads)
	}

	// Verify all expected operations were recorded and preflight was NOT recorded.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/audit-logs?limit=200", nil, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("admin list audit logs: %d (%s)", res.status, res.body)
	}
	var auditList api.AuditLogListResponse
	if err := json.Unmarshal(res.body, &auditList); err != nil {
		t.Fatalf("decode audit list: %v", err)
	}

	seenOps := make(map[string]bool)
	for _, item := range auditList.Items {
		seenOps[item.Operation] = true
		if item.Operation == "csv_import.preflight" {
			t.Fatalf("preflight must not be audited")
		}
		if item.RequestId == "" {
			t.Fatalf("expected non-empty request_id on audit log %s", item.Operation)
		}
	}

	requiredOps := []string{
		"auth.google",
		"auth.password.update",
		"auth.logout",
		"auth.login",
		"person.roles.add",
		"auth.switch_context",
		"academic_hierarchy.manage",
		"academic_group.create",
		"subject.create",
		"subject.bulk_context_assignment.add",
		"csv_import.execute",
		"session.create",
		"session.blocks.create",
		"session.materials.section.create",
		"session.materials.file.presign",
		"session.materials.file.complete",
	}
	for _, op := range requiredOps {
		if !seenOps[op] {
			t.Fatalf("expected audit log operation %q to be recorded; seen=%v", op, seenOps)
		}
	}

	// Verify failure audit filter & operation prefix filter via HTTP.
	failRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/audit-logs?outcome=FAILURE&operation=auth.login", nil, &adminCookies)
	if failRes.status != http.StatusOK {
		t.Fatalf("filter failed auth.login: %d (%s)", failRes.status, failRes.body)
	}
	var failList api.AuditLogListResponse
	if err := json.Unmarshal(failRes.body, &failList); err != nil {
		t.Fatalf("decode failure filter list: %v", err)
	}
	if failList.Total != 1 || failList.Items[0].Outcome != api.AuditOutcomeFAILURE {
		t.Fatalf("expected 1 FAILURE auth.login row, got %+v", failList)
	}

	// Verify DB append-only trigger blocks UPDATE/DELETE even on API-written rows.
	_, trigErr := pool.Exec(ctx, `DELETE FROM audit_logs`)
	var pgErr *pgconn.PgError
	if trigErr == nil || !errors.As(trigErr, &pgErr) || !strings.Contains(pgErr.Message, "append-only") {
		t.Fatalf("expected append-only trigger error on DELETE audit_logs, got %v", trigErr)
	}
}

func TestCanonicalAnchorSlugParityAfterTitleAndNameRenames(t *testing.T) {
	t.Parallel()
	srv, pool, _ := newSessionStorageTestServer(t)
	ctx := context.Background()

	if _, err := person.BootstrapAdmin(ctx, pool, "Root Admin", "admin@example.edu"); err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	res := googleSignIn(t, srv.URL, "admin-tok", false)
	if res.status != http.StatusOK {
		t.Fatalf("admin sign in: %d", res.status)
	}
	adminCookies := extractAuthCookies(t, res.cookies)

	// Setup hierarchy + academic group + special group + subject + session.
	res = doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "branch", "label": "Branch", "is_required": true},
			{"position": 2, "key": "batch", "label": "Batch", "is_required": true},
		},
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("put hierarchy: %d", res.status)
	}

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups", map[string]any{
		"tiers":          map[string]string{"branch": "CSE", "batch": "2026"},
		"effective_from": "2026-01-01",
	}, &adminCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create academic group: %d", res.status)
	}
	var ag api.AcademicGroup
	if err := json.Unmarshal(res.body, &ag); err != nil {
		t.Fatalf("decode ag: %v", err)
	}

	// Academic group lookup with arbitrary stale prefix + trailing 8-char anchor_id resolves.
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/old-renamed-prefix-"+ag.AnchorId, nil, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected stale academic group slug with anchor_id to resolve, got %d (%s)", res.status, res.body)
	}
	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/academic-groups/stale-tier-"+ag.AnchorId+"/roster", nil, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected stale academic group roster slug to resolve, got %d (%s)", res.status, res.body)
	}

	// Special group rename still resolves via old slug-{anchor_id}.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/special-groups", map[string]any{
		"name":           "Original Robotics Club",
		"effective_from": "2026-01-01",
	}, &adminCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create special group: %d (%s)", res.status, res.body)
	}
	var sg api.SpecialGroup
	if err := json.Unmarshal(res.body, &sg); err != nil {
		t.Fatalf("decode sg: %v", err)
	}
	oldSGSlug := sg.Slug

	res = doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/special-groups/"+oldSGSlug, map[string]any{
		"name": "AI & Autonomous Systems Lab",
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("rename special group: %d (%s)", res.status, res.body)
	}

	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/special-groups/"+oldSGSlug, nil, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected old special group slug %q to resolve after rename, got %d (%s)", oldSGSlug, res.status, res.body)
	}
	var sgDetail api.SpecialGroupDetail
	if err := json.Unmarshal(res.body, &sgDetail); err != nil {
		t.Fatalf("decode sg detail: %v", err)
	}
	if sgDetail.Name != "AI & Autonomous Systems Lab" || sgDetail.AnchorId != sg.AnchorId {
		t.Fatalf("unexpected special group detail: %+v", sgDetail)
	}

	// Session rename still resolves via old slug-{anchor_id}.
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/subjects", map[string]any{
		"subject_code": "CS601",
		"name":         "Compilers",
	}, &adminCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create subject: %d", res.status)
	}
	var subj api.Subject
	if err := json.Unmarshal(res.body, &subj); err != nil {
		t.Fatalf("decode subject: %v", err)
	}
	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/academic-groups/bulk-map-subjects", map[string]any{
		"subject_ids":        []uuid.UUID{subj.Id},
		"academic_group_ids": []uuid.UUID{ag.Id},
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("bulk map subject: %d", res.status)
	}

	res = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/sessions", map[string]any{
		"title":              "Original Lexer Session",
		"group_type":         "ACADEMIC",
		"subject_id":         subj.Id,
		"academic_group_ids": []uuid.UUID{ag.Id},
	}, &adminCookies)
	if res.status != http.StatusCreated {
		t.Fatalf("create session: %d (%s)", res.status, res.body)
	}
	var sess api.TeachingSessionDetail
	if err := json.Unmarshal(res.body, &sess); err != nil {
		t.Fatalf("decode session: %v", err)
	}
	oldSessSlug := sess.Slug

	res = doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/sessions/"+oldSessSlug, map[string]any{
		"title": "Renamed Parser Deep Dive",
	}, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("rename session: %d (%s)", res.status, res.body)
	}

	res = doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/sessions/"+oldSessSlug, nil, &adminCookies)
	if res.status != http.StatusOK {
		t.Fatalf("expected old session slug %q to resolve after title rename, got %d (%s)", oldSessSlug, res.status, res.body)
	}
	var resolvedSess api.TeachingSessionDetail
	if err := json.Unmarshal(res.body, &resolvedSess); err != nil {
		t.Fatalf("decode resolved session: %v", err)
	}
	if resolvedSess.Title != "Renamed Parser Deep Dive" || resolvedSess.Slug == oldSessSlug || resolvedSess.AnchorId != sess.AnchorId {
		t.Fatalf("unexpected resolved session after rename: %+v", resolvedSess)
	}
}

func TestRouterRateLimitingAndSlogRedaction(t *testing.T) {
	t.Parallel()
	pool := pgtest.NewPool(t)
	ctx := context.Background()

	admin, err := person.BootstrapAdmin(ctx, pool, "Rate Admin", "rate-admin@example.edu")
	if err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pwHash, err := auth.HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE persons SET password_hash = $2 WHERE id = $1`, admin.ID, pwHash); err != nil {
		t.Fatalf("set password: %v", err)
	}

	var logBuf bytes.Buffer
	rawLogger := slog.New(slog.NewJSONHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	authSvc := auth.NewService(pool, auth.Config{GoogleClientID: "test-google-client"})
	authSvc.ValidateIDToken = func(_ context.Context, _ string, _ string) (*idtoken.Payload, error) {
		return nil, errors.New("invalid token from https://oauth2.googleapis.com/tokeninfo?id_token=super-secret-jwt")
	}

	academicSvc := academic.NewService(pool, time.UTC)
	storageSvc := storage.NewService(pool, nil, "test-bucket")
	router := api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               web.DistFS,
		Logger:              rawLogger,
		InstitutionLocation: time.UTC,
		AuthService:         authSvc,
		PersonService:       mustNewPersonService(t, pool),
		AcademicService:     academicSvc,
		StorageService:      storageSvc,
		SessionService:      mustNewSessionService(t, pool, storageSvc),
		CSVImportService:    mustNewCSVImportService(t, pool, academicSvc),
		RateLimit: api.RateLimitConfig{
			AuthBurst:    3,
			AuthWindow:   time.Minute,
			UploadBurst:  2,
			UploadWindow: time.Minute,
		},
	})
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	// Hit /api/v1/auth/login 3 times (allowed), 4th returns 429 RATE_LIMITED with Retry-After.
	for i := range 3 {
		res := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/auth/login", map[string]any{
			"email":    "rate-admin@example.edu",
			"password": "wrong-password-attempt",
			"force":    false,
		}, nil)
		if res.status != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d (%s)", i+1, res.status, res.body)
		}
	}

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/auth/login", strings.NewReader(`{"email":"rate-admin@example.edu","password":"wrong"}`))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("burst login request: %v", err)
	}
	bodyBytes, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		t.Fatalf("read body: %v", readErr)
	}
	if closeErr := resp.Body.Close(); closeErr != nil {
		t.Fatalf("close body: %v", closeErr)
	}
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 4th auth login burst, got %d (%s)", resp.StatusCode, bodyBytes)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Fatalf("expected Retry-After header on 429 response")
	}
	var errResp api.ErrorResponse
	if err := json.Unmarshal(bodyBytes, &errResp); err != nil || errResp.Code != "RATE_LIMITED" {
		t.Fatalf("expected RATE_LIMITED ErrorResponse, got %s (err=%v)", bodyBytes, err)
	}

	// Hit /api/v1/files/presign 2 times (allowed through rate limiter), 3rd returns 429 RATE_LIMITED.
	for i := range 2 {
		rec := httptest.NewRecorder()
		hReq := httptest.NewRequest(http.MethodPost, "/api/v1/files/presign", strings.NewReader(`{}`))
		hReq.RemoteAddr = "198.51.100.77:54321"
		router.ServeHTTP(rec, hReq)
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("upload attempt %d should not be rate limited yet", i+1)
		}
	}
	rec := httptest.NewRecorder()
	hReq := httptest.NewRequest(http.MethodPost, "/api/v1/files/presign", strings.NewReader(`{}`))
	hReq.RemoteAddr = "198.51.100.77:54321"
	router.ServeHTTP(rec, hReq)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 3rd /api/v1/files/presign burst, got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected Retry-After header on presign 429")
	}

	// Verify router itself wraps rawLogger with RedactingHandler: logged requests,
	// query params, and error details containing secrets are masked without manual wrapping.
	recGet := httptest.NewRecorder()
	qReq := httptest.NewRequest(http.MethodGet, "/health/live?token=secret-query-leak", nil)
	qReq.RemoteAddr = "198.51.100.88:1234"
	router.ServeHTTP(recGet, qReq)
	if recGet.Code != http.StatusOK {
		t.Fatalf("expected 200 on /health/live, got %d (%s)", recGet.Code, recGet.Body.String())
	}

	recErr := httptest.NewRecorder()
	errReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/google?token=secret-url-leak", strings.NewReader(`{"id_token":"super-secret-jwt"}`))
	errReq.Header.Set("Content-Type", "application/json")
	errReq.RemoteAddr = "198.51.100.89:1234"
	router.ServeHTTP(recErr, errReq)

	loggedStr := logBuf.String()
	if !strings.Contains(loggedStr, `"http_request"`) {
		t.Fatalf("expected router to emit http_request logs via rawLogger, got: %s", loggedStr)
	}
	for _, secret := range []string{"wrong-password-attempt", "super-secret-jwt", "secret-url-leak", "secret-query-leak"} {
		if strings.Contains(loggedStr, secret) {
			t.Fatalf("expected %q to be redacted from router logs: %s", secret, loggedStr)
		}
	}
}
