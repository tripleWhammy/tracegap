"""B12: the scan subcommand, and the acceptance criteria it completes.

Each test_o12_b12_acNN_* is acceptance criterion TGP-AC-NN, run
against the built binary.
"""

from pathlib import Path

from tests.blackbox import (
    OTELAWS,
    QUEUE_URL,
    Span,
    consumer,
    destination,
    producer,
    run,
    scan_json,
    sid,
    span,
    tid,
    write_lines,
)
from tests.gotool import assert_go_tests
from tests.schemacheck import assert_valid

LIMIT = ("--min-consumers", "1", "--max-orphan-pct", "5")


def test_o12_b12_scan_go_tests() -> None:
    assert_go_tests("./tests/go/scan/...")


def test_o12_b12_ac01_connected_consumer(tmp_path: Path) -> None:
    f = write_lines(tmp_path / "f.json", [producer(1, 1), consumer(1, 2, parent=1)])
    code, report = scan_json(f)
    assert code == 0
    assert_valid(report)
    d = destination(report, "aws_sqs", "orders")
    assert (d["produced"], d["consumed"]) == (1, 1)
    assert d["classes"] == {
        "connected": 1,
        "linked": 0,
        "linked_unseen": 0,
        "orphan": 0,
        "internal": 0,
    }


def test_o12_b12_ac02_orphan_is_over_the_limit(tmp_path: Path) -> None:
    f = write_lines(tmp_path / "f.json", [producer(1, 1), consumer(2, 2)])
    code, report = scan_json(f)
    assert code == 0 and report["status"] == "ok", "without a limit nothing is over it"
    assert destination(report, "aws_sqs", "orders")["classes"]["orphan"] == 1
    code, report = scan_json(f, *LIMIT)
    d = destination(report, "aws_sqs", "orders")
    assert code == 1 and report["status"] == "over_limit"
    assert d["classes"]["orphan"] == 1 and d["orphan_pct"] == 100.0 and d["over_limit"] is True


def test_o12_b12_ac03_linked_consumer(tmp_path: Path) -> None:
    f = write_lines(tmp_path / "f.json", [producer(1, 1), consumer(2, 2, links=[(1, 1)])])
    code, report = scan_json(f, *LIMIT)
    d = destination(report, "aws_sqs", "orders")
    assert code == 0 and report["status"] == "ok"
    assert d["classes"]["linked"] == 1 and d["classes"]["orphan"] == 0 and d["orphan_pct"] == 0.0


def test_o12_b12_ac04_link_to_a_span_outside_the_input(tmp_path: Path) -> None:
    f = write_lines(tmp_path / "f.json", [producer(1, 1), consumer(2, 2, links=[(77, 77)])])
    code, report = scan_json(f, *LIMIT)
    d = destination(report, "aws_sqs", "orders")
    assert code == 0
    assert (
        d["classes"]["linked_unseen"] == 1
        and d["classes"]["orphan"] == 0
        and d["classes"]["linked"] == 0
    )


def test_o12_b12_ac05_sns_to_sqs_fan_out(tmp_path: Path) -> None:
    publish = span(
        1,
        1,
        kind="client",
        attrs={
            "rpc.service": "SNS",
            "rpc.method": "Publish",
            "aws.sns.topic.arn": "arn:aws:sns:us-east-1:123456789012:order-events",
        },
    )
    f = write_lines(tmp_path / "f.json", [publish, consumer(1, 2, parent=1)])
    code, report = scan_json(f, *LIMIT)
    assert code == 0
    queue = destination(report, "aws_sqs", "orders")
    assert queue["classes"]["connected"] == 1 and queue["consumed"] == 1 and queue["produced"] == 0
    assert queue["causes"] == []
    topic = destination(report, "aws_sns", "order-events")
    assert topic["produced"] == 1 and topic["consumed"] == 0


def test_o12_b12_ac06_go_otelaws_send(tmp_path: Path) -> None:
    send = span(
        1,
        1,
        kind="client",
        lang="go",
        scope=OTELAWS,
        attrs={
            "rpc.system": "aws-api",
            "rpc.service": "SQS",
            "rpc.method": "SendMessage",
            "aws.sqs.queue.url": QUEUE_URL + "orders",
        },
    )
    f = write_lines(tmp_path / "f.json", [send])
    code, report = scan_json(f)
    assert code == 0
    d = destination(report, "aws_sqs", "orders")
    assert d["produced"] == 1 and d["consumed"] == 0
    assert d["sdks"] == {"produce": ["go otelaws"], "consume": []}
    assert report["unplaced"]["messaging_spans_without_destination"] == 0


