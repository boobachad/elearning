package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/boobachad/elearning/internal/api"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/web"
)

func newTestRouter(t *testing.T) http.Handler {
	t.Helper()
	pool := pgtest.NewPool(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return api.NewRouter(api.RouterOptions{
		Pool:   pool,
		WebFS:  web.DistFS,
		Logger: logger,
	})
}

func TestHealthAndReadinessEndpoints(t *testing.T) {
	t.Parallel()
	router := newTestRouter(t)

	for _, path := range []string{"/health", "/health/live"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d (%s)", path, rec.Code, rec.Body.String())
		}
		var body api.HealthResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: decode JSON: %v", path, err)
		}
		if body.Status != api.HealthResponseStatusOk || body.Service != "elearning" {
			t.Fatalf("%s: unexpected payload: %+v", path, body)
		}
	}

	for _, path := range []string{"/health/ready", "/api/v1/health"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d (%s)", path, rec.Code, rec.Body.String())
		}
		var body api.ReadinessResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: decode JSON: %v", path, err)
		}
		if body.Status != api.Ready || body.Database != api.ReadinessResponseDatabaseOk {
			t.Fatalf("%s: unexpected readiness payload: %+v", path, body)
		}
	}
}

func TestReadinessFailsClosedWhenDatabaseUnavailable(t *testing.T) {
	t.Parallel()
	pool := pgtest.NewPool(t)
	pool.Close()

	router := api.NewRouter(api.RouterOptions{
		Pool:   pool,
		WebFS:  web.DistFS,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when pool closed, got %d", rec.Code)
	}
	var errResp api.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if errResp.Code != "DATABASE_UNAVAILABLE" || errResp.Details != nil {
		t.Fatalf("unexpected masked error response: %+v", errResp)
	}
}

func TestSecurityHeadersEmbeddedSPAAndSelfHostedFonts(t *testing.T) {
	t.Parallel()
	router := newTestRouter(t)

	// SPA root and deep-link fallback serve index.html with CSP and security headers.
	for _, path := range []string{"/", "/groups/cs-2026-abc12345"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
			t.Fatalf("%s: expected text/html, got %q", path, ct)
		}
		if !bytes.Contains(rec.Body.Bytes(), []byte("<title>elearning</title>")) {
			t.Fatalf("%s: expected embedded index.html body", path)
		}
		csp := rec.Header().Get("Content-Security-Policy")
		if !strings.Contains(csp, "font-src 'self'") {
			t.Fatalf("%s: expected strict font-src 'self' in CSP, got %q", path, csp)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("%s: missing nosniff header", path)
		}
		if rec.Header().Get("Referrer-Policy") == "" {
			t.Fatalf("%s: missing Referrer-Policy header", path)
		}
		if rec.Header().Get("X-XSS-Protection") != "" {
			t.Fatalf("%s: X-XSS-Protection must not be set", path)
		}
		if rec.Header().Get("Strict-Transport-Security") != "" {
			t.Fatalf("%s: HSTS must not be set on plain HTTP", path)
		}
	}

	// HTTPS request receives HSTS header.
	httpsReq := httptest.NewRequest(http.MethodGet, "/health", nil)
	httpsReq.Header.Set("X-Forwarded-Proto", "https")
	httpsRec := httptest.NewRecorder()
	router.ServeHTTP(httpsRec, httpsReq)
	if httpsRec.Header().Get("Strict-Transport-Security") == "" {
		t.Fatalf("expected HSTS header on HTTPS request")
	}

	// Self-hosted Public Sans WOFF2 asset is served with font/woff2 MIME type.
	fontReq := httptest.NewRequest(http.MethodGet, "/fonts/public-sans-latin-400-normal.woff2", nil)
	fontRec := httptest.NewRecorder()
	router.ServeHTTP(fontRec, fontReq)
	if fontRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for font asset, got %d", fontRec.Code)
	}
	if ct := fontRec.Header().Get("Content-Type"); !strings.Contains(ct, "font/woff2") {
		t.Fatalf("expected font/woff2 Content-Type, got %q", ct)
	}
	if fontRec.Body.Len() < 1000 {
		t.Fatalf("expected non-empty WOFF2 font payload, got %d bytes", fontRec.Body.Len())
	}

	// Unknown /api/* route returns 404 JSON ErrorResponse rather than SPA HTML.
	apiNotFoundReq := httptest.NewRequest(http.MethodGet, "/api/v1/missing", nil)
	apiNotFoundRec := httptest.NewRecorder()
	router.ServeHTTP(apiNotFoundRec, apiNotFoundReq)
	if apiNotFoundRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing /api route, got %d", apiNotFoundRec.Code)
	}
	var notFoundErr api.ErrorResponse
	if err := json.Unmarshal(apiNotFoundRec.Body.Bytes(), &notFoundErr); err != nil {
		t.Fatalf("expected JSON error for missing /api route: %v", err)
	}
	if notFoundErr.Code != "NOT_FOUND" {
		t.Fatalf("expected NOT_FOUND code, got %q", notFoundErr.Code)
	}
}
