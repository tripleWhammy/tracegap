package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanParseArgsAfterDoubleDash(t *testing.T) {
	o, err := scanParseArgs([]string{"--format", "json", "--", "--format", "-", "--"})
	if err != nil {
		t.Fatal(err)
	}
	if o.format != "json" || strings.Join(o.inputs, " ") != "--format - --" {
		t.Errorf("options = %+v; after -- every argument is an input", o)
	}
	if _, err := scanParseArgs([]string{"-", "--", "-"}); err == nil {
		t.Error("- before and after -- is standard input twice")
	}
}

func TestScanParseArgsRejects(t *testing.T) {
	for _, args := range [][]string{
		{"--destination", "", "f"},
		{"--destination=", "f"},
		{"--out", "", "f"},
		{"-x", "f"},
		{"--allow-sampled=1", "f"},
		{"--max-orphan-pct", "-Inf", "f"},
	} {
		if _, err := scanParseArgs(args); err == nil {
			t.Errorf("%q: no error", args)
		}
	}
}

func TestScanRefusesToWriteItsInput(t *testing.T) {
	p := filepath.Join(t.TempDir(), "in.json")
	const content = "not a report\n"
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := Main([]string{"scan", p, "--out", p}, nil, &out, &errb); code != ExitError || out.Len() != 0 {
		t.Errorf("exit %d, stdout %q; want 2 and nothing", code, out.String())
	}
	if got, _ := os.ReadFile(p); string(got) != content {
		t.Error("the input was changed")
	}
	if !strings.HasPrefix(errb.String(), "tracegap: ") {
		t.Errorf("stderr %q", errb.String())
	}
}

func TestScanShowQuotesControlCharacters(t *testing.T) {
	if got := scanShow("a\x1b[31mb"); got != `"a\x1b[31mb"` {
		t.Errorf("scanShow = %s", got)
	}
	if got := scanShow("plain/file.json"); got != "plain/file.json" {
		t.Errorf("scanShow = %s", got)
	}
}
