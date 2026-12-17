package hop

import (
	"fmt"
	"strings"
	"testing"

	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/internal/semconv"
)

// Go otelaws from v0.65.0 on writes no rpc.service: the service leads rpc.method ("SQS/SendMessage"),
// and the SQS queue URL is in server.address. These tests pin that shape against the older one.

const (
	scopeOtelaws = "go.opentelemetry.io/contrib/instrumentation/github.com/aws/aws-sdk-go-v2/otelaws"
	testQueueURL = "https://sqs.us-east-1.amazonaws.com/123456789012/orders"
)

func clientSpan(kv ...string) otlp.Span {
	attrs := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		attrs[kv[i]] = kv[i+1]
	}
	return otlp.Span{
		TraceID:     strings.Repeat("0", 31) + "1",
		SpanID:      strings.Repeat("0", 15) + "1",
		Kind:        otlp.KindClient,
		Attributes:  attrs,
		SDKLanguage: "go",
		Scope:       scopeOtelaws,
	}
}

type got struct {
	ok          bool
	system      string
	destination string
	role        Role
	operation   string
}

func fromSpan(s otlp.Span) got {
	h, ok := FromSpan(s)
	return got{ok, h.System, h.Destination, h.Role, h.Operation}
}

// Done-means 1: "<Service>/<Method>" without rpc.service is the same hop as rpc.service + rpc.method.
func TestServiceSlashMethodMatchesOldShape(t *testing.T) {
	cases := []struct {
		service, method string
		dest            []string // destination attributes, the same on both shapes
	}{
		{"SQS", "SendMessage", []string{"aws.sqs.queue.url", testQueueURL}},
		{"SQS", "SendMessageBatch", []string{"aws.sqs.queue.url", testQueueURL}},
		{"SQS", "ReceiveMessage", []string{"aws.sqs.queue.url", testQueueURL}},
		{"SQS", "SendMessage", nil},
		{"SNS", "Publish", []string{"aws.sns.topic.arn", "arn:aws:sns:us-east-1:123456789012:order-events"}},
		{"SNS", "PublishBatch", []string{"messaging.destination.name", "order-events"}},
		{"Kinesis", "PutRecord", []string{"aws.kinesis.stream.name", "clicks"}},
		{"Kinesis", "PutRecords", []string{"aws.kinesis.stream.name", "clicks"}},
		{"Kinesis", "GetRecords", []string{"aws.kinesis.stream.name", "clicks"}},
		{"EventBridge", "PutEvents", nil},
	}
	for _, c := range cases {
		old := fromSpan(clientSpan(append([]string{"rpc.system", "aws-api", "rpc.service", c.service, "rpc.method", c.method}, c.dest...)...))
		cur := fromSpan(clientSpan(append([]string{"rpc.system.name", "aws-api", "rpc.method", c.service + "/" + c.method}, c.dest...)...))
		if !old.ok {
			t.Errorf("%s %s: the old shape is not a hop", c.service, c.method)
		}
		if cur != old {
			t.Errorf("%s/%s: got %+v; want the old shape's %+v", c.service, c.method, cur, old)
		}
	}
}

