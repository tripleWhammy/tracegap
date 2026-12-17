// Black-box tests of internal/otlp (bead B03).
package otlp_test

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/tripleWhammy/tracegap/internal/otlp"
)

const (
	t1 = "5b8efff798038103d269b633813fc60c"
	t2 = "0af7651916cd43dd8448eb211c80319c"
	s1 = "eee19b7ec3c1b174"
	s2 = "b7ad6b7169203331"
	s3 = "00f067aa0ba902b7"
)

// doc wraps span objects in one document with a resource and a scope.
func doc(spans ...string) string {
	return `{"resourceSpans":[{"resource":{"attributes":[` +
		`{"key":"service.name","value":{"stringValue":"checkout"}},` +
		`{"key":"telemetry.sdk.language","value":{"stringValue":"go"}}]},` +
		`"scopeSpans":[{"scope":{"name":"example.org/otelaws","version":"0.1"},"spans":[` +
		strings.Join(spans, ",") + `]}]}]}`
}

// span returns a span object with the given ids; every extra member starts with a comma.
func span(trace, id string, extra ...string) string {
	return `{"traceId":"` + trace + `","spanId":"` + id + `"` + strings.Join(extra, "") + `}`
}

func read(t *testing.T, in string) otlp.Batch {
	t.Helper()
	b, err := otlp.Read(strings.NewReader(in), otlp.Options{})
	if err != nil {
		t.Fatalf("Read: unexpected error: %v", err)
	}
	return b
}

func ids(b otlp.Batch) string {
	var out []string
	for _, s := range b.Spans {
		out = append(out, s.SpanID)
	}
	return strings.Join(out, ",")
}

func TestReadSingleDocument(t *testing.T) {
	in := doc(
		span(strings.ToUpper(t1), strings.ToUpper(s1),
			`,"parentSpanId":"`+strings.ToUpper(s2)+`"`,
			`,"name":"SQS.SendMessage","kind":3`,
			`,"startTimeUnixNano":"1544712660300000000","endTimeUnixNano":"1544712661000000000"`,
			`,"traceState":"ot=th:8"`,
			`,"attributes":[{"key":"rpc.service","value":{"stringValue":"SQS"}}]`,
			`,"links":[{"traceId":"`+strings.ToUpper(t2)+`","spanId":"`+strings.ToUpper(s3)+`","attributes":[]}]`,
			`,"status":{"code":1},"droppedAttributesCount":0`),
		span(t1, s2),
	)
	b := read(t, in)
	if b.Unparsed != 0 || len(b.Spans) != 2 {
		t.Fatalf("got %d spans, %d unparsed; want 2 and 0", len(b.Spans), b.Unparsed)
	}
	s := b.Spans[0]
	if s.TraceID != t1 || s.SpanID != s1 || s.ParentSpanID != s2 {
		t.Errorf("ids = %q %q %q; want lower-case %q %q %q", s.TraceID, s.SpanID, s.ParentSpanID, t1, s1, s2)
	}
	if s.Name != "SQS.SendMessage" || s.Kind != otlp.KindClient || s.StartUnixNano != 1544712660300000000 {
		t.Errorf("name, kind, start = %q %v %d", s.Name, s.Kind, s.StartUnixNano)
	}
	if s.TraceState != "ot=th:8" {
		t.Errorf("TraceState = %q", s.TraceState)
	}
	if s.Service != "checkout" || s.SDKLanguage != "go" || s.Scope != "example.org/otelaws" {
		t.Errorf("service, language, scope = %q %q %q", s.Service, s.SDKLanguage, s.Scope)
	}
	if len(s.Attributes) != 1 || s.Attributes["rpc.service"] != "SQS" {
		t.Errorf("Attributes = %v", s.Attributes)
	}
	if len(s.Links) != 1 || s.Links[0] != (otlp.Link{TraceID: t2, SpanID: s3}) {
		t.Errorf("Links = %v; want one lower-case link to %s/%s", s.Links, t2, s3)
	}
	r := b.Spans[1]
	if r.ParentSpanID != "" || r.Kind != otlp.KindUnspecified || r.StartUnixNano != 0 || r.Name != "" || r.TraceState != "" {
		t.Errorf("a span with only ids = %+v; want zero values", r)
	}
	if r.Attributes == nil || len(r.Attributes) != 0 || len(r.Links) != 0 {
		t.Errorf("a span with only ids: Attributes = %v (must be empty, not nil), Links = %v", r.Attributes, r.Links)
	}
	if r.Service != "checkout" || r.Scope != "example.org/otelaws" {
		t.Errorf("the second span lost its resource or scope: %+v", r)
	}
}

