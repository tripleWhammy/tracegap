// Black-box tests of the scan subcommand, through cli.Main (bead B12).
package scan_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tripleWhammy/tracegap/internal/cli"
	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/internal/report"
	"github.com/tripleWhammy/tracegap/tests/go/kit"
)

func scan(stdin string, args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = cli.Main(append([]string{"scan"}, args...), strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

func write(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func decode(t *testing.T, stdout string) report.Report {
	t.Helper()
	var r report.Report
	dec := json.NewDecoder(strings.NewReader(stdout))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		t.Fatalf("stdout is not a tracegap-report/v1 document: %v\n%.300s", err, stdout)
	}
	return r
}

func dest(t *testing.T, r report.Report, system, name string) report.Destination {
	t.Helper()
	for _, d := range r.Destinations {
		if d.System == system && d.Destination == name {
			return d
		}
	}
	t.Fatalf("no destination %s/%s in %+v", system, name, r.Destinations)
	return report.Destination{}
}

func produce(trace, span, parent int, system, name string, opts ...kit.Opt) otlp.Span {
	base := []kit.Opt{kit.Attr("messaging.system", system), kit.Attr("messaging.destination.name", name), kit.Lang("python"), kit.Scope("example.instrumentation")}
	return kit.Span(trace, span, parent, otlp.KindProducer, append(base, opts...)...)
}

func consume(trace, span, parent int, system, name string, opts ...kit.Opt) otlp.Span {
	base := []kit.Opt{kit.Attr("messaging.system", system), kit.Attr("messaging.destination.name", name), kit.Lang("python"), kit.Scope("example.instrumentation")}
	return kit.Span(trace, span, parent, otlp.KindConsumer, append(base, opts...)...)
}

// connected is one trace with a producer and the consumer under it.
func connected(trace int, system, name string) []otlp.Span {
	return []otlp.Span{produce(trace, 10*trace+1, 0, system, name), consume(trace, 10*trace+2, 10*trace+1, system, name)}
}

// broken is a producer in one trace and a root consumer in the next.
func broken(trace int, system, name string) []otlp.Span {
	return []otlp.Span{produce(trace, 10*trace+1, 0, system, name), consume(trace+1, 10*trace+2, 0, system, name)}
}

func TestScanConnectedPair(t *testing.T) {
	f := write(t, "f.json", kit.Lines(connected(1, "aws_sqs", "orders")...))
	code, stdout, stderr := scan("", f, "--format", "json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q; want 0 and a silent stderr for a clean input", code, stderr)
	}
	r := decode(t, stdout)
	if r.Schema != report.Schema || r.Tool != (report.Tool{Name: "tracegap", Version: "0.1.0"}) || r.Status != report.StatusOK {
		t.Errorf("schema %q, tool %+v, status %q", r.Schema, r.Tool, r.Status)
	}
	if r.Input != (report.Input{Files: 1, Spans: 2, Traces: 1}) {
		t.Errorf("input = %+v", r.Input)
	}
	if r.Limits.MaxOrphanPct != nil || r.Limits.MinConsumers != 20 {
		t.Errorf("limits = %+v; want no limit and the default minimum of 20", r.Limits)
	}
	if len(r.Destinations) != 1 {
		t.Fatalf("%d destinations; want 1", len(r.Destinations))
	}
	d := dest(t, r, "aws_sqs", "orders")
	if d.Produced != 1 || d.Consumed != 1 || d.Classes != (report.Classes{Connected: 1}) {
		t.Errorf("destination = %+v", d)
	}
	if !d.Suppressed || d.OrphanPct != nil || d.OverLimit {
		t.Errorf("one consumer is below the default minimum: suppressed %v, orphan_pct %v", d.Suppressed, d.OrphanPct)
	}
	if len(d.SDKs.Produce) != 1 || d.SDKs.Produce[0] != "python example.instrumentation" || len(d.Causes) != 0 {
		t.Errorf("sdks %+v, causes %v", d.SDKs, d.Causes)
	}
	if !strings.HasSuffix(stdout, "\n}\n") {
		t.Error("the JSON report ends with one newline")
	}
}

func TestFlagsAndFilesInAnyOrder(t *testing.T) {
	f := write(t, "f.json", kit.Lines(broken(1, "kafka", "clicks")...))
	_, want, _ := scan("", f, "--format", "json", "--min-consumers", "1")
	for _, args := range [][]string{
		{"--format", "json", "--min-consumers", "1", f},
		{"--format=json", f, "--min-consumers=1"},
		{"--min-consumers", "1", "--format", "json", "--", f},
		{"--format", "table", "--format", "json", "--min-consumers", "7", f, "--min-consumers", "1"},
	} {
		code, stdout, stderr := scan("", args...)
		if code != 0 || stdout != want {
			t.Errorf("%v: exit %d, stderr %q; want the same report as with the flags after the file", args[:len(args)-1], code, stderr)
		}
	}
	if r := decode(t, want); r.Limits.MinConsumers != 1 || dest(t, r, "kafka", "clicks").Classes.Orphan != 1 {
		t.Errorf("report = %+v", r)
	}
}

func TestFormats(t *testing.T) {
	f := write(t, "f.json", kit.Lines(connected(1, "aws_sqs", "orders")...))
	_, table, _ := scan("", f)
	if !strings.HasPrefix(table, "SYSTEM") || !strings.HasSuffix(table, "status: ok\n") {
		t.Errorf("the default format is the table:\n%s", table)
	}
	if _, out, _ := scan("", f, "--format", "table"); out != table {
		t.Error("--format table is the default")
	}
	if code, md, _ := scan("", f, "--format", "md"); code != 0 || !strings.HasPrefix(md, "### tracegap report\n") || !strings.Contains(md, "| aws_sqs | orders | 1 | 1 | 0 | 0 |") {
		t.Errorf("--format md (exit %d):\n%s", code, md)
	}
	if code, js, _ := scan("", f, "--format", "json"); code != 0 || !strings.HasPrefix(js, "{\n  \"schema\": \"tracegap-report/v1\"") {
		t.Errorf("--format json (exit %d):\n%.80s", code, js)
	}
}

func TestBadUsage(t *testing.T) {
	f := write(t, "f.json", kit.Lines(connected(1, "aws_sqs", "orders")...))
	cases := [][]string{
		{},
		{"--format", "json"},
		{"--format", "xml", f},
		{f, "--format"},
		{"--max-orphan-pct", "abc", f},
		{"--max-orphan-pct", "-1", f},
		{"--max-orphan-pct", "100.5", f},
		{"--max-orphan-pct", "NaN", f},
		{"--max-orphan-pct", "Inf", f},
		{"--max-orphan-pct", "", f},
		{"--min-consumers", "-1", f},
		{"--min-consumers", "2.5", f},
		{"--min-consumers", "many", f},
		{"--system", "rabbitmq", f},
		{"--system", "aws_sqs,,kafka", f},
		{"--system", "", f},
		{"--destination", "[a-", f},
		{"--frobnicate", f},
		{"-", "-"},
		{f, "--out"},
		{f, "--allow-sampled=maybe"},
	}
	for _, args := range cases {
		code, stdout, stderr := scan(kit.Lines(connected(2, "aws_sqs", "orders")...), args...)
		if code != 2 || stdout != "" || stderr == "" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want 2, nothing on stdout, a message on stderr", args, code, stdout, stderr)
		}
	}
	for _, args := range [][]string{{"--max-orphan-pct", "0", f}, {"--max-orphan-pct", "100", f}, {"--max-orphan-pct", "2.5", f}, {"--min-consumers", "0", f}, {"--system", "aws_sqs,kafka,aws_sns,aws_kinesis,aws_eventbridge", f}, {"--destination", "*", f}} {
		if code, _, stderr := scan("", args...); code != 0 {
			t.Errorf("%v: exit %d, stderr %q; want 0", args[:2], code, stderr)
		}
	}
}

