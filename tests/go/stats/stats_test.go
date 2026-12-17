// Black-box tests of internal/stats (bead B08).
package stats_test

import (
	"errors"
	"path"
	"reflect"
	"strconv"
	"testing"

	"github.com/tripleWhammy/tracegap/internal/classify"
	"github.com/tripleWhammy/tracegap/internal/hop"
	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/internal/stats"
	"github.com/tripleWhammy/tracegap/tests/go/kit"
)

const (
	sqs   = "aws_sqs"
	sns   = "aws_sns"
	kafka = "kafka"
)

// builder makes a classify.Result with numbered spans.
type builder struct {
	res  classify.Result
	next int
}

func (b *builder) span(kind otlp.Kind) otlp.Span {
	b.next++
	return kit.Span(b.next, b.next, 0, kind)
}

func (b *builder) produce(system, dest, sdk string, n int) {
	for i := 0; i < n; i++ {
		h := kit.Hop(b.span(otlp.KindProducer), system, dest, hop.Produce, hop.OpSend)
		h.SDK = sdk
		b.res.Producers = append(b.res.Producers, h)
	}
}

func (b *builder) consume(system, dest, sdk string, class classify.Class, n int) {
	for i := 0; i < n; i++ {
		h := kit.Hop(b.span(otlp.KindConsumer), system, dest, hop.Consume, hop.OpProcess)
		h.SDK = sdk
		b.res.Consumers = append(b.res.Consumers, kit.Consumer(h, class))
	}
}

func (b *builder) poll(system, dest string, n int) {
	for i := 0; i < n; i++ {
		b.res.Polls = append(b.res.Polls, kit.Hop(b.span(otlp.KindClient), system, dest, hop.Poll, hop.OpReceive))
	}
}

func ptr(f float64) *float64 { return &f }

func limits(max *float64, min int) stats.Limits {
	return stats.Limits{MaxOrphanPct: max, MinConsumers: min}
}

func one(t *testing.T, s stats.Summary) stats.Destination {
	t.Helper()
	if len(s.Destinations) != 1 {
		t.Fatalf("%d destinations; want 1", len(s.Destinations))
	}
	return s.Destinations[0]
}

// pct renders a rate with one decimal. The value must be exactly the float64 nearest to that
// decimal (float64(tenths) / 10), so 33.3 passes and 33.33333 does not.
func pct(p *float64) string {
	if p == nil {
		return "nil"
	}
	s := strconv.FormatFloat(*p, 'f', 1, 64)
	if exact, err := strconv.ParseFloat(s, 64); err != nil || exact != *p {
		return strconv.FormatFloat(*p, 'g', -1, 64) + " (not rounded to one decimal)"
	}
	return s
}

func TestCounts(t *testing.T) {
	b := &builder{}
	b.produce(sqs, "orders", "go otelaws", 3)
	b.consume(sqs, "orders", "go otelaws", classify.Connected, 2)
	b.consume(sqs, "orders", "python botocore", classify.Linked, 1)
	b.consume(sqs, "orders", "go otelaws", classify.LinkedUnseen, 1)
	b.consume(sqs, "orders", "go otelaws", classify.Orphan, 4)
	b.consume(sqs, "orders", "java x", classify.Internal, 2)
	b.poll(sqs, "orders", 1)
	d := one(t, stats.Compute(b.res, nil, limits(nil, 1)))
	if d.System != sqs || d.Name != "orders" {
		t.Errorf("System, Name = %q, %q", d.System, d.Name)
	}
	got := [8]int{d.Produced, d.Consumed, d.Polls, d.Connected, d.Linked, d.LinkedUnseen, d.Orphan, d.Internal}
	if want := [8]int{3, 10, 1, 2, 1, 1, 4, 2}; got != want {
		t.Errorf("produced, consumed, polls, connected, linked, linked_unseen, orphan, internal = %v; want %v", got, want)
	}
	if pct(d.OrphanPct) != "50.0" {
		t.Errorf("OrphanPct = %s; want 50.0 (4 of 8: internal consumers are not in the rate)", pct(d.OrphanPct))
	}
	if d.Suppressed || d.OverLimit {
		t.Errorf("Suppressed %v, OverLimit %v; want false, false", d.Suppressed, d.OverLimit)
	}
	if !reflect.DeepEqual(d.ProduceSDKs, []string{"go otelaws"}) || !reflect.DeepEqual(d.ConsumeSDKs, []string{"go otelaws", "java x", "python botocore"}) {
		t.Errorf("SDKs = %v, %v; want sorted, each once", d.ProduceSDKs, d.ConsumeSDKs)
	}
	if len(d.Producers) != 3 || len(d.Consumers) != 10 {
		t.Fatalf("Producers %d, Consumers %d; want 3, 10", len(d.Producers), len(d.Consumers))
	}
	for i := range d.Producers {
		if d.Producers[i].Span.SpanID != b.res.Producers[i].Span.SpanID {
			t.Errorf("Producers[%d] is out of input order", i)
		}
	}
	for i := range d.Consumers {
		if d.Consumers[i].Hop.Span.SpanID != b.res.Consumers[i].Hop.Span.SpanID || d.Consumers[i].Class != b.res.Consumers[i].Class {
			t.Errorf("Consumers[%d] is out of input order", i)
		}
	}
	if d.Causes != nil {
		t.Errorf("Causes = %v; Compute leaves it nil", d.Causes)
	}
}

