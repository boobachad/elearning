package attendance

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/apperr"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/pgutil"
	"github.com/boobachad/elearning/internal/session"
	"github.com/boobachad/elearning/internal/slugutil"
	"github.com/boobachad/elearning/internal/storage"
)

var (
	statusCodeRe = regexp.MustCompile(`^[A-Z0-9_]{2,32}$`)
	validTones   = map[string]struct{}{
		TonePositive: {},
		ToneNegative: {},
		ToneWarning:  {},
		ToneNeutral:  {},
	}
)

// Service implements per-session attendance, configurable statuses, and cohort/student summaries.
type Service struct {
	pool     *pgxpool.Pool
	queries  *db.Queries
	academic *academic.Service
}

// NewService constructs a concrete attendance Service.
func NewService(pool *pgxpool.Pool, academicSvc *academic.Service) (*Service, error) {
	if pool == nil {
		return nil, errors.New("attendance: pool is required")
	}
	if academicSvc == nil {
		return nil, errors.New("attendance: academic service is required")
	}
	return &Service{
		pool:     pool,
		queries:  db.New(pool),
		academic: academicSvc,
	}, nil
}

// ListStatuses returns active attendance statuses (or all statuses when includeInactive is true for ADMIN/MANAGEMENT).
func (s *Service) ListStatuses(ctx context.Context, viewer auth.SessionPrincipal, includeInactive bool) ([]Status, error) {
	if includeInactive && viewer.ActiveRole != auth.RoleAdmin && viewer.ActiveRole != auth.RoleManagement {
		includeInactive = false
	}
	rows, err := s.queries.ListAttendanceStatuses(ctx, includeInactive)
	if err != nil {
		return nil, fmt.Errorf("list attendance statuses: %w", err)
	}
	return mapStatusRows(rows)
}

// CreateStatus creates a custom attendance status (ADMIN/MANAGEMENT only).
func (s *Service) CreateStatus(ctx context.Context, actor auth.SessionPrincipal, input CreateStatusInput) (Status, error) {
	if err := requireAdminOrMgmt(actor); err != nil {
		return Status{}, err
	}
	code := strings.ToUpper(strings.TrimSpace(input.Code))
	if !statusCodeRe.MatchString(code) {
		return Status{}, badRequestError(ErrCodeBadRequest, "Status code must be 2–32 uppercase alphanumeric or underscore characters")
	}
	if code == "UNMARKED" {
		return Status{}, badRequestError(ErrCodeBadRequest, "Status code UNMARKED is reserved")
	}
	label, err := validateStatusLabel(input.Label)
	if err != nil {
		return Status{}, err
	}
	tone, err := validateStatusTone(input.Tone)
	if err != nil {
		return Status{}, err
	}
	displayOrder := 100
	if input.DisplayOrder != nil {
		displayOrder = *input.DisplayOrder
	}
	displayOrder32, err := toInt32DisplayOrder(displayOrder)
	if err != nil {
		return Status{}, err
	}

	row, err := s.queries.CreateAttendanceStatus(ctx, db.CreateAttendanceStatusParams{
		Code:         code,
		Label:        label,
		Tone:         tone,
		DisplayOrder: displayOrder32,
	})
	if err != nil {
		if pgutil.IsUniqueViolation(err) {
			return Status{}, conflictError(ErrCodeStatusAlreadyExists, "An attendance status with this code already exists")
		}
		return Status{}, fmt.Errorf("create attendance status: %w", err)
	}
	return mapStatusRow(row)
}

// UpdateStatus updates label, tone, display_order, or active state for an attendance status (ADMIN/MANAGEMENT only).
func (s *Service) UpdateStatus(ctx context.Context, actor auth.SessionPrincipal, id uuid.UUID, input UpdateStatusInput) (Status, error) {
	if err := requireAdminOrMgmt(actor); err != nil {
		return Status{}, err
	}
	label, err := validateStatusLabel(input.Label)
	if err != nil {
		return Status{}, err
	}
	tone, err := validateStatusTone(input.Tone)
	if err != nil {
		return Status{}, err
	}

	existing, err := s.queries.GetAttendanceStatusByID(ctx, pgutil.UUID(id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Status{}, notFoundError("Attendance status not found")
		}
		return Status{}, fmt.Errorf("load attendance status: %w", err)
	}
	if existing.IsSystem && !input.IsActive {
		return Status{}, badRequestError(ErrCodeSystemStatusProtected, "System attendance statuses cannot be deactivated")
	}

	displayOrder32, err := toInt32DisplayOrder(input.DisplayOrder)
	if err != nil {
		return Status{}, err
	}

	updated, err := s.queries.UpdateAttendanceStatus(ctx, db.UpdateAttendanceStatusParams{
		ID:           pgutil.UUID(id),
		Label:        label,
		Tone:         tone,
		DisplayOrder: displayOrder32,
		IsActive:     input.IsActive,
	})
	if err != nil {
		return Status{}, fmt.Errorf("update attendance status: %w", err)
	}
	return mapStatusRow(updated)
}

