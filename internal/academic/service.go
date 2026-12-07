package academic

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const anchorAlphabet = "0123456789abcdefghijklmnopqrstuvwxyz"

var (
	tierKeyRegex  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	nonSlugRe     = regexp.MustCompile(`[^a-z0-9]+`)
	anchorMaxRand = big.NewInt(int64(len(anchorAlphabet)))
)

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
		seg := slugifySegment(*val)
		if seg != "" {
			parts = append(parts, seg)
		}
	}
	parts = append(parts, anchorID)
	return strings.Join(parts, "-")
}

// FormatSpecialGroupSlug builds the deterministic canonical URL slug for a SpecialGroup.
func FormatSpecialGroupSlug(name, anchorID string) string {
	seg := slugifySegment(name)
	if seg == "" {
		return anchorID
	}
	return seg + "-" + anchorID
}

func slugifySegment(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonSlugRe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// GenerateAnchorID returns a cryptographically random 8-char alphanumeric anchor_id.
func GenerateAnchorID() (string, error) {
	buf := make([]byte, 8)
	for i := range buf {
		n, err := rand.Int(rand.Reader, anchorMaxRand)
		if err != nil {
			return "", fmt.Errorf("generate random anchor_id: %w", err)
		}
		buf[i] = anchorAlphabet[n.Int64()]
	}
	return string(buf), nil
}

// ExtractTrailingAnchorID extracts the trailing 8-char anchor_id from a canonical slug or raw anchor_id.
func ExtractTrailingAnchorID(slug string) (string, bool) {
	trimmed := strings.TrimSpace(slug)
	if isAnchorCandidate(trimmed) {
		return strings.ToLower(trimmed), true
	}
	if idx := strings.LastIndex(trimmed, "-"); idx >= 0 {
		candidate := trimmed[idx+1:]
		if isAnchorCandidate(candidate) {
			return strings.ToLower(candidate), true
		}
	}
	return "", false
}

func isAnchorCandidate(s string) bool {
	if len(s) != 8 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		isLower := c >= 'a' && c <= 'z'
		isUpper := c >= 'A' && c <= 'Z'
		if !isDigit && !isLower && !isUpper {
			return false
		}
	}
	return true
}

// NormalizeDate truncates t to midnight UTC.
func NormalizeDate(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func pgDate(t time.Time) pgtype.Date {
	d := NormalizeDate(t)
	return pgtype.Date{Time: d, Valid: true}
}

func pgOptionalDate(t *time.Time) pgtype.Date {
	if t == nil {
		return pgtype.Date{Valid: false}
	}
	return pgDate(*t)
}

func dateFromPG(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	t := NormalizeDate(d.Time)
	return &t
}

func pgUUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

func pgUUIDSlice(ids []uuid.UUID) []pgtype.UUID {
	out := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, pgUUID(id))
	}
	return out
}

func uuidFromPG(id pgtype.UUID) (uuid.UUID, error) {
	if !id.Valid {
		return uuid.Nil, errors.New("null uuid")
	}
	return uuid.UUID(id.Bytes), nil
}

func pgTimestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
}

func optionalTimestamptzFromPG(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	u := t.Time.UTC()
	return &u
}

func escapeLikePattern(s string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + replacer.Replace(s) + "%"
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
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return false
	}
	return constraintName == "" || pgErr.ConstraintName == constraintName
}

func isExclusionViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23P01"
}

func isCheckViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23514"
}

func validatePersonHasActiveRole(ctx context.Context, q *db.Queries, personID uuid.UUID, allowedRoles ...auth.Role) error {
	details, err := q.GetPersonDetailsByID(ctx, pgUUID(personID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return notFoundError("Person not found")
		}
		return fmt.Errorf("get person details: %w", err)
	}
	if details.AccountStatus != "ACTIVE" {
		return badRequestError(ErrCodePersonDeactivated, "Person account is deactivated")
	}

	rawRoles, err := q.ListPersonRoles(ctx, pgUUID(personID))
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

func validateActivePerson(ctx context.Context, q *db.Queries, personID uuid.UUID) error {
	details, err := q.GetPersonDetailsByID(ctx, pgUUID(personID))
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
