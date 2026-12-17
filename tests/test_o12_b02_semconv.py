"""B02: internal/semconv and docs/prior-art.md."""

import re

from tests.gotool import ROOT, assert_go_tests


def test_o12_b02_semconv_go_tests() -> None:
    assert_go_tests("./tests/go/semconv/...")


def test_o12_b02_prior_art_doc() -> None:
    path = ROOT / "docs" / "prior-art.md"
    assert path.is_file(), "docs/prior-art.md does not exist"
    text = path.read_text()
    assert text.startswith("# Prior art\n")
    assert re.search(r"^Last checked: \d{4}-\d{2}-\d{2}$", text, re.MULTILINE), (
        "a line 'Last checked: YYYY-MM-DD'"
    )
    rows = [ln for ln in text.splitlines() if ln.startswith("| ")]
    assert len(rows) >= 6, "a table with a header, a separator and at least four tools"
    assert rows[0].startswith("| Tool | What it does | Why it does not cover this |")
    assert re.fullmatch(r"\|( ?:?-{3,}:? ?\|){3,}", rows[1]), (
        "the second table line is the separator"
    )
    body = rows[2:]
    for row in body:
        assert re.search(r"\]\(https://[^)\s]+\)", row), f"a row cites no https link: {row[:60]}"
    for tool in ("Instrumentation Score", "Tracetest", "Weaver", "Tempo"):
        assert any(tool in row for row in body), f"the table has no row for {tool}"
    assert "@" not in text.replace("https://", ""), "no e-mail address and no @mention"
