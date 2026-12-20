package apperr_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/boobachad/elearning/internal/apperr"
)

func TestErrorStringFormatting(t *testing.T) {
	t.Parallel()

	var nilErr *apperr.Error
	if got := nilErr.Error(); got != "" {
		t.Fatalf("nil Error() = %q, want empty", got)
	}
	if got := nilErr.Unwrap(); got != nil {
		t.Fatalf("nil Unwrap() = %v, want nil", got)
	}

	cause := errors.New("connection refused")
	if got := apperr.BadRequest("BAD", "invalid id").Error(); got != "invalid id" {
		t.Fatalf("Error() without cause = %q, want %q", got, "invalid id")
	}
	if got := apperr.Wrap(http.StatusInternalServerError, "INT", "failed query", cause).Error(); got != "failed query: connection refused" {
		t.Fatalf("Error() with message+cause = %q, want %q", got, "failed query: connection refused")
	}
	if got := apperr.Wrap(http.StatusInternalServerError, "INT", "", cause).Error(); got != "connection refused" {
		t.Fatalf("Error() with cause only = %q, want %q", got, "connection refused")
	}
}

func TestWrapIsAndAs(t *testing.T) {
	t.Parallel()

	sentinel := errors.New("sentinel cause")
	domainErr := apperr.Wrap(http.StatusConflict, "DUPLICATE", "already exists", sentinel)
	outer := fmt.Errorf("create user: %w", domainErr)

	if !errors.Is(outer, sentinel) {
		t.Fatalf("expected errors.Is(outer, sentinel) to be true")
	}

	got, ok := apperr.As(outer)
	if !ok {
		t.Fatalf("expected apperr.As(outer) to succeed")
	}
	if got.Status != http.StatusConflict || got.Code != "DUPLICATE" || got.Message != "already exists" {
		t.Fatalf("unexpected extracted error: %+v", got)
	}

	if gotNil, ok := apperr.As(nil); ok || gotNil != nil {
		t.Fatalf("expected apperr.As(nil) = (nil, false), got (%v, %v)", gotNil, ok)
	}
	if gotPlain, ok := apperr.As(sentinel); ok || gotPlain != nil {
		t.Fatalf("expected apperr.As(plain) = (nil, false), got (%v, %v)", gotPlain, ok)
	}
}
