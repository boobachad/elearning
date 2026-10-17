package auth

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
)

// CSRFMiddleware enforces constant-time double-submit CSRF validation on mutating methods,
// exempting only exact paths /api/v1/auth/login and /api/v1/auth/google.
func (s *Service) CSRFMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			next.ServeHTTP(w, r)
			return
		}

		if r.URL.Path == "/api/v1/auth/login" || r.URL.Path == "/api/v1/auth/google" {
			next.ServeHTTP(w, r)
			return
		}

		cookie, err := r.Cookie(CSRFCookieName)
		headerToken := r.Header.Get(CSRFHeaderName)
		if err != nil || cookie.Value == "" || headerToken == "" || len(cookie.Value) != len(headerToken) ||
			subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(headerToken)) != 1 {
			WriteJSONError(w, http.StatusForbidden, ErrCodeCSRFMismatch, "CSRF verification failed")
			return
		}

		next.ServeHTTP(w, r)
	})
}

// AuthMiddleware validates the opaque session cookie against PostgreSQL and attaches
// SessionPrincipal to the request context. Fails closed with 401.
func (s *Service) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(SessionCookieName)
		if err != nil || cookie.Value == "" {
			WriteJSONError(w, http.StatusUnauthorized, ErrCodeUnauthorized, "Authentication required")
			return
		}

		principal, err := s.ValidateSession(r.Context(), cookie.Value)
		if err != nil {
			if aErr, ok := AsError(err); ok {
				WriteJSONError(w, aErr.Status, aErr.Code, aErr.Message)
				return
			}
			WriteJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
			return
		}

		next.ServeHTTP(w, r.WithContext(WithSession(r.Context(), principal)))
	})
}

// RequireCapability enforces cap strictly against the session's active_role (zero role blending).
func RequireCapability(cap Capability) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := SessionFromContext(r.Context())
			if !ok {
				WriteJSONError(w, http.StatusUnauthorized, ErrCodeUnauthorized, "Authentication required")
				return
			}
			if !HasCapability(principal.ActiveRole, cap) {
				WriteJSONError(w, http.StatusForbidden, ErrCodeForbidden, "Insufficient permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type jsonErrorBody struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details"`
}

// WriteJSONError writes a masked JSON ErrorResponse with the given HTTP status.
func WriteJSONError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	payload, err := json.Marshal(jsonErrorBody{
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
