// Package graph indexes spans by trace and span id, and walks parents.
package graph

import "github.com/tripleWhammy/tracegap/internal/otlp"

// key is a span's identity. The same span id in two traces is two spans.
type key struct {
	trace, span string
}

func keyOf(s otlp.Span) key { return key{trace: s.TraceID, span: s.SpanID} }

// Index is a read-only index over the spans of an input. It is safe for concurrent use.
//
// The zero value is an empty index. Nothing writes to an Index after New returns, which is what
// makes it safe to share between goroutines.
type Index struct {
	spans      []otlp.Span // kept spans, in input order
	byID       map[key]int // identity to position in spans
	duplicates int
	traces     int
}

// New builds the index. Of several spans with the same trace and span id it keeps the first.
//
// The index holds its own copy of the slice; the spans' Attributes maps and Links slices are
// shared with the caller, who must not change them while the index is in use.
func New(spans []otlp.Span) *Index {
	ix := &Index{
		spans: make([]otlp.Span, 0, len(spans)),
		byID:  make(map[key]int, len(spans)),
	}
	traces := make(map[string]struct{})
	for _, s := range spans {
		k := keyOf(s)
		if _, dup := ix.byID[k]; dup {
			ix.duplicates++
			continue
		}
		ix.byID[k] = len(ix.spans)
		ix.spans = append(ix.spans, s)
		traces[s.TraceID] = struct{}{}
	}
	ix.traces = len(traces)
	return ix
}

// Spans returns the distinct spans, in input order.
func (ix *Index) Spans() []otlp.Span {
	out := make([]otlp.Span, len(ix.spans))
	copy(out, ix.spans)
	return out
}

// Duplicates returns how many spans New dropped because an earlier span had the same ids.
func (ix *Index) Duplicates() int { return ix.duplicates }

// Traces returns the number of distinct trace ids.
func (ix *Index) Traces() int { return ix.traces }

// Lookup returns the span with these ids.
func (ix *Index) Lookup(traceID, spanID string) (otlp.Span, bool) {
	i, ok := ix.byID[key{trace: traceID, span: spanID}]
	if !ok {
		return otlp.Span{}, false
	}
	return ix.spans[i], true
}

// Parent returns the parent of s, and false when s has no parent id or the parent is not indexed.
func (ix *Index) Parent(s otlp.Span) (otlp.Span, bool) {
	if s.ParentSpanID == "" {
		return otlp.Span{}, false
	}
	return ix.Lookup(s.TraceID, s.ParentSpanID)
}

// Ancestors returns the ancestors of s that are indexed, nearest first, and whether the walk met a
// span twice (a parent cycle).
//
// The walk is a loop, not a recursion, so a chain of any length cannot exhaust the stack. A span
// whose identity is that of s, or of a span already collected, ends the walk as a cycle and is not
// collected again.
func (ix *Index) Ancestors(s otlp.Span) (chain []otlp.Span, cyclic bool) {
	start := keyOf(s)
	seen := make(map[key]struct{})
	cur := s
	for {
		p, ok := ix.Parent(cur)
		if !ok {
			return chain, false
		}
		k := keyOf(p)
		if _, again := seen[k]; again || k == start {
			return chain, true
		}
		seen[k] = struct{}{}
		chain = append(chain, p)
		cur = p
	}
}
