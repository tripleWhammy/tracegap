// Black-box tests of classify.ConfirmedBreaks (bead B07).
package confirmed_test

import (
	"testing"

	"github.com/tripleWhammy/tracegap/internal/classify"
	"github.com/tripleWhammy/tracegap/internal/hop"
	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/tests/go/kit"
)

const sqs = "aws_sqs"

func producer(trace, span int, system, dest, id string) hop.Hop {
	h := kit.Hop(kit.Span(trace, span, 0, otlp.KindProducer), system, dest, hop.Produce, hop.OpSend)
	h.MessageID = id
	return h
}

func consumer(trace, span int, system, dest, id string, class classify.Class, opts ...kit.Opt) classify.Consumer {
	h := kit.Hop(kit.Span(trace, span, 0, otlp.KindConsumer, opts...), system, dest, hop.Consume, hop.OpProcess)
	h.MessageID = id
	return kit.Consumer(h, class)
}

func TestConfirmedBreak(t *testing.T) {
	res := classify.Result{
		Producers: []hop.Hop{producer(1, 1, sqs, "orders", "m-1")},
		Consumers: []classify.Consumer{consumer(2, 2, sqs, "orders", "m-1", classify.Orphan)},
	}
	got := classify.ConfirmedBreaks(res)
	want := classify.Break{
		System: sqs, Destination: "orders", MessageID: "m-1",
		ProducerTraceID: kit.T(1), ProducerSpanID: kit.S(1),
		ConsumerTraceID: kit.T(2), ConsumerSpanID: kit.S(2),
	}
	if len(got) != 1 || got[0] != want {
		t.Errorf("ConfirmedBreaks = %+v; want [%+v]", got, want)
	}
}

func TestNoBreak(t *testing.T) {
	cases := []struct {
		name string
		res  classify.Result
	}{
		{"same trace", classify.Result{
			Producers: []hop.Hop{producer(1, 1, sqs, "orders", "m-1")},
			Consumers: []classify.Consumer{consumer(1, 2, sqs, "orders", "m-1", classify.Internal)},
		}},
		{"another destination", classify.Result{
			Producers: []hop.Hop{producer(1, 1, sqs, "orders", "m-1")},
			Consumers: []classify.Consumer{consumer(2, 2, sqs, "payments", "m-1", classify.Orphan)},
		}},
		{"another system", classify.Result{
			Producers: []hop.Hop{producer(1, 1, "aws_sns", "orders", "m-1")},
			Consumers: []classify.Consumer{consumer(2, 2, sqs, "orders", "m-1", classify.Orphan)},
		}},
		{"another message id", classify.Result{
			Producers: []hop.Hop{producer(1, 1, sqs, "orders", "m-1")},
			Consumers: []classify.Consumer{consumer(2, 2, sqs, "orders", "m-2", classify.Orphan)},
		}},
		{"no message id on either side", classify.Result{
			Producers: []hop.Hop{producer(1, 1, sqs, "orders", "")},
			Consumers: []classify.Consumer{consumer(2, 2, sqs, "orders", "", classify.Orphan)},
		}},
		{"a link to the producer span", classify.Result{
			Producers: []hop.Hop{producer(1, 1, sqs, "orders", "m-1")},
			Consumers: []classify.Consumer{consumer(2, 2, sqs, "orders", "m-1", classify.Linked, kit.Link(1, 1))},
		}},
		{"a link to another span of the producer's trace", classify.Result{
			Producers: []hop.Hop{producer(1, 1, sqs, "orders", "m-1")},
			Consumers: []classify.Consumer{consumer(2, 2, sqs, "orders", "m-1", classify.LinkedUnseen, kit.Link(1, 55))},
		}},
		{"one of the producers of the message is in the consumer's trace", classify.Result{
			Producers: []hop.Hop{producer(1, 1, sqs, "orders", "m-1"), producer(2, 3, sqs, "orders", "m-1")},
			Consumers: []classify.Consumer{consumer(2, 2, sqs, "orders", "m-1", classify.Connected)},
		}},
		{"a link into the trace of the second producer of the message", classify.Result{
			Producers: []hop.Hop{producer(1, 1, sqs, "orders", "m-1"), producer(3, 3, sqs, "orders", "m-1")},
			Consumers: []classify.Consumer{consumer(2, 2, sqs, "orders", "m-1", classify.LinkedUnseen, kit.Link(3, 77))},
		}},
		{"a poll is not a consumer", classify.Result{
			Producers: []hop.Hop{producer(1, 1, sqs, "orders", "m-1")},
			Polls:     []hop.Hop{consumer(2, 2, sqs, "orders", "m-1", classify.Orphan).Hop},
		}},
		{"nothing", classify.Result{}},
	}
	for _, c := range cases {
		if got := classify.ConfirmedBreaks(c.res); len(got) != 0 {
			t.Errorf("%s: ConfirmedBreaks = %+v; want none", c.name, got)
		}
	}
}

