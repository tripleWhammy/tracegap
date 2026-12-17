// Black-box tests of internal/classify, the consumer classes (bead B06).
package classify_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/tripleWhammy/tracegap/internal/classify"
	"github.com/tripleWhammy/tracegap/internal/graph"
	"github.com/tripleWhammy/tracegap/internal/hop"
	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/tests/go/kit"
)

const (
	sqs   = "aws_sqs"
	sns   = "aws_sns"
	kafka = "kafka"
)

// world collects the spans of an input and the hops among them, in input order.
type world struct {
	spans []otlp.Span
	hops  []hop.Hop
}

func (w *world) plain(trace, span, parent int) {
	w.spans = append(w.spans, kit.Span(trace, span, parent, otlp.KindInternal))
}

func (w *world) produce(trace, span, parent int, system string, opts ...kit.Opt) {
	s := kit.Span(trace, span, parent, otlp.KindProducer, opts...)
	w.spans = append(w.spans, s)
	w.hops = append(w.hops, kit.Hop(s, system, "orders", hop.Produce, hop.OpSend))
}

func (w *world) consume(trace, span, parent int, system, op string, opts ...kit.Opt) {
	w.consumeAt("orders", trace, span, parent, system, op, opts...)
}

func (w *world) consumeAt(destination string, trace, span, parent int, system, op string, opts ...kit.Opt) {
	s := kit.Span(trace, span, parent, otlp.KindConsumer, opts...)
	w.spans = append(w.spans, s)
	w.hops = append(w.hops, kit.Hop(s, system, destination, hop.Consume, op))
}

func (w *world) poll(trace, span, parent int, system string) {
	s := kit.Span(trace, span, parent, otlp.KindClient)
	w.spans = append(w.spans, s)
	w.hops = append(w.hops, kit.Hop(s, system, "orders", hop.Poll, hop.OpReceive))
}

func (w *world) classify() classify.Result { return classify.Classify(w.hops, graph.New(w.spans)) }

