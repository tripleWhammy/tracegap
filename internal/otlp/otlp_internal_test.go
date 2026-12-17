package otlp

import (
	"errors"
	"math"
	"strings"
	"testing"
)

const (
	tid = "5b8efff798038103d269b633813fc60c"
	sid = "eee19b7ec3c1b174"
)

func oneSpan(extra string) string {
	return `{"resourceSpans":[{"scopeSpans":[{"spans":[{"traceId":"` + tid + `","spanId":"` + sid + `"` + extra + `}]}]}]}`
}

func mustRead(t *testing.T, in string) Batch {
	t.Helper()
	b, err := Read(strings.NewReader(in), Options{})
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	return b
}

func TestLimitAtMaxInt64DoesNotOverflow(t *testing.T) {
	b, err := Read(strings.NewReader(oneSpan("")), Options{MaxBytes: math.MaxInt64})
	if err != nil || len(b.Spans) != 1 {
		t.Fatalf("got %d spans, err %v", len(b.Spans), err)
	}
}

func TestNegativeLimitIsRefused(t *testing.T) {
	if _, err := Read(strings.NewReader(""), Options{MaxBytes: -1}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v; want ErrTooLarge", err)
	}
}

func TestMemberNamesAreCaseSensitive(t *testing.T) {
	// "TraceId" is not "traceId": the span then has no trace id and the document is unparsed.
	in := `{"resourceSpans":[{"scopeSpans":[{"spans":[{"TraceId":"` + tid + `","spanId":"` + sid + `"}]}]}]}`
	if b := mustRead(t, in); b.Unparsed != 1 || len(b.Spans) != 0 {
		t.Fatalf("got %d spans, %d unparsed", len(b.Spans), b.Unparsed)
	}
}

func TestValueForms(t *testing.T) {
	cases := []struct {
		attrs string
		key   string
		want  string
		has   bool
	}{
		{`{"key":"k","value":{"doubleValue":1e21}}`, "k", "1e+21", true},
		{`{"key":"k","value":{"doubleValue":2}}`, "k", "2", true},
		{`{"key":"k","value":{"intValue":"-12345678901234567890"}}`, "k", "-12345678901234567890", true},
		{`{"key":"k","value":{"stringValue":null}}`, "k", "", false},
		{`{"key":"k","value":null}`, "k", "", false},
		{`{"key":"k","value":{"stringValue":"a"}},{"key":"k","value":{"arrayValue":{}}}`, "k", "", false},
	}
	for _, c := range cases {
		b := mustRead(t, oneSpan(`,"attributes":[`+c.attrs+`]`))
		if len(b.Spans) != 1 {
			t.Errorf("%s: %d spans, %d unparsed", c.attrs, len(b.Spans), b.Unparsed)
			continue
		}
		got, has := b.Spans[0].Attributes[c.key]
		if has != c.has || got != c.want {
			t.Errorf("%s: got %q %v; want %q %v", c.attrs, got, has, c.want, c.has)
		}
	}
}

func TestMalformedForms(t *testing.T) {
	for _, extra := range []string{
		`,"kind":1.5`,
		`,"startTimeUnixNano":-1`,
		`,"startTimeUnixNano":"18446744073709551616"`,
		`,"startTimeUnixNano":1e3`,
		`,"attributes":[{"key":"k","value":{"intValue":1.5}}]`,
		`,"attributes":[{"key":"k","value":{"boolValue":"true"}}]`,
		`,"attributes":[{"key":"k","value":{"doubleValue":"1.5"}}]`,
		`,"attributes":[{"value":{"stringValue":"v"}}]`,
		`,"attributes":[null]`,
	} {
		if b := mustRead(t, oneSpan(extra)); b.Unparsed != 1 || len(b.Spans) != 0 {
			t.Errorf("%s: got %d spans, %d unparsed; want an unparsed document", extra, len(b.Spans), b.Unparsed)
		}
	}
}

func TestLargeIntegerKindIsUnspecified(t *testing.T) {
	b := mustRead(t, oneSpan(`,"kind":123456789012345678901234567890`))
	if len(b.Spans) != 1 || b.Spans[0].Kind != KindUnspecified {
		t.Fatalf("got %+v", b)
	}
}

func TestResourceNotAnObjectIsMalformed(t *testing.T) {
	in := `{"resourceSpans":[{"resource":5,"scopeSpans":[{"spans":[{"traceId":"` + tid + `","spanId":"` + sid + `"}]}]}]}`
	if b := mustRead(t, in); b.Unparsed != 1 {
		t.Fatalf("got %+v", b)
	}
}