func TestOrphanPctRounding(t *testing.T) {
	cases := []struct {
		orphan, connected int
		want              string
	}{
		{1, 2, "33.3"},
		{2, 1, "66.7"},
		{1, 15, "6.3"},     // 6.25 rounds half up
		{1, 7, "12.5"},     // exact
		{1, 1999, "0.1"},   // 0.05 rounds half up
		{1, 2000, "0.0"},   // just under 0.05
		{3, 0, "100.0"},    // all orphans
		{0, 5, "0.0"},      // none
		{999, 1, "99.9"},   // exact
		{1999, 1, "100.0"}, // 99.95 rounds half up
		{29, 71, "29.0"},   // a value binary floating point holds badly
		{57, 43, "57.0"},
	}
	for _, c := range cases {
		b := &builder{}
		b.consume(kafka, "t", "x", classify.Orphan, c.orphan)
		b.consume(kafka, "t", "x", classify.Connected, c.connected)
		d := one(t, stats.Compute(b.res, nil, limits(nil, 0)))
		if got := pct(d.OrphanPct); got != c.want {
			t.Errorf("%d orphans of %d: OrphanPct = %s; want %s", c.orphan, c.orphan+c.connected, got, c.want)
		}
	}
}

func TestSuppression(t *testing.T) {
	b := &builder{}
	b.consume(sqs, "orders", "x", classify.Orphan, 5)
	d := one(t, stats.Compute(b.res, nil, limits(ptr(5), 20)))
	if !d.Suppressed || d.OrphanPct != nil || d.OverLimit {
		t.Errorf("5 consumers, min 20: Suppressed %v, OrphanPct %s, OverLimit %v; want true, nil, false", d.Suppressed, pct(d.OrphanPct), d.OverLimit)
	}
	if d.Orphan != 5 || d.Consumed != 5 {
		t.Errorf("a suppressed destination still counts: orphan %d, consumed %d", d.Orphan, d.Consumed)
	}
	s := stats.Compute(b.res, nil, limits(ptr(5), 20))
	if s.OverLimit() {
		t.Error("Summary.OverLimit() = true; a suppressed destination is never over the limit")
	}

	d = one(t, stats.Compute(b.res, nil, limits(ptr(5), 5)))
	if d.Suppressed || pct(d.OrphanPct) != "100.0" || !d.OverLimit {
		t.Errorf("5 consumers, min 5: Suppressed %v, OrphanPct %s, OverLimit %v; want false, 100.0, true", d.Suppressed, pct(d.OrphanPct), d.OverLimit)
	}
	d = one(t, stats.Compute(b.res, nil, limits(nil, 6)))
	if !d.Suppressed {
		t.Error("5 consumers, min 6: want suppressed")
	}
	for _, min := range []int{0, -3} {
		d = one(t, stats.Compute(b.res, nil, limits(nil, min)))
		if d.Suppressed || pct(d.OrphanPct) != "100.0" {
			t.Errorf("min %d: Suppressed %v, OrphanPct %s; want false, 100.0", min, d.Suppressed, pct(d.OrphanPct))
		}
	}
	// Internal consumers count towards the minimum: consumed is every counted consumer.
	b2 := &builder{}
	b2.consume(sqs, "orders", "x", classify.Internal, 19)
	b2.consume(sqs, "orders", "x", classify.Orphan, 1)
	d = one(t, stats.Compute(b2.res, nil, limits(ptr(5), 20)))
	if d.Suppressed || pct(d.OrphanPct) != "100.0" || !d.OverLimit {
		t.Errorf("19 internal and 1 orphan, min 20: Suppressed %v, OrphanPct %s, OverLimit %v; want false, 100.0, true", d.Suppressed, pct(d.OrphanPct), d.OverLimit)
	}
}

