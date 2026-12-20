package api_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/boobachad/elearning/internal/api"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/web"
)

func newTestRouter(t *testing.T) http.Handler {
	t.Helper()
	pool := pgtest.NewPool(t)
	logger := slog.New(slog.DiscardHandler)
	return api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               web.DistFS,
		Logger:              logger,
		InstitutionLocation: time.UTC,
		AuthConfig:          auth.Config{GoogleClientID: "test-google-client"},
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

	for _, path := range []string{"/health/live"} {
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

	for _, path := range []string{"/health/ready"} {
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
		Logger:              slog.New(slog.DiscardHandler),
		InstitutionLocation: time.UTC,
	})

	req := httptest.NewRequest(http.MethodGet, "/health/ready", nil)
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
		if !bytes.Contains(rec.Body.Bytes(), []byte("<title>eLearn</title>")) {
			t.Fatalf("%s: expected embedded index.html body", path)
		}
		csp := rec.Header().Get("Content-Security-Policy")
		directives := make(map[string]string)
		for part := range strings.SplitSeq(csp, ";") {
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

	// Direct TLS request receives HSTS header (trusted-proxy X-Forwarded-Proto is verified separately).
	httpsReq := httptest.NewRequest(http.MethodGet, "/health", nil)
	httpsReq.TLS = &tls.ConnectionState{}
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

	// Self-hosted versioned pdfjs worker (.mjs) serves with text/javascript and immutable caching.
	pdfjsEntries, pdfjsDirErr := fs.ReadDir(web.DistFS, "dist/pdfjs")
	if pdfjsDirErr != nil {
		t.Fatalf("read embedded dist/pdfjs: %v", pdfjsDirErr)
	}
	var pdfjsVersion string
	for _, entry := range pdfjsEntries {
		if entry.IsDir() {
			pdfjsVersion = entry.Name()
			break
		}
	}
	if pdfjsVersion == "" {
		t.Fatalf("expected versioned directory under dist/pdfjs")
	}

	workerPath := "/pdfjs/" + pdfjsVersion + "/pdf.worker.min.mjs"
	workerReq := httptest.NewRequest(http.MethodGet, workerPath, nil)
	workerRec := httptest.NewRecorder()
	router.ServeHTTP(workerRec, workerReq)
	if workerRec.Code != http.StatusOK {
		t.Fatalf("%s: expected 200, got %d", workerPath, workerRec.Code)
	}
	if ct := workerRec.Header().Get("Content-Type"); !strings.Contains(ct, "text/javascript") {
		t.Fatalf("%s: expected text/javascript Content-Type, got %q", workerPath, ct)
	}
	const immutableCC = "public, max-age=31536000, immutable"
	if cc := workerRec.Header().Get("Cache-Control"); cc != immutableCC {
		t.Fatalf("%s: expected Cache-Control %q, got %q", workerPath, immutableCC, cc)
	}
	if workerRec.Body.Len() < 1000 {
		t.Fatalf("%s: expected non-empty worker bundle, got %d bytes", workerPath, workerRec.Body.Len())
	}

	// Self-hosted pdfjs WASM assets serve with application/wasm and immutable caching.
	wasmDir := "dist/pdfjs/" + pdfjsVersion + "/wasm"
	wasmEntries, readDirErr := fs.ReadDir(web.DistFS, wasmDir)
	if readDirErr != nil {
		t.Fatalf("read embedded %s: %v", wasmDir, readDirErr)
	}
	wasmCount := 0
	for _, entry := range wasmEntries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".wasm") {
			continue
		}
		wasmCount++
		wasmPath := "/pdfjs/" + pdfjsVersion + "/wasm/" + entry.Name()
		wasmReq := httptest.NewRequest(http.MethodGet, wasmPath, nil)
		wasmRec := httptest.NewRecorder()
		router.ServeHTTP(wasmRec, wasmReq)
		if wasmRec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", wasmPath, wasmRec.Code)
		}
		if ct := wasmRec.Header().Get("Content-Type"); ct != "application/wasm" {
			t.Fatalf("%s: expected application/wasm Content-Type, got %q", wasmPath, ct)
		}
		if cc := wasmRec.Header().Get("Cache-Control"); cc != immutableCC {
			t.Fatalf("%s: expected Cache-Control %q, got %q", wasmPath, immutableCC, cc)
		}
	}
	if wasmCount == 0 {
		t.Fatalf("expected at least one .wasm asset in embedded %s", wasmDir)
	}
}

