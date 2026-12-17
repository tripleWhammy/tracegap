package graph

import (
	"testing"

	"github.com/tripleWhammy/tracegap/internal/otlp"
)

func span(trace, id, parent, name string) otlp.Span {
	return otlp.Span{TraceID: trace, SpanID: id, ParentSpanID: parent, Name: name, Attributes: map[string]string{}}
}

// A dropped duplicate has the identity of the kept span, so a walk from it that comes back to
// that identity is a cycle even though the duplicate itself is not indexed.
func TestAncestorsOfADroppedDuplicate(t *testing.T) {
	a := span("t", "1", "2", "a")
	b := span("t", "2", "1", "b")
	again := span("t", "1", "2", "a-again")
	ix := New([]otlp.Span{a, b, again})
	chain, cyclic := ix.Ancestors(again)
	if len(chain) != 1 || chain[0].Name != "b" || !cyclic {
		t.Errorf("Ancestors(a-again) = %v, %v; want [b], true", chain, cyclic)
	}
}

func TestZeroIndexIsEmpty(t *testing.T) {
	var ix Index
	if len(ix.Spans()) != 0 || ix.Traces() != 0 || ix.Duplicates() != 0 {
		t.Error("zero Index is not empty")
	}
	if chain, cyclic := ix.Ancestors(span("t", "2", "1", "x")); len(chain) != 0 || cyclic {
		t.Errorf("zero Index: Ancestors = %v, %v", chain, cyclic)
	}
}
