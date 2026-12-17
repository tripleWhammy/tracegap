// Package report builds the tracegap-report/v1 document and renders it.
//
// This file is the report model. The JSON document it encodes to is described by
// schema/report-v1.json.
package report

// Fixed values of the report.
const (
	Schema          = "tracegap-report/v1"
	ToolName        = "tracegap"
	ToolVersion     = "0.1.0"
	StatusOK        = "ok"
	StatusOverLimit = "over_limit"
)

// MaxBreaksListed is how many confirmed breaks a destination lists; confirmed_breaks counts all.
const MaxBreaksListed = 20

// MaxVisibleRows is how many destinations the Markdown rendering shows before it folds the rest.
const MaxVisibleRows = 20

// Report is one tracegap-report/v1 document.
type Report struct {
	Schema       string        `json:"schema"`
	Tool         Tool          `json:"tool"`
	Input        Input         `json:"input"`
	Limits       Limits        `json:"limits"`
	Destinations []Destination `json:"destinations"`
	Unplaced     Unplaced      `json:"unplaced"`
	Status       string        `json:"status"`
}

// Tool names the program that wrote the report.
type Tool struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Input describes what was read.
type Input struct {
	Files          int  `json:"files"`
	Spans          int  `json:"spans"`           // distinct spans
	DuplicateSpans int  `json:"duplicate_spans"` // spans dropped because their ids were seen before
	UnparsedLines  int  `json:"unparsed_lines"`
	Traces         int  `json:"traces"`
	Sampled        bool `json:"sampled"`
}

// Limits echoes the two thresholds of the scan.
type Limits struct {
	MaxOrphanPct *float64 `json:"max_orphan_pct"` // null when no limit was given
	MinConsumers int      `json:"min_consumers"`
}

// Destination is one (system, destination) row.
type Destination struct {
	System          string   `json:"system"`
	Destination     string   `json:"destination"`
	Produced        int      `json:"produced"`
	Consumed        int      `json:"consumed"`
	Polls           int      `json:"polls"`
	Classes         Classes  `json:"classes"`
	OrphanPct       *float64 `json:"orphan_pct"` // null when suppressed or not computable
	ConfirmedBreaks int      `json:"confirmed_breaks"`
	Breaks          []Break  `json:"breaks"`
	Suppressed      bool     `json:"suppressed"`
	OverLimit       bool     `json:"over_limit"`
	SDKs            SDKs     `json:"sdks"`
	Causes          []string `json:"causes"`
}

// Classes counts the consumers of a destination by class.
type Classes struct {
	Connected    int `json:"connected"`
	Linked       int `json:"linked"`
	LinkedUnseen int `json:"linked_unseen"`
	Orphan       int `json:"orphan"`
	Internal     int `json:"internal"`
}

// Break is one confirmed break.
type Break struct {
	MessageID       string `json:"message_id"`
	ProducerTraceID string `json:"producer_trace_id"`
	ProducerSpanID  string `json:"producer_span_id"`
	ConsumerTraceID string `json:"consumer_trace_id"`
	ConsumerSpanID  string `json:"consumer_span_id"`
}

// SDKs lists the SDKs seen on each side of a destination.
type SDKs struct {
	Produce []string `json:"produce"`
	Consume []string `json:"consume"`
}

// Unplaced counts what could not be put under a named destination.
type Unplaced struct {
	MessagingSpansWithoutDestination int `json:"messaging_spans_without_destination"`
}
