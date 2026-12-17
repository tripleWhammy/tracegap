// Black-box tests of internal/graph (bead B05).
package graph_test

import (
	"sync"
	"testing"
	"time"

	"github.com/tripleWhammy/tracegap/internal/graph"
	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/tests/go/kit"
)

func sp(trace, span, parent int, name string) otlp.Span {
	return kit.Span(trace, span, parent, otlp.KindInternal, kit.Name(name))
}

func names(spans []otlp.Span) string {
	out := ""
	for i, s := range spans {
		if i > 0 {
			out += ","
		}
		out += s.Name
	}
	return out
}

func TestIndexKeepsFirstOfDuplicates(t *testing.T) {
	spans := []otlp.Span{
		sp(1, 1, 0, "a"),
		sp(1, 2, 1, "b"),
		sp(2, 1, 0, "c"), // same span id as "a", in another trace: a different span
		sp(1, 2, 9, "b-again"),
		sp(2, 3, 1, "d"),
		sp(1, 1, 0, "a-again"),
	}
	ix := graph.New(spans)
	if got := names(ix.Spans()); got != "a,b,c,d" {
		t.Errorf("Spans() = %s; want a,b,c,d (first of each id pair, input order)", got)
	}
	if ix.Duplicates() != 2 {
		t.Errorf("Duplicates() = %d; want 2", ix.Duplicates())
	}
	if ix.Traces() != 2 {
		t.Errorf("Traces() = %d; want 2", ix.Traces())
	}
	if s, ok := ix.Lookup(kit.T(1), kit.S(2)); !ok || s.Name != "b" || s.ParentSpanID != kit.S(1) {
		t.Errorf("Lookup of the duplicated span = %+v, %v; want the first one", s, ok)
	}
	if len(spans) != 6 || spans[3].Name != "b-again" {
		t.Error("New changed its input")
	}
}

func TestSpansReturnsACopy(t *testing.T) {
	ix := graph.New([]otlp.Span{sp(1, 1, 0, "a"), sp(1, 2, 1, "b")})
	got := ix.Spans()
	got[0].Name = "changed"
	got[1] = otlp.Span{}
	if again := names(ix.Spans()); again != "a,b" {
		t.Errorf("after changing the returned slice, Spans() = %s; want a,b", again)
	}
}

func TestLookup(t *testing.T) {
	ix := graph.New([]otlp.Span{sp(1, 1, 0, "a"), sp(2, 2, 0, "b")})
	if s, ok := ix.Lookup(kit.T(1), kit.S(1)); !ok || s.Name != "a" {
		t.Errorf("Lookup(trace 1, span 1) = %+v, %v", s, ok)
	}
	for _, c := range [][2]string{{kit.T(1), kit.S(2)}, {kit.T(2), kit.S(1)}, {kit.T(3), kit.S(1)}, {"", ""}, {kit.T(1), ""}} {
		if s, ok := ix.Lookup(c[0], c[1]); ok {
			t.Errorf("Lookup(%q, %q) = %+v; want not found", c[0], c[1], s)
		}
	}
}

func TestParent(t *testing.T) {
	root, child, lost, other := sp(1, 1, 0, "root"), sp(1, 2, 1, "child"), sp(1, 3, 99, "lost"), sp(2, 4, 1, "other-trace")
	ix := graph.New([]otlp.Span{root, child, lost, other})
	if p, ok := ix.Parent(child); !ok || p.Name != "root" {
		t.Errorf("Parent(child) = %+v, %v", p, ok)
	}
	if _, ok := ix.Parent(root); ok {
		t.Error("Parent(root): a span without a parent id has no parent")
	}
	if _, ok := ix.Parent(lost); ok {
		t.Error("Parent(lost): the parent is not in the input")
	}
	if _, ok := ix.Parent(other); ok {
		t.Error("Parent(other-trace): a parent is looked up in the span's own trace only")
	}
	if p, ok := ix.Parent(sp(1, 50, 2, "not indexed")); !ok || p.Name != "child" {
		t.Errorf("Parent of a span that is not indexed goes by its ids: %+v, %v", p, ok)
	}
}

