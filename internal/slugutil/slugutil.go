package slugutil

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"regexp"
	"strings"
)

const anchorAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

var (
	anchorMaxRand = big.NewInt(int64(len(anchorAlphabet)))
	nonSlugRe     = regexp.MustCompile(`[^a-z0-9]+`)
)

// Segment normalizes raw text into a lowercase URL-safe hyphenated slug segment.
func Segment(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonSlugRe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// GenerateAnchorID returns a cryptographically random 8-char alphanumeric anchor_id.
func GenerateAnchorID() (string, error) {
	buf := make([]byte, 8)
	for i := range buf {
		n, err := rand.Int(rand.Reader, anchorMaxRand)
		if err != nil {
			return "", fmt.Errorf("generate random anchor_id: %w", err)
		}
		buf[i] = anchorAlphabet[n.Int64()]
	}
	return string(buf), nil
}

// ExtractTrailingAnchorID extracts the trailing 8-char anchor_id from a canonical slug or raw anchor_id.
func ExtractTrailingAnchorID(slug string) (string, bool) {
	trimmed := strings.TrimSpace(slug)
	if isAnchorCandidate(trimmed) {
		return strings.ToLower(trimmed), true
	}
	if idx := strings.LastIndex(trimmed, "-"); idx >= 0 {
		candidate := trimmed[idx+1:]
		if isAnchorCandidate(candidate) {
			return strings.ToLower(candidate), true
		}
	}
	return "", false
}

func isAnchorCandidate(s string) bool {
	if len(s) != 8 {
		return false
	}
	for i := range len(s) {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		isLower := c >= 'a' && c <= 'z'
		isUpper := c >= 'A' && c <= 'Z'
		if !isDigit && !isLower && !isUpper {
			return false
		}
	}
	return true
}
