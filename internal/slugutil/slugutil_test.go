package slugutil_test

import (
	"testing"

	"github.com/boobachad/elearning/internal/slugutil"
)

func TestSegment(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"  CS-101 Intro!  ", "cs-101-intro"},
		{"B.Tech / 2026 -- Sem 1", "b-tech-2026-sem-1"},
		{"---", ""},
	}
	for _, tc := range tests {
		if got := slugutil.Segment(tc.in); got != tc.want {
			t.Errorf("Segment(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAnchorIDRoundTrip(t *testing.T) {
	anchor, err := slugutil.GenerateAnchorID()
	if err != nil {
		t.Fatalf("GenerateAnchorID error: %v", err)
	}
	if len(anchor) != 8 {
		t.Fatalf("expected 8-char anchor, got %q", anchor)
	}
	got, ok := slugutil.ExtractTrailingAnchorID("cs-101-" + anchor)
	if !ok || got != anchor {
		t.Fatalf("ExtractTrailingAnchorID failed: got (%q, %v), want %q", got, ok, anchor)
	}
	if _, ok := slugutil.ExtractTrailingAnchorID("invalid-short"); ok {
		t.Fatal("expected short suffix to fail extraction")
	}
}
