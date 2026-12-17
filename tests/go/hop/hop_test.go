// Black-box tests of internal/hop (bead B04).
package hop_test

import (
	"testing"

	"github.com/tripleWhammy/tracegap/internal/hop"
	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/tests/go/kit"
)

const (
	otelaws  = "go.opentelemetry.io/contrib/instrumentation/github.com/aws/aws-sdk-go-v2/otelaws"
	queueURL = "https://sqs.us-east-1.amazonaws.com/123456789012/orders"
	topicARN = "arn:aws:sns:us-east-1:123456789012:order-events"
)

func a(kv ...string) []kit.Opt {
	var out []kit.Opt
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, kit.Attr(kv[i], kv[i+1]))
	}
	return out
}

func span(kind otlp.Kind, kv ...string) otlp.Span { return kit.Span(1, 1, 0, kind, a(kv...)...) }

type want struct {
	system, destination string
	role                hop.Role
	operation           string
}

func TestFromSpan(t *testing.T) {
	cases := []struct {
		name string
		span otlp.Span
		want want
	}{
		{"sqs by messaging.system, producer kind",
			span(otlp.KindProducer, "messaging.system", "aws_sqs", "messaging.destination.name", "orders"),
			want{"aws_sqs", "orders", hop.Produce, hop.OpSend}},
		{"go otelaws send: client kind, rpc, queue url",
			span(otlp.KindClient, "rpc.system", "aws-api", "rpc.service", "SQS", "rpc.method", "SendMessage", "aws.sqs.queue.url", queueURL),
			want{"aws_sqs", "orders", hop.Produce, hop.OpSend}},
		{"sqs batch send",
			span(otlp.KindClient, "rpc.service", "SQS", "rpc.method", "SendMessageBatch", "aws.sqs.queue.url", queueURL),
			want{"aws_sqs", "orders", hop.Produce, hop.OpSend}},
		{"queue name from url.full",
			span(otlp.KindClient, "rpc.service", "SQS", "rpc.method", "SendMessage", "url.full", "https://sqs.eu-west-1.amazonaws.com/123456789012/payments?Action=SendMessage#x"),
			want{"aws_sqs", "payments", hop.Produce, hop.OpSend}},
		{"queue url wins over url.full",
			span(otlp.KindClient, "rpc.service", "SQS", "rpc.method", "SendMessage", "url.full", "https://sqs.eu-west-1.amazonaws.com/1/other", "aws.sqs.queue.url", queueURL),
			want{"aws_sqs", "orders", hop.Produce, hop.OpSend}},
		{"url.full without a path names no queue",
			span(otlp.KindClient, "rpc.service", "SQS", "rpc.method", "SendMessage", "url.full", "https://sqs.eu-west-1.amazonaws.com/"),
			want{"aws_sqs", hop.Unknown, hop.Produce, hop.OpSend}},
		{"no destination at all",
			span(otlp.KindClient, "rpc.service", "SQS", "rpc.method", "SendMessage"),
			want{"aws_sqs", hop.Unknown, hop.Produce, hop.OpSend}},
		{"destination name wins over the queue url",
			span(otlp.KindClient, "rpc.service", "SQS", "rpc.method", "SendMessage", "messaging.destination.name", "named", "aws.sqs.queue.url", queueURL),
			want{"aws_sqs", "named", hop.Produce, hop.OpSend}},
		{"empty destination name falls back to the queue url",
			span(otlp.KindClient, "rpc.service", "SQS", "rpc.method", "SendMessage", "messaging.destination.name", "", "aws.sqs.queue.url", queueURL),
			want{"aws_sqs", "orders", hop.Produce, hop.OpSend}},
		{"older destination attribute",
			span(otlp.KindProducer, "messaging.system", "kafka", "messaging.destination", "clicks"),
			want{"kafka", "clicks", hop.Produce, hop.OpSend}},
		{"current destination attribute wins over the older one",
			span(otlp.KindProducer, "messaging.system", "kafka", "messaging.destination", "old", "messaging.destination.name", "new"),
			want{"kafka", "new", hop.Produce, hop.OpSend}},
		{"a queue url as destination name is cut to the queue name",
			span(otlp.KindProducer, "messaging.system", "aws_sqs", "messaging.destination.name", queueURL),
			want{"aws_sqs", "orders", hop.Produce, hop.OpSend}},
		{"sns publish with topic arn",
			span(otlp.KindClient, "rpc.service", "SNS", "rpc.method", "Publish", "aws.sns.topic.arn", topicARN),
			want{"aws_sns", "order-events", hop.Produce, hop.OpSend}},
		{"sns publish batch, arn as destination name",
			span(otlp.KindClient, "rpc.service", "SNS", "rpc.method", "PublishBatch", "messaging.destination.name", topicARN),
			want{"aws_sns", "order-events", hop.Produce, hop.OpSend}},
		{"sns without a topic",
			span(otlp.KindClient, "rpc.service", "SNS", "rpc.method", "Publish"),
			want{"aws_sns", hop.Unknown, hop.Produce, hop.OpSend}},
		{"kinesis put record with stream name",
			span(otlp.KindClient, "rpc.service", "Kinesis", "rpc.method", "PutRecord", "aws.kinesis.stream.name", "clicks"),
			want{"aws_kinesis", "clicks", hop.Produce, hop.OpSend}},
		{"kinesis put records, stream arn as destination name",
			span(otlp.KindClient, "rpc.service", "Kinesis", "rpc.method", "PutRecords", "messaging.destination.name", "arn:aws:kinesis:us-east-1:123456789012:stream/clicks"),
			want{"aws_kinesis", "clicks", hop.Produce, hop.OpSend}},
		{"kinesis get records",
			span(otlp.KindClient, "rpc.service", "Kinesis", "rpc.method", "GetRecords", "aws.kinesis.stream.name", "clicks"),
			want{"aws_kinesis", "clicks", hop.Consume, hop.OpReceive}},
		{"eventbridge put events has no destination attribute",
			span(otlp.KindClient, "rpc.service", "EventBridge", "rpc.method", "PutEvents"),
			want{"aws_eventbridge", hop.Unknown, hop.Produce, hop.OpSend}},
		{"eventbridge with a destination name",
			span(otlp.KindClient, "rpc.service", "EventBridge", "rpc.method", "PutEvents", "messaging.destination.name", "default"),
			want{"aws_eventbridge", "default", hop.Produce, hop.OpSend}},
		{"eventbridge consumer by messaging.system",
			span(otlp.KindConsumer, "messaging.system", "aws_eventbridge"),
			want{"aws_eventbridge", hop.Unknown, hop.Consume, hop.OpProcess}},
		{"kafka consumer kind",
			span(otlp.KindConsumer, "messaging.system", "kafka", "messaging.destination.name", "clicks"),
			want{"kafka", "clicks", hop.Consume, hop.OpProcess}},
		{"sqs receive: client kind, method",
			span(otlp.KindClient, "rpc.service", "SQS", "rpc.method", "ReceiveMessage", "aws.sqs.queue.url", queueURL),
			want{"aws_sqs", "orders", hop.Consume, hop.OpReceive}},
		{"java-style rpc service spelling",
			span(otlp.KindClient, "rpc.service", "Sqs", "rpc.method", "SendMessage", "aws.sqs.queue.url", queueURL),
			want{"aws_sqs", "orders", hop.Produce, hop.OpSend}},
		{"unknown messaging.system value falls back to rpc",
			span(otlp.KindClient, "messaging.system", "SomeOlderSpelling", "rpc.service", "SQS", "rpc.method", "SendMessage", "aws.sqs.queue.url", queueURL),
			want{"aws_sqs", "orders", hop.Produce, hop.OpSend}},
		{"operation type send",
			span(otlp.KindClient, "messaging.system", "aws_sqs", "messaging.operation.type", "send", "messaging.destination.name", "q"),
			want{"aws_sqs", "q", hop.Produce, hop.OpSend}},
		{"operation type publish",
			span(otlp.KindClient, "messaging.system", "kafka", "messaging.operation.type", "publish", "messaging.destination.name", "q"),
			want{"kafka", "q", hop.Produce, hop.OpSend}},
		{"operation type receive",
			span(otlp.KindConsumer, "messaging.system", "kafka", "messaging.operation.type", "receive", "messaging.destination.name", "q"),
			want{"kafka", "q", hop.Consume, hop.OpReceive}},
		{"operation type process",
			span(otlp.KindConsumer, "messaging.system", "kafka", "messaging.operation.type", "process", "messaging.destination.name", "q"),
			want{"kafka", "q", hop.Consume, hop.OpProcess}},
		{"operation type deliver counts as process",
			span(otlp.KindConsumer, "messaging.system", "kafka", "messaging.operation.type", "deliver", "messaging.destination.name", "q"),
			want{"kafka", "q", hop.Consume, hop.OpProcess}},
		{"older operation attribute",
			span(otlp.KindConsumer, "messaging.system", "aws_sqs", "messaging.operation", "receive", "messaging.destination.name", "q"),
			want{"aws_sqs", "q", hop.Consume, hop.OpReceive}},
		{"operation type decides before the kind",
			span(otlp.KindClient, "messaging.system", "aws_sqs", "messaging.operation.type", "process", "messaging.destination.name", "q"),
			want{"aws_sqs", "q", hop.Consume, hop.OpProcess}},
		{"operation type decides before the method",
			span(otlp.KindClient, "rpc.service", "SQS", "rpc.method", "ReceiveMessage", "messaging.operation.type", "process", "messaging.destination.name", "q"),
			want{"aws_sqs", "q", hop.Consume, hop.OpProcess}},
		{"method decides before the kind",
			span(otlp.KindConsumer, "rpc.service", "SQS", "rpc.method", "SendMessage", "messaging.destination.name", "q"),
			want{"aws_sqs", "q", hop.Produce, hop.OpSend}},
		{"an operation type that decides nothing leaves it to the kind",
			span(otlp.KindProducer, "messaging.system", "kafka", "messaging.operation.type", "create", "messaging.destination.name", "q"),
			want{"kafka", "q", hop.Produce, hop.OpSend}},
		{"lambda sqs consumer",
			span(otlp.KindConsumer, "messaging.system", "aws_sqs", "faas.trigger", "pubsub", "messaging.destination.name", "orders"),
			want{"aws_sqs", "orders", hop.Consume, hop.OpProcess}},
	}
	for _, c := range cases {
		h, ok := hop.FromSpan(c.span)
		if !ok {
			t.Errorf("%s: not recognised as a hop", c.name)
			continue
		}
		if got := (want{h.System, h.Destination, h.Role, h.Operation}); got != c.want {
			t.Errorf("%s: got %+v; want %+v", c.name, got, c.want)
		}
		if h.Span.SpanID != c.span.SpanID || h.Span.TraceID != c.span.TraceID {
			t.Errorf("%s: Hop.Span is not the input span", c.name)
		}
	}
}

