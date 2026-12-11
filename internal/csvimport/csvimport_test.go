package csvimport_test

import (
	"context"
	"encoding/csv"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/csvimport"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func seedHierarchy(t *testing.T, svc *academic.Service) {
	t.Helper()
	_, err := svc.PutHierarchy(context.Background(), []academic.HierarchyLevelInput{
		{Position: 1, Key: "college", Label: "College", IsRequired: true},
		{Position: 2, Key: "specialization", Label: "Specialization", IsRequired: false},
		{Position: 3, Key: "batch", Label: "Batch", IsRequired: true},
		{Position: 4, Key: "semester", Label: "Semester", IsRequired: true},
	})
	if err != nil {
		t.Fatalf("PutHierarchy: %v", err)
	}
}

func TestCSVTemplatesBOMAndHeaderValidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool, time.UTC)
	seedHierarchy(t, acadSvc)
	svc := csvimport.NewService(pool, acadSvc, time.UTC)

	templates, err := svc.ListTemplates(ctx, auth.RoleManagement)
	if err != nil {
		t.Fatalf("ListTemplates: %v", err)
	}
	if len(templates) != 9 {
		t.Fatalf("expected 9 templates, got %d", len(templates))
	}

	for _, tmpl := range templates {
		filename, content, dlErr := svc.DownloadTemplate(ctx, auth.RoleAdmin, tmpl.Operation, nil)
		if dlErr != nil {
			t.Fatalf("DownloadTemplate(%s): %v", tmpl.Operation, dlErr)
		}
		if !strings.HasPrefix(content, csvimport.UTF8BOM) {
			t.Fatalf("%s template missing UTF-8 BOM", tmpl.Operation)
		}
		if !strings.HasSuffix(filename, "_template.csv") {
			t.Fatalf("%s unexpected filename %q", tmpl.Operation, filename)
		}
		stripped := strings.TrimSpace(csvimport.StripBOM(content))
		if stripped != strings.Join(tmpl.Headers, ",") {
			t.Fatalf("%s header mismatch: got %q want %q", tmpl.Operation, stripped, strings.Join(tmpl.Headers, ","))
		}
	}

	// Mismatched headers fail entire upload with 400 INVALID_CSV_HEADERS.
	_, err = svc.Preflight(ctx, auth.RoleAdmin, csvimport.OpStudentOnboarding, "wrong,headers\n1,2\n", nil, csvimport.ImportOptions{})
	if cErr, ok := csvimport.AsError(err); !ok || cErr.Code != csvimport.ErrCodeInvalidCSVHeaders {
		t.Fatalf("expected INVALID_CSV_HEADERS, got %v", err)
	}

	// FACULTY cannot run CSV imports.
	_, err = svc.ListTemplates(ctx, auth.RoleFaculty)
	if cErr, ok := csvimport.AsError(err); !ok || cErr.Code != csvimport.ErrCodeForbidden {
		t.Fatalf("expected FORBIDDEN for FACULTY, got %v", err)
	}
}

func TestStudentOnboardingProgressionCorrectionAndFormulaSafeErrorCSV(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool, time.UTC)
	pSvc := person.NewService(pool, time.UTC)
	seedHierarchy(t, acadSvc)
	svc := csvimport.NewService(pool, acadSvc, time.UTC)

	today := time.Now().UTC().Format("2006-01-02")

	// ACADEMIC_GROUP_CREATE with BOM and duplicate row in file.
	groupCSV := csvimport.UTF8BOM + strings.Join([]string{
		"college,specialization,batch,semester,effective_from,effective_to",
		"ENG,,2024,S1," + today + ",",
		"ENG,,2024,S1," + today + ",",
	}, "\n")
	grpExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpAcademicGroupCreate, groupCSV, nil, false, false, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Execute ACADEMIC_GROUP_CREATE: %v", err)
	}
	if grpExec.SucceededRows != 1 || grpExec.FailedRows != 1 {
		t.Fatalf("expected 1 succeeded / 1 failed, got %+v", grpExec)
	}

	// STUDENT_ONBOARDING auto-creates ENG / 2024 / S2, catches duplicate email, and escapes formulas.
	stuCSV := csvimport.UTF8BOM + strings.Join([]string{
		"name,email,phone,enrollment_number,college,specialization,batch,semester,started_at,effective_from,effective_to",
		"Alice Student,alice@inst.edu,9991112222,ENR-101,ENG,,2024,S2,2026-01-10T09:00:00Z," + today + ",",
		"=CMD(),alice@inst.edu,+12345,ENR-102,ENG,,2024,S2,2026-01-10T09:00:00Z," + today + ",",
		"-BadUser,bad-email,@SUM(1),ENR-103,ENG,,2024,S2,2026-01-10T09:00:00Z," + today + ",",
	}, "\n")

	pre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, stuCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight STUDENT_ONBOARDING: %v", err)
	}
	if pre.TotalRows != 3 || pre.ValidRows != 1 || pre.InvalidRows != 2 {
		t.Fatalf("unexpected preflight counts: %+v", pre)
	}
	if len(pre.AutoCreateGroups) != 1 || pre.AutoCreateGroups[0].Label != "ENG / 2024 / S2" {
		t.Fatalf("expected 1 auto-create group ENG / 2024 / S2, got %+v", pre.AutoCreateGroups)
	}

	// Unconfirmed execute must return 409 AUTO_CREATE_CONFIRMATION_REQUIRED.
	_, err = svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, stuCSV, nil, false, false, csvimport.ImportOptions{})
	if cErr, ok := csvimport.AsError(err); !ok || cErr.Code != csvimport.ErrCodeAutoCreateConfirmationRequired {
		t.Fatalf("expected AUTO_CREATE_CONFIRMATION_REQUIRED, got %v", err)
	}

	execRes, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, stuCSV, nil, true, false, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Execute STUDENT_ONBOARDING confirmed: %v", err)
	}
	if execRes.SucceededRows != 1 || execRes.FailedRows != 2 || len(execRes.CreatedGroups) != 1 {
		t.Fatalf("unexpected student onboarding execute result: %+v", execRes)
	}
	if execRes.ErrorCSV == nil || !strings.HasPrefix(*execRes.ErrorCSV, csvimport.UTF8BOM) {
		t.Fatalf("expected BOM-prefixed error_csv, got %v", execRes.ErrorCSV)
	}

	// Verify OWASP formula sanitization on every trigger cell in error_csv.
	r := csv.NewReader(strings.NewReader(csvimport.StripBOM(*execRes.ErrorCSV)))
	records, err := r.ReadAll()
	if err != nil {
		t.Fatalf("parse error_csv: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("expected header + 2 failed rows in error_csv, got %d", len(records))
	}
	if records[1][0] != "'=CMD()" || records[1][2] != "'+12345" {
		t.Fatalf("expected formula triggers escaped on row 1, got %+v", records[1])
	}
	if records[2][0] != "'-BadUser" || records[2][2] != "'@SUM(1)" {
		t.Fatalf("expected formula triggers escaped on row 2, got %+v", records[2])
	}

	// Verify Alice exists and is placed in S2.
	people, err := pSvc.ListPeople(ctx, "alice@inst.edu", "ACTIVE")
	if err != nil || len(people) != 1 {
		t.Fatalf("expected Alice in directory, got %v %v", people, err)
	}
	dash, err := pSvc.GetPersonDashboard(ctx, people[0].ID, people[0].ID, uuid.Nil)
	if err != nil || dash.AcademicGroupCount != 1 {
		t.Fatalf("expected 1 academic group for Alice, got %+v (%v)", dash, err)
	}

	// PROGRESSION auto-creates S3 and transitions active placement.
	progCSV := strings.Join([]string{
		"enrollment_number,email,college,specialization,batch,semester,effective_at,effective_from,effective_to",
		"ENR-101,,ENG,,2024,S3,2026-06-01T09:00:00Z," + today + ",",
	}, "\n")
	progPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpProgression, progCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight PROGRESSION: %v", err)
	}
	if len(progPre.AutoCreateGroups) != 1 || progPre.AutoCreateGroups[0].Label != "ENG / 2024 / S3" {
		t.Fatalf("expected auto-create S3, got %+v", progPre.AutoCreateGroups)
	}
	progExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpProgression, progCSV, nil, true, false, csvimport.ImportOptions{})
	if err != nil || progExec.SucceededRows != 1 {
		t.Fatalf("Execute PROGRESSION: %+v (%v)", progExec, err)
	}

	// CORRECTION must not auto-create missing target group; existing S1 succeeds and preserves started_at.
	corrMissingCSV := strings.Join([]string{
		"enrollment_number,email,college,specialization,batch,semester",
		",alice@inst.edu,ENG,,2024,S9",
	}, "\n")
	corrMissingPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpCorrection, corrMissingCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight CORRECTION missing: %v", err)
	}
	if len(corrMissingPre.AutoCreateGroups) != 0 || corrMissingPre.InvalidRows != 1 {
		t.Fatalf("correction must not auto-create missing group: %+v", corrMissingPre)
	}

	corrValidCSV := strings.Join([]string{
		"enrollment_number,email,college,specialization,batch,semester",
		",alice@inst.edu,ENG,,2024,S1",
	}, "\n")
	corrExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpCorrection, corrValidCSV, nil, false, false, csvimport.ImportOptions{})
	if err != nil || corrExec.SucceededRows != 1 {
		t.Fatalf("Execute CORRECTION valid: %+v (%v)", corrExec, err)
	}
}

