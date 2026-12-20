package audit

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"regexp"
	"strings"
)

var (
	reQueryString = regexp.MustCompile(`\?[A-Za-z0-9_.\-~%]+=[^\s"'#]*`)
	reURLUserinfo = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)([^\s/@]+@)`)

	sensitiveKeySubstrings = []string{
		"password",
		"secret",
		"access_key",
		"credential",
		"token",
		"cookie",
		"authorization",
		"database_url",
	}
)

// isSensitiveKey reports whether key names a secret, credential, cookie, or token field.
func isSensitiveKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	if normalized == "" || normalized == "has_password" {
		return false
	}
	for _, sub := range sensitiveKeySubstrings {
		if strings.Contains(normalized, sub) {
			return true
		}
	}
	return false
}

// redactString strips/redacts URL userinfo and query parameters (e.g. ?token=... or ?X-Amz-...) from logged strings.
func redactString(raw string) string {
	out := raw
	if strings.Contains(out, "://") && strings.Contains(out, "@") {
		out = reURLUserinfo.ReplaceAllString(out, "${1}"+RedactedValue+"@")
	}
	if strings.Contains(out, "?") {
		out = reQueryString.ReplaceAllString(out, "?"+RedactedValue)
	}
	return out
}

// RedactMetadata returns a deep-copied metadata map with sensitive keys and query strings redacted.
func RedactMetadata(in map[string]any) map[string]any {
	if len(in) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		if isSensitiveKey(k) {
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
		return redactString(typed)
	case map[string]any:
		return RedactMetadata(typed)
	case map[string]string:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			if isSensitiveKey(k) {
				out[k] = RedactedValue
			} else {
				out[k] = redactString(v)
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
			out[i] = redactString(item)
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
	clone := slog.NewRecord(r.Time, r.Level, redactString(r.Message), r.PC)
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
	if isSensitiveKey(attr.Key) {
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
		return slog.String(attr.Key, redactString(resolved.String()))
	case slog.KindAny:
		switch v := resolved.Any().(type) {
		case error:
			return slog.String(attr.Key, redactString(v.Error()))
		case fmt.Stringer:
			return slog.String(attr.Key, redactString(v.String()))
		default:
			return slog.Any(attr.Key, redactAnyValue(v, 0))
		}
	default:
		return slog.Attr{Key: attr.Key, Value: resolved}
	}
}

const maxReflectRedactDepth = 8

func redactAnyValue(v any, depth int) any {
	if v == nil {
		return nil
	}
	if depth >= maxReflectRedactDepth {
		return RedactedValue
	}
	switch typed := v.(type) {
	case string:
		return redactString(typed)
	case error:
		return redactString(typed.Error())
	case fmt.Stringer:
		return redactString(typed.String())
	}

	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil
		}
		rv = rv.Elem()
	}

	switch rv.Kind() {
	case reflect.String:
		return redactString(rv.String())
	case reflect.Map:
		return redactReflectMap(rv, depth)
	case reflect.Struct:
		return redactReflectStruct(rv, depth)
	case reflect.Slice, reflect.Array:
		return redactReflectSequence(rv, depth)
	default:
		return redactString(fmt.Sprintf("%+v", v))
	}
}

func redactReflectMap(rv reflect.Value, depth int) any {
	if rv.IsNil() {
		return nil
	}
	out := make(map[string]any, rv.Len())
	iter := rv.MapRange()
	for iter.Next() {
		kStr := fmt.Sprint(iter.Key().Interface())
		if isSensitiveKey(kStr) {
			out[kStr] = RedactedValue
			continue
		}
		out[kStr] = redactAnyValue(iter.Value().Interface(), depth+1)
	}
	return out
}

func redactReflectStruct(rv reflect.Value, depth int) map[string]any {
	rt := rv.Type()
	out := make(map[string]any, rv.NumField())
	for i := range rv.NumField() {
		field := rt.Field(i)
		if !field.IsExported() {
			continue
		}
		if isSensitiveKey(field.Name) {
			out[field.Name] = RedactedValue
			continue
		}
		out[field.Name] = redactAnyValue(rv.Field(i).Interface(), depth+1)
	}
	return out
}

func redactReflectSequence(rv reflect.Value, depth int) any {
	if rv.Kind() == reflect.Slice && rv.IsNil() {
		return nil
	}
	out := make([]any, rv.Len())
	for i := range rv.Len() {
		out[i] = redactAnyValue(rv.Index(i).Interface(), depth+1)
	}
	return out
}
