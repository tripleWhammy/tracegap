// Black-box tests of internal/cause (bead B09).
package cause_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/tripleWhammy/tracegap/internal/cause"
	"github.com/tripleWhammy/tracegap/internal/classify"
	"github.com/tripleWhammy/tracegap/internal/hop"
	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/internal/stats"
	"github.com/tripleWhammy/tracegap/tests/go/kit"
)

const (
	sqs     = "aws_sqs"
	sns     = "aws_sns"
	kafka   = "kafka"
	otelaws = "go.opentelemetry.io/contrib/instrumentation/github.com/aws/aws-sdk-go-v2/otelaws"
)

var ruleIDs = []string{
	"producer-headers-only", "xray-header-only", "sns-to-sqs-envelope", "lambda-batch-no-links",
	"receive-without-process", "no-producer-seen", "destination-unknown",
}

var next int

// producer builds a produce hop on its own trace.
func producer(kind otlp.Kind, lang, scope string) hop.Hop {
	next++
	return kit.Hop(kit.Span(next, next, 0, kind, kit.Lang(lang), kit.Scope(scope)), "", "", hop.Produce, hop.OpSend)
}

// consumer builds a counted consumer on its own trace. parent is 0 for a span without a parent id.
func consumer(class classify.Class, op, lang string, parent int, opts ...kit.Opt) classify.Consumer {
	next++
	s := kit.Span(next, next, parent, otlp.KindConsumer, append([]kit.Opt{kit.Lang(lang)}, opts...)...)
	return kit.Consumer(kit.Hop(s, "", "", hop.Consume, op), class)
}

func times[T any](n int, f func() T) []T {
	out := make([]T, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, f())
	}
	return out
}

// dest builds a destination the way stats.Compute would, from its producers and consumers.
func dest(system, name string, producers []hop.Hop, consumers []classify.Consumer) stats.Destination {
	d := stats.Destination{System: system, Name: name, Produced: len(producers), Consumed: len(consumers)}
	for _, p := range producers {
		p.System, p.Destination = system, name
		d.Producers = append(d.Producers, p)
	}
	for _, c := range consumers {
		c.Hop.System, c.Hop.Destination = system, name
		d.Consumers = append(d.Consumers, c)
		switch c.Class {
		case classify.Connected:
			d.Connected++
		case classify.Linked:
			d.Linked++
		case classify.LinkedUnseen:
			d.LinkedUnseen++
		case classify.Orphan:
			d.Orphan++
		case classify.Internal:
			d.Internal++
		}
	}
	return d
}

// A plain producer and a plain orphan: no rule is about either.
func plainProducer() hop.Hop {
	return producer(otlp.KindProducer, "python", "opentelemetry.instrumentation.kafka")
}

func plainOrphan() classify.Consumer {
	return consumer(classify.Orphan, hop.OpProcess, "python", 0)
}

func eval(d stats.Destination, others ...stats.Destination) []string {
	return cause.Evaluate(d, stats.Summary{Destinations: append([]stats.Destination{d}, others...)})
}

func has(ids []string, id string) bool {
	for _, x := range ids {
		if x == id {
			return true
		}
	}
	return false
}

func TestRulesTable(t *testing.T) {
	rules := cause.Rules()
	if len(rules) != len(ruleIDs) {
		t.Fatalf("Rules() has %d rules; want %d", len(rules), len(ruleIDs))
	}
	for i, r := range rules {
		if r.ID != ruleIDs[i] {
			t.Errorf("rule %d is %q; want %q (table order)", i, r.ID, ruleIDs[i])
		}
		if !strings.HasPrefix(r.Check, "Possible cause: ") || len(r.Check) < len("Possible cause: ")+20 {
			t.Errorf("%s: Check = %q; it begins \"Possible cause: \" and says what to check", r.ID, r.Check)
		}
		for field, text := range map[string]string{"Condition": r.Condition, "Meaning": r.Meaning, "Check": r.Check} {
			if strings.TrimSpace(text) == "" || text != strings.TrimSpace(text) {
				t.Errorf("%s: %s is empty or has outer white space: %q", r.ID, field, text)
			}
			if strings.ContainsAny(text, "\n\r\t|") {
				t.Errorf("%s: %s must be one line without a | character: %q", r.ID, field, text)
			}
			if len(text) > 300 {
				t.Errorf("%s: %s is %d bytes; at most 300", r.ID, field, len(text))
			}
		}
	}
	mentions := map[string]string{
		"producer-headers-only":   "opentelemetry-go-contrib #1613",
		"xray-header-only":        "AWSTraceHeader",
		"sns-to-sqs-envelope":     "raw message delivery",
		"lambda-batch-no-links":   "link",
		"receive-without-process": "process span",
		"no-producer-seen":        "Collector",
		"destination-unknown":     "destination",
	}
	for _, r := range rules {
		if m := mentions[r.ID]; !strings.Contains(r.Check, m) {
			t.Errorf("%s: Check must mention %q: %q", r.ID, m, r.Check)
		}
	}
	rules[0].ID = "changed"
	if cause.Rules()[0].ID != ruleIDs[0] {
		t.Error("changing the result of Rules() changed the table")
	}
	if cause.Unexplained != "unexplained" {
		t.Errorf("Unexplained = %q", cause.Unexplained)
	}
}

