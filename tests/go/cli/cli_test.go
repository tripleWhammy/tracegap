// Black-box tests of cli.Main: usage, version and routing (bead B01).
package cli_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/tripleWhammy/tracegap/internal/cli"
)

func run(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = cli.Main(args, strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

func TestExitCodes(t *testing.T) {
	if cli.ExitOK != 0 || cli.ExitOverLimit != 1 || cli.ExitError != 2 {
		t.Errorf("exit codes = %d, %d, %d; want 0, 1, 2", cli.ExitOK, cli.ExitOverLimit, cli.ExitError)
	}
}

func checkUsage(t *testing.T, what, usage string) {
	t.Helper()
	if !strings.HasPrefix(usage, "Usage:") {
		t.Errorf("%s: the usage text begins \"Usage:\", got %.40q", what, usage)
	}
	for _, s := range []string{
		"tracegap scan", "tracegap explain", "tracegap rules", "tracegap version",
		"--format", "--out", "--max-orphan-pct", "--min-consumers", "--system", "--destination", "--allow-sampled",
		"Exit codes:",
	} {
		if !strings.Contains(usage, s) {
			t.Errorf("%s: the usage text does not mention %q", what, s)
		}
	}
	for _, line := range strings.Split(usage, "\n") {
		if len(line) > 100 {
			t.Errorf("%s: a usage line is %d characters long; at most 100: %q", what, len(line), line)
		}
	}
	if !strings.HasSuffix(usage, "\n") {
		t.Errorf("%s: the usage text ends with a newline", what)
	}
}

func TestNoArgumentsIsAnError(t *testing.T) {
	code, stdout, stderr := run()
	if code != 2 || stdout != "" {
		t.Errorf("no arguments: exit %d, stdout %q; want 2 and nothing on stdout", code, stdout)
	}
	checkUsage(t, "no arguments (stderr)", stderr)
}

func TestHelp(t *testing.T) {
	_, want, _ := run("help")
	for _, arg := range []string{"help", "-h", "--help"} {
		code, stdout, stderr := run(arg)
		if code != 0 || stderr != "" {
			t.Errorf("%s: exit %d, stderr %q; want 0 and nothing on stderr", arg, code, stderr)
		}
		checkUsage(t, arg, stdout)
		if stdout != want {
			t.Errorf("%s prints a different text than help", arg)
		}
	}
	_, _, usageOnError := run()
	if usageOnError != want {
		t.Error("the usage text on stderr for no arguments is the same text help prints")
	}
}

func TestVersion(t *testing.T) {
	for _, arg := range []string{"version", "--version"} {
		code, stdout, stderr := run(arg)
		if code != 0 || stdout != "tracegap 0.1.0\n" || stderr != "" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q; want 0 and \"tracegap 0.1.0\\n\"", arg, code, stdout, stderr)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	for _, arg := range []string{"frobnicate", "Scan", "", "-x", "--", "-"} {
		code, stdout, stderr := run(arg, "file.json")
		if code != 2 || stdout != "" {
			t.Errorf("%q: exit %d, stdout %q; want 2 and nothing on stdout", arg, code, stdout)
		}
		if !strings.Contains(stderr, `unknown command "`+arg+`"`) || !strings.Contains(stderr, "tracegap help") {
			t.Errorf("%q: stderr %q; it names the command and points at tracegap help", arg, stderr)
		}
		if strings.Count(stderr, "\n") > 3 {
			t.Errorf("%q: the error is short, not the whole usage text: %q", arg, stderr)
		}
	}
}

func TestSubcommandsAreRouted(t *testing.T) {
	// Each subcommand, called in a way that is an error for it whatever it does otherwise: the
	// exit code is 2, nothing is printed on stdout, and Main does not report an unknown command.
	for _, args := range [][]string{{"scan"}, {"explain"}, {"rules", "--format", "xml"}} {
		code, stdout, stderr := run(args...)
		if code != 2 || stdout != "" || stderr == "" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want 2, nothing on stdout, a message on stderr", args, code, stdout, stderr)
		}
		if strings.Contains(stderr, "unknown command") {
			t.Errorf("%v: Main does not know the subcommand: %q", args, stderr)
		}
	}
}

func TestMainAcceptsNilStdin(t *testing.T) {
	var out, errb bytes.Buffer
	if code := cli.Main([]string{"version"}, nil, &out, &errb); code != 0 || out.String() != "tracegap 0.1.0\n" {
		t.Errorf("version with a nil stdin: exit %d, stdout %q", code, out.String())
	}
}
