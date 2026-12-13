package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"math"
	"mime"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/csvimport"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/session"
	"github.com/boobachad/elearning/internal/storage"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
)

type bridgeContextKey string

const (
	responseWriterContextKey bridgeContextKey = "api_http_response_writer"
	httpRequestContextKey    bridgeContextKey = "api_http_request"

	defaultAuthBurst    = 30
	defaultAuthWindow   = time.Minute
	defaultUploadBurst  = 120
	defaultUploadWindow = time.Minute
)

// RateLimitConfig configures per-client-IP rate limiting for authentication and upload presign routes.
type RateLimitConfig struct {
	AuthBurst    int
	AuthWindow   time.Duration
	UploadBurst  int
	UploadWindow time.Duration
}

func (c RateLimitConfig) withDefaults() RateLimitConfig {
	if c.AuthBurst <= 0 {
		c.AuthBurst = defaultAuthBurst
	}
	if c.AuthWindow <= 0 {
		c.AuthWindow = defaultAuthWindow
	}
	if c.UploadBurst <= 0 {
		c.UploadBurst = defaultUploadBurst
	}
	if c.UploadWindow <= 0 {
		c.UploadWindow = defaultUploadWindow
	}
	return c
}

// RouterOptions configures the HTTP router, concrete domain services, embedded SPA, and logger.
type RouterOptions struct {
	Pool                *pgxpool.Pool
	WebFS               fs.FS
	Logger              *slog.Logger
	InstitutionLocation *time.Location
	AuthConfig          auth.Config
	AuthService         *auth.Service
	PersonService       *person.Service
	AcademicService     *academic.Service
	StorageService      *storage.Service
	SessionService      *session.Service
	CSVImportService    *csvimport.Service
	AuditRecorder       *audit.Recorder
	RateLimit           RateLimitConfig
	S3Endpoint          string
	S3UseSSL            bool
}

var publicRoutes = map[string]bool{
	"GET /health":             true,
	"GET /health/live":        true,
	"GET /health/ready":       true,
	"GET /api/v1/health":      true,
	"GET /api/v1/auth/config": true,
	"POST /api/v1/auth/login": true,
	"POST /api/v1/auth/google": true,
}

