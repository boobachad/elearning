package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/api"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/csvimport"
	"github.com/boobachad/elearning/internal/person"
)

func TestCSVImportsHTTPMiddlewareRBACAndEndToEndFlow(t *testing.T) {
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
	empFac := "FAC-IMP-1"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Faculty User", Email: "faculty@example.edu", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &empFac,
	}); err != nil {
		t.Fatalf("create faculty: %v", err)
	}
	empGuest := "GST-IMP-1"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Guest User", Email: "guest@example.edu", Roles: []auth.Role{auth.RoleGuestInstructor}, EmployeeID: &empGuest,
	}); err != nil {
		t.Fatalf("create guest: %v", err)
	}
	enrStu := "ENR-IMP-1"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student User", Email: "student@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrStu,
	}); err != nil {
		t.Fatalf("create student: %v", err)
	}

	adminCookies := signInRole(t, srv.URL, "admin-tok")
	mgmtCookies := signInRole(t, srv.URL, "mgmt-tok")
	facCookies := signInRole(t, srv.URL, "faculty-tok")
	guestCookies := signInRole(t, srv.URL, "guest-tok")
	stuCookies := signInRole(t, srv.URL, "student-tok")

	// Configure hierarchy first.
	res := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "college", "label": "College", "is_required": true},
			{"position": 2, "key": "batch", "label": "Batch", "is_required": true},
		},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("PutAcademicHierarchy failed: %d (%s)", res.status, res.body)
	}

	// FACULTY, GUEST_INSTRUCTOR, STUDENT must get 403 on all /api/v1/imports/* endpoints.
	for name, ck := range map[string]authCookies{
		"FACULTY":          facCookies,
		"GUEST_INSTRUCTOR": guestCookies,
		"STUDENT":          stuCookies,
	} {
		c := ck
		r1 := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/imports/templates", nil, &c)
		if r1.status != http.StatusForbidden {
			t.Fatalf("%s GET templates expected 403, got %d", name, r1.status)
		}
		r2 := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/imports/templates/STUDENT_ONBOARDING/download", nil, &c)
		if r2.status != http.StatusForbidden {
			t.Fatalf("%s GET template download expected 403, got %d", name, r2.status)
		}
		r3 := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/preflight", map[string]any{
			"operation": "STUDENT_ONBOARDING",
			"csv_text":  "x",
		}, &c)
		if r3.status != http.StatusForbidden {
			t.Fatalf("%s POST preflight expected 403, got %d", name, r3.status)
		}
		r4 := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/execute", map[string]any{
			"operation":                  "STUDENT_ONBOARDING",
			"csv_text":                   "x",
			"confirm_auto_create_groups": true,
		}, &c)
		if r4.status != http.StatusForbidden {
			t.Fatalf("%s POST execute expected 403, got %d", name, r4.status)
		}
	}

	// MANAGEMENT lists all 9 templates and downloads BOM-prefixed CSV template.
	listRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/imports/templates", nil, &mgmtCookies)
	if listRes.status != http.StatusOK {
		t.Fatalf("ListImportTemplates expected 200, got %d (%s)", listRes.status, listRes.body)
	}
	listBody := decodeJSON[api.ImportTemplateListResponse](t, listRes.body)
	if len(listBody.Items) != 9 {
		t.Fatalf("expected 9 import templates, got %d", len(listBody.Items))
	}

	dlRes := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/imports/templates/STUDENT_ONBOARDING/download", nil, &mgmtCookies)
	if dlRes.status != http.StatusOK {
		t.Fatalf("DownloadImportTemplate expected 200, got %d (%s)", dlRes.status, dlRes.body)
	}
	if !strings.HasPrefix(string(dlRes.body), csvimport.UTF8BOM) {
		t.Fatalf("expected UTF-8 BOM in downloaded template")
	}

	// Preflight -> unconfirmed 409 -> confirmed 200 with auto-created group + formula-safe error CSV.
	today := time.Now().UTC().Format("2006-01-02")
	stuCSV := strings.Join([]string{
		"name,email,phone,enrollment_number,college,batch,started_at,effective_from,effective_to",
		"Riya Rao,riya@example.edu,,ENR-CSV-1,ENG,2026,2026-07-01T09:00:00Z," + today + ",",
		"=1+1,riya@example.edu,,ENR-CSV-2,ENG,2026,2026-07-01T09:00:00Z," + today + ",",
	}, "\n")

	preRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/preflight", map[string]any{
		"operation": "STUDENT_ONBOARDING",
		"csv_text":  stuCSV,
	}, &mgmtCookies)
	if preRes.status != http.StatusOK {
		t.Fatalf("PreflightImport expected 200, got %d (%s)", preRes.status, preRes.body)
	}
	preBody := decodeJSON[api.ImportPreflightResponse](t, preRes.body)
	if preBody.ValidRows != 1 || preBody.InvalidRows != 1 || len(preBody.AutoCreateGroups) != 1 {
		t.Fatalf("unexpected preflight response: %+v", preBody)
	}

	unconfirmedRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/execute", map[string]any{
		"operation":                  "STUDENT_ONBOARDING",
		"csv_text":                   stuCSV,
		"confirm_auto_create_groups": false,
	}, &mgmtCookies)
	if unconfirmedRes.status != http.StatusConflict {
		t.Fatalf("expected 409 AUTO_CREATE_CONFIRMATION_REQUIRED, got %d (%s)", unconfirmedRes.status, unconfirmedRes.body)
	}

	execRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/execute", map[string]any{
		"operation":                  "STUDENT_ONBOARDING",
		"csv_text":                   stuCSV,
		"confirm_auto_create_groups": true,
	}, &mgmtCookies)
	if execRes.status != http.StatusOK {
		t.Fatalf("ExecuteImport expected 200, got %d (%s)", execRes.status, execRes.body)
	}
	execBody := decodeJSON[api.ImportExecuteResponse](t, execRes.body)
	if execBody.SucceededRows != 1 || execBody.FailedRows != 1 || len(execBody.CreatedGroups) != 1 {
		t.Fatalf("unexpected execute response: %+v", execBody)
	}
	if execBody.ErrorCsv == nil || !strings.Contains(*execBody.ErrorCsv, "'=1+1") {
		t.Fatalf("expected formula-sanitized error_csv, got %v", execBody.ErrorCsv)
	}

	// ADMIN uses created group ID for SUBJECT_CONTEXT_ASSIGNMENT.
	groupID := execBody.CreatedGroups[0].Id
	subjRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/execute", map[string]any{
		"operation":                  "SUBJECT_CONTEXT_ASSIGNMENT",
		"csv_text":                   "subject_code,subject_name\nCS401,Distributed Systems\n",
		"academic_group_ids":         []string{groupID.String()},
		"confirm_auto_create_groups": false,
	}, &adminCookies)
	if subjRes.status != http.StatusOK {
		t.Fatalf("SUBJECT_CONTEXT_ASSIGNMENT expected 200, got %d (%s)", subjRes.status, subjRes.body)
	}
	subjBody := decodeJSON[api.ImportExecuteResponse](t, subjRes.body)
	if subjBody.SucceededRows != 1 || subjBody.FailedRows != 0 {
		t.Fatalf("expected 1 subject mapped, got %+v", subjBody)
	}

	// ?tier= trimmed template download omits pinned tier headers.
	trimmedDL := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/imports/templates/STUDENT_ONBOARDING/download?tier=college:ENG", nil, &mgmtCookies)
	if trimmedDL.status != http.StatusOK {
		t.Fatalf("DownloadImportTemplate with ?tier= expected 200, got %d (%s)", trimmedDL.status, trimmedDL.body)
	}
	trimmedHeader := strings.TrimSpace(csvimport.StripBOM(string(trimmedDL.body)))
	if strings.Contains(trimmedHeader, "college") || !strings.Contains(trimmedHeader, "batch") {
		t.Fatalf("expected pinned 'college' omitted and 'batch' retained, got %q", trimmedHeader)
	}

	// Preflight + Execute with column_mapping, defaults.default_tiers, and skip_already_onboarded=true.
	skipRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/execute", map[string]any{
		"operation":                  "STUDENT_ONBOARDING",
		"csv_text":                   "Student Name,email,Roll No,extra_col\nRiya Rao,riya@example.edu,ENR-CSV-1,ignored\n",
		"confirm_auto_create_groups": false,
		"skip_already_onboarded":     true,
		"column_mapping": map[string]string{
			"Student Name": "name",
			"Roll No":      "enrollment_number",
		},
		"defaults": map[string]any{
			"default_tiers": map[string]any{
				"college": "ENG",
				"batch":   "2026",
			},
		},
	}, &mgmtCookies)
	if skipRes.status != http.StatusOK {
		t.Fatalf("ExecuteImport with skip_already_onboarded expected 200, got %d (%s)", skipRes.status, skipRes.body)
	}
	skipBody := decodeJSON[api.ImportExecuteResponse](t, skipRes.body)
	if skipBody.SkippedExistingRows != 1 || skipBody.SucceededRows != 0 || skipBody.FailedRows != 0 || skipBody.ErrorCsv != nil {
		t.Fatalf("expected 1 skipped_existing, got %+v", skipBody)
	}
	if len(skipBody.IgnoredColumns) != 1 || skipBody.IgnoredColumns[0] != "extra_col" {
		t.Fatalf("expected ignored_columns=[extra_col], got %+v", skipBody.IgnoredColumns)
	}

	// STUDENT_CONCLUDE end-to-end via HTTP API.
	concludeEffAt := time.Now().UTC().Add(1 * time.Hour).Format(time.RFC3339)
	concludePre := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/preflight", map[string]any{
		"operation": "STUDENT_CONCLUDE",
		"csv_text":  "enrollment_number,email,effective_at\nENR-CSV-1,riya@example.edu," + concludeEffAt + "\n",
	}, &mgmtCookies)
	if concludePre.status != http.StatusOK {
		t.Fatalf("Preflight STUDENT_CONCLUDE expected 200, got %d (%s)", concludePre.status, concludePre.body)
	}
	concludePreBody := decodeJSON[api.ImportPreflightResponse](t, concludePre.body)
	if concludePreBody.ValidRows != 1 || concludePreBody.InvalidRows != 0 {
		t.Fatalf("expected 1 valid conclude row, got %+v", concludePreBody)
	}

	concludeExec := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/execute", map[string]any{
		"operation":                  "STUDENT_CONCLUDE",
		"csv_text":                   "enrollment_number,email,effective_at\nENR-CSV-1,riya@example.edu," + concludeEffAt + "\n",
		"confirm_auto_create_groups": false,
	}, &mgmtCookies)
	if concludeExec.status != http.StatusOK {
		t.Fatalf("Execute STUDENT_CONCLUDE expected 200, got %d (%s)", concludeExec.status, concludeExec.body)
	}
	concludeExecBody := decodeJSON[api.ImportExecuteResponse](t, concludeExec.body)
	if concludeExecBody.SucceededRows != 1 || concludeExecBody.FailedRows != 0 {
		t.Fatalf("expected 1 concluded row, got %+v", concludeExecBody)
	}

	// Dual-mode SUBJECT_CONTEXT_ASSIGNMENT over HTTP:
	// Empty academic_group_ids without tier or group_anchor_id columns -> 400 BAD_REQUEST.
	badSubjRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/preflight", map[string]any{
		"operation": "SUBJECT_CONTEXT_ASSIGNMENT",
		"csv_text":  "subject_code,subject_name\nCS501,Compilers\n",
	}, &adminCookies)
	if badSubjRes.status != http.StatusBadRequest {
		t.Fatalf("expected 400 BAD_REQUEST for ambiguous SUBJECT_CONTEXT_ASSIGNMENT, got %d (%s)", badSubjRes.status, badSubjRes.body)
	}

	// Inline Curriculum Mode with tier columns -> 200 OK.
	inlineSubjRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/execute", map[string]any{
		"operation":                  "SUBJECT_CONTEXT_ASSIGNMENT",
		"csv_text":                   "subject_code,subject_name,college,batch\nCS501,Compilers,ENG,2026\n",
		"confirm_auto_create_groups": false,
	}, &adminCookies)
	if inlineSubjRes.status != http.StatusOK {
		t.Fatalf("expected 200 OK for inline SUBJECT_CONTEXT_ASSIGNMENT, got %d (%s)", inlineSubjRes.status, inlineSubjRes.body)
	}
	inlineSubjBody := decodeJSON[api.ImportExecuteResponse](t, inlineSubjRes.body)
	if inlineSubjBody.SucceededRows != 1 || inlineSubjBody.FailedRows != 0 {
		t.Fatalf("expected 1 succeeded inline subject, got %+v", inlineSubjBody)
	}

	// DB drift between Preflight and Execute is caught by stateless Stage 2 re-run.
	driftCSV := "name,email,enrollment_number,college,batch\nDrift Student,drift@example.edu,ENR-DRIFT-1,ENG,2026\n"
	driftPre := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/preflight", map[string]any{
		"operation": "STUDENT_ONBOARDING",
		"csv_text":  driftCSV,
	}, &mgmtCookies)
	if driftPre.status != http.StatusOK {
		t.Fatalf("Preflight drift expected 200, got %d (%s)", driftPre.status, driftPre.body)
	}
	if decodeJSON[api.ImportPreflightResponse](t, driftPre.body).ValidRows != 1 {
		t.Fatalf("expected 1 valid row before drift")
	}

	enrDrift := "ENR-DRIFT-CONCURRENT"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Concurrent Drift", Email: "drift@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrDrift,
	}); err != nil {
		t.Fatalf("CreatePerson concurrent drift: %v", err)
	}

	driftExec := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/execute", map[string]any{
		"operation":                  "STUDENT_ONBOARDING",
		"csv_text":                   driftCSV,
		"confirm_auto_create_groups": false,
	}, &mgmtCookies)
	if driftExec.status != http.StatusOK {
		t.Fatalf("Execute drift expected 200, got %d (%s)", driftExec.status, driftExec.body)
	}
	driftExecBody := decodeJSON[api.ImportExecuteResponse](t, driftExec.body)
	if driftExecBody.SucceededRows != 0 || driftExecBody.FailedRows != 1 {
		t.Fatalf("expected 0 succeeded / 1 failed after DB drift, got %+v", driftExecBody)
	}

	// SUB_BATCH_ASSIGNMENT + PROGRESSION cohort_transitions over HTTP API.
	onbSB := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/execute", map[string]any{
		"operation":                       "STUDENT_ONBOARDING",
		"csv_text":                        "name,email,enrollment_number,college,batch,sub_batch,started_at,effective_from\nMaya,maya@example.edu,ENR-HTTP-SB,ENG,2026,A1,2026-07-01T09:00:00Z," + today + "\n",
		"confirm_auto_create_groups":      false,
		"confirm_auto_create_sub_batches": true,
	}, &mgmtCookies)
	if onbSB.status != http.StatusOK {
		t.Fatalf("onboarding with sub_batch expected 200, got %d (%s)", onbSB.status, onbSB.body)
	}

	sbaCSV := "enrollment_number,email,sub_batch,effective_at\nENR-HTTP-SB,,B1,2026-08-01T09:00:00Z\n"
	sbaPre := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/preflight", map[string]any{
		"operation": "SUB_BATCH_ASSIGNMENT",
		"csv_text":  sbaCSV,
	}, &mgmtCookies)
	if sbaPre.status != http.StatusOK {
		t.Fatalf("SUB_BATCH_ASSIGNMENT preflight expected 200, got %d (%s)", sbaPre.status, sbaPre.body)
	}
	sbaPreBody := decodeJSON[api.ImportPreflightResponse](t, sbaPre.body)
	if sbaPreBody.ValidRows != 1 || sbaPreBody.AutoCreateSubBatches == nil || len(*sbaPreBody.AutoCreateSubBatches) != 1 {
		t.Fatalf("expected 1 valid and 1 auto_create_sub_batch, got %+v", sbaPreBody)
	}

	sbaUnconfirmed := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/execute", map[string]any{
		"operation":                       "SUB_BATCH_ASSIGNMENT",
		"csv_text":                        sbaCSV,
		"confirm_auto_create_groups":      false,
		"confirm_auto_create_sub_batches": false,
	}, &mgmtCookies)
	if sbaUnconfirmed.status != http.StatusConflict {
		t.Fatalf("expected 409 when confirm_auto_create_sub_batches is false, got %d (%s)", sbaUnconfirmed.status, sbaUnconfirmed.body)
	}

	sbaConfirmed := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/execute", map[string]any{
		"operation":                       "SUB_BATCH_ASSIGNMENT",
		"csv_text":                        sbaCSV,
		"confirm_auto_create_groups":      false,
		"confirm_auto_create_sub_batches": true,
	}, &mgmtCookies)
	if sbaConfirmed.status != http.StatusOK {
		t.Fatalf("SUB_BATCH_ASSIGNMENT confirmed expected 200, got %d (%s)", sbaConfirmed.status, sbaConfirmed.body)
	}

	progPre := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/preflight", map[string]any{
		"operation": "PROGRESSION",
		"csv_text":  "enrollment_number,email,college,batch,effective_at,effective_from\nENR-HTTP-SB,,ENG,2027,2026-09-01T09:00:00Z," + today + "\n",
	}, &mgmtCookies)
	if progPre.status != http.StatusOK {
		t.Fatalf("PROGRESSION preflight expected 200, got %d (%s)", progPre.status, progPre.body)
	}
	progPreBody := decodeJSON[api.ImportPreflightResponse](t, progPre.body)
	if progPreBody.CohortTransitions == nil || len(*progPreBody.CohortTransitions) != 1 || !(*progPreBody.CohortTransitions)[0].IsIntakeChange {
		t.Fatalf("expected cohort_transitions with is_intake_change=true, got %+v", progPreBody.CohortTransitions)
	}

	_ = academic.LifecycleOpen
}
