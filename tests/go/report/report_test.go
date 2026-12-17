// Black-box tests of internal/report: Build, JSON and Table (bead B10).
package report_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/tripleWhammy/tracegap/internal/classify"
	"github.com/tripleWhammy/tracegap/internal/hop"
	"github.com/tripleWhammy/tracegap/internal/report"
	"github.com/tripleWhammy/tracegap/internal/stats"
	"github.com/tripleWhammy/tracegap/tests/go/kit"
)

func ptr(f float64) *float64 { return &f }

func breaks(n int) []classify.Break {
	var out []classify.Break
	for i := 1; i <= n; i++ {
		out = append(out, classify.Break{
			System: "aws_sqs", Destination: "orders", MessageID: fmt.Sprintf("m-%d", i),
			ProducerTraceID: kit.T(1000 + i), ProducerSpanID: kit.S(1000 + i),
			ConsumerTraceID: kit.T(i), ConsumerSpanID: kit.S(i),
		})
	}
	return out
}

// summary is a hand-built stats.Summary: one destination over the limit with 25 confirmed breaks,
// one named unknown with producers only, one suppressed.
func summary() stats.Summary {
	return stats.Summary{Destinations: []stats.Destination{
		{
			System: "aws_sqs", Name: "orders", Produced: 1000, Consumed: 998, Polls: 3,
			Connected: 1, Linked: 2, LinkedUnseen: 3, Orphan: 988, Internal: 4,
			OrphanPct: ptr(99.4), OverLimit: true,
			ProduceSDKs: []string{"go otelaws"}, ConsumeSDKs: []string{"go otelaws", "python botocore"},
			Breaks: breaks(25), Causes: []string{"producer-headers-only", "receive-without-process"},
		},
		{System: "aws_sqs", Name: hop.Unknown, Produced: 12},
		{System: "kafka", Name: "clicks", Consumed: 5, Orphan: 5, Suppressed: true, ConsumeSDKs: []string{"java x"}, Causes: []string{}},
	}}
}

func input() report.Input {
	return report.Input{Files: 2, Spans: 18234, DuplicateSpans: 7, UnparsedLines: 3, Traces: 9120, Sampled: false}
}

func TestBuild(t *testing.T) {
	lim := stats.Limits{MaxOrphanPct: ptr(5), MinConsumers: 20}
	r := report.Build(input(), lim, summary())
	if r.Schema != "tracegap-report/v1" || r.Tool != (report.Tool{Name: "tracegap", Version: "0.1.0"}) {
		t.Errorf("Schema %q, Tool %+v", r.Schema, r.Tool)
	}
	if r.Input != input() {
		t.Errorf("Input = %+v; want it as given", r.Input)
	}
	if r.Limits.MaxOrphanPct == nil || *r.Limits.MaxOrphanPct != 5 || r.Limits.MinConsumers != 20 {
		t.Errorf("Limits = %+v", r.Limits)
	}
	if r.Status != report.StatusOverLimit {
		t.Errorf("Status = %q; want over_limit", r.Status)
	}
	if r.Unplaced.MessagingSpansWithoutDestination != 12 {
		t.Errorf("Unplaced = %+v; want 12", r.Unplaced)
	}
	if len(r.Destinations) != 3 {
		t.Fatalf("%d destinations; want 3", len(r.Destinations))
	}
	d := r.Destinations[0]
	if d.System != "aws_sqs" || d.Destination != "orders" || d.Produced != 1000 || d.Consumed != 998 || d.Polls != 3 {
		t.Errorf("destination 0 = %+v", d)
	}
	if d.Classes != (report.Classes{Connected: 1, Linked: 2, LinkedUnseen: 3, Orphan: 988, Internal: 4}) {
		t.Errorf("Classes = %+v", d.Classes)
	}
	if d.OrphanPct == nil || *d.OrphanPct != 99.4 || !d.OverLimit || d.Suppressed {
		t.Errorf("OrphanPct %v, OverLimit %v, Suppressed %v", d.OrphanPct, d.OverLimit, d.Suppressed)
	}
	if d.ConfirmedBreaks != 25 || len(d.Breaks) != report.MaxBreaksListed || report.MaxBreaksListed != 20 {
		t.Errorf("ConfirmedBreaks %d, %d breaks listed; want 25 counted and the first %d listed", d.ConfirmedBreaks, len(d.Breaks), 20)
	}
	if len(d.Breaks) > 1 {
		want := report.Break{MessageID: "m-2", ProducerTraceID: kit.T(1002), ProducerSpanID: kit.S(1002), ConsumerTraceID: kit.T(2), ConsumerSpanID: kit.S(2)}
		if d.Breaks[1] != want {
			t.Errorf("Breaks[1] = %+v; want %+v", d.Breaks[1], want)
		}
	}
	if !reflect.DeepEqual(d.SDKs, report.SDKs{Produce: []string{"go otelaws"}, Consume: []string{"go otelaws", "python botocore"}}) {
		t.Errorf("SDKs = %+v", d.SDKs)
	}
	if !reflect.DeepEqual(d.Causes, []string{"producer-headers-only", "receive-without-process"}) {
		t.Errorf("Causes = %v", d.Causes)
	}
	u := r.Destinations[1]
	if u.Destination != "unknown" || u.OrphanPct != nil || u.Breaks == nil || u.Causes == nil || u.SDKs.Produce == nil || u.SDKs.Consume == nil {
		t.Errorf("destination 1 = %+v; every list is empty, never nil", u)
	}
	if len(u.Breaks)+len(u.Causes)+len(u.SDKs.Produce)+len(u.SDKs.Consume) != 0 || u.ConfirmedBreaks != 0 {
		t.Errorf("destination 1 has entries in its lists: %+v", u)
	}
	k := r.Destinations[2]
	if k.System != "kafka" || !k.Suppressed || k.OrphanPct != nil || k.OverLimit || k.Classes.Orphan != 5 {
		t.Errorf("destination 2 = %+v", k)
	}
}

