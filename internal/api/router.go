package api

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"mime"
	"net/http"
	"net/netip"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/attendance"
	"github.com/boobachad/elearning/internal/audit"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/csvimport"
	"github.com/boobachad/elearning/internal/person"
	"github.com/boobachad/elearning/internal/session"
	"github.com/boobachad/elearning/internal/storage"
)

type bridgeContextKey string

const (
	responseWriterContextKey bridgeContextKey = "api_http_response_writer"
	httpRequestContextKey    bridgeContextKey = "api_http_request"

	defaultAuthBurst        = 30
	defaultAccountAuthBurst = 10
	defaultAuthWindow       = time.Minute
	defaultUploadBurst      = 120
	defaultUploadWindow     = time.Minute
	defaultRateLimitBuckets = 50_000
	loginPeekBodyBytes      = 64 << 10
)

// RateLimitConfig configures rate limiting for authentication and upload presign routes.
type RateLimitConfig struct {
	AuthBurst         int
	AccountAuthBurst  int
	AuthWindow        time.Duration
	UploadBurst       int
	PersonUploadBurst int
	UploadWindow      time.Duration
	MaxBuckets        int
}

func (c RateLimitConfig) withDefaults() RateLimitConfig {
	if c.AuthBurst <= 0 {
		c.AuthBurst = defaultAuthBurst
	}
	if c.AccountAuthBurst <= 0 {
		c.AccountAuthBurst = min(c.AuthBurst, defaultAccountAuthBurst)
	}
	if c.AuthWindow <= 0 {
		c.AuthWindow = defaultAuthWindow
	}
	if c.UploadBurst <= 0 {
		c.UploadBurst = defaultUploadBurst
	}
	if c.PersonUploadBurst <= 0 {
		c.PersonUploadBurst = c.UploadBurst
	}
	if c.UploadWindow <= 0 {
		c.UploadWindow = defaultUploadWindow
	}
	if c.MaxBuckets <= 0 {
		c.MaxBuckets = defaultRateLimitBuckets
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
	AttendanceService   *attendance.Service
	CSVImportService    *csvimport.Service
	AuditRecorder       *audit.Recorder
	RateLimit           RateLimitConfig
	S3Endpoint          string
	S3UseSSL            bool
	TrustedProxies      []netip.Prefix
	MetricsToken        string
}

var publicRoutes = map[string]bool{
	"GET /health/live":         true,
	"GET /health/ready":        true,
	"GET /api/v1/auth/config":  true,
	"POST /api/v1/auth/login":  true,
	"POST /api/v1/auth/google": true,
}

var authenticatedOnlyRoutes = map[string]bool{
	"GET /api/v1/workspace-summary":                  true,
	"POST /api/v1/auth/logout":                       true,
	"POST /api/v1/auth/switch-context":               true,
	"PUT /api/v1/auth/password":                      true,
	"GET /api/v1/persons/me":                         true,
	"GET /api/v1/academic-hierarchy":                 true,
	"GET /api/v1/academic-groups":                    true,
	"POST /api/v1/academic-groups/resolve":           true,
	"GET /api/v1/academic-groups/tier-options":       true,
	"GET /api/v1/academic-groups/{slug}":             true,
	"GET /api/v1/academic-groups/{slug}/roster":      true,
	"GET /api/v1/academic-groups/{slug}/sub-batches": true,
	"GET /api/v1/special-groups":                     true,
	"GET /api/v1/special-groups/{slug}":              true,
	"GET /api/v1/subjects":                           true,
	"GET /api/v1/sessions":                           true,
	"GET /api/v1/sessions/calendar-summary":          true,
	"GET /api/v1/sessions/{slug}":                    true,
	"GET /api/v1/files/{id}/download":                true,
	"GET /api/v1/attendance/statuses":                true,
	"GET /api/v1/sessions/{id}/attendance":           true,
	"PUT /api/v1/sessions/{id}/attendance":           true,
	"GET /api/v1/sessions/{id}/my-attendance":        true,
	"GET /api/v1/students/me/attendance":             true,
	"GET /api/v1/academic-groups/{slug}/attendance":  true,
}

// IsRoutePolicyDeclared reports whether "METHOD pattern" has an explicit auth policy in the router.
func IsRoutePolicyDeclared(method, pattern string) bool {
	key := method + " " + pattern
	if key == "GET /metrics" {
		return true
	}
	if publicRoutes[key] || authenticatedOnlyRoutes[key] {
		return true
	}
	_, hasCap := routeCapabilities[key]
	return hasCap
}

var routeCapabilities = map[string]auth.Capability{
	"GET /api/v1/people":                                               auth.CapPeopleDirectoryRead,
	"GET /api/v1/persons/{id}":                                         auth.CapPersonRead,
	"POST /api/v1/persons":                                             auth.CapPersonCreate,
	"PATCH /api/v1/persons/{id}":                                       auth.CapPersonCreate,
	"POST /api/v1/persons/{id}/deactivate":                             auth.CapPersonDeactivate,
	"POST /api/v1/persons/{id}/reactivate":                             auth.CapPersonDeactivate,
	"POST /api/v1/persons/{id}/roles":                                  auth.CapPersonRolesAdd,
	"DELETE /api/v1/persons/{id}/roles/{role}":                         auth.CapPersonRolesRemove,
	"DELETE /api/v1/persons/{id}/google":                               auth.CapPersonGoogleUnlink,
	"PUT /api/v1/academic-hierarchy":                                   auth.CapAcademicHierarchyManage,
	"POST /api/v1/academic-groups":                                     auth.CapAcademicGroupCreate,
	"PATCH /api/v1/academic-groups/{slug}":                             auth.CapAcademicGroupUpdate,
	"POST /api/v1/academic-groups/batch-create":                        auth.CapAcademicGroupCreate,
	"POST /api/v1/academic-groups/bulk-close":                          auth.CapAcademicGroupUpdate,
	"POST /api/v1/academic-groups/bulk-promote/preview":                auth.CapStudentAcademicGroupTransition,
	"POST /api/v1/academic-groups/bulk-promote":                        auth.CapStudentAcademicGroupTransition,
	"POST /api/v1/academic-groups/bulk-conclude/preview":               auth.CapStudentAcademicGroupConclude,
	"POST /api/v1/academic-groups/bulk-conclude":                       auth.CapStudentAcademicGroupConclude,
	"POST /api/v1/academic-groups/bulk-map-subjects":                   auth.CapSubjectContextAssignmentAdd,
	"POST /api/v1/academic-groups/roster-export.csv":                   auth.CapStudentAcademicGroupTransition,
	"GET /api/v1/academic-groups/{slug}/roster.csv":                    auth.CapStudentAcademicGroupTransition,
	"POST /api/v1/academic-groups/bulk-assign-instructors":             auth.CapInstructorGroupAssign,
	"DELETE /api/v1/academic-groups/{slug}/instructors/{instructorId}": auth.CapInstructorGroupRevoke,
	"POST /api/v1/academic-groups/placements":                          auth.CapStudentAcademicGroupTransition,
	"POST /api/v1/academic-groups/{slug}/roster":                       auth.CapStudentAcademicGroupTransition,
	"POST /api/v1/academic-groups/{slug}/sub-batches":                  auth.CapAcademicGroupUpdate,
	"PATCH /api/v1/academic-groups/{slug}/sub-batches/{subBatchId}":    auth.CapAcademicGroupUpdate,
	"POST /api/v1/academic-groups/{slug}/sub-batches/memberships":      auth.CapStudentAcademicGroupTransition,
	"POST /api/v1/academic-groups/placements/transition":               auth.CapStudentAcademicGroupTransition,
	"POST /api/v1/academic-groups/placements/correction":               auth.CapStudentAcademicGroupCorrection,
	"POST /api/v1/academic-groups/placements/conclude":                 auth.CapStudentAcademicGroupConclude,
	"POST /api/v1/special-groups":                                      auth.CapSpecialGroupCreate,
	"PATCH /api/v1/special-groups/{slug}":                              auth.CapSpecialGroupUpdate,
	"POST /api/v1/special-groups/{slug}/members":                       auth.CapSpecialGroupUpdate,
	"DELETE /api/v1/special-groups/{slug}/members/{personId}":          auth.CapSpecialGroupUpdate,
	"POST /api/v1/special-groups/{slug}/instructors":                   auth.CapInstructorGroupAssign,
	"DELETE /api/v1/special-groups/{slug}/instructors/{instructorId}":  auth.CapInstructorGroupRevoke,
	"POST /api/v1/special-groups/roster-overhaul/preview":              auth.CapSpecialGroupUpdate,
	"POST /api/v1/special-groups/roster-overhaul/apply":                auth.CapSpecialGroupUpdate,
	"POST /api/v1/subjects":                                            auth.CapSubjectCreate,
	"PATCH /api/v1/subjects/{id}":                                      auth.CapSubjectUpdate,
	"POST /api/v1/sessions":                                            auth.CapSessionCreate,
	"PATCH /api/v1/sessions/{slug}":                                    auth.CapSessionUpdate,
	"DELETE /api/v1/sessions/{slug}":                                   auth.CapSessionDelete,
	"POST /api/v1/sessions/{slug}/end":                                 auth.CapSessionEnd,
	"PUT /api/v1/sessions/{slug}/groups":                               auth.CapSessionParticipantsUpdate,
	"DELETE /api/v1/sessions/{slug}/groups/{groupId}":                  auth.CapSessionParticipantsUpdate,
	"POST /api/v1/sessions/{slug}/blocks":                              auth.CapSessionBlocks,
	"PUT /api/v1/sessions/{slug}/blocks/reorder":                       auth.CapSessionBlocks,
	"PATCH /api/v1/sessions/{slug}/blocks/{blockId}":                   auth.CapSessionBlocks,
	"DELETE /api/v1/sessions/{slug}/blocks/{blockId}":                  auth.CapSessionBlocks,
	"POST /api/v1/sessions/{slug}/sections":                            auth.CapSessionMaterials,
	"PATCH /api/v1/sessions/{slug}/sections/{sectionId}":               auth.CapSessionMaterials,
	"DELETE /api/v1/sessions/{slug}/sections/{sectionId}":              auth.CapSessionMaterials,
	"POST /api/v1/files/presign":                                       auth.CapSessionMaterials,
	"POST /api/v1/files/complete":                                      auth.CapSessionMaterials,
	"PATCH /api/v1/files/{id}/move":                                    auth.CapSessionMaterials,
	"DELETE /api/v1/files/{id}":                                        auth.CapSessionMaterials,
	"GET /api/v1/imports/templates":                                    auth.CapStudentOnboard,
	"GET /api/v1/imports/templates/{operation}/download":               auth.CapStudentOnboard,
	"POST /api/v1/imports/spreadsheet/parse":                           auth.CapStudentOnboard,
	"POST /api/v1/imports/preflight":                                   auth.CapStudentOnboard,
	"POST /api/v1/imports/execute":                                     auth.CapStudentOnboard,
	"POST /api/v1/attendance/statuses":                                 auth.CapAcademicHierarchyManage,
	"PATCH /api/v1/attendance/statuses/{id}":                           auth.CapAcademicHierarchyManage,
	"GET /api/v1/audit-logs":                                           auth.CapAuditLogRead,
}

const (
	defaultRequestBodyBytes   = 1 * 1024 * 1024 // 1 MiB default JSON cap
	maxCSVImportBodyBytes     = 8 * 1024 * 1024 // 8 MiB for CSV preflight/execute payloads
	maxSpreadsheetUploadBytes = 5*1024*1024 + 256*1024
	defaultRequestTimeout     = 30 * time.Second
)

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
		var err error
		personSvc, err = person.NewService(opts.Pool, opts.InstitutionLocation)
		if err != nil {
			panic(err)
		}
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
		var err error
		sessionSvc, err = session.NewService(opts.Pool, storageSvc, opts.InstitutionLocation)
		if err != nil {
			panic(err)
		}
	}
	attendanceSvc := opts.AttendanceService
	if attendanceSvc == nil {
		var err error
		attendanceSvc, err = attendance.NewService(opts.Pool, academicSvc)
		if err != nil {
			panic(err)
		}
	}
	csvImportSvc := opts.CSVImportService
	if csvImportSvc == nil {
		var err error
		csvImportSvc, err = csvimport.NewService(opts.Pool, academicSvc, opts.InstitutionLocation)
		if err != nil {
			panic(err)
		}
	}
	auditRecorder := opts.AuditRecorder
	if auditRecorder == nil {
		auditRecorder = audit.NewRecorder(opts.Pool)
	}

	server := NewServer(opts.Pool, authSvc, personSvc, academicSvc, storageSvc, sessionSvc, attendanceSvc, csvImportSvc, auditRecorder, logger)
	googleEnabled := authSvc.GoogleClientID() != ""
	cspHeader := buildContentSecurityPolicy(opts.S3Endpoint, opts.S3UseSSL, googleEnabled)
	rateLimiter := newIPRateLimiter(opts.RateLimit.withDefaults(), opts.TrustedProxies, server.metrics)

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			ctx := audit.WithRequestID(req.Context(), middleware.GetReqID(req.Context()))
			next.ServeHTTP(w, req.WithContext(ctx))
		})
	})
	r.Use(middleware.Timeout(defaultRequestTimeout))
	r.Use(slogMiddleware(logger))
	r.Use(recoverJSONMiddleware(logger))
	r.Use(securityHeadersMiddleware(cspHeader, googleEnabled, opts.TrustedProxies))
	r.Get("/metrics", metricsAuthMiddleware(opts.MetricsToken, authSvc, server.metrics.handler(opts.Pool)))

	strictHandler := NewStrictHandlerWithOptions(server, []StrictMiddlewareFunc{httpBridgeMiddleware(server.metrics)}, StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, req *http.Request, err error) {
			handleStrictRequestError(logger, w, req, err)
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			if status, errResp, handled := mapDomainError(err); handled {
				writeJSONError(w, status, errResp.Code, errResp.Message)
				return
			}
			logger.Error("internal api error", "error", err)
			writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		},
	})

	HandlerWithOptions(strictHandler, ChiServerOptions{
		BaseRouter: r,
		Middlewares: []MiddlewareFunc{
			requestBodyLimitMiddleware(),
			personUploadRateLimitMiddleware(rateLimiter),
			routeAuthzMiddleware(authSvc),
			authSvc.CSRFMiddleware,
			rateLimiter.middleware,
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

func httpBridgeMiddleware(metrics *apiMetrics) StrictMiddlewareFunc {
	return func(next StrictHandlerFunc, operationID string) StrictHandlerFunc {
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			ctx = context.WithValue(ctx, responseWriterContextKey, w)
			ctx = context.WithValue(ctx, httpRequestContextKey, r)
			start := time.Now()
			resp, err := next(ctx, w, r, request)
			metrics.observeOperation(operationID, time.Since(start))
			return resp, err
		}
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

func metricsAuthMiddleware(metricsToken string, authSvc *auth.Service, next http.HandlerFunc) http.HandlerFunc {
	if token := strings.TrimSpace(metricsToken); token != "" {
		expected := []byte("Bearer " + token)
		return func(w http.ResponseWriter, r *http.Request) {
			got := []byte(r.Header.Get("Authorization"))
			if len(got) != len(expected) || subtle.ConstantTimeCompare(got, expected) != 1 {
				writeJSONError(w, http.StatusUnauthorized, auth.ErrCodeUnauthorized, "Metrics authentication required")
				return
			}
			next.ServeHTTP(w, r)
		}
	}
	protected := authSvc.AuthMiddleware(auth.RequireCapability(auth.CapAuditLogRead)(next))
	return func(w http.ResponseWriter, r *http.Request) {
		protected.ServeHTTP(w, r)
	}
}

func requestBodyLimitMiddleware() MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil {
				limit := int64(defaultRequestBodyBytes)
				if rctx := chi.RouteContext(r.Context()); rctx != nil && r.Method == http.MethodPost {
					switch rctx.RoutePattern() {
					case "/api/v1/auth/login", "/api/v1/auth/google":
						limit = loginPeekBodyBytes
					case "/api/v1/imports/spreadsheet/parse":
						limit = maxSpreadsheetUploadBytes
					case "/api/v1/imports/preflight", "/api/v1/imports/execute":
						limit = maxCSVImportBodyBytes
					}
				}
				r.Body = http.MaxBytesReader(w, r.Body, limit)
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
			if capName, hasCap := routeCapabilities[routeKey]; hasCap {
				authSvc.AuthMiddleware(auth.RequireCapability(capName)(next)).ServeHTTP(w, r)
				return
			}
			if authenticatedOnlyRoutes[routeKey] {
				authSvc.AuthMiddleware(next).ServeHTTP(w, r)
				return
			}
			// Fail closed: any route missing from all policy maps is denied.
			writeJSONError(w, http.StatusForbidden, "FORBIDDEN", "Route authorization policy not configured")
		})
	}
}

func buildContentSecurityPolicy(s3Endpoint string, s3UseSSL bool, googleEnabled bool) string {
	scriptSrc := "'self' 'wasm-unsafe-eval'"
	styleSrc := "'self' 'unsafe-inline'"
	connectSrc := "'self'"
	frameSrc := "'self'"
	if googleEnabled {
		scriptSrc += " https://accounts.google.com/gsi/client"
		styleSrc += " https://accounts.google.com/gsi/style"
		connectSrc += " https://accounts.google.com/gsi/"
		frameSrc += " https://accounts.google.com/gsi/"
	}
	if origin := storage.BuildS3Origin(s3Endpoint, s3UseSSL); origin != "" {
		connectSrc += " " + origin
	}
	return "default-src 'self'; script-src " + scriptSrc + "; worker-src 'self'; style-src " + styleSrc + "; font-src 'self'; img-src 'self' data: blob: https:; connect-src " + connectSrc + "; frame-src " + frameSrc + "; object-src 'none'; frame-ancestors 'none'; base-uri 'self'"
}

func securityHeadersMiddleware(cspHeader string, googleEnabled bool, trustedProxies []netip.Prefix) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Security-Policy", cspHeader)
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("X-Frame-Options", "DENY")
			if googleEnabled {
				h.Set("Cross-Origin-Opener-Policy", "same-origin-allow-popups")
			}
			if r.TLS != nil || (isTrustedProxy(r.RemoteAddr, trustedProxies) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")) {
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

		if tryServeSPAStaticAsset(distFS, fileServer, w, r) {
			return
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
	cfg            RateLimitConfig
	trustedProxies []netip.Prefix
	metrics        *apiMetrics
	lastSweepNs    atomic.Int64
	mu             sync.Mutex
	buckets        map[string]map[string][]time.Time
}

func newIPRateLimiter(cfg RateLimitConfig, trustedProxies []netip.Prefix, metrics *apiMetrics) *ipRateLimiter {
	l := &ipRateLimiter{
		cfg:            cfg,
		trustedProxies: trustedProxies,
		metrics:        metrics,
		buckets:        make(map[string]map[string][]time.Time),
	}
	l.lastSweepNs.Store(time.Now().UTC().UnixNano())
	return l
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

		rctx := chi.RouteContext(r.Context())
		if rctx == nil {
			next.ServeHTTP(w, r)
			return
		}
		pattern := rctx.RoutePattern()
		switch pattern {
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

		now := time.Now().UTC()
		ip := extractClientIP(r, l.trustedProxies)
		allowed, retryAfterSecs := l.allow(scope+":"+ip, limit, window, now)
		if !allowed {
			l.metrics.incRateLimit(scope)
			w.Header().Set("Retry-After", strconv.Itoa(retryAfterSecs))
			writeJSONError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many requests. Please try again later.")
			return
		}

		if pattern == "/api/v1/auth/login" && l.cfg.AccountAuthBurst > 0 {
			if email := peekNormalizedLoginEmail(r); email != "" {
				allowedAcct, acctRetrySecs := l.allow("auth-acct:"+email, l.cfg.AccountAuthBurst, l.cfg.AuthWindow, now)
				if !allowedAcct {
					l.metrics.incRateLimit("auth_account")
					w.Header().Set("Retry-After", strconv.Itoa(acctRetrySecs))
					writeJSONError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many requests. Please try again later.")
					return
				}
			}
		}

		next.ServeHTTP(w, r)
	})
}

func personUploadRateLimitMiddleware(limiter *ipRateLimiter) MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if limiter == nil || r.Method != http.MethodPost || limiter.cfg.PersonUploadBurst <= 0 {
				next.ServeHTTP(w, r)
				return
			}
			rctx := chi.RouteContext(r.Context())
			if rctx == nil || rctx.RoutePattern() != "/api/v1/files/presign" {
				next.ServeHTTP(w, r)
				return
			}
			actor, ok := auth.SessionFromContext(r.Context())
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			allowed, retryAfterSecs := limiter.allow(
				"upload-person:"+actor.PersonID.String(),
				limiter.cfg.PersonUploadBurst,
				limiter.cfg.UploadWindow,
				time.Now().UTC(),
			)
			if !allowed {
				limiter.metrics.incRateLimit("upload_person")
				w.Header().Set("Retry-After", strconv.Itoa(retryAfterSecs))
				writeJSONError(w, http.StatusTooManyRequests, "RATE_LIMITED", "Too many requests. Please try again later.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func peekNormalizedLoginEmail(r *http.Request) string {
	if r.Body == nil {
		return ""
	}
	peeked, err := io.ReadAll(io.LimitReader(r.Body, loginPeekBodyBytes))
	if len(peeked) > 0 {
		origBody := r.Body
		r.Body = struct {
			io.Reader
			io.Closer
		}{
			Reader: io.MultiReader(bytes.NewReader(peeked), origBody),
			Closer: origBody,
		}
	}
	if err != nil || len(peeked) == 0 || len(peeked) >= loginPeekBodyBytes {
		return ""
	}
	var payload struct {
		Email string `json:"email"`
	}
	if jsonErr := json.Unmarshal(peeked, &payload); jsonErr != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(payload.Email))
}

func (l *ipRateLimiter) allow(key string, limit int, window time.Duration, now time.Time) (bool, int) {
	scope, _, _ := strings.Cut(key, ":")
	cutoff := now.Add(-window)
	nowNs := now.UnixNano()
	shouldSweep := nowNs-l.lastSweepNs.Load() >= window.Nanoseconds()
	perScopeCap := max(l.cfg.MaxBuckets/4, 1)

	l.mu.Lock()
	defer l.mu.Unlock()

	scopeBuckets := l.buckets[scope]
	if scopeBuckets == nil {
		scopeBuckets = make(map[string][]time.Time)
		l.buckets[scope] = scopeBuckets
	}

	if shouldSweep || len(scopeBuckets) >= perScopeCap {
		l.lastSweepNs.Store(nowNs)
		for k, times := range scopeBuckets {
			if len(times) == 0 || !times[len(times)-1].After(cutoff) {
				delete(scopeBuckets, k)
			}
		}
	}

	existing, hasKey := scopeBuckets[key]
	if !hasKey && len(scopeBuckets) >= perScopeCap {
		// Bounded O(64) sample eviction within this scope only (cross-scope isolation).
		var evictKey string
		var oldestTS time.Time
		checked := 0
		for k, times := range scopeBuckets {
			if len(times) == 0 {
				evictKey = k
				break
			}
			ts := times[len(times)-1]
			if evictKey == "" || ts.Before(oldestTS) {
				evictKey = k
				oldestTS = ts
			}
			checked++
			if checked >= 64 {
				break
			}
		}
		if evictKey != "" {
			delete(scopeBuckets, evictKey)
		}
	}

	pruned := existing[:0]
	for _, ts := range existing {
		if ts.After(cutoff) {
			pruned = append(pruned, ts)
		}
	}

	if len(pruned) >= limit {
		scopeBuckets[key] = pruned
		retrySecs := max(int(math.Ceil(pruned[0].Add(window).Sub(now).Seconds())), 1)
		return false, retrySecs
	}

	pruned = append(pruned, now)
	scopeBuckets[key] = pruned
	return true, 0
}

func parseRemoteAddrIP(remoteAddr string) (netip.Addr, bool) {
	trimmed := strings.TrimSpace(remoteAddr)
	if trimmed == "" {
		return netip.Addr{}, false
	}
	if ap, err := netip.ParseAddrPort(trimmed); err == nil {
		return ap.Addr().Unmap(), true
	}
	if addr, err := netip.ParseAddr(trimmed); err == nil {
		return addr.Unmap(), true
	}
	return netip.Addr{}, false
}

func ipInPrefixes(addr netip.Addr, prefixes []netip.Prefix) bool {
	for _, p := range prefixes {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func isTrustedProxy(remoteAddr string, trustedProxies []netip.Prefix) bool {
	if len(trustedProxies) == 0 {
		return false
	}
	addr, ok := parseRemoteAddrIP(remoteAddr)
	if !ok {
		return false
	}
	return ipInPrefixes(addr, trustedProxies)
}

func extractClientIP(r *http.Request, trustedProxies []netip.Prefix) string {
	peerAddr, hasPeer := parseRemoteAddrIP(r.RemoteAddr)
	if !hasPeer {
		trimmed := strings.TrimSpace(r.RemoteAddr)
		if trimmed == "" {
			return "unknown"
		}
		return trimmed
	}

	if len(trustedProxies) == 0 || !ipInPrefixes(peerAddr, trustedProxies) {
		return peerAddr.String()
	}
	xffValues := r.Header.Values("X-Forwarded-For")
	if len(xffValues) == 0 {
		return peerAddr.String()
	}

	var hops []string
	for _, raw := range xffValues {
		for part := range strings.SplitSeq(raw, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				hops = append(hops, trimmed)
			}
		}
	}
	for _, hop := range slices.Backward(hops) {
		hopAddr, err := netip.ParseAddr(hop)
		if err != nil {
			return peerAddr.String()
		}
		hopAddr = hopAddr.Unmap()
		if !ipInPrefixes(hopAddr, trustedProxies) {
			return hopAddr.String()
		}
	}

	return peerAddr.String()
}

func tryServeSPAStaticAsset(distFS fs.FS, fileServer http.Handler, w http.ResponseWriter, r *http.Request) bool {
	cleanPath := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	// Serve index.html directly so /index.html returns 200 with no-cache instead of FileServerFS's 301 redirect.
	if cleanPath == "" || cleanPath == "." || cleanPath == "index.html" {
		return false
	}
	info, statErr := fs.Stat(distFS, cleanPath)
	if statErr != nil || !info.Mode().IsRegular() {
		return false
	}
	if cc := spaAssetCacheControl(cleanPath); cc != "" {
		w.Header().Set("Cache-Control", cc)
	}
	fileServer.ServeHTTP(w, r)
	return true
}

func spaAssetCacheControl(cleanPath string) string {
	if after, ok := strings.CutPrefix(cleanPath, "pdfjs/"); ok {
		// Versioned assets (/pdfjs/<semver>/...) are content-addressed by directory version.
		if len(after) > 0 && after[0] >= '0' && after[0] <= '9' && strings.Contains(after, "/") {
			return "public, max-age=31536000, immutable"
		}
		return "no-cache"
	}
	if strings.HasPrefix(cleanPath, "assets/") || strings.HasPrefix(cleanPath, "fonts/") {
		return "public, max-age=31536000, immutable"
	}
	return ""
}

func handleStrictRequestError(logger *slog.Logger, w http.ResponseWriter, req *http.Request, err error) {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		if req != nil && strings.HasPrefix(req.URL.Path, "/api/v1/imports/") {
			writeJSONError(w, http.StatusBadRequest, csvimport.ErrCodeCSVLimitExceeded, "Uploaded spreadsheet exceeds 5 MiB size limit")
			return
		}
		writeJSONError(w, http.StatusBadRequest, "REQUEST_BODY_TOO_LARGE", "Request body exceeds size limit")
		return
	}
	logger.Warn("invalid api request", "error", err)
	writeJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "Invalid request")
}