// GetSessionAttendance returns the point-in-time eligible roll-call sheet and current marks for staff.
func (s *Service) GetSessionAttendance(ctx context.Context, viewer auth.SessionPrincipal, sessionID uuid.UUID) (SessionAttendance, error) {
	sess, err := s.queries.GetTeachingSessionByID(ctx, pgutil.UUID(sessionID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SessionAttendance{}, notFoundError("Teaching session not found")
		}
		return SessionAttendance{}, fmt.Errorf("load teaching session: %w", err)
	}
	if err := ensureStaffSessionAccess(ctx, s.queries, db.GetSessionAuthAndLockStateRow{
		ID:             sess.ID,
		GroupType:      sess.GroupType,
		InstructorID:   sess.InstructorID,
		EndedAt:        sess.EndedAt,
		LifecycleState: sess.LifecycleState,
	}, viewer); err != nil {
		return SessionAttendance{}, err
	}

	return s.buildSessionAttendance(ctx, sess.ID, sessionID, sess.LifecycleState)
}

// SaveSessionAttendance validates and bulk-upserts attendance marks for a session in a single transaction.
func (s *Service) SaveSessionAttendance(
	ctx context.Context,
	actor auth.SessionPrincipal,
	sessionID uuid.UUID,
	input SaveSessionAttendanceInput,
) (SaveSessionAttendanceResult, error) {
	var txRes saveAttendanceTxResult
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		var txErr error
		txRes, txErr = s.saveSessionAttendanceTx(ctx, s.queries.WithTx(tx), actor, sessionID, input)
		return txErr
	})
	if err != nil {
		return SaveSessionAttendanceResult{}, err
	}

	return SaveSessionAttendanceResult{
		Attendance:     txRes.attendance,
		WasOverride:    txRes.wasOverride,
		OverrideReason: txRes.overrideReason,
		SavedCount:     txRes.savedCount,
		RemovedCount:   txRes.removedCount,
	}, nil
}

type saveAttendanceTxResult struct {
	attendance     SessionAttendance
	wasOverride    bool
	overrideReason string
	savedCount     int
	removedCount   int
}

func (s *Service) saveSessionAttendanceTx(
	ctx context.Context,
	qtx *db.Queries,
	actor auth.SessionPrincipal,
	sessionID uuid.UUID,
	input SaveSessionAttendanceInput,
) (saveAttendanceTxResult, error) {
	locked, err := qtx.GetTeachingSessionForUpdate(ctx, pgutil.UUID(sessionID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return saveAttendanceTxResult{}, notFoundError("Teaching session not found")
		}
		return saveAttendanceTxResult{}, fmt.Errorf("lock teaching session: %w", err)
	}
	if err := ensureStaffSessionAccess(ctx, qtx, db.GetSessionAuthAndLockStateRow{
		ID:             locked.ID,
		GroupType:      locked.GroupType,
		InstructorID:   locked.InstructorID,
		EndedAt:        locked.EndedAt,
		LifecycleState: locked.LifecycleState,
	}, actor); err != nil {
		return saveAttendanceTxResult{}, err
	}

	wasOverride, overrideReason, err := checkSessionAttendanceLock(locked.LifecycleState, actor, input.OverrideReason)
	if err != nil {
		return saveAttendanceTxResult{}, err
	}
	marks, removeIDs, err := normalizeSaveAttendanceInput(input)
	if err != nil {
		return saveAttendanceTxResult{}, err
	}
	if err := validateMarksEligibilityAndStatusesTx(ctx, qtx, locked.ID, marks); err != nil {
		return saveAttendanceTxResult{}, err
	}

	removedCount, err := applyAttendanceMutationsTx(ctx, qtx, locked.ID, actor.PersonID, marks, removeIDs)
	if err != nil {
		return saveAttendanceTxResult{}, err
	}
	if len(marks) > 0 || removedCount > 0 {
		if err := syncSessionAttendanceStateTx(ctx, qtx, locked.ID, actor.PersonID); err != nil {
			return saveAttendanceTxResult{}, err
		}
	}
	sheet, err := s.buildSessionAttendanceWithQueries(ctx, qtx, locked.ID, sessionID, locked.LifecycleState)
	if err != nil {
		return saveAttendanceTxResult{}, err
	}
	return saveAttendanceTxResult{
		attendance:     sheet,
		wasOverride:    wasOverride,
		overrideReason: overrideReason,
		savedCount:     len(marks),
		removedCount:   removedCount,
	}, nil
}

func applyAttendanceMutationsTx(
	ctx context.Context,
	qtx *db.Queries,
	sessionPG pgtype.UUID,
	actorID uuid.UUID,
	marks []MarkInput,
	removeIDs []uuid.UUID,
) (int, error) {
	if len(marks) > 0 {
		studentPGs, statusPGs, notes := splitMarkColumns(marks)
		if _, err := qtx.UpsertSessionAttendanceBatch(ctx, db.UpsertSessionAttendanceBatchParams{
			SessionID:  sessionPG,
			MarkedBy:   pgutil.UUID(actorID),
			StudentIds: studentPGs,
			StatusIds:  statusPGs,
			Notes:      notes,
		}); err != nil {
			return 0, fmt.Errorf("upsert session attendance batch: %w", err)
		}
	}
	if len(removeIDs) == 0 {
		return 0, nil
	}
	n, err := qtx.DeleteSessionAttendanceBatch(ctx, db.DeleteSessionAttendanceBatchParams{
		SessionID:  sessionPG,
		StudentIds: pgutil.UUIDSlice(removeIDs),
	})
	if err != nil {
		return 0, fmt.Errorf("delete session attendance batch: %w", err)
	}
	return int(n), nil
}

