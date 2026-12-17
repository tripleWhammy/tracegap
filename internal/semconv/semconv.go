// Package semconv holds the two data tables of tracegap: the attribute names it reads, with their
// older spellings, and the messaging systems it recognises.
package semconv

import "strings"

// The system ids used in reports, in table order.
const (
	SQS         = "aws_sqs"
	SNS         = "aws_sns"
	Kafka       = "kafka"
	Kinesis     = "aws_kinesis"
	EventBridge = "aws_eventbridge"
)

// AttrKey names one thing tracegap reads from a span, whatever the attribute is called.
type AttrKey string

// The attribute keys.
const (
	AttrSystem      AttrKey = "system"
	AttrDestination AttrKey = "destination"
	AttrOperation   AttrKey = "operation"
	AttrMessageID   AttrKey = "message_id"
	AttrBatchCount  AttrKey = "batch_count"
	AttrRPCService  AttrKey = "rpc_service"
	AttrRPCMethod   AttrKey = "rpc_method"
	AttrFaasTrigger AttrKey = "faas_trigger"
	AttrQueueURL    AttrKey = "queue_url"
	AttrURL         AttrKey = "url"
	AttrTopicARN    AttrKey = "topic_arn"
	AttrStreamName  AttrKey = "stream_name"
)

// Attr is one row of the attribute-name table.
type Attr struct {
	Key     AttrKey
	Current string   // the attribute name in the pinned conventions version
	Older   []string // earlier names, most recent first
	Source  string   // where the names were read: the conventions version, or an instrumentation source
}

// System is one row of the system table.
type System struct {
	ID             string   // one of the system ids above
	Values         []string // messaging.system values that mean this system; ID is always one of them
	RPCService     string   // the rpc.service value of its API, or "" when it has none
	ScopeContains  []string // lower-case substrings of a scope name that imply this system
	ProduceMethods []string // rpc.method values that produce
	ConsumeMethods []string // rpc.method values that consume
	Source         string   // where the row was read
}

// version is the OpenTelemetry semantic conventions release the tables were read from.
const version = "1.45.0"

const src = "semconv " + version

// attrTable is the attribute-name table. Current is the pinned name; Older lists other
// spellings, most recent first. In release 1.45.0 several current names are themselves deprecated
// (messaging.system, rpc.service); the newer spelling is listed first in Older so that a span that
// carries only that one is still read.
//
// server.address is not an earlier name of url.full in the conventions; it is listed under AttrURL
// because Go otelaws puts the SQS queue URL there (sqsattributes.go, read at v0.64.0, v0.65.0 and v0.73.0). It
// holds a bare host name for other instrumentations, so hop reads an AttrURL value only when it is an
// http(s) URL.
var attrTable = []Attr{
	{Key: AttrSystem, Current: "messaging.system", Older: []string{"messaging.system.name"}, Source: src},
	{Key: AttrDestination, Current: "messaging.destination.name", Older: []string{"messaging.destination"}, Source: src},
	{Key: AttrOperation, Current: "messaging.operation.type", Older: []string{"messaging.operation"}, Source: src},
	{Key: AttrMessageID, Current: "messaging.message.id", Source: src},
	{Key: AttrBatchCount, Current: "messaging.batch.message_count", Source: src},
	{Key: AttrRPCService, Current: "rpc.service", Source: src},
	{Key: AttrRPCMethod, Current: "rpc.method", Source: src},
	{Key: AttrFaasTrigger, Current: "faas.trigger", Source: src},
	{Key: AttrQueueURL, Current: "aws.sqs.queue.url", Source: src},
	{Key: AttrURL, Current: "url.full", Older: []string{"http.url", "server.address"}, Source: src},
	{Key: AttrTopicARN, Current: "aws.sns.topic.arn", Source: src},
	{Key: AttrStreamName, Current: "aws.kinesis.stream.name", Older: []string{"aws.kinesis.stream_name"}, Source: src},
}

