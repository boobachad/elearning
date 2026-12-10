package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/boobachad/elearning/internal/api"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/web"
)

func newTestRouter(t *testing.T) http.Handler {
	t.Helper()
	pool := pgtest.NewPool(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               web.DistFS,
		Logger:              logger,
		InstitutionLocation: time.UTC,
	})
}

func TestNewRouterPanicsWithoutInstitutionLocation(t *testing.T) {
	t.Parallel()
	defer func() {
		if r := recover(); r == nil {
			t.Fatalf("expected NewRouter to panic when InstitutionLocation is nil")
		}
	}()
	api.NewRouter(api.RouterOptions{
		WebFS: web.DistFS,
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
		Pool:                pool,
		WebFS:               web.DistFS,
		Logger:              slog.New(slog.NewTextHandler(io.Discard, nil)),
		InstitutionLocation: time.UTC,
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

	// SPA root, deep-link fallback, and direct /index.html serve index.html with CSP, no-cache, and security headers.
	for _, path := range []string{"/", "/groups/cs-2026-abc12345", "/index.html"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
			t.Fatalf("%s: expected text/html, got %q", path, ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Fatalf("%s: expected Cache-Control no-cache, got %q", path, cc)
		}
		if !bytes.Contains(rec.Body.Bytes(), []byte("<title>elearning</title>")) {
			t.Fatalf("%s: expected embedded index.html body", path)
		}
		csp := rec.Header().Get("Content-Security-Policy")
		directives := make(map[string]string)
		for _, part := range strings.Split(csp, ";") {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			name, value, _ := strings.Cut(trimmed, " ")
			directives[name] = value
		}
		if directives["default-src"] != "'self'" {
			t.Fatalf("%s: expected default-src 'self' in CSP, got %q", path, csp)
		}
		if directives["font-src"] != "'self'" {
			t.Fatalf("%s: expected strict font-src 'self' in CSP, got %q", path, csp)
		}
		if directives["worker-src"] != "'self'" {
			t.Fatalf("%s: expected worker-src 'self' in CSP, got %q", path, csp)
		}
		if directives["img-src"] != "'self' data: blob: https:" {
			t.Fatalf("%s: expected img-src 'self' data: blob: https: in CSP, got %q", path, csp)
		}
		if directives["frame-src"] != "'self' https://accounts.google.com/gsi/" {
			t.Fatalf("%s: expected frame-src 'self' https://accounts.google.com/gsi/ in CSP, got %q", path, csp)
		}
		if directives["object-src"] != "'none'" || directives["frame-ancestors"] != "'none'" || directives["base-uri"] != "'self'" {
			t.Fatalf("%s: expected strict object-src/frame-ancestors/base-uri in CSP, got %q", path, csp)
		}
		if !strings.Contains(directives["script-src"], "'wasm-unsafe-eval'") {
			t.Fatalf("%s: script-src must contain 'wasm-unsafe-eval', got %q", path, directives["script-src"])
		}
		if strings.Contains(directives["script-src"], "'unsafe-eval'") || strings.Contains(directives["script-src"], "'unsafe-inline'") || strings.Contains(directives["script-src"], "*") {
			t.Fatalf("%s: script-src must not contain unsafe-eval, unsafe-inline, or wildcard, got %q", path, directives["script-src"])
		}
		if strings.Contains(directives["frame-src"], "unsafe-inline") || strings.Contains(directives["frame-src"], "*") {
			t.Fatalf("%s: frame-src must not contain unsafe-inline or wildcard, got %q", path, directives["frame-src"])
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

	// Self-hosted Public Sans WOFF2 asset is served with font/woff2 MIME type and immutable Cache-Control.
	fontReq := httptest.NewRequest(http.MethodGet, "/fonts/public-sans-latin-400-normal.woff2", nil)
	fontRec := httptest.NewRecorder()
	router.ServeHTTP(fontRec, fontReq)
	if fontRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for font asset, got %d", fontRec.Code)
	}
	if ct := fontRec.Header().Get("Content-Type"); !strings.Contains(ct, "font/woff2") {
		t.Fatalf("expected font/woff2 Content-Type, got %q", ct)
	}
	if cc := fontRec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Fatalf("expected immutable Cache-Control for font asset, got %q", cc)
	}
	if fontRec.Body.Len() < 1000 {
		t.Fatalf("expected non-empty WOFF2 font payload, got %d bytes", fontRec.Body.Len())
	}

	// Built Vite assets under /assets/* are served with immutable Cache-Control.
	assetEntries, readDirErr := fs.ReadDir(web.DistFS, "dist/assets")
	if readDirErr == nil {
		for _, entry := range assetEntries {
			if entry.IsDir() {
				continue
			}
			assetReq := httptest.NewRequest(http.MethodGet, "/assets/"+entry.Name(), nil)
			assetRec := httptest.NewRecorder()
			router.ServeHTTP(assetRec, assetReq)
			if assetRec.Code != http.StatusOK {
				t.Fatalf("/assets/%s: expected 200, got %d", entry.Name(), assetRec.Code)
			}
			if cc := assetRec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
				t.Fatalf("/assets/%s: expected immutable Cache-Control, got %q", entry.Name(), cc)
			}
		}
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

func TestRouterPdfjsAssetsMimeCSPAndNoCache(t *testing.T) {
	t.Parallel()
	router := newTestRouter(t)

	// Root HTML CSP permits wasm-unsafe-eval without legacy frame-src blob: or unsafe-eval.
	rootReq := httptest.NewRequest(http.MethodGet, "/", nil)
	rootRec := httptest.NewRecorder()
	router.ServeHTTP(rootRec, rootReq)
	if rootRec.Code != http.StatusOK {
		t.Fatalf("/: expected 200, got %d", rootRec.Code)
	}
	csp := rootRec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "'wasm-unsafe-eval'") {
		t.Fatalf("expected 'wasm-unsafe-eval' in CSP, got %q", csp)
	}
	if strings.Contains(csp, "'unsafe-eval'") {
		t.Fatalf("unexpected 'unsafe-eval' in CSP, got %q", csp)
	}
	if strings.Contains(csp, "blob: https://accounts.google.com") || strings.Contains(csp, "frame-src 'self' blob:") {
		t.Fatalf("expected frame-src without blob: in CSP, got %q", csp)
	}

	// Self-hosted pdfjs worker (.mjs) serves with text/javascript and Cache-Control: no-cache.
	workerReq := httptest.NewRequest(http.MethodGet, "/pdfjs/pdf.worker.min.mjs", nil)
	workerRec := httptest.NewRecorder()
	router.ServeHTTP(workerRec, workerReq)
	if workerRec.Code != http.StatusOK {
		t.Fatalf("/pdfjs/pdf.worker.min.mjs: expected 200, got %d", workerRec.Code)
	}
	if ct := workerRec.Header().Get("Content-Type"); !strings.Contains(ct, "text/javascript") {
		t.Fatalf("/pdfjs/pdf.worker.min.mjs: expected text/javascript Content-Type, got %q", ct)
	}
	if cc := workerRec.Header().Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("/pdfjs/pdf.worker.min.mjs: expected Cache-Control no-cache, got %q", cc)
	}
	if workerRec.Body.Len() < 1000 {
		t.Fatalf("/pdfjs/pdf.worker.min.mjs: expected non-empty worker bundle, got %d bytes", workerRec.Body.Len())
	}

	// Self-hosted pdfjs WASM assets serve with application/wasm and Cache-Control: no-cache.
	wasmEntries, readDirErr := fs.ReadDir(web.DistFS, "dist/pdfjs/wasm")
	if readDirErr != nil {
		t.Fatalf("read embedded dist/pdfjs/wasm: %v", readDirErr)
	}
	wasmCount := 0
	for _, entry := range wasmEntries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".wasm") {
			continue
		}
		wasmCount++
		wasmReq := httptest.NewRequest(http.MethodGet, "/pdfjs/wasm/"+entry.Name(), nil)
		wasmRec := httptest.NewRecorder()
		router.ServeHTTP(wasmRec, wasmReq)
		if wasmRec.Code != http.StatusOK {
			t.Fatalf("/pdfjs/wasm/%s: expected 200, got %d", entry.Name(), wasmRec.Code)
		}
		if ct := wasmRec.Header().Get("Content-Type"); ct != "application/wasm" {
			t.Fatalf("/pdfjs/wasm/%s: expected application/wasm Content-Type, got %q", entry.Name(), ct)
		}
		if cc := wasmRec.Header().Get("Cache-Control"); cc != "no-cache" {
			t.Fatalf("/pdfjs/wasm/%s: expected Cache-Control no-cache, got %q", entry.Name(), cc)
		}
	}
	if wasmCount == 0 {
		t.Fatalf("expected at least one .wasm asset in embedded dist/pdfjs/wasm")
	}
}