func TestLookup(t *testing.T) {
	for i, id := range ruleIDs {
		r, ok := cause.Lookup(id)
		if !ok || !reflect.DeepEqual(r, cause.Rules()[i]) {
			t.Errorf("Lookup(%q) = %+v, %v; want the table row", id, r, ok)
		}
	}
	r, ok := cause.Lookup("unexplained")
	if !ok || r.ID != "unexplained" || !strings.HasPrefix(r.Check, "Possible cause: ") || r.Condition == "" || r.Meaning == "" {
		t.Errorf("Lookup(\"unexplained\") = %+v, %v; it has an entry of its own", r, ok)
	}
	for _, id := range []string{"", "nope", "Producer-Headers-Only", " producer-headers-only"} {
		if r, ok := cause.Lookup(id); ok {
			t.Errorf("Lookup(%q) = %+v; want not found", id, r)
		}
	}
}

func TestExplain(t *testing.T) {
	for _, id := range append([]string{"unexplained"}, ruleIDs...) {
		r, _ := cause.Lookup(id)
		got, err := cause.Explain(id)
		want := r.Check + "\n\nRule: " + r.ID + "\nCondition: " + r.Condition + "\nMeaning: " + r.Meaning + "\n"
		if err != nil || got != want {
			t.Errorf("Explain(%q) = %q, %v; want %q", id, got, err, want)
		}
		if !strings.HasPrefix(got, "Possible cause: ") {
			t.Errorf("Explain(%q) does not begin \"Possible cause: \"", id)
		}
	}
	for _, id := range []string{"", "nope"} {
		if got, err := cause.Explain(id); !errors.Is(err, cause.ErrUnknownRule) || got != "" {
			t.Errorf("Explain(%q) = %q, %v; want \"\", ErrUnknownRule", id, got, err)
		}
	}
}

func TestProducerHeadersOnly(t *testing.T) {
	const id = "producer-headers-only"
	goSend := func() hop.Hop { return producer(otlp.KindClient, "go", otelaws) }
	yes := dest(sqs, "orders", times(3, goSend), times(3, plainOrphan))
	if !has(eval(yes), id) {
		t.Errorf("go otelaws CLIENT producers and orphan consumers: %v; want %s", eval(yes), id)
	}
	mixedOrphans := dest(sqs, "orders", times(2, goSend),
		[]classify.Consumer{plainOrphan(), consumer(classify.Connected, hop.OpProcess, "go", 0)})
	if !has(eval(mixedOrphans), id) {
		t.Errorf("one orphan is enough: %v", eval(mixedOrphans))
	}
	no := map[string]stats.Destination{
		"no orphan":   dest(sqs, "orders", times(3, goSend), times(3, func() classify.Consumer { return consumer(classify.Internal, hop.OpProcess, "go", 0) })),
		"no producer": dest(sqs, "orders", nil, times(3, plainOrphan)),
		"one producer of PRODUCER kind": dest(sqs, "orders",
			append(times(2, goSend), producer(otlp.KindProducer, "go", otelaws)), times(3, plainOrphan)),
		"one producer of another scope": dest(sqs, "orders",
			append(times(2, goSend), producer(otlp.KindClient, "go", "example.org/mylib")), times(3, plainOrphan)),
		"a scope that only ends in the letters": dest(sqs, "orders",
			[]hop.Hop{producer(otlp.KindClient, "go", "example.org/nototelaws")}, times(3, plainOrphan)),
	}
	for name, d := range no {
		if has(eval(d), id) {
			t.Errorf("%s: %v; want no %s", name, eval(d), id)
		}
	}
	bare := dest(sqs, "orders", []hop.Hop{producer(otlp.KindClient, "go", "otelaws")}, times(1, plainOrphan))
	if !has(eval(bare), id) {
		t.Errorf("a scope that is exactly \"otelaws\": %v; want %s", eval(bare), id)
	}
}

