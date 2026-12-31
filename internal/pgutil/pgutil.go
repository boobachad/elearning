package pgutil

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// UUID converts a uuid.UUID into a valid pgtype.UUID.
func UUID(id uuid.UUID) pgtype.UUID {
	return pgtype.UUID{Bytes: id, Valid: true}
}

// UUIDSlice converts a slice of uuid.UUID values into valid pgtype.UUID values.
func UUIDSlice(ids []uuid.UUID) []pgtype.UUID {
	out := make([]pgtype.UUID, 0, len(ids))
	for _, id := range ids {
		out = append(out, UUID(id))
	}
	return out
}

// FromPG extracts a uuid.UUID from a pgtype.UUID, returning false if invalid/null.
func FromPG(id pgtype.UUID) (uuid.UUID, bool) {
	if !id.Valid {
		return uuid.Nil, false
	}
	return uuid.UUID(id.Bytes), true
}

// UUIDFromPG extracts a uuid.UUID from a pgtype.UUID, returning an error if invalid/null.
func UUIDFromPG(id pgtype.UUID) (uuid.UUID, error) {
	parsed, ok := FromPG(id)
	if !ok {
		return uuid.Nil, errors.New("null uuid from postgres")
	}
	return parsed, nil
}

// Timestamptz converts t to a valid UTC pgtype.Timestamptz.
func Timestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
}

// Date truncates t to midnight UTC and returns a valid pgtype.Date.
func Date(t time.Time) pgtype.Date {
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return pgtype.Date{Time: d, Valid: true}
}

// EscapeLike escapes PostgreSQL LIKE/ILIKE metacharacters (\, %, _).
func EscapeLike(s string) string {
	return likeEscaper.Replace(s)
}

// PostgreSQL SQLSTATE error codes used across domain services.
const (
	ErrCodeUniqueViolation     = "23505"
	ErrCodeExclusionViolation  = "23P01"
	ErrCodeCheckViolation      = "23514"
	ErrCodeForeignKeyViolation = "23503"
	ErrCodeDeadlockDetected    = "40P01"
)

// IsUniqueViolation reports whether err is a PostgreSQL unique_violation (23505).
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == ErrCodeUniqueViolation
}

// IsUniqueConstraint reports whether err is a PostgreSQL unique_violation (23505)
// matching constraintName (or any unique constraint when constraintName is empty).
func IsUniqueConstraint(err error, constraintName string) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == ErrCodeUniqueViolation {
		return constraintName == "" || pgErr.ConstraintName == constraintName
	}
	return false
}