func TestFromSpanByScope(t *testing.T) {
	const scope = "io.opentelemetry.kafka-clients-2.6"
	p := kit.Span(1, 1, 0, otlp.KindProducer, kit.Scope(scope), kit.Attr("messaging.destination.name", "clicks"))
	if h, ok := hop.FromSpan(p); !ok || h.System != "kafka" || h.Role != hop.Produce || h.Destination != "clicks" {
		t.Errorf("producer span of a kafka scope: %+v, %v", h, ok)
	}
	c := kit.Span(1, 2, 0, otlp.KindConsumer, kit.Scope(scope))
	if h, ok := hop.FromSpan(c); !ok || h.System != "kafka" || h.Role != hop.Consume || h.Operation != hop.OpProcess || h.Destination != hop.Unknown {
		t.Errorf("consumer span of a kafka scope: %+v, %v", h, ok)
	}
	for _, k := range []otlp.Kind{otlp.KindUnspecified, otlp.KindInternal, otlp.KindServer, otlp.KindClient} {
		s := kit.Span(1, 3, 0, k, kit.Scope(scope), kit.Attr("messaging.operation.type", "process"))
		if h, ok := hop.FromSpan(s); ok {
			t.Errorf("a %v span is not a hop by its scope alone, got %+v", k, h)
		}
	}
}

