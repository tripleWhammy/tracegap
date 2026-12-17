// Package cli is the tracegap command line: usage, routing and exit codes.
package cli

import (
	"fmt"
	"io"

	"github.com/tripleWhammy/tracegap/internal/report"
)

// The exit codes.
const (
	ExitOK        = 0 // completed, and no destination is over the limit
	ExitOverLimit = 1 // at least one destination is over --max-orphan-pct
	ExitError     = 2 // tool error: unreadable input, no spans, bad flag
)

// usage is written verbatim for help and, on standard error, when no command is given.
// No line may exceed 100 characters.
const usage = `Usage:
  tracegap scan [flags] <file>... | -   report where trace context is lost at messaging hops
  tracegap explain <rule-id>            explain a cause rule
  tracegap rules [--format md|json]     print the cause rules and the system table
  tracegap version                      print the version
  tracegap help                         print this text

Inputs are OTLP JSON or JSON Lines files; - reads standard input.

Scan flags:
  --format table|json|md    output format (default table)
  --out <path>              write the report to this file (default standard output)
  --max-orphan-pct <n>      exit 1 when a destination's orphan rate is over n, 0 to 100
                            (default no limit)
  --min-consumers <n>       consumers a destination needs before it is judged (default 20)
  --system <ids>            only these systems, separated by commas (default all systems)
  --destination <pattern>   only destination names matching this pattern (default all names)
  --allow-sampled           accept sampled input (default off)

Exit codes:
  0  completed, and no destination is over the limit
  1  completed, and at least one destination is over --max-orphan-pct
  2  tool error: bad flag or argument, unreadable input, no spans, sampled input
`

// Main runs tracegap with the arguments after the program name and returns the exit code.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = io.WriteString(stderr, usage)
		return ExitError
	}
	switch args[0] {
	case "help", "-h", "--help":
		_, _ = io.WriteString(stdout, usage)
		return ExitOK
	case "version", "--version":
		_, _ = fmt.Fprintf(stdout, "tracegap %s\n", report.ToolVersion)
		return ExitOK
	case "scan":
		return runScan(args[1:], stdin, stdout, stderr)
	case "explain":
		return runExplain(args[1:], stdout, stderr)
	case "rules":
		return runRules(args[1:], stdout, stderr)
	}
	_, _ = fmt.Fprintf(stderr, "tracegap: unknown command %q\nRun 'tracegap help' for usage.\n", args[0])
	return ExitError
}
