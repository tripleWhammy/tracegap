// Black-box tests of the Markdown rendering (bead B11).
package markdown_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/tripleWhammy/tracegap/internal/report"
)

func ptr(f float64) *float64 { return &f }

const (
	header    = "| System | Destination | Consumed | Connected | Linked | Orphan | Orphan % | Causes |"
	separator = "| --- | --- | ---: | ---: | ---: | ---: | ---: | --- |"
	warning   = "- Warning: the input is sampled, so producers may be missing and the rates may hide breaks."
)

func small() report.Report {
	return report.Report{
		Schema: report.Schema,
		Tool:   report.Tool{Name: report.ToolName, Version: report.ToolVersion},
		Input:  report.Input{Files: 1, Spans: 2000, Traces: 1000},
		Destinations: []report.Destination{
			{
				System: "aws_sqs", Destination: "orders", Produced: 1000, Consumed: 998,
				Classes:   report.Classes{Connected: 1, Linked: 2, LinkedUnseen: 3, Orphan: 988, Internal: 4},
				OrphanPct: ptr(99.4), OverLimit: true,
				Causes: []string{"producer-headers-only", "receive-without-process"},
			},
			{System: "aws_sqs", Destination: "unknown", Produced: 12},
			{System: "kafka", Destination: "clicks", Consumed: 5, Classes: report.Classes{Orphan: 5}, Suppressed: true},
			{System: "kafka", Destination: "views", Consumed: 40, Classes: report.Classes{Connected: 40}, OrphanPct: ptr(0)},
		},
		Unplaced: report.Unplaced{MessagingSpansWithoutDestination: 12},
		Status:   report.StatusOverLimit,
	}
}

func TestMarkdownGolden(t *testing.T) {
	want := "### tracegap report\n" +
		"\n" +
		header + "\n" +
		separator + "\n" +
		"| aws_sqs | orders | 998 | 1 | 2 | 988 | **99.4** | producer-headers-only, receive-without-process |\n" +
		"| aws_sqs | unknown | 0 | 0 | 0 | 0 | - | - |\n" +
		"| kafka | clicks | 5 | 0 | 0 | 5 | suppressed | - |\n" +
		"| kafka | views | 40 | 40 | 0 | 0 | 0.0 | - |\n" +
		"\n" +
		"- Status: over_limit\n" +
		"- Unplaced messaging spans without a destination: 12\n"
	if got := report.Markdown(small()); got != want {
		t.Errorf("Markdown =\n%s\nwant\n%s", got, want)
	}
}

func TestMarkdownOptionalLines(t *testing.T) {
	r := small()
	r.Input.UnparsedLines = 3
	r.Input.Sampled = true
	r.Status = report.StatusOK
	r.Destinations[0].OverLimit = false
	got := report.Markdown(r)
	wantTail := "\n" +
		"- Status: ok\n" +
		"- Unplaced messaging spans without a destination: 12\n" +
		"- Unparsed lines: 3\n" +
		warning + "\n"
	if !strings.HasSuffix(got, wantTail) {
		t.Errorf("Markdown ends\n%s\nwant it to end\n%s", got, wantTail)
	}
	if !strings.Contains(got, "| aws_sqs | orders | 998 | 1 | 2 | 988 | 99.4 | producer-headers-only, receive-without-process |\n") {
		t.Errorf("a rate that is not over the limit is not bold:\n%s", got)
	}
	r.Input.UnparsedLines = 0
	got = report.Markdown(r)
	if strings.Contains(got, "Unparsed") || !strings.HasSuffix(got, "- Unplaced messaging spans without a destination: 12\n"+warning+"\n") {
		t.Errorf("no unparsed line when the count is 0, and the warning stays last:\n%s", got)
	}
}

func TestMarkdownWithoutDestinations(t *testing.T) {
	want := "### tracegap report\n\n" + header + "\n" + separator + "\n\n" +
		"- Status: ok\n- Unplaced messaging spans without a destination: 0\n"
	if got := report.Markdown(report.Report{Status: report.StatusOK}); got != want {
		t.Errorf("Markdown of a report without destinations =\n%s\nwant\n%s", got, want)
	}
}

func many(n int) report.Report {
	r := report.Report{Status: report.StatusOK, Input: report.Input{Sampled: true, UnparsedLines: 9}}
	for i := 0; i < n; i++ {
		r.Destinations = append(r.Destinations, report.Destination{
			System: "kafka", Destination: fmt.Sprintf("topic-%02d", i), Consumed: 30,
			Classes: report.Classes{Connected: 30}, OrphanPct: ptr(0),
		})
	}
	return r
}

func row(i int) string {
	return fmt.Sprintf("| kafka | topic-%02d | 30 | 30 | 0 | 0 | 0.0 | - |", i)
}

