"""B13: the fixtures and the end-to-end test over them.

Covers TGP-AC-10, TGP-AC-16 and TGP-AC-18.
"""

import json
import re
from pathlib import Path
from typing import Any

import pytest

from tests.blackbox import run
from tests.gotool import ROOT
from tests.schemacheck import assert_valid

FIXTURES = ROOT / "fixtures"
FLAGS = ("--format", "json", "--min-consumers", "1", "--max-orphan-pct", "5")
# directory -> (telemetry.sdk.language of its spans, the system and cause of the broken variant)
SDKS: dict[str, tuple[str, str, str]] = {
    "go": ("go", "aws_sqs", "producer-headers-only"),
    "java": ("java", "aws_sqs", "xray-header-only"),
    "js": ("nodejs", "aws_sqs", "sns-to-sqs-envelope"),
    "python": ("python", "aws_sqs", "lambda-batch-no-links"),
    "kafka": ("java", "kafka", "receive-without-process"),
}
VARIANTS = ("connected", "broken")


def spans_of(path: Path) -> list[dict[str, Any]]:
    """Every span of a fixture, with its resource attributes and scope name added."""
    assert path.is_file(), f"{path.relative_to(ROOT)} does not exist"
    out: list[dict[str, Any]] = []
    lines = [ln for ln in path.read_text().splitlines() if ln.strip()]
    assert lines, f"{path.relative_to(ROOT)} is empty"
    for line in lines:
        doc = json.loads(line)
        assert isinstance(doc, dict) and "resourceSpans" in doc, "one OTLP JSON document per line"
        for rs in doc["resourceSpans"]:
            res = {
                a["key"]: a["value"].get("stringValue")
                for a in rs.get("resource", {}).get("attributes", [])
            }
            for ss in rs.get("scopeSpans", []):
                for s in ss.get("spans", []):
                    attrs = {
                        a["key"]: next(iter(a["value"].values()), None)
                        for a in s.get("attributes", [])
                    }
                    out.append(
                        {
                            **s,
                            "attrs": attrs,
                            "resource": res,
                            "scope": ss.get("scope", {}).get("name", ""),
                        }
                    )
    return out


def scan(path: Path) -> tuple[int, str]:
    r = run("scan", path.relative_to(ROOT), *FLAGS)
    assert r.returncode in (0, 1), (
        f"tracegap scan {path.name}: exit {r.returncode}\n{r.stderr[-2000:]}"
    )
    return r.returncode, r.stdout


@pytest.mark.parametrize("sdk", list(SDKS))
def test_o12_b13_fixture_files(sdk: str) -> None:
    folder = FIXTURES / sdk
    language = SDKS[sdk][0]
    for variant in VARIANTS:
        spans = spans_of(folder / f"{variant}.json")
        assert len(spans) >= 6, (
            f"{sdk}/{variant}.json: at least three messages, produced and consumed"
        )
        assert any(s["resource"].get("telemetry.sdk.language") == language for s in spans), (
            f"{sdk}/{variant}.json has no span with telemetry.sdk.language {language}"
        )
        assert all(s["resource"].get("service.name") for s in spans), (
            "every resource names its service"
        )
        assert (folder / f"{variant}.report.json").is_file(), (
            f"{sdk}/{variant}.report.json does not exist"
        )
    source = folder / "SOURCE.md"
    assert source.is_file(), f"fixtures/{sdk}/SOURCE.md does not exist"
    text = source.read_text()
    for field in ("Instrumentation:", "Version:", "Source:", "Capture:"):
        assert re.search(rf"^{field} \S", text, re.MULTILINE), (
            f"SOURCE.md has no line '{field} ...'"
        )
    assert re.search(r"^Source: https://\S+$", text, re.MULTILINE), (
        "Source is an https link to the instrumentation"
    )
    assert re.search(r"^Capture: (synthetic|real)$", text, re.MULTILINE), (
        "Capture is synthetic or real"
    )