func TestUnreadableInputAndNoSpans(t *testing.T) {
	good := write(t, "good.json", kit.Lines(connected(1, "aws_sqs", "orders")...))
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.json")
	empty := write(t, "empty.json", "")
	blank := write(t, "blank.json", "\n  \n")
	garbage := write(t, "garbage.json", "not json\nstill not json\n")
	noSpans := write(t, "nospans.json", `{"resourceSpans":[]}`+"\n")
	for name, p := range map[string]string{"a missing file": missing, "a directory": dir, "an empty file": empty, "a blank file": blank, "a file of garbage": garbage, "a document without spans": noSpans} {
		for _, args := range [][]string{{p}, {good, p}, {p, good, "--format", "json"}} {
			code, stdout, stderr := scan("", args...)
			if code != 2 || stdout != "" {
				t.Errorf("%s: exit %d, stdout %q; want 2 and nothing on stdout", name, code, stdout)
			}
			if !strings.Contains(stderr, p) {
				t.Errorf("%s: stderr %q; it names the input %s", name, stderr, p)
			}
		}
	}
	if code, stdout, stderr := scan("", "-"); code != 2 || stdout != "" || stderr == "" {
		t.Errorf("an empty standard input: exit %d, stdout %q, stderr %q; want 2", code, stdout, stderr)
	}
}