def test_o12_b12_ac07_empty_receive_is_a_poll(tmp_path: Path) -> None:
    def receive(trace: int, count: str | None) -> Span:
        attrs = {
            "rpc.service": "SQS",
            "rpc.method": "ReceiveMessage",
            "aws.sqs.queue.url": QUEUE_URL + "orders",
        }
        if count is not None:
            attrs["messaging.batch.message_count"] = count
        return span(trace, trace, kind="client", lang="go", scope=OTELAWS, attrs=attrs)

    f = write_lines(tmp_path / "f.json", [receive(1, "0"), receive(2, "0"), receive(3, "2")])
    code, report = scan_json(f, "--min-consumers", "1")
    assert code == 0
    d = destination(report, "aws_sqs", "orders")
    assert d["polls"] == 2 and d["consumed"] == 1
    assert sum(d["classes"].values()) == 1, "a poll is in no consumer class"
    assert d["orphan_pct"] == 100.0, "the rate is over the one receive that returned messages"


def test_o12_b12_ac08_confirmed_break(tmp_path: Path) -> None:
    mid = {"messaging.message.id": "059f36b4-87a3-44ab-83d2-661975830a7d"}
    f = write_lines(tmp_path / "f.json", [producer(1, 11, attrs=mid), consumer(2, 22, attrs=mid)])
    code, report = scan_json(f)
    assert code == 0
    d = destination(report, "aws_sqs", "orders")
    assert d["confirmed_breaks"] == 1
    assert d["breaks"] == [
        {
            "message_id": mid["messaging.message.id"],
            "producer_trace_id": tid(1),
            "producer_span_id": sid(11),
            "consumer_trace_id": tid(2),
            "consumer_span_id": sid(22),
        }
    ]
    assert_valid(report)


def test_o12_b12_ac09_few_consumers_are_suppressed(tmp_path: Path) -> None:
    spans = [producer(1, 1)] + [consumer(10 + i, 10 + i) for i in range(5)]
    f = write_lines(tmp_path / "f.json", spans)
    code, report = scan_json(f, "--max-orphan-pct", "5")
    d = destination(report, "aws_sqs", "orders")
    assert code == 0 and report["status"] == "ok"
    assert report["limits"] == {"max_orphan_pct": 5, "min_consumers": 20}
    assert d["suppressed"] is True and d["orphan_pct"] is None and d["over_limit"] is False
    assert d["classes"]["orphan"] == 5 and d["consumed"] == 5
    table = run("scan", f, "--max-orphan-pct", "5")
    assert table.returncode == 0 and "suppressed" in table.stdout and "status: ok" in table.stdout


def test_o12_b12_ac11_lambda_batch_without_links(tmp_path: Path) -> None:
    spans = [producer(1, 1, lang="nodejs")]
    spans += [
        consumer(10 + i, 10 + i, lang="nodejs", attrs={"faas.trigger": "pubsub"}) for i in range(3)
    ]
    f = write_lines(tmp_path / "f.json", spans)
    code, report = scan_json(f, *LIMIT)
    d = destination(report, "aws_sqs", "orders")
    assert code == 1 and d["classes"]["orphan"] == 3
    assert "lambda-batch-no-links" in d["causes"] and "unexplained" not in d["causes"]


def test_o12_b12_ac12_unexplained_orphans(tmp_path: Path) -> None:
    spans = [producer(1, 1, system="kafka", name="clicks")]
    spans += [consumer(10 + i, 10 + i, system="kafka", name="clicks") for i in range(3)]
    f = write_lines(tmp_path / "f.json", spans)
    code, report = scan_json(f, *LIMIT)
    d = destination(report, "kafka", "clicks")
    assert code == 1 and d["classes"]["orphan"] == 3
    assert d["causes"] == ["unexplained"]


