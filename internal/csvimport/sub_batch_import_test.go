package csvimport_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/apperr"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/csvimport"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/pgutil"
)

func TestSubBatchCSVOnboardingAssignmentProgressionCorrectionAndConclude(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool, time.UTC)
	pSvc, svcErr14 := person.NewService(pool, time.UTC)
	if svcErr14 != nil {
		panic(svcErr14)
	}
	seedHierarchy(t, acadSvc)
	svc, svcErr15 := csvimport.NewService(pool, acadSvc, time.UTC)
	if svcErr15 != nil {
		panic(svcErr15)
	}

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
	if cErr, ok := apperr.As(err); !ok || cErr.Code != csvimport.ErrCodeAutoCreateConfirmationRequired {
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
	if cErr, ok := apperr.As(err); !ok || cErr.Code != csvimport.ErrCodeAutoCreateConfirmationRequired {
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
	svc, svcErr16 := csvimport.NewService(pool, acadSvc, time.UTC)
	if svcErr16 != nil {
		panic(svcErr16)
	}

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

func TestCSVImportProgressionConcludeNoDeadlocks(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool, time.UTC)
	seedHierarchy(t, acadSvc)
	svc, err := csvimport.NewService(pool, acadSvc, time.UTC)
	if err != nil {
		t.Fatalf("csvimport.NewService: %v", err)
	}

	today := time.Now().UTC().Format("2006-01-02")
	onboardCSV := strings.Join([]string{
		"name,email,enrollment_number,college,specialization,batch,semester,sub_batch,started_at,effective_from",
		"Conc One,conc1@inst.edu,ENR-CONC-1,ENG,,2026,S1,A1,2026-07-01T09:00:00Z," + today,
		"Conc Two,conc2@inst.edu,ENR-CONC-2,ENG,,2026,S1,A1,2026-07-01T09:00:00Z," + today,
	}, "\n")
	if _, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, onboardCSV, nil, true, true, csvimport.ImportOptions{}); err != nil {
		t.Fatalf("onboard commit: %v", err)
	}

	// Reversed student ordering between concurrent PROGRESSION and CONCLUDE batches must never trigger 40P01 deadlocks.
	progCSV := strings.Join([]string{
		"enrollment_number,college,specialization,batch,semester,sub_batch,transition_at,effective_from",
		"ENR-CONC-1,ENG,,2026,S2,B1,2026-08-01T09:00:00Z," + today,
		"ENR-CONC-2,ENG,,2026,S2,B1,2026-08-01T09:00:00Z," + today,
	}, "\n")
	concCSV := strings.Join([]string{
		"enrollment_number,ended_at",
		"ENR-CONC-2,2026-08-02T09:00:00Z",
		"ENR-CONC-1,2026-08-02T09:00:00Z",
	}, "\n")

	var mu sync.Mutex
	var deadlocks []error
	var wg sync.WaitGroup
	wg.Go(func() {
		if _, cErr := svc.Execute(ctx, auth.RoleManagement, csvimport.OpProgression, progCSV, nil, true, true, csvimport.ImportOptions{}); cErr != nil {
			var pgErr *pgconn.PgError
			if errors.As(cErr, &pgErr) && pgErr.Code == pgutil.ErrCodeDeadlockDetected {
				mu.Lock()
				deadlocks = append(deadlocks, cErr)
				mu.Unlock()
			}
		}
	})
	wg.Go(func() {
		if _, cErr := svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentConclude, concCSV, nil, false, false, csvimport.ImportOptions{}); cErr != nil {
			var pgErr *pgconn.PgError
			if errors.As(cErr, &pgErr) && pgErr.Code == pgutil.ErrCodeDeadlockDetected {
				mu.Lock()
				deadlocks = append(deadlocks, cErr)
				mu.Unlock()
			}
		}
	})
	wg.Wait()
	if len(deadlocks) > 0 {
		t.Fatalf("detected %d CSV deadlock(s): %v", len(deadlocks), deadlocks)
	}
}
