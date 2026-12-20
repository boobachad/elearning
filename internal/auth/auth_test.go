package auth_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/api/idtoken"

	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db/pgtest"
)

func seedPersonWithRoles(t *testing.T, pool *pgxpool.Pool, name, email, status string, roles ...auth.Role) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	var personID uuid.UUID
	err := pool.QueryRow(ctx,
		`INSERT INTO persons (name, email, account_status) VALUES ($1, $2, $3) RETURNING id`,
		name, email, status,
	).Scan(&personID)
	if err != nil {
		t.Fatalf("insert person: %v", err)
	}
	for _, r := range roles {
		_, err = pool.Exec(ctx,
			`INSERT INTO person_roles (person_id, role) VALUES ($1, $2)`,
			personID, string(r),
		)
		if err != nil {
			t.Fatalf("insert person_role %s: %v", r, err)
		}
	}
	return personID
}

func TestArgon2idPasswordHashAndVerify(t *testing.T) {
	t.Parallel()

	if _, err := auth.HashPassword("short"); err == nil {
		t.Fatalf("expected error for password < 12 chars")
	}
	if _, err := auth.HashPassword("            "); err == nil {
		t.Fatalf("expected error for whitespace-only password")
	}

	hash, err := auth.HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("unexpected Argon2id PHC prefix: %q", hash)
	}

	ok, err := auth.VerifyPassword("correct-horse-battery-staple", hash)
	if err != nil || !ok {
		t.Fatalf("expected VerifyPassword=true, got ok=%v err=%v", ok, err)
	}

	ok, err = auth.VerifyPassword("wrong-password-1234", hash)
	if err != nil || ok {
		t.Fatalf("expected VerifyPassword=false on wrong password, got ok=%v err=%v", ok, err)
	}
}

func TestResolveHighestRoleNeverFallsBackToStudent(t *testing.T) {
	t.Parallel()

	if role, ok := auth.ResolveHighestRole(nil); ok || role != "" {
		t.Fatalf("expected empty role and false for nil roles, got %q %v", role, ok)
	}
	if role, ok := auth.ResolveHighestRole([]auth.Role{}); ok || role != "" {
		t.Fatalf("expected empty role and false for empty roles, got %q %v", role, ok)
	}
	role, ok := auth.ResolveHighestRole([]auth.Role{auth.RoleStudent, auth.RoleFaculty, auth.RoleManagement})
	if !ok || role != auth.RoleManagement {
		t.Fatalf("expected MANAGEMENT, got %q %v", role, ok)
	}
}