func TestEmployeeDualRoleSubjectContextAndSpecialGroupCSV(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool, time.UTC)
	pSvc := person.NewService(pool, time.UTC)
	seedHierarchy(t, acadSvc)
	svc := csvimport.NewService(pool, acadSvc, time.UTC)

	enr := "ENR-DUAL-1"
	stu, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Dual Person", Email: "dual@inst.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enr,
	})
	if err != nil {
		t.Fatalf("CreatePerson student: %v", err)
	}

	// MANAGEMENT cannot onboard MANAGEMENT role, but can attach GUEST_INSTRUCTOR to existing STUDENT.
	empCSV := strings.Join([]string{
		"name,email,phone,employee_id,role",
		"Dual Person,dual@inst.edu,,EMP-DUAL-1,GUEST_INSTRUCTOR",
		"New Mgr,mgr@inst.edu,,EMP-MGR-1,MANAGEMENT",
	}, "\n")
	mgmtExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpEmployeeOnboarding, empCSV, nil, false, false, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Execute EMPLOYEE_ONBOARDING as MANAGEMENT: %v", err)
	}
	if mgmtExec.SucceededRows != 1 || mgmtExec.FailedRows != 1 {
		t.Fatalf("expected 1 succeeded (dual-role) and 1 failed (MANAGEMENT vertical guard), got %+v", mgmtExec)
	}
	if *mgmtExec.Results[1].ErrorCode != csvimport.ErrCodeForbidden {
		t.Fatalf("expected FORBIDDEN on row 2, got %+v", mgmtExec.Results[1])
	}

	// Verify dual-role student now has STUDENT + GUEST_INSTRUCTOR and both affiliations.
	dash, err := pSvc.GetPersonDashboard(ctx, stu.ID, stu.ID, uuid.Nil)
	if err != nil {
		t.Fatalf("GetPersonDashboard: %v", err)
	}
	if dash.EmployeeID == nil || *dash.EmployeeID != "EMP-DUAL-1" || len(dash.Roles) != 2 {
		t.Fatalf("expected dual-role student with EMP-DUAL-1, got %+v", dash)
	}

	// ADMIN CAN onboard MANAGEMENT.
	adminEmpCSV := "name,email,phone,employee_id,role\nNew Mgr,mgr@inst.edu,,EMP-MGR-1,MANAGEMENT\n"
	adminExec, err := svc.Execute(ctx, auth.RoleAdmin, csvimport.OpEmployeeOnboarding, adminEmpCSV, nil, false, false, csvimport.ImportOptions{})
	if err != nil || adminExec.SucceededRows != 1 {
		t.Fatalf("ADMIN onboarding MANAGEMENT failed: %+v (%v)", adminExec, err)
	}

	// SUBJECT_CONTEXT_ASSIGNMENT requires academic_group_ids and catches SUBJECT_NAME_MISMATCH.
	col := "ENG"
	batch := "2026"
	sem := "S1"
	grp, err := acadSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": &col, "batch": &batch, "semester": &sem},
		EffectiveFrom: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup: %v", err)
	}
	if _, err := acadSvc.CreateSubject(ctx, "CS101", "Algorithms"); err != nil {
		t.Fatalf("CreateSubject: %v", err)
	}

	subjCSV := strings.Join([]string{
		"subject_code,subject_name",
		"CS101,Algorithms",
		"CS102,Databases",
	}, "\n")
	if _, err := svc.Preflight(ctx, auth.RoleAdmin, csvimport.OpSubjectContextAssignment, subjCSV, nil, csvimport.ImportOptions{}); err == nil {
		t.Fatalf("expected error when academic_group_ids is empty")
	}

	subjMismatchCSV := strings.Join([]string{
		"subject_code,subject_name",
		"CS101,Wrong Name",
		"CS102,Databases",
	}, "\n")
	subjExec, err := svc.Execute(ctx, auth.RoleAdmin, csvimport.OpSubjectContextAssignment, subjMismatchCSV, []uuid.UUID{grp.ID}, false, false, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Execute SUBJECT_CONTEXT_ASSIGNMENT: %v", err)
	}
	if subjExec.SucceededRows != 1 || subjExec.FailedRows != 1 || *subjExec.Results[0].ErrorCode != csvimport.ErrCodeSubjectNameMismatch {
		t.Fatalf("expected 1 SUBJECT_NAME_MISMATCH and 1 succeeded, got %+v", subjExec)
	}

	// SPECIAL_GROUP_MEMBERSHIP resolves slug or anchor_id and deduplicates intra-file pairs.
	sg, err := acadSvc.CreateSpecialGroup(ctx, academic.CreateSpecialGroupInput{
		Name:          "Robotics Club",
		EffectiveFrom: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("CreateSpecialGroup: %v", err)
	}
	sgCSV := strings.Join([]string{
		"special_group_anchor_id,email",
		sg.Slug + ",dual@inst.edu",
		sg.AnchorID + ",dual@inst.edu",
	}, "\n")
	sgExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpSpecialGroupMembership, sgCSV, nil, false, false, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Execute SPECIAL_GROUP_MEMBERSHIP: %v", err)
	}
	if sgExec.SucceededRows != 1 || sgExec.FailedRows != 1 || *sgExec.Results[1].ErrorCode != csvimport.ErrCodeDuplicateInFile {
		t.Fatalf("expected 1 succeeded and 1 intra-file duplicate, got %+v", sgExec)
	}
}