func syncSessionAttendanceStateTx(ctx context.Context, qtx *db.Queries, sessionPG pgtype.UUID, actorID uuid.UUID) error {
	rowCount, err := qtx.CountSessionAttendanceRows(ctx, sessionPG)
	if err != nil {
		return fmt.Errorf("count session attendance rows: %w", err)
	}
	if rowCount > 0 {
		if _, err := qtx.UpsertSessionAttendanceStateTaken(ctx, db.UpsertSessionAttendanceStateTakenParams{
			SessionID: sessionPG,
			TakenBy:   pgutil.UUID(actorID),
		}); err != nil {
			return fmt.Errorf("mark session attendance taken: %w", err)
		}
		return nil
	}
	if _, err := qtx.MarkSessionAttendanceNotTaken(ctx, db.MarkSessionAttendanceNotTakenParams{
		SessionID:     sessionPG,
		LastUpdatedBy: pgutil.UUID(actorID),
	}); err != nil {
		return fmt.Errorf("mark session attendance not taken: %w", err)
	}
	return nil
}

func toInt32DisplayOrder(v int) (int32, error) {
	if v < math.MinInt32 || v > math.MaxInt32 {
		return 0, badRequestError(ErrCodeBadRequest, "Display order is out of range")
	}
	return int32(v), nil
}

// GetMySessionAttendance returns the student's own attendance status for an eligible session.
func (s *Service) GetMySessionAttendance(ctx context.Context, viewer auth.SessionPrincipal, sessionID uuid.UUID) (StudentSessionAttendance, error) {
	if viewer.ActiveRole != auth.RoleStudent {
		return StudentSessionAttendance{}, forbiddenError("Only students may access self session attendance")
	}
	if _, err := s.queries.GetTeachingSessionByID(ctx, pgutil.UUID(sessionID)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return StudentSessionAttendance{}, notFoundError("Teaching session not found")
		}
		return StudentSessionAttendance{}, fmt.Errorf("load teaching session: %w", err)
	}
	eligible, err := s.queries.IsStudentPointInTimeEligibleForSession(ctx, db.IsStudentPointInTimeEligibleForSessionParams{
		ID:        pgutil.UUID(sessionID),
		StudentID: pgutil.UUID(viewer.PersonID),
	})
	if err != nil {
		return StudentSessionAttendance{}, fmt.Errorf("check student session eligibility: %w", err)
	}
	if !eligible {
		return StudentSessionAttendance{}, forbiddenError("Student is not eligible for this teaching session")
	}

	state, err := s.queries.GetSessionAttendanceState(ctx, pgutil.UUID(sessionID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return StudentSessionAttendance{Taken: false}, nil
		}
		return StudentSessionAttendance{}, fmt.Errorf("load session attendance state: %w", err)
	}
	if state.Status != StateTaken {
		return StudentSessionAttendance{Taken: false}, nil
	}

	mark, err := s.queries.GetStudentSessionAttendance(ctx, db.GetStudentSessionAttendanceParams{
		SessionID: pgutil.UUID(sessionID),
		StudentID: pgutil.UUID(viewer.PersonID),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return StudentSessionAttendance{Taken: true}, nil
		}
		return StudentSessionAttendance{}, fmt.Errorf("load student session attendance: %w", err)
	}
	statusID, err := pgutil.UUIDFromPG(mark.StatusID)
	if err != nil {
		return StudentSessionAttendance{}, fmt.Errorf("decode status id: %w", err)
	}
	note := mark.Note
	markedAt := mark.MarkedAt.Time.UTC()
	return StudentSessionAttendance{
		Taken: true,
		Status: &StatusRef{
			ID:    statusID,
			Code:  mark.StatusCode,
			Label: mark.StatusLabel,
			Tone:  mark.StatusTone,
		},
		Note:     &note,
		MarkedAt: &markedAt,
	}, nil
}

// GetMyAttendanceSummary returns the student's self-only raw counts, Largest Remainder percentages, and taken session log.
func (s *Service) GetMyAttendanceSummary(ctx context.Context, viewer auth.SessionPrincipal, filter StudentAttendanceFilter) (StudentAttendanceSummary, error) {
	if viewer.ActiveRole != auth.RoleStudent {
		return StudentAttendanceSummary{}, forbiddenError("Only students may access self attendance summary")
	}

	allStatuses, err := s.queries.ListAttendanceStatuses(ctx, true)
	if err != nil {
		return StudentAttendanceSummary{}, fmt.Errorf("list attendance statuses: %w", err)
	}
	statuses, err := mapStatusRows(allStatuses)
	if err != nil {
		return StudentAttendanceSummary{}, err
	}

	rows, err := s.queries.ListStudentTakenAttendanceRows(ctx, db.ListStudentTakenAttendanceRowsParams{
		StudentID:       pgutil.UUID(viewer.PersonID),
		SubjectID:       optionalPGUUID(filter.SubjectID),
		AcademicGroupID: optionalPGUUID(filter.AcademicGroupID),
	})
	if err != nil {
		return StudentAttendanceSummary{}, fmt.Errorf("list student taken attendance rows: %w", err)
	}

	countsByStatus := make(map[uuid.UUID]int, len(statuses))
	history := make([]StudentAttendanceHistoryItem, 0, len(rows))
	for _, r := range rows {
		item, statusID, mapErr := mapStudentHistoryRow(r)
		if mapErr != nil {
			return StudentAttendanceSummary{}, mapErr
		}
		if statusID != nil {
			countsByStatus[*statusID]++
		}
		history = append(history, item)
	}

	statusCounts := buildStatusCounts(statuses, countsByStatus, len(rows))
	return StudentAttendanceSummary{
		SessionsConducted: len(rows),
		StatusCounts:      statusCounts,
		Sessions:          history,
	}, nil
}