func TestRouterOptionalGoogleSSOAndSecurityHeaders(t *testing.T) {
	t.Parallel()
	pool := pgtest.NewPool(t)
	logger := slog.New(slog.DiscardHandler)

	disabledRouter := api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               web.DistFS,
		Logger:              logger,
		InstitutionLocation: time.UTC,
		AuthConfig:          auth.Config{GoogleClientID: ""},
	})

	cfgReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/config", nil)
	cfgRec := httptest.NewRecorder()
	disabledRouter.ServeHTTP(cfgRec, cfgReq)
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("auth/config without Google: expected 200, got %d", cfgRec.Code)
	}
	var cfgBody api.AuthConfigResponse
	if err := json.Unmarshal(cfgRec.Body.Bytes(), &cfgBody); err != nil {
		t.Fatalf("decode AuthConfigResponse: %v", err)
	}
	if cfgBody.GoogleClientId != "" || cfgBody.MaxUploadBytes <= 0 {
		t.Fatalf("unexpected AuthConfigResponse when Google disabled: %+v", cfgBody)
	}
	for _, c := range cfgRec.Result().Cookies() {
		if c.Name == auth.GoogleCSRFCookieName {
			t.Fatalf("unexpected %s cookie when GOOGLE_CLIENT_ID is empty", auth.GoogleCSRFCookieName)
		}
	}
	cspDisabled := cfgRec.Header().Get("Content-Security-Policy")
	if strings.Contains(cspDisabled, "accounts.google.com") {
		t.Fatalf("expected GIS origins omitted from CSP when GOOGLE_CLIENT_ID is empty, got %q", cspDisabled)
	}
	if coop := cfgRec.Header().Get("Cross-Origin-Opener-Policy"); coop != "" {
		t.Fatalf("expected empty COOP header when GOOGLE_CLIENT_ID is empty, got %q", coop)
	}

	enabledRouter := api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               web.DistFS,
		Logger:              logger,
		InstitutionLocation: time.UTC,
		AuthConfig:          auth.Config{GoogleClientID: "test-client.apps.googleusercontent.com"},
	})
	enReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/config", nil)
	enRec := httptest.NewRecorder()
	enabledRouter.ServeHTTP(enRec, enReq)
	if enRec.Code != http.StatusOK {
		t.Fatalf("auth/config with Google: expected 200, got %d", enRec.Code)
	}
	hasCSRFCookie := false
	for _, c := range enRec.Result().Cookies() {
		if c.Name == auth.GoogleCSRFCookieName && c.Value != "" {
			hasCSRFCookie = true
		}
	}
	if !hasCSRFCookie {
		t.Fatalf("expected %s cookie when GOOGLE_CLIENT_ID is configured", auth.GoogleCSRFCookieName)
	}
	cspEnabled := enRec.Header().Get("Content-Security-Policy")
	if !strings.Contains(cspEnabled, "https://accounts.google.com/gsi/client") {
		t.Fatalf("expected GIS origin in CSP when GOOGLE_CLIENT_ID is configured, got %q", cspEnabled)
	}
	if coop := enRec.Header().Get("Cross-Origin-Opener-Policy"); coop != "same-origin-allow-popups" {
		t.Fatalf("expected COOP same-origin-allow-popups when GOOGLE_CLIENT_ID is configured, got %q", coop)
	}
}