func TestMarkdownFoldsFurtherDestinations(t *testing.T) {
	if report.MaxVisibleRows != 20 {
		t.Fatalf("MaxVisibleRows = %d", report.MaxVisibleRows)
	}
	got := report.Markdown(many(40))
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	open := -1
	for i, l := range lines {
		if l == "<details>" {
			if open >= 0 {
				t.Fatal("more than one <details> line")
			}
			open = i
		}
	}
	if open < 0 {
		t.Fatalf("40 destinations: no <details> line:\n%s", got)
	}
	if open > 30 {
		t.Errorf("%d lines are visible before <details>; at most 30", open)
	}
	visible, folded := lines[:open], lines[open:]
	for i := 0; i < 20; i++ {
		if visible[4+i] != row(i) {
			t.Errorf("visible row %d = %q; want %q", i, visible[4+i], row(i))
		}
	}
	if strings.Contains(strings.Join(visible, "\n"), "topic-20") {
		t.Error("destination 21 is visible; it belongs in the folded block")
	}
	wantFolded := []string{"<details>", "<summary>More destinations (20)</summary>", "", header, separator}
	for i := 20; i < 40; i++ {
		wantFolded = append(wantFolded, row(i))
	}
	wantFolded = append(wantFolded, "", "</details>")
	if strings.Join(folded, "\n") != strings.Join(wantFolded, "\n") {
		t.Errorf("folded block =\n%s\nwant\n%s", strings.Join(folded, "\n"), strings.Join(wantFolded, "\n"))
	}
	if visible[len(visible)-1] != "" || visible[len(visible)-2] != warning {
		t.Errorf("the visible part ends with the list and one empty line, got %q, %q", visible[len(visible)-2], visible[len(visible)-1])
	}
	if !strings.HasSuffix(got, "</details>\n") || strings.Count(got, "</details>") != 1 {
		t.Error("the folded block is last and closed once")
	}
}

func TestMarkdownFoldBoundary(t *testing.T) {
	if got := report.Markdown(many(20)); strings.Contains(got, "<details>") || !strings.Contains(got, row(19)) {
		t.Errorf("20 destinations are all visible, with no folded block:\n%s", got)
	}
	got := report.Markdown(many(21))
	if !strings.Contains(got, "<summary>More destinations (1)</summary>\n\n"+header+"\n"+separator+"\n"+row(20)+"\n\n</details>\n") {
		t.Errorf("21 destinations fold exactly one:\n%s", got)
	}
}

func TestEscapeMarkdown(t *testing.T) {
	cases := []struct{ in, want string }{
		{"orders", "orders"},
		{"orders-dlq.fifo", "orders-dlq.fifo"},
		{"<b>x", "&lt;b&gt;x"},
		{"a&b", "a&amp;b"},
		{"&lt;", "&amp;lt;"},
		{"a|b", `a\|b`},
		{`a\b`, `a\\b`},
		{"`code`", "\\`code\\`"},
		{"x_y*z", `x\_y\*z`},
		{"[link](http://example.org)", `\[link\](http://example.org)`},
		{"~~gone~~", `\~\~gone\~\~`},
		{"@team", "&#64;team"},
		{"line one\nline two", "line one line two"},
		{"tab\there\r\n", "tab here  "},
		{"bell\x07 del\x7f nul\x00", "bell  del  nul "},
		{"<img src=x onerror=alert(1)>", "&lt;img src=x onerror=alert(1)&gt;"},
		{"", ""},
		{"héllo wörld ✓", "héllo wörld ✓"},
		{"bad\xffbyte", "bad�byte"},
		{strings.Repeat("a", 80), strings.Repeat("a", 80)},
		{strings.Repeat("a", 81), strings.Repeat("a", 79) + "…"},
		{strings.Repeat("é", 200), strings.Repeat("é", 79) + "…"},
		{strings.Repeat("<", 81), strings.Repeat("&lt;", 79) + "…"},
	}
	for _, c := range cases {
		if got := report.EscapeMarkdown(c.in); got != c.want {
			t.Errorf("EscapeMarkdown(%q) = %q; want %q", c.in, got, c.want)
		}
	}
}

func TestMarkdownEscapesDestinationNames(t *testing.T) {
	r := small()
	r.Destinations[1].Destination = "<b>x"
	r.Destinations[2].Destination = "a|b\n@team"
	got := report.Markdown(r)
	if !strings.Contains(got, "| aws_sqs | &lt;b&gt;x | 0 |") || strings.Contains(got, "<b>") {
		t.Errorf("the destination <b>x must appear escaped, and never raw:\n%s", got)
	}
	if !strings.Contains(got, `| kafka | a\|b &#64;team | 5 |`) {
		t.Errorf("a name with |, a line break and @ must stay one cell:\n%s", got)
	}
	for i, l := range strings.Split(got, "\n") {
		if strings.HasPrefix(l, "| ") && strings.Count(strings.ReplaceAll(l, `\|`, ""), "|") != 9 {
			t.Errorf("line %d does not have 8 cells: %q", i, l)
		}
	}
}

func TestMarkdownIsDeterministic(t *testing.T) {
	r := many(25)
	if report.Markdown(r) != report.Markdown(r) {
		t.Error("two calls gave different text")
	}
}