func TestStandardInput(t *testing.T) {
	in := kit.Lines(connected(1, "aws_sqs", "orders")...)
	code, stdout, stderr := scan(in, "-", "--format", "json")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if r := decode(t, stdout); r.Input.Files != 1 || r.Input.Spans != 2 || dest(t, r, "aws_sqs", "orders").Classes.Connected != 1 {
		t.Errorf("report from standard input = %+v", r)
	}
	f := write(t, "f.json", kit.Lines(connected(2, "kafka", "clicks")...))
	code, stdout, _ = scan(in, f, "-", "--format", "json")
	if r := decode(t, stdout); code != 0 || r.Input.Files != 2 || r.Input.Spans != 4 || len(r.Destinations) != 2 {
		t.Errorf("a file and standard input: exit %d, report %+v", code, r)
	}
}

func TestSeveralFilesAndDuplicates(t *testing.T) {
	// The producer is in one file and the consumer under it in another: files are one input.
	pair := connected(1, "aws_sqs", "orders")
	a := write(t, "a.json", kit.Lines(pair[0]))
	b := write(t, "b.json", kit.Lines(pair[1]))
	code, stdout, _ := scan("", b, a, "--format", "json")
	r := decode(t, stdout)
	if code != 0 || r.Input.Files != 2 || r.Input.Spans != 2 || r.Input.Traces != 1 || dest(t, r, "aws_sqs", "orders").Classes.Connected != 1 {
		t.Errorf("two files: exit %d, report %+v", code, r)
	}
	// The same file twice, as after a re-run that appended its export again: nothing is counted twice.
	_, once, _ := scan("", a, b, "--format", "json")
	code, twice, _ := scan("", a, b, a, b, "--format", "json")
	r1, r2 := decode(t, once), decode(t, twice)
	if code != 0 || r2.Input.Files != 4 || r2.Input.Spans != 2 || r2.Input.DuplicateSpans != 2 || r1.Input.DuplicateSpans != 0 {
		t.Errorf("the same files twice: exit %d, input %+v", code, r2.Input)
	}
	if d1, d2 := dest(t, r1, "aws_sqs", "orders"), dest(t, r2, "aws_sqs", "orders"); d1.Produced != d2.Produced || d1.Consumed != d2.Consumed || d1.Classes != d2.Classes {
		t.Errorf("duplicates changed the counts: %+v and %+v", d1, d2)
	}
}