func TestBuildStatusAndEmpty(t *testing.T) {
	s := summary()
	s.Destinations[0].OverLimit = false
	if r := report.Build(input(), stats.Limits{MinConsumers: 20}, s); r.Status != report.StatusOK || r.Limits.MaxOrphanPct != nil {
		t.Errorf("no destination over the limit: Status %q, limit %v; want ok, nil", r.Status, r.Limits.MaxOrphanPct)
	}
	r := report.Build(report.Input{}, stats.Limits{}, stats.Summary{})
	if r.Status != report.StatusOK || r.Destinations == nil || len(r.Destinations) != 0 || r.Schema != report.Schema {
		t.Errorf("empty summary: %+v; want status ok and an empty, non-nil destination list", r)
	}
}

func TestJSON(t *testing.T) {
	r := report.Build(input(), stats.Limits{MaxOrphanPct: ptr(5), MinConsumers: 20}, summary())
	out, err := report.JSON(r)
	if err != nil {
		t.Fatalf("JSON: %v", err)
	}
	text := string(out)
	if !strings.HasPrefix(text, "{\n  \"schema\": \"tracegap-report/v1\",\n  \"tool\": {\n    \"name\": \"tracegap\",") {
		t.Errorf("JSON does not start with the schema and tool, indented by two spaces:\n%.120s", text)
	}
	if !strings.HasSuffix(text, "\n}\n") || strings.HasSuffix(text, "\n\n") {
		t.Errorf("JSON must end with exactly one newline: %q", text[max(0, len(text)-12):])
	}
	pos := -1
	for _, key := range []string{`"schema"`, `"tool"`, `"input"`, `"limits"`, `"destinations"`, `"unplaced"`, `"status"`} {
		p := strings.Index(text, "\n  "+key+":")
		if p <= pos {
			t.Errorf("top-level key %s is missing or out of order", key)
		}
		pos = p
	}
	var back report.Report
	if err := json.Unmarshal(out, &back); err != nil {
		t.Fatalf("the JSON does not decode: %v", err)
	}
	if !reflect.DeepEqual(back, r) {
		t.Errorf("decoding the JSON gives a different report:\n got %+v\nwant %+v", back, r)
	}
	again, _ := report.JSON(r)
	if !bytes.Equal(out, again) {
		t.Error("two calls gave different bytes")
	}
	var loose map[string]any
	_ = json.Unmarshal(out, &loose)
	dests := loose["destinations"].([]any)
	if v, ok := dests[1].(map[string]any)["orphan_pct"]; !ok || v != nil {
		t.Errorf("orphan_pct of a destination without a rate = %v, present %v; want null", v, ok)
	}
	if v := dests[0].(map[string]any)["orphan_pct"]; v != 99.4 {
		t.Errorf("orphan_pct = %v; want 99.4", v)
	}
	if v := loose["limits"].(map[string]any)["max_orphan_pct"]; v != 5.0 {
		t.Errorf("limits.max_orphan_pct = %v; want 5", v)
	}
}