func TestXrayHeaderOnly(t *testing.T) {
	const id = "xray-header-only"
	javaSend := func() hop.Hop { return producer(otlp.KindProducer, "java", "io.opentelemetry.aws-sdk-2.2") }
	pyOrphan := func() classify.Consumer { return consumer(classify.Orphan, hop.OpProcess, "python", 0) }
	javaOrphan := func() classify.Consumer { return consumer(classify.Orphan, hop.OpProcess, "java", 0) }
	yes := map[string]stats.Destination{
		"java producers, python orphans":     dest(sqs, "orders", times(2, javaSend), times(2, pyOrphan)),
		"one orphan of another sdk":          dest(sqs, "orders", times(2, javaSend), append(times(2, javaOrphan), pyOrphan())),
		"an orphan with no sdk language set": dest(sqs, "orders", times(2, javaSend), []classify.Consumer{consumer(classify.Orphan, hop.OpProcess, "", 0)}),
	}
	for name, d := range yes {
		if !has(eval(d), id) {
			t.Errorf("%s: %v; want %s", name, eval(d), id)
		}
	}
	no := map[string]stats.Destination{
		"every orphan is java":        dest(sqs, "orders", times(2, javaSend), times(2, javaOrphan)),
		"one producer is not java":    dest(sqs, "orders", append(times(2, javaSend), plainProducer()), times(2, pyOrphan)),
		"no producer":                 dest(sqs, "orders", nil, times(2, pyOrphan)),
		"python consumers, no orphan": dest(sqs, "orders", times(2, javaSend), times(2, func() classify.Consumer { return consumer(classify.Connected, hop.OpProcess, "python", 0) })),
	}
	for name, d := range no {
		if has(eval(d), id) {
			t.Errorf("%s: %v; want no %s", name, eval(d), id)
		}
	}
}

func TestSNSToSQSEnvelope(t *testing.T) {
	const id = "sns-to-sqs-envelope"
	topic := dest(sns, "order-events", times(2, plainProducer), nil)
	queue := dest(sqs, "orders", nil, times(2, plainOrphan))
	if got := eval(queue, topic); !has(got, id) {
		t.Errorf("sns producers, an sqs destination with orphans and no producer: %v; want %s", got, id)
	}
	if got := eval(queue); has(got, id) {
		t.Errorf("no sns destination in the summary: %v; want no %s", got, id)
	}
	if got := eval(queue, dest(sns, "order-events", nil, nil)); has(got, id) {
		t.Errorf("an sns destination without producers: %v; want no %s", got, id)
	}
	if got := eval(dest(sqs, "orders", times(1, plainProducer), times(2, plainOrphan)), topic); has(got, id) {
		t.Errorf("the queue has producers of its own: %v; want no %s", got, id)
	}
	if got := eval(dest(kafka, "orders", nil, times(2, plainOrphan)), topic); has(got, id) {
		t.Errorf("a kafka destination: %v; want no %s", got, id)
	}
	connected := dest(sqs, "orders", nil, times(2, func() classify.Consumer { return consumer(classify.Connected, hop.OpProcess, "python", 0) }))
	if got := eval(connected, topic); has(got, id) {
		t.Errorf("no orphan: %v; want no %s", got, id)
	}
}

