// Package stats counts per destination: classes, the orphan rate, suppression and the limit.
package stats

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/tripleWhammy/tracegap/internal/classify"
	"github.com/tripleWhammy/tracegap/internal/hop"
	"github.com/tripleWhammy/tracegap/internal/otlp"
)

// Limits are the two thresholds of a scan.
type Limits struct {
	MaxOrphanPct *float64 // nil when no limit was given
	MinConsumers int
}

// Destination is the statistics of one (system, destination).
type Destination struct {
	System       string
	Name         string
	Produced     int
	Consumed     int // the counted consumers, of every class
	Polls        int
	Connected    int
	Linked       int
	LinkedUnseen int
	Orphan       int
	Internal     int
	OrphanPct    *float64 // nil when suppressed, or when no consumer is in a counted class
	Suppressed   bool
	OverLimit    bool
	ProduceSDKs  []string // sorted, each once
	ConsumeSDKs  []string // sorted, each once
	Breaks       []classify.Break
	Causes       []string // nil until cause.Annotate sets it
	Producers    []hop.Hop
	Consumers    []classify.Consumer
}

// Summary is every destination of an input, sorted by system, then name.
type Summary struct {
	Destinations []Destination
}

// OverLimit reports whether any destination is over the limit.
func (s Summary) OverLimit() bool {
	for _, d := range s.Destinations {
		if d.OverLimit {
			return true
		}
	}
	return false
}

// UnknownHops returns the number of hops whose destination is hop.Unknown.
func (s Summary) UnknownHops() int {
	n := 0
	for _, d := range s.Destinations {
		if d.Name == hop.Unknown {
			n += d.Produced + d.Consumed + d.Polls
		}
	}
	return n
}

type key struct{ system, name string }

// Compute builds the summary.
func Compute(res classify.Result, breaks []classify.Break, lim Limits) Summary {
	index := map[key]int{}
	var dests []Destination
	row := func(system, name string) *Destination {
		k := key{system, name}
		i, ok := index[k]
		if !ok {
			i = len(dests)
			index[k] = i
			dests = append(dests, Destination{System: system, Name: name})
		}
		return &dests[i]
	}

	for _, h := range res.Producers {
		d := row(h.System, h.Destination)
		d.Produced++
		d.Producers = append(d.Producers, h)
		d.ProduceSDKs = append(d.ProduceSDKs, h.SDK)
	}
	for _, c := range res.Consumers {
		d := row(c.Hop.System, c.Hop.Destination)
		d.Consumed++
		switch c.Class {
		case classify.Connected:
			d.Connected++
		case classify.Linked:
			d.Linked++
		case classify.LinkedUnseen:
			d.LinkedUnseen++
		case classify.Orphan:
			d.Orphan++
		case classify.Internal:
			d.Internal++
		}
		d.Consumers = append(d.Consumers, c)
		d.ConsumeSDKs = append(d.ConsumeSDKs, c.Hop.SDK)
	}
	for _, h := range res.Polls {
		row(h.System, h.Destination).Polls++
	}
	for _, b := range breaks {
		if i, ok := index[key{b.System, b.Destination}]; ok {
			dests[i].Breaks = append(dests[i].Breaks, b)
		}
	}

	for i := range dests {
		finish(&dests[i], lim)
	}
	sort.Slice(dests, func(i, j int) bool {
		if dests[i].System != dests[j].System {
			return dests[i].System < dests[j].System
		}
		return dests[i].Name < dests[j].Name
	})
	return Summary{Destinations: dests}
}

// finish sorts a destination's lists and sets its rate, suppression and limit.
func finish(d *Destination, lim Limits) {
	d.ProduceSDKs = uniqueSorted(d.ProduceSDKs)
	d.ConsumeSDKs = uniqueSorted(d.ConsumeSDKs)
	sort.SliceStable(d.Breaks, func(i, j int) bool {
		a, b := d.Breaks[i], d.Breaks[j]
		if a.ConsumerTraceID != b.ConsumerTraceID {
			return a.ConsumerTraceID < b.ConsumerTraceID
		}
		return a.ConsumerSpanID < b.ConsumerSpanID
	})

	d.Suppressed = d.Consumed < lim.MinConsumers
	n := d.Connected + d.Linked + d.LinkedUnseen + d.Orphan
	if d.Suppressed || n == 0 {
		return
	}
	// Integer arithmetic rounds half up exactly; the float is only made from the whole tenths,
	// so the value is the float64 nearest to the decimal the report shows.
	tenths := (2000*int64(d.Orphan) + int64(n)) / (2 * int64(n))
	pct := float64(tenths) / 10
	d.OrphanPct = &pct
	d.OverLimit = lim.MaxOrphanPct != nil && pct > *lim.MaxOrphanPct
}

// uniqueSorted sorts xs in place and drops repeats.
func uniqueSorted(xs []string) []string {
	sort.Strings(xs)
	out := xs[:0]
	for i, x := range xs {
		if i == 0 || x != xs[i-1] {
			out = append(out, x)
		}
	}
	return out
}

// Select keeps the destinations of the given systems whose name matches the glob.
func Select(s Summary, systems []string, glob string) (Summary, error) {
	if glob != "" {
		if _, err := path.Match(glob, ""); err != nil {
			return Summary{}, fmt.Errorf("destination glob: %w", err)
		}
	}
	var out []Destination
	for _, d := range s.Destinations {
		if len(systems) > 0 && !contains(systems, d.System) {
			continue
		}
		if glob != "" {
			// The pattern was checked above, and path.Match reports a bad pattern for any name.
			if ok, _ := path.Match(glob, d.Name); !ok {
				continue
			}
		}
		out = append(out, d)
	}
	return Summary{Destinations: out}, nil
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// Sampled reports whether any span's trace state carries a sampling threshold.
func Sampled(spans []otlp.Span) bool {
	for _, s := range spans {
		if dropsSpans(s.TraceState) {
			return true
		}
	}
	return false
}

// dropsSpans reports whether a W3C trace state holds an OpenTelemetry threshold other than zero.
func dropsSpans(state string) bool {
	for _, member := range strings.Split(state, ",") {
		member = strings.Trim(member, " \t")
		rest, ok := strings.CutPrefix(member, "ot=")
		if !ok {
			continue
		}
		for _, part := range strings.Split(rest, ";") {
			th, ok := strings.CutPrefix(part, "th:")
			if ok && strings.Trim(th, "0") != "" {
				return true
			}
		}
	}
	return false
}