func TestNoRateWithoutCountedConsumers(t *testing.T) {
	b := &builder{}
	b.consume(sqs, "internal-consumers", "x", classify.Internal, 3)
	b.produce(sqs, "producers-only", "x", 4)
	b.poll(sqs, "polls-only", 2)
	s := stats.Compute(b.res, nil, limits(ptr(0), 0))
	if len(s.Destinations) != 3 {
		t.Fatalf("%d destinations; want 3 (a destination with only producers, or only polls, is still a row)", len(s.Destinations))
	}
	for _, d := range s.Destinations {
		if d.OrphanPct != nil || d.OverLimit || d.Suppressed {
			t.Errorf("%s: OrphanPct %s, OverLimit %v, Suppressed %v; want nil, false, false", d.Name, pct(d.OrphanPct), d.OverLimit, d.Suppressed)
		}
	}
	if d := s.Destinations[1]; d.Name != "polls-only" || d.Polls != 2 || d.Consumed != 0 || d.Produced != 0 {
		t.Errorf("polls-only row = %+v", d)
	}
	if s.OverLimit() {
		t.Error("Summary.OverLimit() = true")
	}
	// With a minimum, a destination without consumers is below it.
	s = stats.Compute(b.res, nil, limits(nil, 1))
	if d := s.Destinations[2]; d.Name != "producers-only" || !d.Suppressed {
		t.Errorf("producers-only with min 1: %+v; want suppressed", d)
	}
}

func TestOverLimit(t *testing.T) {
	cases := []struct {
		orphan, connected int
		max               *float64
		pct               string
		over              bool
	}{
		{1, 19, ptr(5), "5.0", false},       // at the limit is not over it
		{2, 18, ptr(5), "10.0", true},       // over
		{101, 1899, ptr(5), "5.1", true},    // 5.05 shows as 5.1
		{1009, 18991, ptr(5), "5.0", false}, // 5.045 shows as 5.0: the shown rate is compared
		{2, 18, nil, "10.0", false},         // no limit
		{0, 20, ptr(0), "0.0", false},       // limit 0, no orphan
		{1, 19, ptr(0), "5.0", true},        // limit 0, one orphan
		{20, 0, ptr(100), "100.0", false},   // limit 100 is never exceeded
		{1, 999, ptr(0.05), "0.1", true},    // a fractional limit
		{1, 1999, ptr(0.1), "0.1", false},   // 0.05 shows as 0.1, which is not over 0.1
	}
	for _, c := range cases {
		b := &builder{}
		b.consume(kafka, "t", "x", classify.Orphan, c.orphan)
		b.consume(kafka, "t", "x", classify.Connected, c.connected)
		s := stats.Compute(b.res, nil, limits(c.max, 20))
		d := one(t, s)
		if pct(d.OrphanPct) != c.pct || d.OverLimit != c.over || s.OverLimit() != c.over {
			t.Errorf("%d orphans of %d: OrphanPct %s, OverLimit %v, Summary.OverLimit %v; want %s, %v",
				c.orphan, c.orphan+c.connected, pct(d.OrphanPct), d.OverLimit, s.OverLimit(), c.pct, c.over)
		}
	}
}