func TestCSVCodecLimitsMappingPrefixDefaultsAndErrorCSVPhoneRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool, time.UTC)
	pSvc := person.NewService(pool, time.UTC)
	seedHierarchy(t, acadSvc)
	svc := csvimport.NewService(pool, acadSvc, time.UTC)

	// Exceeding 5 MiB raw csv_text -> 400 CSV_LIMIT_EXCEEDED.
	oversized := "name,email,enrollment_number,college,batch,semester\n" + strings.Repeat("a", 5*1024*1024+1)
	if _, err := svc.Preflight(ctx, auth.RoleAdmin, csvimport.OpStudentOnboarding, oversized, nil, csvimport.ImportOptions{}); err == nil {
		t.Fatalf("expected CSV_LIMIT_EXCEEDED for >5 MiB payload")
	} else if cErr, ok := csvimport.AsError(err); !ok || cErr.Code != csvimport.ErrCodeCSVLimitExceeded {
		t.Fatalf("expected CSV_LIMIT_EXCEEDED, got %v", err)
	}

	// Exceeding 5,000 data rows -> 400 CSV_LIMIT_EXCEEDED.
	var sb strings.Builder
	sb.WriteString("name,email,enrollment_number,college,batch,semester\n")
	for i := 0; i < 5001; i++ {
		sb.WriteString("A,a@inst.edu,E1,ENG,2026,S1\n")
	}
	if _, err := svc.Preflight(ctx, auth.RoleAdmin, csvimport.OpStudentOnboarding, sb.String(), nil, csvimport.ImportOptions{}); err == nil {
		t.Fatalf("expected CSV_LIMIT_EXCEEDED for >5000 rows")
	} else if cErr, ok := csvimport.AsError(err); !ok || cErr.Code != csvimport.ErrCodeCSVLimitExceeded {
		t.Fatalf("expected CSV_LIMIT_EXCEEDED, got %v", err)
	}

	// Duplicate canonical target in column_mapping -> 400 INVALID_CSV_HEADERS.
	_, err := svc.Preflight(ctx, auth.RoleAdmin, csvimport.OpStudentOnboarding,
		"Full Name,Student Name,email,enrollment_number,college,batch,semester\nA,B,a@inst.edu,E1,ENG,2026,S1\n",
		nil,
		csvimport.ImportOptions{
			ColumnMapping: map[string]string{
				"Full Name":    "name",
				"Student Name": "name",
			},
		},
	)
	if cErr, ok := csvimport.AsError(err); !ok || cErr.Code != csvimport.ErrCodeInvalidCSVHeaders {
		t.Fatalf("expected INVALID_CSV_HEADERS for duplicate canonical mapping, got %v", err)
	}

	// Order-independent headers, column_mapping, omitted optional/prefix columns,
	// default_tiers with __none__ -> nil, PREFIX_VALUE_CONFLICT, and ignored_columns[].
	noneSentinel := "__none__"
	eng := "ENG"
	batch2026 := "2026"
	sem1 := "S1"
	opts := csvimport.ImportOptions{
		ColumnMapping: map[string]string{
			"Student Name": "name",
			"Roll No":      "enrollment_number",
		},
		Defaults: csvimport.ImportDefaults{
			DefaultTiers: map[string]*string{
				"college":        &eng,
				"specialization": &noneSentinel,
				"batch":          &batch2026,
				"semester":       &sem1,
			},
		},
	}

	// CSV omits optional/pinned columns (phone, specialization, batch, semester, dates),
	// includes college (matching case-insensitively on row 1, blank on row 2, conflicting on row 3),
	// and has an extra column "notes".
	csvPayload := strings.Join([]string{
		"email,college,Roll No,Student Name,notes",
		"mira@inst.edu,eng,ENR-M1,Mira,ok",
		"tara@inst.edu,,ENR-M2,Tara,blank-ok",
		"ravi@inst.edu,SOE,ENR-M3,Ravi,conflict",
	}, "\n")

	pre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, csvPayload, nil, opts)
	if err != nil {
		t.Fatalf("Preflight: %v", err)
	}
	if pre.ValidRows != 2 || pre.InvalidRows != 1 {
		t.Fatalf("expected 2 valid / 1 invalid, got %+v", pre)
	}
	if len(pre.IgnoredColumns) != 1 || pre.IgnoredColumns[0] != "notes" {
		t.Fatalf("expected ignored_columns=[notes], got %+v", pre.IgnoredColumns)
	}
	if pre.Rows[0].Values != nil || pre.Rows[1].Values != nil {
		t.Fatalf("expected VALID rows to omit Values, got %+v", pre.Rows)
	}
	if pre.Rows[2].ErrorCode == nil || *pre.Rows[2].ErrorCode != csvimport.ErrCodePrefixValueConflict {
		t.Fatalf("expected PREFIX_VALUE_CONFLICT on row 3, got %+v", pre.Rows[2])
	}

	// Non-empty CSV cell against __none__ (nil) default -> PREFIX_VALUE_CONFLICT.
	specConflictCSV := strings.Join([]string{
		"name,email,enrollment_number,specialization",
		"Zoya,zoya@inst.edu,ENR-Z1,AI",
	}, "\n")
	specPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, specConflictCSV, nil, opts)
	if err != nil {
		t.Fatalf("Preflight spec conflict: %v", err)
	}
	if specPre.InvalidRows != 1 || *specPre.Rows[0].ErrorCode != csvimport.ErrCodePrefixValueConflict {
		t.Fatalf("expected PREFIX_VALUE_CONFLICT for non-empty cell vs __none__, got %+v", specPre.Rows[0])
	}

	// Re-uploaded error_csv with error_code, error_message, and '+91-9876543210 strips leading ' before +.
	reuploadCSV := csvimport.UTF8BOM + strings.Join([]string{
		"name,email,phone,enrollment_number,college,specialization,batch,semester,started_at,effective_from,effective_to,error_code,error_message",
		"Kiran,kiran@inst.edu,'+91-9876543210,ENR-K1,ENG,,2026,S1,,,,SOME_ERR,Fixed now",
	}, "\n")
	reExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, reuploadCSV, nil, true, false, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Execute error_csv reupload: %v", err)
	}
	if reExec.SucceededRows != 1 || reExec.FailedRows != 0 {
		t.Fatalf("expected 1 succeeded, got %+v", reExec)
	}
	if len(reExec.IgnoredColumns) != 2 {
		t.Fatalf("expected error_code and error_message in ignored_columns, got %+v", reExec.IgnoredColumns)
	}
	people, err := pSvc.ListPeople(ctx, "kiran@inst.edu", "ACTIVE")
	if err != nil || len(people) != 1 || people[0].Phone == nil || *people[0].Phone != "+91-9876543210" {
		t.Fatalf("expected stored phone '+91-9876543210' without leading quote, got %+v (err=%v)", people, err)
	}
}

