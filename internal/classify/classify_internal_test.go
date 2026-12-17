package classify

import (
	"fmt"
	"testing"

	"github.com/tripleWhammy/tracegap/internal/graph"
	"github.com/tripleWhammy/tracegap/internal/hop"
	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/internal/semconv"
)

const trace = "0123456789abcdef0123456789abcdef"

func sid(n int) string { return fmt.Sprintf("%016x", n) }

func span(n, parent int, links ...otlp.Link) otlp.Span {
	s := otlp.Span{TraceID: trace, SpanID: sid(n), Attributes: map[string]string{}, Links: links}
	if parent != 0 {
		s.ParentSpanID = sid(parent)
	}
	return s
}

func TestLinksAreACopy(t *testing.T) {
	own := []otlp.Link{{TraceID: trace, SpanID: sid(9)}}
	s := span(1, 0, own...)
	h := hop.Hop{Span: s, System: semconv.SQS, Destination: "q", Role: hop.Consume, Operation: hop.OpProcess}
	res := Classify([]hop.Hop{h}, graph.New([]otlp.Span{s}))
	if len(res.Consumers) != 1 || len(res.Consumers[0].Links) != 1 {
		t.Fatalf("consumers %+v", res.Consumers)
	}
	res.Consumers[0].Links[0].SpanID = sid(8)
	if s.Links[0].SpanID != sid(9) {
		t.Errorf("Consumer.Links shares its array with the span's links")
	}
}

func TestNilIndex(t *testing.T) {
	s := span(1, 2)
	h := hop.Hop{Span: s, System: semconv.SQS, Destination: "q", Role: hop.Consume, Operation: hop.OpProcess}
	res := Classify([]hop.Hop{h}, nil)
	if len(res.Consumers) != 1 || res.Consumers[0].Class != Orphan {
		t.Errorf("consumers %+v; want one orphan", res.Consumers)
	}
}

func TestDeepChain(t *testing.T) {
	// A chain of 4000 spans, every other one a produce hop, with a consumer at the bottom: the
	// deepest produce hop is its parent.
	const depth = 4000
	var spans []otlp.Span
	var hops []hop.Hop
	for n := 1; n <= depth; n++ {
		s := span(n, n-1)
		spans = append(spans, s)
		if n%2 == 0 {
			hops = append(hops, hop.Hop{Span: s, System: semconv.Kafka, Destination: "t", Role: hop.Produce, Operation: hop.OpSend})
		}
	}
	c := span(depth+1, depth)
	spans = append(spans, c)
	hops = append(hops, hop.Hop{Span: c, System: semconv.Kafka, Destination: "t", Role: hop.Consume, Operation: hop.OpProcess})
	res := Classify(hops, graph.New(spans))
	if len(res.Consumers) != 1 || res.Consumers[0].Class != Connected {
		t.Errorf("consumers %+v; want one connected", res.Consumers)
	}
}
