package academic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/pgutil"
	"github.com/boobachad/elearning/internal/slugutil"
)

var tierKeyRegex = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Service manages configurable academic hierarchy, academic groups, student placements,
// special groups, subjects, and instructor allocations.
type Service struct {
	pool    *pgxpool.Pool
	queries *db.Queries
	loc     *time.Location
}

// NewService constructs a concrete academic Service backed by PostgreSQL and an explicit institution location.
func NewService(pool *pgxpool.Pool, loc *time.Location) *Service {
	if loc == nil {
		panic("academic.NewService: institution location is required")
	}
	return &Service{
		pool:    pool,
		queries: db.New(pool),
		loc:     loc,
	}
}

func (s *Service) businessToday() time.Time {
	return NormalizeDate(time.Now().In(s.loc))
}

func (s *Service) institutionTZ() string {
	return s.loc.String()
}

// FormatGroupLabel builds the canonical display label for an AcademicGroup from ordered hierarchy levels and tiers JSON.
func FormatGroupLabel(levels []HierarchyLevel, tiers map[string]*string) string {
	parts := make([]string, 0, len(levels))
	for _, lvl := range levels {
		val := tiers[lvl.Key]
		if val != nil && strings.TrimSpace(*val) != "" {
			parts = append(parts, strings.TrimSpace(*val))
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, " / ")
	}
	return ""
}

// FormatGroupSlug builds the deterministic canonical URL slug for an AcademicGroup.
func FormatGroupSlug(levels []HierarchyLevel, tiers map[string]*string, anchorID string) string {
	parts := make([]string, 0, len(levels)+1)
	for _, lvl := range levels {
		val := tiers[lvl.Key]
		if val == nil {
			continue
		}
		seg := slugutil.Segment(*val)
		if seg != "" {
			parts = append(parts, seg)
		}
	}
	parts = append(parts, anchorID)
	return strings.Join(parts, "-")
}

// FormatSpecialGroupSlug builds the deterministic canonical URL slug for a SpecialGroup.
func FormatSpecialGroupSlug(name, anchorID string) string {
	seg := slugutil.Segment(name)
	if seg == "" {
		return anchorID
	}
	return seg + "-" + anchorID
}

// NormalizeDate truncates t to midnight UTC.
func NormalizeDate(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func pgOptionalDate(t *time.Time) pgtype.Date {
	if t == nil {
		return pgtype.Date{Valid: false}
	}
	return pgutil.Date(*t)
}

func dateFromPG(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	t := NormalizeDate(d.Time)
	return &t
}

func optionalTimestamptzFromPG(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	u := t.Time.UTC()
	return &u
}

func escapeLikePattern(s string) string {
	return "%" + pgutil.EscapeLike(s) + "%"
}

func trimOptionalString(v *string) *string {
	if v == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*v)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func deduplicateUUIDs(ids []uuid.UUID) []uuid.UUID {
	seen := make(map[uuid.UUID]struct{}, len(ids))
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if id == uuid.Nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func decodeTiersJSON(raw []byte) (map[string]*string, error) {
	if len(raw) == 0 {
		return map[string]*string{}, nil
	}
	var out map[string]*string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode tiers json: %w", err)
	}
	if out == nil {
		return map[string]*string{}, nil
	}
	return out, nil
}

func encodeCanonicalSegment(key, lowerVal string) string {
	return key + "=" + url.QueryEscape(lowerVal)
}

func isUniqueViolation(err error, constraintName string) bool {
	return pgutil.IsUniqueConstraint(err, constraintName)
}

func isExclusionViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgutil.ErrCodeExclusionViolation
}

func isCheckViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgutil.ErrCodeCheckViolation
}

func validatePersonHasActiveRole(ctx context.Context, q *db.Queries, personID uuid.UUID, allowedRoles ...auth.Role) error {
	if err := validateActivePerson(ctx, q, personID); err != nil {
		return err
	}

	rawRoles, err := q.ListPersonRoles(ctx, pgutil.UUID(personID))
	if err != nil {
		return fmt.Errorf("list person roles: %w", err)
	}
	allowed := make(map[auth.Role]struct{}, len(allowedRoles))
	for _, r := range allowedRoles {
		allowed[r] = struct{}{}
	}
	for _, r := range rawRoles {
		if _, ok := allowed[auth.Role(r)]; ok {
			return nil
		}
	}
	return badRequestError(ErrCodeInvalidRole, "Person does not hold a required role for this operation")
}

func validatePersonsHaveActiveRole(ctx context.Context, q *db.Queries, personIDs []uuid.UUID, allowedRoles ...auth.Role) error {
	uniqueIDs := deduplicateUUIDs(personIDs)
	if len(uniqueIDs) == 0 {
		return nil
	}
	rows, err := q.ListPersonsWithRolesByIDs(ctx, pgutil.UUIDSlice(uniqueIDs))
	if err != nil {
		return fmt.Errorf("list persons with roles: %w", err)
	}
	if len(rows) != len(uniqueIDs) {
		return notFoundError("Person not found")
	}
	allowed := make(map[auth.Role]struct{}, len(allowedRoles))
	for _, r := range allowedRoles {
		allowed[r] = struct{}{}
	}
	for _, row := range rows {
		if row.AccountStatus != "ACTIVE" {
			return badRequestError(ErrCodePersonDeactivated, "Person account is deactivated")
		}
		hasRole := false
		for _, r := range row.Roles {
			if _, ok := allowed[auth.Role(r)]; ok {
				hasRole = true
				break
			}
		}
		if !hasRole {
			return badRequestError(ErrCodeInvalidRole, "Person does not hold a required role for this operation")
		}
	}
	return nil
}

func validateActivePerson(ctx context.Context, q *db.Queries, personID uuid.UUID) error {
	details, err := q.GetPersonDetailsByID(ctx, pgutil.UUID(personID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return notFoundError("Person not found")
		}
		return fmt.Errorf("get person details: %w", err)
	}
	if details.AccountStatus != "ACTIVE" {
		return badRequestError(ErrCodePersonDeactivated, "Person account is deactivated")
	}
	return nil
}

func isValidLifecycleFilter(lifecycle string) bool {
	switch lifecycle {
	case "", LifecycleAll, LifecycleNotStarted, LifecycleOpen, LifecycleClosed:
		return true
	default:
		return false
	}
}