var routeCapabilities = map[string]auth.Capability{
	"GET /api/v1/people":                                                 auth.CapPersonRead,
	"GET /api/v1/persons/{id}":                                           auth.CapPersonRead,
	"POST /api/v1/persons":                                               auth.CapPersonCreate,
	"POST /api/v1/persons/{id}/deactivate":                               auth.CapPersonDeactivate,
	"POST /api/v1/persons/{id}/roles":                                    auth.CapPersonRolesAdd,
	"DELETE /api/v1/persons/{id}/roles/{role}":                           auth.CapPersonRolesRemove,
	"DELETE /api/v1/persons/{id}/google":                                 auth.CapPersonGoogleUnlink,
	"PUT /api/v1/academic-hierarchy":                                     auth.CapAcademicHierarchyManage,
	"POST /api/v1/academic-groups":                                       auth.CapAcademicGroupCreate,
	"PATCH /api/v1/academic-groups/{slug}":                               auth.CapAcademicGroupUpdate,
	"POST /api/v1/academic-groups/batch-create":                          auth.CapAcademicGroupCreate,
	"POST /api/v1/academic-groups/bulk-close":                            auth.CapAcademicGroupUpdate,
	"POST /api/v1/academic-groups/bulk-promote/preview":                  auth.CapStudentAcademicGroupTransition,
	"POST /api/v1/academic-groups/bulk-promote":                          auth.CapStudentAcademicGroupTransition,
	"POST /api/v1/academic-groups/bulk-conclude/preview":                 auth.CapStudentAcademicGroupConclude,
	"POST /api/v1/academic-groups/bulk-conclude":                         auth.CapStudentAcademicGroupConclude,
	"POST /api/v1/academic-groups/bulk-map-subjects":                     auth.CapSubjectContextAssignmentAdd,
	"POST /api/v1/academic-groups/roster-export.csv":                     auth.CapStudentAcademicGroupTransition,
	"GET /api/v1/academic-groups/{slug}/roster.csv":                      auth.CapStudentAcademicGroupTransition,
	"POST /api/v1/academic-groups/bulk-assign-instructors":               auth.CapInstructorGroupAssign,
	"DELETE /api/v1/academic-groups/{slug}/instructors/{instructorId}":   auth.CapInstructorGroupRevoke,
	"POST /api/v1/academic-groups/placements":                            auth.CapStudentAcademicGroupTransition,
	"POST /api/v1/academic-groups/{slug}/roster":                         auth.CapStudentAcademicGroupTransition,
	"POST /api/v1/academic-groups/{slug}/sub-batches":                    auth.CapAcademicGroupUpdate,
	"PATCH /api/v1/academic-groups/{slug}/sub-batches/{subBatchId}":      auth.CapAcademicGroupUpdate,
	"POST /api/v1/academic-groups/{slug}/sub-batches/memberships":        auth.CapStudentAcademicGroupTransition,
	"POST /api/v1/academic-groups/placements/transition":                 auth.CapStudentAcademicGroupTransition,
	"POST /api/v1/academic-groups/placements/correction":                 auth.CapStudentAcademicGroupCorrection,
	"POST /api/v1/academic-groups/placements/conclude":                   auth.CapStudentAcademicGroupConclude,
	"POST /api/v1/special-groups":                                        auth.CapSpecialGroupCreate,
	"PATCH /api/v1/special-groups/{slug}":                                auth.CapSpecialGroupUpdate,
	"POST /api/v1/special-groups/{slug}/members":                         auth.CapSpecialGroupUpdate,
	"DELETE /api/v1/special-groups/{slug}/members/{personId}":            auth.CapSpecialGroupUpdate,
	"POST /api/v1/special-groups/{slug}/instructors":                     auth.CapInstructorGroupAssign,
	"DELETE /api/v1/special-groups/{slug}/instructors/{instructorId}":    auth.CapInstructorGroupRevoke,
	"POST /api/v1/special-groups/roster-overhaul/preview":                auth.CapSpecialGroupUpdate,
	"POST /api/v1/special-groups/roster-overhaul/apply":                  auth.CapSpecialGroupUpdate,
	"POST /api/v1/subjects":                                              auth.CapSubjectCreate,
	"PATCH /api/v1/subjects/{id}":                                        auth.CapSubjectUpdate,
	"POST /api/v1/subjects/{id}/map-groups":                              auth.CapSubjectContextAssignmentAdd,
	"POST /api/v1/sessions":                                              auth.CapSessionCreate,
	"PATCH /api/v1/sessions/{slug}":                                      auth.CapSessionUpdate,
	"DELETE /api/v1/sessions/{slug}":                                     auth.CapSessionDelete,
	"POST /api/v1/sessions/{slug}/end":                                   auth.CapSessionEnd,
	"PUT /api/v1/sessions/{slug}/groups":                                 auth.CapSessionParticipantsUpdate,
	"DELETE /api/v1/sessions/{slug}/groups/{groupId}":                    auth.CapSessionParticipantsUpdate,
	"POST /api/v1/sessions/{slug}/blocks":                                auth.CapSessionBlocks,
	"PUT /api/v1/sessions/{slug}/blocks/reorder":                         auth.CapSessionBlocks,
	"PATCH /api/v1/sessions/{slug}/blocks/{blockId}":                     auth.CapSessionBlocks,
	"DELETE /api/v1/sessions/{slug}/blocks/{blockId}":                    auth.CapSessionBlocks,
	"POST /api/v1/sessions/{slug}/sections":                              auth.CapSessionMaterials,
	"PATCH /api/v1/sessions/{slug}/sections/{sectionId}":                 auth.CapSessionMaterials,
	"DELETE /api/v1/sessions/{slug}/sections/{sectionId}":                auth.CapSessionMaterials,
	"POST /api/v1/files/presign":                                         auth.CapSessionMaterials,
	"POST /api/v1/files/complete":                                        auth.CapSessionMaterials,
	"PATCH /api/v1/files/{id}/move":                                      auth.CapSessionMaterials,
	"DELETE /api/v1/files/{id}":                                          auth.CapSessionMaterials,
	"GET /api/v1/imports/templates":                                      auth.CapStudentOnboard,
	"GET /api/v1/imports/templates/{operation}/download":                 auth.CapStudentOnboard,
	"POST /api/v1/imports/spreadsheet/parse":                             auth.CapStudentOnboard,
	"POST /api/v1/imports/preflight":                                     auth.CapStudentOnboard,
	"POST /api/v1/imports/execute":                                       auth.CapStudentOnboard,
	"GET /api/v1/audit-logs":                                             auth.CapAuditLogRead,
}