def test_o12_b12_ac13_sampled_input(tmp_path: Path) -> None:
    f = write_lines(
        tmp_path / "f.json",
        [producer(1, 1, state="ot=th:8"), consumer(1, 2, parent=1, state="ot=th:8")],
    )
    r = run("scan", f, "--format", "json")
    assert r.returncode == 2 and r.stdout == ""
    assert "--allow-sampled" in r.stderr
    code, report = scan_json(f, "--allow-sampled")
    assert code == 0 and report["input"]["sampled"] is True
    assert destination(report, "aws_sqs", "orders")["produced"] == 1
    table = run("scan", f, "--allow-sampled")
    header = table.stdout.splitlines()[0]
    assert table.returncode == 0 and "CONSUMED" in header and "PRODUCED" not in header
    assert any(
        line.startswith("warning:") and "sampled" in line for line in table.stdout.splitlines()
    )


def test_o12_b12_ac14_unparsable_line(tmp_path: Path) -> None:
    f = write_lines(tmp_path / "connected.json", [producer(1, 1), consumer(1, 2, parent=1)])
    f.write_text(f.read_text().replace("\n", "\n{ this line is not JSON\n", 1))
    code, report = scan_json(f, *LIMIT)
    assert code == 0 and report["input"]["unparsed_lines"] == 1 and report["input"]["spans"] == 2
    assert destination(report, "aws_sqs", "orders")["classes"]["connected"] == 1
    g = write_lines(tmp_path / "orphan.json", [producer(1, 1), consumer(2, 2)])
    g.write_text("garbage\n" + g.read_text())
    code, report = scan_json(g, *LIMIT)
    assert code == 1 and report["input"]["unparsed_lines"] == 1, (
        "the exit code reflects the limit only"
    )


def test_o12_b12_ac15_no_parsable_span(tmp_path: Path) -> None:
    good = write_lines(tmp_path / "good.json", [producer(1, 1), consumer(1, 2, parent=1)])
    assert run("scan", good).returncode == 0
    for name, text in (
        ("empty.json", ""),
        ("garbage.json", "not json\n{\n"),
        ("nospans.json", '{"resourceSpans":[]}\n'),
    ):
        bad = tmp_path / name
        bad.write_text(text)
        r = run("scan", bad, "--format", "json")
        assert r.returncode == 2 and r.stdout == "", f"{name}: exit {r.returncode}"
        assert str(bad) in r.stderr, f"{name}: the message names the file"
        both = run("scan", good, bad)
        assert both.returncode == 2 and both.stdout == "" and str(bad) in both.stderr


def test_o12_b12_ac17_markdown_folds_and_escapes(tmp_path: Path) -> None:
    names = ["<b>x"] + [f"queue-{i:02d}" for i in range(39)]
    spans: list[Span] = []
    for i, name in enumerate(names):
        spans += [
            producer(100 + i, 1000 + 2 * i, name=name),
            consumer(100 + i, 1001 + 2 * i, parent=1000 + 2 * i, name=name),
        ]
    f = write_lines(tmp_path / "f.json", spans)
    r = run("scan", f, "--format", "md", "--min-consumers", "1")
    assert r.returncode == 0
    lines = r.stdout.splitlines()
    assert lines.count("<details>") == 1 and lines.count("</details>") == 1
    start, end = lines.index("<details>"), lines.index("</details>")
    assert start <= 30, f"{start} lines are visible; at most 30"
    assert end == len(lines) - 1, "the folded block is last"
    visible = [ln for ln in lines[:start] if ln.startswith("| aws_sqs |")]
    folded = [ln for ln in lines[start:end] if ln.startswith("| aws_sqs |")]
    assert len(visible) == 20 and len(folded) == 20
    assert "<b>" not in r.stdout
    assert visible[0].startswith("| aws_sqs | &lt;b&gt;x | 1 | 1 |"), (
        "the name <b>x sorts first and is escaped"
    )


def test_o12_b12_ac19_parent_cycle(tmp_path: Path) -> None:
    spans = [
        producer(1, 1, parent=3),
        consumer(1, 2, parent=1),
        consumer(1, 3, parent=2),
        consumer(1, 4, parent=4),
    ]
    f = write_lines(tmp_path / "f.json", spans)
    code, report = scan_json(f, *LIMIT)
    d = destination(report, "aws_sqs", "orders")
    assert code == 0, "internal consumers are not orphans"
    assert d["classes"] == {
        "connected": 0,
        "linked": 0,
        "linked_unseen": 0,
        "orphan": 0,
        "internal": 3,
    }
    assert d["consumed"] == 3 and d["orphan_pct"] is None