func TestRouterTrustedProxiesXFFHSTSAndAccountPersonRateLimits(t *testing.T) {
	t.Parallel()
	pool := pgtest.NewPool(t)
	ctx := context.Background()
	logger := slog.New(slog.DiscardHandler)

	admin, err := person.BootstrapAdmin(ctx, pool, "Rate Proxy Admin", "proxy-admin@example.edu")
	if err != nil {
		t.Fatalf("BootstrapAdmin: %v", err)
	}
	pwHash, err := auth.HashPassword("correct-horse-battery-staple")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE persons SET password_hash = $2 WHERE id = $1`, admin.ID, pwHash); err != nil {
		t.Fatalf("set password: %v", err)
	}

	router := api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               web.DistFS,
		Logger:              logger,
		InstitutionLocation: time.UTC,
		TrustedProxies: []netip.Prefix{
			netip.MustParsePrefix("10.0.0.0/8"),
			netip.MustParsePrefix("172.16.0.0/12"),
		},
		RateLimit: api.RateLimitConfig{
			AuthBurst:         2,
			AccountAuthBurst:  2,
			AuthWindow:        time.Minute,
			UploadBurst:       10,
			PersonUploadBurst: 2,
			UploadWindow:      time.Minute,
		},
	})

	// 1. Untrusted peer cannot spoof HSTS or bypass IP rate limit with XFF.
	for i := range 2 {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"u`+string(rune('a'+i))+`@example.edu","password":"wrong"}`))
		req.RemoteAddr = "198.51.100.10:4000"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-For", "203.0.113."+string(rune('1'+i)))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if hsts := rec.Header().Get("Strict-Transport-Security"); hsts != "" {
			t.Fatalf("expected no HSTS from untrusted proxy, got %q", hsts)
		}
		if rec.Code == http.StatusTooManyRequests {
			t.Fatalf("unexpected 429 on request %d", i+1)
		}
	}
	blockedUntrusted := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"uc@example.edu","password":"wrong"}`))
	blockedUntrusted.RemoteAddr = "198.51.100.10:4001"
	blockedUntrusted.Header.Set("Content-Type", "application/json")
	blockedUntrusted.Header.Set("X-Forwarded-For", "203.0.113.99")
	blockedUntrustedRec := httptest.NewRecorder()
	router.ServeHTTP(blockedUntrustedRec, blockedUntrusted)
	if blockedUntrustedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 when untrusted peer varies XFF, got %d", blockedUntrustedRec.Code)
	}

	// 2. Trusted proxy honors X-Forwarded-Proto=https and walks XFF right-to-left skipping trusted proxies.
	for i := range 2 {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"diff`+string(rune('a'+i))+`@example.edu","password":"wrong"}`))
		req.RemoteAddr = "10.1.2.3:5000"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-For", "9.9.9."+string(rune('1'+i))+", 203.0.113.42, 172.16.0.9")
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if hsts := rec.Header().Get("Strict-Transport-Security"); hsts != "max-age=31536000; includeSubDomains" {
			t.Fatalf("expected HSTS from trusted proxy, got %q", hsts)
		}
	}
	blockedRightmost := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"diffc@example.edu","password":"wrong"}`))
	blockedRightmost.RemoteAddr = "10.1.2.3:5001"
	blockedRightmost.Header.Set("Content-Type", "application/json")
	blockedRightmost.Header.Set("X-Forwarded-For", "9.9.9.9, 203.0.113.42, 172.16.0.9")
	blockedRightmostRec := httptest.NewRecorder()
	router.ServeHTTP(blockedRightmostRec, blockedRightmost)
	if blockedRightmostRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 3rd request from rightmost untrusted client 203.0.113.42, got %d", blockedRightmostRec.Code)
	}

	// 3. Rotating client IPs cannot bypass per-account (lower(trim(email))) login rate limiter.
	for i := range 2 {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":" Target@Example.edu ","password":"wrong"}`))
		req.RemoteAddr = "10.1.2.3:6000"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", "203.0.113."+string(rune('1'+i+10)))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("account attempt %d expected 401, got %d", i+1, rec.Code)
		}
	}
	acctBlocked := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"target@example.edu","password":"wrong"}`))
	acctBlocked.RemoteAddr = "10.1.2.3:6001"
	acctBlocked.Header.Set("Content-Type", "application/json")
	acctBlocked.Header.Set("X-Forwarded-For", "203.0.113.88")
	acctBlockedRec := httptest.NewRecorder()
	router.ServeHTTP(acctBlockedRec, acctBlocked)
	if acctBlockedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 from per-account limiter across rotating IPs, got %d (%s)", acctBlockedRec.Code, acctBlockedRec.Body.String())
	}

	// 4. Per-person presign limiter blocks same authenticated user across different IPs.
	loginReq := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"proxy-admin@example.edu","password":"correct-horse-battery-staple"}`))
	loginReq.RemoteAddr = "10.1.2.3:7000"
	loginReq.Header.Set("Content-Type", "application/json")
	loginReq.Header.Set("X-Forwarded-For", "203.0.113.150")
	loginRec := httptest.NewRecorder()
	router.ServeHTTP(loginRec, loginReq)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("admin login expected 200, got %d (%s)", loginRec.Code, loginRec.Body.String())
	}
	var sessionCookie, csrfCookie *http.Cookie
	for _, c := range loginRec.Result().Cookies() {
		switch c.Name {
		case auth.SessionCookieName:
			sessionCookie = c
		case auth.CSRFCookieName:
			csrfCookie = c
		}
	}
	if sessionCookie == nil || csrfCookie == nil {
		t.Fatalf("expected session & csrf cookies after login")
	}

	presignIPs := []string{"203.0.113.61", "203.0.113.62"}
	for i := range 2 {
		pReq := httptest.NewRequest(http.MethodPost, "/api/v1/files/presign", strings.NewReader(`{}`))
		pReq.RemoteAddr = "10.1.2.3:7001"
		pReq.Header.Set("Content-Type", "application/json")
		pReq.Header.Set("X-Forwarded-For", presignIPs[i])
		pReq.Header.Set(auth.CSRFHeaderName, csrfCookie.Value)
		pReq.AddCookie(sessionCookie)
		pReq.AddCookie(csrfCookie)
		pRec := httptest.NewRecorder()
		router.ServeHTTP(pRec, pReq)
		if pRec.Code == http.StatusTooManyRequests {
			t.Fatalf("unexpected 429 on presign attempt %d", i+1)
		}
	}
	pBlocked := httptest.NewRequest(http.MethodPost, "/api/v1/files/presign", strings.NewReader(`{}`))
	pBlocked.RemoteAddr = "10.1.2.3:7002"
	pBlocked.Header.Set("Content-Type", "application/json")
	pBlocked.Header.Set("X-Forwarded-For", "203.0.113.199")
	pBlocked.Header.Set(auth.CSRFHeaderName, csrfCookie.Value)
	pBlocked.AddCookie(sessionCookie)
	pBlocked.AddCookie(csrfCookie)
	pBlockedRec := httptest.NewRecorder()
	router.ServeHTTP(pBlockedRec, pBlocked)
	if pBlockedRec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 from per-person presign limiter, got %d (%s)", pBlockedRec.Code, pBlockedRec.Body.String())
	}

	// 5. Internal /metrics requires auth (401 unauthenticated) and reports OpenAPI operation latency, rate limit counters, and pgxpool gauges for ADMIN.
	unauthMetricsReq := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	unauthMetricsRec := httptest.NewRecorder()
	router.ServeHTTP(unauthMetricsRec, unauthMetricsReq)
	if unauthMetricsRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated /metrics expected 401, got %d", unauthMetricsRec.Code)
	}
	metricsReq := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	metricsReq.AddCookie(sessionCookie)
	metricsRec := httptest.NewRecorder()
	router.ServeHTTP(metricsRec, metricsReq)
	if metricsRec.Code != http.StatusOK {
		t.Fatalf("authenticated /metrics expected 200, got %d", metricsRec.Code)
	}
	metricsBody := metricsRec.Body.String()
	for _, needle := range []string{
		`elearn_http_operation_duration_seconds_count{operation_id="PostAuthLogin"}`,
		`elearn_rate_limit_hits_total{scope="auth_account"} 1`,
		`elearn_rate_limit_hits_total{scope="upload_person"} 1`,
		`elearn_pgxpool_max_conns`,
	} {
		if !strings.Contains(metricsBody, needle) {
			t.Fatalf("expected %q in /metrics output:\n%s", needle, metricsBody)
		}
	}
}

