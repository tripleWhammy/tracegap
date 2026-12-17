// Confirmed breaks: message-id matching across traces.
package classify

import "github.com/tripleWhammy/tracegap/internal/hop"

// Break is a producer and a consumer of one message that sit in different traces with no link.
type Break struct {
	System          string
	Destination     string
	MessageID       string
	ProducerTraceID string
	ProducerSpanID  string
	ConsumerTraceID string
	ConsumerSpanID  string
}

// messageKey names one message at one destination of one system.
type messageKey struct {
	system, destination, messageID string
}

// candidates are the producers of one message: the first in input order, and the set of all
// their trace ids, so a consumer is checked in time linear in its links, not in the producers.
type candidates struct {
	first  hop.Hop
	traces map[string]struct{}
}

// ConfirmedBreaks returns at most one break per consumer, in the order of res.Consumers.
func ConfirmedBreaks(res Result) []Break {
	index := make(map[messageKey]*candidates)
	for _, p := range res.Producers {
		if p.MessageID == "" {
			continue
		}
		k := messageKey{p.System, p.Destination, p.MessageID}
		c, ok := index[k]
		if !ok {
			c = &candidates{first: p, traces: make(map[string]struct{})}
			index[k] = c
		}
		c.traces[p.Span.TraceID] = struct{}{}
	}

	var breaks []Break
	for _, c := range res.Consumers {
		h := c.Hop
		if h.MessageID == "" {
			continue
		}
		cand, ok := index[messageKey{h.System, h.Destination, h.MessageID}]
		if !ok || cand.has(h.Span.TraceID) || cand.linkedFrom(c) {
			continue
		}
		breaks = append(breaks, Break{
			System:          h.System,
			Destination:     h.Destination,
			MessageID:       h.MessageID,
			ProducerTraceID: cand.first.Span.TraceID,
			ProducerSpanID:  cand.first.Span.SpanID,
			ConsumerTraceID: h.Span.TraceID,
			ConsumerSpanID:  h.Span.SpanID,
		})
	}
	return breaks
}

func (c *candidates) has(traceID string) bool {
	_, ok := c.traces[traceID]
	return ok
}

// linkedFrom reports whether a link of the consumer points into the trace of any candidate.
// Consumer.Links, not the span's own links: it includes those of an absorbed receive span.
func (c *candidates) linkedFrom(con Consumer) bool {
	for _, l := range con.Links {
		if c.has(l.TraceID) {
			return true
		}
	}
	return false
}
