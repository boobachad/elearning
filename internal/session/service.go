package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"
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
	"github.com/boobachad/elearning/internal/slugutil"
	"github.com/boobachad/elearning/internal/storage"
)

// Service manages combined TeachingSessions, 24h lock enforcement, No Peeping visibility,
// GFM TextBlocks, and flat MaterialSections.
type Service struct {
	pool       *pgxpool.Pool
	queries    *db.Queries
	storageSvc *storage.Service
	loc        *time.Location
}

// NewService constructs a concrete session Service backed by PostgreSQL, storage.Service, and an explicit institution location.
func NewService(pool *pgxpool.Pool, storageSvc *storage.Service, loc *time.Location) (*Service, error) {
	if loc == nil {
		return nil, errors.New("session.NewService: institution location is required")
	}
	return &Service{
		pool:       pool,
		queries:    db.New(pool),
		storageSvc: storageSvc,
		loc:        loc,
	}, nil
}

// formatSessionSlug builds the deterministic canonical URL slug for a TeachingSession.
func formatSessionSlug(title, anchorID string) string {
	seg := slugutil.Segment(title)
	if seg == "" {
		return anchorID
	}
	return seg + "-" + anchorID
}

// CreateSession validates all pre-start gates inside a transaction and starts a LIVE TeachingSession.
func (s *Service) CreateSession(ctx context.Context, actor auth.SessionPrincipal, input CreateSessionInput) (SessionDetail, error) {
	norm, err := validateCreateSessionInput(input)
	if err != nil {
		return SessionDetail{}, err
	}

	var sessionID uuid.UUID
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		if err := validateNewSessionGroupsTx(ctx, qtx, actor, norm, input.SubjectID, s.loc.String()); err != nil {
			return err
		}

		var insErr error
		sessionID, insErr = insertTeachingSessionWithGroupsTx(ctx, qtx, actor.PersonID, norm, input.SubjectID)
		return insErr
	})
	if err != nil {
		return SessionDetail{}, err
	}

	return s.GetSessionByID(ctx, actor, sessionID)
}

type normalizedSessionFilters struct {
	groupType      *string
	academicGroup  pgtype.UUID
	specialGroup   pgtype.UUID
	subBatch       pgtype.UUID
	subject        pgtype.UUID
	lifecycleState *string
	searchLike     *string
}

func normalizeSessionFilters(
	groupType string,
	academicGroupID, specialGroupID, subBatchID, subjectID *uuid.UUID,
	lifecycleState, query string,
) (normalizedSessionFilters, error) {
	var out normalizedSessionFilters
	if gt := strings.ToUpper(strings.TrimSpace(groupType)); gt != "" {
		if gt != GroupTypeAcademic && gt != GroupTypeSpecial {
			return out, badRequestError(ErrCodeBadRequest, "Invalid group_type filter")
		}
		out.groupType = &gt
	}
	if lc := strings.ToUpper(strings.TrimSpace(lifecycleState)); lc != "" && lc != LifecycleAll {
		if lc != LifecycleLive && lc != LifecycleEnded && lc != LifecycleLocked {
			return out, badRequestError(ErrCodeBadRequest, "Invalid lifecycle_state filter")
		}
		out.lifecycleState = &lc
	}
	if q := strings.TrimSpace(query); q != "" {
		pattern := escapeLikePattern(q)
		out.searchLike = &pattern
	}
	if academicGroupID != nil && *academicGroupID != uuid.Nil {
		out.academicGroup = pgutil.UUID(*academicGroupID)
	}
	if specialGroupID != nil && *specialGroupID != uuid.Nil {
		out.specialGroup = pgutil.UUID(*specialGroupID)
	}
	if subBatchID != nil && *subBatchID != uuid.Nil {
		out.subBatch = pgutil.UUID(*subBatchID)
	}
	if subjectID != nil && *subjectID != uuid.Nil {
		out.subject = pgutil.UUID(*subjectID)
	}
	return out, nil
}

// ListSessions returns bounded metadata summaries of TeachingSessions visible to viewer.
// Peer instructors see metadata summaries only (never TextBlocks or MaterialSections).
func (s *Service) ListSessions(ctx context.Context, viewer auth.SessionPrincipal, filter ListSessionsFilter) (ListSessionsResult, error) {
	listParams, countParams, err := buildListSessionsParams(viewer, filter)
	if err != nil {
		return ListSessionsResult{}, err
	}

	rows, err := s.queries.ListTeachingSessions(ctx, listParams)
	if err != nil {
		return ListSessionsResult{}, fmt.Errorf("list teaching sessions: %w", err)
	}

	totalCount := len(rows)
	if listParams.PageOffset > 0 || len(rows) >= int(listParams.PageLimit) {
		cnt, cntErr := s.queries.CountTeachingSessions(ctx, countParams)
		if cntErr != nil {
			return ListSessionsResult{}, fmt.Errorf("count teaching sessions: %w", cntErr)
		}
		totalCount = int(cnt)
	}

	if len(rows) == 0 {
		return ListSessionsResult{
			Items:      []SessionSummary{},
			TotalCount: totalCount,
		}, nil
	}

	sessionPGIDs := make([]pgtype.UUID, 0, len(rows))
	for _, r := range rows {
		sessionPGIDs = append(sessionPGIDs, r.ID)
	}
	groupsBySession, err := s.loadGroupsBySessionIDs(ctx, s.queries, sessionPGIDs)
	if err != nil {
		return ListSessionsResult{}, err
	}

	items := make([]SessionSummary, 0, len(rows))
	for _, r := range rows {
		sum, mapErr := toSessionSummary(
			r.ID, r.AnchorID, r.Title, r.GroupType,
			r.SubjectID, r.SubjectCode, r.SubjectName,
			r.InstructorID, r.InstructorName,
			r.LifecycleState, r.StartedAt, r.EndedAt, r.EditableUntil,
			r.CreatedAt, r.UpdatedAt,
		)
		if mapErr != nil {
			return ListSessionsResult{}, mapErr
		}
		sum.Groups = groupsBySession[sum.ID]
		if sum.Groups == nil {
			sum.Groups = []GroupSummary{}
		}
		items = append(items, sum)
	}
	return ListSessionsResult{
		Items:      items,
		TotalCount: totalCount,
	}, nil
}

// GetCalendarSummary returns per-day TeachingSession counts grouped in the validated IANA timezone.
func (s *Service) GetCalendarSummary(ctx context.Context, viewer auth.SessionPrincipal, filter CalendarSummaryFilter) (CalendarSummaryResult, error) {
	if filter.From.IsZero() || filter.To.IsZero() {
		return CalendarSummaryResult{}, badRequestError(ErrCodeBadRequest, "from and to are required")
	}
	if filter.From.After(filter.To) {
		return CalendarSummaryResult{}, badRequestError(ErrCodeBadRequest, "from must not be after to")
	}
	if filter.To.Sub(filter.From) > 62*24*time.Hour {
		return CalendarSummaryResult{}, badRequestError(ErrCodeBadRequest, "calendar-summary span must not exceed 62 days")
	}

	tz := strings.TrimSpace(filter.TZ)
	if tz == "" {
		tz = "UTC"
	}
	if strings.EqualFold(tz, "Local") {
		return CalendarSummaryResult{}, badRequestError(ErrCodeBadRequest, "tz \"Local\" is not permitted")
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return CalendarSummaryResult{}, badRequestError(ErrCodeBadRequest, "Invalid tz parameter")
	}

	norm, err := normalizeSessionFilters(
		filter.GroupType,
		filter.AcademicGroupID,
		filter.SpecialGroupID,
		filter.SubBatchID,
		filter.SubjectID,
		filter.LifecycleState,
		filter.Query,
	)
	if err != nil {
		return CalendarSummaryResult{}, err
	}

	rows, err := s.queries.GetSessionsCalendarSummary(ctx, db.GetSessionsCalendarSummaryParams{
		Tz:              tz,
		FromTs:          pgtype.Timestamptz{Time: filter.From.UTC(), Valid: true},
		ToTs:            pgtype.Timestamptz{Time: filter.To.UTC(), Valid: true},
		GroupType:       norm.groupType,
		AcademicGroupID: norm.academicGroup,
		SpecialGroupID:  norm.specialGroup,
		SubBatchID:      norm.subBatch,
		SubjectID:       norm.subject,
		LifecycleState:  norm.lifecycleState,
		SearchLike:      norm.searchLike,
		IncludeContent:  filter.IncludeContent,
		ViewerRole:      string(viewer.ActiveRole),
		ViewerID:        pgutil.UUID(viewer.PersonID),
	})
	if err != nil {
		return CalendarSummaryResult{}, fmt.Errorf("get sessions calendar summary: %w", err)
	}

	days := make([]CalendarDaySummary, 0, len(rows))
	for _, r := range rows {
		days = append(days, CalendarDaySummary{
			Date:       r.DayDate.Time,
			TotalCount: int(r.TotalCount),
			LiveCount:  int(r.LiveCount),
		})
	}
	return CalendarSummaryResult{Days: days}, nil
}

// GetSessionBySlug resolves a TeachingSession by trailing 8-char anchor_id (or UUID fallback)
// and enforces group visibility, student historical tenure, and No Peeping.
func (s *Service) GetSessionBySlug(ctx context.Context, viewer auth.SessionPrincipal, slug string) (SessionDetail, error) {
	row, err := s.resolveSessionBySlug(ctx, s.queries, slug)
	if err != nil {
		return SessionDetail{}, err
	}
	return s.loadSessionDetail(ctx, viewer, row)
}

