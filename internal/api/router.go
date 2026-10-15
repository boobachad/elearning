package api

import (
	"encoding/json"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
)

const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data: https:; connect-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'self'"

// RouterOptions configures the HTTP router, database readiness handle, embedded SPA, and logger.
type RouterOptions struct {
	Pool   *pgxpool.Pool
	WebFS  fs.FS
	Logger *slog.Logger
}

// NewRouter constructs the chi/v5 HTTP router with security headers, structured logging,
// OpenAPI strict-server endpoints, and embedded SPA static/fallback serving.
func NewRouter(opts RouterOptions) http.Handler {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	if err := mime.AddExtensionType(".woff2", "font/woff2"); err != nil {
		logger.Warn("register woff2 mime type", "error", err)
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(slogMiddleware(logger))
	r.Use(recoverJSONMiddleware(logger))
	r.Use(securityHeadersMiddleware)

	server := NewServer(opts.Pool, logger)
	strictHandler := NewStrictHandlerWithOptions(server, nil, StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			logger.Warn("invalid api request", "error", err)
			writeJSONError(w, http.StatusBadRequest, "BAD_REQUEST", "Invalid request")
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			logger.Error("internal api error", "error", err)
			writeJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		},
	})

	HandlerFromMux(strictHandler, r)

	spaHandler := newSPAHandler(opts.WebFS, logger)
	r.NotFound(spaHandler)

	return r
}

func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "DENY")
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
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
		return func(w http.ResponseWriter, r *http.Request) {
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
		if cleanPath != "" && cleanPath != "." {
			if info, statErr := fs.Stat(distFS, cleanPath); statErr == nil && info.Mode().IsRegular() {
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