func TestServiceSlashMethodRoles(t *testing.T) {
	cases := []struct {
		name string
		span otlp.Span
		want got
	}{
		{"sqs send, otelaws v0.65 attributes",
			clientSpan("rpc.method", "SQS/SendMessage", "messaging.system", "aws_sqs", "server.address", testQueueURL),
			got{true, semconv.SQS, "orders", Produce, OpSend}},
		{"sqs receive, otelaws v0.73 attributes",
			clientSpan("rpc.method", "SQS/ReceiveMessage", "messaging.system.name", "aws_sqs", "server.address", testQueueURL),
			got{true, semconv.SQS, "orders", Consume, OpReceive}},
		{"service part ignores ASCII case",
			clientSpan("rpc.method", "Sqs/SendMessage", "aws.sqs.queue.url", testQueueURL),
			got{true, semconv.SQS, "orders", Produce, OpSend}},
		{"method part ignores ASCII case, like the old shape",
			clientSpan("rpc.method", "SQS/sendmessage", "aws.sqs.queue.url", testQueueURL),
			got{true, semconv.SQS, "orders", Produce, OpSend}},
		{"empty receive is a poll",
			clientSpan("rpc.method", "SQS/ReceiveMessage", "server.address", testQueueURL, "messaging.batch.message_count", "0"),
			got{true, semconv.SQS, "orders", Poll, OpReceive}},
		{"rpc.service and a service-qualified method together",
			clientSpan("rpc.service", "SQS", "rpc.method", "SQS/SendMessage", "aws.sqs.queue.url", testQueueURL),
			got{true, semconv.SQS, "orders", Produce, OpSend}},
		{"sns publish sets its operation type too",
			clientSpan("rpc.method", "SNS/Publish", "messaging.system", "aws_sns", "messaging.operation.type", "send", "messaging.destination.name", "order-events"),
			got{true, semconv.SNS, "order-events", Produce, OpSend}},
	}
	for _, c := range cases {
		if g := fromSpan(c.span); g != c.want {
			t.Errorf("%s: got %+v; want %+v", c.name, g, c.want)
		}
	}
}

func TestServiceSlashMethodNotAHop(t *testing.T) {
	cases := map[string]otlp.Span{
		"another aws service":            clientSpan("rpc.method", "DynamoDB/PutItem"),
		"sqs call that moves no message": clientSpan("rpc.method", "SQS/DeleteMessage", "messaging.system", "aws_sqs", "server.address", testQueueURL),
		"sqs batch delete":               clientSpan("rpc.method", "SQS/DeleteMessageBatch", "server.address", testQueueURL),
		"sns has no consume method":      clientSpan("rpc.method", "SNS/ReceiveMessage"),
		"service only":                   clientSpan("rpc.method", "SQS"),
		"empty method part":              clientSpan("rpc.method", "SQS/"),
		"empty service part":             clientSpan("rpc.method", "/SendMessage"),
		"another system's method":        clientSpan("messaging.system", "aws_sqs", "rpc.method", "SNS/Publish"),
		"an unknown rpc.service wins":    clientSpan("rpc.service", "DynamoDB", "rpc.method", "SQS/SendMessage"),
		"a grpc method":                  clientSpan("rpc.method", "example.v1.Queue/SendMessage"),
	}
	for name, s := range cases {
		if h, ok := FromSpan(s); ok {
			t.Errorf("%s: recognised as %+v; want not a hop", name, h)
		}
	}
}

// Done-means 2: for aws_sqs, an http(s) queue URL in server.address names the queue; a host does not.
func TestServerAddressDestination(t *testing.T) {
	cases := []struct {
		name string
		span otlp.Span
		want string
	}{
		{"queue url in server.address", clientSpan("rpc.method", "SQS/SendMessage", "server.address", testQueueURL), "orders"},
		{"http queue url", clientSpan("rpc.method", "SQS/SendMessage", "server.address", "http://localhost:4566/000000000000/local-q"), "local-q"},
		{"bare host name", clientSpan("rpc.method", "SQS/SendMessage", "server.address", "sqs.us-east-1.amazonaws.com"), Unknown},
		{"host and port", clientSpan("rpc.method", "SQS/SendMessage", "server.address", "localhost:4566"), Unknown},
		{"url without a path", clientSpan("rpc.method", "SQS/SendMessage", "server.address", "https://sqs.us-east-1.amazonaws.com/"), Unknown},
		{"old shape (v0.64.0) reads it too", clientSpan("rpc.service", "SQS", "rpc.method", "SendMessage", "messaging.system", "aws_sqs", "server.address", testQueueURL), "orders"},
		{"destination name wins", clientSpan("rpc.method", "SQS/SendMessage", "messaging.destination.name", "named", "server.address", testQueueURL), "named"},
		{"queue url attribute wins", clientSpan("rpc.method", "SQS/SendMessage", "aws.sqs.queue.url", testQueueURL, "server.address", "https://sqs.us-east-1.amazonaws.com/1/other"), "orders"},
		{"url.full wins", clientSpan("rpc.method", "SQS/SendMessage", "url.full", testQueueURL, "server.address", "https://sqs.us-east-1.amazonaws.com/1/other"), "orders"},
		{"sns does not read it", clientSpan("rpc.method", "SNS/Publish", "server.address", "https://sns.us-east-1.amazonaws.com/x/topic"), Unknown},
		{"kinesis does not read it", clientSpan("rpc.method", "Kinesis/PutRecord", "server.address", "https://kinesis.us-east-1.amazonaws.com/x/stream"), Unknown},
	}
	for _, c := range cases {
		h, ok := FromSpan(c.span)
		if !ok || h.Destination != c.want {
			t.Errorf("%s: destination %q, hop %v; want %q", c.name, h.Destination, ok, c.want)
		}
	}

	kafka := otlp.Span{Kind: otlp.KindProducer, Attributes: map[string]string{"messaging.system": "kafka", "server.address": "broker-1"}}
	if h, ok := FromSpan(kafka); !ok || h.Destination != Unknown {
		t.Errorf("kafka with only server.address: destination %q, hop %v; want %q", h.Destination, ok, Unknown)
	}
}

