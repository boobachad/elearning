package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/api/idtoken"

	"github.com/boobachad/elearning/internal/db"
	"github.com/boobachad/elearning/internal/pgutil"
)

const tokenByteLength = 32

// Service manages authentication, opaque sessions, Google SSO binding, role switching, and passwords.
type Service struct {
	pool            *pgxpool.Pool
	queries         *db.Queries
	cfg             Config
	ValidateIDToken func(ctx context.Context, token, audience string) (*idtoken.Payload, error)
}

// NewService constructs a concrete auth Service backed by PostgreSQL.
func NewService(pool *pgxpool.Pool, cfg Config) *Service {
	return &Service{
		pool:            pool,
		queries:         db.New(pool),
		cfg:             cfg.withDefaults(),
		ValidateIDToken: idtoken.Validate,
	}
}

// GoogleClientID returns the configured Google Identity Services OAuth client ID.
func (s *Service) GoogleClientID() string {
	return strings.TrimSpace(s.cfg.GoogleClientID)
}

// EnsureGoogleCSRFCookie sets a non-empty g_csrf_token cookie when Google SSO is configured
// and the cookie is absent so GIS callback requests carry a verifiable double-submit token.
func (s *Service) EnsureGoogleCSRFCookie(w http.ResponseWriter, r *http.Request) error {
	if s.GoogleClientID() == "" {
		return nil
	}
	if existing, err := r.Cookie(GoogleCSRFCookieName); err == nil && existing.Value != "" {
		return nil
	}
	token, err := generateOpaqueToken()
	if err != nil {
		return fmt.Errorf("generate google csrf token: %w", err)
	}
	s.writeCookie(w, GoogleCSRFCookieName, token, int((15 * time.Minute).Seconds()), false)
	return nil
}

// AuthenticateGoogle verifies g_csrf_token and the Google ID token, binds google_sub on first login,
// enforces single-active-session semantics, and issues a new opaque session.
func (s *Service) validateGoogleToken(ctx context.Context, credential, cookieCSRF, bodyCSRF string) (string, string, error) {
	if cookieCSRF == "" || bodyCSRF == "" || len(cookieCSRF) != len(bodyCSRF) ||
		subtle.ConstantTimeCompare([]byte(cookieCSRF), []byte(bodyCSRF)) != 1 {
		return "", "", forbiddenError(ErrCodeCSRFMismatch, "Google CSRF token mismatch")
	}
	if strings.TrimSpace(credential) == "" || strings.TrimSpace(s.cfg.GoogleClientID) == "" {
		return "", "", unauthorizedError(ErrCodeInvalidIDToken, "Invalid Google ID token", nil)
	}

	validator := s.ValidateIDToken
	if validator == nil {
		validator = idtoken.Validate
	}

	payload, err := validator(ctx, credential, s.cfg.GoogleClientID)
	if err != nil || payload == nil {
		return "", "", unauthorizedError(ErrCodeInvalidIDToken, "Invalid Google ID token", err)
	}

	sub := strings.TrimSpace(payload.Subject)
	rawEmail, emailOK := payload.Claims["email"].(string)
	email := strings.TrimSpace(rawEmail)
	verified, verifiedOK := payload.Claims["email_verified"].(bool)
	if sub == "" || !emailOK || email == "" || !verifiedOK || !verified {
		return "", "", unauthorizedError(ErrCodeInvalidIDToken, "Google token missing verified email", nil)
	}
	return sub, email, nil
}