func TestFromSpanNotAHop(t *testing.T) {
	cases := map[string]otlp.Span{
		"plain http client":                    span(otlp.KindClient, "http.request.method", "GET", "url.full", "https://example.org/orders"),
		"no attributes":                        span(otlp.KindInternal),
		"producer kind without a system":       span(otlp.KindProducer, "messaging.destination.name", "q"),
		"a system the table does not have":     span(otlp.KindProducer, "messaging.system", "rabbitmq", "messaging.destination.name", "q"),
		"another aws service":                  span(otlp.KindClient, "rpc.service", "DynamoDB", "rpc.method", "PutItem"),
		"sqs call that moves no message":       span(otlp.KindClient, "rpc.service", "SQS", "rpc.method", "DeleteMessage", "aws.sqs.queue.url", queueURL),
		"sqs call without a method":            span(otlp.KindClient, "rpc.service", "SQS"),
		"sns has no consume method":            span(otlp.KindClient, "rpc.service", "SNS", "rpc.method", "ReceiveMessage"),
		"settle operation, client kind":        span(otlp.KindClient, "messaging.system", "aws_sqs", "messaging.operation.type", "settle", "messaging.destination.name", "q"),
		"messaging.system only, internal kind": span(otlp.KindInternal, "messaging.system", "kafka", "messaging.destination.name", "q"),
		"messaging.system only, client kind":   span(otlp.KindClient, "messaging.system", "aws_sqs", "messaging.destination.name", "q"),
	}
	for name, s := range cases {
		if h, ok := hop.FromSpan(s); ok {
			t.Errorf("%s: recognised as %+v; want not a hop", name, h)
		}
	}
}