func TestGoogleSSOLoginBindingTakeoverAndErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)

	personID := seedPersonWithRoles(t, pool, "Ada Lovelace", "ada@example.edu", "ACTIVE", auth.RoleStudent, auth.RoleFaculty)

	svc := auth.NewService(pool, auth.Config{
		GoogleClientID: "test-client-id",
		SessionIdleTTL: 14 * 24 * time.Hour,
		SessionMaxTTL:  30 * 24 * time.Hour,
	})
	svc.ValidateIDToken = func(_ context.Context, token, audience string) (*idtoken.Payload, error) {
		if audience != "test-client-id" {
			return nil, errors.New("bad audience")
		}
		switch token {
		case "ada-token":
			return &idtoken.Payload{
				Subject: "google-sub-ada",
				Claims: map[string]any{
					"email":          "ADA@EXAMPLE.EDU",
					"email_verified": true,
				},
			}, nil
		case "ada-mismatch-sub":
			return &idtoken.Payload{
				Subject: "google-sub-evil",
				Claims: map[string]any{
					"email":          "ada@example.edu",
					"email_verified": true,
				},
			}, nil
		case "unknown-token":
			return &idtoken.Payload{
				Subject: "google-sub-unknown",
				Claims: map[string]any{
					"email":          "stranger@example.edu",
					"email_verified": true,
				},
			}, nil
		case "unverified-token":
			return &idtoken.Payload{
				Subject: "google-sub-ada",
				Claims: map[string]any{
					"email":          "ada@example.edu",
					"email_verified": false,
				},
			}, nil
		default:
			return nil, errors.New("invalid token")
		}
	}

	// Unverified email fails closed.
	_, err := svc.AuthenticateGoogle(ctx, "unverified-token", "csrf1", "csrf1", false)
	if aErr, ok := auth.AsError(err); !ok || aErr.Code != auth.ErrCodeInvalidIDToken {
		t.Fatalf("expected INVALID_ID_TOKEN, got %v", err)
	}

	// CSRF mismatch fails closed.
	_, err = svc.AuthenticateGoogle(ctx, "ada-token", "csrf1", "csrf2", false)
	if aErr, ok := auth.AsError(err); !ok || aErr.Code != auth.ErrCodeCSRFMismatch {
		t.Fatalf("expected CSRF_MISMATCH, got %v", err)
	}

	// Unknown email returns ACCOUNT_NOT_REGISTERED.
	_, err = svc.AuthenticateGoogle(ctx, "unknown-token", "csrf1", "csrf1", false)
	if aErr, ok := auth.AsError(err); !ok || aErr.Status != http.StatusUnauthorized || aErr.Code != auth.ErrCodeAccountNotRegistered {
		t.Fatalf("expected 401 ACCOUNT_NOT_REGISTERED, got %v", err)
	}

	// First valid Google login binds google_sub and selects highest role (FACULTY > STUDENT).
	issued1, err := svc.AuthenticateGoogle(ctx, "ada-token", "csrf1", "csrf1", false)
	if err != nil {
		t.Fatalf("first Google login failed: %v", err)
	}
	if issued1.Principal.PersonID != personID || issued1.Principal.ActiveRole != auth.RoleFaculty {
		t.Fatalf("unexpected principal: %+v", issued1.Principal)
	}
	var boundSub *string
	if err := pool.QueryRow(ctx, `SELECT google_sub FROM persons WHERE id = $1`, personID).Scan(&boundSub); err != nil {
		t.Fatalf("query google_sub: %v", err)
	}
	if boundSub == nil || *boundSub != "google-sub-ada" {
		t.Fatalf("expected bound google_sub=google-sub-ada, got %v", boundSub)
	}

	// Token is stored as SHA-256 hash, never plaintext.
	sum := sha256.Sum256([]byte(issued1.SessionToken))
	var storedHash []byte
	if err := pool.QueryRow(ctx, `SELECT token_hash FROM person_sessions WHERE id = $1`, issued1.Principal.SessionID).Scan(&storedHash); err != nil {
		t.Fatalf("query token_hash: %v", err)
	}
	if string(storedHash) != string(sum[:]) {
		t.Fatalf("stored token_hash does not match SHA-256 of session token")
	}

	// Second login without force returns 409 SESSION_ALREADY_ACTIVE.
	_, err = svc.AuthenticateGoogle(ctx, "ada-token", "csrf1", "csrf1", false)
	if aErr, ok := auth.AsError(err); !ok || aErr.Status != http.StatusConflict || aErr.Code != auth.ErrCodeSessionAlreadyActive {
		t.Fatalf("expected 409 SESSION_ALREADY_ACTIVE, got %v", err)
	}

	// Mismatched google_sub is rejected even when email matches.
	_, err = svc.AuthenticateGoogle(ctx, "ada-mismatch-sub", "csrf1", "csrf1", true)
	if aErr, ok := auth.AsError(err); !ok || aErr.Status != http.StatusUnauthorized || aErr.Code != auth.ErrCodeGoogleSubMismatch {
		t.Fatalf("expected 401 GOOGLE_SUB_MISMATCH, got %v", err)
	}

	// Takeover with force=true revokes first session and issues second session.
	issued2, err := svc.AuthenticateGoogle(ctx, "ada-token", "csrf1", "csrf1", true)
	if err != nil {
		t.Fatalf("forced Google login failed: %v", err)
	}
	if issued2.Principal.SessionID == issued1.Principal.SessionID {
		t.Fatalf("expected new session ID on force takeover")
	}
	var revokedAt *time.Time
	if err := pool.QueryRow(ctx, `SELECT revoked_at FROM person_sessions WHERE id = $1`, issued1.Principal.SessionID).Scan(&revokedAt); err != nil {
		t.Fatalf("query revoked_at: %v", err)
	}
	if revokedAt == nil {
		t.Fatalf("expected first session to be revoked on force takeover")
	}
}