func (s *Service) AuthenticateGoogle(ctx context.Context, credential, cookieCSRF, bodyCSRF string, force bool) (IssuedSession, error) {
	sub, email, err := s.validateGoogleToken(ctx, credential, cookieCSRF, bodyCSRF)
	if err != nil {
		return IssuedSession{}, err
	}

	var issued IssuedSession
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		person, err := qtx.GetPersonByEmailForUpdate(ctx, email)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return unauthorizedError(ErrCodeAccountNotRegistered, "Account is not registered", nil)
			}
			return fmt.Errorf("lookup person by email: %w", err)
		}

		if person.AccountStatus != "ACTIVE" {
			return unauthorizedError(ErrCodeAccountDeactivated, "Account is deactivated", nil)
		}

		if person.GoogleSub == nil {
			if err := qtx.BindPersonGoogleSub(ctx, db.BindPersonGoogleSubParams{
				ID:        person.ID,
				GoogleSub: &sub,
			}); err != nil {
				return fmt.Errorf("bind google_sub: %w", err)
			}
		} else if *person.GoogleSub != sub {
			return unauthorizedError(ErrCodeGoogleSubMismatch, "Google account does not match registered identity", nil)
		}

		var issueErr error
		issued, issueErr = s.issueSessionInTx(ctx, qtx, person.ID, person.Name, person.Email, force)
		return issueErr
	})
	if err != nil {
		return IssuedSession{}, err
	}
	return issued, nil
}

// AuthenticatePassword verifies email and Argon2id password, checks account status,
// enforces single-active-session semantics, and issues a new opaque session.
func (s *Service) AuthenticatePassword(ctx context.Context, email, password string, force bool) (IssuedSession, error) {
	trimmedEmail := strings.TrimSpace(email)
	if trimmedEmail == "" || password == "" {
		return IssuedSession{}, unauthorizedError(ErrCodeInvalidLogin, "Invalid email or password", nil)
	}

	var issued IssuedSession
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		person, err := qtx.GetPersonByEmailForUpdate(ctx, trimmedEmail)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				if _, verifyErr := VerifyPassword(password, dummyArgon2Hash); verifyErr != nil {
					return unauthorizedError(ErrCodeInvalidLogin, "Invalid email or password", nil)
				}
				return unauthorizedError(ErrCodeInvalidLogin, "Invalid email or password", nil)
			}
			return fmt.Errorf("lookup person by email: %w", err)
		}

		if person.PasswordHash == nil {
			if _, verifyErr := VerifyPassword(password, dummyArgon2Hash); verifyErr != nil {
				return unauthorizedError(ErrCodeInvalidLogin, "Invalid email or password", nil)
			}
			return unauthorizedError(ErrCodeInvalidLogin, "Invalid email or password", nil)
		}

		matched, verifyErr := VerifyPassword(password, *person.PasswordHash)
		if verifyErr != nil || !matched {
			return unauthorizedError(ErrCodeInvalidLogin, "Invalid email or password", nil)
		}

		if person.AccountStatus != "ACTIVE" {
			return unauthorizedError(ErrCodeAccountDeactivated, "Account is deactivated", nil)
		}

		var issueErr error
		issued, issueErr = s.issueSessionInTx(ctx, qtx, person.ID, person.Name, person.Email, force)
		return issueErr
	})
	if err != nil {
		return IssuedSession{}, err
	}
	return issued, nil
}

