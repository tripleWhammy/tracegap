// Black-box tests of internal/semconv (bead B02).
package semconv_test

import (
	"reflect"
	"regexp"
	"testing"

	"github.com/tripleWhammy/tracegap/internal/semconv"
)

func TestVersionIsARelease(t *testing.T) {
	if v := semconv.Version(); !regexp.MustCompile(`^[1-9][0-9]*\.[0-9]+\.[0-9]+$`).MatchString(v) {
		t.Errorf("Version() = %q; want a conventions release such as 1.36.0", v)
	}
}

func TestSystemsTable(t *testing.T) {
	type row struct {
		id, rpc          string
		produce, consume []string
	}
	want := []row{
		{semconv.SQS, "SQS", []string{"SendMessage", "SendMessageBatch"}, []string{"ReceiveMessage"}},
		{semconv.SNS, "SNS", []string{"Publish", "PublishBatch"}, nil},
		{semconv.Kafka, "", nil, nil},
		{semconv.Kinesis, "Kinesis", []string{"PutRecord", "PutRecords"}, []string{"GetRecords"}},
		{semconv.EventBridge, "EventBridge", []string{"PutEvents"}, nil},
	}
	got := semconv.Systems()
	if len(got) != len(want) {
		t.Fatalf("Systems() has %d rows; want %d", len(got), len(want))
	}
	for i, w := range want {
		g := got[i]
		if g.ID != w.id || g.RPCService != w.rpc {
			t.Errorf("row %d: id %q, rpc service %q; want %q, %q", i, g.ID, g.RPCService, w.id, w.rpc)
		}
		if !sameList(g.ProduceMethods, w.produce) || !sameList(g.ConsumeMethods, w.consume) {
			t.Errorf("%s: produce %v, consume %v; want %v, %v, in this order", w.id, g.ProduceMethods, g.ConsumeMethods, w.produce, w.consume)
		}
		if len(g.Values) == 0 || g.Values[0] != g.ID {
			t.Errorf("%s: Values %v must list the id first", w.id, g.Values)
		}
		if g.Source == "" {
			t.Errorf("%s: Source is empty; every row says where it was read", w.id)
		}
	}
	if ids := [5]string{semconv.SQS, semconv.SNS, semconv.Kafka, semconv.Kinesis, semconv.EventBridge}; ids != [5]string{"aws_sqs", "aws_sns", "kafka", "aws_kinesis", "aws_eventbridge"} {
		t.Errorf("system ids = %v", ids)
	}
}

func TestSystemValuesBelongToOneSystem(t *testing.T) {
	seen := map[string]string{}
	for _, s := range semconv.Systems() {
		for _, v := range s.Values {
			if v == "" {
				t.Errorf("%s: an empty messaging.system value", s.ID)
			}
			if other, ok := seen[v]; ok {
				t.Errorf("messaging.system value %q is listed for %s and %s", v, other, s.ID)
			}
			seen[v] = s.ID
		}
	}
}

func TestTablesAreCopies(t *testing.T) {
	a := semconv.Systems()
	if len(a) == 0 || len(a[0].ProduceMethods) == 0 {
		t.Fatal("Systems() is empty")
	}
	a[0].ID = "changed"
	a[0].ProduceMethods[0] = "changed"
	a[0].Values[0] = "changed"
	if b := semconv.Systems(); b[0].ID != semconv.SQS || b[0].ProduceMethods[0] == "changed" || b[0].Values[0] == "changed" {
		t.Errorf("changing the result of Systems() changed the table: %+v", b[0])
	}
	x := semconv.Attrs()
	if len(x) == 0 {
		t.Fatal("Attrs() is empty")
	}
	x[0].Current = "changed"
	if y := semconv.Attrs(); y[0].Current == "changed" {
		t.Error("changing the result of Attrs() changed the table")
	}
}

