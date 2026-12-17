"""B10: internal/report, model, JSON and table."""

import copy
import json
import os
from pathlib import Path
from typing import Any

from tests.gotool import assert_go_tests, go
from tests.schemacheck import assert_valid, problems


def test_o12_b10_report_go_tests() -> None:
    assert_go_tests("./tests/go/report/...")


def test_o12_b10_sample_report_matches_schema(tmp_path: Path) -> None:
    out = tmp_path / "sample.json"
    os.environ["TRACEGAP_SAMPLE_REPORT"] = str(out)
    try:
        r = go("test", "-count=1", "-run", "^TestSampleReportFile$", "./tests/go/report/")
    finally:
        del os.environ["TRACEGAP_SAMPLE_REPORT"]
    assert r.returncode == 0 and out.is_file(), r.stdout[-3000:] + r.stderr[-3000:]
    report: dict[str, Any] = json.loads(out.read_text())
    assert_valid(report)
    assert len(report["destinations"]) == 3 and report["destinations"][0]["confirmed_breaks"] == 25

    # The schema is strict: each of these changes to the valid report must be refused.
    def changed(edit: Any) -> dict[str, Any]:
        doc = copy.deepcopy(report)
        edit(doc)
        return doc

    edits = {
        "an unknown top-level member": lambda d: d.update(extra=1),
        "a missing member": lambda d: d.pop("unplaced"),
        "another schema name": lambda d: d.update(schema="tracegap-report/v2"),
        "an unknown status": lambda d: d.update(status="fine"),
        "a negative count": lambda d: d["input"].update(spans=-1),
        "a rate over 100": lambda d: d["destinations"][0].update(orphan_pct=100.5),
        "a rate as text": lambda d: d["destinations"][0].update(orphan_pct="99.4"),
        "an unknown system": lambda d: d["destinations"][0].update(system="rabbitmq"),
        "an unknown cause": lambda d: d["destinations"][0].update(causes=["because"]),
        "causes as null": lambda d: d["destinations"][0].update(causes=None),
        "an upper-case trace id": lambda d: d["destinations"][0]["breaks"][0].update(
            producer_trace_id="A" * 32
        ),
        "too many listed breaks": lambda d: d["destinations"][0]["breaks"].extend(
            d["destinations"][0]["breaks"][:1]
        ),
        "a missing class": lambda d: d["destinations"][0]["classes"].pop("internal"),
        "an empty destination name": lambda d: d["destinations"][1].update(destination=""),
    }
    for name, edit in edits.items():
        assert problems(changed(edit)), f"the schema accepts a report with {name}"