// GetSessionByID resolves a TeachingSession by UUID and enforces read visibility and No Peeping.
func (s *Service) GetSessionByID(ctx context.Context, viewer auth.SessionPrincipal, sessionID uuid.UUID) (SessionDetail, error) {
	row, err := s.queries.GetTeachingSessionByID(ctx, pgutil.UUID(sessionID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SessionDetail{}, notFoundError("Teaching session not found")
		}
		return SessionDetail{}, fmt.Errorf("get teaching session: %w", err)
	}
	return s.loadSessionDetail(ctx, viewer, db.GetTeachingSessionByAnchorIDRow(row))
}

func (s *Service) loadSessionDetail(ctx context.Context, viewer auth.SessionPrincipal, row db.GetTeachingSessionByAnchorIDRow) (SessionDetail, error) {
	authRow := db.GetSessionAuthAndLockStateRow{
		ID:             row.ID,
		GroupType:      row.GroupType,
		InstructorID:   row.InstructorID,
		EndedAt:        row.EndedAt,
		LifecycleState: row.LifecycleState,
	}
	if err := storage.EnsureSessionReadAccess(ctx, s.queries, authRow, viewer); err != nil {
		return SessionDetail{}, mapStorageError(err)
	}

	sum, err := toSessionSummary(
		row.ID, row.AnchorID, row.Title, row.GroupType,
		row.SubjectID, row.SubjectCode, row.SubjectName,
		row.InstructorID, row.InstructorName,
		row.LifecycleState, row.StartedAt, row.EndedAt, row.EditableUntil,
		row.CreatedAt, row.UpdatedAt,
	)
	if err != nil {
		return SessionDetail{}, err
	}

	groupsBySession, err := s.loadGroupsBySessionIDs(ctx, s.queries, []pgtype.UUID{row.ID})
	if err != nil {
		return SessionDetail{}, err
	}
	sum.Groups = groupsBySession[sum.ID]
	if sum.Groups == nil {
		sum.Groups = []GroupSummary{}
	}

	blockRows, err := s.queries.ListSessionTextBlocks(ctx, row.ID)
	if err != nil {
		return SessionDetail{}, fmt.Errorf("list session text blocks: %w", err)
	}
	blocks := make([]TextBlock, 0, len(blockRows))
	for _, b := range blockRows {
		mapped, bErr := toTextBlock(b)
		if bErr != nil {
			return SessionDetail{}, bErr
		}
		blocks = append(blocks, mapped)
	}

	secRows, err := s.queries.ListMaterialSectionsBySession(ctx, row.ID)
	if err != nil {
		return SessionDetail{}, fmt.Errorf("list material sections: %w", err)
	}
	fileRows, err := s.queries.ListCompleteFileObjectsBySession(ctx, row.ID)
	if err != nil {
		return SessionDetail{}, fmt.Errorf("list session files: %w", err)
	}

	filesBySection := make(map[uuid.UUID][]storage.FileObject)
	for _, f := range fileRows {
		fo, fErr := storage.ToFileObject(f)
		if fErr != nil {
			return SessionDetail{}, fErr
		}
		filesBySection[fo.MaterialSectionID] = append(filesBySection[fo.MaterialSectionID], fo)
	}

	sections := make([]MaterialSection, 0, len(secRows))
	for _, sec := range secRows {
		secID, sErr := pgutil.UUIDFromPG(sec.ID)
		if sErr != nil {
			return SessionDetail{}, fmt.Errorf("decode material section id: %w", sErr)
		}
		files := filesBySection[secID]
		if files == nil {
			files = []storage.FileObject{}
		}
		sections = append(sections, MaterialSection{
			ID:        secID,
			SessionID: sum.ID,
			Name:      sec.Name,
			Files:     files,
			CreatedAt: sec.CreatedAt.Time.UTC(),
			UpdatedAt: sec.UpdatedAt.Time.UTC(),
		})
	}

	return SessionDetail{
		SessionSummary:   sum,
		TextBlocks:       blocks,
		MaterialSections: sections,
	}, nil
}

// UpdateSession updates a TeachingSession's title when not LOCKED.
func (s *Service) UpdateSession(ctx context.Context, actor auth.SessionPrincipal, slug string, input UpdateSessionInput) (SessionDetail, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return SessionDetail{}, badRequestError(ErrCodeBadRequest, "Session title is required")
	}

	var sessionID uuid.UUID
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		locked, err := s.lockSessionBySlug(ctx, qtx, slug)
		if err != nil {
			return err
		}
		if err := ensureWriteAccessAndUnlocked(ctx, qtx, locked, actor); err != nil {
			return err
		}
		if err := qtx.UpdateTeachingSessionTitle(ctx, db.UpdateTeachingSessionTitleParams{
			ID:    locked.ID,
			Title: title,
		}); err != nil {
			return fmt.Errorf("update teaching session title: %w", err)
		}
		sessionID, err = pgutil.UUIDFromPG(locked.ID)
		return err
	})
	if err != nil {
		return SessionDetail{}, err
	}
	return s.GetSessionByID(ctx, actor, sessionID)
}

// EndSession transitions a LIVE TeachingSession to ENDED (opening the 24h edit window).
func (s *Service) EndSession(ctx context.Context, actor auth.SessionPrincipal, slug string) (SessionDetail, error) {
	var sessionID uuid.UUID
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		locked, err := s.lockSessionBySlug(ctx, qtx, slug)
		if err != nil {
			return err
		}
		if err := ensureEndAccess(ctx, qtx, locked, actor); err != nil {
			return err
		}
		if locked.LifecycleState == LifecycleLocked {
			return forbiddenError(ErrCodeSessionLocked, "Teaching session is locked 24 hours after ending")
		}
		if locked.EndedAt.Valid {
			return conflictError(ErrCodeSessionAlreadyEnded, "Teaching session has already ended")
		}
		if err := qtx.EndTeachingSession(ctx, locked.ID); err != nil {
			return fmt.Errorf("end teaching session: %w", err)
		}
		sessionID, err = pgutil.UUIDFromPG(locked.ID)
		return err
	})
	if err != nil {
		return SessionDetail{}, err
	}
	return s.GetSessionByID(ctx, actor, sessionID)
}

// DeleteSession deletes an ENDED (non-LIVE, non-LOCKED) TeachingSession and removes its S3 objects.
func (s *Service) DeleteSession(ctx context.Context, actor auth.SessionPrincipal, slug string) error {
	var objectKeys []string
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		locked, err := s.lockSessionBySlug(ctx, qtx, slug)
		if err != nil {
			return err
		}
		if err := ensureSessionWriteAccess(ctx, qtx, locked, actor); err != nil {
			return err
		}
		if locked.LifecycleState == LifecycleLive {
			return badRequestError(ErrCodeSessionStillLive, "Live teaching session must be ended before deletion")
		}
		if locked.LifecycleState == LifecycleLocked {
			return forbiddenError(ErrCodeSessionLocked, "Teaching session is locked 24 hours after ending")
		}
		objectKeys, err = qtx.ListSessionFileObjectKeys(ctx, locked.ID)
		if err != nil {
			return fmt.Errorf("list session file keys: %w", err)
		}
		if err := qtx.DeleteTeachingSession(ctx, locked.ID); err != nil {
			return fmt.Errorf("delete teaching session: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if s.storageSvc != nil && len(objectKeys) > 0 {
		if remErr := s.storageSvc.RemoveObjects(ctx, objectKeys); remErr != nil {
			slog.Warn("failed to remove S3 objects for deleted session", "slug", slug, "error", remErr)
		}
	}
	return nil
}

var errParticipantsLockRetry = errors.New("session participants changed before lock acquisition")

// UpdateParticipants replaces the participating audiences or special groups for a non-locked TeachingSession.
// Acquires locks strictly in Tier 1 (groups ASC) -> Tier 2 (session) -> Tier 3 (session_groups) order.
func (s *Service) UpdateParticipants(ctx context.Context, actor auth.SessionPrincipal, slug string, input UpdateParticipantsInput) (SessionDetail, error) {
	audiences, academicIDs, err := normalizeAcademicAudiences(input.Audiences)
	if err != nil {
		return SessionDetail{}, err
	}
	specialIDs := dedupeAndSortUUIDs(input.SpecialGroupIDs)

	var sessionID uuid.UUID
	for range 3 {
		err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
			qtx := s.queries.WithTx(tx)
			var txErr error
			sessionID, txErr = s.updateParticipantsTx(ctx, qtx, actor, slug, audiences, input.Audiences, academicIDs, specialIDs)
			return txErr
		})
		if errors.Is(err, errParticipantsLockRetry) {
			continue
		}
		break
	}
	if errors.Is(err, errParticipantsLockRetry) {
		return SessionDetail{}, conflictError(ErrCodeConflict, "Session participants changed concurrently; please retry")
	}
	if err != nil {
		return SessionDetail{}, err
	}
	return s.GetSessionByID(ctx, actor, sessionID)
}