func TestSystemFor(t *testing.T) {
	for _, id := range []string{"aws_sqs", "aws_sns", "kafka", "aws_kinesis", "aws_eventbridge"} {
		if s, ok := semconv.SystemFor(id); !ok || s.ID != id {
			t.Errorf("SystemFor(%q) = %q, %v", id, s.ID, ok)
		}
	}
	for _, v := range []string{"", "rabbitmq", "gcp_pubsub", "KAFKA", " kafka"} {
		if s, ok := semconv.SystemFor(v); ok {
			t.Errorf("SystemFor(%q) = %q; want not found (values match exactly)", v, s.ID)
		}
	}
	for _, s := range semconv.Systems() {
		for _, v := range s.Values {
			if g, ok := semconv.SystemFor(v); !ok || g.ID != s.ID {
				t.Errorf("SystemFor(%q) = %q, %v; want %q", v, g.ID, ok, s.ID)
			}
		}
	}
}

func TestSystemForRPC(t *testing.T) {
	want := map[string]string{
		"SQS": semconv.SQS, "Sqs": semconv.SQS, "sqs": semconv.SQS, "SNS": semconv.SNS, "Sns": semconv.SNS,
		"Kinesis": semconv.Kinesis, "KINESIS": semconv.Kinesis, "EventBridge": semconv.EventBridge, "eventbridge": semconv.EventBridge,
	}
	for svc, id := range want {
		if s, ok := semconv.SystemForRPC(svc); !ok || s.ID != id {
			t.Errorf("SystemForRPC(%q) = %q, %v; want %q", svc, s.ID, ok, id)
		}
	}
	for _, svc := range []string{"", "DynamoDB", "S3", "SQS ", "kafka"} {
		if s, ok := semconv.SystemForRPC(svc); ok {
			t.Errorf("SystemForRPC(%q) = %q; want not found", svc, s.ID)
		}
	}
}

func TestSystemForScope(t *testing.T) {
	for _, scope := range []string{"io.opentelemetry.kafka-clients-2.6", "@opentelemetry/instrumentation-kafkajs", "opentelemetry.instrumentation.Kafka"} {
		if s, ok := semconv.SystemForScope(scope); !ok || s.ID != semconv.Kafka {
			t.Errorf("SystemForScope(%q) = %q, %v; want kafka", scope, s.ID, ok)
		}
	}
	for _, scope := range []string{"", "go.opentelemetry.io/contrib/instrumentation/github.com/aws/aws-sdk-go-v2/otelaws", "io.opentelemetry.aws-sdk-2.2", "my-app"} {
		if s, ok := semconv.SystemForScope(scope); ok {
			t.Errorf("SystemForScope(%q) = %q; want not found", scope, s.ID)
		}
	}
	for _, s := range semconv.Systems() {
		for _, sub := range s.ScopeContains {
			if sub == "" || sub != lower(sub) {
				t.Errorf("%s: ScopeContains entry %q must be lower-case and not empty", s.ID, sub)
			}
		}
	}
}

func TestProducesAndConsumes(t *testing.T) {
	sqs, _ := semconv.SystemFor(semconv.SQS)
	for _, m := range []string{"SendMessage", "sendmessage", "SENDMESSAGEBATCH"} {
		if !sqs.Produces(m) || sqs.Consumes(m) {
			t.Errorf("aws_sqs, method %q: Produces %v, Consumes %v; want true, false", m, sqs.Produces(m), sqs.Consumes(m))
		}
	}
	for _, m := range []string{"ReceiveMessage", "receivemessage"} {
		if sqs.Produces(m) || !sqs.Consumes(m) {
			t.Errorf("aws_sqs, method %q: Produces %v, Consumes %v; want false, true", m, sqs.Produces(m), sqs.Consumes(m))
		}
	}
	for _, m := range []string{"", "DeleteMessage", "CreateQueue", "SendMessage ", "Publish"} {
		if sqs.Produces(m) || sqs.Consumes(m) {
			t.Errorf("aws_sqs, method %q is neither produce nor consume", m)
		}
	}
	kafka, _ := semconv.SystemFor(semconv.Kafka)
	if kafka.Produces("send") || kafka.Consumes("poll") || kafka.Produces("") || kafka.Consumes("") {
		t.Error("kafka has no RPC methods")
	}
}

