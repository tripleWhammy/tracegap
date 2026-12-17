package report

import (
	"strings"
	"testing"
)

func TestJSONLeavesReportUnchanged(t *testing.T) {
	r := Report{Destinations: []Destination{{System: "kafka", Destination: "t"}}}
	if _, err := JSON(r); err != nil {
		t.Fatalf("JSON: %v", err)
	}
	d := r.Destinations[0]
	if d.Breaks != nil || d.Causes != nil || d.SDKs.Produce != nil || d.SDKs.Consume != nil {
		t.Errorf("JSON changed the lists of its argument: %+v", d)
	}
}

func TestTableColumnsLineUp(t *testing.T) {
	pct := 12.25
	r := Report{
		Status: StatusOK,
		Destinations: []Destination{
			{System: "kafka", Destination: "a-much-longer-topic-name", Produced: 123456, OrphanPct: &pct, Causes: []string{"x", "y"}},
			{System: "aws_sqs", Destination: "q", Consumed: 7},
		},
	}
	lines := strings.Split(Table(r), "\n")
	start := func(line string, cell int) int {
		fields := strings.Fields(line)
		pos := 0
		for i := 0; i <= cell; i++ {
			pos += strings.Index(line[pos:], fields[i])
			if i < cell {
				pos += len(fields[i])
			}
		}
		return pos
	}
	for cell := 0; cell < 13; cell++ {
		want := start(lines[0], cell)
		for _, row := range lines[1:3] {
			if got := start(row, cell); got != want {
				t.Errorf("cell %d of %q starts at %d; header cell starts at %d", cell, row, got, want)
			}
		}
	}
	if got := strings.Fields(lines[1])[10]; got != "12.2" && got != "12.3" {
		t.Errorf("rate cell = %q; want one decimal", got)
	}
	for _, l := range lines {
		if strings.HasSuffix(l, " ") {
			t.Errorf("trailing space in %q", l)
		}
	}
}

func TestCellText(t *testing.T) {
	if got := cellText("a b\tc\r\nd\x00e f g"); got != "a_b_c__d_e_f_g" {
		t.Errorf("cellText = %q", got)
	}
}
