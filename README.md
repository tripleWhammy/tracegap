# tracegap

tracegap is a command-line tool for engineers who trace message queues and streams with
OpenTelemetry: it reads OTLP JSON trace files and reports, per queue, topic or stream, how many
consumer spans lost the trace context of their producer, and the likely cause.

**Status:** alpha. Version 0.1.0 is the first version.

## What is tracegap?

tracegap is a checker for broken trace context at messaging hops: given recorded trace files, it
prints one row per messaging destination (an SQS queue, an SNS topic, a Kafka topic, a Kinesis
stream, an EventBridge bus) with the number of consumer spans that are connected to their
producer, linked to it, or orphaned. This is its output for the Go fixture of the
[Quick start](#quick-start), three SQS messages whose consumers start new traces:

```text
SYSTEM   DESTINATION  PRODUCED  CONSUMED  POLLS  CONNECTED  LINKED  UNSEEN  ORPHAN  INTERNAL  ORPHAN%  BREAKS  CAUSES
aws_sqs  orders       3         3         0      0          0       0       3       0         100.0    0       producer-headers-only,receive-without-process

unplaced: 0 messaging spans without a destination
status: ok
```

For a destination with orphans it names likely causes from a fixed rule table, and it can exit
non-zero when a destination's orphan rate is over a limit, so it can run in CI.

What it never does:

- It changes no telemetry. It reads its input files once and never writes to them; it adds no
  instrumentation and sends nothing anywhere.
- No model decides anything. Every class and every cause comes from fixed rules, written down in
  [docs/method.md](docs/method.md) and [docs/rules.md](docs/rules.md). The same input gives the
  same bytes.
- It opens no network connection. It is one Go binary built from the standard library.

## How does tracegap compare to other tools?

tracegap answers one narrow question from recorded files, where consumers lose their producer's
trace context per messaging destination, and the tools nearest to it are the better choice for the
broader jobs below. The comparison comes from [docs/prior-art.md](docs/prior-art.md), checked on
2026-12-06:

| Tool | The better choice when you want to | What it does not do that tracegap does |
| --- | --- | --- |
| [Instrumentation Score](https://github.com/instrumentation-score/spec) | Score the overall quality of your OpenTelemetry instrumentation against a rule set | No rule covers messaging, span links or propagation; an orphan span is reported without a destination |
| [Tracetest](https://github.com/kubeshop/tracetest) | Assert on the trace of a request you trigger, in a test you write | It does not measure a recorded export per destination |
| [Weaver live-check](https://github.com/open-telemetry/weaver/blob/main/docs/usage.md) | Check telemetry against the semantic conventions, one sample at a time | It cannot see the relationship between two spans, so it cannot tell that a consumer lost its producer |
| [Tempo service graphs](https://grafana.com/docs/tempo/latest/metrics-generator/service_graphs/) | Get live service-to-service metrics in Grafana from spans in your tracing backend | Its count of unpaired spans has no destination label and pairs spans inside one trace only |

tracegap is not a tracing backend, a dashboard or a fix: it reads files you export, and it tells
you where to look, not how to change your code. If your traces never cross a queue or a stream, it
has nothing to report.

## Install

```sh
go install github.com/tripleWhammy/tracegap/cmd/tracegap@latest
```

You need Go 1.22 or later. To build from a clone instead, follow the quick start.

## Quick start

```sh
git clone https://github.com/tripleWhammy/tracegap.git
cd tracegap
go build -o tracegap ./cmd/tracegap
./tracegap scan --min-consumers 1 fixtures/go/broken.json
```

You need Go 1.22 or later. The fixture holds three messages sent with the Go `otelaws`
instrumentation and received in other traces, so the report shows the queue `orders` with three
orphans and the cause `producer-headers-only`. `--min-consumers 1` is there because a destination
with fewer than 20 consumers is suppressed by default. Run `./tracegap explain producer-headers-only`
to read that cause, and `./tracegap help` for every flag.

## Your own traces

Have an OpenTelemetry Collector write traces to a file with its file exporter, as in
[docs/collector-setup.md](docs/collector-setup.md), then scan the file:

```sh
tracegap scan traces.json
tracegap scan --format md --out report.md traces.json
cat traces.json | tracegap scan --format json -
```

Several files may be given; they are scanned together. Formats are `table` (the default), `json`
(the `tracegap-report/v1` document, described by [schema/report-v1.json](schema/report-v1.json))
and `md` (a table fit for a pull-request description).

## In CI

```sh
tracegap scan --max-orphan-pct 5 traces.json
```

`--max-orphan-pct 5` fails the run when a destination's orphan rate is over 5 %. Destinations with
fewer consumers than `--min-consumers` (default 20) are suppressed and never fail the run.
`--system aws_sqs,kafka` and `--destination 'orders-*'` choose which destinations are listed and
judged.

Exit codes:

| Code | Meaning |
| --- | --- |
| `0` | The scan completed, and no listed destination is over `--max-orphan-pct` |
| `1` | The scan completed, and at least one listed destination is over `--max-orphan-pct` |
| `2` | Tool error: a bad flag or argument, an unreadable input, an input without a span, a sampled input without `--allow-sampled`, or a report that cannot be written |

On exit code `2` nothing is written to standard output or to the `--out` file, and standard error
says what went wrong in a line that begins `tracegap: `.

## Documents

- [docs/method.md](docs/method.md): how a span becomes a hop, the five classes, the rate,
  suppression, confirmed breaks, sampling, and what the tool cannot tell.
- [docs/rules.md](docs/rules.md): the cause rules and the system table, generated by
  `tracegap rules --format md`.
- [docs/collector-setup.md](docs/collector-setup.md): a Collector pipeline that writes the input.
- [docs/prior-art.md](docs/prior-art.md): tools near this question, and why they do not answer it.
- [CONTRIBUTING.md](CONTRIBUTING.md), [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md),
  [AI_POLICY.md](AI_POLICY.md), [SECURITY.md](SECURITY.md), [CHANGELOG.md](CHANGELOG.md) and
  [CITATION.cff](CITATION.cff) (how to cite tracegap).

## Licence

Apache License 2.0; see [LICENSE](LICENSE).
