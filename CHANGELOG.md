# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project
adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Removed

- `docs/prior-art.md`. The comparison with other tools is in `README.md`.

## [0.1.0]

The first version.

### Added

- The `tracegap` command line: `scan`, `explain`, `rules`, `version` and `help`, with exit codes
  0 (completed), 1 (a destination over `--max-orphan-pct`) and 2 (tool error).
- `scan` reads OTLP JSON files (one document per file or one per line, up to 256 MiB each) or
  standard input, counts unparsed lines and duplicate spans, and reports per messaging destination
  how many consumers are `connected`, `linked`, `linked_unseen`, `orphan` or `internal`, with the
  orphan rate, polls, confirmed breaks (the same message id in two unlinked traces), the SDKs on
  each side and the likely causes.
- Systems: Amazon SQS, Amazon SNS (including SNS to SQS fan-out), Kafka, Amazon Kinesis and Amazon
  EventBridge, recognised from `messaging.system` or from the RPC service and method, with the
  attribute names of the OpenTelemetry semantic conventions 1.45.0 and their older spellings. Go
  `otelaws` spans are recognised in both the `rpc.service` shape and the newer
  `<Service>/<Method>` shape.
- Flags: `--format table|json|md`, `--out` (written through a temporary file and a rename),
  `--max-orphan-pct`, `--min-consumers` (default 20), `--system`, `--destination` and
  `--allow-sampled`. Input whose trace state carries a sampling threshold is refused unless
  `--allow-sampled` is given.
- Seven cause rules (`producer-headers-only`, `xray-header-only`, `sns-to-sqs-envelope`,
  `lambda-batch-no-links`, `receive-without-process`, `no-producer-seen`, `destination-unknown`)
  and `unexplained` for orphans no rule explains, each printed by `tracegap explain <rule-id>`, and `tracegap rules` to print
  the cause table and the system table as Markdown or JSON.
- The `tracegap-report/v1` JSON report and its schema, `schema/report-v1.json`; a plain table; and
  a Markdown table for pull-request descriptions that shows 20 destinations, folds the rest into a
  `<details>` block and escapes every name taken from the input.
- Fixtures for the Go, Java, JavaScript and Python AWS SDK instrumentations and a Kafka client
  instrumentation, each in a connected and a broken variant with its expected report.
- Documents: `README.md`, `docs/method.md`, `docs/rules.md` (generated), `docs/collector-setup.md`
  and `docs/prior-art.md`; `CODE_OF_CONDUCT.md` (Contributor Covenant 3.0), `AI_POLICY.md`,
  `CITATION.cff` and `security-insights.yml`.