func (s *Service) updateParticipantsTx(
	ctx context.Context,
	qtx *db.Queries,
	actor auth.SessionPrincipal,
	slug string,
	audiences []AcademicAudienceInput,
	rawAudiences []AcademicAudienceInput,
	academicIDs, specialIDs []uuid.UUID,
) (uuid.UUID, error) {
	resolved, err := s.resolveSessionBySlug(ctx, qtx, slug)
	if err != nil {
		return uuid.Nil, err
	}
	targetGroupIDs, err := selectParticipantTargetIDs(resolved.GroupType, academicIDs, specialIDs)
	if err != nil {
		return uuid.Nil, err
	}

	snapshotRows, err := qtx.ListSessionGroupIDs(ctx, resolved.ID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("snapshot existing session groups: %w", err)
	}
	allGroupIDs := mergeGroupIDs(extractSessionGroupIDs(snapshotRows), targetGroupIDs)

	// Tier 1: lock all involved groups (existing union target) in ascending ID order.
	lockedAcademic, lockedSpecial, err := lockGroupsForTypeTx(ctx, qtx, resolved.GroupType, allGroupIDs, s.loc.String())
	if err != nil {
		return uuid.Nil, err
	}

	// Tier 2: lock teaching_sessions row.
	locked, err := qtx.GetTeachingSessionForUpdate(ctx, resolved.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, notFoundError("Teaching session not found")
		}
		return uuid.Nil, fmt.Errorf("lock teaching session: %w", err)
	}
	if err := ensureParticipantsAccess(ctx, qtx, locked, actor); err != nil {
		return uuid.Nil, err
	}
	if locked.LifecycleState == LifecycleLocked {
		return uuid.Nil, forbiddenError(ErrCodeSessionLocked, "Teaching session is locked 24 hours after ending")
	}

	// Re-read current rows under Tier 2 lock; if another transaction introduced a group not in Tier 1, retry cleanly.
	existingRows, err := qtx.ListSessionGroupIDs(ctx, locked.ID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("list existing session groups: %w", err)
	}
	existingIDs := extractSessionGroupIDs(existingRows)
	if !allIDsInSet(existingIDs, allGroupIDs) {
		return uuid.Nil, errParticipantsLockRetry
	}

	addedGroupIDs := diffUUIDs(targetGroupIDs, existingIDs)
	var subjectPtr *uuid.UUID
	if locked.SubjectID.Valid {
		sid, sErr := pgutil.UUIDFromPG(locked.SubjectID)
		if sErr != nil {
			return uuid.Nil, fmt.Errorf("decode session subject_id: %w", sErr)
		}
		subjectPtr = &sid
	}

	if locked.GroupType == GroupTypeAcademic {
		if err := validateAcademicParticipantsLockedTx(ctx, qtx, actor, lockedAcademic, targetGroupIDs, addedGroupIDs, rawAudiences, audiences, subjectPtr, &locked); err != nil {
			return uuid.Nil, err
		}
	} else {
		if err := validateSpecialParticipantsLockedTx(ctx, qtx, actor, lockedSpecial, targetGroupIDs, addedGroupIDs, subjectPtr, &locked); err != nil {
			return uuid.Nil, err
		}
	}

	// Tier 3: mutate session_groups.
	if err := qtx.DeleteSessionGroupsBySessionID(ctx, locked.ID); err != nil {
		return uuid.Nil, fmt.Errorf("clear session groups: %w", err)
	}
	if err := insertSessionGroupsBatchTx(ctx, qtx, locked.ID, locked.GroupType, audiences, specialIDs); err != nil {
		return uuid.Nil, err
	}

	return pgutil.UUIDFromPG(locked.ID)
}

// RemoveSessionGroup removes a single participating group, rejecting removal of the last group.
// Acquires locks strictly in Tier 1 (groups ASC) -> Tier 2 (session) -> Tier 3 (session_groups) order.
func (s *Service) RemoveSessionGroup(ctx context.Context, actor auth.SessionPrincipal, slug string, groupID uuid.UUID) (SessionDetail, error) {
	var (
		sessionID uuid.UUID
		err       error
	)
	for range 3 {
		err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
			qtx := s.queries.WithTx(tx)
			var txErr error
			sessionID, txErr = s.removeSessionGroupTx(ctx, qtx, actor, slug, groupID)
			return txErr
		})
		if errors.Is(err, errParticipantsLockRetry) {
			continue
		}
		break
	}
	if errors.Is(err, errParticipantsLockRetry) {
		return SessionDetail{}, conflictError(ErrCodeConflict, "Session participants changed concurrently; please retry")
	}
	if err != nil {
		return SessionDetail{}, err
	}
	return s.GetSessionByID(ctx, actor, sessionID)
}

func (s *Service) removeSessionGroupTx(
	ctx context.Context,
	qtx *db.Queries,
	actor auth.SessionPrincipal,
	slug string,
	groupID uuid.UUID,
) (uuid.UUID, error) {
	resolved, err := s.resolveSessionBySlug(ctx, qtx, slug)
	if err != nil {
		return uuid.Nil, err
	}
	snapshotRows, err := qtx.ListSessionGroupIDs(ctx, resolved.ID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("snapshot existing session groups: %w", err)
	}
	allGroupIDs := mergeGroupIDs(extractSessionGroupIDs(snapshotRows), []uuid.UUID{groupID})

	// Tier 1: lock involved groups in ascending ID order.
	if _, _, err := lockGroupsForTypeTx(ctx, qtx, resolved.GroupType, allGroupIDs, s.loc.String()); err != nil {
		return uuid.Nil, err
	}

	// Tier 2: lock teaching_sessions row.
	locked, err := qtx.GetTeachingSessionForUpdate(ctx, resolved.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, notFoundError("Teaching session not found")
		}
		return uuid.Nil, fmt.Errorf("lock teaching session: %w", err)
	}
	if err := ensureParticipantsAccess(ctx, qtx, locked, actor); err != nil {
		return uuid.Nil, err
	}
	if locked.LifecycleState == LifecycleLocked {
		return uuid.Nil, forbiddenError(ErrCodeSessionLocked, "Teaching session is locked 24 hours after ending")
	}

	existingRows, err := qtx.ListSessionGroupIDs(ctx, locked.ID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("list session groups: %w", err)
	}
	if !allIDsInSet(extractSessionGroupIDs(existingRows), allGroupIDs) {
		return uuid.Nil, errParticipantsLockRetry
	}
	if !sessionGroupsContain(existingRows, groupID) {
		return uuid.Nil, notFoundError("Group is not participating in this session")
	}
	if !sessionGroupsHaveOtherGroup(existingRows, groupID) {
		return uuid.Nil, badRequestError(ErrCodeCannotRemoveLastGroup, "Cannot remove the last participating group from a teaching session")
	}

	// Tier 3: delete target group row(s) from session_groups.
	if locked.GroupType == GroupTypeAcademic {
		if _, err := qtx.DeleteSessionAcademicGroup(ctx, db.DeleteSessionAcademicGroupParams{
			SessionID:       locked.ID,
			AcademicGroupID: pgutil.UUID(groupID),
		}); err != nil {
			return uuid.Nil, fmt.Errorf("remove session academic group: %w", err)
		}
	} else {
		if _, err := qtx.DeleteSessionSpecialGroup(ctx, db.DeleteSessionSpecialGroupParams{
			SessionID:      locked.ID,
			SpecialGroupID: pgutil.UUID(groupID),
		}); err != nil {
			return uuid.Nil, fmt.Errorf("remove session special group: %w", err)
		}
	}

	return pgutil.UUIDFromPG(locked.ID)
}

// CreateTextBlock appends a GFM Markdown TextBlock to a non-locked TeachingSession.
func (s *Service) CreateTextBlock(ctx context.Context, actor auth.SessionPrincipal, slug, content string) (TextBlock, error) {
	if err := validateTextBlockContent(content); err != nil {
		return TextBlock{}, err
	}

	var created db.SessionTextBlock
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		locked, err := s.lockSessionBySlug(ctx, qtx, slug)
		if err != nil {
			return err
		}
		if err := ensureWriteAccessAndUnlocked(ctx, qtx, locked, actor); err != nil {
			return err
		}
		maxPos, err := qtx.GetMaxTextBlockPosition(ctx, locked.ID)
		if err != nil {
			return fmt.Errorf("get max text block position: %w", err)
		}
		created, err = qtx.CreateSessionTextBlock(ctx, db.CreateSessionTextBlockParams{
			SessionID: locked.ID,
			Position:  maxPos + 1,
			Content:   content,
		})
		if err != nil {
			return fmt.Errorf("create session text block: %w", err)
		}
		return nil
	})
	if err != nil {
		return TextBlock{}, err
	}
	return toTextBlock(created)
}

// UpdateTextBlock edits a TextBlock's GFM content on a non-locked TeachingSession.
func (s *Service) UpdateTextBlock(ctx context.Context, actor auth.SessionPrincipal, slug string, blockID uuid.UUID, content string) (TextBlock, error) {
	if err := validateTextBlockContent(content); err != nil {
		return TextBlock{}, err
	}

	var updated db.SessionTextBlock
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		locked, err := s.lockSessionBySlug(ctx, qtx, slug)
		if err != nil {
			return err
		}
		if err := ensureWriteAccessAndUnlocked(ctx, qtx, locked, actor); err != nil {
			return err
		}
		updated, err = qtx.UpdateSessionTextBlockContent(ctx, db.UpdateSessionTextBlockContentParams{
			ID:        pgutil.UUID(blockID),
			SessionID: locked.ID,
			Content:   content,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("Text block not found")
			}
			return fmt.Errorf("update text block: %w", err)
		}
		return nil
	})
	if err != nil {
		return TextBlock{}, err
	}
	return toTextBlock(updated)
}