func TestPoll(t *testing.T) {
	receive := func(kind otlp.Kind, kv ...string) otlp.Span {
		return span(kind, append([]string{"rpc.service", "SQS", "rpc.method", "ReceiveMessage", "aws.sqs.queue.url", queueURL}, kv...)...)
	}
	cases := []struct {
		name string
		span otlp.Span
		role hop.Role
	}{
		{"client receive that returned nothing", receive(otlp.KindClient, "messaging.batch.message_count", "0"), hop.Poll},
		{"client receive that returned messages", receive(otlp.KindClient, "messaging.batch.message_count", "3"), hop.Consume},
		{"client receive without a count", receive(otlp.KindClient), hop.Consume},
		{"count that is not an integer", receive(otlp.KindClient, "messaging.batch.message_count", "none"), hop.Consume},
		{"count 0.0 is not the integer 0", receive(otlp.KindClient, "messaging.batch.message_count", "0.0"), hop.Consume},
		{"consumer kind with count 0 stays a consumer", receive(otlp.KindConsumer, "messaging.batch.message_count", "0"), hop.Consume},
		{"client receive by operation type, count 0",
			span(otlp.KindClient, "messaging.system", "aws_sqs", "messaging.operation.type", "receive", "messaging.destination.name", "orders", "messaging.batch.message_count", "0"), hop.Poll},
		{"client process span with count 0 is not a poll",
			span(otlp.KindClient, "messaging.system", "aws_sqs", "messaging.operation.type", "process", "messaging.destination.name", "orders", "messaging.batch.message_count", "0"), hop.Consume},
	}
	for _, c := range cases {
		h, ok := hop.FromSpan(c.span)
		if !ok || h.Role != c.role {
			t.Errorf("%s: role %q, hop %v; want %q", c.name, h.Role, ok, c.role)
		}
		if ok && c.role == hop.Poll && (h.Operation != hop.OpReceive || h.Destination != "orders" || h.System != "aws_sqs") {
			t.Errorf("%s: a poll keeps its system, destination and the receive operation: %+v", c.name, h)
		}
	}
}