func TestDestinationsAreSorted(t *testing.T) {
	b := &builder{}
	b.produce(kafka, "b", "x", 1)
	b.consume(sqs, "z", "x", classify.Orphan, 1)
	b.produce(sqs, "a", "x", 1)
	b.poll(sns, "t", 1)
	b.consume(sqs, "Z", "x", classify.Orphan, 1)
	b.consume(kafka, "b", "x", classify.Connected, 1)
	b.produce("aws_kinesis", hop.Unknown, "x", 1)
	s := stats.Compute(b.res, nil, limits(nil, 0))
	var got []string
	for _, d := range s.Destinations {
		got = append(got, d.System+"/"+d.Name)
	}
	want := []string{"aws_kinesis/unknown", "aws_sns/t", "aws_sqs/Z", "aws_sqs/a", "aws_sqs/z", "kafka/b"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("destinations = %v; want %v (by system, then name, in byte order)", got, want)
	}
}

func brk(system, dest string, producer, consumer int) classify.Break {
	return classify.Break{
		System: system, Destination: dest, MessageID: "m",
		ProducerTraceID: kit.T(producer), ProducerSpanID: kit.S(producer),
		ConsumerTraceID: kit.T(consumer), ConsumerSpanID: kit.S(consumer),
	}
}

func TestBreaksGoToTheirDestination(t *testing.T) {
	b := &builder{}
	b.produce(sqs, "orders", "x", 1)
	b.consume(sqs, "orders", "x", classify.Orphan, 1)
	b.consume(kafka, "clicks", "x", classify.Orphan, 1)
	breaks := []classify.Break{brk(sqs, "orders", 1, 30), brk(kafka, "clicks", 2, 5), brk(sqs, "orders", 1, 10), brk(sqs, "orders", 3, 20)}
	s := stats.Compute(b.res, breaks, limits(nil, 0))
	if len(s.Destinations) != 2 {
		t.Fatalf("%d destinations; want 2", len(s.Destinations))
	}
	orders, clicks := s.Destinations[0], s.Destinations[1]
	if len(clicks.Breaks) != 1 || clicks.Breaks[0] != breaks[1] {
		t.Errorf("kafka/clicks Breaks = %+v", clicks.Breaks)
	}
	if len(orders.Breaks) != 3 {
		t.Fatalf("aws_sqs/orders has %d breaks; want 3", len(orders.Breaks))
	}
	for i, consumer := range []int{10, 20, 30} {
		if orders.Breaks[i].ConsumerTraceID != kit.T(consumer) {
			t.Errorf("orders.Breaks[%d] has consumer trace %s; want %s (sorted by consumer trace id, then consumer span id)",
				i, orders.Breaks[i].ConsumerTraceID, kit.T(consumer))
		}
	}
}

func TestUnknownHops(t *testing.T) {
	b := &builder{}
	b.produce(sqs, hop.Unknown, "x", 2)
	b.consume(sqs, hop.Unknown, "x", classify.Orphan, 3)
	b.poll(sqs, hop.Unknown, 1)
	b.produce("aws_eventbridge", hop.Unknown, "x", 4)
	b.produce(sqs, "orders", "x", 7)
	s := stats.Compute(b.res, nil, limits(nil, 0))
	if got := s.UnknownHops(); got != 10 {
		t.Errorf("UnknownHops() = %d; want 10 (produced, consumed and polls of every destination named unknown)", got)
	}
	if got := (stats.Summary{}).UnknownHops(); got != 0 {
		t.Errorf("UnknownHops() of an empty summary = %d", got)
	}
}

func TestComputeEmpty(t *testing.T) {
	s := stats.Compute(classify.Result{}, nil, limits(ptr(5), 20))
	if len(s.Destinations) != 0 || s.OverLimit() || s.UnknownHops() != 0 {
		t.Errorf("Compute of nothing = %+v", s)
	}
}