// ReorderTextBlocks updates positions 1..N for all TextBlocks in a non-locked TeachingSession.
func (s *Service) ReorderTextBlocks(ctx context.Context, actor auth.SessionPrincipal, slug string, blockIDs []uuid.UUID) ([]TextBlock, error) {
	var blocks []TextBlock
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		locked, err := s.lockSessionBySlug(ctx, qtx, slug)
		if err != nil {
			return err
		}
		if err := ensureWriteAccessAndUnlocked(ctx, qtx, locked, actor); err != nil {
			return err
		}
		existing, err := qtx.ListSessionTextBlocks(ctx, locked.ID)
		if err != nil {
			return fmt.Errorf("list text blocks for reorder: %w", err)
		}
		if err := validateTextBlockReorderIDs(existing, blockIDs); err != nil {
			return err
		}

		if len(blockIDs) > 0 {
			if err := qtx.ReorderSessionTextBlocksBatch(ctx, db.ReorderSessionTextBlocksBatchParams{
				SessionID: locked.ID,
				Ids:       pgutil.UUIDSlice(blockIDs),
			}); err != nil {
				return fmt.Errorf("reorder text blocks: %w", err)
			}
		}

		reordered, err := qtx.ListSessionTextBlocks(ctx, locked.ID)
		if err != nil {
			return fmt.Errorf("reload text blocks: %w", err)
		}
		blocks = make([]TextBlock, 0, len(reordered))
		for _, r := range reordered {
			mapped, mErr := toTextBlock(r)
			if mErr != nil {
				return mErr
			}
			blocks = append(blocks, mapped)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return blocks, nil
}

// DeleteTextBlock removes a TextBlock and compacts remaining positions 1..N.
func (s *Service) DeleteTextBlock(ctx context.Context, actor auth.SessionPrincipal, slug string, blockID uuid.UUID) error {
	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		locked, err := s.lockSessionBySlug(ctx, qtx, slug)
		if err != nil {
			return err
		}
		if err := ensureWriteAccessAndUnlocked(ctx, qtx, locked, actor); err != nil {
			return err
		}
		rowsAffected, err := qtx.DeleteSessionTextBlock(ctx, db.DeleteSessionTextBlockParams{
			ID:        pgutil.UUID(blockID),
			SessionID: locked.ID,
		})
		if err != nil {
			return fmt.Errorf("delete text block: %w", err)
		}
		if rowsAffected == 0 {
			return notFoundError("Text block not found")
		}

		remaining, err := qtx.ListSessionTextBlocks(ctx, locked.ID)
		if err != nil {
			return fmt.Errorf("list remaining text blocks: %w", err)
		}
		if len(remaining) > 0 {
			remainingIDs := make([]pgtype.UUID, len(remaining))
			for i, b := range remaining {
				remainingIDs[i] = b.ID
			}
			if err := qtx.ReorderSessionTextBlocksBatch(ctx, db.ReorderSessionTextBlocksBatchParams{
				SessionID: locked.ID,
				Ids:       remainingIDs,
			}); err != nil {
				return fmt.Errorf("compact text block positions: %w", err)
			}
		}
		return nil
	})
}

// CreateMaterialSection creates a flat 1-level MaterialSection inside a non-locked TeachingSession.
func (s *Service) CreateMaterialSection(ctx context.Context, actor auth.SessionPrincipal, slug, rawName string) (MaterialSection, error) {
	name, err := storage.NormalizeMaterialName(rawName)
	if err != nil {
		return MaterialSection{}, mapStorageError(err)
	}

	var created db.MaterialSection
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		locked, err := s.lockSessionBySlug(ctx, qtx, slug)
		if err != nil {
			return err
		}
		if err := ensureWriteAccessAndUnlocked(ctx, qtx, locked, actor); err != nil {
			return err
		}
		created, err = qtx.InsertMaterialSection(ctx, db.InsertMaterialSectionParams{
			SessionID: locked.ID,
			Name:      name,
		})
		if err != nil {
			if isUniqueViolation(err, "uq_material_sections_session_name_lower") {
				return conflictError(ErrCodeMaterialSectionExists, fmt.Sprintf("Material section %q already exists in this session", name))
			}
			return fmt.Errorf("create material section: %w", err)
		}
		return nil
	})
	if err != nil {
		return MaterialSection{}, err
	}

	return toMaterialSection(created, []storage.FileObject{})
}

// RenameMaterialSection renames a MaterialSection inside a non-locked TeachingSession.
func (s *Service) RenameMaterialSection(ctx context.Context, actor auth.SessionPrincipal, slug string, sectionID uuid.UUID, rawName string) (MaterialSection, error) {
	name, err := storage.NormalizeMaterialName(rawName)
	if err != nil {
		return MaterialSection{}, mapStorageError(err)
	}

	var updated db.MaterialSection
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		locked, err := s.lockSessionBySlug(ctx, qtx, slug)
		if err != nil {
			return err
		}
		if err := ensureWriteAccessAndUnlocked(ctx, qtx, locked, actor); err != nil {
			return err
		}
		updated, err = qtx.RenameMaterialSection(ctx, db.RenameMaterialSectionParams{
			ID:        pgutil.UUID(sectionID),
			SessionID: locked.ID,
			Name:      name,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("Material section not found")
			}
			if isUniqueViolation(err, "uq_material_sections_session_name_lower") {
				return conflictError(ErrCodeMaterialSectionExists, fmt.Sprintf("Material section %q already exists in this session", name))
			}
			return fmt.Errorf("rename material section: %w", err)
		}
		return nil
	})
	if err != nil {
		return MaterialSection{}, err
	}

	fileRows, err := s.queries.ListCompleteFileObjectsBySession(ctx, updated.SessionID)
	if err != nil {
		return MaterialSection{}, fmt.Errorf("load section files: %w", err)
	}
	files := make([]storage.FileObject, 0)
	for _, f := range fileRows {
		if uuid.UUID(f.MaterialSectionID.Bytes) != sectionID {
			continue
		}
		mapped, fErr := storage.ToFileObject(f)
		if fErr != nil {
			return MaterialSection{}, fErr
		}
		files = append(files, mapped)
	}
	return toMaterialSection(updated, files)
}

// DeleteMaterialSection deletes a MaterialSection and removes all of its S3 objects.
func (s *Service) DeleteMaterialSection(ctx context.Context, actor auth.SessionPrincipal, slug string, sectionID uuid.UUID) error {
	var objectKeys []string
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		locked, err := s.lockSessionBySlug(ctx, qtx, slug)
		if err != nil {
			return err
		}
		if err := ensureWriteAccessAndUnlocked(ctx, qtx, locked, actor); err != nil {
			return err
		}
		objectKeys, err = qtx.ListSectionFileObjectKeys(ctx, pgutil.UUID(sectionID))
		if err != nil {
			return fmt.Errorf("list section file keys: %w", err)
		}
		rowsAffected, err := qtx.DeleteMaterialSection(ctx, db.DeleteMaterialSectionParams{
			ID:        pgutil.UUID(sectionID),
			SessionID: locked.ID,
		})
		if err != nil {
			return fmt.Errorf("delete material section: %w", err)
		}
		if rowsAffected == 0 {
			return notFoundError("Material section not found")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if s.storageSvc != nil && len(objectKeys) > 0 {
		if remErr := s.storageSvc.RemoveObjects(ctx, objectKeys); remErr != nil {
			slog.Warn("failed to remove S3 objects for deleted material section", "section_id", sectionID, "error", remErr)
		}
	}
	return nil
}

func lockGroupsForTypeTx(
	ctx context.Context,
	qtx *db.Queries,
	groupType string,
	groupIDs []uuid.UUID,
	institutionTZ string,
) (map[uuid.UUID]db.LockAcademicGroupsByIDsRow, map[uuid.UUID]db.LockSpecialGroupsByIDsRow, error) {
	pgIDs := pgutil.UUIDSlice(groupIDs)
	if groupType == GroupTypeAcademic {
		rows, err := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
			InstitutionTz: institutionTZ,
			Ids:           pgIDs,
		})
		if err != nil {
			return nil, nil, fmt.Errorf("lock academic groups: %w", err)
		}
		byID := make(map[uuid.UUID]db.LockAcademicGroupsByIDsRow, len(rows))
		for _, r := range rows {
			id, uErr := pgutil.UUIDFromPG(r.ID)
			if uErr != nil {
				return nil, nil, fmt.Errorf("decode locked academic group id: %w", uErr)
			}
			byID[id] = r
		}
		return byID, nil, nil
	}
	rows, err := qtx.LockSpecialGroupsByIDs(ctx, db.LockSpecialGroupsByIDsParams{
		InstitutionTz: institutionTZ,
		Ids:           pgIDs,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("lock special groups: %w", err)
	}
	byID := make(map[uuid.UUID]db.LockSpecialGroupsByIDsRow, len(rows))
	for _, r := range rows {
		id, uErr := pgutil.UUIDFromPG(r.ID)
		if uErr != nil {
			return nil, nil, fmt.Errorf("decode locked special group id: %w", uErr)
		}
		byID[id] = r
	}
	return nil, byID, nil
}

func validateNewSessionGroupsTx(
	ctx context.Context,
	qtx *db.Queries,
	actor auth.SessionPrincipal,
	norm normalizedCreateSession,
	subjectID *uuid.UUID,
	institutionTZ string,
) error {
	lockedAcademic, lockedSpecial, err := lockGroupsForTypeTx(ctx, qtx, norm.groupType, norm.groupIDs, institutionTZ)
	if err != nil {
		return err
	}
	if norm.groupType == GroupTypeAcademic {
		return validateAcademicParticipantsLockedTx(ctx, qtx, actor, lockedAcademic, norm.groupIDs, norm.groupIDs, norm.rawAudiences, norm.audiences, subjectID, nil)
	}
	return validateSpecialParticipantsLockedTx(ctx, qtx, actor, lockedSpecial, norm.groupIDs, norm.groupIDs, subjectID, nil)
}

