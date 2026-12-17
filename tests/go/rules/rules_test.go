// Black-box tests of the explain and rules subcommands (bead B15).
package rules_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/tripleWhammy/tracegap/internal/cause"
	"github.com/tripleWhammy/tracegap/internal/cli"
	"github.com/tripleWhammy/tracegap/internal/semconv"
)

func run(args ...string) (code int, stdout, stderr string) {
	var out, errb bytes.Buffer
	code = cli.Main(args, strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

func allIDs() []string {
	var ids []string
	for _, r := range cause.Rules() {
		ids = append(ids, r.ID)
	}
	return append(ids, cause.Unexplained)
}

func TestExplain(t *testing.T) {
	ids := allIDs()
	if len(ids) != 8 {
		t.Fatalf("%d rule ids; want the seven rules and unexplained", len(ids))
	}
	for _, id := range ids {
		want, err := cause.Explain(id)
		if err != nil {
			t.Fatalf("cause.Explain(%q): %v", id, err)
		}
		code, stdout, stderr := run("explain", id)
		if code != 0 || stdout != want || stderr != "" {
			t.Errorf("explain %s: exit %d, stdout %q, stderr %q; want 0 and the text of cause.Explain", id, code, stdout, stderr)
		}
		if !strings.HasPrefix(stdout, "Possible cause: ") {
			t.Errorf("explain %s: the output begins \"Possible cause: \", got %.40q", id, stdout)
		}
	}
}

func TestExplainErrors(t *testing.T) {
	code, stdout, stderr := run("explain", "no-such-rule")
	if code != 2 || stdout != "" {
		t.Errorf("explain no-such-rule: exit %d, stdout %q; want 2 and nothing on stdout", code, stdout)
	}
	if !strings.Contains(stderr, "no-such-rule") {
		t.Errorf("the error names the id that was asked for: %q", stderr)
	}
	for _, id := range allIDs() {
		if !strings.Contains(stderr, id) {
			t.Errorf("the error for an unknown rule lists the known ids; %q is missing: %q", id, stderr)
		}
	}
	for _, args := range [][]string{{"explain"}, {"explain", "producer-headers-only", "xray-header-only"}, {"explain", ""}, {"explain", "--format", "json"}} {
		code, stdout, stderr := run(args...)
		if code != 2 || stdout != "" || stderr == "" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want 2, nothing on stdout, a message on stderr", args, code, stdout, stderr)
		}
	}
}

func TestRulesMarkdown(t *testing.T) {
	code, md, stderr := run("rules")
	if code != 0 || stderr != "" {
		t.Fatalf("rules: exit %d, stderr %q", code, stderr)
	}
	for _, args := range [][]string{{"rules", "--format", "md"}, {"rules", "--format=md"}} {
		if c, out, _ := run(args...); c != 0 || out != md {
			t.Errorf("%v prints something else than rules without flags (exit %d)", args, c)
		}
	}
	if !strings.HasPrefix(md, "# tracegap rules\n\n") {
		t.Errorf("the document begins with its title and an empty line, got %.60q", md)
	}
	if !strings.HasSuffix(md, "\n") || strings.HasSuffix(md, "\n\n") {
		t.Error("the document ends with exactly one newline")
	}
	if !strings.Contains(md, "`tracegap rules --format md`") {
		t.Error("the document says which command generates it")
	}
	sections := []string{
		"\n## Cause rules\n\n| Id | Condition | Meaning | Check |\n| --- | --- | --- | --- |\n",
		"\n## Systems\n",
		"\n| System | messaging.system values | RPC service | Produce methods | Consume methods |\n| --- | --- | --- | --- | --- |\n",
		"\n## Attributes\n\n| Key | Current name | Older names |\n| --- | --- | --- |\n",
	}
	pos := 0
	for _, s := range sections {
		i := strings.Index(md[pos:], s)
		if i < 0 {
			t.Fatalf("the document lacks, or has out of order: %q", s)
		}
		pos += i + len(s)
	}
	for _, id := range allIDs() {
		r, _ := cause.Lookup(id)
		row := "\n| `" + id + "` | " + r.Condition + " | " + r.Meaning + " | " + r.Check + " |\n"
		if !strings.Contains(md, row) {
			t.Errorf("the cause table lacks the row %q", row)
		}
	}
	if strings.Index(md, "| `"+cause.Unexplained+"` |") < strings.Index(md, "| `destination-unknown` |") {
		t.Error("the unexplained row comes after the seven rules")
	}
	if !strings.Contains(md, semconv.Version()) {
		t.Errorf("the Systems section names the conventions version %s", semconv.Version())
	}
	for _, s := range semconv.Systems() {
		if !strings.Contains(md, "\n| `"+s.ID+"` | `"+s.ID+"`") {
			t.Errorf("the system table lacks a row that begins with `%s` and lists it first among its values", s.ID)
		}
		for _, m := range append(append([]string{}, s.ProduceMethods...), s.ConsumeMethods...) {
			if !strings.Contains(md, "`"+m+"`") {
				t.Errorf("the system table does not show the method %s of %s", m, s.ID)
			}
		}
	}
	if !strings.Contains(md, "\n| `kafka` | `kafka`") || !strings.Contains(md, "| `SendMessage`, `SendMessageBatch` | `ReceiveMessage` |\n") {
		t.Error("the system table row of aws_sqs ends with its produce and consume methods, comma separated")
	}
	for _, a := range semconv.Attrs() {
		if !strings.Contains(md, "\n| `"+string(a.Key)+"` | `"+a.Current+"` | ") {
			t.Errorf("the attribute table lacks the row of %s", a.Key)
		}
	}
	if !strings.Contains(md, "\n| `destination` | `messaging.destination.name` | `messaging.destination`") {
		t.Error("the attribute table shows older names in backquotes")
	}
	if !strings.Contains(md, "\n| `system` | `messaging.system` | - |\n") && len(mustAttr(t, semconv.AttrSystem).Older) == 0 {
		t.Error("an empty cell is written as -")
	}
	if _, again, _ := run("rules"); again != md {
		t.Error("two runs gave different text")
	}
}

func mustAttr(t *testing.T, key semconv.AttrKey) semconv.Attr {
	t.Helper()
	for _, a := range semconv.Attrs() {
		if a.Key == key {
			return a
		}
	}
	t.Fatalf("no attribute row for %s", key)
	return semconv.Attr{}
}

func TestRulesJSON(t *testing.T) {
	code, out, stderr := run("rules", "--format", "json")
	if code != 0 || stderr != "" {
		t.Fatalf("rules --format json: exit %d, stderr %q", code, stderr)
	}
	if !strings.HasPrefix(out, "{\n  \"schema\": \"tracegap-rules/v1\",\n") || !strings.HasSuffix(out, "\n}\n") {
		t.Errorf("the JSON is indented by two spaces, begins with the schema and ends with one newline: %.60q", out)
	}
	type rule struct {
		ID        string `json:"id"`
		Condition string `json:"condition"`
		Meaning   string `json:"meaning"`
		Check     string `json:"check"`
	}
	var doc struct {
		Schema         string `json:"schema"`
		SemconvVersion string `json:"semconv_version"`
		Rules          []rule `json:"rules"`
		Unexplained    rule   `json:"unexplained"`
		Systems        []struct {
			ID             string   `json:"id"`
			Values         []string `json:"values"`
			RPCService     string   `json:"rpc_service"`
			ScopeContains  []string `json:"scope_contains"`
			ProduceMethods []string `json:"produce_methods"`
			ConsumeMethods []string `json:"consume_methods"`
			Source         string   `json:"source"`
		} `json:"systems"`
		Attributes []struct {
			Key     string   `json:"key"`
			Current string   `json:"current"`
			Older   []string `json:"older"`
			Source  string   `json:"source"`
		} `json:"attributes"`
	}
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("the JSON does not decode into the documented shape: %v", err)
	}
	if doc.Schema != "tracegap-rules/v1" || doc.SemconvVersion != semconv.Version() {
		t.Errorf("schema %q, semconv_version %q", doc.Schema, doc.SemconvVersion)
	}
	rules := cause.Rules()
	if len(doc.Rules) != len(rules) {
		t.Fatalf("%d rules; want %d", len(doc.Rules), len(rules))
	}
	for i, r := range rules {
		if doc.Rules[i] != (rule{r.ID, r.Condition, r.Meaning, r.Check}) {
			t.Errorf("rules[%d] = %+v; want %+v", i, doc.Rules[i], r)
		}
	}
	u, _ := cause.Lookup(cause.Unexplained)
	if doc.Unexplained != (rule{u.ID, u.Condition, u.Meaning, u.Check}) {
		t.Errorf("unexplained = %+v; want %+v", doc.Unexplained, u)
	}
	systems := semconv.Systems()
	if len(doc.Systems) != len(systems) {
		t.Fatalf("%d systems; want %d", len(doc.Systems), len(systems))
	}
	same := func(a, b []string) bool { return (len(a) == 0 && len(b) == 0) || reflect.DeepEqual(a, b) }
	for i, s := range systems {
		g := doc.Systems[i]
		if g.ID != s.ID || g.RPCService != s.RPCService || g.Source != s.Source || !same(g.Values, s.Values) ||
			!same(g.ScopeContains, s.ScopeContains) || !same(g.ProduceMethods, s.ProduceMethods) || !same(g.ConsumeMethods, s.ConsumeMethods) {
			t.Errorf("systems[%d] = %+v; want %+v", i, g, s)
		}
	}
	attrs := semconv.Attrs()
	if len(doc.Attributes) != len(attrs) {
		t.Fatalf("%d attributes; want %d", len(doc.Attributes), len(attrs))
	}
	for i, a := range attrs {
		g := doc.Attributes[i]
		if g.Key != string(a.Key) || g.Current != a.Current || g.Source != a.Source || !same(g.Older, a.Older) {
			t.Errorf("attributes[%d] = %+v; want %+v", i, g, a)
		}
	}
	if strings.Contains(out, ": null") {
		t.Error("an empty list is written as [], never null")
	}
	if _, again, _ := run("rules", "--format=json"); again != out {
		t.Error("two runs gave different bytes")
	}
}

func TestRulesErrors(t *testing.T) {
	for _, args := range [][]string{
		{"rules", "--format", "xml"}, {"rules", "--format"}, {"rules", "extra"}, {"rules", "--format", "md", "extra"},
		{"rules", "--frobnicate"}, {"rules", "--format", ""},
	} {
		code, stdout, stderr := run(args...)
		if code != 2 || stdout != "" || stderr == "" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q; want 2, nothing on stdout, a message on stderr", args, code, stdout, stderr)
		}
	}
}