func TestConflictingAutoCreateDatesSkipExistingAndStudentConclude(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool, time.UTC)
	pSvc := person.NewService(pool, time.UTC)
	seedHierarchy(t, acadSvc)
	svc := csvimport.NewService(pool, acadSvc, time.UTC)

	today := time.Now().UTC().Format("2006-01-02")
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format("2006-01-02")

	// CONFLICTING_AUTO_CREATE_DATES when 2 rows target same missing group with different effective_from/effective_to.
	conflictCSV := strings.Join([]string{
		"name,email,enrollment_number,college,batch,semester,effective_from",
		"S1,s1@inst.edu,ENR-C1,ENG,2027,S1," + today,
		"S2,s2@inst.edu,ENR-C2,ENG,2027,S1," + yesterday,
	}, "\n")
	pre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, conflictCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight conflicting dates: %v", err)
	}
	if pre.ValidRows != 1 || pre.InvalidRows != 1 {
		t.Fatalf("expected 1 valid / 1 invalid, got %+v", pre)
	}
	if pre.Rows[1].ErrorCode == nil || *pre.Rows[1].ErrorCode != csvimport.ErrCodeConflictingAutoCreateDates {
		t.Fatalf("expected CONFLICTING_AUTO_CREATE_DATES, got %+v", pre.Rows[1])
	}

	// Execute valid row 1 to onboard S1 into ENG / 2027 / S1.
	firstExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding,
		"name,email,enrollment_number,college,batch,semester,started_at,effective_from\nS1,s1@inst.edu,ENR-C1,ENG,2027,S1,2026-01-10T09:00:00Z,"+today+"\n",
		nil, true, false, csvimport.ImportOptions{})
	if err != nil || firstExec.SucceededRows != 1 {
		t.Fatalf("onboard S1 failed: %+v err=%v", firstExec, err)
	}

	// skip_already_onboarded=true: exact match -> SKIPPED_EXISTING (excluded from error_csv);
	// same email with different enrollment -> EMAIL_ALREADY_EXISTS;
	// same enrollment with different email -> ENROLLMENT_NUMBER_ALREADY_EXISTS.
	skipCSV := strings.Join([]string{
		"name,email,enrollment_number,college,batch,semester,effective_from",
		"S1,s1@inst.edu,ENR-C1,ENG,2027,S1," + today,
	}, "\n")
	skipPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, skipCSV, nil, csvimport.ImportOptions{
		SkipAlreadyOnboarded: true,
	})
	if err != nil {
		t.Fatalf("Preflight skip_already_onboarded: %v", err)
	}
	if skipPre.SkippedExistingRows != 1 || skipPre.InvalidRows != 0 || skipPre.ValidRows != 0 {
		t.Fatalf("expected 1 skipped / 0 invalid / 0 valid, got %+v", skipPre)
	}
	if skipPre.Rows[0].Status != csvimport.PreflightSkippedExisting || skipPre.Rows[0].Values != nil {
		t.Fatalf("expected row 0 SKIPPED_EXISTING with nil Values, got %+v", skipPre.Rows[0])
	}

	mismatchCSV := strings.Join([]string{
		"name,email,enrollment_number,college,batch,semester,effective_from",
		"S1-DupEmail,s1@inst.edu,ENR-OTHER,ENG,2027,S1," + today,
		"S1-DupEnr,other@inst.edu,ENR-C1,ENG,2027,S1," + today,
	}, "\n")
	mismatchPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, mismatchCSV, nil, csvimport.ImportOptions{
		SkipAlreadyOnboarded: true,
	})
	if err != nil {
		t.Fatalf("Preflight mismatch: %v", err)
	}
	if mismatchPre.InvalidRows != 2 || *mismatchPre.Rows[0].ErrorCode != csvimport.ErrCodeEmailAlreadyExists || *mismatchPre.Rows[1].ErrorCode != csvimport.ErrCodeEnrollmentAlreadyExists {
		t.Fatalf("expected EMAIL_ALREADY_EXISTS and ENROLLMENT_NUMBER_ALREADY_EXISTS, got %+v %+v", *mismatchPre.Rows[0].ErrorCode, *mismatchPre.Rows[1].ErrorCode)
	}

	// Execute with only the exact match -> 1 skipped, 0 failed, no error_csv.
	skipOnlyExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding,
		"name,email,enrollment_number,college,batch,semester,effective_from\nS1,s1@inst.edu,ENR-C1,ENG,2027,S1,"+today+"\n",
		nil, false, false, csvimport.ImportOptions{SkipAlreadyOnboarded: true})
	if err != nil {
		t.Fatalf("Execute skip only: %v", err)
	}
	if skipOnlyExec.SkippedExistingRows != 1 || skipOnlyExec.SucceededRows != 0 || skipOnlyExec.FailedRows != 0 || skipOnlyExec.ErrorCSV != nil {
		t.Fatalf("expected 1 skipped, 0 failed, nil error_csv, got %+v", skipOnlyExec)
	}

	// STUDENT_CONCLUDE: reject effective_at <= started_at, then succeed with effective_at > started_at.
	badConcludeCSV := strings.Join([]string{
		"enrollment_number,email,effective_at",
		"ENR-C1,s1@inst.edu,2020-01-01T00:00:00Z",
	}, "\n")
	concludeBadPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpStudentConclude, badConcludeCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight STUDENT_CONCLUDE bad date: %v", err)
	}
	if concludeBadPre.InvalidRows != 1 || *concludeBadPre.Rows[0].ErrorCode != csvimport.ErrCodeInvalidPlacementInterval {
		t.Fatalf("expected INVALID_PLACEMENT_INTERVAL, got %+v", concludeBadPre.Rows[0])
	}

	goodConcludeCSV := strings.Join([]string{
		"enrollment_number,email,effective_at",
		"ENR-C1,s1@inst.edu,2026-06-01T00:00:00Z",
	}, "\n")
	concludeExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentConclude, goodConcludeCSV, nil, false, false, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Execute STUDENT_CONCLUDE: %v", err)
	}
	if concludeExec.SucceededRows != 1 || concludeExec.FailedRows != 0 {
		t.Fatalf("expected 1 concluded, got %+v", concludeExec)
	}
	// Re-running preflight on concluded student must fail with NO_ACTIVE_PLACEMENT.
	concludeAfterPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpStudentConclude, goodConcludeCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight STUDENT_CONCLUDE after conclude: %v", err)
	}
	if concludeAfterPre.InvalidRows != 1 || *concludeAfterPre.Rows[0].ErrorCode != csvimport.ErrCodeNoActivePlacement {
		t.Fatalf("expected NO_ACTIVE_PLACEMENT after conclude, got %+v", concludeAfterPre.Rows[0])
	}
	_ = pSvc
}

func TestDualModeSubjectContextAssignment(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool, time.UTC)
	seedHierarchy(t, acadSvc)
	svc := csvimport.NewService(pool, acadSvc, time.UTC)

	eng := "ENG"
	batch := "2026"
	sem1 := "S1"
	specAI := "AI"

	grpNoneSpec, err := acadSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": &eng, "specialization": nil, "batch": &batch, "semester": &sem1},
		EffectiveFrom: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup (nil spec): %v", err)
	}
	grpAISpec, err := acadSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": &eng, "specialization": &specAI, "batch": &batch, "semester": &sem1},
		EffectiveFrom: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup (AI spec): %v", err)
	}

	// Inline Curriculum mode: blank specialization="" must match strictly specialization IS NULL (not wildcard to AI group),
	// distinct subject_codes across cohorts isolate exact matches, and conflicting subject_name fails SUBJECT_NAME_MISMATCH.
	inlineCSV := strings.Join([]string{
		"subject_code,subject_name,college,specialization,batch,semester,group_anchor_id",
		"CS201,Data Structures,ENG,,2026,S1,",
		"CS203,Algorithms,,,, ," + grpAISpec.AnchorID,
		"CS201,Wrong Title,ENG,AI,2026,S1,",
		"CS202,Missing Cohort,ENG,,2026,S9,",
	}, "\n")

	pre, err := svc.Preflight(ctx, auth.RoleAdmin, csvimport.OpSubjectContextAssignment, inlineCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight inline SUBJECT_CONTEXT_ASSIGNMENT: %v", err)
	}
	if pre.TotalRows != 4 || pre.ValidRows != 2 || pre.InvalidRows != 2 {
		t.Fatalf("expected 2 valid / 2 invalid, got %+v", pre)
	}
	if *pre.Rows[2].ErrorCode != csvimport.ErrCodeSubjectNameMismatch {
		t.Fatalf("expected SUBJECT_NAME_MISMATCH on row 3, got %+v", pre.Rows[2])
	}
	if *pre.Rows[3].ErrorCode != csvimport.ErrCodeAcademicGroupNotFound {
		t.Fatalf("expected ACADEMIC_GROUP_NOT_FOUND on row 4, got %+v", pre.Rows[3])
	}

	execRes, err := svc.Execute(ctx, auth.RoleAdmin, csvimport.OpSubjectContextAssignment, inlineCSV, nil, false, false, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Execute inline SUBJECT_CONTEXT_ASSIGNMENT: %v", err)
	}
	if execRes.SucceededRows != 2 || execRes.FailedRows != 2 {
		t.Fatalf("expected 2 succeeded / 2 failed, got %+v", execRes)
	}

	// Verify blank specialization="" mapped ONLY to grpNoneSpec (and did not wildcard CS201 onto grpAISpec).
	dNone, err := acadSvc.GetAcademicGroupBySlug(ctx, auth.SessionPrincipal{ActiveRole: auth.RoleAdmin}, grpNoneSpec.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupBySlug none: %v", err)
	}
	if len(dNone.Subjects) != 1 || dNone.Subjects[0].SubjectCode != "CS201" {
		t.Fatalf("expected CS201 mapped exclusively to nil-spec group, got %+v", dNone.Subjects)
	}
	dAI, err := acadSvc.GetAcademicGroupBySlug(ctx, auth.SessionPrincipal{ActiveRole: auth.RoleAdmin}, grpAISpec.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupBySlug AI: %v", err)
	}
	if len(dAI.Subjects) != 1 || dAI.Subjects[0].SubjectCode != "CS203" {
		t.Fatalf("expected only CS203 mapped via group_anchor_id to AI group (no CS201 wildcard), got %+v", dAI.Subjects)
	}

	// Duplicate (subject_code, target_group_id) in same Inline CSV -> DUPLICATE_IN_FILE.
	dupInlineCSV := strings.Join([]string{
		"subject_code,subject_name,college,specialization,batch,semester",
		"CS201,Data Structures,ENG,,2026,S1",
		"cs201,Data Structures,ENG,,2026,S1",
	}, "\n")
	dupPre, err := svc.Preflight(ctx, auth.RoleAdmin, csvimport.OpSubjectContextAssignment, dupInlineCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight dup inline: %v", err)
	}
	if dupPre.ValidRows != 1 || dupPre.InvalidRows != 1 || *dupPre.Rows[1].ErrorCode != csvimport.ErrCodeDuplicateInFile {
		t.Fatalf("expected 1 valid + 1 DUPLICATE_IN_FILE, got %+v", dupPre)
	}

	// Empty academic_group_ids with neither tier columns nor group_anchor_id -> 400 BAD_REQUEST.
	_, err = svc.Preflight(ctx, auth.RoleAdmin, csvimport.OpSubjectContextAssignment, "subject_code,subject_name\nCS301,OS\n", nil, csvimport.ImportOptions{})
	if cErr, ok := csvimport.AsError(err); !ok || cErr.Status != 400 || cErr.Code != csvimport.ErrCodeBadRequest {
		t.Fatalf("expected 400 BAD_REQUEST for ambiguous SUBJECT_CONTEXT_ASSIGNMENT, got %v", err)
	}
}

