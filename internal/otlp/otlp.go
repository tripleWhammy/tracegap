// Package otlp reads OTLP trace data in its JSON encoding, as the Collector's file exporter writes it.
package otlp

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
)

// DefaultMaxBytes is the input size limit Read applies when Options.MaxBytes is 0.
const DefaultMaxBytes int64 = 256 << 20

// ErrTooLarge is wrapped by the error Read returns for an input over the size limit.
var ErrTooLarge = errors.New("otlp: input too large")

// Kind is a span kind, with the numbering of the OTLP enum.
type Kind int

// The span kinds.
const (
	KindUnspecified Kind = iota
	KindInternal
	KindServer
	KindClient
	KindProducer
	KindConsumer
)

// String returns UNSPECIFIED, INTERNAL, SERVER, CLIENT, PRODUCER or CONSUMER.
func (k Kind) String() string {
	switch k {
	case KindInternal:
		return "INTERNAL"
	case KindServer:
		return "SERVER"
	case KindClient:
		return "CLIENT"
	case KindProducer:
		return "PRODUCER"
	case KindConsumer:
		return "CONSUMER"
	default:
		return "UNSPECIFIED"
	}
}

// Link is one span link.
type Link struct {
	TraceID string // 32 lower-case hex digits
	SpanID  string // 16 lower-case hex digits
}

// Span is one span with the fields tracegap uses.
type Span struct {
	TraceID       string // 32 lower-case hex digits
	SpanID        string // 16 lower-case hex digits
	ParentSpanID  string // 16 lower-case hex digits, or "" for a span without a parent id
	Name          string
	Kind          Kind
	StartUnixNano uint64
	TraceState    string
	Attributes    map[string]string // never nil; values rendered as text
	Links         []Link
	Service       string // the resource's service.name
	SDKLanguage   string // the resource's telemetry.sdk.language
	Scope         string // the instrumentation scope's name
}

// Batch is what one input held.
type Batch struct {
	Spans    []Span // in input order
	Unparsed int    // documents (lines) that did not parse and were skipped
}

// Options tunes Read.
type Options struct {
	MaxBytes int64 // the input size limit in bytes; 0 means DefaultMaxBytes
}

var bom = []byte{0xef, 0xbb, 0xbf}

// Read reads one input: a single OTLP JSON document, or one document per line.
func Read(r io.Reader, o Options) (Batch, error) {
	data, err := readLimited(r, o.MaxBytes)
	if err != nil {
		return Batch{}, err
	}
	data = bytes.TrimPrefix(data, bom)

	var b Batch
	add := func(doc []byte) {
		spans, ok := parseDocument(doc)
		if !ok {
			b.Unparsed++
			return
		}
		b.Spans = append(b.Spans, spans...)
	}

	whole := trimJSONSpace(data)
	if len(whole) == 0 {
		return b, nil
	}
	if isValidJSON(whole) {
		add(whole)
		return b, nil
	}
	// Not one JSON value: one document per line. bytes.IndexByte has no line
	// length limit, unlike a bufio.Scanner.
	for len(data) > 0 {
		var line []byte
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			line, data = data[:i], data[i+1:]
		} else {
			line, data = data, nil
		}
		line = bytes.TrimSuffix(line, []byte{'\r'})
		if len(trimJSONSpace(line)) == 0 {
			continue
		}
		add(line)
	}
	return b, nil
}

// readLimited reads all of r, refusing an input longer than the limit. It
// reads at most one byte past the limit, so an endless reader ends.
func readLimited(r io.Reader, maxBytes int64) ([]byte, error) {
	limit := maxBytes
	if limit == 0 {
		limit = DefaultMaxBytes
	}
	if limit < 0 {
		return nil, fmt.Errorf("%w: the size limit %d is negative", ErrTooLarge, limit)
	}
	readMax := limit
	if readMax < math.MaxInt64 {
		readMax++
	}
	data, err := io.ReadAll(io.LimitReader(r, readMax))
	if err != nil {
		return nil, fmt.Errorf("otlp: read: %w", err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrTooLarge, limit)
	}
	return data, nil
}
