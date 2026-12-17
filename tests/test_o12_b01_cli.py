"""B01: command line entry and standing files."""

import re

from tests.blackbox import run
from tests.gotool import ROOT, assert_go_tests

EMAIL = re.compile(r"[\w.+-]+@[\w-]+\.[\w.-]+")


def read(name: str) -> str:
    path = ROOT / name
    assert path.is_file(), f"{name} does not exist"
    text = path.read_text()
    assert text.strip(), f"{name} is empty"
    return text


def test_o12_b01_cli_go_tests() -> None:
    assert_go_tests("./tests/go/cli/...")


def test_o12_b01_binary_runs() -> None:
    r = run("version")
    assert (r.returncode, r.stdout, r.stderr) == (0, "tracegap 0.1.0\n", "")
    r = run()
    assert r.returncode == 2 and r.stdout == "" and r.stderr.startswith("Usage:")
    r = run("help")
    assert r.returncode == 0 and r.stdout.startswith("Usage:") and r.stderr == ""


def test_o12_b01_standing_files() -> None:
    licence = read("LICENSE")
    assert "Apache License" in licence and "Version 2.0, January 2004" in licence
    assert "TERMS AND CONDITIONS FOR USE, REPRODUCTION, AND DISTRIBUTION" in licence
    contributing = read("CONTRIBUTING.md")
    for needed in ("go test -race ./...", "gofmt", "go vet"):
        assert needed in contributing, f"CONTRIBUTING.md does not mention {needed!r}"
    security = read("SECURITY.md")
    assert "vulnerabilit" in security.lower()
    changelog = read("CHANGELOG.md")
    assert changelog.startswith("# Changelog") and "## [Unreleased]" in changelog
    for name, text in (
        ("CONTRIBUTING.md", contributing),
        ("SECURITY.md", security),
        ("CHANGELOG.md", changelog),
    ):
        assert not EMAIL.search(text), f"{name} holds an e-mail address"
        lowered = text.lower()
        assert "co-authored-by" not in lowered and "generated with" not in lowered, (
            f"{name} holds an attribution line"
        )


def test_o12_b01_ci_workflow() -> None:
    # The source keeps its workflow in ci/github/; .github/ holds only settings and templates. A
    # published copy has no ci/: the publish step installs ci/github/ci.yml as
    # .github/workflows/ci.yml, the only workflow there.
    workflows = ROOT / ".github" / "workflows"
    if (ROOT / "ci").is_dir():
        assert not workflows.exists(), (
            "workflow files live in ci/github/; the operator installs them"
        )
        ci = read("ci/github/ci.yml")
    else:
        installed = sorted(p.name for p in workflows.iterdir()) if workflows.is_dir() else []
        assert installed == ["ci.yml"], "the only workflow is .github/workflows/ci.yml"
        ci = read(".github/workflows/ci.yml")
    assert re.search(r"^on:\s*\n\s+pull_request:", ci, re.MULTILINE), (
        "the only trigger is pull_request"
    )
    assert "pull_request_target" not in ci
    assert not re.search(r"^\s+(push|schedule|workflow_dispatch|workflow_run):", ci, re.MULTILINE)
    assert re.search(r"^permissions:\s*\n\s+contents: read\s*$", ci, re.MULTILINE), (
        "top-level permissions: contents: read"
    )
    uses = re.findall(r"^\s*-?\s*uses:\s*(\S+)", ci, re.MULTILINE)
    assert uses, "the workflow uses no action"
    for u in uses:
        assert re.fullmatch(r"[\w.-]+/[\w./-]+@[0-9a-f]{40}", u), (
            f"action {u} is not pinned to a commit SHA"
        )
    for needed in ("go vet ./...", "go test -race ./...", "gofmt -l", "golangci-lint"):
        assert needed in ci, f"the workflow does not run {needed!r}"
    assert "secrets." not in ci, "the workflow needs no secret"


def test_o12_b01_lint_config() -> None:
    config = read(".golangci.yml")
    assert re.search(r"^linters:", config, re.MULTILINE)