func (s *Service) issueSessionInTx(
	ctx context.Context,
	qtx *db.Queries,
	personPGID pgtype.UUID,
	name string,
	email string,
	force bool,
) (IssuedSession, error) {
	rawRoles, err := qtx.ListPersonRoles(ctx, personPGID)
	if err != nil {
		return IssuedSession{}, fmt.Errorf("list person roles: %w", err)
	}
	roles := make([]Role, 0, len(rawRoles))
	for _, r := range rawRoles {
		roles = append(roles, Role(r))
	}
	activeRole, ok := ResolveHighestRole(roles)
	if !ok {
		return IssuedSession{}, unauthorizedError(ErrCodeNoRolesAssigned, "Account has no assigned roles", nil)
	}

	hasActive, err := qtx.HasActivePersonSession(ctx, personPGID)
	if err != nil {
		return IssuedSession{}, fmt.Errorf("check active session: %w", err)
	}
	if hasActive {
		if !force {
			return IssuedSession{}, conflictError(ErrCodeSessionAlreadyActive, "Another active session already exists")
		}
		if err := qtx.RevokeAllActiveSessionsForPerson(ctx, personPGID); err != nil {
			return IssuedSession{}, fmt.Errorf("revoke prior sessions: %w", err)
		}
	}

	sessionToken, err := generateOpaqueToken()
	if err != nil {
		return IssuedSession{}, fmt.Errorf("generate session token: %w", err)
	}
	csrfToken, err := generateOpaqueToken()
	if err != nil {
		return IssuedSession{}, fmt.Errorf("generate csrf token: %w", err)
	}

	tokenHash := sha256.Sum256([]byte(sessionToken))
	row, err := qtx.CreatePersonSession(ctx, db.CreatePersonSessionParams{
		PersonID:    personPGID,
		TokenHash:   tokenHash[:],
		ActiveRole:  string(activeRole),
		IdleTtlSecs: s.cfg.SessionIdleTTL.Seconds(),
		MaxTtlSecs:  s.cfg.SessionMaxTTL.Seconds(),
	})
	if err != nil {
		return IssuedSession{}, fmt.Errorf("insert person session: %w", err)
	}

	sessionID, err := pgutil.UUIDFromPG(row.ID)
	if err != nil {
		return IssuedSession{}, fmt.Errorf("decode session id: %w", err)
	}
	personID, err := pgutil.UUIDFromPG(row.PersonID)
	if err != nil {
		return IssuedSession{}, fmt.Errorf("decode person id: %w", err)
	}

	return IssuedSession{
		Principal: SessionPrincipal{
			SessionID:     sessionID,
			PersonID:      personID,
			ActiveRole:    Role(row.ActiveRole),
			Name:          name,
			Email:         email,
			CreatedAt:     row.CreatedAt.Time.UTC(),
			LastSeenAt:    row.LastSeenAt.Time.UTC(),
			IdleExpiresAt: row.IdleExpiresAt.Time.UTC(),
		},
		SessionToken: sessionToken,
		CSRFToken:    csrfToken,
	}, nil
}

// ValidateSession resolves an opaque session token and verifies active status, expiry, and role grant.
func (s *Service) ValidateSession(ctx context.Context, rawToken string) (SessionPrincipal, error) {
	if strings.TrimSpace(rawToken) == "" {
		return SessionPrincipal{}, unauthorizedError(ErrCodeUnauthorized, "Authentication required", nil)
	}

	tokenHash := sha256.Sum256([]byte(rawToken))
	row, err := s.queries.GetActiveSessionByTokenHash(ctx, tokenHash[:])
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return SessionPrincipal{}, unauthorizedError(ErrCodeUnauthorized, "Authentication required", nil)
		}
		return SessionPrincipal{}, fmt.Errorf("lookup active session: %w", err)
	}

	sessionID, err := pgutil.UUIDFromPG(row.SessionID)
	if err != nil {
		return SessionPrincipal{}, fmt.Errorf("decode session id: %w", err)
	}
	personID, err := pgutil.UUIDFromPG(row.PersonID)
	if err != nil {
		return SessionPrincipal{}, fmt.Errorf("decode person id: %w", err)
	}

	if time.Since(row.LastSeenAt.Time) >= s.cfg.ActivityTouchInterval {
		affected, touchErr := s.queries.TouchPersonSession(ctx, db.TouchPersonSessionParams{
			ID:          row.SessionID,
			IdleTtlSecs: s.cfg.SessionIdleTTL.Seconds(),
			MaxTtlSecs:  s.cfg.SessionMaxTTL.Seconds(),
		})
		if touchErr != nil {
			return SessionPrincipal{}, fmt.Errorf("touch person session: %w", touchErr)
		}
		if affected == 0 {
			return SessionPrincipal{}, unauthorizedError(ErrCodeUnauthorized, "Authentication required", nil)
		}
	}

	return SessionPrincipal{
		SessionID:     sessionID,
		PersonID:      personID,
		ActiveRole:    Role(row.ActiveRole),
		Name:          row.Name,
		Email:         row.Email,
		CreatedAt:     row.CreatedAt.Time.UTC(),
		LastSeenAt:    row.LastSeenAt.Time.UTC(),
		IdleExpiresAt: row.IdleExpiresAt.Time.UTC(),
	}, nil
}

