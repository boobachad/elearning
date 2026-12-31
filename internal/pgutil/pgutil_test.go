package pgutil_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/boobachad/elearning/internal/pgutil"
)

func TestUUIDRoundTripAndNull(t *testing.T) {
	t.Parallel()

	orig := uuid.New()
	pg := pgutil.UUID(orig)
	if !pg.Valid {
		t.Fatalf("expected pgtype.UUID to be valid")
	}

	got, ok := pgutil.FromPG(pg)
	if !ok {
		t.Fatalf("expected FromPG to succeed")
	}
	if got != orig {
		t.Fatalf("FromPG(UUID(%s)) = %s", orig, got)
	}

	nullID, ok := pgutil.FromPG(pgtype.UUID{Valid: false})
	if ok || nullID != uuid.Nil {
		t.Fatalf("FromPG(invalid) = (%s, %v), want (Nil, false)", nullID, ok)
	}
}

func TestDateNormalization(t *testing.T) {
	t.Parallel()

	loc := time.FixedZone("IST", 5*3600+30*60)
	in := time.Date(2026, time.December, 19, 18, 45, 30, 123, loc)
	got := pgutil.Date(in)

	if !got.Valid {
		t.Fatalf("expected pgtype.Date to be valid")
	}
	want := time.Date(2026, time.December, 19, 0, 0, 0, 0, time.UTC)
	if !got.Time.Equal(want) || got.Time.Location() != time.UTC {
		t.Fatalf("Date(%v) = %v, want %v", in, got.Time, want)
	}
}

func TestEscapeLike(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"plain text", "plain text"},
		{"100%", `100\%`},
		{"foo_bar", `foo\_bar`},
		{`a\b`, `a\\b`},
		{`\%_`, `\\\%\_`},
		{`CS-101_50%\lab`, `CS-101\_50\%\\lab`},
	}

	for _, tc := range cases {
		if got := pgutil.EscapeLike(tc.in); got != tc.want {
			t.Fatalf("EscapeLike(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestIsUniqueViolation(t *testing.T) {
	t.Parallel()

	uniqueErr := &pgconn.PgError{Code: pgutil.ErrCodeUniqueViolation, ConstraintName: "persons_email_key"}
	fkErr := &pgconn.PgError{Code: pgutil.ErrCodeForeignKeyViolation, ConstraintName: "fk_person"}
	wrappedUnique := fmt.Errorf("insert person: %w", uniqueErr)

	if !pgutil.IsUniqueViolation(uniqueErr) {
		t.Fatalf("expected 23505 PgError to match")
	}
	if !pgutil.IsUniqueViolation(wrappedUnique) {
		t.Fatalf("expected wrapped 23505 PgError to match")
	}
	if pgutil.IsUniqueViolation(fkErr) {
		t.Fatalf("expected 23503 PgError not to match")
	}
	if pgutil.IsUniqueViolation(errors.New("other error")) {
		t.Fatalf("expected plain error not to match")
	}
	if pgutil.IsUniqueViolation(nil) {
		t.Fatalf("expected nil error not to match")
	}
}