func TestPasswordLoginSwitchContextAndImmediateRevocationMiddleware(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)

	personID := seedPersonWithRoles(t, pool, "Grace Hopper", "grace@example.edu", "ACTIVE", auth.RoleManagement, auth.RoleFaculty)
	zeroRoleID := seedPersonWithRoles(t, pool, "No Role", "norole@example.edu", "ACTIVE")

	svc := auth.NewService(pool, auth.Config{
		GoogleClientID:        "test-client-id",
		SessionIdleTTL:        14 * 24 * time.Hour,
		SessionMaxTTL:         30 * 24 * time.Hour,
		ActivityTouchInterval: 5 * time.Minute,
	})

	// Set password directly for zero-role user -> must fail login with NO_ROLES_ASSIGNED (never fallback to STUDENT).
	pwHash, err := auth.HashPassword("long-enough-password-1")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE persons SET password_hash = $2 WHERE id = $1`, zeroRoleID, pwHash); err != nil {
		t.Fatalf("set zeroRole password: %v", err)
	}
	_, err = svc.AuthenticatePassword(ctx, "norole@example.edu", "long-enough-password-1", false)
	if aErr, ok := auth.AsError(err); !ok || aErr.Status != http.StatusUnauthorized || aErr.Code != auth.ErrCodeNoRolesAssigned {
		t.Fatalf("expected 401 NO_ROLES_ASSIGNED, got %v", err)
	}

	// Set password for Grace and authenticate.
	if _, err := pool.Exec(ctx, `UPDATE persons SET password_hash = $2 WHERE id = $1`, personID, pwHash); err != nil {
		t.Fatalf("set grace password: %v", err)
	}
	issued, err := svc.AuthenticatePassword(ctx, "grace@example.edu", "long-enough-password-1", false)
	if err != nil {
		t.Fatalf("AuthenticatePassword failed: %v", err)
	}
	if issued.Principal.ActiveRole != auth.RoleManagement {
		t.Fatalf("expected MANAGEMENT active role, got %s", issued.Principal.ActiveRole)
	}

	// Build full chi middleware chain with CSRF + AuthMiddleware + RequireCapability.
	r := chi.NewRouter()
	r.Use(svc.CSRFMiddleware)
	r.Group(func(pr chi.Router) {
		pr.Use(svc.AuthMiddleware)
		pr.With(auth.RequireCapability(auth.CapPersonCreate)).Post("/api/v1/protected-create", func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.SessionFromContext(r.Context())
			if !ok {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if err := json.NewEncoder(w).Encode(map[string]string{"role": string(p.ActiveRole)}); err != nil {
				t.Errorf("encode protected-create response: %v", err)
			}
		})
		pr.With(auth.RequireCapability(auth.CapPersonRead)).Get("/api/v1/protected-read", func(w http.ResponseWriter, r *http.Request) {
			p, ok := auth.SessionFromContext(r.Context())
			if !ok {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			if err := json.NewEncoder(w).Encode(map[string]string{"role": string(p.ActiveRole)}); err != nil {
				t.Errorf("encode protected-read response: %v", err)
			}
		})
	})
	r.Post("/api/v1/auth/login", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	r.Post("/api/v1/auth/google", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	// CSRF exemptions ONLY for exact /api/v1/auth/login and /api/v1/auth/google.
	for _, exemptPath := range []string{"/api/v1/auth/login", "/api/v1/auth/google"} {
		req := httptest.NewRequest(http.MethodPost, exemptPath, nil)
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected exempt path %s to bypass app CSRF, got %d", exemptPath, rec.Code)
		}
	}

	// Protected POST without CSRF fails 403.
	noCSRFReq := httptest.NewRequest(http.MethodPost, "/api/v1/protected-create", nil)
	noCSRFReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: issued.SessionToken})
	noCSRFRec := httptest.NewRecorder()
	r.ServeHTTP(noCSRFRec, noCSRFReq)
	if noCSRFRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 missing CSRF, got %d", noCSRFRec.Code)
	}

	// Protected POST with CSRF + MANAGEMENT role succeeds 200.
	okPostReq := httptest.NewRequest(http.MethodPost, "/api/v1/protected-create", nil)
	okPostReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: issued.SessionToken})
	okPostReq.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: issued.CSRFToken})
	okPostReq.Header.Set(auth.CSRFHeaderName, issued.CSRFToken)
	okPostRec := httptest.NewRecorder()
	r.ServeHTTP(okPostRec, okPostReq)
	if okPostRec.Code != http.StatusOK {
		t.Fatalf("expected 200 with MANAGEMENT + CSRF, got %d (%s)", okPostRec.Code, okPostRec.Body.String())
	}

	// Switch context to ungranted ADMIN role fails 403.
	_, err = svc.SwitchContext(ctx, issued.Principal.SessionID, issued.Principal.PersonID, auth.RoleAdmin)
	if aErr, ok := auth.AsError(err); !ok || aErr.Status != http.StatusForbidden || aErr.Code != auth.ErrCodeRoleNotGranted {
		t.Fatalf("expected 403 ROLE_NOT_GRANTED, got %v", err)
	}

	// Switch context to FACULTY succeeds; CapPersonCreate now fails 403 (zero role blending!).
	switched, err := svc.SwitchContext(ctx, issued.Principal.SessionID, issued.Principal.PersonID, auth.RoleFaculty)
	if err != nil || switched.ActiveRole != auth.RoleFaculty {
		t.Fatalf("expected switch to FACULTY, got %+v err=%v", switched, err)
	}
	deniedPostReq := httptest.NewRequest(http.MethodPost, "/api/v1/protected-create", nil)
	deniedPostReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: issued.SessionToken})
	deniedPostReq.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: issued.CSRFToken})
	deniedPostReq.Header.Set(auth.CSRFHeaderName, issued.CSRFToken)
	deniedPostRec := httptest.NewRecorder()
	r.ServeHTTP(deniedPostRec, deniedPostReq)
	if deniedPostRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when active_role=FACULTY lacks person.create, got %d", deniedPostRec.Code)
	}

	// Removing FACULTY role from person_roles immediately invalidates AuthMiddleware (401).
	if _, err := pool.Exec(ctx, `DELETE FROM person_roles WHERE person_id = $1 AND role = 'FACULTY'`, personID); err != nil {
		t.Fatalf("delete FACULTY role: %v", err)
	}
	revokedReq := httptest.NewRequest(http.MethodGet, "/api/v1/protected-read", nil)
	revokedReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: issued.SessionToken})
	revokedRec := httptest.NewRecorder()
	r.ServeHTTP(revokedRec, revokedReq)
	if revokedRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after active_role removed, got %d", revokedRec.Code)
	}
}

func TestPasswordUpdateLogoutExpiryAndDebouncedTouch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)

	personID := seedPersonWithRoles(t, pool, "Alan Turing", "alan@example.edu", "ACTIVE", auth.RoleFaculty)
	deactivatedID := seedPersonWithRoles(t, pool, "Inactive User", "inactive@example.edu", "DEACTIVATED", auth.RoleStudent)

	svc := auth.NewService(pool, auth.Config{
		GoogleClientID:        "test-client-id",
		SessionIdleTTL:        14 * 24 * time.Hour,
		SessionMaxTTL:         30 * 24 * time.Hour,
		ActivityTouchInterval: 5 * time.Minute,
	})
	svc.ValidateIDToken = func(_ context.Context, token, _ string) (*idtoken.Payload, error) {
		if token == "deactivated-token" {
			return &idtoken.Payload{
				Subject: "sub-deactivated",
				Claims: map[string]any{
					"email":          "inactive@example.edu",
					"email_verified": true,
				},
			}, nil
		}
		return &idtoken.Payload{
			Subject: "sub-alan",
			Claims: map[string]any{
				"email":          "alan@example.edu",
				"email_verified": true,
			},
		}, nil
	}

	// Deactivated person cannot log in via Google SSO.
	_, err := svc.AuthenticateGoogle(ctx, "deactivated-token", "c1", "c1", false)
	if aErr, ok := auth.AsError(err); !ok || aErr.Status != http.StatusUnauthorized || aErr.Code != auth.ErrCodeAccountDeactivated {
		t.Fatalf("expected 401 ACCOUNT_DEACTIVATED via Google, got %v", err)
	}

	// Set password for deactivated user directly and verify password login returns ACCOUNT_DEACTIVATED.
	pwHash, err := auth.HashPassword("valid-secret-pass-123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE persons SET password_hash = $2 WHERE id = $1`, deactivatedID, pwHash); err != nil {
		t.Fatalf("set deactivated password: %v", err)
	}
	_, err = svc.AuthenticatePassword(ctx, "inactive@example.edu", "valid-secret-pass-123", false)
	if aErr, ok := auth.AsError(err); !ok || aErr.Status != http.StatusUnauthorized || aErr.Code != auth.ErrCodeAccountDeactivated {
		t.Fatalf("expected 401 ACCOUNT_DEACTIVATED via password, got %v", err)
	}

	// Alan signs in via Google first, then sets initial password in settings.
	issued, err := svc.AuthenticateGoogle(ctx, "alan-token", "c1", "c1", false)
	if err != nil {
		t.Fatalf("Google login failed: %v", err)
	}
	if err := svc.UpdatePassword(ctx, personID, "short"); err == nil {
		t.Fatalf("expected error for weak password")
	}
	if err := svc.UpdatePassword(ctx, personID, "first-secret-password"); err != nil {
		t.Fatalf("set initial password: %v", err)
	}
	if err := svc.UpdatePassword(ctx, personID, "second-secret-password"); err != nil {
		t.Fatalf("update existing password directly: %v", err)
	}

	// Simulate stale last_seen_at (>5m ago) and old created_at (25d ago) to verify debounced touch + 30d max clamp.
	if _, err := pool.Exec(ctx,
		`UPDATE person_sessions SET created_at = now() - interval '25 days', last_seen_at = now() - interval '10 minutes' WHERE id = $1`,
		issued.Principal.SessionID,
	); err != nil {
		t.Fatalf("backdate session timestamps: %v", err)
	}
	principal, err := svc.ValidateSession(ctx, issued.SessionToken)
	if err != nil {
		t.Fatalf("ValidateSession failed: %v", err)
	}
	var lastSeen, createdAt, idleExpires time.Time
	if err := pool.QueryRow(ctx,
		`SELECT created_at, last_seen_at, idle_expires_at FROM person_sessions WHERE id = $1`,
		principal.SessionID,
	).Scan(&createdAt, &lastSeen, &idleExpires); err != nil {
		t.Fatalf("query touched session: %v", err)
	}
	if time.Since(lastSeen) > time.Minute {
		t.Fatalf("expected last_seen_at to be refreshed, got %s", lastSeen)
	}
	if idleExpires.After(createdAt.Add(30*24*time.Hour + time.Second)) {
		t.Fatalf("expected idle_expires_at clamped to created_at + 30d, got idle=%s created=%s", idleExpires, createdAt)
	}

	// Logout revokes session idempotently; ValidateSession fails closed 401.
	if err := svc.Logout(ctx, issued.Principal.SessionID); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if err := svc.Logout(ctx, issued.Principal.SessionID); err != nil {
		t.Fatalf("idempotent Logout failed: %v", err)
	}
	if _, err := svc.ValidateSession(ctx, issued.SessionToken); err == nil {
		t.Fatalf("expected ValidateSession to fail after logout")
	}
}