// Logout revokes the specified session idempotently.
func (s *Service) Logout(ctx context.Context, sessionID uuid.UUID) error {
	if err := s.queries.RevokeSessionByID(ctx, pgutil.UUID(sessionID)); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

// SwitchContext updates person_sessions.active_role if targetRole is granted to personID.
func (s *Service) SwitchContext(ctx context.Context, sessionID, personID uuid.UUID, targetRole Role) (SessionPrincipal, error) {
	if !targetRole.Valid() {
		return SessionPrincipal{}, badRequestError(ErrCodeInvalidRole, "Invalid role")
	}

	var updated SessionPrincipal
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		person, err := qtx.GetPersonByIDForUpdate(ctx, pgutil.UUID(personID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return unauthorizedError(ErrCodeUnauthorized, "Authentication required", nil)
			}
			return fmt.Errorf("lock person: %w", err)
		}
		if person.AccountStatus != "ACTIVE" {
			return unauthorizedError(ErrCodeAccountDeactivated, "Account is deactivated", nil)
		}

		granted, err := qtx.ListPersonRoles(ctx, pgutil.UUID(personID))
		if err != nil {
			return fmt.Errorf("list person roles: %w", err)
		}
		hasRole := false
		for _, r := range granted {
			if Role(r) == targetRole {
				hasRole = true
				break
			}
		}
		if !hasRole {
			return forbiddenError(ErrCodeRoleNotGranted, "Requested role is not granted")
		}

		sessRow, err := qtx.UpdateSessionActiveRole(ctx, db.UpdateSessionActiveRoleParams{
			ID:         pgutil.UUID(sessionID),
			ActiveRole: string(targetRole),
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return unauthorizedError(ErrCodeUnauthorized, "Authentication required", nil)
			}
			return fmt.Errorf("update session active_role: %w", err)
		}

		updated = SessionPrincipal{
			SessionID:     sessionID,
			PersonID:      personID,
			ActiveRole:    targetRole,
			Name:          person.Name,
			Email:         person.Email,
			CreatedAt:     sessRow.CreatedAt.Time.UTC(),
			LastSeenAt:    sessRow.LastSeenAt.Time.UTC(),
			IdleExpiresAt: sessRow.IdleExpiresAt.Time.UTC(),
		}
		return nil
	})
	if err != nil {
		return SessionPrincipal{}, err
	}
	return updated, nil
}

// UpdatePassword sets or updates the Argon2id password for an active authenticated person.
func (s *Service) UpdatePassword(ctx context.Context, personID uuid.UUID, newPassword string) error {
	newHash, err := HashPassword(newPassword)
	if err != nil {
		return err
	}

	return db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		qtx := s.queries.WithTx(tx)

		person, err := qtx.GetPersonByIDForUpdate(ctx, pgutil.UUID(personID))
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return unauthorizedError(ErrCodeUnauthorized, "Authentication required", nil)
			}
			return fmt.Errorf("lock person: %w", err)
		}
		if person.AccountStatus != "ACTIVE" {
			return unauthorizedError(ErrCodeAccountDeactivated, "Account is deactivated", nil)
		}

		if err := qtx.UpdatePersonPasswordHash(ctx, db.UpdatePersonPasswordHashParams{
			ID:           pgutil.UUID(personID),
			PasswordHash: &newHash,
		}); err != nil {
			return fmt.Errorf("update password hash: %w", err)
		}
		return nil
	})
}

// SetSessionCookies writes the HttpOnly session cookie and paired double-submit CSRF cookie.
func (s *Service) SetSessionCookies(w http.ResponseWriter, issued IssuedSession) {
	maxAge := int(s.cfg.SessionMaxTTL.Seconds())
	s.writeCookie(w, SessionCookieName, issued.SessionToken, maxAge, true)
	s.writeCookie(w, CSRFCookieName, issued.CSRFToken, maxAge, false)
}

// ClearSessionCookies expires both session and CSRF cookies.
func (s *Service) ClearSessionCookies(w http.ResponseWriter) {
	s.writeCookie(w, SessionCookieName, "", -1, true)
	s.writeCookie(w, CSRFCookieName, "", -1, false)
}

func (s *Service) writeCookie(w http.ResponseWriter, name, value string, maxAge int, httpOnly bool) {
	c := &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	}
	c.Secure = s.cfg.SessionCookieSecure
	c.HttpOnly = httpOnly
	http.SetCookie(w, c)
}

func generateOpaqueToken() (string, error) {
	buf := make([]byte, tokenByteLength)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