func TestUnparsedLinesAreCountedAndTheScanContinues(t *testing.T) {
	pair := connected(1, "aws_sqs", "orders")
	f := write(t, "f.json", kit.Lines(pair[0])+"this line is not JSON\n"+kit.Lines(pair[1]))
	code, stdout, _ := scan("", f, "--format", "json", "--min-consumers", "1", "--max-orphan-pct", "5")
	r := decode(t, stdout)
	if code != 0 || r.Input.UnparsedLines != 1 || r.Input.Spans != 2 || r.Status != report.StatusOK {
		t.Errorf("exit %d, input %+v, status %q; want exit 0, one unparsed line and both spans", code, r.Input, r.Status)
	}
	g := write(t, "g.json", "garbage\n"+kit.Lines(broken(1, "aws_sqs", "orders")...)+"{\"resourceSpans\":[{\"scopeSp")
	code, stdout, _ = scan("", g, "--format", "json", "--min-consumers", "1", "--max-orphan-pct", "5")
	if r := decode(t, stdout); code != 1 || r.Input.UnparsedLines != 2 {
		t.Errorf("unparsed lines and an orphan: exit %d, unparsed %d; the exit code reflects the limit only", code, r.Input.UnparsedLines)
	}
	_, table, _ := scan("", f)
	if !strings.Contains(table, "\nunparsed lines: 1\n") {
		t.Errorf("the table reports the unparsed line:\n%s", table)
	}
}

func TestLimitAndExitCode(t *testing.T) {
	f := write(t, "f.json", kit.Lines(broken(1, "aws_sqs", "orders")...))
	code, stdout, stderr := scan("", f, "--format", "json", "--min-consumers", "1", "--max-orphan-pct", "5")
	r := decode(t, stdout)
	d := dest(t, r, "aws_sqs", "orders")
	if code != 1 || r.Status != report.StatusOverLimit || !d.OverLimit || d.OrphanPct == nil || *d.OrphanPct != 100 || d.Classes.Orphan != 1 {
		t.Errorf("an orphan over the limit: exit %d, status %q, destination %+v, stderr %q", code, r.Status, d, stderr)
	}
	if r.Limits.MaxOrphanPct == nil || *r.Limits.MaxOrphanPct != 5 || r.Limits.MinConsumers != 1 {
		t.Errorf("limits = %+v", r.Limits)
	}
	for _, args := range [][]string{
		{"--min-consumers", "1"},                            // no limit given
		{"--min-consumers", "1", "--max-orphan-pct", "100"}, // nothing is over 100
		{"--max-orphan-pct", "5"},                           // suppressed by the default minimum
	} {
		code, stdout, _ := scan("", append([]string{f, "--format", "json"}, args...)...)
		if r := decode(t, stdout); code != 0 || r.Status != report.StatusOK {
			t.Errorf("%v: exit %d, status %q; want 0 and ok", args, code, r.Status)
		}
	}
	// Every format gives the same exit code.
	for _, format := range []string{"table", "md"} {
		if code, out, _ := scan("", f, "--format", format, "--min-consumers", "1", "--max-orphan-pct", "5"); code != 1 || !strings.Contains(out, "over_limit") {
			t.Errorf("--format %s: exit %d; want 1 and the status in the output", format, code)
		}
	}
}