// GetCohortAttendance returns the paginated staff attendance matrix for an academic group.
func (s *Service) GetCohortAttendance(ctx context.Context, viewer auth.SessionPrincipal, groupSlug string, filter CohortAttendanceFilter) (CohortAttendanceResult, error) {
	if viewer.ActiveRole == auth.RoleStudent {
		return CohortAttendanceResult{}, forbiddenError("Students cannot view cohort attendance matrices")
	}
	detail, err := s.academic.GetAcademicGroupBySlug(ctx, viewer, groupSlug)
	if err != nil {
		return CohortAttendanceResult{}, err
	}

	limit := filter.Limit
	if limit <= 0 {
		limit = defaultCohortLimit
	}
	if limit > maxCohortLimit {
		limit = maxCohortLimit
	}
	offset := min(max(filter.Offset, 0), math.MaxInt32)
	searchLike := escapeSearchLike(filter.Search)

	totalCount, err := s.queries.CountCohortAttendanceStudents(ctx, db.CountCohortAttendanceStudentsParams{
		AcademicGroupID: pgutil.UUID(detail.ID),
		SubBatchID:      optionalPGUUID(filter.SubBatchID),
		SearchLike:      searchLike,
	})
	if err != nil {
		return CohortAttendanceResult{}, fmt.Errorf("count cohort attendance students: %w", err)
	}

	studentRows, err := s.queries.ListCohortAttendanceStudents(ctx, db.ListCohortAttendanceStudentsParams{
		AcademicGroupID: pgutil.UUID(detail.ID),
		SubBatchID:      optionalPGUUID(filter.SubBatchID),
		SearchLike:      searchLike,
		PageLimit:       int32(limit),
		PageOffset:      int32(offset),
	})
	if err != nil {
		return CohortAttendanceResult{}, fmt.Errorf("list cohort attendance students: %w", err)
	}

	allStatusRows, err := s.queries.ListAttendanceStatuses(ctx, true)
	if err != nil {
		return CohortAttendanceResult{}, fmt.Errorf("list attendance statuses: %w", err)
	}
	allStatuses, err := mapStatusRows(allStatusRows)
	if err != nil {
		return CohortAttendanceResult{}, err
	}
	activeStatuses := filterActiveStatuses(allStatuses)

	items, err := s.aggregateCohortStudentRows(ctx, detail.ID, studentRows, allStatuses, filter)
	if err != nil {
		return CohortAttendanceResult{}, err
	}

	return CohortAttendanceResult{
		AcademicGroupID:        detail.ID,
		AcademicGroupLabel:     detail.Label,
		AcademicGroupSlug:      detail.Slug,
		UnassignedStudentCount: detail.UnassignedStudentCount,
		Statuses:               activeStatuses,
		Items:                  items,
		TotalCount:             int(totalCount),
		Limit:                  limit,
		Offset:                 offset,
	}, nil
}

func (s *Service) buildSessionAttendance(ctx context.Context, sessionPG pgtype.UUID, sessionID uuid.UUID, lifecycle string) (SessionAttendance, error) {
	return s.buildSessionAttendanceWithQueries(ctx, s.queries, sessionPG, sessionID, lifecycle)
}

func (s *Service) buildSessionAttendanceWithQueries(ctx context.Context, q *db.Queries, sessionPG pgtype.UUID, sessionID uuid.UUID, lifecycle string) (SessionAttendance, error) {
	stateVal := StateNotTaken
	var takenAt, lastUpdatedAt *time.Time
	stRow, err := q.GetSessionAttendanceState(ctx, sessionPG)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return SessionAttendance{}, fmt.Errorf("load session attendance state: %w", err)
	}
	if err == nil {
		stateVal = stRow.Status
		if stRow.TakenAt.Valid {
			t := stRow.TakenAt.Time.UTC()
			takenAt = &t
		}
		if stRow.LastUpdatedAt.Valid {
			t := stRow.LastUpdatedAt.Time.UTC()
			lastUpdatedAt = &t
		}
	}

	statusRows, err := q.ListAttendanceStatuses(ctx, false)
	if err != nil {
		return SessionAttendance{}, fmt.Errorf("list active attendance statuses: %w", err)
	}
	statuses, err := mapStatusRows(statusRows)
	if err != nil {
		return SessionAttendance{}, err
	}

	eligibleRows, err := q.ListEligibleStudentsForSession(ctx, sessionPG)
	if err != nil {
		return SessionAttendance{}, fmt.Errorf("list eligible students: %w", err)
	}
	markRows, err := q.ListSessionAttendanceMarks(ctx, sessionPG)
	if err != nil {
		return SessionAttendance{}, fmt.Errorf("list session attendance marks: %w", err)
	}
	marksByStudent := make(map[uuid.UUID]db.ListSessionAttendanceMarksRow, len(markRows))
	for _, mr := range markRows {
		sid, uErr := pgutil.UUIDFromPG(mr.StudentID)
		if uErr != nil {
			return SessionAttendance{}, fmt.Errorf("decode mark student_id: %w", uErr)
		}
		marksByStudent[sid] = mr
	}

	agLabels, err := s.resolveAcademicGroupLabels(ctx, eligibleRows)
	if err != nil {
		return SessionAttendance{}, err
	}

	students := make([]SessionStudentRow, 0, len(eligibleRows))
	for _, er := range eligibleRows {
		row, mapErr := mergeEligibleStudentRow(er, marksByStudent, agLabels)
		if mapErr != nil {
			return SessionAttendance{}, mapErr
		}
		students = append(students, row)
	}
	sortSessionStudentRows(students)

	return SessionAttendance{
		SessionID:      sessionID,
		LifecycleState: lifecycle,
		State:          stateVal,
		TakenAt:        takenAt,
		LastUpdatedAt:  lastUpdatedAt,
		Statuses:       statuses,
		Students:       students,
	}, nil
}