func TestAncestors(t *testing.T) {
	spans := []otlp.Span{sp(1, 1, 0, "a"), sp(1, 2, 1, "b"), sp(1, 3, 2, "c"), sp(1, 4, 3, "d"), sp(1, 6, 5, "e"), sp(1, 7, 6, "f")}
	ix := graph.New(spans)
	cases := []struct {
		of   otlp.Span
		want string
	}{
		{spans[3], "c,b,a"},
		{spans[1], "a"},
		{spans[0], ""},
		{spans[5], "e"}, // e's parent (span 5) is not in the input
		{spans[4], ""},
	}
	for _, c := range cases {
		chain, cyclic := ix.Ancestors(c.of)
		if names(chain) != c.want || cyclic {
			t.Errorf("Ancestors(%s) = %q, cyclic %v; want %q, false", c.of.Name, names(chain), cyclic, c.want)
		}
	}
}

func TestAncestorsWithCycles(t *testing.T) {
	spans := []otlp.Span{
		sp(1, 1, 2, "a"), sp(1, 2, 1, "b"), // a and b are each other's parent
		sp(1, 3, 3, "self"),                                  // its own parent
		sp(1, 4, 1, "tail"),                                  // leads into the a-b cycle
		sp(2, 1, 2, "x"), sp(2, 2, 3, "y"), sp(2, 3, 1, "z"), // a cycle of three
	}
	ix := graph.New(spans)
	cases := []struct {
		of   otlp.Span
		want string
	}{
		{spans[0], "b"},
		{spans[1], "a"},
		{spans[2], ""},
		{spans[3], "a,b"},
		{spans[4], "y,z"},
	}
	for _, c := range cases {
		chain, cyclic := ix.Ancestors(c.of)
		if names(chain) != c.want || !cyclic {
			t.Errorf("Ancestors(%s) = %q, cyclic %v; want %q, true", c.of.Name, names(chain), cyclic, c.want)
		}
	}
}

func TestAncestorsOfADeepChain(t *testing.T) {
	const n = 100000
	spans := make([]otlp.Span, 0, n)
	for i := 1; i <= n; i++ {
		spans = append(spans, kit.Span(1, i, i-1, otlp.KindInternal))
	}
	start := time.Now()
	ix := graph.New(spans)
	chain, cyclic := ix.Ancestors(spans[n-1])
	if len(chain) != n-1 || cyclic {
		t.Fatalf("a chain of %d spans: %d ancestors, cyclic %v", n, len(chain), cyclic)
	}
	if chain[0].SpanID != kit.S(n-1) || chain[n-2].SpanID != kit.S(1) {
		t.Errorf("ancestors are nearest first: first %s, last %s", chain[0].SpanID, chain[n-2].SpanID)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("indexing and walking %d spans took %v", n, d)
	}
}

func TestEmptyIndex(t *testing.T) {
	for _, ix := range []*graph.Index{graph.New(nil), graph.New([]otlp.Span{})} {
		if len(ix.Spans()) != 0 || ix.Traces() != 0 || ix.Duplicates() != 0 {
			t.Errorf("empty index: %d spans, %d traces, %d duplicates", len(ix.Spans()), ix.Traces(), ix.Duplicates())
		}
		if _, ok := ix.Lookup(kit.T(1), kit.S(1)); ok {
			t.Error("empty index: Lookup found a span")
		}
		if chain, cyclic := ix.Ancestors(sp(1, 2, 1, "x")); len(chain) != 0 || cyclic {
			t.Errorf("empty index: Ancestors = %v, %v", chain, cyclic)
		}
	}
}

func TestIndexIsSafeForConcurrentUse(t *testing.T) {
	spans := []otlp.Span{sp(1, 1, 0, "a"), sp(1, 2, 1, "b"), sp(1, 3, 2, "c"), sp(1, 4, 4, "self")}
	ix := graph.New(spans)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				if chain, _ := ix.Ancestors(spans[2]); names(chain) != "b,a" {
					t.Errorf("Ancestors(c) = %q", names(chain))
					return
				}
				ix.Ancestors(spans[3])
				ix.Lookup(kit.T(1), kit.S(2))
				ix.Parent(spans[1])
				_ = ix.Spans()
				_ = ix.Traces()
			}
		}()
	}
	wg.Wait()
}
