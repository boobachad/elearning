package api_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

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
	pSvc, svcErr1 := person.NewService(pool, time.UTC)
	if svcErr1 != nil {
		panic(svcErr1)
	}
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

func doMultipartSpreadsheetRequest(t *testing.T, url, filename string, fileBytes []byte, sheetName string, cookies *authCookies, csrfHeaderOverride ...string) (int, http.Header, []byte) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := fw.Write(fileBytes); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if sheetName != "" {
		if err := mw.WriteField("sheet_name", sheetName); err != nil {
			t.Fatalf("WriteField sheet_name: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	req, err := http.NewRequest(http.MethodPost, url, &body)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if cookies != nil {
		if cookies.session != "" {
			req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: cookies.session})
		}
		if cookies.csrf != "" {
			req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: cookies.csrf})
			req.Header.Set(auth.CSRFHeaderName, cookies.csrf)
		}
	}
	if len(csrfHeaderOverride) > 0 {
		req.Header.Set(auth.CSRFHeaderName, csrfHeaderOverride[0])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	respBody, rErr := io.ReadAll(resp.Body)
	cErr := resp.Body.Close()
	if rErr != nil {
		t.Fatalf("read response: %v", rErr)
	}
	if cErr != nil {
		t.Fatalf("close response: %v", cErr)
	}
	return resp.StatusCode, resp.Header, respBody
}

