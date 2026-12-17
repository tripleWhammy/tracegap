"""B14: the documents. Covers TGP-AC-20."""

import re
from pathlib import Path

import pytest

from tests.blackbox import run
from tests.gotool import ROOT

DRAFT = "docs/drafts/instrumentation-score-rule.md"
# A published copy has no ci/ (the publish step installs ci/github/ci.yml as
# .github/workflows/ci.yml) and leaves out docs/drafts/: the proposal is not posted.
PUBLISHED = not (ROOT / "ci").is_dir()
DOCS = (
    "README.md",
    "CHANGELOG.md",
    "docs/method.md",
    "docs/rules.md",
    "docs/collector-setup.md",
    *(() if PUBLISHED else (DRAFT,)),
)
EMAIL = re.compile(r"[\w.+-]+@[\w-]+\.[\w.-]+")
LINK = re.compile(r"\]\(([^)\s]+)\)")


def read(name: str) -> str:
    path = ROOT / name
    assert path.is_file(), f"{name} does not exist"
    text = path.read_text()
    assert text.strip(), f"{name} is empty"
    return text


def code_blocks(text: str, language: str = "") -> list[str]:
    return re.findall(rf"^```{language}[^\n]*\n(.*?)^```\s*$", text, re.MULTILINE | re.DOTALL)


def test_o12_b14_ac20_rules_doc_is_generated() -> None:
    r = run("rules", "--format", "md")
    assert r.returncode == 0 and r.stdout.startswith("# tracegap rules\n")
    assert read("docs/rules.md") == r.stdout, (
        "docs/rules.md is the output of `tracegap rules --format md`"
    )


def test_o12_b14_documents_exist_and_links_resolve() -> None:
    for name in DOCS:
        text = read(name)
        assert not EMAIL.search(text), f"{name} holds an e-mail address"
        lowered = text.lower()
        assert "co-authored-by" not in lowered and "generated with" not in lowered, (
            f"{name} holds an attribution line"
        )
        for target in LINK.findall(text):
            if target.startswith(("https://", "http://", "#")):
                continue
            assert not target.startswith("mailto:"), f"{name}: no mail links"
            file = (ROOT / Path(name).parent / target.split("#")[0]).resolve()
            assert file.exists(), f"{name}: the link {target} does not resolve"
            assert file.is_relative_to(ROOT), f"{name}: the link {target} leaves the repository"
    readme = read("README.md")
    for linked in (
        "docs/method.md",
        "docs/rules.md",
        "docs/collector-setup.md",
        "docs/prior-art.md",
        "LICENSE",
    ):
        assert f"]({linked})" in readme, f"README.md does not link {linked}"


def test_o12_b14_readme_quick_start() -> None:
    readme = read("README.md")
    assert readme.startswith("# tracegap\n")
    parts = re.split(r"^## Quick start\s*$", readme, maxsplit=1, flags=re.MULTILINE)
    assert len(parts) == 2, "README.md has a section '## Quick start'"
    blocks = code_blocks(parts[1].split("\n## ")[0], "sh")
    assert blocks, "the quick start holds a ```sh block"
    commands = [
        ln for ln in blocks[0].splitlines() if ln.strip() and not ln.lstrip().startswith("#")
    ]
    assert 1 <= len(commands) <= 5, f"the quick start is {len(commands)} commands; five or fewer"
    assert any(re.match(r"(\./)?tracegap scan \S", c) for c in commands), (
        "the quick start runs tracegap scan"
    )
    assert any(c.startswith("go ") for c in commands), "the quick start builds or installs with go"
    assert "--max-orphan-pct" in readme
    for code in ("`0`", "`1`", "`2`"):
        assert code in readme, f"README.md explains exit code {code}"


def test_o12_b14_method_doc() -> None:
    method = read("docs/method.md")
    for term in ("`connected`", "`linked`", "`linked_unseen`", "`orphan`", "`internal`", "`poll`"):
        assert term in method, f"docs/method.md does not explain {term}"
    assert "orphan / (connected + linked + linked_unseen + orphan)" in method
    for term in ("--min-consumers", "--allow-sampled", "confirmed break", "tracegap-report/v1"):
        assert term in method, f"docs/method.md does not mention {term}"
    assert re.search(r"^## Limits", method, re.MULTILINE), (
        "docs/method.md has a section on what the tool cannot tell"
    )


def test_o12_b14_collector_setup_doc() -> None:
    setup = read("docs/collector-setup.md")
    blocks = code_blocks(setup, "yaml")
    assert blocks, "docs/collector-setup.md holds a ```yaml block"
    config = blocks[0]
    for key in (
        "receivers:",
        "otlp:",
        "exporters:",
        "file:",
        "path:",
        "service:",
        "pipelines:",
        "traces:",
    ):
        assert re.search(rf"^\s*{key}", config, re.MULTILINE), (
            f"the Collector configuration lacks {key}"
        )
    assert "\t" not in config, "YAML is indented with spaces"
    assert "tracegap scan" in setup


def test_o12_b14_changelog_and_draft() -> None:
    changelog = read("CHANGELOG.md")
    assert re.search(r"^## \[0\.1\.0\]", changelog, re.MULTILINE), (
        "CHANGELOG.md has a section '## [0.1.0]'"
    )
    assert "## [Unreleased]" in changelog
    if PUBLISHED:
        pytest.skip("a published copy leaves out the unposted draft")
    draft = read(DRAFT)
    head = "\n".join(draft.splitlines()[:6])
    assert "draft" in head.lower() and "not posted" in head.lower(), (
        "the proposal says at its top that it is a draft, not posted"
    )
    assert "Instrumentation Score" in draft and "orphan" in draft.lower()