func (s *Service) resolveAcademicGroupLabels(ctx context.Context, rows []db.ListEligibleStudentsForSessionRow) (map[uuid.UUID]string, error) {
	seen := make(map[uuid.UUID]struct{})
	ids := make([]uuid.UUID, 0)
	for _, r := range rows {
		if !r.AcademicGroupID.Valid {
			continue
		}
		id, err := pgutil.UUIDFromPG(r.AcademicGroupID)
		if err != nil {
			return nil, fmt.Errorf("decode academic_group_id: %w", err)
		}
		if _, ok := seen[id]; !ok {
			seen[id] = struct{}{}
			ids = append(ids, id)
		}
	}
	labels := make(map[uuid.UUID]string, len(ids))
	if len(ids) == 0 {
		return labels, nil
	}
	adminViewer := auth.SessionPrincipal{ActiveRole: auth.RoleAdmin}
	groups, err := s.academic.ResolveAcademicGroupsByIDs(ctx, adminViewer, ids)
	if err != nil {
		return nil, fmt.Errorf("resolve academic group labels: %w", err)
	}
	for _, g := range groups.Items {
		labels[g.ID] = g.Label
	}
	return labels, nil
}

func (s *Service) aggregateCohortStudentRows(
	ctx context.Context,
	academicGroupID uuid.UUID,
	studentRows []db.ListCohortAttendanceStudentsRow,
	allStatuses []Status,
	filter CohortAttendanceFilter,
) ([]CohortAttendanceStudentRow, error) {
	items := make([]CohortAttendanceStudentRow, 0, len(studentRows))
	if len(studentRows) == 0 {
		return items, nil
	}

	studentIDs := make([]uuid.UUID, 0, len(studentRows))
	for _, sr := range studentRows {
		id, err := pgutil.UUIDFromPG(sr.StudentID)
		if err != nil {
			return nil, fmt.Errorf("decode cohort student_id: %w", err)
		}
		studentIDs = append(studentIDs, id)
	}

	takenRows, err := s.queries.ListCohortTakenSessionsForStudents(ctx, db.ListCohortTakenSessionsForStudentsParams{
		AcademicGroupID: pgutil.UUID(academicGroupID),
		StudentIds:      pgutil.UUIDSlice(studentIDs),
		SubjectID:       optionalPGUUID(filter.SubjectID),
		SubBatchID:      optionalPGUUID(filter.SubBatchID),
	})
	if err != nil {
		return nil, fmt.Errorf("list cohort taken sessions: %w", err)
	}

	type studentAgg struct {
		seenSessions map[uuid.UUID]struct{}
		counts       map[uuid.UUID]int
	}
	aggByStudent := make(map[uuid.UUID]*studentAgg, len(studentIDs))
	for _, tr := range takenRows {
		stuID, uErr := pgutil.UUIDFromPG(tr.StudentID)
		if uErr != nil {
			return nil, fmt.Errorf("decode taken student_id: %w", uErr)
		}
		sessID, sErr := pgutil.UUIDFromPG(tr.SessionID)
		if sErr != nil {
			return nil, fmt.Errorf("decode taken session_id: %w", sErr)
		}
		agg, ok := aggByStudent[stuID]
		if !ok {
			agg = &studentAgg{
				seenSessions: make(map[uuid.UUID]struct{}),
				counts:       make(map[uuid.UUID]int),
			}
			aggByStudent[stuID] = agg
		}
		if _, dup := agg.seenSessions[sessID]; dup {
			continue
		}
		agg.seenSessions[sessID] = struct{}{}
		if tr.StatusID.Valid {
			stID, stErr := pgutil.UUIDFromPG(tr.StatusID)
			if stErr != nil {
				return nil, fmt.Errorf("decode taken status_id: %w", stErr)
			}
			agg.counts[stID]++
		}
	}

	for i, sr := range studentRows {
		stuID := studentIDs[i]
		var sbID *uuid.UUID
		var sbName *string
		if sr.SubBatchID.Valid {
			id, uErr := pgutil.UUIDFromPG(sr.SubBatchID)
			if uErr != nil {
				return nil, fmt.Errorf("decode sub_batch_id: %w", uErr)
			}
			sbID = &id
		}
		sbName = sr.SubBatchName
		conducted := 0
		var countsMap map[uuid.UUID]int
		if agg, ok := aggByStudent[stuID]; ok {
			conducted = len(agg.seenSessions)
			countsMap = agg.counts
		}
		items = append(items, CohortAttendanceStudentRow{
			StudentID:         stuID,
			Name:              sr.Name,
			Email:             sr.Email,
			EnrollmentNumber:  sr.EnrollmentNumber,
			SubBatchID:        sbID,
			SubBatchName:      sbName,
			SessionsConducted: conducted,
			StatusCounts:      buildStatusCounts(allStatuses, countsMap, conducted),
		})
	}
	return items, nil
}

