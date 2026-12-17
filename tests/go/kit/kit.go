// Package kit builds spans, hops and OTLP JSON for the spec's Go tests under tests/go.
// It is test support and complete as it is.
package kit

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/tripleWhammy/tracegap/internal/classify"
	"github.com/tripleWhammy/tracegap/internal/hop"
	"github.com/tripleWhammy/tracegap/internal/otlp"
)

// T returns the trace id numbered n (n > 0).
func T(n int) string { return fmt.Sprintf("%032x", n) }

// S returns the span id numbered n (n > 0).
func S(n int) string { return fmt.Sprintf("%016x", n) }

// Opt changes a span under construction.
type Opt func(*otlp.Span)

// Attr sets one attribute.
func Attr(key, value string) Opt { return func(s *otlp.Span) { s.Attributes[key] = value } }

// Link adds a span link to span number span of trace number trace.
func Link(trace, span int) Opt {
	return func(s *otlp.Span) {
		s.Links = append(s.Links, otlp.Link{TraceID: T(trace), SpanID: S(span)})
	}
}

// Scope sets the instrumentation scope name.
func Scope(name string) Opt { return func(s *otlp.Span) { s.Scope = name } }

// Lang sets the resource's telemetry.sdk.language.
func Lang(language string) Opt { return func(s *otlp.Span) { s.SDKLanguage = language } }

// Service sets the resource's service.name.
func Service(name string) Opt { return func(s *otlp.Span) { s.Service = name } }

// Name sets the span name.
func Name(name string) Opt { return func(s *otlp.Span) { s.Name = name } }

// TraceState sets the span's trace state.
func TraceState(ts string) Opt { return func(s *otlp.Span) { s.TraceState = ts } }

// Span builds span number span of trace number trace. parent is the parent's span number, 0 for none.
func Span(trace, span, parent int, kind otlp.Kind, opts ...Opt) otlp.Span {
	s := otlp.Span{TraceID: T(trace), SpanID: S(span), Kind: kind, Attributes: map[string]string{}}
	if parent != 0 {
		s.ParentSpanID = S(parent)
	}
	for _, o := range opts {
		o(&s)
	}
	return s
}

// Hop wraps a span as a hop without going through hop.FromSpan.
func Hop(s otlp.Span, system, destination string, role hop.Role, operation string) hop.Hop {
	return hop.Hop{
		Span: s, System: system, Destination: destination, Role: role, Operation: operation,
		SDK: "test sdk", MessageID: s.Attributes["messaging.message.id"], Trigger: s.Attributes["faas.trigger"],
	}
}

// Consumer wraps a consume hop as a counted consumer of the given class, with the hop's own links.
func Consumer(h hop.Hop, class classify.Class) classify.Consumer {
	return classify.Consumer{Hop: h, Class: class, Links: h.Span.Links}
}

// Doc encodes spans as one OTLP JSON document on one line (one resourceSpans entry per span).
func Doc(spans ...otlp.Span) string {
	type kv = map[string]any
	rs := []any{}
	for _, s := range spans {
		attrs := []any{}
		keys := make([]string, 0, len(s.Attributes))
		for k := range s.Attributes {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			attrs = append(attrs, kv{"key": k, "value": kv{"stringValue": s.Attributes[k]}})
		}
		links := []any{}
		for _, l := range s.Links {
			links = append(links, kv{"traceId": l.TraceID, "spanId": l.SpanID})
		}
		span := kv{
			"traceId": s.TraceID, "spanId": s.SpanID, "parentSpanId": s.ParentSpanID, "name": s.Name,
			"kind": int(s.Kind), "startTimeUnixNano": fmt.Sprint(s.StartUnixNano),
			"attributes": attrs, "links": links,
		}
		if s.TraceState != "" {
			span["traceState"] = s.TraceState
		}
		res := []any{}
		if s.Service != "" {
			res = append(res, kv{"key": "service.name", "value": kv{"stringValue": s.Service}})
		}
		if s.SDKLanguage != "" {
			res = append(res, kv{"key": "telemetry.sdk.language", "value": kv{"stringValue": s.SDKLanguage}})
		}
		rs = append(rs, kv{
			"resource":   kv{"attributes": res},
			"scopeSpans": []any{kv{"scope": kv{"name": s.Scope}, "spans": []any{span}}},
		})
	}
	b, err := json.Marshal(kv{"resourceSpans": rs})
	if err != nil {
		panic(err)
	}
	return string(b)
}

// Lines encodes each span as its own document, one per line, with a trailing newline.
func Lines(spans ...otlp.Span) string {
	var sb strings.Builder
	for _, s := range spans {
		sb.WriteString(Doc(s))
		sb.WriteByte('\n')
	}
	return sb.String()
}
