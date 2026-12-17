package classify

import (
	"fmt"
	"testing"

	"github.com/tripleWhammy/tracegap/internal/graph"
	"github.com/tripleWhammy/tracegap/internal/hop"
	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/internal/semconv"
)

// The shape opentelemetry-instrumentation-aws-lambda gives an SQS event: a root SERVER span with
// faas.trigger pubsub and no messaging attributes, and under it a CONSUMER span "process <queue>".

const fn = "orders-fn"

func traceN(n int) string { return fmt.Sprintf("%032x", n) }

// wspan builds span n of trace t with the given parent (0 for none), kind and service.
func wspan(t, n, parent int, kind otlp.Kind, service string) otlp.Span {
	s := otlp.Span{TraceID: traceN(t), SpanID: sid(n), Kind: kind, Service: service, Attributes: map[string]string{}}
	if parent != 0 {
		s.ParentSpanID = sid(parent)
	}
	return s
}

func wrapperSpan(t, n int) otlp.Span {
	s := wspan(t, n, 0, otlp.KindServer, fn)
	s.Attributes["faas.trigger"] = "pubsub"
	return s
}

func asHop(s otlp.Span, role hop.Role, op string) hop.Hop {
	return hop.Hop{Span: s, System: semconv.SQS, Destination: "orders", Role: role, Operation: op, Trigger: s.Attributes["faas.trigger"]}
}

func classifyOne(t *testing.T, spans []otlp.Span, hops []hop.Hop) Consumer {
	t.Helper()
	res := Classify(hops, graph.New(spans))
	if len(res.Consumers) != 1 {
		t.Fatalf("consumers %+v; want one", res.Consumers)
	}
	return res.Consumers[0]
}

func TestWrappedConsumersWithoutContextAreOrphans(t *testing.T) {
	var spans []otlp.Span
	var hops []hop.Hop
	for i := 0; i < 3; i++ {
		p := wspan(1, 1+i, 0, otlp.KindProducer, "orders-api")
		spans = append(spans, p)
		hops = append(hops, asHop(p, hop.Produce, hop.OpSend))
	}
	for i := 0; i < 3; i++ {
		w := wrapperSpan(10+i, 100)
		c := wspan(10+i, 101, 100, otlp.KindConsumer, fn)
		spans = append(spans, w, c)
		hops = append(hops, asHop(c, hop.Consume, hop.OpProcess))
	}
	res := Classify(hops, graph.New(spans))
	if len(res.Consumers) != 3 {
		t.Fatalf("consumers %+v; want 3", res.Consumers)
	}
	for i, c := range res.Consumers {
		if c.Class != Orphan || c.Hop.Trigger != TriggerPubsubWrapper {
			t.Errorf("consumer %d: class %s, trigger %q; want orphan, %q", i, c.Class, c.Hop.Trigger, TriggerPubsubWrapper)
		}
	}
	if len(res.Producers) != 3 {
		t.Errorf("producers %d; want 3", len(res.Producers))
	}
}

func TestWrappedProcessUnderReceive(t *testing.T) {
	// wrapper -> receive -> process: the top span is the receive span, and its parent is the wrapper.
	w := wrapperSpan(1, 1)
	r := wspan(1, 2, 1, otlp.KindConsumer, fn)
	x := wspan(1, 3, 2, otlp.KindConsumer, fn)
	c := classifyOne(t, []otlp.Span{w, r, x}, []hop.Hop{asHop(r, hop.Consume, hop.OpReceive), asHop(x, hop.Consume, hop.OpProcess)})
	if c.Class != Orphan || c.Hop.Trigger != TriggerPubsubWrapper || c.Hop.Span.SpanID != sid(3) {
		t.Errorf("got %s, trigger %q, span %s; want the process hop, orphan", c.Class, c.Hop.Trigger, c.Hop.Span.SpanID)
	}
}

