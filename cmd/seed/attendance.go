package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/boobachad/elearning/internal/apperr"
	"github.com/boobachad/elearning/internal/attendance"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/session"
)

type attendanceStatusSeedSpec struct {
	code           string
	label          string
	tone           string
	displayOrder   int
	deactivatePost bool
}

func attendanceStatusSpecs() []attendanceStatusSeedSpec {
	return []attendanceStatusSeedSpec{
		{code: "LATE", label: "Late", tone: attendance.ToneWarning, displayOrder: 30},
		{code: "MEDICAL", label: "Medical Leave", tone: attendance.ToneNeutral, displayOrder: 40},
		{code: "ON_DUTY", label: "On Duty", tone: attendance.TonePositive, displayOrder: 50},
		{code: "EXCUSED_LEGACY", label: "Excused (Legacy)", tone: attendance.ToneNeutral, displayOrder: 60, deactivatePost: true},
	}
}

func (d *seedDeps) ensureAttendanceStatuses(
	ctx context.Context,
	admin auth.SessionPrincipal,
) (map[string]attendance.Status, error) {
	existing, err := d.attendanceSvc.ListStatuses(ctx, admin, true)
	if err != nil {
		return nil, fmt.Errorf("list attendance statuses: %w", err)
	}
	byCode := make(map[string]attendance.Status, len(existing)+len(attendanceStatusSpecs()))
	for _, st := range existing {
		byCode[strings.ToUpper(st.Code)] = st
	}

	for _, spec := range attendanceStatusSpecs() {
		if _, ok := byCode[spec.code]; ok {
			continue
		}
		order := spec.displayOrder
		created, cErr := d.attendanceSvc.CreateStatus(ctx, admin, attendance.CreateStatusInput{
			Code:         spec.code,
			Label:        spec.label,
			Tone:         spec.tone,
			DisplayOrder: &order,
		})
		if cErr != nil {
			if apiErr, ok := apperr.As(cErr); ok && apiErr.Code == attendance.ErrCodeStatusAlreadyExists {
				continue
			}
			return nil, fmt.Errorf("create attendance status %s: %w", spec.code, cErr)
		}
		byCode[strings.ToUpper(created.Code)] = created
	}

	return byCode, nil
}

func (d *seedDeps) deactivateLegacyAttendanceStatuses(
	ctx context.Context,
	admin auth.SessionPrincipal,
	statuses map[string]attendance.Status,
) error {
	for _, spec := range attendanceStatusSpecs() {
		if !spec.deactivatePost {
			continue
		}
		st, ok := statuses[spec.code]
		if !ok || !st.IsActive {
			continue
		}
		updated, err := d.attendanceSvc.UpdateStatus(ctx, admin, st.ID, attendance.UpdateStatusInput{
			Label:        st.Label,
			Tone:         st.Tone,
			DisplayOrder: st.DisplayOrder,
			IsActive:     false,
		})
		if err != nil {
			return fmt.Errorf("deactivate legacy attendance status %s: %w", spec.code, err)
		}
		statuses[spec.code] = updated
	}
	return nil
}

type sessionAttendanceSeedRule struct {
	titleContains  string
	leaveUnmarked  int
	useLegacyFirst bool
	overrideReason string
}

func sessionAttendanceSeedRules() []sessionAttendanceSeedRule {
	return []sessionAttendanceSeedRule{
		// LIVE session with rich roll call taken
		{titleContains: "Trees, Heaps & Priority Queues"},
		{titleContains: "System Design Mock Interview"},
		// ENDED sessions: full taken + partial taken (with UNMARKED student)
		{titleContains: "DSA Lab A1: Pointer & Heap Trace"},
		{titleContains: "DSA Lab A2: Priority Queue Benchmarks"},
		{titleContains: "Gradient Boosting & Feature Attribution Lab", leaveUnmarked: 1},
		{titleContains: "UPI Settlement Rails"},
		{titleContains: "PostgreSQL MVCC"},
		// LOCKED sessions: historical roll calls + legacy inactive status + explicit admin override
		{
			titleContains:  "Raft Consensus & Replicated State Machines",
			useLegacyFirst: true,
			overrideReason: "Verified late medical certificate submitted to academic office",
		},
		{
			titleContains:  "DSA Lab A1: Binary Search & Recursion",
			overrideReason: "Backfilled historical roll call during institutional onboarding",
		},
		{
			titleContains:  "Applied ML Lab B1: Feature Scaling Drill",
			overrideReason: "Backfilled historical roll call during institutional onboarding",
		},
		{
			titleContains:  "Algorithmic Fairness & Model Cards",
			overrideReason: "Backfilled historical roll call during institutional onboarding",
		},
		{
			titleContains:  "Virtual Memory, TLB Shootdowns",
			overrideReason: "Backfilled historical roll call during institutional onboarding",
		},
		{
			titleContains:  "Multi-Head Self-Attention",
			overrideReason: "Backfilled historical roll call during institutional onboarding",
		},
		{
			titleContains:  "Linux epoll, io_uring",
			overrideReason: "Backfilled historical roll call during institutional onboarding",
		},
		{
			titleContains:  "Black-Scholes PDE",
			overrideReason: "Backfilled historical roll call during institutional onboarding",
		},
		{
			titleContains:  "Customer Discovery & Unit Economics",
			overrideReason: "Backfilled historical roll call during institutional onboarding",
		},
		{
			titleContains:  "Graph Algorithms: Strongly Connected Components",
			overrideReason: "Backfilled historical roll call during institutional onboarding",
		},
	}
}