const maxSpreadsheetUploadBytes = 5*1024*1024 + 256*1024

// NewRouter constructs the chi/v5 HTTP router with security headers, structured logging,
// CSRF enforcement, opaque session AuthMiddleware, capability enforcement, OpenAPI strict-server
// endpoints, and embedded SPA static/fallback serving.
func NewRouter(opts RouterOptions) http.Handler {
	if opts.InstitutionLocation == nil {
		panic("api.NewRouter: InstitutionLocation is required")
	}

	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger = slog.New(audit.NewRedactingHandler(logger.Handler()))

	if err := mime.AddExtensionType(".woff2", "font/woff2"); err != nil {
		logger.Warn("register woff2 mime type", "error", err)
	}
	if err := mime.AddExtensionType(".mjs", "text/javascript; charset=utf-8"); err != nil {
		logger.Warn("register mjs mime type", "error", err)
	}
	if err := mime.AddExtensionType(".wasm", "application/wasm"); err != nil {
		logger.Warn("register wasm mime type", "error", err)
	}

	authSvc := opts.AuthService
	if authSvc == nil {
		authSvc = auth.NewService(opts.Pool, opts.AuthConfig)
	}
	personSvc := opts.PersonService
	if personSvc == nil {
		personSvc = person.NewService(opts.Pool, opts.InstitutionLocation)
	}
	academicSvc := opts.AcademicService
	if academicSvc == nil {
		academicSvc = academic.NewService(opts.Pool, opts.InstitutionLocation)
	}
	storageSvc := opts.StorageService
	if storageSvc == nil {
		storageSvc = storage.NewService(opts.Pool, nil, "")
	}
	sessionSvc := opts.SessionService
	if sessionSvc == nil {
		sessionSvc = session.NewService(opts.Pool, storageSvc, opts.InstitutionLocation)
	}
	csvImportSvc := opts.CSVImportService
	if csvImportSvc == nil {
		csvImportSvc = csvimport.NewService(opts.Pool, academicSvc, opts.InstitutionLocation)
	}
	auditRecorder := opts.AuditRecorder
	if auditRecorder == nil {
		auditRecorder = audit.NewRecorder(opts.Pool)
	}

	cspHeader := buildContentSecurityPolicy(opts.S3Endpoint, opts.S3UseSSL)
	rateLimiter := newIPRateLimiter(opts.RateLimit.withDefaults())

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(slogMiddleware(logger))
	r.Use(recoverJSONMiddleware(logger))
	r.Use(securityHeadersMiddleware(cspHeader))
	r.Use(rateLimiter.middleware)
	r.Use(authSvc.CSRFMiddleware)

	server := NewServer(opts.Pool, authSvc, personSvc, academicSvc, storageSvc, sessionSvc, csvImportSvc, auditRecorder, logger)
	strictHandler := NewStrictHandlerWithOptions(server, []StrictMiddlewareFunc{httpBridgeMiddleware}, StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				writeJSONError(w, http.StatusBadRequest, csvimport.ErrCodeCSVLimitExceeded, "Uploaded spreadsheet exceeds 5 MiB size limit")
				return
			}
			logger.Warn("invalid api request", "error", err)
			writeJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "Invalid request")
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			logger.Error("internal api error", "error", err)
			writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		},
	})

	HandlerWithOptions(strictHandler, ChiServerOptions{
		BaseRouter: r,
		Middlewares: []MiddlewareFunc{
			spreadsheetBodyLimitMiddleware(),
			routeAuthzMiddleware(authSvc),
		},
		ErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			logger.Warn("invalid api parameter", "error", err)
			writeJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "Invalid request")
		},
	})

	spaHandler := newSPAHandler(opts.WebFS, logger)
	r.NotFound(spaHandler)

	return r
}

