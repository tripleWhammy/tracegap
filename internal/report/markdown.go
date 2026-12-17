// The Markdown rendering of a report.
package report

import (
	"strconv"
	"strings"
)

const (
	markdownHeader    = "| System | Destination | Consumed | Connected | Linked | Orphan | Orphan % | Causes |"
	markdownSeparator = "| --- | --- | ---: | ---: | ---: | ---: | ---: | --- |"
	markdownWarning   = "- Warning: the input is sampled, so producers may be missing and the rates may hide breaks."
)

// maxEscapedRunes is the longest name EscapeMarkdown keeps whole; a longer one is cut to one
// rune less and ends with an ellipsis.
const maxEscapedRunes = 80

// Markdown renders the report for a pull-request description.
func Markdown(r Report) string {
	visible, folded := r.Destinations, []Destination(nil)
	if len(visible) > MaxVisibleRows {
		visible, folded = r.Destinations[:MaxVisibleRows], r.Destinations[MaxVisibleRows:]
	}

	var b strings.Builder
	b.WriteString("### tracegap report\n\n")
	writeMarkdownTable(&b, visible)
	b.WriteString("\n")
	b.WriteString("- Status: " + r.Status + "\n")
	b.WriteString("- Unplaced messaging spans without a destination: " +
		strconv.Itoa(r.Unplaced.MessagingSpansWithoutDestination) + "\n")
	if r.Input.UnparsedLines > 0 {
		b.WriteString("- Unparsed lines: " + strconv.Itoa(r.Input.UnparsedLines) + "\n")
	}
	if r.Input.Sampled {
		b.WriteString(markdownWarning + "\n")
	}
	if len(folded) > 0 {
		b.WriteString("\n<details>\n")
		b.WriteString("<summary>More destinations (" + strconv.Itoa(len(folded)) + ")</summary>\n\n")
		writeMarkdownTable(&b, folded)
		b.WriteString("\n</details>\n")
	}
	return b.String()
}

// writeMarkdownTable writes the header, the separator and one row per destination.
func writeMarkdownTable(b *strings.Builder, dests []Destination) {
	b.WriteString(markdownHeader + "\n")
	b.WriteString(markdownSeparator + "\n")
	for _, d := range dests {
		cells := []string{
			d.System,
			EscapeMarkdown(d.Destination),
			strconv.Itoa(d.Consumed),
			strconv.Itoa(d.Classes.Connected),
			strconv.Itoa(d.Classes.Linked),
			strconv.Itoa(d.Classes.Orphan),
			markdownRate(d),
			markdownCauses(d.Causes),
		}
		b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
	}
}

func markdownRate(d Destination) string {
	switch {
	case d.Suppressed:
		return "suppressed"
	case d.OrphanPct == nil:
		return "-"
	}
	rate := strconv.FormatFloat(*d.OrphanPct, 'f', 1, 64)
	if d.OverLimit {
		return "**" + rate + "**"
	}
	return rate
}

func markdownCauses(causes []string) string {
	if len(causes) == 0 {
		return "-"
	}
	return strings.Join(causes, ", ")
}

// EscapeMarkdown makes input-derived text safe inside a Markdown table cell.
func EscapeMarkdown(s string) string {
	// 1. Control characters become spaces; each byte that is not valid UTF-8 becomes U+FFFD.
	runes := make([]rune, 0, len(s))
	for _, c := range s {
		// Ranging over a string yields U+FFFD, width 1, for each invalid byte.
		if c < 0x20 || c == 0x7f {
			c = ' '
		}
		runes = append(runes, c)
	}

	// 2. Cut a long name.
	if len(runes) > maxEscapedRunes {
		runes = append(runes[:maxEscapedRunes-1], '…')
	}

	// 3. Neutralise HTML, mentions and Markdown syntax.
	var b strings.Builder
	b.Grow(len(s))
	for _, c := range runes {
		switch c {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '@':
			b.WriteString("&#64;")
		case '\\', '`', '*', '_', '[', ']', '|', '~':
			b.WriteByte('\\')
			b.WriteRune(c)
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}