func TestSpreadsheetXLSXParseTemplateDownloadAndRBAC(t *testing.T) {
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
	empFac := "FAC-XLSX-1"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Faculty User", Email: "faculty@example.edu", Roles: []auth.Role{auth.RoleFaculty}, EmployeeID: &empFac,
	}); err != nil {
		t.Fatalf("create faculty: %v", err)
	}
	empGuest := "GST-XLSX-1"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Guest User", Email: "guest@example.edu", Roles: []auth.Role{auth.RoleGuestInstructor}, EmployeeID: &empGuest,
	}); err != nil {
		t.Fatalf("create guest: %v", err)
	}
	enrStu := "ENR-XLSX-1"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Student User", Email: "student@example.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrStu,
	}); err != nil {
		t.Fatalf("create student: %v", err)
	}

	mgmtCookies := signInRole(t, srv.URL, "mgmt-tok")
	facCookies := signInRole(t, srv.URL, "faculty-tok")
	guestCookies := signInRole(t, srv.URL, "guest-tok")
	stuCookies := signInRole(t, srv.URL, "student-tok")

	res := doJSONRequest(t, http.MethodPut, srv.URL+"/api/v1/academic-hierarchy", map[string]any{
		"levels": []map[string]any{
			{"position": 1, "key": "college", "label": "College", "is_required": true},
			{"position": 2, "key": "batch", "label": "Batch", "is_required": true},
		},
	}, &mgmtCookies)
	if res.status != http.StatusOK {
		t.Fatalf("PutAcademicHierarchy: %d (%s)", res.status, res.body)
	}

	// Unauthenticated request (with valid double-submit CSRF token, no session cookie) must receive 401.
	anonCSRFCookies := authCookies{csrf: "anon-csrf-token"}
	stUnauth, _, unauthBody := doMultipartSpreadsheetRequest(t, srv.URL+"/api/v1/imports/spreadsheet/parse", "data.xlsx", []byte("PK\x03\x04"), "", &anonCSRFCookies)
	if stUnauth != http.StatusUnauthorized {
		t.Fatalf("unauthenticated expected 401 on spreadsheet/parse, got %d (%s)", stUnauth, unauthBody)
	}

	// Authenticated request with missing or mismatched CSRF token must receive 403.
	missingCSRFCookies := authCookies{session: mgmtCookies.session}
	stNoCSRF, _, noCSRFBody := doMultipartSpreadsheetRequest(t, srv.URL+"/api/v1/imports/spreadsheet/parse", "data.xlsx", []byte("PK\x03\x04"), "", &missingCSRFCookies)
	if stNoCSRF != http.StatusForbidden {
		t.Fatalf("missing CSRF expected 403 on spreadsheet/parse, got %d (%s)", stNoCSRF, noCSRFBody)
	}
	stBadCSRF, _, badCSRFBody := doMultipartSpreadsheetRequest(t, srv.URL+"/api/v1/imports/spreadsheet/parse", "data.xlsx", []byte("PK\x03\x04"), "", &mgmtCookies, "wrong-csrf-token")
	if stBadCSRF != http.StatusForbidden {
		t.Fatalf("invalid CSRF expected 403 on spreadsheet/parse, got %d (%s)", stBadCSRF, badCSRFBody)
	}

	// FACULTY, GUEST_INSTRUCTOR, STUDENT must receive 403 on /api/v1/imports/spreadsheet/parse.
	for roleName, ck := range map[string]authCookies{
		"FACULTY":          facCookies,
		"GUEST_INSTRUCTOR": guestCookies,
		"STUDENT":          stuCookies,
	} {
		c := ck
		st, _, body := doMultipartSpreadsheetRequest(t, srv.URL+"/api/v1/imports/spreadsheet/parse", "data.xlsx", []byte("PK\x03\x04"), "", &c)
		if st != http.StatusForbidden {
			t.Fatalf("%s expected 403 on spreadsheet/parse, got %d (%s)", roleName, st, body)
		}
	}

	// Unsupported template download format (?format=pdf) must receive 400.
	badFmtReq, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/imports/templates/STUDENT_ONBOARDING/download?format=pdf", nil)
	if err != nil {
		t.Fatalf("NewRequest bad format: %v", err)
	}
	badFmtReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: mgmtCookies.session})
	badFmtResp, err := http.DefaultClient.Do(badFmtReq)
	if err != nil {
		t.Fatalf("GET bad format: %v", err)
	}
	badFmtBody, readBadFmtErr := io.ReadAll(badFmtResp.Body)
	if readBadFmtErr != nil {
		t.Fatalf("read bad format body: %v", readBadFmtErr)
	}
	if closeErr := badFmtResp.Body.Close(); closeErr != nil {
		t.Fatalf("close bad format body: %v", closeErr)
	}
	if badFmtResp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for ?format=pdf, got %d (%s)", badFmtResp.StatusCode, badFmtBody)
	}

	// GET template download ?format=xlsx&tier=college:ENG returns valid .xlsx with @ Text format and omitted college header.
	dlReq, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/imports/templates/STUDENT_ONBOARDING/download?format=xlsx&tier=college:ENG", nil)
	if err != nil {
		t.Fatalf("NewRequest template xlsx: %v", err)
	}
	dlReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: mgmtCookies.session})
	dlResp, err := http.DefaultClient.Do(dlReq)
	if err != nil {
		t.Fatalf("GET template xlsx: %v", err)
	}
	dlBytes, readErr := io.ReadAll(dlResp.Body)
	if readErr != nil {
		t.Fatalf("read template xlsx body: %v", readErr)
	}
	if closeErr := dlResp.Body.Close(); closeErr != nil {
		t.Fatalf("close template xlsx body: %v", closeErr)
	}
	if dlResp.StatusCode != http.StatusOK {
		t.Fatalf("GET template xlsx expected 200, got %d (%s)", dlResp.StatusCode, dlBytes)
	}
	if ct := dlResp.Header.Get("Content-Type"); !strings.Contains(ct, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet") {
		t.Fatalf("unexpected xlsx Content-Type: %q", ct)
	}
	if cd := dlResp.Header.Get("Content-Disposition"); !strings.Contains(cd, "student_onboarding_template.xlsx") {
		t.Fatalf("unexpected xlsx Content-Disposition: %q", cd)
	}
	xlTmpl, err := excelize.OpenReader(bytes.NewReader(dlBytes))
	if err != nil {
		t.Fatalf("open downloaded xlsx template: %v", err)
	}
	tmplRows, err := xlTmpl.GetRows("Sheet1")
	if closeErr := xlTmpl.Close(); closeErr != nil {
		t.Fatalf("close downloaded xlsx template: %v", closeErr)
	}
	if err != nil || len(tmplRows) == 0 || strings.Contains(strings.Join(tmplRows[0], ","), "college") {
		t.Fatalf("unexpected xlsx template rows: %+v err=%v", tmplRows, err)
	}

	// Non-.xlsx file rejected with 400 INVALID_SPREADSHEET.
	stBad, _, badBody := doMultipartSpreadsheetRequest(t, srv.URL+"/api/v1/imports/spreadsheet/parse", "bad.xls", []byte("not-xlsx"), "", &mgmtCookies)
	if stBad != http.StatusBadRequest {
		t.Fatalf("expected 400 INVALID_SPREADSHEET, got %d (%s)", stBad, badBody)
	}
	badErr := decodeJSON[api.ErrorResponse](t, badBody)
	if badErr.Code != csvimport.ErrCodeInvalidSpreadsheet {
		t.Fatalf("expected INVALID_SPREADSHEET, got %+v", badErr)
	}

	// Oversized upload (> 5 MiB + 256 KiB) rejected by MaxBytesReader with 400 CSV_LIMIT_EXCEEDED.
	tooBig := append([]byte("PK\x03\x04"), make([]byte, 5*1024*1024+300*1024)...)
	stBig, _, bigBody := doMultipartSpreadsheetRequest(t, srv.URL+"/api/v1/imports/spreadsheet/parse", "huge.xlsx", tooBig, "", &mgmtCookies)
	if stBig != http.StatusBadRequest {
		t.Fatalf("expected 400 CSV_LIMIT_EXCEEDED for oversized upload, got %d (%s)", stBig, bigBody)
	}
	bigErr := decodeJSON[api.ErrorResponse](t, bigBody)
	if bigErr.Code != csvimport.ErrCodeCSVLimitExceeded {
		t.Fatalf("expected CSV_LIMIT_EXCEEDED, got %+v", bigErr)
	}

	// Multi-sheet workbook -> 400 AMBIGUOUS_WORKBOOK_SHEETS with details.sheet_names -> re-submit with sheet_name -> 200 & execute!
	now := time.Now().UTC()
	today := now.Format("2006-01-02")
	todayPureDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	startedAtTime := time.Date(now.Year(), now.Month(), now.Day(), 9, 0, 0, 0, time.UTC)
	wb := excelize.NewFile()
	for _, step := range []struct {
		label string
		err   error
	}{
		{"SetSheetName", wb.SetSheetName("Sheet1", "SheetA")},
		{"SheetA A1", wb.SetCellValue("SheetA", "A1", "other")},
		{"SheetA A2", wb.SetCellValue("SheetA", "A2", "ignored")},
	} {
		if step.err != nil {
			t.Fatalf("%s: %v", step.label, step.err)
		}
	}
	if _, sheetErr := wb.NewSheet("Roster"); sheetErr != nil {
		t.Fatalf("NewSheet Roster: %v", sheetErr)
	}
	dateSt, stErr := wb.NewStyle(&excelize.Style{NumFmt: 14})
	if stErr != nil {
		t.Fatalf("NewStyle: %v", stErr)
	}
	dtSt, dtStErr := wb.NewStyle(&excelize.Style{NumFmt: 22})
	if dtStErr != nil {
		t.Fatalf("NewStyle dt: %v", dtStErr)
	}
	for _, step := range []struct {
		label string
		err   error
	}{
		{"Roster A1", wb.SetCellValue("Roster", "A1", "name")},
		{"Roster B1", wb.SetCellValue("Roster", "B1", "email")},
		{"Roster C1", wb.SetCellValue("Roster", "C1", "enrollment_number")},
		{"Roster D1", wb.SetCellValue("Roster", "D1", "college")},
		{"Roster E1", wb.SetCellValue("Roster", "E1", "batch")},
		{"Roster F1", wb.SetCellValue("Roster", "F1", "effective_from")},
		{"Roster G1", wb.SetCellValue("Roster", "G1", "started_at")},
		{"Roster A2", wb.SetCellStr("Roster", "A2", "Riya Excel")},
		{"Roster B2", wb.SetCellStr("Roster", "B2", "riya.xlsx@example.edu")},
		{"Roster C2", wb.SetCellStr("Roster", "C2", "2603031050001")},
		{"Roster D2", wb.SetCellStr("Roster", "D2", "ENG")},
		{"Roster E2", wb.SetCellStr("Roster", "E2", "2026")},
		{"Roster F2", wb.SetCellValue("Roster", "F2", todayPureDate)},
		{"Roster F2 style", wb.SetCellStyle("Roster", "F2", "F2", dateSt)},
		{"Roster G2", wb.SetCellValue("Roster", "G2", startedAtTime)},
		{"Roster G2 style", wb.SetCellStyle("Roster", "G2", "G2", dtSt)},
	} {
		if step.err != nil {
			t.Fatalf("%s: %v", step.label, step.err)
		}
	}
	wbBuf, wbErr := wb.WriteToBuffer()
	if wbErr != nil {
		t.Fatalf("WriteToBuffer: %v", wbErr)
	}
	if closeErr := wb.Close(); closeErr != nil {
		t.Fatalf("wb.Close: %v", closeErr)
	}

	stAmb, _, ambBody := doMultipartSpreadsheetRequest(t, srv.URL+"/api/v1/imports/spreadsheet/parse", "roster.xlsx", wbBuf.Bytes(), "", &mgmtCookies)
	if stAmb != http.StatusBadRequest {
		t.Fatalf("expected 400 AMBIGUOUS_WORKBOOK_SHEETS, got %d (%s)", stAmb, ambBody)
	}
	ambErr := decodeJSON[api.ErrorResponse](t, ambBody)
	if ambErr.Code != csvimport.ErrCodeAmbiguousWorkbookSheets || ambErr.Details == nil {
		t.Fatalf("expected AMBIGUOUS_WORKBOOK_SHEETS with details, got %+v", ambErr)
	}
	rawNames, ok := (*ambErr.Details)["sheet_names"].([]any)
	if !ok || len(rawNames) != 2 {
		t.Fatalf("expected details.sheet_names with 2 sheets, got %+v", ambErr.Details)
	}

	stOK, _, okBody := doMultipartSpreadsheetRequest(t, srv.URL+"/api/v1/imports/spreadsheet/parse", "roster.xlsx", wbBuf.Bytes(), "Roster", &mgmtCookies)
	if stOK != http.StatusOK {
		t.Fatalf("expected 200 parsing Roster sheet, got %d (%s)", stOK, okBody)
	}
	parsed := decodeJSON[api.ParseSpreadsheetResponse](t, okBody)
	if parsed.SelectedSheet != "Roster" || !strings.Contains(parsed.CsvText, "2603031050001") || !strings.Contains(parsed.CsvText, today) {
		t.Fatalf("unexpected ParseSpreadsheetResponse: %+v", parsed)
	}

	// Feed returned csv_text directly into ExecuteImport.
	execRes := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/imports/execute", map[string]any{
		"operation":                  "STUDENT_ONBOARDING",
		"csv_text":                   parsed.CsvText,
		"confirm_auto_create_groups": true,
	}, &mgmtCookies)
	if execRes.status != http.StatusOK {
		t.Fatalf("ExecuteImport from parsed xlsx expected 200, got %d (%s)", execRes.status, execRes.body)
	}
	execBody := decodeJSON[api.ImportExecuteResponse](t, execRes.body)
	if execBody.SucceededRows != 1 || execBody.FailedRows != 0 {
		t.Fatalf("expected 1 succeeded from xlsx, got %+v", execBody)
	}
}