// systems is the system table. Values after the id are the registered messaging.system.name spelling
// (aws.sqs, aws.sns) where it differs, as listed in release 1.45.0.
var systems = []System{
	{
		ID: SQS, Values: []string{SQS, "aws.sqs"}, RPCService: "SQS",
		ProduceMethods: []string{"SendMessage", "SendMessageBatch"}, ConsumeMethods: []string{"ReceiveMessage"}, Source: src,
	},
	{
		ID: SNS, Values: []string{SNS, "aws.sns"}, RPCService: "SNS",
		ProduceMethods: []string{"Publish", "PublishBatch"}, Source: src,
	},
	{
		ID: Kafka, Values: []string{Kafka}, ScopeContains: []string{"kafka"}, Source: src,
	},
	{
		ID: Kinesis, Values: []string{Kinesis}, RPCService: "Kinesis",
		ProduceMethods: []string{"PutRecord", "PutRecords"}, ConsumeMethods: []string{"GetRecords"}, Source: src,
	},
	{
		ID: EventBridge, Values: []string{EventBridge}, RPCService: "EventBridge",
		ProduceMethods: []string{"PutEvents"}, Source: src,
	},
}

func cloneStrings(in []string) []string {
	if in == nil {
		return nil
	}
	return append([]string(nil), in...)
}

func cloneSystem(s System) System {
	s.Values = cloneStrings(s.Values)
	s.ScopeContains = cloneStrings(s.ScopeContains)
	s.ProduceMethods = cloneStrings(s.ProduceMethods)
	s.ConsumeMethods = cloneStrings(s.ConsumeMethods)
	return s
}

func asciiFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := 0; i < len(a); i++ {
		if lowerByte(a[i]) != lowerByte(b[i]) {
			return false
		}
	}
	return true
}

func lowerByte(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		b[i] = lowerByte(c)
	}
	return string(b)
}

func inList(list []string, m string) bool {
	if m == "" {
		return false
	}
	for _, x := range list {
		if asciiFold(x, m) {
			return true
		}
	}
	return false
}

// Produces reports whether method is one of ProduceMethods, ignoring ASCII case.
func (s System) Produces(method string) bool { return inList(s.ProduceMethods, method) }

// Consumes reports whether method is one of ConsumeMethods, ignoring ASCII case.
func (s System) Consumes(method string) bool { return inList(s.ConsumeMethods, method) }

// Version is the semantic conventions release the tables were read from, such as "1.36.0".
func Version() string { return version }

// Attrs returns a copy of the attribute-name table, in the order of the AttrKey constants.
func Attrs() []Attr {
	out := make([]Attr, len(attrTable))
	for i, a := range attrTable {
		a.Older = cloneStrings(a.Older)
		out[i] = a
	}
	return out
}

// Get returns the value of key in a span's attributes: the current name first, then the older ones.
func Get(attrs map[string]string, key AttrKey) (string, bool) {
	for _, row := range attrTable {
		if row.Key != key {
			continue
		}
		if v := attrs[row.Current]; v != "" {
			return v, true
		}
		for _, o := range row.Older {
			if v := attrs[o]; v != "" {
				return v, true
			}
		}
		return "", false
	}
	return "", false
}

// Systems returns a copy of the system table, in the order of the system id constants.
func Systems() []System {
	out := make([]System, len(systems))
	for i, s := range systems {
		out[i] = cloneSystem(s)
	}
	return out
}

// SystemFor returns the system a messaging.system value means.
func SystemFor(value string) (System, bool) {
	if value == "" {
		return System{}, false
	}
	for _, s := range systems {
		for _, v := range s.Values {
			if v == value {
				return cloneSystem(s), true
			}
		}
	}
	return System{}, false
}

// SystemForRPC returns the system whose API has this rpc.service value, ignoring ASCII case.
func SystemForRPC(service string) (System, bool) {
	if service == "" {
		return System{}, false
	}
	for _, s := range systems {
		if s.RPCService != "" && asciiFold(s.RPCService, service) {
			return cloneSystem(s), true
		}
	}
	return System{}, false
}

// SystemForScope returns the system an instrumentation scope name implies.
func SystemForScope(scope string) (System, bool) {
	low := asciiLower(scope)
	for _, s := range systems {
		for _, sub := range s.ScopeContains {
			if sub != "" && strings.Contains(low, sub) {
				return cloneSystem(s), true
			}
		}
	}
	return System{}, false
}