func TestJSONNeverWritesNullLists(t *testing.T) {
	// A report built by hand, with nil lists everywhere.
	r := report.Report{Schema: report.Schema, Status: report.StatusOK, Destinations: []report.Destination{{System: "kafka", Destination: "t"}}}
	out, err := report.JSON(r)
	if err != nil {
		t.Fatalf("JSON: %v", err)
	}
	var loose map[string]any
	if err := json.Unmarshal(out, &loose); err != nil {
		t.Fatalf("the JSON does not decode: %v", err)
	}
	d := loose["destinations"].([]any)[0].(map[string]any)
	sdks, _ := d["sdks"].(map[string]any)
	for name, v := range map[string]any{"breaks": d["breaks"], "causes": d["causes"], "sdks.produce": sdks["produce"], "sdks.consume": sdks["consume"]} {
		if list, ok := v.([]any); !ok || len(list) != 0 {
			t.Errorf("%s = %v; want [] (a nil list is written as an empty one)", name, v)
		}
	}
	if v, ok := loose["limits"].(map[string]any)["max_orphan_pct"]; !ok || v != nil {
		t.Errorf("limits.max_orphan_pct = %v, present %v; want null", v, ok)
	}
	out, err = report.JSON(report.Report{})
	if err != nil || !strings.Contains(string(out), "\"destinations\": []") {
		t.Errorf("JSON of the zero report must write \"destinations\": [] (err %v):\n%s", err, out)
	}
}

func lines(s string) []string { return strings.Split(strings.TrimSuffix(s, "\n"), "\n") }

func lineWithPrefix(t *testing.T, all []string, prefix string) string {
	t.Helper()
	for _, l := range all {
		if strings.HasPrefix(l, prefix) {
			return l
		}
	}
	t.Errorf("no line begins %q in:\n%s", prefix, strings.Join(all, "\n"))
	return ""
}

func TestTable(t *testing.T) {
	r := report.Build(input(), stats.Limits{MaxOrphanPct: ptr(5), MinConsumers: 20}, summary())
	out := report.Table(r)
	if !strings.HasSuffix(out, "\n") || strings.HasSuffix(out, "\n\n") {
		t.Errorf("Table must end with exactly one newline")
	}
	all := lines(out)
	if len(all) < 5 {
		t.Fatalf("Table has %d lines:\n%s", len(all), out)
	}
	header := "SYSTEM DESTINATION PRODUCED CONSUMED POLLS CONNECTED LINKED UNSEEN ORPHAN INTERNAL ORPHAN% BREAKS CAUSES"
	if got := strings.Join(strings.Fields(all[0]), " "); got != header {
		t.Errorf("header = %q; want %q", got, header)
	}
	rows := []string{
		"aws_sqs orders 1000 998 3 1 2 3 988 4 99.4 25 producer-headers-only,receive-without-process",
		"aws_sqs unknown 12 0 0 0 0 0 0 0 - 0 -",
		"kafka clicks 0 5 0 0 0 0 5 0 suppressed 0 -",
	}
	for i, want := range rows {
		if got := strings.Join(strings.Fields(all[1+i]), " "); got != want {
			t.Errorf("row %d = %q; want %q", i, got, want)
		}
	}
	for i, l := range all[:4] {
		if strings.Contains(l, "\t") || !strings.Contains(strings.TrimSpace(l), "  ") {
			t.Errorf("line %d: cells are separated by two or more spaces, never tabs: %q", i, l)
		}
	}
	if all[4] != "" {
		t.Errorf("the line after the last row must be empty, got %q", all[4])
	}
	footer := all[5:]
	if got := lineWithPrefix(t, footer, "unplaced:"); got != "unplaced: 12 messaging spans without a destination" {
		t.Errorf("unplaced line = %q", got)
	}
	if got := lineWithPrefix(t, footer, "unparsed lines:"); got != "unparsed lines: 3" {
		t.Errorf("unparsed line = %q", got)
	}
	if got := lineWithPrefix(t, footer, "duplicate spans:"); got != "duplicate spans: 7" {
		t.Errorf("duplicate line = %q", got)
	}
	if last := all[len(all)-1]; last != "status: over_limit" {
		t.Errorf("the last line = %q; want \"status: over_limit\"", last)
	}
	for _, l := range footer {
		if strings.HasPrefix(l, "warning:") {
			t.Errorf("no warning for an input that is not sampled: %q", l)
		}
	}
	if again := report.Table(r); again != out {
		t.Error("two calls gave different text")
	}
}