func httpBridgeMiddleware(next StrictHandlerFunc, _ string) StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		ctx = context.WithValue(ctx, responseWriterContextKey, w)
		ctx = context.WithValue(ctx, httpRequestContextKey, r)
		return next(ctx, w, r, request)
	}
}

func responseWriterFromContext(ctx context.Context) (http.ResponseWriter, bool) {
	w, ok := ctx.Value(responseWriterContextKey).(http.ResponseWriter)
	return w, ok
}

func httpRequestFromContext(ctx context.Context) (*http.Request, bool) {
	r, ok := ctx.Value(httpRequestContextKey).(*http.Request)
	return r, ok
}

func spreadsheetBodyLimitMiddleware() MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if rctx := chi.RouteContext(r.Context()); rctx != nil &&
				r.Method == http.MethodPost &&
				rctx.RoutePattern() == "/api/v1/imports/spreadsheet/parse" {
				r.Body = http.MaxBytesReader(w, r.Body, maxSpreadsheetUploadBytes)
			}
			next.ServeHTTP(w, r)
		})
	}
}

func routeAuthzMiddleware(authSvc *auth.Service) MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			pattern := ""
			if rctx := chi.RouteContext(r.Context()); rctx != nil {
				pattern = rctx.RoutePattern()
			}
			routeKey := r.Method + " " + pattern
			if publicRoutes[routeKey] {
				next.ServeHTTP(w, r)
				return
			}

			guarded := next
			if capName, hasCap := routeCapabilities[routeKey]; hasCap {
				guarded = auth.RequireCapability(capName)(guarded)
			}
			authSvc.AuthMiddleware(guarded).ServeHTTP(w, r)
		})
	}
}

func buildContentSecurityPolicy(s3Endpoint string, s3UseSSL bool) string {
	connectSrc := "'self' https://accounts.google.com/gsi/"
	if origin := storage.BuildS3Origin(s3Endpoint, s3UseSSL); origin != "" {
		connectSrc += " " + origin
	}
	return "default-src 'self'; script-src 'self' 'wasm-unsafe-eval' https://accounts.google.com/gsi/client; worker-src 'self'; style-src 'self' 'unsafe-inline' https://accounts.google.com/gsi/style; font-src 'self'; img-src 'self' data: blob: https:; connect-src " + connectSrc + "; frame-src 'self' https://accounts.google.com/gsi/; object-src 'none'; frame-ancestors 'none'; base-uri 'self'"
}

func securityHeadersMiddleware(cspHeader string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Security-Policy", cspHeader)
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("X-Frame-Options", "DENY")
			if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
				h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
			}
			next.ServeHTTP(w, r)
		})
	}
}

func slogMiddleware(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)

			// Omit query strings and authorization headers to avoid logging tokens or secrets.
			logger.Info("http_request",
				"request_id", middleware.GetReqID(r.Context()),
				"method", r.Method,
				"path", r.URL.Path,
				"status", ww.Status(),
				"bytes", ww.BytesWritten(),
				"duration_ms", time.Since(start).Milliseconds(),
			)
		})
	}
}