// classes renders the consumers as "span=class" pairs sorted by span number, for example "3=orphan 7=linked".
func classes(res classify.Result) string {
	var out []string
	for _, c := range res.Consumers {
		var n int
		fmt.Sscanf(c.Hop.Span.SpanID, "%x", &n)
		out = append(out, fmt.Sprintf("%d=%s", n, c.Class))
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

func TestClasses(t *testing.T) {
	cases := []struct {
		name  string
		build func(w *world)
		want  string
	}{
		{"child of the produce hop", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.consume(1, 2, 1, sqs, hop.OpProcess)
		}, "2=connected"},
		{"grandchild of the produce hop", func(w *world) {
			w.produce(1, 1, 0, kafka)
			w.plain(1, 2, 1)
			w.consume(1, 3, 2, kafka, hop.OpProcess)
		}, "3=connected"},
		{"child of the produce hop's parent", func(w *world) {
			w.plain(1, 1, 0)
			w.produce(1, 2, 1, sqs)
			w.consume(1, 3, 1, sqs, hop.OpProcess)
		}, "3=connected"},
		{"child of the produce hop's grandparent", func(w *world) {
			w.plain(1, 1, 0)
			w.plain(1, 2, 1)
			w.produce(1, 3, 2, sqs)
			w.consume(1, 4, 1, sqs, hop.OpProcess)
		}, "4=connected"},
		{"deeper under the produce hop's parent", func(w *world) {
			w.plain(1, 1, 0)
			w.produce(1, 2, 1, sqs)
			w.plain(1, 3, 1)
			w.consume(1, 4, 3, sqs, hop.OpProcess)
		}, "4=connected"},
		{"a consumer that forwards is not connected by its own send", func(w *world) {
			w.plain(1, 1, 0) // a poll loop
			w.consume(1, 2, 1, sqs, hop.OpProcess)
			w.produce(1, 3, 2, sqs) // forwards to the next queue
			w.consume(1, 4, 1, sqs, hop.OpProcess)
		}, "2=internal 4=internal"},
		{"the consumer of a forwarded message is connected", func(w *world) {
			w.plain(1, 1, 0)
			w.consume(1, 2, 1, sqs, hop.OpProcess)
			w.produce(1, 3, 2, sqs)
			w.consume(1, 4, 3, sqs, hop.OpProcess)
		}, "2=internal 4=connected"},
		{"a produce hop of another system does not connect", func(w *world) {
			w.produce(1, 1, 0, kafka)
			w.consume(1, 2, 1, sqs, hop.OpProcess)
		}, "2=internal"},
		{"sns to sqs fan-out", func(w *world) {
			w.produce(1, 1, 0, sns)
			w.consume(1, 2, 1, sqs, hop.OpProcess)
		}, "2=connected"},
		{"sns connects sqs consumers only", func(w *world) {
			w.produce(1, 1, 0, sns)
			w.consume(1, 2, 1, kafka, hop.OpProcess)
			w.produce(1, 3, 0, sqs)
			w.consume(1, 4, 3, sns, hop.OpProcess)
		}, "2=internal 4=internal"},
		{"a produce hop in the same trace that shares no ancestor", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.consume(1, 2, 0, sqs, hop.OpProcess)
		}, "2=orphan"},
		{"producer in another trace, consumer a root", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.consume(2, 2, 0, sqs, hop.OpProcess)
		}, "2=orphan"},
		{"parent id set, parent not in the input", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.consume(2, 2, 77, sqs, hop.OpProcess)
		}, "2=orphan"},
		{"link to the produce hop", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.consume(2, 2, 0, sqs, hop.OpProcess, kit.Link(1, 1))
		}, "2=linked"},
		{"link to a produce hop of another system", func(w *world) {
			w.produce(1, 1, 0, sns)
			w.consume(2, 2, 0, kafka, hop.OpProcess, kit.Link(1, 1))
		}, "2=linked"},
		{"link to a span that is not in the input", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.consume(2, 2, 0, sqs, hop.OpProcess, kit.Link(9, 9))
		}, "2=linked_unseen"},
		{"link to a span in the input that is not a produce hop", func(w *world) {
			w.plain(1, 1, 0)
			w.produce(1, 2, 1, sqs)
			w.consume(2, 3, 0, sqs, hop.OpProcess, kit.Link(1, 1))
		}, "3=linked_unseen"},
		{"link with the right span id in the wrong trace", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.consume(2, 2, 0, sqs, hop.OpProcess, kit.Link(3, 1))
		}, "2=linked_unseen"},
		{"one unseen link and one to a produce hop", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.consume(2, 2, 0, sqs, hop.OpProcess, kit.Link(9, 9), kit.Link(1, 1))
		}, "2=linked"},
		{"links beat a missing parent", func(w *world) {
			w.consume(2, 2, 77, sqs, hop.OpProcess, kit.Link(9, 9))
		}, "2=linked_unseen"},
		{"parent in the input, no produce hop anywhere", func(w *world) {
			w.plain(1, 1, 0)
			w.consume(1, 2, 1, sqs, hop.OpProcess)
		}, "2=internal"},
		{"connected is tried before the links", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.consume(1, 2, 1, sqs, hop.OpProcess, kit.Link(9, 9))
		}, "2=connected"},
		{"a link is tried before internal", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.plain(2, 2, 0)
			w.consume(2, 3, 2, sqs, hop.OpProcess, kit.Link(1, 1))
			w.consume(2, 4, 2, sqs, hop.OpProcess, kit.Link(9, 9))
		}, "3=linked 4=linked_unseen"},
		{"a parent cycle is internal, whatever else holds", func(w *world) {
			w.produce(1, 1, 2, sqs)
			w.consume(1, 2, 1, sqs, hop.OpProcess)
			w.consume(1, 3, 3, sqs, hop.OpProcess, kit.Link(1, 1))
			w.consume(1, 4, 2, sqs, hop.OpProcess)
		}, "2=internal 3=internal 4=internal"},
		{"a receive span is a consumer when its service has no process span", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.consume(2, 2, 0, sqs, hop.OpReceive)
			w.plain(2, 3, 2)
		}, "2=orphan"},
		{"receive and process count once: orphan", func(w *world) {
			w.consume(2, 2, 0, sqs, hop.OpReceive)
			w.consume(2, 3, 2, sqs, hop.OpProcess)
		}, "3=orphan"},
		{"receive and process count once: the receive span's link", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.consume(2, 2, 0, sqs, hop.OpReceive, kit.Link(1, 1))
			w.consume(2, 3, 2, sqs, hop.OpProcess)
		}, "3=linked"},
		{"receive and process count once: unseen link on the receive span", func(w *world) {
			w.consume(2, 2, 0, sqs, hop.OpReceive, kit.Link(9, 9))
			w.consume(2, 3, 2, sqs, hop.OpProcess)
		}, "3=linked_unseen"},
		{"receive and process under a span of the consumer service", func(w *world) {
			w.plain(2, 1, 0)
			w.consume(2, 2, 1, sqs, hop.OpReceive)
			w.consume(2, 3, 2, sqs, hop.OpProcess)
		}, "3=internal"},
		{"receive and process under the produce hop", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.consume(1, 2, 1, sqs, hop.OpReceive)
			w.consume(1, 3, 2, sqs, hop.OpProcess)
		}, "3=connected"},
		{"a batch receive with two process spans", func(w *world) {
			w.produce(1, 1, 0, kafka)
			w.consume(2, 2, 0, kafka, hop.OpReceive, kit.Link(1, 1))
			w.consume(2, 3, 2, kafka, hop.OpProcess)
			w.consume(2, 4, 2, kafka, hop.OpProcess)
		}, "3=linked 4=linked"},
		{"a process span of another system leaves the receive span counted", func(w *world) {
			w.consume(2, 2, 0, sqs, hop.OpReceive)
			w.consume(2, 3, 2, kafka, hop.OpProcess)
		}, "2=orphan 3=internal"},
		{"only a process span replaces a receive span: receive under receive", func(w *world) {
			w.consume(2, 2, 0, sqs, hop.OpReceive)
			w.consume(2, 3, 2, sqs, hop.OpReceive)
		}, "2=orphan 3=internal"},
		{"a process span that is not a direct child inherits nothing from the receive span", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.consume(2, 2, 0, sqs, hop.OpReceive, kit.Link(1, 1))
			w.plain(2, 3, 2)
			w.consume(2, 4, 3, sqs, hop.OpProcess)
		}, "4=internal"},
		{"a receive span is not counted when its service has process spans for the destination", func(w *world) {
			w.produce(1, 1, 0, sqs)
			w.consume(2, 2, 0, sqs, hop.OpReceive, kit.Service("worker"))
			w.consume(3, 3, 0, sqs, hop.OpProcess, kit.Service("worker"), kit.Link(1, 1))
			w.consume(4, 4, 0, sqs, hop.OpReceive, kit.Service("worker"))
		}, "3=linked"},
		{"the process spans of another service leave a receive span counted", func(w *world) {
			w.consume(2, 2, 0, sqs, hop.OpReceive, kit.Service("worker-a"))
			w.consume(3, 3, 0, sqs, hop.OpProcess, kit.Service("worker-b"))
			w.consume(4, 4, 0, sqs, hop.OpReceive)
		}, "2=orphan 3=orphan 4=orphan"},
		{"the process spans of another destination leave a receive span counted", func(w *world) {
			w.consume(2, 2, 0, sqs, hop.OpReceive)
			w.consumeAt("payments", 3, 3, 0, sqs, hop.OpProcess)
			w.consumeAt("payments", 4, 4, 0, sqs, hop.OpReceive)
		}, "2=orphan 3=orphan"},
		{"a process span under a poll is classified on its own", func(w *world) {
			w.poll(2, 2, 0, sqs)
			w.consume(2, 3, 2, sqs, hop.OpProcess)
		}, "3=internal"},
	}
	for _, c := range cases {
		w := &world{}
		c.build(w)
		res := w.classify()
		if got := classes(res); got != c.want {
			t.Errorf("%s: classes %q; want %q", c.name, got, c.want)
		}
	}
}