func TestBreakUsesTheLinksOfTheConsumerNotOfItsSpan(t *testing.T) {
	// Consumer.Links holds the links of an absorbed receive span too: they count.
	c := consumer(2, 2, sqs, "orders", "m-1", classify.Linked)
	c.Links = []otlp.Link{{TraceID: kit.T(1), SpanID: kit.S(1)}}
	res := classify.Result{Producers: []hop.Hop{producer(1, 1, sqs, "orders", "m-1")}, Consumers: []classify.Consumer{c}}
	if got := classify.ConfirmedBreaks(res); len(got) != 0 {
		t.Errorf("ConfirmedBreaks = %+v; want none: Consumer.Links links the two", got)
	}
}

func TestBreakDespiteALinkElsewhere(t *testing.T) {
	res := classify.Result{
		Producers: []hop.Hop{producer(1, 1, sqs, "orders", "m-1")},
		Consumers: []classify.Consumer{consumer(2, 2, sqs, "orders", "m-1", classify.LinkedUnseen, kit.Link(9, 9))},
	}
	if got := classify.ConfirmedBreaks(res); len(got) != 1 {
		t.Errorf("ConfirmedBreaks = %+v; want one: the link points at a third trace", got)
	}
}

func TestOneBreakPerConsumerInConsumerOrder(t *testing.T) {
	res := classify.Result{
		Producers: []hop.Hop{
			producer(5, 50, sqs, "orders", "m-2"),
			producer(3, 30, sqs, "orders", "m-1"),
			producer(1, 10, sqs, "orders", "m-1"),
			producer(6, 60, "kafka", "clicks", "m-1"),
		},
		Consumers: []classify.Consumer{
			consumer(8, 80, sqs, "orders", "m-1", classify.Orphan),
			consumer(7, 70, "kafka", "clicks", "m-1", classify.Internal),
			consumer(9, 90, sqs, "orders", "m-2", classify.LinkedUnseen),
			consumer(4, 40, sqs, "orders", "m-1", classify.Orphan),
			consumer(2, 20, sqs, "orders", "m-3", classify.Orphan),
		},
	}
	got := classify.ConfirmedBreaks(res)
	type pair struct{ producer, consumer string }
	want := []pair{{kit.S(30), kit.S(80)}, {kit.S(60), kit.S(70)}, {kit.S(50), kit.S(90)}, {kit.S(30), kit.S(40)}}
	if len(got) != len(want) {
		t.Fatalf("ConfirmedBreaks returned %d breaks; want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].ProducerSpanID != w.producer || got[i].ConsumerSpanID != w.consumer {
			t.Errorf("break %d: producer %s, consumer %s; want %s, %s (consumer order; the first producer in input order)",
				i, got[i].ProducerSpanID, got[i].ConsumerSpanID, w.producer, w.consumer)
		}
	}
	if got[1].System != "kafka" || got[1].Destination != "clicks" || got[1].ProducerTraceID != kit.T(6) || got[1].ConsumerTraceID != kit.T(7) {
		t.Errorf("break 1 = %+v", got[1])
	}
}