func TestTableSampledOmitsProduced(t *testing.T) {
	in := input()
	in.Sampled, in.UnparsedLines, in.DuplicateSpans = true, 0, 0
	s := summary()
	s.Destinations[0].OverLimit = false
	all := lines(report.Table(report.Build(in, stats.Limits{MinConsumers: 20}, s)))
	header := "SYSTEM DESTINATION CONSUMED POLLS CONNECTED LINKED UNSEEN ORPHAN INTERNAL ORPHAN% BREAKS CAUSES"
	if got := strings.Join(strings.Fields(all[0]), " "); got != header {
		t.Errorf("header of a sampled report = %q; want %q (no PRODUCED)", got, header)
	}
	if got, want := strings.Join(strings.Fields(all[1]), " "), "aws_sqs orders 998 3 1 2 3 988 4 99.4 25 producer-headers-only,receive-without-process"; got != want {
		t.Errorf("row 0 = %q; want %q", got, want)
	}
	footer := all[5:]
	if w := lineWithPrefix(t, footer, "warning:"); !strings.Contains(w, "sampled") {
		t.Errorf("warning line = %q; it must say the input is sampled", w)
	}
	for _, l := range footer {
		if strings.HasPrefix(l, "unparsed lines:") || strings.HasPrefix(l, "duplicate spans:") {
			t.Errorf("a count of 0 gets no line: %q", l)
		}
	}
	if last := all[len(all)-1]; last != "status: ok" {
		t.Errorf("the last line = %q; want \"status: ok\"", last)
	}
}

func TestTableNamesAndEmptyReport(t *testing.T) {
	s := stats.Summary{Destinations: []stats.Destination{
		{System: "kafka", Name: "my topic\twith\nspace\x07s", Consumed: 1, Connected: 1, OrphanPct: ptr(0)},
	}}
	all := lines(report.Table(report.Build(report.Input{}, stats.Limits{}, s)))
	if got, want := strings.Join(strings.Fields(all[1]), " "), "kafka my_topic_with_space_s 0 1 0 1 0 0 0 0 0.0 0 -"; got != want {
		t.Errorf("row = %q; want %q (white space and control characters in a name become _)", got, want)
	}
	empty := lines(report.Table(report.Build(report.Input{}, stats.Limits{}, stats.Summary{})))
	if len(empty) < 4 || !strings.HasPrefix(empty[0], "SYSTEM") || empty[1] != "" {
		t.Fatalf("a report without destinations is the header, an empty line and the footer:\n%s", strings.Join(empty, "\n"))
	}
	if empty[len(empty)-1] != "status: ok" || lineWithPrefix(t, empty, "unplaced:") != "unplaced: 0 messaging spans without a destination" {
		t.Errorf("footer of the empty report:\n%s", strings.Join(empty, "\n"))
	}
}

// TestSampleReportFile writes the JSON of the sample report to the file named by the environment
// variable TRACEGAP_SAMPLE_REPORT, for the schema test in tests/test_o12_b10_report.py.
func TestSampleReportFile(t *testing.T) {
	path := os.Getenv("TRACEGAP_SAMPLE_REPORT")
	if path == "" {
		t.Skip("TRACEGAP_SAMPLE_REPORT is not set")
	}
	out, err := report.JSON(report.Build(input(), stats.Limits{MaxOrphanPct: ptr(5), MinConsumers: 20}, summary()))
	if err != nil {
		t.Fatalf("JSON: %v", err)
	}
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
}
