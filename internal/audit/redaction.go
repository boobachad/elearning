package audit

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
)

var (
	reQueryString = regexp.MustCompile(`\?[A-Za-z0-9_.\-~%]+=[^\s"'#]*`)

	exactSensitiveKeys = map[string]bool{
		"password":         true,
		"new_password":     true,
		"current_password": true,
		"token":            true,
		"credential":       true,
		"secret":           true,
		"s3_secret_key":    true,
		"s3_access_key":    true,
		"database_url":     true,
		"cookie":           true,
		"set-cookie":       true,
		"authorization":    true,
		"x-csrf-token":     true,
		"g_csrf_token":     true,
		"csrf_token":       true,
	}

	sensitiveKeySubstrings = []string{
		"password",
		"secret",
		"credential",
		"token",
		"cookie",
		"authorization",
		"database_url",
	}
)

// IsSensitiveKey reports whether key names a secret, credential, cookie, or token field.
func IsSensitiveKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	if normalized == "" || normalized == "has_password" {
		return false
	}
	if exactSensitiveKeys[normalized] {
		return true
	}
	for _, sub := range sensitiveKeySubstrings {
		if strings.Contains(normalized, sub) {
			return true
		}
	}
	return false
}

// RedactString strips/redacts query parameters (e.g. ?token=... or ?X-Amz-...) from logged strings.
func RedactString(raw string) string {
	if !strings.Contains(raw, "?") {
		return raw
	}
	return reQueryString.ReplaceAllString(raw, "?"+RedactedValue)
}

// RedactMetadata returns a deep-copied metadata map with sensitive keys and query strings redacted.
func RedactMetadata(in map[string]any) map[string]any {
	if len(in) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		if IsSensitiveKey(k) {
			out[k] = RedactedValue
			continue
		}
		out[k] = redactMetadataValue(v)
	}
	return out
}

func redactMetadataValue(val any) any {
	switch typed := val.(type) {
	case nil:
		return nil
	case string:
		return RedactString(typed)
	case map[string]any:
		return RedactMetadata(typed)
	case map[string]string:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			if IsSensitiveKey(k) {
				out[k] = RedactedValue
			} else {
				out[k] = RedactString(v)
			}
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = redactMetadataValue(item)
		}
		return out
	case []string:
		out := make([]string, len(typed))
		for i, item := range typed {
			out[i] = RedactString(item)
		}
		return out
	default:
		return val
	}
}

// RedactingHandler wraps an slog.Handler to redact sensitive keys and URL query strings.
type RedactingHandler struct {
	inner slog.Handler
}

// NewRedactingHandler wraps inner with sensitive-key and query-string redaction.
// Returns inner unchanged if already a *RedactingHandler.
func NewRedactingHandler(inner slog.Handler) slog.Handler {
	if inner == nil {
		inner = slog.Default().Handler()
	}
	if existing, ok := inner.(*RedactingHandler); ok {
		return existing
	}
	return &RedactingHandler{inner: inner}
}

// Enabled delegates level filtering to the wrapped handler.
func (h *RedactingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

// Handle redacts the record message and all attributes before delegating to the wrapped handler.
func (h *RedactingHandler) Handle(ctx context.Context, r slog.Record) error {
	clone := slog.NewRecord(r.Time, r.Level, RedactString(r.Message), r.PC)
	attrs := make([]slog.Attr, 0, r.NumAttrs())
	r.Attrs(func(attr slog.Attr) bool {
		attrs = append(attrs, redactSlogAttr(attr))
		return true
	})
	clone.AddAttrs(attrs...)
	return h.inner.Handle(ctx, clone)
}

// WithAttrs redacts attributes before passing them to the wrapped handler.
func (h *RedactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	redacted := make([]slog.Attr, 0, len(attrs))
	for _, attr := range attrs {
		redacted = append(redacted, redactSlogAttr(attr))
	}
	return &RedactingHandler{inner: h.inner.WithAttrs(redacted)}
}

// WithGroup preserves the group hierarchy on the wrapped handler.
func (h *RedactingHandler) WithGroup(name string) slog.Handler {
	return &RedactingHandler{inner: h.inner.WithGroup(name)}
}

func redactSlogAttr(attr slog.Attr) slog.Attr {
	if IsSensitiveKey(attr.Key) {
		return slog.String(attr.Key, RedactedValue)
	}
	resolved := attr.Value.Resolve()
	switch resolved.Kind() {
	case slog.KindGroup:
		groupAttrs := resolved.Group()
		redactedGroup := make([]slog.Attr, 0, len(groupAttrs))
		for _, ga := range groupAttrs {
			redactedGroup = append(redactedGroup, redactSlogAttr(ga))
		}
		return slog.Attr{Key: attr.Key, Value: slog.GroupValue(redactedGroup...)}
	case slog.KindString:
		return slog.String(attr.Key, RedactString(resolved.String()))
	case slog.KindAny:
		switch v := resolved.Any().(type) {
		case error:
			return slog.String(attr.Key, RedactString(v.Error()))
		case fmt.Stringer:
			return slog.String(attr.Key, RedactString(v.String()))
		default:
			return slog.Attr{Key: attr.Key, Value: resolved}
		}
	default:
		return slog.Attr{Key: attr.Key, Value: resolved}
	}
}