func TestRouterPdfjsVersionedCacheHeaders(t *testing.T) {
	t.Parallel()
	pool := pgtest.NewPool(t)
	logger := slog.New(slog.DiscardHandler)

	mockDist := fstest.MapFS{
		"dist/index.html":                       {Data: []byte("<!doctype html><html></html>")},
		"dist/pdfjs/5.6.205/pdf.worker.min.mjs": {Data: []byte("export default {};")},
	}
	router := api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               mockDist,
		Logger:              logger,
		InstitutionLocation: time.UTC,
	})
	req := httptest.NewRequest(http.MethodGet, "/pdfjs/5.6.205/pdf.worker.min.mjs", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("versioned pdfjs asset expected 200, got %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "public, max-age=31536000, immutable" {
		t.Fatalf("expected immutable cache-control on versioned pdfjs path, got %q", cc)
	}
}

func TestAllChiRoutesHaveExplicitAuthPolicy(t *testing.T) {
	t.Parallel()
	pool := pgtest.NewPool(t)
	logger := slog.New(slog.DiscardHandler)
	router := api.NewRouter(api.RouterOptions{
		Pool:                pool,
		WebFS:               fstest.MapFS{"dist/index.html": {Data: []byte("<!doctype html><html></html>")}},
		Logger:              logger,
		InstitutionLocation: time.UTC,
	})
	chiRoutes, ok := router.(chi.Routes)
	if !ok {
		t.Fatalf("expected router to implement chi.Routes, got %T", router)
	}
	var missing []string
	err := chi.Walk(chiRoutes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if !api.IsRoutePolicyDeclared(method, route) {
			missing = append(missing, method+" "+route)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("chi.Walk failed: %v", err)
	}
	if len(missing) > 0 {
		t.Fatalf("routes missing explicit fail-closed auth policy: %v", missing)
	}
}