func TestSelect(t *testing.T) {
	b := &builder{}
	b.consume(sqs, "orders", "x", classify.Orphan, 1)
	b.consume(sqs, "orders-dlq", "x", classify.Connected, 1)
	b.consume(sqs, hop.Unknown, "x", classify.Connected, 2)
	b.consume(kafka, "orders", "x", classify.Connected, 1)
	b.produce(sns, "events", "x", 1)
	full := stats.Compute(b.res, nil, limits(ptr(5), 1))
	if !full.OverLimit() || full.UnknownHops() != 2 {
		t.Fatalf("test setup: OverLimit %v, UnknownHops %d", full.OverLimit(), full.UnknownHops())
	}
	cases := []struct {
		name    string
		systems []string
		glob    string
		want    []string
		over    bool
		unknown int
	}{
		{"no filter", nil, "", []string{"aws_sns/events", "aws_sqs/orders", "aws_sqs/orders-dlq", "aws_sqs/unknown", "kafka/orders"}, true, 2},
		{"one system", []string{sqs}, "", []string{"aws_sqs/orders", "aws_sqs/orders-dlq", "aws_sqs/unknown"}, true, 2},
		{"two systems", []string{kafka, sns}, "", []string{"aws_sns/events", "kafka/orders"}, false, 0},
		{"a system with nothing", []string{"aws_kinesis"}, "", nil, false, 0},
		{"exact name", nil, "orders", []string{"aws_sqs/orders", "kafka/orders"}, true, 0},
		{"star", nil, "orders*", []string{"aws_sqs/orders", "aws_sqs/orders-dlq", "kafka/orders"}, true, 0},
		{"question mark and class", nil, "?rders-[a-d]lq", []string{"aws_sqs/orders-dlq"}, false, 0},
		{"system and glob", []string{kafka}, "ord*", []string{"kafka/orders"}, false, 0},
		{"glob that matches nothing", nil, "nope", nil, false, 0},
	}
	for _, c := range cases {
		got, err := stats.Select(full, c.systems, c.glob)
		if err != nil {
			t.Errorf("%s: unexpected error %v", c.name, err)
			continue
		}
		var names []string
		for _, d := range got.Destinations {
			names = append(names, d.System+"/"+d.Name)
		}
		if !reflect.DeepEqual(names, c.want) {
			t.Errorf("%s: destinations %v; want %v", c.name, names, c.want)
		}
		if got.OverLimit() != c.over || got.UnknownHops() != c.unknown {
			t.Errorf("%s: OverLimit %v, UnknownHops %d; want %v, %d", c.name, got.OverLimit(), got.UnknownHops(), c.over, c.unknown)
		}
	}
	if len(full.Destinations) != 5 {
		t.Errorf("Select changed its input: %d destinations left", len(full.Destinations))
	}
	for _, s := range []stats.Summary{full, {}} {
		if _, err := stats.Select(s, nil, "[a-"); !errors.Is(err, path.ErrBadPattern) {
			t.Errorf("Select with a malformed glob: err = %v; want path.ErrBadPattern, also when nothing is there to match", err)
		}
	}
}

func TestSampled(t *testing.T) {
	cases := []struct {
		state string
		want  bool
	}{
		{"", false},
		{"ot=th:c", true},
		{"ot=rv:6e6d1a75832a2f;th:8", true},
		{"ot=th:fd70a4;rv:6e6d1a75832a2f", true},
		{"vendor=1,ot=th:8", true},
		{"vendor=1 , ot=th:8 ,other=2", true},
		{"ot=th:0", false},   // threshold 0 keeps every span
		{"ot=th:000", false}, // the same
		{"ot=rv:6e6d1a75832a2f", false},
		{"ot=p:8;r:62", false}, // the older probability keys are not a threshold
		{"th=8", false},
		{"other=th:8", false},
		{"ot=xth:8", false},
		{"ot=th", false},
		{"ot=th:", false},
		{"congo=t61rcWkgMzE,rojo=00f067aa0ba902b7", false},
	}
	for _, c := range cases {
		spans := []otlp.Span{
			kit.Span(1, 1, 0, otlp.KindInternal),
			kit.Span(1, 2, 1, otlp.KindProducer, kit.TraceState(c.state)),
			kit.Span(1, 3, 1, otlp.KindInternal, kit.TraceState("vendor=x")),
		}
		if got := stats.Sampled(spans); got != c.want {
			t.Errorf("trace state %q: Sampled = %v; want %v", c.state, got, c.want)
		}
	}
	if stats.Sampled(nil) {
		t.Error("Sampled(nil) = true")
	}
}
