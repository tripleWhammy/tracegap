// The scan subcommand.
package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/tripleWhammy/tracegap/internal/cause"
	"github.com/tripleWhammy/tracegap/internal/classify"
	"github.com/tripleWhammy/tracegap/internal/graph"
	"github.com/tripleWhammy/tracegap/internal/hop"
	"github.com/tripleWhammy/tracegap/internal/otlp"
	"github.com/tripleWhammy/tracegap/internal/report"
	"github.com/tripleWhammy/tracegap/internal/semconv"
	"github.com/tripleWhammy/tracegap/internal/stats"
)

// stdinName is the input that means standard input, and the name its errors carry.
const stdinName = "-"

// scanOptions is a checked command line.
type scanOptions struct {
	inputs       []string
	format       string
	out          string // "" for standard output
	maxOrphanPct *float64
	minConsumers int
	systems      []string // nil for all systems
	destination  string   // "" for all names
	allowSampled bool
}

// runScan runs `tracegap scan` with the arguments after "scan".
func runScan(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts, err := scanParseArgs(args)
	if err != nil {
		return scanFail(stderr, err.Error())
	}
	if opts.out != "" {
		if err := scanCheckOutIsNoInput(opts); err != nil {
			return scanFail(stderr, err.Error())
		}
	}

	var (
		spans    []otlp.Span
		unparsed int
	)
	for _, in := range opts.inputs {
		b, err := scanReadInput(in, stdin)
		if err != nil {
			return scanFail(stderr, scanShow(in)+": "+err.Error())
		}
		spans = append(spans, b.Spans...)
		unparsed += b.Unparsed
	}

	ix := graph.New(spans)
	sampled := stats.Sampled(ix.Spans())
	if sampled && !opts.allowSampled {
		return scanFail(stderr, "the input is sampled (a trace state carries a sampling threshold), "+
			"so classes and rates would be wrong; pass --allow-sampled to scan it anyway")
	}

	lim := stats.Limits{MaxOrphanPct: opts.maxOrphanPct, MinConsumers: opts.minConsumers}
	res := classify.Classify(hop.Extract(ix.Spans()), ix)
	sum := stats.Compute(res, classify.ConfirmedBreaks(res), lim)
	// Causes look at every destination (a queue's rule may need its topic); the filters
	// only choose which of them the report lists.
	sum = cause.Annotate(sum)
	sum, err = stats.Select(sum, opts.systems, opts.destination)
	if err != nil {
		return scanFail(stderr, "--destination: "+err.Error())
	}

	in := report.Input{
		Files:          len(opts.inputs),
		Spans:          len(ix.Spans()),
		DuplicateSpans: ix.Duplicates(),
		UnparsedLines:  unparsed,
		Traces:         ix.Traces(),
		Sampled:        sampled,
	}
	r := report.Build(in, lim, sum)

	var text []byte
	switch opts.format {
	case "json":
		text, err = report.JSON(r)
		if err != nil {
			return scanFail(stderr, "cannot encode the report: "+err.Error())
		}
	case "md":
		text = []byte(report.Markdown(r))
	default:
		text = []byte(report.Table(r))
	}

	if opts.out == "" {
		if _, err := stdout.Write(text); err != nil {
			return scanFail(stderr, "cannot write the report: "+err.Error())
		}
	} else if err := scanWriteFile(opts.out, text); err != nil {
		return scanFail(stderr, err.Error())
	}

	if r.Status == report.StatusOverLimit {
		return ExitOverLimit
	}
	return ExitOK
}

// scanFail writes one error line and returns the tool-error code.
func scanFail(stderr io.Writer, msg string) int {
	_, _ = fmt.Fprintf(stderr, "tracegap: %s\n", msg)
	return ExitError
}