func TestWrappedConsumerOtherClassesUnchanged(t *testing.T) {
	cases := []struct {
		name  string
		build func() ([]otlp.Span, []hop.Hop)
		want  Class
	}{
		{"a link to a produce hop", func() ([]otlp.Span, []hop.Hop) {
			p := wspan(1, 1, 0, otlp.KindProducer, "orders-api")
			w := wrapperSpan(2, 10)
			c := wspan(2, 11, 10, otlp.KindConsumer, fn)
			c.Links = []otlp.Link{{TraceID: traceN(1), SpanID: sid(1)}}
			return []otlp.Span{p, w, c}, []hop.Hop{asHop(p, hop.Produce, hop.OpSend), asHop(c, hop.Consume, hop.OpProcess)}
		}, Linked},
		{"a link to an unseen span", func() ([]otlp.Span, []hop.Hop) {
			w := wrapperSpan(2, 10)
			c := wspan(2, 11, 10, otlp.KindConsumer, fn)
			c.Links = []otlp.Link{{TraceID: traceN(9), SpanID: sid(9)}}
			return []otlp.Span{w, c}, []hop.Hop{asHop(c, hop.Consume, hop.OpProcess)}
		}, LinkedUnseen},
		{"a produce hop under the same wrapper", func() ([]otlp.Span, []hop.Hop) {
			w := wrapperSpan(2, 10)
			p := wspan(2, 12, 10, otlp.KindProducer, fn)
			c := wspan(2, 11, 10, otlp.KindConsumer, fn)
			return []otlp.Span{w, p, c}, []hop.Hop{asHop(p, hop.Produce, hop.OpSend), asHop(c, hop.Consume, hop.OpProcess)}
		}, Connected},
		{"a wrapper with a parent id of its own", func() ([]otlp.Span, []hop.Hop) {
			g := wspan(2, 9, 0, otlp.KindInternal, fn)
			w := wrapperSpan(2, 10)
			w.ParentSpanID = sid(9)
			c := wspan(2, 11, 10, otlp.KindConsumer, fn)
			return []otlp.Span{g, w, c}, []hop.Hop{asHop(c, hop.Consume, hop.OpProcess)}
		}, Internal},
		{"a wrapper that is not a SERVER span", func() ([]otlp.Span, []hop.Hop) {
			w := wrapperSpan(2, 10)
			w.Kind = otlp.KindInternal
			c := wspan(2, 11, 10, otlp.KindConsumer, fn)
			return []otlp.Span{w, c}, []hop.Hop{asHop(c, hop.Consume, hop.OpProcess)}
		}, Internal},
		{"a wrapper with another trigger", func() ([]otlp.Span, []hop.Hop) {
			w := wrapperSpan(2, 10)
			w.Attributes["faas.trigger"] = "http"
			c := wspan(2, 11, 10, otlp.KindConsumer, fn)
			return []otlp.Span{w, c}, []hop.Hop{asHop(c, hop.Consume, hop.OpProcess)}
		}, Internal},
		{"a wrapper without a trigger", func() ([]otlp.Span, []hop.Hop) {
			w := wspan(2, 10, 0, otlp.KindServer, fn)
			c := wspan(2, 11, 10, otlp.KindConsumer, fn)
			return []otlp.Span{w, c}, []hop.Hop{asHop(c, hop.Consume, hop.OpProcess)}
		}, Internal},
		{"a wrapper of another service", func() ([]otlp.Span, []hop.Hop) {
			w := wrapperSpan(2, 10)
			w.Service = "gateway"
			c := wspan(2, 11, 10, otlp.KindConsumer, fn)
			return []otlp.Span{w, c}, []hop.Hop{asHop(c, hop.Consume, hop.OpProcess)}
		}, Internal},
		{"a parent cycle through a pubsub SERVER span", func() ([]otlp.Span, []hop.Hop) {
			w := wrapperSpan(2, 10)
			w.ParentSpanID = sid(11)
			c := wspan(2, 11, 10, otlp.KindConsumer, fn)
			return []otlp.Span{w, c}, []hop.Hop{asHop(c, hop.Consume, hop.OpProcess)}
		}, Internal},
	}
	for _, tc := range cases {
		spans, hops := tc.build()
		c := classifyOne(t, spans, hops)
		if c.Class != tc.want {
			t.Errorf("%s: class %s; want %s", tc.name, c.Class, tc.want)
		}
		if c.Hop.Trigger == TriggerPubsubWrapper {
			t.Errorf("%s: trigger marked %q; want the hop as given", tc.name, c.Hop.Trigger)
		}
	}
}

func TestOrphanWithMissingParentIsNotMarked(t *testing.T) {
	c := wspan(1, 2, 1, otlp.KindConsumer, fn)
	c.Attributes["faas.trigger"] = "pubsub"
	got := classifyOne(t, []otlp.Span{c}, []hop.Hop{asHop(c, hop.Consume, hop.OpProcess)})
	if got.Class != Orphan || got.Hop.Trigger != "pubsub" {
		t.Errorf("class %s, trigger %q; want orphan with the trigger as given", got.Class, got.Hop.Trigger)
	}
}
