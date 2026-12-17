package report

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// TestEscapeMarkdownIsInert checks, over hostile inputs, that the escaped text has no raw
// tag, mention, line break or unescaped cell separator, and is valid UTF-8.
func TestEscapeMarkdownIsInert(t *testing.T) {
	inputs := []string{
		"<script>alert(1)</script>", "@everyone", "a\r\nb", "x\\|y", "\\\\|", "\xc3\x28", "\xff\xfe|",
		strings.Repeat("|", 100), strings.Repeat("ab\x00", 40), " <>", "[x](javascript:alert(1))",
	}
	for _, in := range inputs {
		out := EscapeMarkdown(in)
		if !utf8.ValidString(out) {
			t.Errorf("EscapeMarkdown(%q) = %q is not valid UTF-8", in, out)
		}
		if strings.ContainsAny(out, "<>@\n\r\x00") {
			t.Errorf("EscapeMarkdown(%q) = %q keeps a raw special character", in, out)
		}
		// Every | must be preceded by an odd number of backslashes.
		for i := strings.IndexByte(out, '|'); i >= 0; {
			n := 0
			for j := i - 1; j >= 0 && out[j] == '\\'; j-- {
				n++
			}
			if n%2 == 0 {
				t.Errorf("EscapeMarkdown(%q) = %q has an unescaped |", in, out)
				break
			}
			next := strings.IndexByte(out[i+1:], '|')
			if next < 0 {
				break
			}
			i += 1 + next
		}
		if n := utf8.RuneCountInString(strings.NewReplacer(
			"&amp;", "&", "&lt;", "<", "&gt;", ">", "&#64;", "@", `\\`, `\`, `\|`, "|",
		).Replace(out)); n > maxEscapedRunes {
			t.Errorf("EscapeMarkdown(%q) keeps %d characters; at most %d", in, n, maxEscapedRunes)
		}
	}
}