func TestMessageIDAndTrigger(t *testing.T) {
	s := span(otlp.KindConsumer, "messaging.system", "aws_sqs", "messaging.destination.name", "orders",
		"messaging.message.id", "059f36b4-87a3-44ab-83d2-661975830a7d", "faas.trigger", "pubsub")
	h, ok := hop.FromSpan(s)
	if !ok || h.MessageID != "059f36b4-87a3-44ab-83d2-661975830a7d" || h.Trigger != "pubsub" {
		t.Errorf("MessageID %q, Trigger %q, hop %v", h.MessageID, h.Trigger, ok)
	}
	h, ok = hop.FromSpan(span(otlp.KindConsumer, "messaging.system", "aws_sqs"))
	if !ok || h.MessageID != "" || h.Trigger != "" {
		t.Errorf("without the attributes: MessageID %q, Trigger %q, hop %v; want empty", h.MessageID, h.Trigger, ok)
	}
}

func TestSDK(t *testing.T) {
	cases := []struct{ lang, scope, want string }{
		{"go", otelaws, "go otelaws"},
		{"java", "io.opentelemetry.aws-sdk-2.2", "java io.opentelemetry.aws-sdk-2.2"},
		{"nodejs", "@opentelemetry/instrumentation-aws-sdk", "nodejs instrumentation-aws-sdk"},
		{"python", "opentelemetry.instrumentation.botocore", "python opentelemetry.instrumentation.botocore"},
		{"", "example.org/x/y", "y"},
		{"python", "", "python"},
		{"", "", "unknown"},
	}
	for _, c := range cases {
		s := kit.Span(1, 1, 0, otlp.KindProducer, kit.Lang(c.lang), kit.Scope(c.scope), kit.Attr("messaging.system", "kafka"))
		if h, ok := hop.FromSpan(s); !ok || h.SDK != c.want {
			t.Errorf("language %q, scope %q: SDK = %q, hop %v; want %q", c.lang, c.scope, h.SDK, ok, c.want)
		}
	}
}

func TestExtract(t *testing.T) {
	spans := []otlp.Span{
		kit.Span(1, 1, 0, otlp.KindServer, kit.Name("GET /orders")),
		kit.Span(1, 2, 1, otlp.KindProducer, kit.Attr("messaging.system", "kafka"), kit.Attr("messaging.destination.name", "a")),
		kit.Span(1, 3, 1, otlp.KindClient, kit.Attr("rpc.service", "SQS"), kit.Attr("rpc.method", "DeleteMessage")),
		kit.Span(2, 4, 0, otlp.KindConsumer, kit.Attr("messaging.system", "kafka"), kit.Attr("messaging.destination.name", "a")),
		kit.Span(2, 5, 4, otlp.KindClient, kit.Attr("rpc.service", "SQS"), kit.Attr("rpc.method", "ReceiveMessage"), kit.Attr("messaging.batch.message_count", "0")),
	}
	hops := hop.Extract(spans)
	if len(hops) != 3 {
		t.Fatalf("Extract returned %d hops; want 3", len(hops))
	}
	wantIDs := []string{kit.S(2), kit.S(4), kit.S(5)}
	wantRoles := []hop.Role{hop.Produce, hop.Consume, hop.Poll}
	for i, h := range hops {
		if h.Span.SpanID != wantIDs[i] || h.Role != wantRoles[i] {
			t.Errorf("hop %d: span %s, role %q; want %s, %q (input order)", i, h.Span.SpanID, h.Role, wantIDs[i], wantRoles[i])
		}
		if h.Destination == "" || h.SDK == "" || h.System == "" || h.Operation == "" {
			t.Errorf("hop %d has an empty field: %+v", i, h)
		}
	}
	if got := hop.Extract(nil); len(got) != 0 {
		t.Errorf("Extract(nil) = %v", got)
	}
}