func TestStatelessStage2DriftAndMidChunkRaceFallback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool, time.UTC)
	pSvc := person.NewService(pool, time.UTC)
	seedHierarchy(t, acadSvc)
	svc := csvimport.NewService(pool, acadSvc, time.UTC)

	today := time.Now().UTC().Format("2006-01-02")
	eng := "ENG"
	batch := "2028"
	sem1 := "S1"
	if _, err := acadSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": &eng, "batch": &batch, "semester": &sem1},
		EffectiveFrom: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("CreateAcademicGroup: %v", err)
	}

	// Build a 50-row onboarding CSV; preflight passes all 50, then insert row 25 concurrently before execute.
	var det strings.Builder
	det.WriteString("name,email,phone,enrollment_number,college,specialization,batch,semester,started_at,effective_from,effective_to\n")
	for i := 0; i < 50; i++ {
		num := i + 1
		det.WriteString("Race Student,race" + pad3(num) + "@inst.edu,,ENR-R" + pad3(num) + ",ENG,,2028,S1,2026-01-10T09:00:00Z," + today + ",\n")
	}
	raceCSV := det.String()

	pre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, raceCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight 50 rows: %v", err)
	}
	if pre.ValidRows != 50 || pre.InvalidRows != 0 {
		t.Fatalf("expected 50 valid rows before drift, got %+v", pre)
	}

	// Mutate DB between Preflight and Execute: insert race025@inst.edu concurrently.
	enr25 := "ENR-CONCURRENT-25"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "Concurrent 25", Email: "race025@inst.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enr25,
	}); err != nil {
		t.Fatalf("CreatePerson concurrent drift: %v", err)
	}

	execRes, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, raceCSV, nil, false, false, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Execute after DB drift: %v", err)
	}
	if execRes.SucceededRows != 49 || execRes.FailedRows != 1 {
		t.Fatalf("expected 49 succeeded / 1 failed after DB drift, got %+v", execRes)
	}
	if execRes.Results[24].ErrorCode == nil || *execRes.Results[24].ErrorCode != csvimport.ErrCodeEmailAlreadyExists {
		t.Fatalf("expected row 25 EMAIL_ALREADY_EXISTS, got %+v", execRes.Results[24])
	}

	// Verify 49 students were actually persisted.
	people, err := pSvc.ListPeople(ctx, "race001@inst.edu", "ACTIVE")
	if err != nil || len(people) != 1 {
		t.Fatalf("expected race001@inst.edu persisted, got %+v (%v)", people, err)
	}

	// Deterministic mid-chunk Stage 4B race:
	// Insert mid025@inst.edu uncommitted so Stage 2 (READ COMMITTED) passes all 50 rows,
	// wait until Stage 4B blocks on transactionid lock, commit tx to trigger 23505 mid-chunk,
	// and verify chunk rollback + per-row independent TX fallback commits 49/50 valid rows.
	var midDet strings.Builder
	midDet.WriteString("name,email,phone,enrollment_number,college,specialization,batch,semester,started_at,effective_from,effective_to\n")
	for i := 0; i < 50; i++ {
		num := i + 1
		midDet.WriteString("Mid Student,mid" + pad3(num) + "@inst.edu,,ENR-M" + pad3(num) + ",ENG,,2028,S1,2026-01-10T09:00:00Z," + today + ",\n")
	}
	midCSV := midDet.String()

	blockerTx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin blocker tx: %v", err)
	}
	defer func() {
		if rbErr := blockerTx.Rollback(ctx); rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) {
			t.Errorf("rollback blocker tx: %v", rbErr)
		}
	}()
	if _, err := blockerTx.Exec(ctx, `INSERT INTO persons (name, email, account_status) VALUES ('Blocker 25', 'mid025@inst.edu', 'ACTIVE')`); err != nil {
		t.Fatalf("insert blocker row: %v", err)
	}

	type execOutcome struct {
		res csvimport.ExecuteResult
		err error
	}
	doneCh := make(chan execOutcome, 1)
	go func() {
		res, execErr := svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, midCSV, nil, false, false, csvimport.ImportOptions{})
		doneCh <- execOutcome{res: res, err: execErr}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting int
		scanErr := pool.QueryRow(ctx, `
			SELECT COUNT(*)::int
			FROM pg_stat_activity
			WHERE datname = current_database()
			  AND wait_event = 'transactionid'
			  AND state = 'active'
		`).Scan(&waiting)
		if scanErr == nil && waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for Stage 4B chunk to block on transactionid lock (err=%v)", scanErr)
		}
		time.Sleep(10 * time.Millisecond)
	}

	if err := blockerTx.Commit(ctx); err != nil {
		t.Fatalf("commit blocker tx: %v", err)
	}

	outcome := <-doneCh
	if outcome.err != nil {
		t.Fatalf("Execute mid-chunk race: %v", outcome.err)
	}
	if outcome.res.SucceededRows != 49 || outcome.res.FailedRows != 1 {
		t.Fatalf("expected 49 succeeded / 1 failed on mid-chunk race fallback, got %+v", outcome.res)
	}
	if outcome.res.Results[24].ErrorCode == nil || *outcome.res.Results[24].ErrorCode != csvimport.ErrCodeEmailAlreadyExists {
		t.Fatalf("expected row 25 EMAIL_ALREADY_EXISTS after mid-chunk race, got %+v", outcome.res.Results[24])
	}
	midPeople, err := pSvc.ListPeople(ctx, "mid001@inst.edu", "ACTIVE")
	if err != nil || len(midPeople) != 1 {
		t.Fatalf("expected mid001@inst.edu persisted via fallback, got %+v (%v)", midPeople, err)
	}
}