// scanParseArgs checks the command line. Flags and inputs may come in any order; a flag given
// twice takes its last value; after "--" every argument is an input.
func scanParseArgs(args []string) (scanOptions, error) {
	opts := scanOptions{format: "table", minConsumers: 20}
	stdinSeen := false
	addInput := func(a string) error {
		if a == stdinName {
			if stdinSeen {
				return errors.New("standard input (-) may be given only once")
			}
			stdinSeen = true
		}
		opts.inputs = append(opts.inputs, a)
		return nil
	}

	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			for _, rest := range args[i+1:] {
				if err := addInput(rest); err != nil {
					return scanOptions{}, err
				}
			}
			break
		}
		if a == stdinName || !strings.HasPrefix(a, "-") {
			if err := addInput(a); err != nil {
				return scanOptions{}, err
			}
			continue
		}

		name, value, hasValue := strings.Cut(a, "=")
		if name == "--allow-sampled" {
			v := true
			if hasValue {
				switch value {
				case "true":
				case "false":
					v = false
				default:
					return scanOptions{}, fmt.Errorf("--allow-sampled takes no value, or true or false, not %s",
						scanShow(value))
				}
			}
			opts.allowSampled = v
			continue
		}
		if !scanTakesValue(name) {
			//nolint:staticcheck // ST1005: printed to the user as two lines
			return scanOptions{}, fmt.Errorf("unknown flag %s\nRun 'tracegap help' for usage.", scanShow(name))
		}
		if !hasValue {
			if i+1 >= len(args) {
				return scanOptions{}, fmt.Errorf("%s needs a value", name)
			}
			i++
			value = args[i]
		}
		if err := opts.set(name, value); err != nil {
			return scanOptions{}, err
		}
	}

	if len(opts.inputs) == 0 {
		return scanOptions{}, errors.New("scan needs at least one input: a file, or - for standard input")
	}
	return opts, nil
}

// scanTakesValue reports whether name is a flag that takes a value.
func scanTakesValue(name string) bool {
	switch name {
	case "--format", "--out", "--max-orphan-pct", "--min-consumers", "--system", "--destination":
		return true
	}
	return false
}

// set checks and records the value of one flag that takes a value.
func (o *scanOptions) set(name, value string) error {
	switch name {
	case "--format":
		if value != "table" && value != "json" && value != "md" {
			return fmt.Errorf("--format must be table, json or md, not %s", scanShow(value))
		}
		o.format = value
	case "--out":
		if value == "" {
			return errors.New("--out needs a file path")
		}
		o.out = value
	case "--max-orphan-pct":
		f, err := strconv.ParseFloat(value, 64)
		if err != nil || math.IsNaN(f) || f < 0 || f > 100 {
			return fmt.Errorf("--max-orphan-pct must be a number from 0 to 100, not %s", scanShow(value))
		}
		o.maxOrphanPct = &f
	case "--min-consumers":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("--min-consumers must be a whole number, 0 or more, not %s", scanShow(value))
		}
		o.minConsumers = n
	case "--system":
		known := map[string]bool{}
		var ids []string
		for _, s := range semconv.Systems() {
			known[s.ID] = true
			ids = append(ids, s.ID)
		}
		systems := strings.Split(value, ",")
		for _, s := range systems {
			if !known[s] {
				return fmt.Errorf("--system: %s is not a system id; the ids are %s",
					scanShow(s), strings.Join(ids, ", "))
			}
		}
		o.systems = systems
	case "--destination":
		// An empty pattern would match no name at all; it is far likelier a mistake.
		if value == "" {
			return errors.New("--destination needs a pattern")
		}
		if _, err := path.Match(value, ""); err != nil {
			return fmt.Errorf("--destination: %s is not a valid pattern", scanShow(value))
		}
		o.destination = value
	}
	return nil
}