func TestServerAddressIsInTheTable(t *testing.T) {
	if v, ok := semconv.Get(map[string]string{"server.address": testQueueURL}, semconv.AttrURL); !ok || v != testQueueURL {
		t.Errorf("Get(server.address, AttrURL) = %q, %v", v, ok)
	}
	if v, _ := semconv.Get(map[string]string{"server.address": "x", "url.full": testQueueURL}, semconv.AttrURL); v != testQueueURL {
		t.Errorf("url.full must win over server.address, got %q", v)
	}
}

// A file of three sends and three receives as otelaws v0.65.0 and later write them.
func TestOtelawsCurrentFile(t *testing.T) {
	str := func(k, v string) string {
		return fmt.Sprintf(`{"key":%q,"value":{"stringValue":%q}}`, k, v)
	}
	var spans []string
	for i := 1; i <= 6; i++ {
		method := "SQS/SendMessage"
		if i > 3 {
			method = "SQS/ReceiveMessage"
		}
		attrs := strings.Join([]string{
			str("rpc.system.name", "aws-api"),
			str("rpc.method", method),
			str("aws.region", "us-east-1"),
			str("messaging.system", "aws_sqs"),
			str("server.address", testQueueURL),
		}, ",")
		spans = append(spans, fmt.Sprintf(
			`{"traceId":"%032x","spanId":"%016x","name":%q,"kind":3,"startTimeUnixNano":"%d","attributes":[%s]}`,
			i, i, strings.Replace(method, "/", ".", 1), 1700000000000000000+i, attrs))
	}
	doc := `{"resourceSpans":[{"resource":{"attributes":[` +
		str("service.name", "orders-svc") + `,` + str("telemetry.sdk.language", "go") +
		`]},"scopeSpans":[{"scope":{"name":"` + scopeOtelaws + `","version":"0.65.0"},"spans":[` +
		strings.Join(spans, ",") + `]}]}]}`

	b, err := otlp.Read(strings.NewReader(doc), otlp.Options{})
	if err != nil || b.Unparsed != 0 || len(b.Spans) != 6 {
		t.Fatalf("Read: %d spans, %d unparsed, err %v", len(b.Spans), b.Unparsed, err)
	}
	hops := Extract(b.Spans)
	if len(hops) != 6 {
		t.Fatalf("Extract returned %d hops; want 6", len(hops))
	}
	for i, h := range hops {
		wantRole, wantOp := Produce, OpSend
		if i >= 3 {
			wantRole, wantOp = Consume, OpReceive
		}
		if h.System != semconv.SQS || h.Destination != "orders" || h.Role != wantRole || h.Operation != wantOp || h.SDK != "go otelaws" {
			t.Errorf("hop %d: %s %s %s %s %q; want aws_sqs orders %s %s \"go otelaws\"",
				i, h.System, h.Destination, h.Role, h.Operation, h.SDK, wantRole, wantOp)
		}
	}
}