func requireAdminOrMgmt(actor auth.SessionPrincipal) error {
	if actor.ActiveRole != auth.RoleAdmin && actor.ActiveRole != auth.RoleManagement {
		return forbiddenError("Only administration or management may manage attendance statuses")
	}
	return nil
}

func validateStatusLabel(raw string) (string, error) {
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, '\x00') {
		return "", badRequestError(ErrCodeBadRequest, "Status label must be valid UTF-8 without NUL bytes")
	}
	label := strings.TrimSpace(raw)
	n := utf8.RuneCountInString(label)
	if n < 1 || n > 48 {
		return "", badRequestError(ErrCodeBadRequest, "Status label must be between 1 and 48 characters")
	}
	return label, nil
}

func validateStatusTone(raw string) (string, error) {
	tone := strings.ToLower(strings.TrimSpace(raw))
	if _, ok := validTones[tone]; !ok {
		return "", badRequestError(ErrCodeBadRequest, "Status tone must be one of positive, negative, warning, or neutral")
	}
	return tone, nil
}

func ensureStaffSessionAccess(ctx context.Context, q *db.Queries, sess db.GetSessionAuthAndLockStateRow, actor auth.SessionPrincipal) error {
	err := storage.EnsureSessionWriteAccess(ctx, q, sess, actor)
	if err == nil {
		return nil
	}
	if sErr, ok := storage.AsError(err); ok {
		return &apperr.Error{Status: sErr.Status, Code: sErr.Code, Message: sErr.Message}
	}
	return err
}

func checkSessionAttendanceLock(lifecycle string, actor auth.SessionPrincipal, reasonPtr *string) (bool, string, error) {
	if lifecycle != session.LifecycleLocked {
		return false, "", nil
	}
	if actor.ActiveRole != auth.RoleAdmin && actor.ActiveRole != auth.RoleManagement {
		return false, "", conflictError(ErrCodeSessionLocked, "Attendance is locked 24 hours after the session ended")
	}
	reason := ""
	if reasonPtr != nil {
		if !utf8.ValidString(*reasonPtr) || strings.ContainsRune(*reasonPtr, '\x00') {
			return false, "", badRequestError(ErrCodeBadRequest, "Override reason must be valid UTF-8 without NUL bytes")
		}
		reason = strings.TrimSpace(*reasonPtr)
	}
	reasonLen := utf8.RuneCountInString(reason)
	if reasonLen < minOverrideReasonChars {
		return false, "", badRequestError(ErrCodeOverrideReasonRequired, "Override reason must be at least 10 characters for locked sessions")
	}
	if reasonLen > maxOverrideReasonChars {
		return false, "", badRequestError(ErrCodeBadRequest, "Override reason must be at most 500 characters")
	}
	return true, reason, nil
}

func normalizeSaveAttendanceInput(input SaveSessionAttendanceInput) ([]MarkInput, []uuid.UUID, error) {
	if len(input.Marks) == 0 && len(input.RemoveStudentIDs) == 0 {
		return nil, nil, badRequestError(ErrCodeBadRequest, "At least one attendance mark or student removal is required")
	}

	markByStudent := make(map[uuid.UUID]MarkInput, len(input.Marks))
	for _, m := range input.Marks {
		if m.StudentID == uuid.Nil || m.StatusID == uuid.Nil {
			return nil, nil, badRequestError(ErrCodeBadRequest, "Each mark requires valid student_id and status_id")
		}
		if !utf8.ValidString(m.Note) || strings.ContainsRune(m.Note, '\x00') {
			return nil, nil, badRequestError(ErrCodeBadRequest, "Attendance note must be valid UTF-8 without NUL bytes")
		}
		note := strings.TrimSpace(m.Note)
		if utf8.RuneCountInString(note) > maxNoteChars {
			return nil, nil, badRequestError(ErrCodeBadRequest, "Attendance note must be at most 240 characters")
		}
		markByStudent[m.StudentID] = MarkInput{
			StudentID: m.StudentID,
			StatusID:  m.StatusID,
			Note:      note,
		}
	}

	marks := make([]MarkInput, 0, len(markByStudent))
	for _, m := range markByStudent {
		marks = append(marks, m)
	}
	sort.Slice(marks, func(i, j int) bool {
		return marks[i].StudentID.String() < marks[j].StudentID.String()
	})

	removeSeen := make(map[uuid.UUID]struct{}, len(input.RemoveStudentIDs))
	removeIDs := make([]uuid.UUID, 0, len(input.RemoveStudentIDs))
	for _, id := range input.RemoveStudentIDs {
		if id == uuid.Nil {
			return nil, nil, badRequestError(ErrCodeBadRequest, "Invalid student_id in remove_student_ids")
		}
		if _, inMarks := markByStudent[id]; inMarks {
			return nil, nil, badRequestError(ErrCodeBadRequest, "Student cannot appear in both marks and remove_student_ids")
		}
		if _, dup := removeSeen[id]; dup {
			continue
		}
		removeSeen[id] = struct{}{}
		removeIDs = append(removeIDs, id)
	}
	sort.Slice(removeIDs, func(i, j int) bool {
		return removeIDs[i].String() < removeIDs[j].String()
	})

	return marks, removeIDs, nil
}