func validateAcademicParticipantsLockedTx(
	ctx context.Context,
	qtx *db.Queries,
	actor auth.SessionPrincipal,
	lockedByID map[uuid.UUID]db.LockAcademicGroupsByIDsRow,
	targetGroupIDs []uuid.UUID,
	addedGroupIDs []uuid.UUID,
	rawAudiences []AcademicAudienceInput,
	audiences []AcademicAudienceInput,
	subjectID *uuid.UUID,
	excludeSession *db.GetTeachingSessionForUpdateRow,
) error {
	for _, gid := range targetGroupIDs {
		if _, ok := lockedByID[gid]; !ok {
			return notFoundError("One or more academic groups not found")
		}
	}
	for _, gid := range addedGroupIDs {
		if lockedByID[gid].LifecycleState != academic.LifecycleOpen {
			return badRequestError(ErrCodeGroupNotOpen, "All participating academic groups must be OPEN")
		}
	}

	if subjectID == nil || *subjectID == uuid.Nil {
		return badRequestError(ErrCodeSubjectRequired, "subject_id is required for ACADEMIC sessions")
	}
	if len(addedGroupIDs) > 0 {
		if err := validateAcademicSubjectAndActorTx(ctx, qtx, actor, *subjectID, addedGroupIDs); err != nil {
			return err
		}
	}

	if err := validateAcademicAudiencesSubBatchesTx(ctx, qtx, rawAudiences); err != nil {
		return err
	}

	if excludeSession == nil || !excludeSession.EndedAt.Valid {
		if err := ensureNoLiveAcademicSessionConflictTx(ctx, qtx, audiences, excludeSession); err != nil {
			return err
		}
	}
	return nil
}

func validateAcademicSubjectAndActorTx(
	ctx context.Context,
	qtx *db.Queries,
	actor auth.SessionPrincipal,
	subjectID uuid.UUID,
	groupIDs []uuid.UUID,
) error {
	if _, err := qtx.GetSubjectByID(ctx, pgutil.UUID(subjectID)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return notFoundError("Subject not found")
		}
		return fmt.Errorf("load subject: %w", err)
	}
	pgIDs := pgutil.UUIDSlice(groupIDs)
	mappedCount, err := qtx.CountSubjectMappingsForAcademicGroups(ctx, db.CountSubjectMappingsForAcademicGroupsParams{
		SubjectID:        pgutil.UUID(subjectID),
		AcademicGroupIds: pgIDs,
	})
	if err != nil {
		return fmt.Errorf("check subject group mappings: %w", err)
	}
	if mappedCount != int64(len(groupIDs)) {
		msg, msgErr := formatUnmappedSubjectErrorTx(ctx, qtx, subjectID, pgIDs)
		if msgErr != nil {
			return msgErr
		}
		return badRequestError(ErrCodeSubjectNotMapped, msg)
	}

	switch actor.ActiveRole {
	case auth.RoleAdmin, auth.RoleManagement, auth.RoleFaculty:
		return nil
	case auth.RoleGuestInstructor:
		allocCount, err := qtx.CountActiveAcademicInstructorAllocationsForGroups(ctx, db.CountActiveAcademicInstructorAllocationsForGroupsParams{
			InstructorID:     pgutil.UUID(actor.PersonID),
			AcademicGroupIds: pgIDs,
		})
		if err != nil {
			return fmt.Errorf("check guest academic allocations: %w", err)
		}
		if allocCount != int64(len(groupIDs)) {
			return forbiddenError(ErrCodeForbidden, "Guest instructor must be allocated to every participating academic group")
		}
		return nil
	default:
		return forbiddenError(ErrCodeForbidden, "Insufficient permissions")
	}
}

func validateSpecialParticipantsLockedTx(
	ctx context.Context,
	qtx *db.Queries,
	actor auth.SessionPrincipal,
	lockedByID map[uuid.UUID]db.LockSpecialGroupsByIDsRow,
	targetGroupIDs []uuid.UUID,
	addedGroupIDs []uuid.UUID,
	subjectID *uuid.UUID,
	excludeSession *db.GetTeachingSessionForUpdateRow,
) error {
	for _, gid := range targetGroupIDs {
		if _, ok := lockedByID[gid]; !ok {
			return notFoundError("One or more special groups not found")
		}
	}
	for _, gid := range addedGroupIDs {
		if lockedByID[gid].LifecycleState != academic.LifecycleOpen {
			return badRequestError(ErrCodeGroupNotOpen, "All participating special groups must be OPEN")
		}
	}

	if excludeSession == nil && subjectID != nil && *subjectID != uuid.Nil {
		if _, err := qtx.GetSubjectByID(ctx, pgutil.UUID(*subjectID)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("Subject not found")
			}
			return fmt.Errorf("load optional subject: %w", err)
		}
	}

	if len(addedGroupIDs) == 0 {
		return nil
	}

	pgAdded := pgutil.UUIDSlice(addedGroupIDs)
	if excludeSession == nil || !excludeSession.EndedAt.Valid {
		var excludePG pgtype.UUID
		if excludeSession != nil {
			excludePG = excludeSession.ID
		}
		liveCount, err := qtx.CountLiveSessionsForSpecialGroups(ctx, db.CountLiveSessionsForSpecialGroupsParams{
			SpecialGroupIds:  pgAdded,
			ExcludeSessionID: excludePG,
		})
		if err != nil {
			return fmt.Errorf("check live special sessions: %w", err)
		}
		if liveCount > 0 {
			return conflictError(ErrCodeGroupAlreadyLive, "One or more participating special groups already have a LIVE session")
		}
	}

	return checkSpecialInstructorAllocationTx(ctx, qtx, actor, pgAdded, len(addedGroupIDs))
}

func checkSpecialInstructorAllocationTx(
	ctx context.Context,
	qtx *db.Queries,
	actor auth.SessionPrincipal,
	pgAdded []pgtype.UUID,
	addedCount int,
) error {
	switch actor.ActiveRole {
	case auth.RoleAdmin, auth.RoleManagement:
		return nil
	case auth.RoleFaculty, auth.RoleGuestInstructor:
		allocCount, err := qtx.CountActiveSpecialInstructorAllocationsForGroups(ctx, db.CountActiveSpecialInstructorAllocationsForGroupsParams{
			InstructorID:    pgutil.UUID(actor.PersonID),
			SpecialGroupIds: pgAdded,
		})
		if err != nil {
			return fmt.Errorf("check special group instructor allocations: %w", err)
		}
		if allocCount != int64(addedCount) {
			return forbiddenError(ErrCodeForbidden, "Instructor must be allocated to every participating special group")
		}
		return nil
	default:
		return forbiddenError(ErrCodeForbidden, "Insufficient permissions")
	}
}

func (s *Service) resolveSessionBySlug(ctx context.Context, q *db.Queries, slug string) (db.GetTeachingSessionByAnchorIDRow, error) {
	if anchorID, ok := slugutil.ExtractTrailingAnchorID(slug); ok {
		row, err := q.GetTeachingSessionByAnchorID(ctx, anchorID)
		if err == nil {
			return row, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return db.GetTeachingSessionByAnchorIDRow{}, fmt.Errorf("lookup session by anchor_id: %w", err)
		}
	}
	if parsedID, parseErr := uuid.Parse(strings.TrimSpace(slug)); parseErr == nil {
		row, err := q.GetTeachingSessionByID(ctx, pgutil.UUID(parsedID))
		if err == nil {
			return db.GetTeachingSessionByAnchorIDRow(row), nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return db.GetTeachingSessionByAnchorIDRow{}, fmt.Errorf("lookup session by id: %w", err)
		}
	}
	return db.GetTeachingSessionByAnchorIDRow{}, notFoundError("Teaching session not found")
}

func (s *Service) lockSessionBySlug(ctx context.Context, qtx *db.Queries, slug string) (db.GetTeachingSessionForUpdateRow, error) {
	resolved, err := s.resolveSessionBySlug(ctx, qtx, slug)
	if err != nil {
		return db.GetTeachingSessionForUpdateRow{}, err
	}
	locked, err := qtx.GetTeachingSessionForUpdate(ctx, resolved.ID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.GetTeachingSessionForUpdateRow{}, notFoundError("Teaching session not found")
		}
		return db.GetTeachingSessionForUpdateRow{}, fmt.Errorf("lock teaching session: %w", err)
	}
	return locked, nil
}

func ensureWriteAccessAndUnlocked(ctx context.Context, qtx *db.Queries, locked db.GetTeachingSessionForUpdateRow, actor auth.SessionPrincipal) error {
	if err := ensureSessionWriteAccess(ctx, qtx, locked, actor); err != nil {
		return err
	}
	if locked.LifecycleState == LifecycleLocked {
		return forbiddenError(ErrCodeSessionLocked, "Teaching session is locked 24 hours after ending")
	}
	return nil
}

func ensureSessionWriteAccess(ctx context.Context, qtx *db.Queries, locked db.GetTeachingSessionForUpdateRow, actor auth.SessionPrincipal) error {
	err := storage.EnsureSessionWriteAccess(ctx, qtx, db.GetSessionAuthAndLockStateRow{
		ID:             locked.ID,
		GroupType:      locked.GroupType,
		InstructorID:   locked.InstructorID,
		EndedAt:        locked.EndedAt,
		LifecycleState: locked.LifecycleState,
	}, actor)
	return mapStorageError(err)
}

