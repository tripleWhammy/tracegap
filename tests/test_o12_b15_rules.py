"""B15: the explain and rules subcommands."""

import json

from tests.blackbox import run
from tests.gotool import assert_go_tests


def test_o12_b15_rules_go_tests() -> None:
    assert_go_tests("./tests/go/rules/...")


def test_o12_b15_binary_explain_and_rules() -> None:
    r = run("explain", "producer-headers-only")
    assert r.returncode == 0 and r.stderr == ""
    assert r.stdout.startswith("Possible cause: ") and "\nRule: producer-headers-only\n" in r.stdout
    r = run("explain", "no-such-rule")
    assert r.returncode == 2 and r.stdout == "" and "producer-headers-only" in r.stderr
    r = run("rules", "--format", "json")
    assert r.returncode == 0
    doc = json.loads(r.stdout)
    assert doc["schema"] == "tracegap-rules/v1"
    assert [rule["id"] for rule in doc["rules"]] == [
        "producer-headers-only",
        "xray-header-only",
        "sns-to-sqs-envelope",
        "lambda-batch-no-links",
        "receive-without-process",
        "no-producer-seen",
        "destination-unknown",
    ]
    assert [s["id"] for s in doc["systems"]] == [
        "aws_sqs",
        "aws_sns",
        "kafka",
        "aws_kinesis",
        "aws_eventbridge",
    ]
    md = run("rules")
    assert (
        md.returncode == 0
        and md.stdout.startswith("# tracegap rules\n")
        and md.stdout == run("rules", "--format", "md").stdout
    )
