package csvutil

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// SanitizeCSVCell prefixes a single quote before leading OWASP CSV formula triggers
// (=, +, -, @, \t, \r, \n, and full-width Unicode equivalents U+FF1D, U+FF0B,
// U+FF0D, U+FF20), including when preceded by Unicode whitespace or zero-width
// invisible characters (BOM/ZWSP/ZWNJ/ZWJ/WJ), to prevent spreadsheet formula
// injection on export.
func SanitizeCSVCell(raw string) string {
	if raw == "" {
		return ""
	}
	first, _ := utf8.DecodeRuneInString(raw)
	if isFormulaTrigger(first) {
		return "'" + raw
	}
	trimmedLeft := strings.TrimLeftFunc(raw, func(r rune) bool {
		return unicode.IsSpace(r) || r == '\uFEFF' || r == '\u200B' || r == '\u200C' || r == '\u200D' || r == '\u2060'
	})
	if trimmedLeft != "" {
		next, _ := utf8.DecodeRuneInString(trimmedLeft)
		if isFormulaTrigger(next) {
			return "'" + raw
		}
	}
	return raw
}

func isFormulaTrigger(r rune) bool {
	switch r {
	case '=', '+', '-', '@', '\t', '\r', '\n', '\uFF1D', '\uFF0B', '\uFF0D', '\uFF20':
		return true
	default:
		return false
	}
}
