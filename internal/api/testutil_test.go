package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/api/idtoken"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/api"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/config"
	"github.com/boobachad/elearning/internal/csvimport"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/session"
	"github.com/boobachad/elearning/internal/storage"
	"github.com/boobachad/elearning/internal/storage/s3test"
	"github.com/boobachad/elearning/web"
)

func newTestAuthService(pool *pgxpool.Pool) *auth.Service {
	authSvc := auth.NewService(pool, auth.Config{
		GoogleClientID: "test-google-client",
		SessionIdleTTL: 14 * 24 * time.Hour,
		SessionMaxTTL:  30 * 24 * time.Hour,
	})
	authSvc.ValidateIDToken = func(_ context.Context, token, _ string) (*idtoken.Payload, error) {
		identities := map[string]struct{ sub, email string }{
			"unknown-tok": {sub: "sub-unknown", email: "unknown@example.edu"},
			"admin-tok":   {sub: "sub-admin", email: "admin@example.edu"},
			"mgmt-tok":    {sub: "sub-mgmt", email: "mgmt@example.edu"},
			"faculty-tok": {sub: "sub-faculty", email: "faculty@example.edu"},
			"guest-tok":   {sub: "sub-guest", email: "guest@example.edu"},
			"peer-tok":    {sub: "sub-peer", email: "peer@example.edu"},
			"student-tok": {sub: "sub-student", email: "student@example.edu"},
		}
		if entry, ok := identities[token]; ok {
			return &idtoken.Payload{
				Subject: entry.sub,
				Claims:  map[string]any{"email": entry.email, "email_verified": true},
			}, nil
		}
		return nil, errors.New("bad token")
	}
	return authSvc
}

func newAuthTestServer(t *testing.T) (*httptest.Server, *pgxpool.Pool) {
	t.Helper()
	pool := pgtest.NewPool(t)
	router := api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               web.DistFS,
		Logger:              slog.New(slog.DiscardHandler),
		InstitutionLocation: time.UTC,
		AuthService:         newTestAuthService(pool),
		PersonService:       mustNewPersonService(t, pool),
	})
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return srv, pool
}

func newAcademicTestServer(t *testing.T) (*httptest.Server, *pgxpool.Pool) {
	t.Helper()
	pool := pgtest.NewPool(t)
	router := api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               web.DistFS,
		Logger:              slog.New(slog.DiscardHandler),
		InstitutionLocation: time.UTC,
		AuthService:         newTestAuthService(pool),
		PersonService:       mustNewPersonService(t, pool),
		AcademicService:     academic.NewService(pool, time.UTC),
	})
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return srv, pool
}

func newSessionStorageTestServer(t *testing.T) (*httptest.Server, *pgxpool.Pool, string) {
	t.Helper()
	ctx := t.Context()
	pool := pgtest.NewPool(t)
	s3Endpoint, accessKey, secretKey, bucket := s3test.Endpoint(t, "apitest")

	minioClient, err := storage.NewMinIOClient(config.Config{
		S3Endpoint:  s3Endpoint,
		S3Bucket:    bucket,
		S3AccessKey: accessKey,
		S3SecretKey: secretKey,
		S3Region:    "us-east-1",
		S3UseSSL:    false,
	})
	if err != nil {
		t.Fatalf("NewMinIOClient: %v", err)
	}
	storageSvc := storage.NewService(pool, minioClient, bucket)
	if err := storageSvc.EnsureBucket(ctx); err != nil {
		t.Fatalf("EnsureBucket: %v", err)
	}
	sessionSvc, err := session.NewService(pool, storageSvc, time.UTC)
	if err != nil {
		t.Fatalf("session.NewService: %v", err)
	}

	router := api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               web.DistFS,
		Logger:              slog.New(slog.DiscardHandler),
		InstitutionLocation: time.UTC,
		S3Endpoint:          s3Endpoint,
		S3UseSSL:            false,
		AuthService:         newTestAuthService(pool),
		PersonService:       mustNewPersonService(t, pool),
		AcademicService:     academic.NewService(pool, time.UTC),
		StorageService:      storageSvc,
		SessionService:      sessionSvc,
	})
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	return srv, pool, s3Endpoint
}

func decodeJSON[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode JSON (%s): %v", string(raw), err)
	}
	return out
}

func signInRole(t *testing.T, baseURL, tok string) authCookies {
	t.Helper()
	res := googleSignIn(t, baseURL, tok, true)
	if res.status != http.StatusOK {
		t.Fatalf("signInRole(%s) failed: %d (%s)", tok, res.status, res.body)
	}
	return extractAuthCookies(t, res.cookies)
}

func mustNewPersonService(t *testing.T, pool *pgxpool.Pool) *person.Service {
	t.Helper()
	svc, err := person.NewService(pool, time.UTC)
	if err != nil {
		t.Fatalf("person.NewService: %v", err)
	}
	return svc
}

func mustNewSessionService(t *testing.T, pool *pgxpool.Pool, storageSvc *storage.Service) *session.Service {
	t.Helper()
	svc, err := session.NewService(pool, storageSvc, time.UTC)
	if err != nil {
		t.Fatalf("session.NewService: %v", err)
	}
	return svc
}

func mustNewCSVImportService(t *testing.T, pool *pgxpool.Pool, academicSvc *academic.Service) *csvimport.Service {
	t.Helper()
	svc, err := csvimport.NewService(pool, academicSvc, time.UTC)
	if err != nil {
		t.Fatalf("csvimport.NewService: %v", err)
	}
	return svc
}