func TestPreflightPreviewCapsAndOmittedValues(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool, time.UTC)
	seedHierarchy(t, acadSvc)
	svc := csvimport.NewService(pool, acadSvc, time.UTC)

	eng := "ENG"
	batch := "2029"
	sem1 := "S1"
	today := time.Now().UTC().Format("2006-01-02")
	_, err := acadSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": &eng, "specialization": nil, "batch": &batch, "semester": &sem1},
		EffectiveFrom: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup: %v", err)
	}

	seedCSV := strings.Join([]string{
		"name,email,phone,enrollment_number,college,specialization,batch,semester,started_at,effective_from,effective_to",
		"Existing One,cap001@inst.edu,,ENR-C001,ENG,,2029,S1,2026-01-10T09:00:00Z," + today + ",",
		"Existing Two,cap002@inst.edu,,ENR-C002,ENG,,2029,S1,2026-01-10T09:00:00Z," + today + ",",
	}, "\n")
	if _, err := svc.Execute(ctx, auth.RoleAdmin, csvimport.OpStudentOnboarding, seedCSV, nil, false, false, csvimport.ImportOptions{}); err != nil {
		t.Fatalf("seed Execute: %v", err)
	}

	var sb strings.Builder
	sb.WriteString("name,email,phone,enrollment_number,college,specialization,batch,semester,started_at,effective_from,effective_to\n")
	// 2 SKIPPED_EXISTING + 203 VALID = 205 valid/skipped (>200 cap)
	sb.WriteString("Existing One,cap001@inst.edu,,ENR-C001,ENG,,2029,S1,2026-01-10T09:00:00Z," + today + ",\n")
	sb.WriteString("Existing Two,cap002@inst.edu,,ENR-C002,ENG,,2029,S1,2026-01-10T09:00:00Z," + today + ",\n")
	for i := 3; i <= 205; i++ {
		sb.WriteString("Cap Student,cap" + pad3(i) + "@inst.edu,,ENR-C" + pad3(i) + ",ENG,,2029,S1,2026-01-10T09:00:00Z," + today + ",\n")
	}
	// 505 INVALID rows (>500 cap)
	for i := 1; i <= 505; i++ {
		sb.WriteString("Bad Row,not-an-email,,ENR-BAD-" + pad3(i) + ",ENG,,2029,S1,2026-01-10T09:00:00Z," + today + ",\n")
	}

	opts := csvimport.ImportOptions{SkipAlreadyOnboarded: true}
	pre, err := svc.Preflight(ctx, auth.RoleAdmin, csvimport.OpStudentOnboarding, sb.String(), nil, opts)
	if err != nil {
		t.Fatalf("Preflight: %v", err)
	}
	if pre.TotalRows != 710 || pre.ValidRows != 203 || pre.SkippedExistingRows != 2 || pre.InvalidRows != 505 {
		t.Fatalf("unexpected preflight counts: %+v", pre)
	}
	if !pre.PreviewTruncated {
		t.Fatalf("expected PreviewTruncated=true when >200 valid/skipped and >500 invalid rows")
	}

	var previewValidOrSkipped, previewInvalid int
	for _, r := range pre.Rows {
		switch r.Status {
		case csvimport.PreflightValid, csvimport.PreflightSkippedExisting:
			previewValidOrSkipped++
			if r.Values != nil {
				t.Fatalf("expected Values omitted on %s preflight row %d, got %+v", r.Status, r.RowNumber, r.Values)
			}
		case csvimport.PreflightInvalid:
			previewInvalid++
			if r.Values == nil {
				t.Fatalf("expected Values present on INVALID preflight row %d", r.RowNumber)
			}
		}
	}
	if previewValidOrSkipped != 200 || previewInvalid != 500 || len(pre.Rows) != 700 {
		t.Fatalf("expected 200 valid/skipped + 500 invalid preview rows (total 700), got valid/skipped=%d invalid=%d total=%d",
			previewValidOrSkipped, previewInvalid, len(pre.Rows))
	}

	execRes, err := svc.Execute(ctx, auth.RoleAdmin, csvimport.OpStudentOnboarding, sb.String(), nil, false, false, opts)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if execRes.SucceededRows != 203 || execRes.SkippedExistingRows != 2 || execRes.FailedRows != 505 {
		t.Fatalf("unexpected execute counts: %+v", execRes)
	}
	for _, r := range execRes.Results {
		switch r.Status {
		case csvimport.ExecuteSucceeded, csvimport.ExecuteSkippedExisting:
			if r.Values != nil {
				t.Fatalf("expected Values omitted on %s execute row %d, got %+v", r.Status, r.RowNumber, r.Values)
			}
		case csvimport.ExecuteFailed:
			if r.Values == nil {
				t.Fatalf("expected Values present on FAILED execute row %d", r.RowNumber)
			}
		}
	}
}

func pad3(n int) string {
	s := make([]byte, 3)
	s[0] = byte('0' + (n/100)%10)
	s[1] = byte('0' + (n/10)%10)
	s[2] = byte('0' + n%10)
	return string(s)
}