func recoverJSONMiddleware(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					logger.Error("panic recovered",
						"request_id", middleware.GetReqID(r.Context()),
						"method", r.Method,
						"path", r.URL.Path,
						"panic", rec,
					)
					writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

func newSPAHandler(webFS fs.FS, logger *slog.Logger) http.HandlerFunc {
	if webFS == nil {
		return func(w http.ResponseWriter, _ *http.Request) {
			writeJSONError(w, http.StatusNotFound, "NOT_FOUND", "Endpoint not found")
		}
	}
	distFS, err := fs.Sub(webFS, "dist")
	if err != nil {
		logger.Error("failed to open embedded dist filesystem", "error", err)
		return func(w http.ResponseWriter, _ *http.Request) {
			writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Frontend assets unavailable")
		}
	}
	fileServer := http.FileServerFS(distFS)

	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			writeJSONError(w, http.StatusNotFound, "NOT_FOUND", "Endpoint not found")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeJSONError(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "Method not allowed")
			return
		}

		cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		// Serve index.html directly so /index.html returns 200 with no-cache instead of FileServerFS's 301 redirect.
		if cleanPath != "" && cleanPath != "." && cleanPath != "index.html" {
			if info, statErr := fs.Stat(distFS, cleanPath); statErr == nil && info.Mode().IsRegular() {
				if strings.HasPrefix(cleanPath, "pdfjs/") {
					w.Header().Set("Cache-Control", "no-cache")
				} else if strings.HasPrefix(cleanPath, "assets/") || strings.HasPrefix(cleanPath, "fonts/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}

		indexBytes, readErr := fs.ReadFile(distFS, "index.html")
		if readErr != nil {
			logger.Error("read embedded index.html", "error", readErr)
			writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Frontend entrypoint unavailable")
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			if _, writeErr := w.Write(indexBytes); writeErr != nil {
				logger.Warn("write index.html response", "error", writeErr)
			}
		}
	}
}

func writeJSONError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	payload, err := json.Marshal(ErrorResponse{
		Code:    code,
		Message: message,
	})
	if err != nil {
		return
	}
	if _, err := w.Write(append(payload, '\n')); err != nil {
		return
	}
}

type ipRateLimiter struct {
	cfg     RateLimitConfig
	mu      sync.Mutex
	buckets map[string][]time.Time
}

func newIPRateLimiter(cfg RateLimitConfig) *ipRateLimiter {
	return &ipRateLimiter{
		cfg:     cfg,
		buckets: make(map[string][]time.Time),
	}
}

func (l *ipRateLimiter) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}

		var scope string
		var limit int
		var window time.Duration

		switch r.URL.Path {
		case "/api/v1/auth/login", "/api/v1/auth/google":
			scope = "auth"
			limit = l.cfg.AuthBurst
			window = l.cfg.AuthWindow
		case "/api/v1/files/presign":
			scope = "upload"
			limit = l.cfg.UploadBurst
			window = l.cfg.UploadWindow
		default:
			next.ServeHTTP(w, r)
			return
		}

		ip := extractClientIP(r)
		allowed, retryAfterSecs := l.allow(scope+":"+ip, limit, window, time.Now().UTC())
		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfterSecs))
			writeJSONError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many requests. Please try again later.")
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (l *ipRateLimiter) allow(key string, limit int, window time.Duration, now time.Time) (bool, int) {
	cutoff := now.Add(-window)

	l.mu.Lock()
	defer l.mu.Unlock()

	if len(l.buckets) > 1024 {
		for k, times := range l.buckets {
			if len(times) == 0 || !times[len(times)-1].After(cutoff) {
				delete(l.buckets, k)
			}
		}
	}

	existing := l.buckets[key]
	pruned := existing[:0]
	for _, ts := range existing {
		if ts.After(cutoff) {
			pruned = append(pruned, ts)
		}
	}

	if len(pruned) >= limit {
		l.buckets[key] = pruned
		retrySecs := int(math.Ceil(pruned[0].Add(window).Sub(now).Seconds()))
		if retrySecs < 1 {
			retrySecs = 1
		}
		return false, retrySecs
	}

	pruned = append(pruned, now)
	l.buckets[key] = pruned
	return true, 0
}

func extractClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err == nil && host != "" {
		return host
	}
	trimmed := strings.TrimSpace(r.RemoteAddr)
	if trimmed == "" {
		return "unknown"
	}
	return trimmed
}