func ensureEndAccess(ctx context.Context, qtx *db.Queries, locked db.GetTeachingSessionForUpdateRow, actor auth.SessionPrincipal) error {
	if actor.ActiveRole == auth.RoleAdmin || actor.ActiveRole == auth.RoleManagement {
		if !auth.HasCapability(actor.ActiveRole, auth.CapSessionAdminEnd) {
			return forbiddenError(ErrCodeForbidden, "Insufficient permissions to end session")
		}
		return nil
	}
	return ensureSessionWriteAccess(ctx, qtx, locked, actor)
}

func ensureParticipantsAccess(ctx context.Context, qtx *db.Queries, locked db.GetTeachingSessionForUpdateRow, actor auth.SessionPrincipal) error {
	if actor.ActiveRole == auth.RoleAdmin || actor.ActiveRole == auth.RoleManagement {
		if !auth.HasCapability(actor.ActiveRole, auth.CapSessionAdminParticipantsUpdate) {
			return forbiddenError(ErrCodeForbidden, "Insufficient permissions to update session participants")
		}
		return nil
	}
	return ensureSessionWriteAccess(ctx, qtx, locked, actor)
}

func loadHierarchyLevels(ctx context.Context, q *db.Queries) ([]academic.HierarchyLevel, error) {
	levelRows, err := q.ListAcademicHierarchyLevels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list hierarchy levels: %w", err)
	}
	levels := make([]academic.HierarchyLevel, 0, len(levelRows))
	for _, lr := range levelRows {
		lid, lErr := pgutil.UUIDFromPG(lr.ID)
		if lErr != nil {
			return nil, fmt.Errorf("decode hierarchy level id: %w", lErr)
		}
		levels = append(levels, academic.HierarchyLevel{
			ID:         lid,
			Position:   int(lr.Position),
			Key:        lr.Key,
			Label:      lr.Label,
			IsRequired: lr.IsRequired,
			CreatedAt:  lr.CreatedAt.Time.UTC(),
		})
	}
	return levels, nil
}

const maxListedUnmappedGroups = 5

func formatUnmappedSubjectErrorTx(ctx context.Context, qtx *db.Queries, subjectID uuid.UUID, pgGroupIDs []pgtype.UUID) (string, error) {
	levels, err := loadHierarchyLevels(ctx, qtx)
	if err != nil {
		return "", err
	}
	rows, err := qtx.ListUnmappedAcademicGroupTiers(ctx, db.ListUnmappedAcademicGroupTiersParams{
		SubjectID:        pgutil.UUID(subjectID),
		AcademicGroupIds: pgGroupIDs,
	})
	if err != nil {
		return "", fmt.Errorf("list unmapped academic groups: %w", err)
	}
	labels := make([]string, 0, min(len(rows), maxListedUnmappedGroups))
	for i, r := range rows {
		if i >= maxListedUnmappedGroups {
			break
		}
		tiers := make(map[string]*string)
		if len(r.Tiers) > 0 {
			if uErr := json.Unmarshal(r.Tiers, &tiers); uErr != nil {
				return "", fmt.Errorf("decode unmapped academic group tiers: %w", uErr)
			}
		}
		label := academic.FormatGroupLabel(levels, tiers)
		if label == "" {
			label = r.CanonicalKey
		}
		labels = append(labels, label)
	}
	if len(labels) == 0 {
		return "This subject isn't mapped to every selected academic group. Map it first or remove the unmapped group.", nil
	}
	if len(labels) == 1 && len(rows) == 1 {
		return fmt.Sprintf("This subject isn't mapped to %s. Map it first or remove that group.", labels[0]), nil
	}
	extra := len(rows) - len(labels)
	listed := strings.Join(labels, ", ")
	if extra > 0 {
		listed = fmt.Sprintf("%s, and %d more", listed, extra)
	}
	return fmt.Sprintf("This subject isn't mapped to: %s. Map it first or remove those groups.", listed), nil
}

func (s *Service) loadGroupsBySessionIDs(ctx context.Context, q *db.Queries, sessionPGIDs []pgtype.UUID) (map[uuid.UUID][]GroupSummary, error) {
	levels, err := loadHierarchyLevels(ctx, q)
	if err != nil {
		return nil, err
	}

	groupRows, err := q.ListSessionGroupsBySessionIDs(ctx, sessionPGIDs)
	if err != nil {
		return nil, fmt.Errorf("list session groups: %w", err)
	}

	out := make(map[uuid.UUID][]GroupSummary)
	for _, gr := range groupRows {
		sid, sErr := pgutil.UUIDFromPG(gr.SessionID)
		if sErr != nil {
			return nil, fmt.Errorf("decode session_id: %w", sErr)
		}
		gid, gErr := pgutil.UUIDFromPG(gr.GroupID)
		if gErr != nil {
			return nil, fmt.Errorf("decode group_id: %w", gErr)
		}

		name, slug, fmtErr := formatSessionGroupNameSlug(levels, gr)
		if fmtErr != nil {
			return nil, fmtErr
		}

		var subBatch *SubBatchRef
		if gr.SubBatchID.Valid && gr.SubBatchName != nil {
			sbID, sbErr := pgutil.UUIDFromPG(gr.SubBatchID)
			if sbErr != nil {
				return nil, fmt.Errorf("decode sub_batch_id: %w", sbErr)
			}
			subBatch = &SubBatchRef{
				ID:   sbID,
				Name: *gr.SubBatchName,
			}
		}
		out[sid] = append(out[sid], GroupSummary{
			ID:        gid,
			AnchorID:  gr.AnchorID,
			Slug:      slug,
			Name:      name,
			GroupType: gr.GroupType,
			SubBatch:  subBatch,
		})
	}
	return out, nil
}

func validateTextBlockContent(content string) error {
	if strings.TrimSpace(content) == "" {
		return badRequestError(ErrCodeBadRequest, "Text block content cannot be empty")
	}
	if utf8.RuneCountInString(content) > MaxTextBlockLength {
		return badRequestError(ErrCodeBadRequest, "Text block content exceeds 32,768 characters")
	}
	return nil
}

func mapStorageError(err error) error {
	if err == nil {
		return nil
	}
	if sErr, ok := storage.AsError(err); ok {
		return newError(sErr.Status, sErr.Code, sErr.Message, sErr.Err)
	}
	return err
}

func dedupeAndSortUUIDs(in []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(in))
	out := make([]uuid.UUID, 0, len(in))
	for _, id := range in {
		if id == uuid.Nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	slices.SortFunc(out, func(a, b uuid.UUID) int {
		return strings.Compare(a.String(), b.String())
	})
	return out
}

func isUniqueViolation(err error, constraintName string) bool {
	return pgutil.IsUniqueConstraint(err, constraintName)
}

func escapeLikePattern(raw string) string {
	return "%" + pgutil.EscapeLike(raw) + "%"
}

func toSessionSummary(
	pgID pgtype.UUID,
	anchorID, title, groupType string,
	pgSubjectID pgtype.UUID,
	subjectCode, subjectName *string,
	pgInstructorID pgtype.UUID,
	instructorName, lifecycleState string,
	startedAt, endedAt, editableUntil, createdAt, updatedAt pgtype.Timestamptz,
) (SessionSummary, error) {
	id, err := pgutil.UUIDFromPG(pgID)
	if err != nil {
		return SessionSummary{}, fmt.Errorf("decode session id: %w", err)
	}
	instructorID, err := pgutil.UUIDFromPG(pgInstructorID)
	if err != nil {
		return SessionSummary{}, fmt.Errorf("decode instructor id: %w", err)
	}
	var subjectID *uuid.UUID
	if pgSubjectID.Valid {
		sid, sErr := pgutil.UUIDFromPG(pgSubjectID)
		if sErr != nil {
			return SessionSummary{}, fmt.Errorf("decode subject id: %w", sErr)
		}
		subjectID = &sid
	}
	var endedPtr *time.Time
	if endedAt.Valid {
		t := endedAt.Time.UTC()
		endedPtr = &t
	}
	var editablePtr *time.Time
	if editableUntil.Valid {
		t := editableUntil.Time.UTC()
		editablePtr = &t
	}
	return SessionSummary{
		ID:             id,
		AnchorID:       anchorID,
		Slug:           formatSessionSlug(title, anchorID),
		Title:          title,
		GroupType:      groupType,
		SubjectID:      subjectID,
		SubjectCode:    subjectCode,
		SubjectName:    subjectName,
		InstructorID:   instructorID,
		InstructorName: instructorName,
		LifecycleState: lifecycleState,
		StartedAt:      startedAt.Time.UTC(),
		EndedAt:        endedPtr,
		EditableUntil:  editablePtr,
		CreatedAt:      createdAt.Time.UTC(),
		UpdatedAt:      updatedAt.Time.UTC(),
	}, nil
}

func toTextBlock(r db.SessionTextBlock) (TextBlock, error) {
	id, err := pgutil.UUIDFromPG(r.ID)
	if err != nil {
		return TextBlock{}, fmt.Errorf("decode text block id: %w", err)
	}
	sessID, err := pgutil.UUIDFromPG(r.SessionID)
	if err != nil {
		return TextBlock{}, fmt.Errorf("decode text block session_id: %w", err)
	}
	return TextBlock{
		ID:        id,
		SessionID: sessID,
		Position:  int(r.Position),
		Content:   r.Content,
		CreatedAt: r.CreatedAt.Time.UTC(),
		UpdatedAt: r.UpdatedAt.Time.UTC(),
	}, nil
}