func TestSubBatchCSVOnboardingAssignmentProgressionCorrectionAndConclude(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool, time.UTC)
	pSvc := person.NewService(pool, time.UTC)
	seedHierarchy(t, acadSvc)
	svc := csvimport.NewService(pool, acadSvc, time.UTC)

	today := time.Now().UTC().Format("2006-01-02")

	// STUDENT_ONBOARDING with sub_batch on missing group -> auto_create_groups + auto_create_sub_batches (academic_group_id=nil).
	onboardCSV := strings.Join([]string{
		"name,email,enrollment_number,college,specialization,batch,semester,sub_batch,started_at,effective_from",
		"Asha One,asha1@inst.edu,ENR-SB-1,ENG,,2026,S1,A1,2026-07-01T09:00:00Z," + today,
		"Bina Two,bina2@inst.edu,ENR-SB-2,ENG,,2026,S1,A2,2026-07-01T09:00:00Z," + today,
		"Chetan Three,chetan3@inst.edu,ENR-SB-3,ENG,,2026,S1,,2026-07-01T09:00:00Z," + today,
	}, "\n")

	pre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, onboardCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight onboarding with sub_batch: %v", err)
	}
	if pre.ValidRows != 3 || pre.InvalidRows != 0 {
		t.Fatalf("expected 3 valid rows, got %+v", pre)
	}
	if len(pre.AutoCreateGroups) != 1 || len(pre.AutoCreateSubBatches) != 2 {
		t.Fatalf("expected 1 auto-create group and 2 auto-create sub-batches, got groups=%+v subBatches=%+v", pre.AutoCreateGroups, pre.AutoCreateSubBatches)
	}
	if pre.AutoCreateSubBatches[0].AcademicGroupID != nil {
		t.Fatalf("expected nil AcademicGroupID when parent group is queued in auto_create_groups, got %+v", pre.AutoCreateSubBatches[0])
	}

	// Confirm groups only (sub-batch confirmation false) -> 409 AUTO_CREATE_CONFIRMATION_REQUIRED.
	_, err = svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, onboardCSV, nil, true, false, csvimport.ImportOptions{})
	if cErr, ok := csvimport.AsError(err); !ok || cErr.Code != csvimport.ErrCodeAutoCreateConfirmationRequired {
		t.Fatalf("expected AUTO_CREATE_CONFIRMATION_REQUIRED when sub-batches unconfirmed, got %v", err)
	}

	execRes, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, onboardCSV, nil, true, true, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Execute onboarding with sub_batch: %v", err)
	}
	if execRes.SucceededRows != 3 || execRes.FailedRows != 0 || len(execRes.CreatedGroups) != 1 {
		t.Fatalf("unexpected onboarding execute result: %+v", execRes)
	}
	grpS1 := execRes.CreatedGroups[0]

	roster, err := acadSvc.GetAcademicGroupRoster(ctx, auth.SessionPrincipal{ActiveRole: auth.RoleAdmin}, grpS1.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupRoster: %v", err)
	}
	sbByEnr := make(map[string]string)
	for _, m := range roster.Members {
		if m.SubBatch != nil {
			sbByEnr[m.EnrollmentNumber] = m.SubBatch.Name
		}
	}
	if sbByEnr["ENR-SB-1"] != "A1" || sbByEnr["ENR-SB-2"] != "A2" || sbByEnr["ENR-SB-3"] != "" {
		t.Fatalf("unexpected initial sub-batches on roster: %+v", sbByEnr)
	}

	// skip_already_onboarded: true ignores sub_batch (even a new sub-batch name) and skips without mutating or auto-creating.
	skipSBCSV := strings.Join([]string{
		"name,email,enrollment_number,college,specialization,batch,semester,sub_batch,effective_from",
		"Asha One,asha1@inst.edu,ENR-SB-1,ENG,,2026,S1,NewIgnoredSubBatch," + today,
	}, "\n")
	skipSBPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, skipSBCSV, nil, csvimport.ImportOptions{SkipAlreadyOnboarded: true})
	if err != nil {
		t.Fatalf("Preflight skip_already_onboarded + sub_batch: %v", err)
	}
	if skipSBPre.SkippedExistingRows != 1 || len(skipSBPre.AutoCreateSubBatches) != 0 {
		t.Fatalf("expected 1 skipped and 0 auto_create_sub_batches, got %+v", skipSBPre)
	}
	skipSBExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, skipSBCSV, nil, false, false, csvimport.ImportOptions{SkipAlreadyOnboarded: true})
	if err != nil || skipSBExec.SkippedExistingRows != 1 {
		t.Fatalf("Execute skip_already_onboarded + sub_batch: %+v err=%v", skipSBExec, err)
	}

	// SUB_BATCH_ASSIGNMENT: blank invalid, same active skipped, switch A1->A2, assign nil->A3 (auto-create), __none__ clear, no active placement.
	enrNoPlace := "ENR-NO-PLACE"
	if _, err := pSvc.CreatePerson(ctx, auth.RoleAdmin, person.CreatePersonInput{
		Name: "No Place", Email: "noplace@inst.edu", Roles: []auth.Role{auth.RoleStudent}, EnrollmentNumber: &enrNoPlace,
	}); err != nil {
		t.Fatalf("CreatePerson noplace: %v", err)
	}

	sbaBadCSV := strings.Join([]string{
		"enrollment_number,email,sub_batch,effective_at",
		"ENR-SB-1,,A2,2026-07-01T09:00:00Z",     // effective_at <= active_sbm.started_at -> INVALID_PLACEMENT_INTERVAL
		"ENR-SB-3,,A1,2026-06-01T09:00:00Z",     // effective_at < parent.started_at -> INVALID_PLACEMENT_INTERVAL
		"ENR-NO-PLACE,,A1,2026-08-01T09:00:00Z", // NO_ACTIVE_PLACEMENT
		"ENR-SB-2,,a2,2026-08-01T09:00:00Z",     // same active sub-batch -> SKIPPED_EXISTING
	}, "\n")
	sbaBadPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpSubBatchAssignment, sbaBadCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight SUB_BATCH_ASSIGNMENT validations: %v", err)
	}
	if sbaBadPre.InvalidRows != 3 || sbaBadPre.SkippedExistingRows != 1 || sbaBadPre.ValidRows != 0 {
		t.Fatalf("expected 3 invalid / 1 skipped / 0 valid, got %+v", sbaBadPre)
	}
	if *sbaBadPre.Rows[0].ErrorCode != csvimport.ErrCodeInvalidPlacementInterval ||
		*sbaBadPre.Rows[1].ErrorCode != csvimport.ErrCodeInvalidPlacementInterval ||
		*sbaBadPre.Rows[2].ErrorCode != csvimport.ErrCodeNoActivePlacement {
		t.Fatalf("unexpected error codes on SUB_BATCH_ASSIGNMENT: %+v", sbaBadPre.Rows)
	}

	sbaBlankAndNoneSkipCSV := strings.Join([]string{
		"enrollment_number,email,sub_batch,effective_at",
		"ENR-SB-1,,,2026-08-01T09:00:00Z",         // blank sub_batch -> INVALID_INPUT
		"ENR-SB-3,,__none__,2026-08-01T09:00:00Z", // no active sub-batch + __none__ -> SKIPPED_EXISTING
	}, "\n")
	sbaBlankAndNonePre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpSubBatchAssignment, sbaBlankAndNoneSkipCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight SUB_BATCH_ASSIGNMENT blank & __none__ skip: %v", err)
	}
	if sbaBlankAndNonePre.InvalidRows != 1 || sbaBlankAndNonePre.SkippedExistingRows != 1 || *sbaBlankAndNonePre.Rows[0].ErrorCode != csvimport.ErrCodeInvalidInput {
		t.Fatalf("expected 1 INVALID_INPUT and 1 SKIPPED_EXISTING, got %+v", sbaBlankAndNonePre)
	}

	sbaGoodCSV := strings.Join([]string{
		"enrollment_number,email,sub_batch,effective_at",
		"ENR-SB-1,,A2,2026-08-01T09:00:00Z",
		"ENR-SB-2,,__none__,2026-08-01T09:00:00Z",
		"ENR-SB-3,,A3,2026-08-01T09:00:00Z",
	}, "\n")
	sbaGoodPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpSubBatchAssignment, sbaGoodCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight SUB_BATCH_ASSIGNMENT good: %v", err)
	}
	if sbaGoodPre.ValidRows != 3 || len(sbaGoodPre.AutoCreateSubBatches) != 1 || sbaGoodPre.AutoCreateSubBatches[0].SubBatchName != "A3" {
		t.Fatalf("expected 3 valid and 1 auto_create_sub_batch A3, got %+v", sbaGoodPre)
	}
	if sbaGoodPre.AutoCreateSubBatches[0].AcademicGroupID == nil || *sbaGoodPre.AutoCreateSubBatches[0].AcademicGroupID != grpS1.ID {
		t.Fatalf("expected AcademicGroupID=%s on auto_create_sub_batches, got %+v", grpS1.ID, sbaGoodPre.AutoCreateSubBatches[0])
	}
	_, err = svc.Execute(ctx, auth.RoleManagement, csvimport.OpSubBatchAssignment, sbaGoodCSV, nil, false, false, csvimport.ImportOptions{})
	if cErr, ok := csvimport.AsError(err); !ok || cErr.Code != csvimport.ErrCodeAutoCreateConfirmationRequired {
		t.Fatalf("expected AUTO_CREATE_CONFIRMATION_REQUIRED on SUB_BATCH_ASSIGNMENT, got %v", err)
	}
	sbaExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpSubBatchAssignment, sbaGoodCSV, nil, false, true, csvimport.ImportOptions{})
	if err != nil || sbaExec.SucceededRows != 3 {
		t.Fatalf("Execute SUB_BATCH_ASSIGNMENT good: %+v err=%v", sbaExec, err)
	}
	rosterAfterSBA, err := acadSvc.GetAcademicGroupRoster(ctx, auth.SessionPrincipal{ActiveRole: auth.RoleAdmin}, grpS1.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupRoster after SBA: %v", err)
	}
	sbAfterSBA := make(map[string]string)
	for _, m := range rosterAfterSBA.Members {
		if m.SubBatch != nil {
			sbAfterSBA[m.EnrollmentNumber] = m.SubBatch.Name
		}
	}
	if sbAfterSBA["ENR-SB-1"] != "A2" || sbAfterSBA["ENR-SB-2"] != "" || sbAfterSBA["ENR-SB-3"] != "A3" {
		t.Fatalf("unexpected sub-batches after SBA: %+v", sbAfterSBA)
	}

	// CORRECTION with sub_batch:
	// - non-existent sub_batch fails (does not auto-create)
	// - same-group omitted preserves A2 (ENR-SB-1)
	// - same-group replacement updates in-place (ENR-SB-3: A3 -> A1)
	// - same-group __none__ clears (on ENR-SB-1 after)
	corrBadSBCSV := strings.Join([]string{
		"enrollment_number,email,college,specialization,batch,semester,sub_batch",
		"ENR-SB-1,,ENG,,2026,S1,MissingSB",
	}, "\n")
	corrBadSBPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpCorrection, corrBadSBCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight CORRECTION missing sub_batch: %v", err)
	}
	if corrBadSBPre.InvalidRows != 1 || len(corrBadSBPre.AutoCreateSubBatches) != 0 {
		t.Fatalf("expected 1 invalid and 0 auto-create sub-batches on CORRECTION, got %+v", corrBadSBPre)
	}

	corrMixCSV := strings.Join([]string{
		"enrollment_number,email,college,specialization,batch,semester,sub_batch",
		"ENR-SB-1,,ENG,,2026,S1,",   // omitted -> preserves A2
		"ENR-SB-3,,ENG,,2026,S1,A1", // replacement -> swaps A3->A1 in-place
	}, "\n")
	corrMixExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpCorrection, corrMixCSV, nil, false, false, csvimport.ImportOptions{})
	if err != nil || corrMixExec.SucceededRows != 2 {
		t.Fatalf("Execute CORRECTION mix: %+v err=%v", corrMixExec, err)
	}
	// Verify ENR-SB-1 kept A2 and ENR-SB-3 changed to A1
	rosterAfterCorr, err := acadSvc.GetAcademicGroupRoster(ctx, auth.SessionPrincipal{ActiveRole: auth.RoleAdmin}, grpS1.Slug)
	if err != nil {
		t.Fatalf("GetAcademicGroupRoster after correction: %v", err)
	}
	sbAfterCorr := make(map[string]string)
	for _, m := range rosterAfterCorr.Members {
		if m.SubBatch != nil {
			sbAfterCorr[m.EnrollmentNumber] = m.SubBatch.Name
		}
	}
	if sbAfterCorr["ENR-SB-1"] != "A2" || sbAfterCorr["ENR-SB-3"] != "A1" {
		t.Fatalf("unexpected sub-batches after correction: %+v", sbAfterCorr)
	}

	// Cross-group CORRECTION move: create S1-B cohort, move ENR-SB-3 with omitted sub_batch (clears old) and ENR-SB-1 with __none__ -> then move back.
	eng := "ENG"
	b2026 := "2026"
	s1b := "S1B"
	grpS1B, err := acadSvc.CreateAcademicGroup(ctx, academic.CreateAcademicGroupInput{
		Tiers:         map[string]*string{"college": &eng, "batch": &b2026, "semester": &s1b},
		EffectiveFrom: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("CreateAcademicGroup S1B: %v", err)
	}
	corrCrossCSV := strings.Join([]string{
		"enrollment_number,email,college,specialization,batch,semester,sub_batch",
		"ENR-SB-3,,ENG,,2026,S1B,",
	}, "\n")
	corrCrossExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpCorrection, corrCrossCSV, nil, false, false, csvimport.ImportOptions{})
	if err != nil || corrCrossExec.SucceededRows != 1 {
		t.Fatalf("Execute cross-group CORRECTION: %+v err=%v", corrCrossExec, err)
	}
	_ = grpS1B

	// PROGRESSION: reject effective_at <= active_sub_batch.started_at, then progress into S2 with sub_batch and check cohort_transitions.
	progBadSBMCSV := strings.Join([]string{
		"enrollment_number,email,college,specialization,batch,semester,sub_batch,effective_at,effective_from",
		"ENR-SB-1,,ENG,,2026,S2,B1,2026-08-01T09:00:00Z," + today,
	}, "\n")
	progBadPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpProgression, progBadSBMCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight PROGRESSION bad sub_batch date: %v", err)
	}
	if progBadPre.InvalidRows != 1 || *progBadPre.Rows[0].ErrorCode != csvimport.ErrCodeInvalidPlacementInterval {
		t.Fatalf("expected INVALID_PLACEMENT_INTERVAL vs active_sub_batch.started_at, got %+v", progBadPre.Rows[0])
	}

	progGoodCSV := strings.Join([]string{
		"enrollment_number,email,college,specialization,batch,semester,sub_batch,effective_at,effective_from",
		"ENR-SB-1,,ENG,,2026,S2,B1,2026-09-01T09:00:00Z," + today,
		"ENR-SB-3,,ENG,,2027,S2,B2,2026-09-01T09:00:00Z," + today,
	}, "\n")
	progGoodPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpProgression, progGoodCSV, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight PROGRESSION good: %v", err)
	}
	if len(progGoodPre.CohortTransitions) != 2 {
		t.Fatalf("expected 2 cohort_transitions, got %+v", progGoodPre.CohortTransitions)
	}
	intakeByLabel := make(map[string]bool)
	for _, ct := range progGoodPre.CohortTransitions {
		intakeByLabel[ct.TargetLabel] = ct.IsIntakeChange
	}
	if intakeByLabel["ENG / 2026 / S2"] != false || intakeByLabel["ENG / 2027 / S2"] != true {
		t.Fatalf("unexpected is_intake_change values: %+v", progGoodPre.CohortTransitions)
	}

	progExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpProgression, progGoodCSV, nil, true, true, csvimport.ImportOptions{})
	if err != nil || progExec.SucceededRows != 2 {
		t.Fatalf("Execute PROGRESSION good: %+v err=%v", progExec, err)
	}

	// STUDENT_CONCLUDE: reject effective_at <= active_sub_batch.started_at (2026-09-01), then conclude at 2026-10-01.
	concludeBadCSV := strings.Join([]string{
		"enrollment_number,email,effective_at",
		"ENR-SB-1,,2026-09-01T09:00:00Z",
	}, "\n")
	concludeBad, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpStudentConclude, concludeBadCSV, nil, csvimport.ImportOptions{})
	if err != nil || concludeBad.InvalidRows != 1 || *concludeBad.Rows[0].ErrorCode != csvimport.ErrCodeInvalidPlacementInterval {
		t.Fatalf("expected INVALID_PLACEMENT_INTERVAL on STUDENT_CONCLUDE vs active sub-batch, got %+v err=%v", concludeBad, err)
	}
	concludeGoodCSV := strings.Join([]string{
		"enrollment_number,email,effective_at",
		"ENR-SB-1,,2026-10-01T09:00:00Z",
	}, "\n")
	concludeExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentConclude, concludeGoodCSV, nil, false, false, csvimport.ImportOptions{})
	if err != nil || concludeExec.SucceededRows != 1 {
		t.Fatalf("Execute STUDENT_CONCLUDE with sub-batch auto-close: %+v err=%v", concludeExec, err)
	}
}

