// Building the report, and its JSON and plain-table renderings.
package report

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tripleWhammy/tracegap/internal/stats"
)

// Build makes the report of a summary.
func Build(in Input, lim stats.Limits, s stats.Summary) Report {
	r := Report{
		Schema:       Schema,
		Tool:         Tool{Name: ToolName, Version: ToolVersion},
		Input:        in,
		Limits:       Limits{MaxOrphanPct: copyFloat(lim.MaxOrphanPct), MinConsumers: lim.MinConsumers},
		Destinations: make([]Destination, 0, len(s.Destinations)),
		Unplaced:     Unplaced{MessagingSpansWithoutDestination: s.UnknownHops()},
		Status:       StatusOK,
	}
	if s.OverLimit() {
		r.Status = StatusOverLimit
	}
	for _, d := range s.Destinations {
		r.Destinations = append(r.Destinations, buildDestination(d))
	}
	return r
}

func buildDestination(d stats.Destination) Destination {
	listed := d.Breaks
	if len(listed) > MaxBreaksListed {
		listed = listed[:MaxBreaksListed]
	}
	breaks := make([]Break, 0, len(listed))
	for _, b := range listed {
		breaks = append(breaks, Break{
			MessageID:       b.MessageID,
			ProducerTraceID: b.ProducerTraceID,
			ProducerSpanID:  b.ProducerSpanID,
			ConsumerTraceID: b.ConsumerTraceID,
			ConsumerSpanID:  b.ConsumerSpanID,
		})
	}
	return Destination{
		System:      d.System,
		Destination: d.Name,
		Produced:    d.Produced,
		Consumed:    d.Consumed,
		Polls:       d.Polls,
		Classes: Classes{
			Connected:    d.Connected,
			Linked:       d.Linked,
			LinkedUnseen: d.LinkedUnseen,
			Orphan:       d.Orphan,
			Internal:     d.Internal,
		},
		OrphanPct:       copyFloat(d.OrphanPct),
		ConfirmedBreaks: len(d.Breaks),
		Breaks:          breaks,
		Suppressed:      d.Suppressed,
		OverLimit:       d.OverLimit,
		SDKs:            SDKs{Produce: copyStrings(d.ProduceSDKs), Consume: copyStrings(d.ConsumeSDKs)},
		Causes:          copyStrings(d.Causes),
	}
}

// copyFloat returns a new pointer to the value of p, or nil, so a report shares no memory with
// the summary it was built from.
func copyFloat(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// copyStrings returns a copy of xs that is never nil.
func copyStrings(xs []string) []string {
	return append(make([]string, 0, len(xs)), xs...)
}

// JSON encodes the report: two-space indentation, one trailing newline, no null list.
func JSON(r Report) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	// Encode writes exactly one trailing newline.
	if err := enc.Encode(withoutNilLists(r)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// withoutNilLists returns a copy of r in which every nil list is an empty one; r is not changed.
func withoutNilLists(r Report) Report {
	dests := make([]Destination, len(r.Destinations))
	for i, d := range r.Destinations {
		if d.Breaks == nil {
			d.Breaks = []Break{}
		}
		if d.Causes == nil {
			d.Causes = []string{}
		}
		if d.SDKs.Produce == nil {
			d.SDKs.Produce = []string{}
		}
		if d.SDKs.Consume == nil {
			d.SDKs.Consume = []string{}
		}
		dests[i] = d
	}
	r.Destinations = dests
	return r
}

// The footer line of a sampled input.
const sampledWarning = "warning: the input is sampled; producer counts are left out and the rates may hide breaks"

// Table renders the report as a plain-text table.
func Table(r Report) string {
	sampled := r.Input.Sampled
	header := []string{"SYSTEM", "DESTINATION"}
	if !sampled {
		header = append(header, "PRODUCED")
	}
	header = append(header, "CONSUMED", "POLLS", "CONNECTED", "LINKED", "UNSEEN", "ORPHAN", "INTERNAL", "ORPHAN%", "BREAKS", "CAUSES")

	rows := [][]string{header}
	for _, d := range r.Destinations {
		row := []string{cellText(d.System), cellText(d.Destination)}
		if !sampled {
			row = append(row, strconv.Itoa(d.Produced))
		}
		row = append(row,
			strconv.Itoa(d.Consumed),
			strconv.Itoa(d.Polls),
			strconv.Itoa(d.Classes.Connected),
			strconv.Itoa(d.Classes.Linked),
			strconv.Itoa(d.Classes.LinkedUnseen),
			strconv.Itoa(d.Classes.Orphan),
			strconv.Itoa(d.Classes.Internal),
			rateCell(d),
			strconv.Itoa(d.ConfirmedBreaks),
			causesCell(d.Causes),
		)
		rows = append(rows, row)
	}

	widths := make([]int, len(header))
	for _, row := range rows {
		for i, c := range row {
			widths[i] = max(widths[i], utf8.RuneCountInString(c))
		}
	}

	var b strings.Builder
	for _, row := range rows {
		for i, c := range row {
			b.WriteString(c)
			if i < len(row)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-utf8.RuneCountInString(c)+2))
			}
		}
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	if sampled {
		b.WriteString(sampledWarning + "\n")
	}
	b.WriteString("unplaced: " + strconv.Itoa(r.Unplaced.MessagingSpansWithoutDestination) + " messaging spans without a destination\n")
	if r.Input.UnparsedLines > 0 {
		b.WriteString("unparsed lines: " + strconv.Itoa(r.Input.UnparsedLines) + "\n")
	}
	if r.Input.DuplicateSpans > 0 {
		b.WriteString("duplicate spans: " + strconv.Itoa(r.Input.DuplicateSpans) + "\n")
	}
	b.WriteString("status: " + cellText(r.Status) + "\n")
	return b.String()
}

// cellText replaces every white-space or control character of s with an underscore, so text from
// the input can neither break a line nor shift a column.
func cellText(s string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsSpace(c) || unicode.IsControl(c) {
			return '_'
		}
		return c
	}, s)
}

func rateCell(d Destination) string {
	switch {
	case d.Suppressed:
		return "suppressed"
	case d.OrphanPct == nil:
		return "-"
	default:
		return strconv.FormatFloat(*d.OrphanPct, 'f', 1, 64)
	}
}

func causesCell(causes []string) string {
	if len(causes) == 0 {
		return "-"
	}
	parts := make([]string, len(causes))
	for i, c := range causes {
		parts[i] = cellText(c)
	}
	return strings.Join(parts, ",")
}