func TestReadPrettyPrintedDocument(t *testing.T) {
	in := "\n{\n  \"resourceSpans\": [\n    {\n      \"scopeSpans\": [\n        {\n          \"spans\": [\n" +
		"            {\n              \"traceId\": \"" + t1 + "\",\n              \"spanId\": \"" + s1 + "\"\n            },\n" +
		"            { \"traceId\": \"" + t1 + "\", \"spanId\": \"" + s2 + "\" }\n" +
		"          ]\n        }\n      ]\n    }\n  ]\n}\n\n"
	b := read(t, in)
	if b.Unparsed != 0 || ids(b) != s1+","+s2 {
		t.Fatalf("got spans %q, %d unparsed; want both spans of the one document and 0", ids(b), b.Unparsed)
	}
	if b.Spans[0].Service != "" || b.Spans[0].SDKLanguage != "" || b.Spans[0].Scope != "" {
		t.Errorf("no resource and no scope must give empty Service, SDKLanguage and Scope: %+v", b.Spans[0])
	}
}

func TestReadOneDocumentPerLine(t *testing.T) {
	in := doc(span(t1, s1)) + "\r\n" + "\n" + "   \t\n" + doc(span(t1, s2), span(t2, s3)) + "\n" + doc(span(t2, s1))
	b := read(t, in)
	if b.Unparsed != 0 {
		t.Errorf("Unparsed = %d; blank lines are not documents", b.Unparsed)
	}
	if got, want := ids(b), s1+","+s2+","+s3+","+s1; got != want {
		t.Errorf("spans = %q; want input order %q", got, want)
	}
}

func TestReadCountsUnparsedLinesAndContinues(t *testing.T) {
	lines := []string{
		doc(span(t1, s1)),
		`{"resourceSpans":[{"scopeSpans":[{"spans":[{"traceId":"` + t1 + `"`, // cut off part-way
		`not json at all`,
		`[1,2]`,
		`"text"`,
		`{"resourceSpans":"x"}`,
		doc(span(t1, s2)) + ` trailing`,
		doc(span(t2, s3)),
	}
	b := read(t, strings.Join(lines, "\n")+"\n")
	if b.Unparsed != 6 {
		t.Errorf("Unparsed = %d; want 6", b.Unparsed)
	}
	if got, want := ids(b), s1+","+s3; got != want {
		t.Errorf("spans = %q; want %q", got, want)
	}
}

func TestReadWholeInputThatIsOneJSONValue(t *testing.T) {
	for _, in := range []string{`[1,2]`, `"text"`, `42`, `null`, "[\n1,\n2\n]\n"} {
		b := read(t, in)
		if len(b.Spans) != 0 || b.Unparsed != 1 {
			t.Errorf("input %q: %d spans, %d unparsed; want one unparsed document", in, len(b.Spans), b.Unparsed)
		}
	}
	b := read(t, "{}")
	if len(b.Spans) != 0 || b.Unparsed != 0 {
		t.Errorf("{}: %d spans, %d unparsed; an object without resourceSpans is a parsed, empty document", len(b.Spans), b.Unparsed)
	}
	in := `{"resourceSpans":null}` + "\n" + `{"resourceSpans":[]}` + "\n" + `{"resourceSpans":[{}]}` + "\n" +
		`{"resourceSpans":[{"scopeSpans":[{}]}]}`
	b = read(t, in)
	if len(b.Spans) != 0 || b.Unparsed != 0 {
		t.Errorf("empty documents: %d spans, %d unparsed; want 0 and 0", len(b.Spans), b.Unparsed)
	}
}