func validateMarksEligibilityAndStatusesTx(ctx context.Context, qtx *db.Queries, sessionPG pgtype.UUID, marks []MarkInput) error {
	if len(marks) == 0 {
		return nil
	}

	eligibleRows, err := qtx.ListEligibleStudentsForSession(ctx, sessionPG)
	if err != nil {
		return fmt.Errorf("list eligible students for validation: %w", err)
	}
	eligibleSet := make(map[uuid.UUID]struct{}, len(eligibleRows))
	for _, er := range eligibleRows {
		id, uErr := pgutil.UUIDFromPG(er.StudentID)
		if uErr != nil {
			return fmt.Errorf("decode eligible student_id: %w", uErr)
		}
		eligibleSet[id] = struct{}{}
	}
	for _, m := range marks {
		if _, ok := eligibleSet[m.StudentID]; !ok {
			return badRequestError(ErrCodeStudentNotEligible, "One or more students are not point-in-time eligible for this session")
		}
	}

	allStatuses, err := qtx.ListAttendanceStatuses(ctx, true)
	if err != nil {
		return fmt.Errorf("list attendance statuses for validation: %w", err)
	}
	statusActive := make(map[uuid.UUID]bool, len(allStatuses))
	for _, st := range allStatuses {
		id, uErr := pgutil.UUIDFromPG(st.ID)
		if uErr != nil {
			return fmt.Errorf("decode status_id: %w", uErr)
		}
		statusActive[id] = st.IsActive
	}
	for _, m := range marks {
		active, exists := statusActive[m.StatusID]
		if !exists {
			return notFoundError("Attendance status not found")
		}
		if !active {
			return badRequestError(ErrCodeStatusInactive, "Cannot mark attendance with an inactive status")
		}
	}
	return nil
}

func splitMarkColumns(marks []MarkInput) ([]pgtype.UUID, []pgtype.UUID, []string) {
	studentIDs := make([]pgtype.UUID, len(marks))
	statusIDs := make([]pgtype.UUID, len(marks))
	notes := make([]string, len(marks))
	for i, m := range marks {
		studentIDs[i] = pgutil.UUID(m.StudentID)
		statusIDs[i] = pgutil.UUID(m.StatusID)
		notes[i] = m.Note
	}
	return studentIDs, statusIDs, notes
}

func mapStatusRow(r db.AttendanceStatus) (Status, error) {
	id, err := pgutil.UUIDFromPG(r.ID)
	if err != nil {
		return Status{}, fmt.Errorf("decode attendance status id: %w", err)
	}
	return Status{
		ID:           id,
		Code:         r.Code,
		Label:        r.Label,
		Tone:         r.Tone,
		DisplayOrder: int(r.DisplayOrder),
		IsSystem:     r.IsSystem,
		IsActive:     r.IsActive,
		CreatedAt:    r.CreatedAt.Time.UTC(),
		UpdatedAt:    r.UpdatedAt.Time.UTC(),
	}, nil
}