func (d *seedDeps) ensureAttendanceRecords(
	ctx context.Context,
	admin auth.SessionPrincipal,
	statuses map[string]attendance.Status,
) (int, int, error) {
	sessionsRes, err := d.sessionSvc.ListSessions(ctx, admin, session.ListSessionsFilter{Limit: 200})
	if err != nil {
		return 0, 0, fmt.Errorf("list sessions for attendance seed: %w", err)
	}

	takenCount := 0
	totalMarks := 0
	for _, rule := range sessionAttendanceSeedRules() {
		sess, found := findSessionByTitleSubstring(sessionsRes.Items, rule.titleContains)
		if !found {
			continue
		}
		saved, err := d.seedOneSessionAttendance(ctx, admin, sess, rule, statuses)
		if err != nil {
			return 0, 0, err
		}
		if saved > 0 {
			takenCount++
			totalMarks += saved
		}
	}

	if err := d.deactivateLegacyAttendanceStatuses(ctx, admin, statuses); err != nil {
		return 0, 0, err
	}

	return takenCount, totalMarks, nil
}

func findSessionByTitleSubstring(items []session.SessionSummary, sub string) (session.SessionSummary, bool) {
	needle := strings.ToLower(sub)
	for _, item := range items {
		if strings.Contains(strings.ToLower(item.Title), needle) {
			return item, true
		}
	}
	return session.SessionSummary{}, false
}

func (d *seedDeps) seedOneSessionAttendance(
	ctx context.Context,
	admin auth.SessionPrincipal,
	sess session.SessionSummary,
	rule sessionAttendanceSeedRule,
	statuses map[string]attendance.Status,
) (int, error) {
	sheet, err := d.attendanceSvc.GetSessionAttendance(ctx, admin, sess.ID)
	if err != nil {
		return 0, fmt.Errorf("get session attendance %q: %w", sess.Title, err)
	}
	if sheet.State == attendance.StateTaken || len(sheet.Students) == 0 {
		marked := 0
		for _, stu := range sheet.Students {
			if stu.StatusID != nil {
				marked++
			}
		}
		return marked, nil
	}

	marks := buildSeedAttendanceMarks(sheet.Students, statuses, rule)
	if len(marks) == 0 {
		return 0, nil
	}

	var overridePtr *string
	if sheet.LifecycleState == session.LifecycleLocked {
		reason := rule.overrideReason
		if reason == "" {
			reason = "Backfilled historical attendance record during seed"
		}
		overridePtr = &reason
	}

	res, err := d.attendanceSvc.SaveSessionAttendance(ctx, admin, sess.ID, attendance.SaveSessionAttendanceInput{
		Marks:          marks,
		OverrideReason: overridePtr,
	})
	if err != nil {
		return 0, fmt.Errorf("save attendance for %q: %w", sess.Title, err)
	}
	return res.SavedCount, nil
}

func buildSeedAttendanceMarks(
	students []attendance.SessionStudentRow,
	statuses map[string]attendance.Status,
	rule sessionAttendanceSeedRule,
) []attendance.MarkInput {
	limit := len(students) - rule.leaveUnmarked
	if limit <= 0 {
		return nil
	}

	presentID := statuses["PRESENT"].ID
	absentID := statuses["ABSENT"].ID
	lateID := pickStatusID(statuses, "LATE", presentID)
	medicalID := pickStatusID(statuses, "MEDICAL", absentID)
	onDutyID := pickStatusID(statuses, "ON_DUTY", presentID)
	legacyID := pickStatusID(statuses, "EXCUSED_LEGACY", medicalID)

	marks := make([]attendance.MarkInput, 0, limit)
	for i := range limit {
		stu := students[i]
		statusID := presentID
		note := ""

		switch {
		case rule.useLegacyFirst && i == 0 && statuses["EXCUSED_LEGACY"].IsActive:
			statusID = legacyID
			note = "Approved prior-term excused absence (legacy taxonomy)"
		case i%7 == 5:
			statusID = absentID
		case i%7 == 4:
			statusID = lateID
			note = "Arrived 10 min after lecture start"
		case i%11 == 8:
			statusID = medicalID
			note = "Clinic slip verified"
		case i%13 == 9:
			statusID = onDutyID
			note = "Representing department at symposium"
		}

		marks = append(marks, attendance.MarkInput{
			StudentID: stu.StudentID,
			StatusID:  statusID,
			Note:      note,
		})
	}
	return marks
}

func pickStatusID(statuses map[string]attendance.Status, code string, fallback uuid.UUID) uuid.UUID {
	if st, ok := statuses[code]; ok && st.ID != uuid.Nil {
		return st.ID
	}
	return fallback
}