def test_o12_b13_fixture_shapes() -> None:
    go = spans_of(FIXTURES / "go" / "broken.json") + spans_of(FIXTURES / "go" / "connected.json")
    sends = [s for s in go if s["attrs"].get("rpc.method") == "SendMessage"]
    assert sends, "the go fixtures send with SendMessage"
    for s in sends:
        assert s["kind"] == 3 and s["scope"].endswith("/otelaws"), (
            "a go send is a CLIENT span of the otelaws scope"
        )
        assert (
            s["attrs"].get("rpc.service") == "SQS"
            and "messaging.destination.name" not in s["attrs"]
        )
        assert any(str(v).startswith("https://sqs.") for v in s["attrs"].values()), (
            "a go send carries the queue URL"
        )
    js = spans_of(FIXTURES / "js" / "broken.json")
    assert any(
        s["attrs"].get("rpc.service") == "SNS" and s["attrs"].get("rpc.method") == "Publish"
        for s in js
    ), "the js broken fixture publishes to SNS"
    python = spans_of(FIXTURES / "python" / "broken.json")
    by_id = {(s.get("traceId"), s.get("spanId")): s for s in python}

    def wrapped(s: dict[str, Any]) -> bool:
        if not s.get("parentSpanId"):
            return False
        parent = by_id.get((s.get("traceId"), s["parentSpanId"]))
        return (
            parent is not None
            and parent["kind"] == 2
            and not parent.get("parentSpanId")
            and parent["attrs"].get("faas.trigger") == "pubsub"
            and parent["resource"].get("service.name") == s["resource"].get("service.name")
        )

    lambdas = [s for s in python if s["kind"] == 5 and not s.get("links") and wrapped(s)]
    assert len(lambdas) >= 3, (
        "the python broken fixture has Lambda CONSUMER spans without links, each under a"
        " root SERVER span of the same service with faas.trigger pubsub"
    )
    kafka = spans_of(FIXTURES / "kafka" / "broken.json") + spans_of(
        FIXTURES / "kafka" / "connected.json"
    )
    hops = [s for s in kafka if s["attrs"].get("messaging.system") == "kafka"]
    assert {s["kind"] for s in hops} >= {4, 5}, "kafka fixtures have PRODUCER and CONSUMER spans"
    java = spans_of(FIXTURES / "java" / "broken.json")
    assert {s["resource"].get("telemetry.sdk.language") for s in java} > {"java"}, (
        "the java broken fixture has a java producer and a consumer of another SDK"
    )


@pytest.mark.parametrize("sdk", list(SDKS))
def test_o12_b13_ac18_fixture_pairs(sdk: str) -> None:
    _, system, cause = SDKS[sdk]
    folder = FIXTURES / sdk

    code, out = scan(folder / "connected.json")
    report = json.loads(out)
    assert code == 0 and report["status"] == "ok"
    consumed = [d for d in report["destinations"] if d["consumed"] > 0]
    assert consumed, "the connected variant has consumers"
    for d in consumed:
        assert d["orphan_pct"] == 0.0 and d["classes"]["orphan"] == 0, (
            f"{d['system']}/{d['destination']}: {d}"
        )
        assert d["consumed"] >= 3
    assert out == (folder / "connected.report.json").read_text(), (
        "connected.report.json is the report of connected.json"
    )

    code, out = scan(folder / "broken.json")
    report = json.loads(out)
    assert code == 1 and report["status"] == "over_limit"
    hit = [d for d in report["destinations"] if d["system"] == system and cause in d["causes"]]
    assert len(hit) == 1, f"one {system} destination of the broken variant has the cause {cause}"
    assert hit[0]["orphan_pct"] == 100.0 and hit[0]["classes"]["orphan"] == hit[0]["consumed"] >= 3
    assert out == (folder / "broken.report.json").read_text(), (
        "broken.report.json is the report of broken.json"
    )


@pytest.mark.parametrize("variant", VARIANTS)
@pytest.mark.parametrize("sdk", list(SDKS))
def test_o12_b13_ac16_deterministic_and_valid(sdk: str, variant: str) -> None:
    path = FIXTURES / sdk / f"{variant}.json"
    first = scan(path)
    for _ in range(3):
        assert scan(path) == first, "two runs on the same input give identical bytes"
    report = json.loads(first[1])
    assert_valid(report)
    assert report["input"]["files"] == 1 and report["input"]["unparsed_lines"] == 0
    assert report["input"]["duplicate_spans"] == 0 and report["input"]["sampled"] is False


def test_o12_b13_ac10_go_broken_cause_and_explain() -> None:
    _, out = scan(FIXTURES / "go" / "broken.json")
    report = json.loads(out)
    causes = [c for d in report["destinations"] if d["system"] == "aws_sqs" for c in d["causes"]]
    assert "producer-headers-only" in causes
    r = run("explain", "producer-headers-only")
    assert r.returncode == 0 and r.stdout.startswith("Possible cause:") and r.stderr == ""
    assert "opentelemetry-go-contrib #1613" in r.stdout