func TestReadDocumentIsAllOrNothing(t *testing.T) {
	zero32, zero16 := strings.Repeat("0", 32), strings.Repeat("0", 16)
	bad := map[string]string{
		"trace id too short":        doc(span(t1[:31], s1)),
		"trace id too long":         doc(span(t1+"0", s1)),
		"trace id not hex":          doc(span("zz"+t1[2:], s1)),
		"trace id all zero":         doc(span(zero32, s1)),
		"trace id missing":          doc(`{"spanId":"` + s1 + `"}`),
		"trace id a number":         doc(`{"traceId":5,"spanId":"` + s1 + `"}`),
		"span id too short":         doc(span(t1, s1[:15])),
		"span id all zero":          doc(span(t1, zero16)),
		"span id missing":           doc(`{"traceId":"` + t1 + `"}`),
		"parent id malformed":       doc(span(t1, s1, `,"parentSpanId":"abc"`)),
		"link trace id malformed":   doc(span(t1, s1, `,"links":[{"traceId":"abc","spanId":"`+s2+`"}]`)),
		"link span id missing":      doc(span(t1, s1, `,"links":[{"traceId":"`+t2+`"}]`)),
		"links not a list":          doc(span(t1, s1, `,"links":{}`)),
		"kind a boolean":            doc(span(t1, s1, `,"kind":true`)),
		"name a number":             doc(span(t1, s1, `,"name":5`)),
		"trace state a number":      doc(span(t1, s1, `,"traceState":1`)),
		"start time not a number":   doc(span(t1, s1, `,"startTimeUnixNano":"soon"`)),
		"attributes not a list":     doc(span(t1, s1, `,"attributes":{}`)),
		"attribute value not a map": doc(span(t1, s1, `,"attributes":[{"key":"k","value":"v"}]`)),
		"attribute key a number":    doc(span(t1, s1, `,"attributes":[{"key":5,"value":{"stringValue":"v"}}]`)),
		"int value not an integer":  doc(span(t1, s1, `,"attributes":[{"key":"k","value":{"intValue":"x"}}]`)),
		"spans not a list":          `{"resourceSpans":[{"scopeSpans":[{"spans":7}]}]}`,
		"scopeSpans not a list":     `{"resourceSpans":[{"scopeSpans":{}}]}`,
		"scope name a number":       `{"resourceSpans":[{"scopeSpans":[{"scope":{"name":3},"spans":[]}]}]}`,
		"one good span, one bad":    doc(span(t1, s1), span(t1[:31], s2)),
		"bad span in a later scope": `{"resourceSpans":[{"scopeSpans":[{"spans":[` + span(t1, s1) + `]},{"spans":[` + span(t1, "xyz") + `]}]}]}`,
	}
	for name, line := range bad {
		b := read(t, line+"\n"+doc(span(t2, s3))+"\n")
		if b.Unparsed != 1 || ids(b) != s3 {
			t.Errorf("%s: spans %q, %d unparsed; want only the span of the good line and 1 unparsed", name, ids(b), b.Unparsed)
		}
	}
}

func TestReadAcceptsOptionalAndLooseFields(t *testing.T) {
	cases := []struct {
		name  string
		extra string
		check func(otlp.Span) bool
	}{
		{"parent absent", ``, func(s otlp.Span) bool { return s.ParentSpanID == "" }},
		{"parent empty", `,"parentSpanId":""`, func(s otlp.Span) bool { return s.ParentSpanID == "" }},
		{"parent all zero", `,"parentSpanId":"0000000000000000"`, func(s otlp.Span) bool { return s.ParentSpanID == "" }},
		{"parent null", `,"parentSpanId":null`, func(s otlp.Span) bool { return s.ParentSpanID == "" }},
		{"kind absent", ``, func(s otlp.Span) bool { return s.Kind == otlp.KindUnspecified }},
		{"kind 1", `,"kind":1`, func(s otlp.Span) bool { return s.Kind == otlp.KindInternal }},
		{"kind 2", `,"kind":2`, func(s otlp.Span) bool { return s.Kind == otlp.KindServer }},
		{"kind 4", `,"kind":4`, func(s otlp.Span) bool { return s.Kind == otlp.KindProducer }},
		{"kind 5", `,"kind":5`, func(s otlp.Span) bool { return s.Kind == otlp.KindConsumer }},
		{"kind out of range", `,"kind":9`, func(s otlp.Span) bool { return s.Kind == otlp.KindUnspecified }},
		{"kind by name", `,"kind":"SPAN_KIND_CONSUMER"`, func(s otlp.Span) bool { return s.Kind == otlp.KindConsumer }},
		{"kind by name, client", `,"kind":"SPAN_KIND_CLIENT"`, func(s otlp.Span) bool { return s.Kind == otlp.KindClient }},
		{"kind unknown name", `,"kind":"SPAN_KIND_BOGUS"`, func(s otlp.Span) bool { return s.Kind == otlp.KindUnspecified }},
		{"start as number", `,"startTimeUnixNano":12345`, func(s otlp.Span) bool { return s.StartUnixNano == 12345 }},
		{"start as text", `,"startTimeUnixNano":"18446744073709551615"`, func(s otlp.Span) bool { return s.StartUnixNano == 18446744073709551615 }},
		{"links null", `,"links":null`, func(s otlp.Span) bool { return len(s.Links) == 0 }},
		{"attributes null", `,"attributes":null`, func(s otlp.Span) bool { return s.Attributes != nil && len(s.Attributes) == 0 }},
		{"unknown members", `,"flags":257,"events":[{"name":"x"}],"futureField":{"a":[1,2]}`, func(s otlp.Span) bool { return s.SpanID == s1 }},
	}
	for _, c := range cases {
		b := read(t, doc(span(t1, s1, c.extra)))
		if b.Unparsed != 0 || len(b.Spans) != 1 {
			t.Errorf("%s: %d spans, %d unparsed; want 1 and 0", c.name, len(b.Spans), b.Unparsed)
			continue
		}
		if !c.check(b.Spans[0]) {
			t.Errorf("%s: unexpected span %+v", c.name, b.Spans[0])
		}
	}
}

