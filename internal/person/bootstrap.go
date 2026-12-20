package person

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/pgutil"
)

// BootstrapAdmin idempotently upserts an ACTIVE Person by lower(email) and ensures the ADMIN role exists.
func BootstrapAdmin(ctx context.Context, pool *pgxpool.Pool, name, email string) (PersonSummary, error) {
	return BootstrapAdminWithPassword(ctx, pool, name, email, "")
}

// BootstrapAdminWithPassword idempotently upserts an ACTIVE ADMIN Person and optionally sets an Argon2id password.
func BootstrapAdminWithPassword(ctx context.Context, pool *pgxpool.Pool, name, email, password string) (PersonSummary, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		return PersonSummary{}, badRequestError(ErrCodeInvalidInput, "Admin name is required")
	}
	normalizedEmail, err := normalizeEmail(email)
	if err != nil {
		return PersonSummary{}, err
	}

	var passwordHash *string
	if password != "" {
		hashed, hashErr := auth.HashPassword(password)
		if hashErr != nil {
			return PersonSummary{}, hashErr
		}
		passwordHash = &hashed
	}

	svc, err := NewService(pool, time.UTC)
	if err != nil {
		return PersonSummary{}, err
	}
	var summary PersonSummary
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		qtx := svc.queries.WithTx(tx)

		personPGID, err := qtx.UpsertBootstrapAdminPerson(ctx, db.UpsertBootstrapAdminPersonParams{
			Name:  trimmedName,
			Email: normalizedEmail,
		})
		if err != nil {
			return fmt.Errorf("upsert bootstrap admin: %w", err)
		}

		if err := qtx.GrantPersonRole(ctx, db.GrantPersonRoleParams{
			PersonID: personPGID,
			Role:     string(auth.RoleAdmin),
		}); err != nil {
			return fmt.Errorf("grant ADMIN role: %w", err)
		}

		if passwordHash != nil {
			if err := qtx.UpdatePersonPasswordHash(ctx, db.UpdatePersonPasswordHashParams{
				ID:           personPGID,
				PasswordHash: passwordHash,
			}); err != nil {
				return fmt.Errorf("set bootstrap admin password: %w", err)
			}
		}

		personID, err := pgutil.UUIDFromPG(personPGID)
		if err != nil {
			return fmt.Errorf("decode admin id: %w", err)
		}

		loaded, err := svc.loadPersonSummary(ctx, qtx, personID)
		if err != nil {
			return err
		}
		summary = loaded
		return nil
	})
	if err != nil {
		return PersonSummary{}, err
	}
	return summary, nil
}

func nullableUTC(ts pgtype.Timestamptz) *time.Time {
	if !ts.Valid {
		return nil
	}
	t := ts.Time.UTC()
	return &t
}