func TestVerifyPasswordRejectsUnboundedArgon2Params(t *testing.T) {
	t.Parallel()

	validSalt := "AAAAAAAAAAAAAAAAAAAAAA"
	validDigest := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

	cases := []struct {
		name      string
		password  string
		hash      string
		wantError bool
	}{
		{
			name:      "memory exceeds 262144 KiB",
			password:  "valid-password-123",
			hash:      "$argon2id$v=19$m=262145,t=2,p=1$" + validSalt + "$" + validDigest,
			wantError: true,
		},
		{
			name:      "iterations exceeds 10",
			password:  "valid-password-123",
			hash:      "$argon2id$v=19$m=19456,t=11,p=1$" + validSalt + "$" + validDigest,
			wantError: true,
		},
		{
			name:      "parallelism exceeds 8",
			password:  "valid-password-123",
			hash:      "$argon2id$v=19$m=19456,t=2,p=9$" + validSalt + "$" + validDigest,
			wantError: true,
		},
		{
			name:      "password exceeds 256 runes",
			password:  strings.Repeat("a", 257),
			hash:      "$argon2id$v=19$m=19456,t=2,p=1$" + validSalt + "$" + validDigest,
			wantError: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ok, err := auth.VerifyPassword(tc.password, tc.hash)
			if ok {
				t.Fatalf("expected ok=false for %s, got ok=true", tc.name)
			}
			if tc.wantError && err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