func TestProgressionCohortTransitionsAggregatesBeyondPreviewCap(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool, time.UTC)
	seedHierarchy(t, acadSvc)
	svc := csvimport.NewService(pool, acadSvc, time.UTC)

	today := time.Now().UTC().Format("2006-01-02")
	var onboardSB strings.Builder
	onboardSB.WriteString("name,email,enrollment_number,college,specialization,batch,semester,started_at,effective_from\n")
	var progSB strings.Builder
	progSB.WriteString("enrollment_number,email,college,specialization,batch,semester,effective_at,effective_from\n")

	for i := 1; i <= 205; i++ {
		num := pad3(i)
		onboardSB.WriteString("Stu " + num + ",agg" + num + "@inst.edu,ENR-AGG-" + num + ",ENG,,2025,S1,2026-01-10T09:00:00Z," + today + "\n")
		progSB.WriteString("ENR-AGG-" + num + ",,ENG,,2025,S2,2026-06-01T09:00:00Z," + today + "\n")
	}

	if _, err := svc.Execute(ctx, auth.RoleAdmin, csvimport.OpStudentOnboarding, onboardSB.String(), nil, true, false, csvimport.ImportOptions{}); err != nil {
		t.Fatalf("Execute onboard 205: %v", err)
	}

	pre, err := svc.Preflight(ctx, auth.RoleAdmin, csvimport.OpProgression, progSB.String(), nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight 205 progression: %v", err)
	}
	if !pre.PreviewTruncated || len(pre.Rows) != 200 || pre.ValidRows != 205 {
		t.Fatalf("expected PreviewTruncated=true with 200 preview rows and 205 valid rows, got truncated=%v len=%d valid=%d",
			pre.PreviewTruncated, len(pre.Rows), pre.ValidRows)
	}
	if len(pre.CohortTransitions) != 1 || pre.CohortTransitions[0].StudentCount != 205 || pre.CohortTransitions[0].IsIntakeChange {
		t.Fatalf("expected cohort_transitions student_count=205 (beyond 200 preview cap) and is_intake_change=false, got %+v", pre.CohortTransitions)
	}
}