func TestOutFile(t *testing.T) {
	f := write(t, "f.json", kit.Lines(broken(1, "aws_sqs", "orders")...))
	args := []string{f, "--format", "json", "--min-consumers", "1", "--max-orphan-pct", "5"}
	_, want, _ := scan("", args...)
	dir := t.TempDir()
	out := filepath.Join(dir, "report.json")
	if err := os.WriteFile(out, []byte("an older report"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, stdout, _ := scan("", append(args, "--out", out)...)
	got, _ := os.ReadFile(out)
	if code != 1 || stdout != "" || string(got) != want {
		t.Errorf("--out: exit %d, stdout %q; want exit 1 (over the limit), nothing on stdout and the report in the file", code, stdout)
	}
	// A run that fails leaves the file as it was, and no other file behind.
	for _, bad := range [][]string{
		{filepath.Join(dir, "missing.json"), "--out", out},
		{f, "--format", "xml", "--out", out},
		{write(t, "sampled.json", kit.Lines(produce(1, 1, 0, "kafka", "t", kit.TraceState("ot=th:8")))), "--out", out},
	} {
		if code, stdout, _ := scan("", bad...); code != 2 || stdout != "" {
			t.Errorf("%v: exit %d, stdout %q; want 2", bad, code, stdout)
		}
		if after, _ := os.ReadFile(out); string(after) != want {
			t.Errorf("%v: a failed run changed the --out file", bad)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "report.json" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("the directory of --out holds %v; want only report.json (no temporary file left)", names)
	}
	if code, stdout, stderr := scan("", f, "--out", filepath.Join(dir, "no", "such", "dir", "r.json")); code != 2 || stdout != "" || stderr == "" {
		t.Errorf("--out in a directory that does not exist: exit %d, stdout %q, stderr %q; want 2", code, stdout, stderr)
	}
	// A new file gets the table by default.
	fresh := filepath.Join(dir, "fresh.txt")
	if code, _, _ := scan("", f, "--out", fresh); code != 0 {
		t.Errorf("--out to a new file: exit %d", code)
	}
	if text, _ := os.ReadFile(fresh); !strings.HasPrefix(string(text), "SYSTEM") {
		t.Errorf("--out without --format writes the table, got %.40q", text)
	}
}

func TestSampledInput(t *testing.T) {
	spans := connected(1, "aws_sqs", "orders")
	spans[0].TraceState = "ot=th:8"
	f := write(t, "f.json", kit.Lines(spans...))
	code, stdout, stderr := scan("", f, "--format", "json")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "--allow-sampled") || !strings.Contains(stderr, "sampled") {
		t.Errorf("a sampled input: exit %d, stdout %q, stderr %q; want 2 and a message that names --allow-sampled", code, stdout, stderr)
	}
	code, stdout, _ = scan("", f, "--format", "json", "--allow-sampled")
	if r := decode(t, stdout); code != 0 || !r.Input.Sampled || dest(t, r, "aws_sqs", "orders").Produced != 1 {
		t.Errorf("with --allow-sampled: exit %d, report %+v; want 0, sampled true, and produced still in the JSON", code, r)
	}
	code, table, _ := scan("", "--allow-sampled", f)
	first := strings.SplitN(table, "\n", 2)[0]
	if code != 0 || strings.Contains(first, "PRODUCED") || !strings.Contains(first, "CONSUMED") || !strings.Contains(table, "\nwarning:") {
		t.Errorf("the table of a sampled input has no PRODUCED column and a warning line (exit %d):\n%s", code, table)
	}
	code, md, _ := scan("", f, "--allow-sampled", "--format", "md")
	if code != 0 || !strings.Contains(md, "\n- Warning: the input is sampled") {
		t.Errorf("the Markdown of a sampled input carries the warning (exit %d):\n%s", code, md)
	}
	// The limit still decides the exit code.
	g := write(t, "g.json", kit.Lines(append(broken(1, "aws_sqs", "orders"), produce(5, 55, 0, "kafka", "t", kit.TraceState("ot=th:c")))...))
	if code, _, _ := scan("", g, "--allow-sampled", "--min-consumers", "1", "--max-orphan-pct", "5"); code != 1 {
		t.Errorf("sampled and over the limit with --allow-sampled: exit %d; want 1", code)
	}
	// A clean input is not sampled, with or without the flag.
	h := write(t, "h.json", kit.Lines(connected(1, "aws_sqs", "orders")...))
	code, stdout, _ = scan("", h, "--format", "json", "--allow-sampled")
	if r := decode(t, stdout); code != 0 || r.Input.Sampled {
		t.Errorf("a clean input with --allow-sampled: exit %d, sampled %v", code, r.Input.Sampled)
	}
}

func TestSystemAndDestinationFilters(t *testing.T) {
	var spans []otlp.Span
	spans = append(spans, broken(1, "aws_sqs", "orders")...)
	spans = append(spans, connected(3, "aws_sqs", "payments")...)
	spans = append(spans, connected(4, "kafka", "clicks")...)
	spans = append(spans, produce(5, 51, 0, "aws_sns", "order-events"))
	f := write(t, "f.json", kit.Lines(spans...))
	names := func(args ...string) (int, string, report.Report) {
		code, stdout, stderr := scan("", append([]string{f, "--format", "json", "--min-consumers", "1", "--max-orphan-pct", "5"}, args...)...)
		if code == 2 {
			t.Fatalf("%v: exit 2: %s", args, stderr)
		}
		r := decode(t, stdout)
		var out []string
		for _, d := range r.Destinations {
			out = append(out, d.System+"/"+d.Destination)
		}
		return code, strings.Join(out, " "), r
	}
	cases := []struct {
		args []string
		want string
		code int
	}{
		{nil, "aws_sns/order-events aws_sqs/orders aws_sqs/payments kafka/clicks", 1},
		{[]string{"--system", "kafka"}, "kafka/clicks", 0},
		{[]string{"--system", "kafka,aws_sqs"}, "aws_sqs/orders aws_sqs/payments kafka/clicks", 1},
		{[]string{"--destination", "ord*"}, "aws_sns/order-events aws_sqs/orders", 1},
		{[]string{"--destination", "p*", "--system", "aws_sqs"}, "aws_sqs/payments", 0},
		{[]string{"--destination", "nothing-matches"}, "", 0},
	}
	for _, c := range cases {
		code, got, r := names(c.args...)
		if got != c.want || code != c.code {
			t.Errorf("%v: destinations %q, exit %d; want %q, %d", c.args, got, code, c.want, c.code)
		}
		if (r.Status == report.StatusOverLimit) != (c.code == 1) {
			t.Errorf("%v: status %q with exit %d", c.args, r.Status, code)
		}
		if r.Input.Spans != len(spans) {
			t.Errorf("%v: input.spans = %d; a filter does not change what was read", c.args, r.Input.Spans)
		}
	}
	// Causes are decided before the filter: the queue's rule needs the topic that --system hides.
	_, _, r := names("--system", "aws_sqs")
	if d := dest(t, r, "aws_sqs", "orders"); d.Produced != 1 {
		t.Fatalf("test setup: %+v", d)
	}
	var fan []otlp.Span
	fan = append(fan, produce(1, 11, 0, "aws_sns", "order-events"), consume(2, 21, 0, "aws_sqs", "orders"))
	g := write(t, "g.json", kit.Lines(fan...))
	_, stdout, _ := scan("", g, "--format", "json", "--system", "aws_sqs")
	rr := decode(t, stdout)
	if len(rr.Destinations) != 1 || !contains(rr.Destinations[0].Causes, "sns-to-sqs-envelope") {
		t.Errorf("--system aws_sqs on an sns to sqs break: %+v; want the one queue with cause sns-to-sqs-envelope", rr.Destinations)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestWholePipeline(t *testing.T) {
	const queue = "https://sqs.us-east-1.amazonaws.com/123456789012/orders"
	spans := []otlp.Span{
		// A confirmed break: the same message id on both sides, in two traces, no link.
		produce(1, 11, 0, "aws_sqs", "orders", kit.Attr("messaging.message.id", "m-1")),
		consume(2, 21, 0, "aws_sqs", "orders", kit.Attr("messaging.message.id", "m-1")),
		// A linked consumer.
		produce(3, 31, 0, "aws_sqs", "orders"),
		consume(4, 41, 0, "aws_sqs", "orders", kit.Link(3, 31)),
		// A consumer whose link points outside the input.
		consume(5, 51, 0, "aws_sqs", "orders", kit.Link(99, 99)),
		// An empty receive: a poll, not a consumer.
		kit.Span(6, 61, 0, otlp.KindClient, kit.Attr("rpc.service", "SQS"), kit.Attr("rpc.method", "ReceiveMessage"),
			kit.Attr("aws.sqs.queue.url", queue), kit.Attr("messaging.batch.message_count", "0")),
		// A hop without a destination.
		kit.Span(7, 71, 0, otlp.KindClient, kit.Attr("rpc.service", "EventBridge"), kit.Attr("rpc.method", "PutEvents")),
		// A span that is no hop at all.
		kit.Span(7, 72, 71, otlp.KindClient, kit.Attr("http.request.method", "GET")),
	}
	f := write(t, "f.json", kit.Doc(spans...)+"\n")
	code, stdout, stderr := scan("", f, "--format", "json", "--min-consumers", "1")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	r := decode(t, stdout)
	if r.Input.Spans != 8 || r.Input.Traces != 7 || r.Unplaced.MessagingSpansWithoutDestination != 1 {
		t.Errorf("input %+v, unplaced %+v", r.Input, r.Unplaced)
	}
	if len(r.Destinations) != 2 || r.Destinations[0].System != "aws_eventbridge" || r.Destinations[0].Destination != "unknown" {
		t.Fatalf("destinations = %+v; want aws_eventbridge/unknown, then aws_sqs/orders", r.Destinations)
	}
	if !contains(r.Destinations[0].Causes, "destination-unknown") {
		t.Errorf("aws_eventbridge/unknown causes = %v", r.Destinations[0].Causes)
	}
	d := dest(t, r, "aws_sqs", "orders")
	if d.Produced != 2 || d.Consumed != 3 || d.Polls != 1 || d.Classes != (report.Classes{Linked: 1, LinkedUnseen: 1, Orphan: 1}) {
		t.Errorf("aws_sqs/orders = %+v", d)
	}
	if d.OrphanPct == nil || *d.OrphanPct != 33.3 {
		t.Errorf("orphan_pct = %v; want 33.3", d.OrphanPct)
	}
	wantBreak := report.Break{MessageID: "m-1", ProducerTraceID: kit.T(1), ProducerSpanID: kit.S(11), ConsumerTraceID: kit.T(2), ConsumerSpanID: kit.S(21)}
	if d.ConfirmedBreaks != 1 || len(d.Breaks) != 1 || d.Breaks[0] != wantBreak {
		t.Errorf("confirmed breaks = %d, %+v; want %+v", d.ConfirmedBreaks, d.Breaks, wantBreak)
	}
	if !contains(d.Causes, "unexplained") || len(d.Causes) != 1 {
		t.Errorf("causes = %v; want [unexplained]", d.Causes)
	}
}

func TestScanIsDeterministic(t *testing.T) {
	var spans []otlp.Span
	for i := 1; i <= 30; i++ {
		spans = append(spans, broken(2*i, "kafka", "topic-"+string(rune('a'+i%7)))...)
		spans = append(spans, connected(100+i, "aws_sqs", "queue-"+string(rune('a'+i%5)))...)
	}
	f := write(t, "f.json", kit.Lines(spans...))
	for _, format := range []string{"json", "table", "md"} {
		_, first, _ := scan("", f, "--format", format, "--min-consumers", "1", "--max-orphan-pct", "5")
		for i := 0; i < 5; i++ {
			if _, again, _ := scan("", f, "--format", format, "--min-consumers", "1", "--max-orphan-pct", "5"); again != first {
				t.Fatalf("--format %s: two runs on the same input gave different bytes", format)
			}
		}
	}
}
