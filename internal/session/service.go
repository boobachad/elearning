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

// CreateSession validates all 6 pre-start gates inside a transaction and starts a LIVE TeachingSession.
func (s *Service) CreateSession(ctx context.Context, actor auth.SessionPrincipal, input CreateSessionInput) (SessionDetail, error) {
	norm, err := validateCreateSessionInput(input)
	if err != nil {
		return SessionDetail{}, err
	}

	var sessionID uuid.UUID
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		pgIDs := pgutil.UUIDSlice(norm.targetIDs)

		if err := validateSessionGroupsForTypeTx(ctx, qtx, actor, norm.groupType, norm.targetIDs, pgIDs, input.SubjectID, input.SubBatchID, nil, s.loc.String()); err != nil {
			return err
		}

		var insErr error
		sessionID, insErr = insertTeachingSessionWithGroupsTx(ctx, qtx, actor.PersonID, norm, input.SubjectID, input.SubBatchID, pgIDs)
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
			r.SubBatchID, r.SubBatchName,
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
		row.SubBatchID, row.SubBatchName,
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

// UpdateParticipants replaces the participating group list for a non-locked TeachingSession.
func (s *Service) UpdateParticipants(ctx context.Context, actor auth.SessionPrincipal, slug string, input UpdateParticipantsInput) (SessionDetail, error) {
	academicIDs := dedupeAndSortUUIDs(input.AcademicGroupIDs)
	specialIDs := dedupeAndSortUUIDs(input.SpecialGroupIDs)

	var sessionID uuid.UUID
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		locked, err := s.lockMutableParticipantsSessionTx(ctx, qtx, actor, slug)
		if err != nil {
			return err
		}
		targetIDs, err := selectParticipantTargetIDs(locked.GroupType, academicIDs, specialIDs)
		if err != nil {
			return err
		}

		existingRows, err := qtx.ListSessionGroupIDs(ctx, locked.ID)
		if err != nil {
			return fmt.Errorf("list existing session groups: %w", err)
		}
		if err := validateAddedParticipantsTx(ctx, qtx, actor, locked, existingRows, targetIDs, s.loc.String()); err != nil {
			return err
		}

		if err := qtx.DeleteSessionGroupsBySessionID(ctx, locked.ID); err != nil {
			return fmt.Errorf("clear session groups: %w", err)
		}
		if err := insertSessionGroupsBatchTx(ctx, qtx, locked.ID, locked.GroupType, pgutil.UUIDSlice(targetIDs)); err != nil {
			return err
		}

		sessionID, err = pgutil.UUIDFromPG(locked.ID)
		return err
	})
	if err != nil {
		return SessionDetail{}, err
	}
	return s.GetSessionByID(ctx, actor, sessionID)
}

// RemoveSessionGroup removes a single participating group, rejecting removal of the last group.
func (s *Service) RemoveSessionGroup(ctx context.Context, actor auth.SessionPrincipal, slug string, groupID uuid.UUID) (SessionDetail, error) {
	var sessionID uuid.UUID
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)
		locked, err := s.lockMutableParticipantsSessionTx(ctx, qtx, actor, slug)
		if err != nil {
			return err
		}

		existingRows, err := qtx.ListSessionGroupIDs(ctx, locked.ID)
		if err != nil {
			return fmt.Errorf("list session groups: %w", err)
		}
		if !sessionGroupsContain(existingRows, groupID) {
			return notFoundError("Group is not participating in this session")
		}
		if len(existingRows) <= 1 {
			return badRequestError(ErrCodeCannotRemoveLastGroup, "Cannot remove the last participating group from a teaching session")
		}

		if locked.GroupType == GroupTypeAcademic {
			if _, err := qtx.DeleteSessionAcademicGroup(ctx, db.DeleteSessionAcademicGroupParams{
				SessionID:       locked.ID,
				AcademicGroupID: pgutil.UUID(groupID),
			}); err != nil {
				return fmt.Errorf("remove session academic group: %w", err)
			}
		} else {
			if _, err := qtx.DeleteSessionSpecialGroup(ctx, db.DeleteSessionSpecialGroupParams{
				SessionID:      locked.ID,
				SpecialGroupID: pgutil.UUID(groupID),
			}); err != nil {
				return fmt.Errorf("remove session special group: %w", err)
			}
		}

		sessionID, err = pgutil.UUIDFromPG(locked.ID)
		return err
	})
	if err != nil {
		return SessionDetail{}, err
	}
	return s.GetSessionByID(ctx, actor, sessionID)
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