func mapStatusRows(rows []db.AttendanceStatus) ([]Status, error) {
	out := make([]Status, 0, len(rows))
	for _, r := range rows {
		st, err := mapStatusRow(r)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

func filterActiveStatuses(all []Status) []Status {
	out := make([]Status, 0, len(all))
	for _, st := range all {
		if st.IsActive {
			out = append(out, st)
		}
	}
	return out
}

func buildStatusCounts(allStatuses []Status, countsByStatus map[uuid.UUID]int, denominator int) []StatusCount {
	raw := make([]StatusCount, 0, len(allStatuses)+1)
	markedTotal := 0
	for _, st := range allStatuses {
		cnt := countsByStatus[st.ID]
		markedTotal += cnt
		if !st.IsActive && cnt == 0 {
			continue
		}
		raw = append(raw, StatusCount{
			StatusID:     st.ID,
			Code:         st.Code,
			Label:        st.Label,
			Tone:         st.Tone,
			DisplayOrder: st.DisplayOrder,
			Count:        cnt,
		})
	}
	if unmarked := denominator - markedTotal; unmarked > 0 {
		raw = append(raw, StatusCount{
			StatusID:     uuid.Nil,
			Code:         "UNMARKED",
			Label:        "Unmarked",
			Tone:         ToneNeutral,
			DisplayOrder: math.MaxInt32,
			Count:        unmarked,
		})
	}
	return ComputeStatusPercentages(raw, denominator)
}

func mergeEligibleStudentRow(
	er db.ListEligibleStudentsForSessionRow,
	marks map[uuid.UUID]db.ListSessionAttendanceMarksRow,
	agLabels map[uuid.UUID]string,
) (SessionStudentRow, error) {
	stuID, err := pgutil.UUIDFromPG(er.StudentID)
	if err != nil {
		return SessionStudentRow{}, fmt.Errorf("decode student_id: %w", err)
	}
	row := SessionStudentRow{
		StudentID:        stuID,
		Name:             er.Name,
		Email:            er.Email,
		EnrollmentNumber: er.EnrollmentNumber,
	}
	if er.AcademicGroupID.Valid {
		id, uErr := pgutil.UUIDFromPG(er.AcademicGroupID)
		if uErr != nil {
			return SessionStudentRow{}, fmt.Errorf("decode academic_group_id: %w", uErr)
		}
		row.AcademicGroupID = &id
		if lbl, ok := agLabels[id]; ok {
			l := lbl
			row.AcademicGroupLabel = &l
		}
	}
	if er.SubBatchID.Valid {
		id, uErr := pgutil.UUIDFromPG(er.SubBatchID)
		if uErr != nil {
			return SessionStudentRow{}, fmt.Errorf("decode sub_batch_id: %w", uErr)
		}
		row.SubBatchID = &id
	}
	row.SubBatchName = er.SubBatchName
	if er.SpecialGroupID.Valid {
		id, uErr := pgutil.UUIDFromPG(er.SpecialGroupID)
		if uErr != nil {
			return SessionStudentRow{}, fmt.Errorf("decode special_group_id: %w", uErr)
		}
		row.SpecialGroupID = &id
	}
	row.SpecialGroupName = er.SpecialGroupName
	if m, ok := marks[stuID]; ok {
		stID, uErr := pgutil.UUIDFromPG(m.StatusID)
		if uErr != nil {
			return SessionStudentRow{}, fmt.Errorf("decode mark status_id: %w", uErr)
		}
		code := m.StatusCode
		label := m.StatusLabel
		tone := m.StatusTone
		markedAt := m.MarkedAt.Time.UTC()
		row.StatusID = &stID
		row.StatusCode = &code
		row.StatusLabel = &label
		row.StatusTone = &tone
		row.Note = m.Note
		row.MarkedAt = &markedAt
	}
	return row, nil
}

func sortSessionStudentRows(rows []SessionStudentRow) {
	strPtr := func(p *string) string {
		if p == nil {
			return ""
		}
		return strings.ToLower(*p)
	}
	sort.Slice(rows, func(i, j int) bool {
		gi, gj := strPtr(rows[i].AcademicGroupLabel), strPtr(rows[j].AcademicGroupLabel)
		if gi != gj {
			return gi < gj
		}
		sgi, sgj := strPtr(rows[i].SpecialGroupName), strPtr(rows[j].SpecialGroupName)
		if sgi != sgj {
			return sgi < sgj
		}
		sbi, sbj := strPtr(rows[i].SubBatchName), strPtr(rows[j].SubBatchName)
		if sbi != sbj {
			return sbi < sbj
		}
		ni, nj := strings.ToLower(rows[i].Name), strings.ToLower(rows[j].Name)
		if ni != nj {
			return ni < nj
		}
		return rows[i].StudentID.String() < rows[j].StudentID.String()
	})
}

func mapStudentHistoryRow(r db.ListStudentTakenAttendanceRowsRow) (StudentAttendanceHistoryItem, *uuid.UUID, error) {
	sessID, err := pgutil.UUIDFromPG(r.SessionID)
	if err != nil {
		return StudentAttendanceHistoryItem{}, nil, fmt.Errorf("decode session_id: %w", err)
	}
	item := StudentAttendanceHistoryItem{
		SessionID:       sessID,
		SessionAnchorID: r.SessionAnchorID,
		SessionSlug:     buildSessionSlug(r.SessionTitle, r.SessionAnchorID),
		SessionTitle:    r.SessionTitle,
		GroupType:       r.GroupType,
		StartedAt:       r.StartedAt.Time.UTC(),
	}
	if r.EndedAt.Valid {
		t := r.EndedAt.Time.UTC()
		item.EndedAt = &t
	}
	if r.SubjectID.Valid {
		id, uErr := pgutil.UUIDFromPG(r.SubjectID)
		if uErr != nil {
			return StudentAttendanceHistoryItem{}, nil, fmt.Errorf("decode subject_id: %w", uErr)
		}
		item.SubjectID = &id
	}
	item.SubjectCode = r.SubjectCode
	item.SubjectName = r.SubjectName
	var statusID *uuid.UUID
	if r.StatusID.Valid {
		id, uErr := pgutil.UUIDFromPG(r.StatusID)
		if uErr != nil {
			return StudentAttendanceHistoryItem{}, nil, fmt.Errorf("decode status_id: %w", uErr)
		}
		statusID = &id
		item.Status = &StatusRef{
			ID:    id,
			Code:  derefString(r.StatusCode),
			Label: derefString(r.StatusLabel),
			Tone:  derefString(r.StatusTone),
		}
	}
	item.Note = r.Note
	if r.MarkedAt.Valid {
		t := r.MarkedAt.Time.UTC()
		item.MarkedAt = &t
	}
	return item, statusID, nil
}

func escapeSearchLike(raw string) *string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	s := "%" + pgutil.EscapeLike(trimmed) + "%"
	return &s
}

func optionalPGUUID(id *uuid.UUID) pgtype.UUID {
	if id == nil {
		return pgtype.UUID{}
	}
	return pgutil.UUID(*id)
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func buildSessionSlug(title, anchorID string) string {
	seg := slugutil.Segment(title)
	if seg == "" {
		return anchorID
	}
	return seg + "-" + anchorID
}