func toMaterialSection(r db.MaterialSection, files []storage.FileObject) (MaterialSection, error) {
	id, err := pgutil.UUIDFromPG(r.ID)
	if err != nil {
		return MaterialSection{}, fmt.Errorf("decode material section id: %w", err)
	}
	sessID, err := pgutil.UUIDFromPG(r.SessionID)
	if err != nil {
		return MaterialSection{}, fmt.Errorf("decode material section session_id: %w", err)
	}
	return MaterialSection{
		ID:        id,
		SessionID: sessID,
		Name:      r.Name,
		Files:     files,
		CreatedAt: r.CreatedAt.Time.UTC(),
		UpdatedAt: r.UpdatedAt.Time.UTC(),
	}, nil
}

type normalizedCreateSession struct {
	title        string
	groupType    string
	groupIDs     []uuid.UUID
	audiences    []AcademicAudienceInput
	rawAudiences []AcademicAudienceInput
	specialIDs   []uuid.UUID
}

func validateCreateSessionInput(input CreateSessionInput) (normalizedCreateSession, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return normalizedCreateSession{}, badRequestError(ErrCodeBadRequest, "Session title is required")
	}

	groupType := strings.ToUpper(strings.TrimSpace(input.GroupType))
	if groupType != GroupTypeAcademic && groupType != GroupTypeSpecial {
		return normalizedCreateSession{}, badRequestError(ErrCodeBadRequest, "group_type must be ACADEMIC or SPECIAL")
	}

	audiences, academicIDs, err := normalizeAcademicAudiences(input.Audiences)
	if err != nil {
		return normalizedCreateSession{}, err
	}
	specialIDs := dedupeAndSortUUIDs(input.SpecialGroupIDs)
	targetIDs, err := selectParticipantTargetIDs(groupType, academicIDs, specialIDs)
	if err != nil {
		if apiErr, ok := apperr.As(err); ok && apiErr.Code == ErrCodeCannotRemoveLastGroup {
			return normalizedCreateSession{}, badRequestError(ErrCodeBadRequest, "At least one participating group is required")
		}
		return normalizedCreateSession{}, err
	}

	if groupType == GroupTypeAcademic && (input.SubjectID == nil || *input.SubjectID == uuid.Nil) {
		return normalizedCreateSession{}, badRequestError(ErrCodeSubjectRequired, "subject_id is required for ACADEMIC sessions")
	}

	return normalizedCreateSession{
		title:        title,
		groupType:    groupType,
		groupIDs:     targetIDs,
		audiences:    audiences,
		rawAudiences: input.Audiences,
		specialIDs:   specialIDs,
	}, nil
}

// normalizeAcademicAudiences validates, deduplicates, absorbs sub-batches when Whole cohort is present,
// and returns deterministically sorted audiences plus unique sorted academic group IDs.
func normalizeAcademicAudiences(in []AcademicAudienceInput) ([]AcademicAudienceInput, []uuid.UUID, error) {
	if len(in) == 0 {
		return nil, nil, nil
	}
	wholeGroups := make(map[uuid.UUID]struct{})
	subBatchesByGroup := make(map[uuid.UUID]map[uuid.UUID]struct{})
	for _, a := range in {
		if a.AcademicGroupID == uuid.Nil {
			return nil, nil, badRequestError(ErrCodeBadRequest, "academic_group_id must be a valid UUID")
		}
		if a.SubBatchID == nil {
			wholeGroups[a.AcademicGroupID] = struct{}{}
			continue
		}
		if *a.SubBatchID == uuid.Nil {
			return nil, nil, badRequestError(ErrCodeBadRequest, "sub_batch_id must be a valid UUID")
		}
		if subBatchesByGroup[a.AcademicGroupID] == nil {
			subBatchesByGroup[a.AcademicGroupID] = make(map[uuid.UUID]struct{})
		}
		subBatchesByGroup[a.AcademicGroupID][*a.SubBatchID] = struct{}{}
	}

	groupIDSet := make(map[uuid.UUID]struct{}, len(wholeGroups)+len(subBatchesByGroup))
	for gid := range wholeGroups {
		groupIDSet[gid] = struct{}{}
	}
	for gid := range subBatchesByGroup {
		groupIDSet[gid] = struct{}{}
	}
	groupIDs := make([]uuid.UUID, 0, len(groupIDSet))
	for gid := range groupIDSet {
		groupIDs = append(groupIDs, gid)
	}
	slices.SortFunc(groupIDs, func(a, b uuid.UUID) int {
		return strings.Compare(a.String(), b.String())
	})

	out := make([]AcademicAudienceInput, 0, len(in))
	for _, gid := range groupIDs {
		if _, isWhole := wholeGroups[gid]; isWhole {
			out = append(out, AcademicAudienceInput{AcademicGroupID: gid, SubBatchID: nil})
			continue
		}
		sbSet := subBatchesByGroup[gid]
		sbIDs := make([]uuid.UUID, 0, len(sbSet))
		for sbID := range sbSet {
			sbIDs = append(sbIDs, sbID)
		}
		slices.SortFunc(sbIDs, func(a, b uuid.UUID) int {
			return strings.Compare(a.String(), b.String())
		})
		for _, sbID := range sbIDs {
			sbCopy := sbID
			out = append(out, AcademicAudienceInput{AcademicGroupID: gid, SubBatchID: &sbCopy})
		}
	}
	return out, groupIDs, nil
}

func selectParticipantTargetIDs(groupType string, academicIDs, specialIDs []uuid.UUID) ([]uuid.UUID, error) {
	if len(academicIDs) > 0 && len(specialIDs) > 0 {
		return nil, badRequestError(ErrCodeGroupTypeMismatch, "Teaching session cannot mix ACADEMIC and SPECIAL groups")
	}
	if groupType == GroupTypeAcademic && len(specialIDs) > 0 {
		return nil, badRequestError(ErrCodeGroupTypeMismatch, "ACADEMIC session cannot include SPECIAL groups")
	}
	if groupType == GroupTypeSpecial && len(academicIDs) > 0 {
		return nil, badRequestError(ErrCodeGroupTypeMismatch, "SPECIAL session cannot include ACADEMIC groups")
	}
	targetIDs := academicIDs
	if groupType == GroupTypeSpecial {
		targetIDs = specialIDs
	}
	if len(targetIDs) == 0 {
		return nil, badRequestError(ErrCodeCannotRemoveLastGroup, "Teaching session must keep at least one participating group")
	}
	return targetIDs, nil
}

func insertTeachingSessionWithGroupsTx(
	ctx context.Context,
	qtx *db.Queries,
	instructorID uuid.UUID,
	norm normalizedCreateSession,
	subjectID *uuid.UUID,
) (uuid.UUID, error) {
	var subjectPG pgtype.UUID
	if subjectID != nil && *subjectID != uuid.Nil {
		subjectPG = pgutil.UUID(*subjectID)
	}

	for range 5 {
		anchorID, genErr := slugutil.GenerateAnchorID()
		if genErr != nil {
			return uuid.Nil, genErr
		}
		row, insErr := qtx.CreateTeachingSession(ctx, db.CreateTeachingSessionParams{
			AnchorID:     anchorID,
			Title:        norm.title,
			GroupType:    norm.groupType,
			SubjectID:    subjectPG,
			InstructorID: pgutil.UUID(instructorID),
		})
		if insErr != nil {
			if isUniqueViolation(insErr, "teaching_sessions_anchor_id_key") {
				continue
			}
			return uuid.Nil, fmt.Errorf("create teaching session: %w", insErr)
		}
		sessionID, idErr := pgutil.UUIDFromPG(row.ID)
		if idErr != nil {
			return uuid.Nil, fmt.Errorf("decode session id: %w", idErr)
		}
		if err := insertSessionGroupsBatchTx(ctx, qtx, row.ID, norm.groupType, norm.audiences, norm.specialIDs); err != nil {
			return uuid.Nil, err
		}
		return sessionID, nil
	}
	return uuid.Nil, errors.New("failed to generate unique teaching session anchor_id")
}

func audiencePGColumns(audiences []AcademicAudienceInput) ([]pgtype.UUID, []pgtype.UUID) {
	agIDs := make([]pgtype.UUID, len(audiences))
	sbIDs := make([]pgtype.UUID, len(audiences))
	for i, a := range audiences {
		agIDs[i] = pgutil.UUID(a.AcademicGroupID)
		if a.SubBatchID != nil && *a.SubBatchID != uuid.Nil {
			sbIDs[i] = pgutil.UUID(*a.SubBatchID)
		}
	}
	return agIDs, sbIDs
}

func insertSessionGroupsBatchTx(
	ctx context.Context,
	qtx *db.Queries,
	sessionID pgtype.UUID,
	groupType string,
	audiences []AcademicAudienceInput,
	specialIDs []uuid.UUID,
) error {
	if groupType == GroupTypeAcademic {
		agIDs, sbIDs := audiencePGColumns(audiences)
		if err := qtx.InsertSessionAcademicAudiencesBatch(ctx, db.InsertSessionAcademicAudiencesBatchParams{
			SessionID:        sessionID,
			AcademicGroupIds: agIDs,
			SubBatchIds:      sbIDs,
		}); err != nil {
			return fmt.Errorf("insert session academic audiences: %w", err)
		}
		return nil
	}
	if err := qtx.InsertSessionSpecialGroupsBatch(ctx, db.InsertSessionSpecialGroupsBatchParams{
		SessionID:       sessionID,
		SpecialGroupIds: pgutil.UUIDSlice(specialIDs),
	}); err != nil {
		return fmt.Errorf("insert session special groups: %w", err)
	}
	return nil
}

