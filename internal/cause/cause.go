// Package cause holds the cause rule table and evaluates it for a destination.
package cause

import (
	"errors"
	"fmt"
	"strings"

	"github.com/tripleWhammy/tracegap/internal/classify"
	"github.com/tripleWhammy/tracegap/internal/hop"
	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/internal/semconv"
	"github.com/tripleWhammy/tracegap/internal/stats"
)

// Unexplained is the cause of a destination that has orphans and matches no rule.
const Unexplained = "unexplained"

// ErrUnknownRule is wrapped by the error Explain returns for an id that is not in the table.
var ErrUnknownRule = errors.New("cause: unknown rule")

// Rule is one row of the cause table. Every field is one line of text.
type Rule struct {
	ID        string
	Condition string // when the rule holds, in words
	Meaning   string // what it means
	Check     string // what to check; begins "Possible cause: "
}

// row is a rule with the predicate that decides it.
type row struct {
	rule  Rule
	holds func(d stats.Destination, s stats.Summary) bool
}

// table is the cause table, in order. It is built on each call so that no
// caller can change it.
func table() []row {
	return []row{
		{Rule{
			ID:        "producer-headers-only",
			Condition: "The destination has orphan consumers and producers, and every producer is a CLIENT span from the Go otelaws instrumentation scope.",
			Meaning:   "The Go AWS SDK instrumentation puts trace context in HTTP headers, not in message attributes, so consumers cannot extract it.",
			Check:     "Possible cause: the producer uses otelaws, which does not inject context into message attributes (opentelemetry-go-contrib #1613); inject it into the message attributes yourself.",
		}, producerHeadersOnly},
		{Rule{
			ID:        "xray-header-only",
			Condition: "The destination has orphan consumers and producers, every producer is a Java SDK, and some orphan consumer is not.",
			Meaning:   "The Java AWS SDK instrumentation propagates context in the X-Ray header unless message-attribute injection is enabled, and other SDKs do not read it.",
			Check:     "Possible cause: the Java producer sends context only in the AWSTraceHeader system attribute; enable message-attribute injection in the Java instrumentation or read AWSTraceHeader in the consumer.",
		}, xrayHeaderOnly},
		{Rule{
			ID:        "sns-to-sqs-envelope",
			Condition: "An SQS destination has orphan consumers and no producer, and the input has an SNS destination with producers.",
			Meaning:   "With raw message delivery off, the message attributes arrive inside the SNS envelope in the body, and the consumer must read them there.",
			Check:     "Possible cause: the SNS subscription has raw message delivery off; turn raw message delivery on, or extract context from the attributes inside the SNS envelope.",
		}, snsToSQSEnvelope},
		{Rule{
			ID:        "lambda-batch-no-links",
			Condition: "An orphan consumer has faas.trigger pubsub and no parent span id, or its parent is a root SERVER span of the same service with faas.trigger pubsub (a function wrapper).",
			Meaning:   "An event source mapping hands a batch of messages to the function, which starts one root span for the batch instead of linking to each message.",
			Check:     "Possible cause: the function handles a batch without links; add one span link per message from the context in its attributes.",
		}, lambdaBatchNoLinks},
		{Rule{
			ID:        "receive-without-process",
			Condition: "A consumer is a receive span classed orphan or linked_unseen.",
			Meaning:   "Context is extracted when a message is processed, and the application starts no process span for the messages it receives.",
			Check:     "Possible cause: the consumer receives messages but starts no process span; start a process span per message from the context the message carries.",
		}, receiveWithoutProcess},
		{Rule{
			ID:        "no-producer-seen",
			Condition: "The destination has consumers, no producer, and no consumer that is connected or linked.",
			Meaning:   "The producer does not export its spans to this Collector, or its spans are sampled out.",
			Check:     "Possible cause: the producer's spans are missing; check that the producer exports to the same Collector and is not sampled out.",
		}, noProducerSeen},
		{Rule{
			ID:        "destination-unknown",
			Condition: "The destination is named unknown and holds more than half of its system's hops.",
			Meaning:   "The instrumentation records no destination name, so hops of different queues or topics are counted together.",
			Check:     "Possible cause: the instrumentation records no destination name; check that it sets the messaging destination attribute.",
		}, destinationUnknown},
	}
}