func TestReadAttributeValues(t *testing.T) {
	attrs := `,"attributes":[` +
		`{"key":"str","value":{"stringValue":"a b"}},` +
		`{"key":"empty","value":{"stringValue":""}},` +
		`{"key":"int.text","value":{"intValue":"42"}},` +
		`{"key":"int.number","value":{"intValue":-7}},` +
		`{"key":"bool.t","value":{"boolValue":true}},` +
		`{"key":"bool.f","value":{"boolValue":false}},` +
		`{"key":"double","value":{"doubleValue":1.5}},` +
		`{"key":"array","value":{"arrayValue":{"values":[{"stringValue":"x"}]}}},` +
		`{"key":"kvlist","value":{"kvlistValue":{"values":[]}}},` +
		`{"key":"bytes","value":{"bytesValue":"aGk="}},` +
		`{"key":"novalue","value":{}},` +
		`{"key":"absent"},` +
		`{"key":"twice","value":{"stringValue":"first"}},` +
		`{"key":"twice","value":{"stringValue":"second"}}]`
	b := read(t, doc(span(t1, s1, attrs)))
	if len(b.Spans) != 1 {
		t.Fatalf("%d spans, %d unparsed; want 1 span", len(b.Spans), b.Unparsed)
	}
	want := map[string]string{
		"str": "a b", "empty": "", "int.text": "42", "int.number": "-7",
		"bool.t": "true", "bool.f": "false", "double": "1.5", "twice": "second",
	}
	got := b.Spans[0].Attributes
	if len(got) != len(want) {
		t.Errorf("Attributes = %v; want exactly %v (array, kvlist, bytes and empty values are left out)", got, want)
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("Attributes[%q] = %q, %v; want %q", k, g, ok, v)
		}
	}
}

func TestReadResourceAndScopePerSpan(t *testing.T) {
	in := `{"resourceSpans":[` +
		`{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"a"}},` +
		`{"key":"telemetry.sdk.language","value":{"stringValue":"java"}},{"key":"host.name","value":{"stringValue":"h"}}]},` +
		`"scopeSpans":[{"scope":{"name":"one"},"spans":[` + span(t1, s1) + `]},{"scope":{"name":"two"},"spans":[` + span(t1, s2) + `]}]},` +
		`{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"b"}}]},"scopeSpans":[{"spans":[` + span(t2, s3) + `]}]}]}`
	b := read(t, in)
	if len(b.Spans) != 3 {
		t.Fatalf("%d spans; want 3", len(b.Spans))
	}
	type row struct{ service, lang, scope string }
	want := []row{{"a", "java", "one"}, {"a", "java", "two"}, {"b", "", ""}}
	for i, w := range want {
		s := b.Spans[i]
		if (row{s.Service, s.SDKLanguage, s.Scope}) != w {
			t.Errorf("span %d: service, language, scope = %q %q %q; want %v", i, s.Service, s.SDKLanguage, s.Scope, w)
		}
		if _, ok := s.Attributes["service.name"]; ok {
			t.Errorf("span %d: resource attributes must not be copied into the span's Attributes", i)
		}
	}
}

