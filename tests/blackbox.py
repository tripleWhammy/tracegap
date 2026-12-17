"""Black-box helpers for the acceptance tests: build OTLP JSON and run the tracegap binary."""

import json
import subprocess
from pathlib import Path
from typing import Any

from tests.gotool import ROOT, binary

KINDS = {"unspecified": 0, "internal": 1, "server": 2, "client": 3, "producer": 4, "consumer": 5}
QUEUE_URL = "https://sqs.us-east-1.amazonaws.com/123456789012/"
OTELAWS = "go.opentelemetry.io/contrib/instrumentation/github.com/aws/aws-sdk-go-v2/otelaws"

Span = dict[str, Any]


def tid(n: int) -> str:
    """The trace id numbered n."""
    return f"{n:032x}"


def sid(n: int) -> str:
    """The span id numbered n."""
    return f"{n:016x}"


def span(
    trace: int,
    number: int,
    parent: int = 0,
    kind: str = "internal",
    attrs: dict[str, str] | None = None,
    links: list[tuple[int, int]] | None = None,
    lang: str = "python",
    scope: str = "example.instrumentation",
    state: str = "",
) -> Span:
    """One span; parent is a span number, 0 for none; links are (trace, span) numbers."""
    return {
        "trace": trace,
        "span": number,
        "parent": parent,
        "kind": kind,
        "attrs": attrs or {},
        "links": links or [],
        "lang": lang,
        "scope": scope,
        "state": state,
    }


def producer(
    trace: int,
    number: int,
    parent: int = 0,
    system: str = "aws_sqs",
    name: str = "orders",
    **kw: Any,
) -> Span:
    """A PRODUCER span that names its system and destination."""
    extra = kw.pop("attrs", {})
    attrs = {"messaging.system": system, "messaging.destination.name": name, **extra}
    return span(trace, number, parent, "producer", attrs, **kw)


def consumer(
    trace: int,
    number: int,
    parent: int = 0,
    system: str = "aws_sqs",
    name: str = "orders",
    **kw: Any,
) -> Span:
    """A CONSUMER span that names its system and destination."""
    extra = kw.pop("attrs", {})
    attrs = {"messaging.system": system, "messaging.destination.name": name, **extra}
    return span(trace, number, parent, "consumer", attrs, **kw)


def document(spans: list[Span]) -> dict[str, Any]:
    """One OTLP JSON document with one resourceSpans entry per span."""
    out: list[dict[str, Any]] = []
    for s in spans:
        body: dict[str, Any] = {
            "traceId": tid(s["trace"]),
            "spanId": sid(s["span"]),
            "parentSpanId": sid(s["parent"]) if s["parent"] else "",
            "name": f"span {s['span']}",
            "kind": KINDS[s["kind"]],
            "startTimeUnixNano": str(1_700_000_000_000_000_000 + s["span"]),
            "attributes": [{"key": k, "value": {"stringValue": v}} for k, v in s["attrs"].items()],
            "links": [{"traceId": tid(t), "spanId": sid(n)} for t, n in s["links"]],
        }
        if s["state"]:
            body["traceState"] = s["state"]
        resource = [
            {"key": "service.name", "value": {"stringValue": "svc"}},
            {"key": "telemetry.sdk.language", "value": {"stringValue": s["lang"]}},
        ]
        out.append(
            {
                "resource": {"attributes": resource},
                "scopeSpans": [{"scope": {"name": s["scope"]}, "spans": [body]}],
            }
        )
    return {"resourceSpans": out}


def write_lines(path: Path, spans: list[Span]) -> Path:
    """Write spans as the file exporter does: one document per line (here one span per line)."""
    path.write_text("".join(json.dumps(document([s])) + "\n" for s in spans))
    return path


def run(*args: str | Path, stdin: str | None = None) -> subprocess.CompletedProcess[str]:
    """Run the tracegap binary from the repository root."""
    return subprocess.run(
        [str(binary()), *[str(a) for a in args]],
        check=False,
        cwd=ROOT,
        input=stdin,
        capture_output=True,
        text=True,
        timeout=120,
    )


def scan_json(*args: str | Path) -> tuple[int, dict[str, Any]]:
    """Run `tracegap scan ... --format json`; return the exit code and the decoded report."""
    r = run("scan", *args, "--format", "json")
    assert r.returncode in (0, 1), f"tracegap scan: exit {r.returncode}\n{r.stderr[-2000:]}"
    report = json.loads(r.stdout)
    assert isinstance(report, dict), "the report is a JSON object"
    return r.returncode, report


def destination(report: dict[str, Any], system: str, name: str) -> dict[str, Any]:
    """The destination row of a report."""
    rows = [d for d in report["destinations"] if d["system"] == system and d["destination"] == name]
    listed = [(d["system"], d["destination"]) for d in report["destinations"]]
    assert len(rows) == 1, f"no single destination {system}/{name} among {listed}"
    return rows[0]
