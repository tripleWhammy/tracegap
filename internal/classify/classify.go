// Package classify sorts consumer hops into the five consumer classes.
package classify

import (
	"github.com/tripleWhammy/tracegap/internal/graph"
	"github.com/tripleWhammy/tracegap/internal/hop"
	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/internal/semconv"
)

// Class is a consumer class.
type Class string

// The consumer classes, in the order they are tried.
const (
	Connected    Class = "connected"
	Linked       Class = "linked"
	LinkedUnseen Class = "linked_unseen"
	Orphan       Class = "orphan"
	Internal     Class = "internal"
)

// TriggerPubsubWrapper is the Hop.Trigger that Classify gives, on its copy of the hop, an orphan
// consumer whose top span hangs under a FaaS wrapper: a root SERVER span of the same service with
// faas.trigger pubsub. A function such as an AWS Lambda handler for SQS starts that root span for a
// batch, then a consumer span under it; when the messages carried no context and the consumer has
// no links, nothing ties the consumer to a producer, so it is an orphan, not internal.
const TriggerPubsubWrapper = "pubsub (wrapper span)"

// Consumer is one counted consumer.
type Consumer struct {
	Hop   hop.Hop
	Class Class
	Links []otlp.Link // the hop's own links, then those of the receive span it absorbed
}

// Result is the classified input.
type Result struct {
	Producers []hop.Hop  // the produce hops, in input order
	Consumers []Consumer // the counted consumers, in input order
	Polls     []hop.Hop  // the poll hops, in input order
}

// spanKey is a span's identity: the same span id in two traces is two spans.
type spanKey struct {
	trace, span string
}

func keyOf(s otlp.Span) spanKey { return spanKey{trace: s.TraceID, span: s.SpanID} }

func linkKey(l otlp.Link) spanKey { return spanKey{trace: l.TraceID, span: l.SpanID} }

// consumerKey groups the consume hops of one service at one destination.
type consumerKey struct {
	system, destination, service string
}

func consumerKeyOf(h hop.Hop) consumerKey {
	return consumerKey{system: h.System, destination: h.Destination, service: h.Span.Service}
}

// state is what Classify precomputes once so that each consumer is classified by walking its own
// ancestors only, never by pairing it with every produce hop.
type state struct {
	ix          *graph.Index
	consumes    map[spanKey]int                 // span of a consume hop -> its position in hops
	produced    map[spanKey]struct{}            // spans of produce hops
	anchors     map[spanKey]map[string]struct{} // span -> systems of the produce hops it reaches
	hasProcess  map[consumerKey]struct{}        // services that start process spans for a destination
	hops        []hop.Hop
	producerIdx []int
}

// Classify sorts hops by role and gives every counted consumer its class.
func Classify(hops []hop.Hop, ix *graph.Index) Result {
	if ix == nil {
		ix = &graph.Index{}
	}
	st := &state{
		ix:         ix,
		consumes:   make(map[spanKey]int),
		produced:   make(map[spanKey]struct{}),
		anchors:    make(map[spanKey]map[string]struct{}),
		hasProcess: make(map[consumerKey]struct{}),
		hops:       hops,
	}
	var res Result
	for i, h := range hops {
		k := keyOf(h.Span)
		switch h.Role {
		case hop.Produce:
			res.Producers = append(res.Producers, h)
			st.produced[k] = struct{}{}
			st.producerIdx = append(st.producerIdx, i)
		case hop.Poll:
			res.Polls = append(res.Polls, h)
		case hop.Consume:
			if _, seen := st.consumes[k]; !seen {
				st.consumes[k] = i
			}
			if h.Operation == hop.OpProcess {
				st.hasProcess[consumerKeyOf(h)] = struct{}{}
			}
		}
	}
	// Anchors need the full set of consume spans, so they are built after the first pass.
	for _, i := range st.producerIdx {
		st.addAnchors(hops[i])
	}
	for _, h := range hops {
		if h.Role != hop.Consume || !st.counted(h) {
			continue
		}
		res.Consumers = append(res.Consumers, st.consumer(h))
	}
	return res
}

// counted reports whether a consume hop is a counted consumer: a receive hop is not when its
// service also starts process spans for the same destination.
func (st *state) counted(h hop.Hop) bool {
	if h.Operation != hop.OpReceive {
		return true
	}
	_, absorbed := st.hasProcess[consumerKeyOf(h)]
	return !absorbed
}