// unexplainedRule is the entry Lookup returns for Unexplained.
func unexplainedRule() Rule {
	return Rule{
		ID:        Unexplained,
		Condition: "The destination has orphan consumers and no cause rule holds.",
		Meaning:   "Context is lost at this destination for a reason the cause table does not describe.",
		Check:     "Possible cause: none of the known rules matches; compare the producer and consumer instrumentation and how each injects and extracts context.",
	}
}

// Rules returns a copy of the seven rules, in table order.
func Rules() []Rule {
	t := table()
	out := make([]Rule, len(t))
	for i, r := range t {
		out[i] = r.rule
	}
	return out
}

// Lookup returns a rule by id: one of the seven, or the entry for Unexplained.
func Lookup(id string) (Rule, bool) {
	if id == Unexplained {
		return unexplainedRule(), true
	}
	for _, r := range table() {
		if r.rule.ID == id {
			return r.rule, true
		}
	}
	return Rule{}, false
}

// Evaluate returns the ids of the rules that hold for d, in table order.
func Evaluate(d stats.Destination, s stats.Summary) []string {
	ids := []string{}
	for _, r := range table() {
		if r.holds(d, s) {
			ids = append(ids, r.rule.ID)
		}
	}
	if len(ids) == 0 && d.Orphan >= 1 {
		ids = append(ids, Unexplained)
	}
	return ids
}

// Annotate returns s with Causes set on every destination.
func Annotate(s stats.Summary) stats.Summary {
	out := stats.Summary{Destinations: make([]stats.Destination, len(s.Destinations))}
	for i, d := range s.Destinations {
		d.Causes = Evaluate(d, s)
		out.Destinations[i] = d
	}
	return out
}

// Explain returns the text `tracegap explain <id>` prints.
func Explain(id string) (string, error) {
	r, ok := Lookup(id)
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrUnknownRule, id)
	}
	return r.Check + "\n\nRule: " + r.ID + "\nCondition: " + r.Condition + "\nMeaning: " + r.Meaning + "\n", nil
}

func producerHeadersOnly(d stats.Destination, _ stats.Summary) bool {
	if d.Orphan < 1 || d.Produced < 1 {
		return false
	}
	for _, p := range d.Producers {
		scope := p.Span.Scope
		if i := strings.LastIndexByte(scope, '/'); i >= 0 {
			scope = scope[i+1:]
		}
		if p.Span.Kind != otlp.KindClient || scope != "otelaws" {
			return false
		}
	}
	return true
}

func xrayHeaderOnly(d stats.Destination, _ stats.Summary) bool {
	if d.Orphan < 1 || d.Produced < 1 {
		return false
	}
	for _, p := range d.Producers {
		if p.Span.SDKLanguage != "java" {
			return false
		}
	}
	for _, c := range d.Consumers {
		if c.Class == classify.Orphan && c.Hop.Span.SDKLanguage != "java" {
			return true
		}
	}
	return false
}

func snsToSQSEnvelope(d stats.Destination, s stats.Summary) bool {
	if d.System != semconv.SQS || d.Orphan < 1 || d.Produced != 0 {
		return false
	}
	for _, o := range s.Destinations {
		if o.System == semconv.SNS && o.Produced >= 1 {
			return true
		}
	}
	return false
}

func lambdaBatchNoLinks(d stats.Destination, _ stats.Summary) bool {
	for _, c := range d.Consumers {
		if c.Class != classify.Orphan {
			continue
		}
		root := c.Hop.Trigger == "pubsub" && c.Hop.Span.ParentSpanID == ""
		if root || c.Hop.Trigger == classify.TriggerPubsubWrapper {
			return true
		}
	}
	return false
}

func receiveWithoutProcess(d stats.Destination, _ stats.Summary) bool {
	for _, c := range d.Consumers {
		if c.Hop.Operation == hop.OpReceive && (c.Class == classify.Orphan || c.Class == classify.LinkedUnseen) {
			return true
		}
	}
	return false
}

func noProducerSeen(d stats.Destination, _ stats.Summary) bool {
	return d.Produced == 0 && d.Consumed >= 1 && d.Connected == 0 && d.Linked == 0
}

func destinationUnknown(d stats.Destination, s stats.Summary) bool {
	if d.Name != hop.Unknown {
		return false
	}
	hops := func(x stats.Destination) int { return x.Produced + x.Consumed + x.Polls }
	total := 0
	for _, o := range s.Destinations {
		if o.System == d.System {
			total += hops(o)
		}
	}
	return 2*hops(d) > total
}