func TestLambdaBatchNoLinks(t *testing.T) {
	const id = "lambda-batch-no-links"
	lambda := func(class classify.Class, trigger string, parent int) classify.Consumer {
		c := consumer(class, hop.OpProcess, "nodejs", parent)
		c.Hop.Trigger = trigger
		return c
	}
	yes := dest(sqs, "orders", times(1, plainProducer), []classify.Consumer{plainOrphan(), lambda(classify.Orphan, "pubsub", 0)})
	if !has(eval(yes), id) {
		t.Errorf("an orphan root with faas.trigger pubsub: %v; want %s", eval(yes), id)
	}
	no := map[string]stats.Destination{
		"the orphan has a parent id (its parent is missing)": dest(sqs, "orders", times(1, plainProducer), []classify.Consumer{lambda(classify.Orphan, "pubsub", 77)}),
		"another trigger":                  dest(sqs, "orders", times(1, plainProducer), []classify.Consumer{lambda(classify.Orphan, "http", 0)}),
		"no trigger":                       dest(sqs, "orders", times(1, plainProducer), []classify.Consumer{lambda(classify.Orphan, "", 0)}),
		"a pubsub root that is not orphan": dest(sqs, "orders", times(1, plainProducer), []classify.Consumer{lambda(classify.LinkedUnseen, "pubsub", 0), plainOrphan()}),
	}
	for name, d := range no {
		if has(eval(d), id) {
			t.Errorf("%s: %v; want no %s", name, eval(d), id)
		}
	}
}

func TestReceiveWithoutProcess(t *testing.T) {
	const id = "receive-without-process"
	recv := func(class classify.Class) classify.Consumer { return consumer(class, hop.OpReceive, "java", 0) }
	proc := func(class classify.Class) classify.Consumer { return consumer(class, hop.OpProcess, "java", 0) }
	yes := map[string]stats.Destination{
		"orphan receive spans":                         dest(kafka, "clicks", times(1, plainProducer), []classify.Consumer{recv(classify.Orphan), recv(classify.Orphan)}),
		"receive spans with unseen links":              dest(kafka, "clicks", times(1, plainProducer), []classify.Consumer{recv(classify.LinkedUnseen)}),
		"one of several receive spans":                 dest(kafka, "clicks", times(1, plainProducer), []classify.Consumer{recv(classify.Linked), recv(classify.Orphan)}),
		"next to the process spans of another service": dest(kafka, "clicks", times(1, plainProducer), []classify.Consumer{recv(classify.Orphan), proc(classify.Connected)}),
		"no producer in the input at all":              dest(kafka, "clicks", nil, []classify.Consumer{recv(classify.Orphan)}),
	}
	for name, d := range yes {
		if !has(eval(d), id) {
			t.Errorf("%s: %v; want %s", name, eval(d), id)
		}
	}
	no := map[string]stats.Destination{
		"only process spans":              dest(kafka, "clicks", times(1, plainProducer), []classify.Consumer{proc(classify.Orphan)}),
		"receive spans that are linked":   dest(kafka, "clicks", times(1, plainProducer), []classify.Consumer{recv(classify.Linked), recv(classify.Connected)}),
		"receive spans that are internal": dest(kafka, "clicks", times(1, plainProducer), []classify.Consumer{recv(classify.Internal)}),
		"no consumer":                     dest(kafka, "clicks", times(1, plainProducer), nil),
	}
	for name, d := range no {
		if has(eval(d), id) {
			t.Errorf("%s: %v; want no %s", name, eval(d), id)
		}
	}
}

func TestNoProducerSeen(t *testing.T) {
	const id = "no-producer-seen"
	of := func(classes ...classify.Class) []classify.Consumer {
		var out []classify.Consumer
		for _, c := range classes {
			out = append(out, consumer(c, hop.OpProcess, "python", 0))
		}
		return out
	}
	yes := map[string]stats.Destination{
		"orphans, no producer":             dest(kafka, "clicks", nil, of(classify.Orphan, classify.Orphan)),
		"internal and unseen, no producer": dest(kafka, "clicks", nil, of(classify.Internal, classify.LinkedUnseen)),
	}
	for name, d := range yes {
		if !has(eval(d), id) {
			t.Errorf("%s: %v; want %s", name, eval(d), id)
		}
	}
	no := map[string]stats.Destination{
		"a producer was seen":     dest(kafka, "clicks", times(1, plainProducer), of(classify.Orphan)),
		"no consumer either":      dest(kafka, "clicks", nil, nil),
		"a consumer is connected": dest(sqs, "orders", nil, of(classify.Connected, classify.Orphan)),
		"a consumer is linked":    dest(sqs, "orders", nil, of(classify.Linked, classify.Orphan)),
	}
	for name, d := range no {
		if has(eval(d), id) {
			t.Errorf("%s: %v; want no %s", name, eval(d), id)
		}
	}
}