func TestAttrsTable(t *testing.T) {
	type row struct {
		key     semconv.AttrKey
		current string
		older   []string // names that must be among Older
	}
	want := []row{
		{semconv.AttrSystem, "messaging.system", nil},
		{semconv.AttrDestination, "messaging.destination.name", []string{"messaging.destination"}},
		{semconv.AttrOperation, "messaging.operation.type", []string{"messaging.operation"}},
		{semconv.AttrMessageID, "messaging.message.id", nil},
		{semconv.AttrBatchCount, "messaging.batch.message_count", nil},
		{semconv.AttrRPCService, "rpc.service", nil},
		{semconv.AttrRPCMethod, "rpc.method", nil},
		{semconv.AttrFaasTrigger, "faas.trigger", nil},
		{semconv.AttrQueueURL, "aws.sqs.queue.url", nil},
		{semconv.AttrURL, "url.full", nil},
		{semconv.AttrTopicARN, "aws.sns.topic.arn", nil},
		{semconv.AttrStreamName, "aws.kinesis.stream.name", nil},
	}
	got := semconv.Attrs()
	if len(got) != len(want) {
		t.Fatalf("Attrs() has %d rows; want %d, in the order of the AttrKey constants", len(got), len(want))
	}
	names := map[string]semconv.AttrKey{}
	for i, w := range want {
		g := got[i]
		if g.Key != w.key || g.Current != w.current {
			t.Errorf("row %d: key %q, current %q; want %q, %q", i, g.Key, g.Current, w.key, w.current)
		}
		for _, o := range w.older {
			if !contains(g.Older, o) {
				t.Errorf("%s: Older %v must contain %q", w.key, g.Older, o)
			}
		}
		if g.Source == "" {
			t.Errorf("%s: Source is empty; every row says where it was read", w.key)
		}
		for _, n := range append([]string{g.Current}, g.Older...) {
			if n == "" {
				t.Errorf("%s: an empty attribute name", w.key)
			}
			if other, ok := names[n]; ok {
				t.Errorf("attribute name %q is listed twice (%s and %s)", n, other, g.Key)
			}
			names[n] = g.Key
		}
	}
}

func TestGet(t *testing.T) {
	cases := []struct {
		name  string
		attrs map[string]string
		key   semconv.AttrKey
		want  string
		ok    bool
	}{
		{"current name", map[string]string{"messaging.destination.name": "orders"}, semconv.AttrDestination, "orders", true},
		{"older name", map[string]string{"messaging.destination": "orders"}, semconv.AttrDestination, "orders", true},
		{"current wins", map[string]string{"messaging.destination": "old", "messaging.destination.name": "new"}, semconv.AttrDestination, "new", true},
		{"empty current falls back", map[string]string{"messaging.destination": "old", "messaging.destination.name": ""}, semconv.AttrDestination, "old", true},
		{"empty everywhere", map[string]string{"messaging.destination.name": ""}, semconv.AttrDestination, "", false},
		{"absent", map[string]string{"other": "x"}, semconv.AttrDestination, "", false},
		{"nil map", nil, semconv.AttrSystem, "", false},
		{"older operation", map[string]string{"messaging.operation": "process"}, semconv.AttrOperation, "process", true},
		{"unknown key", map[string]string{"messaging.system": "kafka"}, semconv.AttrKey("no_such_key"), "", false},
		{"system", map[string]string{"messaging.system": "kafka"}, semconv.AttrSystem, "kafka", true},
	}
	for _, c := range cases {
		got, ok := semconv.Get(c.attrs, c.key)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: Get = %q, %v; want %q, %v", c.name, got, ok, c.want, c.ok)
		}
	}
	// Every older name is read when the current one is absent.
	for _, a := range semconv.Attrs() {
		for _, o := range a.Older {
			if got, ok := semconv.Get(map[string]string{o: "v"}, a.Key); !ok || got != "v" {
				t.Errorf("Get with only the older name %q of %s = %q, %v", o, a.Key, got, ok)
			}
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func sameList(a, b []string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