func TestResultPartitionAndOrder(t *testing.T) {
	w := &world{}
	w.consume(3, 9, 0, kafka, hop.OpProcess)
	w.produce(1, 1, 0, sqs)
	w.poll(2, 5, 0, sqs)
	w.consume(1, 2, 1, sqs, hop.OpProcess)
	w.produce(1, 3, 0, kafka)
	w.consume(2, 6, 0, sqs, hop.OpReceive, kit.Link(1, 1), kit.Link(8, 8))
	w.consume(2, 7, 6, sqs, hop.OpProcess, kit.Link(7, 7))
	w.poll(2, 8, 0, kafka)
	res := w.classify()

	ids := func(hops []hop.Hop) string {
		var out []string
		for _, h := range hops {
			out = append(out, h.Span.SpanID)
		}
		return strings.Join(out, ",")
	}
	if got, want := ids(res.Producers), kit.S(1)+","+kit.S(3); got != want {
		t.Errorf("Producers = %s; want %s (input order)", got, want)
	}
	if got, want := ids(res.Polls), kit.S(5)+","+kit.S(8); got != want {
		t.Errorf("Polls = %s; want %s (input order)", got, want)
	}
	var consumers []hop.Hop
	for _, c := range res.Consumers {
		consumers = append(consumers, c.Hop)
	}
	if got, want := ids(consumers), kit.S(9)+","+kit.S(2)+","+kit.S(7); got != want {
		t.Fatalf("Consumers = %s; want %s (input order, the absorbed receive span left out)", got, want)
	}
	if len(res.Consumers[0].Links) != 0 || len(res.Consumers[1].Links) != 0 {
		t.Errorf("consumers without links: Links = %v, %v", res.Consumers[0].Links, res.Consumers[1].Links)
	}
	wantLinks := []otlp.Link{{TraceID: kit.T(7), SpanID: kit.S(7)}, {TraceID: kit.T(1), SpanID: kit.S(1)}, {TraceID: kit.T(8), SpanID: kit.S(8)}}
	got := res.Consumers[2].Links
	if len(got) != 3 || got[0] != wantLinks[0] || got[1] != wantLinks[1] || got[2] != wantLinks[2] {
		t.Errorf("Links of the process span = %v; want its own, then the absorbed receive span's: %v", got, wantLinks)
	}
	if res.Consumers[2].Class != classify.Linked {
		t.Errorf("the process span's class = %q; want linked through the receive span's link", res.Consumers[2].Class)
	}
	if res.Consumers[2].Hop.Operation != hop.OpProcess || res.Consumers[2].Hop.Destination != "orders" {
		t.Errorf("Consumer.Hop must be the hop as given: %+v", res.Consumers[2].Hop)
	}
}

func TestClassifyEmpty(t *testing.T) {
	res := classify.Classify(nil, graph.New(nil))
	if len(res.Producers) != 0 || len(res.Consumers) != 0 || len(res.Polls) != 0 {
		t.Errorf("Classify of nothing = %+v", res)
	}
}

func TestClassifyLargeTrace(t *testing.T) {
	// One trace: a root, 2000 produce hops under it and 2000 consumers under those.
	w := &world{}
	w.plain(1, 1, 0)
	const n = 2000
	for i := 0; i < n; i++ {
		w.produce(1, 10+2*i, 1, sqs)
		w.consume(1, 11+2*i, 10+2*i, sqs, hop.OpProcess)
	}
	res := w.classify()
	if len(res.Consumers) != n || len(res.Producers) != n {
		t.Fatalf("%d consumers, %d producers; want %d each", len(res.Consumers), len(res.Producers), n)
	}
	for _, c := range res.Consumers {
		if c.Class != classify.Connected {
			t.Fatalf("consumer %s: class %q; want connected", c.Hop.Span.SpanID, c.Class)
		}
	}
}
