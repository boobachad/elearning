package csvimport_test

import (
	"context"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/csvimport"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
	"github.com/google/uuid"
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
	acadSvc := academic.NewService(pool)
	seedHierarchy(t, acadSvc)
	svc := csvimport.NewService(pool, acadSvc)

	templates, err := svc.ListTemplates(ctx, auth.RoleManagement)
	if err != nil {
		t.Fatalf("ListTemplates: %v", err)
	}
	if len(templates) != 7 {
		t.Fatalf("expected 7 templates, got %d", len(templates))
	}

	for _, tmpl := range templates {
		filename, content, dlErr := svc.DownloadTemplate(ctx, auth.RoleAdmin, tmpl.Operation)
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
	_, err = svc.Preflight(ctx, auth.RoleAdmin, csvimport.OpStudentOnboarding, "wrong,headers\n1,2\n", nil)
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
	acadSvc := academic.NewService(pool)
	pSvc := person.NewService(pool)
	seedHierarchy(t, acadSvc)
	svc := csvimport.NewService(pool, acadSvc)

	today := time.Now().UTC().Format("2006-01-02")

	// ACADEMIC_GROUP_CREATE with BOM and duplicate row in file.
	groupCSV := csvimport.UTF8BOM + strings.Join([]string{
		"college,specialization,batch,semester,effective_from,effective_to",
		"ENG,,2024,S1," + today + ",",
		"ENG,,2024,S1," + today + ",",
	}, "\n")
	grpExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpAcademicGroupCreate, groupCSV, nil, false)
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

	pre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, stuCSV, nil)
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
	_, err = svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, stuCSV, nil, false)
	if cErr, ok := csvimport.AsError(err); !ok || cErr.Code != csvimport.ErrCodeAutoCreateConfirmationRequired {
		t.Fatalf("expected AUTO_CREATE_CONFIRMATION_REQUIRED, got %v", err)
	}

	execRes, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, stuCSV, nil, true)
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
	progPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpProgression, progCSV, nil)
	if err != nil {
		t.Fatalf("Preflight PROGRESSION: %v", err)
	}
	if len(progPre.AutoCreateGroups) != 1 || progPre.AutoCreateGroups[0].Label != "ENG / 2024 / S3" {
		t.Fatalf("expected auto-create S3, got %+v", progPre.AutoCreateGroups)
	}
	progExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpProgression, progCSV, nil, true)
	if err != nil || progExec.SucceededRows != 1 {
		t.Fatalf("Execute PROGRESSION: %+v (%v)", progExec, err)
	}

	// CORRECTION must not auto-create missing target group; existing S1 succeeds and preserves started_at.
	corrMissingCSV := strings.Join([]string{
		"enrollment_number,email,college,specialization,batch,semester",
		",alice@inst.edu,ENG,,2024,S9",
	}, "\n")
	corrMissingPre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpCorrection, corrMissingCSV, nil)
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
	corrExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpCorrection, corrValidCSV, nil, false)
	if err != nil || corrExec.SucceededRows != 1 {
		t.Fatalf("Execute CORRECTION valid: %+v (%v)", corrExec, err)
	}
}

func TestEmployeeDualRoleSubjectContextAndSpecialGroupCSV(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool)
	pSvc := person.NewService(pool)
	seedHierarchy(t, acadSvc)
	svc := csvimport.NewService(pool, acadSvc)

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
	mgmtExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpEmployeeOnboarding, empCSV, nil, false)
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
	adminExec, err := svc.Execute(ctx, auth.RoleAdmin, csvimport.OpEmployeeOnboarding, adminEmpCSV, nil, false)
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
	if _, err := svc.Preflight(ctx, auth.RoleAdmin, csvimport.OpSubjectContextAssignment, subjCSV, nil); err == nil {
		t.Fatalf("expected error when academic_group_ids is empty")
	}

	subjMismatchCSV := strings.Join([]string{
		"subject_code,subject_name",
		"CS101,Wrong Name",
		"CS102,Databases",
	}, "\n")
	subjExec, err := svc.Execute(ctx, auth.RoleAdmin, csvimport.OpSubjectContextAssignment, subjMismatchCSV, []uuid.UUID{grp.ID}, false)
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
	sgExec, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpSpecialGroupMembership, sgCSV, nil, false)
	if err != nil {
		t.Fatalf("Execute SPECIAL_GROUP_MEMBERSHIP: %v", err)
	}
	if sgExec.SucceededRows != 1 || sgExec.FailedRows != 1 || *sgExec.Results[1].ErrorCode != csvimport.ErrCodeDuplicateInFile {
		t.Fatalf("expected 1 succeeded and 1 intra-file duplicate, got %+v", sgExec)
	}
}