func validateAcademicSessionGroupsTx(
	ctx context.Context,
	qtx *db.Queries,
	actor auth.SessionPrincipal,
	groupIDs []uuid.UUID,
	pgIDs []pgtype.UUID,
	subjectID *uuid.UUID,
	subBatchID *uuid.UUID,
	excludeSession *db.GetTeachingSessionForUpdateRow,
	institutionTZ string,
) error {
	lockedGroups, err := qtx.LockAcademicGroupsByIDs(ctx, db.LockAcademicGroupsByIDsParams{
		InstitutionTz: institutionTZ,
		Ids:           pgIDs,
	})
	if err != nil {
		return fmt.Errorf("lock academic groups: %w", err)
	}
	if len(lockedGroups) != len(groupIDs) {
		return notFoundError("One or more academic groups not found")
	}
	for _, g := range lockedGroups {
		if g.LifecycleState != academic.LifecycleOpen {
			return badRequestError(ErrCodeGroupNotOpen, "All participating academic groups must be OPEN")
		}
	}

	if subjectID == nil || *subjectID == uuid.Nil {
		return badRequestError(ErrCodeSubjectRequired, "subject_id is required for ACADEMIC sessions")
	}
	if _, err := qtx.GetSubjectByID(ctx, pgutil.UUID(*subjectID)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return notFoundError("Subject not found")
		}
		return fmt.Errorf("load subject: %w", err)
	}
	mappedCount, err := qtx.CountSubjectMappingsForAcademicGroups(ctx, db.CountSubjectMappingsForAcademicGroupsParams{
		SubjectID:        pgutil.UUID(*subjectID),
		AcademicGroupIds: pgIDs,
	})
	if err != nil {
		return fmt.Errorf("check subject group mappings: %w", err)
	}
	if mappedCount != int64(len(groupIDs)) {
		return badRequestError(ErrCodeSubjectNotMapped, "Subject must be mapped to every participating academic group")
	}

	subBatchPG, err := validateSessionSubBatchTx(ctx, qtx, groupIDs, subBatchID)
	if err != nil {
		return err
	}

	if excludeSession == nil || !excludeSession.EndedAt.Valid {
		if err := ensureNoLiveAcademicSessionConflictTx(ctx, qtx, pgIDs, subBatchPG, excludeSession); err != nil {
			return err
		}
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

func validateSpecialSessionGroupsTx(
	ctx context.Context,
	qtx *db.Queries,
	actor auth.SessionPrincipal,
	groupIDs []uuid.UUID,
	pgIDs []pgtype.UUID,
	subjectID *uuid.UUID,
	excludeSession *db.GetTeachingSessionForUpdateRow,
	institutionTZ string,
) error {
	lockedGroups, err := qtx.LockSpecialGroupsByIDs(ctx, db.LockSpecialGroupsByIDsParams{
		InstitutionTz: institutionTZ,
		Ids:           pgIDs,
	})
	if err != nil {
		return fmt.Errorf("lock special groups: %w", err)
	}
	if len(lockedGroups) != len(groupIDs) {
		return notFoundError("One or more special groups not found")
	}
	for _, g := range lockedGroups {
		if g.LifecycleState != academic.LifecycleOpen {
			return badRequestError(ErrCodeGroupNotOpen, "All participating special groups must be OPEN")
		}
	}

	if subjectID != nil && *subjectID != uuid.Nil {
		if _, err := qtx.GetSubjectByID(ctx, pgutil.UUID(*subjectID)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return notFoundError("Subject not found")
			}
			return fmt.Errorf("load optional subject: %w", err)
		}
	}

	checkLive := excludeSession == nil || !excludeSession.EndedAt.Valid
	if checkLive {
		var excludePG pgtype.UUID
		if excludeSession != nil {
			excludePG = excludeSession.ID
		}
		liveCount, err := qtx.CountLiveSessionsForSpecialGroups(ctx, db.CountLiveSessionsForSpecialGroupsParams{
			SpecialGroupIds:  pgIDs,
			ExcludeSessionID: excludePG,
		})
		if err != nil {
			return fmt.Errorf("check live special sessions: %w", err)
		}
		if liveCount > 0 {
			return conflictError(ErrCodeGroupAlreadyLive, "One or more participating special groups already have a LIVE session")
		}
	}

	switch actor.ActiveRole {
	case auth.RoleAdmin, auth.RoleManagement:
		return nil
	case auth.RoleFaculty, auth.RoleGuestInstructor:
		allocCount, err := qtx.CountActiveSpecialInstructorAllocationsForGroups(ctx, db.CountActiveSpecialInstructorAllocationsForGroupsParams{
			InstructorID:    pgutil.UUID(actor.PersonID),
			SpecialGroupIds: pgIDs,
		})
		if err != nil {
			return fmt.Errorf("check special group instructor allocations: %w", err)
		}
		if allocCount != int64(len(groupIDs)) {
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

func (s *Service) loadGroupsBySessionIDs(ctx context.Context, q *db.Queries, sessionPGIDs []pgtype.UUID) (map[uuid.UUID][]GroupSummary, error) {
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

		out[sid] = append(out[sid], GroupSummary{
			ID:        gid,
			AnchorID:  gr.AnchorID,
			Slug:      slug,
			Name:      name,
			GroupType: gr.GroupType,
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
	pgSubBatchID pgtype.UUID,
	subBatchName *string,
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
	var subBatch *SubBatchRef
	if pgSubBatchID.Valid && subBatchName != nil {
		sbID, sbErr := pgutil.UUIDFromPG(pgSubBatchID)
		if sbErr != nil {
			return SessionSummary{}, fmt.Errorf("decode sub_batch id: %w", sbErr)
		}
		subBatch = &SubBatchRef{
			ID:   sbID,
			Name: *subBatchName,
		}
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
		SubBatch:       subBatch,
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
	title     string
	groupType string
	targetIDs []uuid.UUID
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

	academicIDs := dedupeAndSortUUIDs(input.AcademicGroupIDs)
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
	if input.SubBatchID != nil {
		if *input.SubBatchID == uuid.Nil {
			return normalizedCreateSession{}, badRequestError(ErrCodeBadRequest, "sub_batch_id must be a valid UUID")
		}
		if groupType != GroupTypeAcademic {
			return normalizedCreateSession{}, badRequestError(ErrCodeBadRequest, "sub_batch_id is only allowed on ACADEMIC sessions")
		}
		if len(academicIDs) != 1 {
			return normalizedCreateSession{}, badRequestError(ErrCodeBadRequest, "sub_batch_id requires exactly one participating academic group")
		}
	}

	return normalizedCreateSession{
		title:     title,
		groupType: groupType,
		targetIDs: targetIDs,
	}, nil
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

func validateSessionGroupsForTypeTx(
	ctx context.Context,
	qtx *db.Queries,
	actor auth.SessionPrincipal,
	groupType string,
	groupIDs []uuid.UUID,
	pgIDs []pgtype.UUID,
	subjectID *uuid.UUID,
	subBatchID *uuid.UUID,
	excludeSession *db.GetTeachingSessionForUpdateRow,
	institutionTZ string,
) error {
	if groupType == GroupTypeAcademic {
		return validateAcademicSessionGroupsTx(ctx, qtx, actor, groupIDs, pgIDs, subjectID, subBatchID, excludeSession, institutionTZ)
	}
	return validateSpecialSessionGroupsTx(ctx, qtx, actor, groupIDs, pgIDs, subjectID, excludeSession, institutionTZ)
}

func insertTeachingSessionWithGroupsTx(
	ctx context.Context,
	qtx *db.Queries,
	instructorID uuid.UUID,
	norm normalizedCreateSession,
	subjectID, subBatchID *uuid.UUID,
	pgIDs []pgtype.UUID,
) (uuid.UUID, error) {
	var subjectPG pgtype.UUID
	if subjectID != nil && *subjectID != uuid.Nil {
		subjectPG = pgutil.UUID(*subjectID)
	}
	var subBatchPG pgtype.UUID
	if subBatchID != nil && *subBatchID != uuid.Nil {
		subBatchPG = pgutil.UUID(*subBatchID)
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
			SubBatchID:   subBatchPG,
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
		if err := insertSessionGroupsBatchTx(ctx, qtx, row.ID, norm.groupType, pgIDs); err != nil {
			return uuid.Nil, err
		}
		return sessionID, nil
	}
	return uuid.Nil, errors.New("failed to generate unique teaching session anchor_id")
}

func insertSessionGroupsBatchTx(ctx context.Context, qtx *db.Queries, sessionID pgtype.UUID, groupType string, pgIDs []pgtype.UUID) error {
	if groupType == GroupTypeAcademic {
		if err := qtx.InsertSessionAcademicGroupsBatch(ctx, db.InsertSessionAcademicGroupsBatchParams{
			SessionID:        sessionID,
			AcademicGroupIds: pgIDs,
		}); err != nil {
			return fmt.Errorf("insert session academic groups: %w", err)
		}
		return nil
	}
	if err := qtx.InsertSessionSpecialGroupsBatch(ctx, db.InsertSessionSpecialGroupsBatchParams{
		SessionID:       sessionID,
		SpecialGroupIds: pgIDs,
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

func (s *Service) lockMutableParticipantsSessionTx(
	ctx context.Context,
	qtx *db.Queries,
	actor auth.SessionPrincipal,
	slug string,
) (db.GetTeachingSessionForUpdateRow, error) {
	locked, err := s.lockSessionBySlug(ctx, qtx, slug)
	if err != nil {
		return db.GetTeachingSessionForUpdateRow{}, err
	}
	if err := ensureParticipantsAccess(ctx, qtx, locked, actor); err != nil {
		return db.GetTeachingSessionForUpdateRow{}, err
	}
	if locked.LifecycleState == LifecycleLocked {
		return db.GetTeachingSessionForUpdateRow{}, forbiddenError(ErrCodeSessionLocked, "Teaching session is locked 24 hours after ending")
	}
	if locked.SubBatchID.Valid {
		return db.GetTeachingSessionForUpdateRow{}, badRequestError(ErrCodeBadRequest, "Participants cannot be modified on a sub-batch session")
	}
	return locked, nil
}

func validateAddedParticipantsTx(
	ctx context.Context,
	qtx *db.Queries,
	actor auth.SessionPrincipal,
	locked db.GetTeachingSessionForUpdateRow,
	existingRows []db.ListSessionGroupIDsRow,
	targetIDs []uuid.UUID,
	institutionTZ string,
) error {
	existingSet := make(map[uuid.UUID]struct{}, len(existingRows))
	for _, er := range existingRows {
		if er.AcademicGroupID.Valid {
			if id, uErr := pgutil.UUIDFromPG(er.AcademicGroupID); uErr == nil {
				existingSet[id] = struct{}{}
			}
		}
		if er.SpecialGroupID.Valid {
			if id, uErr := pgutil.UUIDFromPG(er.SpecialGroupID); uErr == nil {
				existingSet[id] = struct{}{}
			}
		}
	}

	addedIDs := make([]uuid.UUID, 0)
	for _, id := range targetIDs {
		if _, ok := existingSet[id]; !ok {
			addedIDs = append(addedIDs, id)
		}
	}
	if len(addedIDs) == 0 {
		return nil
	}

	var subjectPtr *uuid.UUID
	if locked.SubjectID.Valid {
		sid, sErr := pgutil.UUIDFromPG(locked.SubjectID)
		if sErr != nil {
			return fmt.Errorf("decode session subject_id: %w", sErr)
		}
		subjectPtr = &sid
	}
	return validateSessionGroupsForTypeTx(ctx, qtx, actor, locked.GroupType, addedIDs, pgutil.UUIDSlice(addedIDs), subjectPtr, nil, &locked, institutionTZ)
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

func validateSessionSubBatchTx(ctx context.Context, qtx *db.Queries, groupIDs []uuid.UUID, subBatchID *uuid.UUID) (pgtype.UUID, error) {
	if subBatchID == nil || *subBatchID == uuid.Nil {
		return pgtype.UUID{}, nil
	}
	if len(groupIDs) != 1 {
		return pgtype.UUID{}, badRequestError(ErrCodeBadRequest, "sub_batch_id requires exactly one participating academic group")
	}
	sb, sbErr := qtx.GetAcademicSubBatchByID(ctx, pgutil.UUID(*subBatchID))
	if sbErr != nil {
		if errors.Is(sbErr, pgx.ErrNoRows) {
			return pgtype.UUID{}, notFoundError("Sub-batch not found")
		}
		return pgtype.UUID{}, fmt.Errorf("load academic sub-batch: %w", sbErr)
	}
	sbGroupID, gErr := pgutil.UUIDFromPG(sb.AcademicGroupID)
	if gErr != nil {
		return pgtype.UUID{}, fmt.Errorf("decode sub-batch academic_group_id: %w", gErr)
	}
	if sbGroupID != groupIDs[0] {
		return pgtype.UUID{}, badRequestError(ErrCodeBadRequest, "Sub-batch does not belong to the participating academic group")
	}
	return pgutil.UUID(*subBatchID), nil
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
	pgIDs []pgtype.UUID,
	subBatchPG pgtype.UUID,
	excludeSession *db.GetTeachingSessionForUpdateRow,
) error {
	var excludePG pgtype.UUID
	if excludeSession != nil {
		excludePG = excludeSession.ID
	}
	liveCount, err := qtx.CountLiveSessionsForAcademicGroups(ctx, db.CountLiveSessionsForAcademicGroupsParams{
		AcademicGroupIds: pgIDs,
		ExcludeSessionID: excludePG,
		SubBatchID:       subBatchPG,
	})
	if err != nil {
		return fmt.Errorf("check live academic sessions: %w", err)
	}
	if liveCount > 0 {
		return conflictError(ErrCodeGroupAlreadyLive, "One or more participating academic groups already have a LIVE session")
	}
	return nil
}