func TestDestinationUnknown(t *testing.T) {
	const id = "destination-unknown"
	connected := func() classify.Consumer { return consumer(classify.Connected, hop.OpProcess, "python", 0) }
	unknown := dest("aws_eventbridge", hop.Unknown, times(2, plainProducer), times(1, connected)) // 3 hops
	named := func(n int) stats.Destination { return dest("aws_eventbridge", "default", times(n, plainProducer), nil) }
	if got := eval(unknown, named(2)); !has(got, id) {
		t.Errorf("3 of the system's 5 hops have no destination: %v; want %s", got, id)
	}
	if got := eval(unknown); !has(got, id) {
		t.Errorf("every hop of the system has no destination: %v; want %s", got, id)
	}
	if got := eval(unknown, named(3)); has(got, id) {
		t.Errorf("exactly half (3 of 6) is not over half: %v; want no %s", got, id)
	}
	if got := eval(unknown, named(2), dest(kafka, "clicks", times(50, plainProducer), nil)); !has(got, id) {
		t.Errorf("hops of another system do not count: %v; want %s", got, id)
	}
	if got := eval(named(2), unknown); has(got, id) {
		t.Errorf("the rule is for the destination named unknown, not for its named neighbour: %v", got)
	}
	withPolls := unknown
	withPolls.Polls = 4 // 7 hops without a destination
	if got := eval(withPolls, named(6)); !has(got, id) {
		t.Errorf("polls count as hops (7 of 13): %v; want %s", got, id)
	}
}

func TestEvaluateOrderAndUnexplained(t *testing.T) {
	// The go broken shape: otelaws CLIENT sends, orphan receive spans, no process span.
	goBroken := dest(sqs, "orders",
		times(3, func() hop.Hop { return producer(otlp.KindClient, "go", otelaws) }),
		times(3, func() classify.Consumer { return consumer(classify.Orphan, hop.OpReceive, "go", 0) }))
	if got, want := eval(goBroken), []string{"producer-headers-only", "receive-without-process"}; !reflect.DeepEqual(got, want) {
		t.Errorf("go broken shape: %v; want %v (table order)", got, want)
	}
	unexplained := dest(kafka, "clicks", times(2, plainProducer), times(2, plainOrphan))
	if got := eval(unexplained); !reflect.DeepEqual(got, []string{"unexplained"}) {
		t.Errorf("orphans that match no rule: %v; want [unexplained]", got)
	}
	healthy := dest(kafka, "clicks", times(2, plainProducer),
		times(2, func() classify.Consumer { return consumer(classify.Connected, hop.OpProcess, "python", 0) }))
	if got := eval(healthy); got == nil || len(got) != 0 {
		t.Errorf("no orphan, no rule: %#v; want an empty list that is not nil", got)
	}
	// A rule that holds, whatever it is about, means the destination is not unexplained.
	unknown := dest(kafka, hop.Unknown, times(2, plainProducer), times(2, plainOrphan))
	if got := eval(unknown); !reflect.DeepEqual(got, []string{"destination-unknown"}) {
		t.Errorf("orphans at a destination named unknown: %v; want [destination-unknown]", got)
	}
}

func TestAnnotate(t *testing.T) {
	in := stats.Summary{Destinations: []stats.Destination{
		dest(kafka, "a", times(2, plainProducer), times(2, plainOrphan)),
		dest(kafka, "b", times(2, plainProducer), nil),
		dest(sqs, "c", nil, times(1, plainOrphan)),
	}}
	out := cause.Annotate(in)
	if len(out.Destinations) != 3 {
		t.Fatalf("Annotate returned %d destinations; want 3", len(out.Destinations))
	}
	want := [][]string{{"unexplained"}, {}, {"no-producer-seen"}}
	for i, d := range out.Destinations {
		if d.Name != in.Destinations[i].Name || d.Produced != in.Destinations[i].Produced {
			t.Errorf("destination %d changed: %s", i, d.Name)
		}
		if d.Causes == nil || !reflect.DeepEqual(d.Causes, want[i]) {
			t.Errorf("%s: Causes = %#v; want %#v (never nil)", d.Name, d.Causes, want[i])
		}
	}
	for _, d := range in.Destinations {
		if d.Causes != nil {
			t.Errorf("Annotate changed its input: %s has Causes %v", d.Name, d.Causes)
		}
	}
	if got := cause.Annotate(stats.Summary{}); len(got.Destinations) != 0 {
		t.Errorf("Annotate of an empty summary = %+v", got)
	}
}
