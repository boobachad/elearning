package csvutil_test

import (
	"testing"

	"github.com/boobachad/elearning/internal/csvutil"
)

func TestSanitizeCSVCell(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", ""},
		{"normal text", "Alice Smith", "Alice Smith"},
		{"numeric", "42", "42"},
		{"equals", "=SUM(A1:A2)", "'=SUM(A1:A2)"},
		{"plus", "+1+2", "'+1+2"},
		{"minus", "-1+2", "'-1+2"},
		{"at", "@SUM(1,2)", "'@SUM(1,2)"},
		{"tab", "\t=1+1", "'\t=1+1"},
		{"cr", "\r=1+1", "'\r=1+1"},
		{"lf", "\n=1+1", "'\n=1+1"},
		{"leading spaces then equals", "   =cmd|' /C calc'!A0", "'   =cmd|' /C calc'!A0"},
		{"unicode space then plus", "\u00A0+cmd", "'\u00A0+cmd"},
		{"bom then equals", "\uFEFF=1+1", "'\uFEFF=1+1"},
		{"zwsp then plus", "\u200B+1+1", "'\u200B+1+1"},
		{"zwnj then minus", "\u200C-1+1", "'\u200C-1+1"},
		{"zwj then at", "\u200D@SUM(1)", "'\u200D@SUM(1)"},
		{"word joiner then equals", "\u2060=1+1", "'\u2060=1+1"},
		{"fullwidth equals", "\uFF1D1+1", "'\uFF1D1+1"},
		{"fullwidth plus", "\uFF0B1+1", "'\uFF0B1+1"},
		{"fullwidth minus", "\uFF0D1+1", "'\uFF0D1+1"},
		{"fullwidth at", "\uFF20SUM(1)", "'\uFF20SUM(1)"},
		{"leading spaces safe text", "  hello world", "  hello world"},
		{"mid-string equals safe", "a=b+c", "a=b+c"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := csvutil.SanitizeCSVCell(tc.in); got != tc.want {
				t.Fatalf("SanitizeCSVCell(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
