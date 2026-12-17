package cause

import (
	"fmt"
	"slices"
	"testing"

	"github.com/tripleWhammy/tracegap/internal/classify"
	"github.com/tripleWhammy/tracegap/internal/graph"
	"github.com/tripleWhammy/tracegap/internal/hop"
	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/internal/semconv"
	"github.com/tripleWhammy/tracegap/internal/stats"
)

func tid(n int) string { return fmt.Sprintf("%032x", n) }

func sid(n int) string { return fmt.Sprintf("%016x", n) }

// sqsSpan builds span n of trace t with SQS messaging attributes for operation op.
func sqsSpan(t, n, parent int, kind otlp.Kind, service, op string) otlp.Span {
	s := otlp.Span{TraceID: tid(t), SpanID: sid(n), Kind: kind, Service: service, SDKLanguage: "python", Attributes: map[string]string{
		"messaging.system": "aws_sqs", "messaging.destination.name": "orders", "messaging.operation.type": op,
	}}
	if parent != 0 {
		s.ParentSpanID = sid(parent)
	}
	return s
}

// lambdaWrapper is the root span the Python Lambda instrumentation starts for an SQS event.
func lambdaWrapper(t, n int) otlp.Span {
	return otlp.Span{TraceID: tid(t), SpanID: sid(n), Kind: otlp.KindServer, Service: "orders-fn", SDKLanguage: "python",
		Attributes: map[string]string{"faas.trigger": "pubsub"}}
}

func orders(t *testing.T, spans []otlp.Span) stats.Destination {
	t.Helper()
	res := classify.Classify(hop.Extract(spans), graph.New(spans))
	s := Annotate(stats.Compute(res, classify.ConfirmedBreaks(res), stats.Limits{}))
	for _, d := range s.Destinations {
		if d.System == semconv.SQS && d.Name == "orders" {
			return d
		}
	}
	t.Fatalf("no aws_sqs orders destination in %+v", s.Destinations)
	return stats.Destination{}
}

func TestLambdaWrappedConsumersGetTheCause(t *testing.T) {
	var spans []otlp.Span
	for i := 0; i < 3; i++ {
		spans = append(spans, sqsSpan(1, 1+i, 0, otlp.KindProducer, "orders-api", "send"))
	}
	for i := 0; i < 3; i++ {
		spans = append(spans, lambdaWrapper(10+i, 100), sqsSpan(10+i, 101, 100, otlp.KindConsumer, "orders-fn", "process"))
	}
	d := orders(t, spans)
	if d.Produced != 3 || d.Orphan != 3 || d.Internal != 0 || d.OrphanPct == nil {
		t.Fatalf("produced %d, orphan %d, internal %d, pct %v; want 3, 3, 0, set", d.Produced, d.Orphan, d.Internal, d.OrphanPct)
	}
	if !slices.Contains(d.Causes, "lambda-batch-no-links") || slices.Contains(d.Causes, Unexplained) {
		t.Errorf("causes %v; want lambda-batch-no-links and not %s", d.Causes, Unexplained)
	}
}

func TestLambdaWrappedConsumersWithLinksGetNoCause(t *testing.T) {
	var spans []otlp.Span
	for i := 0; i < 3; i++ {
		spans = append(spans, sqsSpan(1, 1+i, 0, otlp.KindProducer, "orders-api", "send"))
		c := sqsSpan(10+i, 101, 100, otlp.KindConsumer, "orders-fn", "process")
		c.Links = []otlp.Link{{TraceID: tid(1), SpanID: sid(1 + i)}}
		spans = append(spans, lambdaWrapper(10+i, 100), c)
	}
	d := orders(t, spans)
	if d.Linked != 3 || d.Orphan != 0 || len(d.Causes) != 0 {
		t.Errorf("linked %d, orphan %d, causes %v; want 3, 0, none", d.Linked, d.Orphan, d.Causes)
	}
}

func TestMarkedConsumerMustBeOrphan(t *testing.T) {
	h := hop.Hop{System: semconv.SQS, Destination: "orders", Role: hop.Consume, Operation: hop.OpProcess,
		Trigger: classify.TriggerPubsubWrapper, Span: otlp.Span{TraceID: tid(1), SpanID: sid(2), ParentSpanID: sid(1)}}
	for class, want := range map[classify.Class]bool{classify.Orphan: true, classify.Internal: false, classify.LinkedUnseen: false} {
		d := stats.Destination{System: semconv.SQS, Name: "orders", Consumers: []classify.Consumer{{Hop: h, Class: class}}}
		if got := lambdaBatchNoLinks(d, stats.Summary{}); got != want {
			t.Errorf("class %s: rule holds %v; want %v", class, got, want)
		}
	}
}