// addAnchors records the spans through which produce hop p can reach a consumer: p's own span, and
// its ancestors up to and including the first one that is the span of a consume hop. A consumer
// whose ancestors include one of these spans is reached by p.
//
// The walk stops early at a non-consume ancestor that already carries p's system: an earlier walk
// went on from there over the same ancestors, so they carry it too. That keeps a long chain with
// many produce hops linear, and it ends a parent cycle (with Ancestors' set of spans).
func (st *state) addAnchors(p hop.Hop) {
	st.anchor(keyOf(p.Span), p.System)
	cur := p.Span
	for {
		a, ok := st.ix.Parent(cur)
		if !ok {
			return
		}
		k := keyOf(a)
		fresh := st.anchor(k, p.System)
		if _, isConsume := st.consumes[k]; isConsume || !fresh {
			return
		}
		cur = a
	}
}

// anchor records that span k reaches a produce hop of system, and reports whether that is new.
func (st *state) anchor(k spanKey, system string) bool {
	systems := st.anchors[k]
	if systems == nil {
		systems = make(map[string]struct{}, 1)
		st.anchors[k] = systems
	}
	if _, had := systems[system]; had {
		return false
	}
	systems[system] = struct{}{}
	return true
}

// receiveParent returns the receive hop whose span is the parent of process hop x, when that
// receive hop is of the same system, destination and service.
func (st *state) receiveParent(x hop.Hop) (hop.Hop, bool) {
	if x.Operation != hop.OpProcess {
		return hop.Hop{}, false
	}
	p, ok := st.ix.Parent(x.Span)
	if !ok {
		return hop.Hop{}, false
	}
	i, ok := st.consumes[keyOf(p)]
	if !ok {
		return hop.Hop{}, false
	}
	r := st.hops[i]
	if r.Operation != hop.OpReceive || consumerKeyOf(r) != consumerKeyOf(x) {
		return hop.Hop{}, false
	}
	return r, true
}

func (st *state) consumer(x hop.Hop) Consumer {
	top := x.Span
	var links []otlp.Link
	links = append(links, x.Span.Links...)
	if r, ok := st.receiveParent(x); ok {
		links = append(links, r.Span.Links...)
		top = r.Span
	}
	class := st.class(x, top, links)
	if class == Orphan {
		if p, ok := st.ix.Parent(top); ok && pubsubWrapper(p, x) {
			x.Trigger = TriggerPubsubWrapper
		}
	}
	return Consumer{Hop: x, Class: class, Links: links}
}

// pubsubWrapper reports whether span w is a FaaS wrapper of consumer x: a SERVER span with no parent
// id, faas.trigger pubsub and the service of x. Such a span starts the invocation; it brings no
// context from the message.
func pubsubWrapper(w otlp.Span, x hop.Hop) bool {
	if w.Kind != otlp.KindServer || w.ParentSpanID != "" || w.Service != x.Span.Service {
		return false
	}
	t, ok := semconv.Get(w.Attributes, semconv.AttrFaasTrigger)
	return ok && t == "pubsub"
}

func (st *state) class(x hop.Hop, top otlp.Span, links []otlp.Link) Class {
	chain, cyclic := st.ix.Ancestors(x.Span)
	if cyclic {
		return Internal
	}
	for _, a := range chain {
		if st.matches(st.anchors[keyOf(a)], x.System) {
			return Connected
		}
	}
	for _, l := range links {
		if _, ok := st.produced[linkKey(l)]; ok {
			return Linked
		}
	}
	if len(links) > 0 {
		return LinkedUnseen
	}
	p, ok := st.ix.Parent(top)
	if !ok || pubsubWrapper(p, x) {
		return Orphan
	}
	return Internal
}

// matches reports whether a produce hop of one of these systems can connect a consumer of system
// consumer: the same system, or SNS fanning out to SQS.
func (st *state) matches(systems map[string]struct{}, consumer string) bool {
	if len(systems) == 0 {
		return false
	}
	if _, ok := systems[consumer]; ok {
		return true
	}
	if consumer == semconv.SQS {
		_, ok := systems[semconv.SNS]
		return ok
	}
	return false
}