// scanReadInput reads one input; it is an error when the input holds no span.
func scanReadInput(name string, stdin io.Reader) (otlp.Batch, error) {
	var r io.Reader
	if name == stdinName {
		if stdin == nil {
			stdin = strings.NewReader("")
		}
		r = stdin
	} else {
		info, err := os.Stat(name)
		if err != nil {
			return otlp.Batch{}, scanOSError(err)
		}
		if info.IsDir() {
			return otlp.Batch{}, errors.New("is a directory")
		}
		f, err := os.Open(name)
		if err != nil {
			return otlp.Batch{}, scanOSError(err)
		}
		defer func() { _ = f.Close() }()
		r = f
	}

	b, err := otlp.Read(r, otlp.Options{})
	if errors.Is(err, otlp.ErrTooLarge) {
		return otlp.Batch{}, fmt.Errorf("larger than the limit of %d bytes", otlp.DefaultMaxBytes)
	}
	if err != nil {
		return otlp.Batch{}, fmt.Errorf("cannot read: %v", scanOSError(err))
	}
	if len(b.Spans) == 0 {
		if b.Unparsed > 0 {
			return otlp.Batch{}, fmt.Errorf("no span found (%d unparsed lines)", b.Unparsed)
		}
		return otlp.Batch{}, errors.New("no span found")
	}
	return b, nil
}

// scanOSError drops the path that an *fs.PathError repeats, since the caller names the input.
func scanOSError(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// scanCheckOutIsNoInput refuses an --out file that is one of the inputs: tracegap never writes
// to its inputs.
func scanCheckOutIsNoInput(o scanOptions) error {
	outInfo, err := os.Stat(o.out)
	if err != nil {
		return nil // a file that does not exist yet is no input
	}
	for _, in := range o.inputs {
		if in == stdinName {
			continue
		}
		if inInfo, err := os.Stat(in); err == nil && os.SameFile(inInfo, outInfo) {
			return fmt.Errorf("--out %s is also an input; tracegap never writes to its inputs", scanShow(o.out))
		}
	}
	return nil
}

// scanWriteFile replaces the file at name with text through a temporary file in the same
// directory and a rename, so a reader sees the old file or the whole new one. On failure the
// temporary file is removed and any file at name is left as it was.
func scanWriteFile(name string, text []byte) (err error) {
	dir := filepath.Dir(name)
	tmp, err := os.CreateTemp(dir, ".tracegap-*.tmp")
	if err != nil {
		return fmt.Errorf("--out %s: cannot create a file in %s: %v", scanShow(name), scanShow(dir), scanOSError(err))
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	// Keep the mode of a file being replaced; a new file gets the usual 0644.
	mode := fs.FileMode(0o644)
	if info, statErr := os.Stat(name); statErr == nil && info.Mode().IsRegular() {
		mode = info.Mode().Perm()
	}
	if err = tmp.Chmod(mode); err != nil {
		return fmt.Errorf("--out %s: %v", scanShow(name), scanOSError(err))
	}
	if _, err = tmp.Write(text); err != nil {
		return fmt.Errorf("--out %s: cannot write: %v", scanShow(name), scanOSError(err))
	}
	if err = tmp.Sync(); err != nil {
		return fmt.Errorf("--out %s: cannot write: %v", scanShow(name), scanOSError(err))
	}
	if err = tmp.Close(); err != nil {
		return fmt.Errorf("--out %s: cannot write: %v", scanShow(name), scanOSError(err))
	}
	if err = os.Rename(tmpName, name); err != nil {
		var le *os.LinkError
		if errors.As(err, &le) {
			err = le.Err
		}
		return fmt.Errorf("--out %s: cannot replace the file: %v", scanShow(name), err)
	}
	return nil
}

// scanShow is a file name or flag value as an error message shows it: as given when every
// character is printable, quoted otherwise, so no control character reaches the terminal.
func scanShow(s string) string {
	for _, r := range s {
		if !strconv.IsPrint(r) {
			return strconv.Quote(s)
		}
	}
	if s == "" {
		return `""`
	}
	return s
}