func buildListSessionsParams(viewer auth.SessionPrincipal, filter ListSessionsFilter) (db.ListTeachingSessionsParams, db.CountTeachingSessionsParams, error) {
	if filter.From != nil && filter.To != nil && filter.From.After(*filter.To) {
		return db.ListTeachingSessionsParams{}, db.CountTeachingSessionsParams{}, badRequestError(ErrCodeBadRequest, "from must not be after to")
	}
	if filter.Limit < 0 || filter.Limit > 200 {
		return db.ListTeachingSessionsParams{}, db.CountTeachingSessionsParams{}, badRequestError(ErrCodeBadRequest, "limit must be between 1 and 200")
	}
	if filter.Offset < 0 || filter.Offset > math.MaxInt32 {
		return db.ListTeachingSessionsParams{}, db.CountTeachingSessionsParams{}, badRequestError(ErrCodeBadRequest, "offset must be between 0 and 2147483647")
	}
	limit := filter.Limit
	if limit == 0 {
		limit = 100
	}

	norm, err := normalizeSessionFilters(
		filter.GroupType,
		filter.AcademicGroupID,
		filter.SpecialGroupID,
		filter.SubBatchID,
		filter.SubjectID,
		filter.LifecycleState,
		filter.Query,
	)
	if err != nil {
		return db.ListTeachingSessionsParams{}, db.CountTeachingSessionsParams{}, err
	}

	var fromPG, toPG pgtype.Timestamptz
	if filter.From != nil {
		fromPG = pgtype.Timestamptz{Time: filter.From.UTC(), Valid: true}
	}
	if filter.To != nil {
		toPG = pgtype.Timestamptz{Time: filter.To.UTC(), Valid: true}
	}

	viewerRole := string(viewer.ActiveRole)
	viewerID := pgutil.UUID(viewer.PersonID)
	listParams := db.ListTeachingSessionsParams{
		GroupType:       norm.groupType,
		AcademicGroupID: norm.academicGroup,
		SpecialGroupID:  norm.specialGroup,
		SubBatchID:      norm.subBatch,
		SubjectID:       norm.subject,
		FromTs:          fromPG,
		ToTs:            toPG,
		LifecycleState:  norm.lifecycleState,
		SearchLike:      norm.searchLike,
		IncludeContent:  filter.IncludeContent,
		ViewerRole:      viewerRole,
		ViewerID:        viewerID,
		PageOffset:      int32(filter.Offset),
		PageLimit:       int32(limit),
	}
	countParams := db.CountTeachingSessionsParams{
		GroupType:       norm.groupType,
		AcademicGroupID: norm.academicGroup,
		SpecialGroupID:  norm.specialGroup,
		SubBatchID:      norm.subBatch,
		SubjectID:       norm.subject,
		FromTs:          fromPG,
		ToTs:            toPG,
		LifecycleState:  norm.lifecycleState,
		SearchLike:      norm.searchLike,
		IncludeContent:  filter.IncludeContent,
		ViewerRole:      viewerRole,
		ViewerID:        viewerID,
	}
	return listParams, countParams, nil
}

func extractSessionGroupIDs(rows []db.ListSessionGroupIDsRow) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(rows))
	for _, er := range rows {
		if er.AcademicGroupID.Valid {
			if id, err := pgutil.UUIDFromPG(er.AcademicGroupID); err == nil {
				out = append(out, id)
			}
		}
		if er.SpecialGroupID.Valid {
			if id, err := pgutil.UUIDFromPG(er.SpecialGroupID); err == nil {
				out = append(out, id)
			}
		}
	}
	return dedupeAndSortUUIDs(out)
}

func mergeGroupIDs(a, b []uuid.UUID) []uuid.UUID {
	combined := make([]uuid.UUID, 0, len(a)+len(b))
	combined = append(combined, a...)
	combined = append(combined, b...)
	return dedupeAndSortUUIDs(combined)
}

func diffUUIDs(target, existing []uuid.UUID) []uuid.UUID {
	existingSet := make(map[uuid.UUID]struct{}, len(existing))
	for _, id := range existing {
		existingSet[id] = struct{}{}
	}
	added := make([]uuid.UUID, 0)
	for _, id := range target {
		if _, ok := existingSet[id]; !ok {
			added = append(added, id)
		}
	}
	return added
}

func allIDsInSet(subset, superset []uuid.UUID) bool {
	set := make(map[uuid.UUID]struct{}, len(superset))
	for _, id := range superset {
		set[id] = struct{}{}
	}
	for _, id := range subset {
		if _, ok := set[id]; !ok {
			return false
		}
	}
	return true
}

func sessionGroupsContain(existingRows []db.ListSessionGroupIDsRow, groupID uuid.UUID) bool {
	for _, er := range existingRows {
		if er.AcademicGroupID.Valid && uuid.UUID(er.AcademicGroupID.Bytes) == groupID {
			return true
		}
		if er.SpecialGroupID.Valid && uuid.UUID(er.SpecialGroupID.Bytes) == groupID {
			return true
		}
	}
	return false
}

func sessionGroupsHaveOtherGroup(existingRows []db.ListSessionGroupIDsRow, groupID uuid.UUID) bool {
	for _, er := range existingRows {
		if er.AcademicGroupID.Valid && uuid.UUID(er.AcademicGroupID.Bytes) != groupID {
			return true
		}
		if er.SpecialGroupID.Valid && uuid.UUID(er.SpecialGroupID.Bytes) != groupID {
			return true
		}
	}
	return false
}

func validateTextBlockReorderIDs(existing []db.SessionTextBlock, blockIDs []uuid.UUID) error {
	if len(existing) != len(blockIDs) {
		return badRequestError(ErrCodeBadRequest, "block_ids must contain all text blocks in the session")
	}
	existingSet := make(map[uuid.UUID]struct{}, len(existing))
	for _, b := range existing {
		id, idErr := pgutil.UUIDFromPG(b.ID)
		if idErr != nil {
			return fmt.Errorf("decode text block id: %w", idErr)
		}
		existingSet[id] = struct{}{}
	}
	seen := make(map[uuid.UUID]struct{}, len(blockIDs))
	for _, id := range blockIDs {
		if _, ok := existingSet[id]; !ok {
			return badRequestError(ErrCodeBadRequest, "block_ids contains an unknown text block")
		}
		if _, dup := seen[id]; dup {
			return badRequestError(ErrCodeBadRequest, "block_ids contains duplicate entries")
		}
		seen[id] = struct{}{}
	}
	return nil
}

func validateAcademicAudiencesSubBatchesTx(ctx context.Context, qtx *db.Queries, audiences []AcademicAudienceInput) error {
	for _, a := range audiences {
		if a.SubBatchID == nil || *a.SubBatchID == uuid.Nil {
			continue
		}
		sb, sbErr := qtx.GetAcademicSubBatchByID(ctx, pgutil.UUID(*a.SubBatchID))
		if sbErr != nil {
			if errors.Is(sbErr, pgx.ErrNoRows) {
				return notFoundError("Sub-batch not found")
			}
			return fmt.Errorf("load academic sub-batch: %w", sbErr)
		}
		sbGroupID, gErr := pgutil.UUIDFromPG(sb.AcademicGroupID)
		if gErr != nil {
			return fmt.Errorf("decode sub-batch academic_group_id: %w", gErr)
		}
		if sbGroupID != a.AcademicGroupID {
			return badRequestError(ErrCodeBadRequest, "Sub-batch does not belong to the participating academic group")
		}
	}
	return nil
}

func formatSessionGroupNameSlug(levels []academic.HierarchyLevel, gr db.ListSessionGroupsBySessionIDsRow) (string, string, error) {
	if gr.GroupType != GroupTypeAcademic {
		var name string
		if gr.SpecialGroupName != nil {
			name = *gr.SpecialGroupName
		}
		return name, academic.FormatSpecialGroupSlug(name, gr.AnchorID), nil
	}

	tiers := make(map[string]*string)
	if len(gr.Tiers) > 0 {
		if uErr := json.Unmarshal(gr.Tiers, &tiers); uErr != nil {
			return "", "", fmt.Errorf("decode academic group tiers: %w", uErr)
		}
	}
	name := academic.FormatGroupLabel(levels, tiers)
	if name == "" && gr.CanonicalKey != nil {
		name = *gr.CanonicalKey
	}
	return name, academic.FormatGroupSlug(levels, tiers, gr.AnchorID), nil
}

func ensureNoLiveAcademicSessionConflictTx(
	ctx context.Context,
	qtx *db.Queries,
	audiences []AcademicAudienceInput,
	excludeSession *db.GetTeachingSessionForUpdateRow,
) error {
	var excludePG pgtype.UUID
	if excludeSession != nil {
		excludePG = excludeSession.ID
	}
	agIDs, sbIDs := audiencePGColumns(audiences)
	conflicts, err := qtx.ListConflictingLiveAcademicSessions(ctx, db.ListConflictingLiveAcademicSessionsParams{
		ExcludeSessionID:  excludePG,
		TargetAcademicIds: agIDs,
		TargetSubBatchIds: sbIDs,
	})
	if err != nil {
		return fmt.Errorf("check live academic sessions: %w", err)
	}
	if len(conflicts) > 0 {
		return conflictError(ErrCodeGroupAlreadyLive, "One or more participating academic groups or sub-batches already have a LIVE session")
	}
	return nil
}