func TestReadManySpansOnOneLine(t *testing.T) {
	const n = 3000
	spans := make([]string, 0, n)
	for i := 1; i <= n; i++ {
		spans = append(spans, span(t1, fmt.Sprintf("%016x", i), `,"name":"a span name that makes the line long enough","kind":5`))
	}
	line := doc(spans...)
	if len(line) < 200000 {
		t.Fatalf("test setup: the line is only %d bytes", len(line))
	}
	b := read(t, line+"\n"+doc(span(t2, s1))+"\n")
	if len(b.Spans) != n+1 || b.Unparsed != 0 {
		t.Errorf("%d spans, %d unparsed; want %d and 0 (a long line is still one document)", len(b.Spans), b.Unparsed, n+1)
	}
}

func TestReadEmptyInput(t *testing.T) {
	for _, in := range []string{"", "\n", "  \r\n\t\n"} {
		b := read(t, in)
		if len(b.Spans) != 0 || b.Unparsed != 0 {
			t.Errorf("input %q: %d spans, %d unparsed; want 0 and 0", in, len(b.Spans), b.Unparsed)
		}
	}
}

func TestReadIgnoresByteOrderMark(t *testing.T) {
	b := read(t, "\xef\xbb\xbf"+doc(span(t1, s1))+"\n"+doc(span(t1, s2))+"\n")
	if ids(b) != s1+","+s2 || b.Unparsed != 0 {
		t.Errorf("spans %q, %d unparsed; a leading UTF-8 byte order mark is ignored", ids(b), b.Unparsed)
	}
}

func TestReadSizeLimit(t *testing.T) {
	if otlp.DefaultMaxBytes != 256<<20 {
		t.Errorf("DefaultMaxBytes = %d", otlp.DefaultMaxBytes)
	}
	in := doc(span(t1, s1)) + "\n"
	b, err := otlp.Read(strings.NewReader(in), otlp.Options{MaxBytes: int64(len(in))})
	if err != nil || len(b.Spans) != 1 {
		t.Errorf("an input of exactly MaxBytes: %d spans, err %v; want 1 span", len(b.Spans), err)
	}
	b, err = otlp.Read(strings.NewReader(in), otlp.Options{MaxBytes: int64(len(in)) - 1})
	if !errors.Is(err, otlp.ErrTooLarge) {
		t.Errorf("an input one byte over MaxBytes: err = %v; want ErrTooLarge", err)
	}
	if len(b.Spans) != 0 || b.Unparsed != 0 {
		t.Errorf("on ErrTooLarge the batch must be empty, got %d spans and %d unparsed", len(b.Spans), b.Unparsed)
	}
	// An endless input must be refused after MaxBytes, not read for ever.
	_, err = otlp.Read(endless{}, otlp.Options{MaxBytes: 1 << 16})
	if !errors.Is(err, otlp.ErrTooLarge) {
		t.Errorf("an endless input: err = %v; want ErrTooLarge", err)
	}
}

type endless struct{}

func (endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	return len(p), nil
}

type failing struct {
	data string
	err  error
}

func (f *failing) Read(p []byte) (int, error) {
	if f.data == "" {
		return 0, f.err
	}
	n := copy(p, f.data)
	f.data = f.data[n:]
	return n, nil
}

func TestReadReportsReadErrors(t *testing.T) {
	boom := errors.New("disk on fire")
	b, err := otlp.Read(&failing{data: doc(span(t1, s1)) + "\n", err: boom}, otlp.Options{})
	if !errors.Is(err, boom) {
		t.Errorf("err = %v; want it to wrap the reader's error", err)
	}
	if len(b.Spans) != 0 {
		t.Errorf("on a read error the batch must be empty, got %d spans", len(b.Spans))
	}
	if _, err := otlp.Read(&failing{err: io.ErrUnexpectedEOF}, otlp.Options{}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("err = %v; want io.ErrUnexpectedEOF", err)
	}
}

func TestKindString(t *testing.T) {
	want := map[otlp.Kind]string{
		otlp.KindUnspecified: "UNSPECIFIED", otlp.KindInternal: "INTERNAL", otlp.KindServer: "SERVER",
		otlp.KindClient: "CLIENT", otlp.KindProducer: "PRODUCER", otlp.KindConsumer: "CONSUMER",
		otlp.Kind(42): "UNSPECIFIED", otlp.Kind(-1): "UNSPECIFIED",
	}
	for k, w := range want {
		if got := k.String(); got != w {
			t.Errorf("Kind(%d).String() = %q; want %q", int(k), got, w)
		}
	}
}
