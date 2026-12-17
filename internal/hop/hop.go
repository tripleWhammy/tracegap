// Package hop turns a span into a messaging hop: system, destination, role, SDK, message id.
package hop

import (
	"strconv"
	"strings"

	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/internal/semconv"
)

// Role is what a hop does at its destination.
type Role string

// The roles. A poll is a receive that returned no message; it is never counted as a consumer.
const (
	Produce Role = "produce"
	Consume Role = "consume"
	Poll    Role = "poll"
)

// The operations a hop is normalised to.
const (
	OpSend    = "send"
	OpReceive = "receive"
	OpProcess = "process"
)

// Unknown is the destination of a hop whose span names none.
const Unknown = "unknown"

// Hop is a span that produces to or consumes from a messaging destination.
type Hop struct {
	Span        otlp.Span
	System      string // a semconv system id
	Destination string // never empty; Unknown when the span names none
	Role        Role
	Operation   string // OpSend, OpReceive or OpProcess
	SDK         string // for example "go otelaws"
	MessageID   string // "" when the span carries none
	Trigger     string // faas.trigger, "" when absent
}

// FromSpan returns the hop a span is, and false when the system table does not recognise it.
func FromSpan(s otlp.Span) (Hop, bool) {
	sys, ok := systemOf(s)
	if !ok {
		return Hop{}, false
	}
	role, op, ok := roleOf(s, sys)
	if !ok {
		return Hop{}, false
	}
	if role == Consume && op == OpReceive && s.Kind == otlp.KindClient {
		if v, found := semconv.Get(s.Attributes, semconv.AttrBatchCount); found {
			if n, err := strconv.Atoi(v); err == nil && n == 0 {
				role = Poll
			}
		}
	}
	h := Hop{
		Span:        s,
		System:      sys.ID,
		Destination: destinationOf(s, sys),
		Role:        role,
		Operation:   op,
		SDK:         sdkOf(s),
	}
	h.MessageID, _ = semconv.Get(s.Attributes, semconv.AttrMessageID)
	h.Trigger, _ = semconv.Get(s.Attributes, semconv.AttrFaasTrigger)
	return h, true
}

// Extract returns the hops among spans, in input order.
func Extract(spans []otlp.Span) []Hop {
	var out []Hop
	for _, s := range spans {
		if h, ok := FromSpan(s); ok {
			out = append(out, h)
		}
	}
	return out
}

func systemOf(s otlp.Span) (semconv.System, bool) {
	if v, ok := semconv.Get(s.Attributes, semconv.AttrSystem); ok {
		if sys, found := semconv.SystemFor(v); found {
			return sys, true
		}
	}
	if v, ok := semconv.Get(s.Attributes, semconv.AttrRPCService); ok {
		if sys, found := semconv.SystemForRPC(v); found {
			return sys, true
		}
	} else if svc, _, ok := splitMethod(s); ok {
		// otelaws v0.65.0 and later: no rpc.service, the service leads rpc.method.
		if sys, found := semconv.SystemForRPC(svc); found {
			return sys, true
		}
	}
	if s.Kind == otlp.KindProducer || s.Kind == otlp.KindConsumer {
		return semconv.SystemForScope(s.Scope)
	}
	return semconv.System{}, false
}

func roleOf(s otlp.Span, sys semconv.System) (Role, string, bool) {
	if v, ok := semconv.Get(s.Attributes, semconv.AttrOperation); ok {
		switch v {
		case "send", "publish":
			return Produce, OpSend, true
		case "receive":
			return Consume, OpReceive, true
		case "process", "deliver":
			return Consume, OpProcess, true
		}
	}
	if m, ok := methodOf(s, sys); ok {
		if sys.Produces(m) {
			return Produce, OpSend, true
		}
		if sys.Consumes(m) {
			return Consume, OpReceive, true
		}
	}
	switch s.Kind {
	case otlp.KindProducer:
		return Produce, OpSend, true
	case otlp.KindConsumer:
		return Consume, OpProcess, true
	}
	return "", "", false
}

// splitMethod splits an rpc.method value of the form "<Service>/<Method>", which Go otelaws writes
// from v0.65.0 on (for example "SQS/SendMessage"), and reports false for any other value.
func splitMethod(s otlp.Span) (service, method string, ok bool) {
	v, found := semconv.Get(s.Attributes, semconv.AttrRPCMethod)
	if !found {
		return "", "", false
	}
	service, method, ok = strings.Cut(v, "/")
	if !ok || service == "" || method == "" {
		return "", "", false
	}
	return service, method, true
}

// methodOf returns the rpc.method value to compare with the system's methods. A "<Service>/<Method>"
// value gives its method part when its service part is sys's API, and nothing otherwise; a value
// without "/" is returned whole.
func methodOf(s otlp.Span, sys semconv.System) (string, bool) {
	v, found := semconv.Get(s.Attributes, semconv.AttrRPCMethod)
	if !found {
		return "", false
	}
	if !strings.Contains(v, "/") {
		return v, true
	}
	svc, m, ok := splitMethod(s)
	if !ok {
		return "", false
	}
	if other, known := semconv.SystemForRPC(svc); !known || other.ID != sys.ID {
		return "", false
	}
	return m, true
}

// isHTTPURL reports whether v is an http or https URL.
func isHTTPURL(v string) bool {
	return strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://")
}

func destinationOf(s otlp.Span, sys semconv.System) string {
	var keys []semconv.AttrKey
	keys = append(keys, semconv.AttrDestination)
	switch sys.ID {
	case semconv.SQS:
		keys = append(keys, semconv.AttrQueueURL, semconv.AttrURL)
	case semconv.SNS:
		keys = append(keys, semconv.AttrTopicARN)
	case semconv.Kinesis:
		keys = append(keys, semconv.AttrStreamName)
	}
	for _, k := range keys {
		if v, ok := semconv.Get(s.Attributes, k); ok {
			// AttrURL includes server.address, where otelaws writes the SQS queue URL but other
			// instrumentations write a bare host name: only a URL there names a queue.
			if k == semconv.AttrURL && !isHTTPURL(v) {
				continue
			}
			if n := name(v); n != "" {
				return n
			}
		}
	}
	return Unknown
}

// name cuts an address down to the thing it names.
func name(v string) string {
	switch {
	case strings.HasPrefix(v, "arn:"):
		v = v[strings.LastIndex(v, ":")+1:]
		return v[strings.LastIndex(v, "/")+1:]
	case strings.HasPrefix(v, "http://"), strings.HasPrefix(v, "https://"):
		rest := v[strings.Index(v, "://")+3:]
		if i := strings.IndexAny(rest, "?#"); i >= 0 {
			rest = rest[:i]
		}
		i := strings.Index(rest, "/")
		if i < 0 {
			return ""
		}
		segs := strings.Split(rest[i:], "/")
		for j := len(segs) - 1; j >= 0; j-- {
			if segs[j] != "" {
				return segs[j]
			}
		}
		return ""
	}
	return v
}

func sdkOf(s otlp.Span) string {
	scope := s.Scope
	if i := strings.LastIndex(scope, "/"); i >= 0 {
		scope = scope[i+1:]
	}
	var parts []string
	if s.SDKLanguage != "" {
		parts = append(parts, s.SDKLanguage)
	}
	if scope != "" {
		parts = append(parts, scope)
	}
	if len(parts) == 0 {
		return "unknown"
	}
	return strings.Join(parts, " ")
}
