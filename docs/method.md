# How tracegap decides

This page describes what `tracegap scan` does with its input, step by step. Every step is a fixed
rule; nothing is learned or guessed. The cause rules and the system table are listed in
[rules.md](rules.md), which is generated from the binary.

## Input

tracegap reads OTLP JSON as the Collector's file exporter writes it: either one JSON document in
the file, or one document per line, each shaped like an `ExportTraceServiceRequest`
(`resourceSpans[].scopeSpans[].spans[]`). Standard input is read when the input is `-`.

- An input is read whole, up to 256 MiB; a larger one is an error (exit code `2`).
- A document is used whole or not at all. A line that does not parse is counted as an unparsed
  line, reported, and the scan goes on.
- Every input must yield at least one span; an input with none is an error that names the input.
- A span seen twice (same trace id and span id) counts once: the first copy wins and the others
  are counted as duplicate spans. A file given twice, or an export appended twice, gives the same
  destinations as one clean run.

The fields used are the trace, span and parent span ids, the name, the kind, the trace state, the
attributes, the span links, the resource's `service.name` and `telemetry.sdk.language`, and the
instrumentation scope's name. Everything else is ignored.

## From a span to a hop

A span is a **hop** when the system table recognises it. Attribute names follow the OpenTelemetry
semantic conventions version stated in [rules.md](rules.md); older spellings of each name are read
too, and the table lists them.

1. **System.** The first that applies: the `messaging.system` value names a system in the table;
   the RPC service (`rpc.service`, or the service part of an `rpc.method` written
   `<Service>/<Method>`, as newer Go `otelaws` releases do) names one; or the span kind is
   `PRODUCER` or `CONSUMER` and the scope name implies one (a scope containing `kafka`). Otherwise
   the span is not a hop.
2. **Role and operation.** The first that decides: the messaging operation type (`send` or
   `publish` is a produce; `receive` is a consume of operation receive; `process` or `deliver` is
   a consume of operation process); the RPC method, when it is in the system's produce or consume
   list (`SendMessage` produces, `ReceiveMessage` consumes, and so on); the span kind (`PRODUCER`
   produces, `CONSUMER` consumes and processes). When none decides, the span is not a hop, for
   example an SQS `DeleteMessage` call.
3. **`poll`.** A consume hop of operation receive, of kind `CLIENT`, whose
   `messaging.batch.message_count` is `0` is a `poll`: a receive call that returned no message.
   Polls are counted per destination and are never consumers.
4. **Destination.** The first name found: `messaging.destination.name`; for SQS the last path
   segment of the queue URL (`aws.sqs.queue.url`, or a URL in `url.full` or `server.address`); for
   SNS the last segment of `aws.sns.topic.arn`; for Kinesis `aws.kinesis.stream.name`. Otherwise
   the destination is `unknown`, and such hops form the destination named `unknown` of their
   system. They are also counted under `unplaced` in the report.
5. **SDK, message id, trigger.** The SDK is the resource's SDK language and the last part of the
   scope name (`go otelaws`); the message id is `messaging.message.id`; the trigger is
   `faas.trigger`.

## Which consumers are counted

A consume hop is a **counted consumer** with one exception: a receive hop is not counted when the
same service also has process hops for the same system and destination. When a service starts a
process span per message, those are its consumers, and counting its receive spans as well would
count each message twice. A process hop whose parent is such a receive span takes the receive
span's links as its own, and is judged from the receive span upwards.

## The five classes

Each counted consumer gets exactly one class: the first of these rules that holds.

1. **`internal`**, when walking up the consumer's parents meets the same span twice (a parent
   cycle). Such a trace is broken in a way no other rule can judge.
2. **`connected`**, when a produce hop in the same trace reaches the consumer. The produce hop must
   be of the same system, or an SNS publish for an SQS consumer (SNS to SQS fan-out); destinations
   are not compared. It reaches the consumer when it is one of the consumer's ancestors, or when
   the two share an ancestor and, on the way up from the produce hop to that shared ancestor, no
   other consumer comes first. So a consumer under the application span that also sent the
   message is connected, but a consumer that merely sits beside a forward made by another
   consumer is not.
3. **`linked`**, when one of the consumer's span links points at a produce hop's span in the input,
   of any system.
4. **`linked_unseen`**, when the consumer has at least one span link, but none points at a produce
   hop in the input. The producer may be in a file that was not scanned.
5. **`orphan`**, when the consumer (or the receive span it hangs under) has no parent span id, or
   its parent is not in the input. Also an orphan: a consumer whose parent is a root `SERVER` span
   of the same service with `faas.trigger` `pubsub`, the wrapper span a Lambda function starts for
   a batch of messages that carried no context.
6. **`internal`**, for everything else: the consumer has a parent in the input, but no produce hop
   is among its ancestors. Its context came from somewhere other than a producer. It is reported,
   and is not counted as an orphan.

## The orphan rate

For each destination:

```
orphan_pct = orphan / (connected + linked + linked_unseen + orphan)
```

as a percentage rounded half up to one decimal. `internal` consumers do not count either way. A
destination with no consumer in those four classes has no rate. `--max-orphan-pct` compares the
rounded rate, the one the report shows: 5.045 % shows as 5.0 and is not over a limit of 5.

## Suppression: `--min-consumers`

A destination with fewer counted consumers than `--min-consumers` (default 20) is **suppressed**:
it is listed with its counts, but has no rate and is never over the limit. A handful of messages
says little about a destination, and one test message should not fail a build. Use
`--min-consumers 1` to judge every destination, as the fixtures do.

## The limit and the exit code

`--max-orphan-pct N` (from 0 to 100) marks every destination that is not suppressed and whose rate
is over `N` as over the limit. When at least one listed destination is over the limit, the
report's status is `over_limit` and the exit code is `1`; otherwise it is `ok` and `0`. Without the
flag nothing is over a limit.

`--system` (ids separated by commas) and `--destination` (a shell-style pattern for names) choose
which destinations are listed. They do not change the input counts, the classes or the causes,
which are decided over the whole input first. The status and the exit code follow the listed
destinations only.

## Confirmed break

A **confirmed break** is one message seen on both sides with nothing tying them: a consumer and a
produce hop with the same system, destination and `messaging.message.id`, where no such produce
hop is in the consumer's trace and no link of the consumer points into a producer's trace. Each
consumer gives at most one break, naming the first matching producer; the report lists both trace
ids for up to 20 breaks per destination and counts them all. A confirmed break is extra evidence:
the rate never depends on it, and most instrumentations do not record a message id on both sides.

## Causes

A destination gets every cause rule whose condition holds, in the order of the table in
[rules.md](rules.md). A destination with orphans and no matching rule gets `unexplained`. Each
rule's check text begins "Possible cause:": a cause is a lead to check, not a verdict.
`tracegap explain <rule-id>` prints one rule.

## Sampling: `--allow-sampled`

Sampling drops spans, and a dropped producer turns a healthy consumer into an orphan. tracegap
treats the input as sampled when any span's trace state carries an OpenTelemetry sampling
threshold that drops spans (an `ot=` member with a `th:` value other than zero, for example
`ot=th:8`). A sampled input is exit code `2` unless `--allow-sampled` is given. With the flag the
report sets `sampled: true`, the table leaves out the `PRODUCED` column, and the table and the
Markdown carry a warning that the rates may hide breaks.

## The report: `tracegap-report/v1`

`--format json` writes the `tracegap-report/v1` document, described by
[schema/report-v1.json](../schema/report-v1.json): the input counts (files, spans, duplicate spans,
unparsed lines, traces, sampled), the limits, one entry per destination (counts, classes, rate,
confirmed breaks, suppression, limit, SDKs, causes), the unplaced count and the status.
Destinations are sorted by system, then name, and two runs on the same input give identical bytes.
`--format table` (the default) and `--format md` render the same report; the Markdown shows 20
destinations and folds the rest into a `<details>` block, and escapes every name taken from the
input.

## Limits

What tracegap cannot tell from traces alone:

- **Settings that traces do not show.** Whether an SNS subscription has raw message delivery on,
  whether the Java instrumentation's message-attribute injection is enabled, or how a Lambda event
  source mapping is set up leaves no attribute on a span. The cause rules infer such settings from
  the shape of the spans, which is why each is a "Possible cause".
- **Head sampling at the producer.** A producer that decided not to sample a trace exports no span
  and usually leaves no trace state behind. Its consumers then look like orphans, or the
  destination like one with no producer (`no-producer-seen`). Only a sampling threshold in the
  trace state is detected.
- **Instrumentations that record no destination.** Their hops all land in the destination
  `unknown` of their system, so different queues or topics are counted together
  (`destination-unknown`). EventBridge has no attribute for its bus name, so without
  `messaging.destination.name` its hops are always `unknown`.
- **Instrumentations that record no message count.** A poll is recognised only through
  `messaging.batch.message_count` equal to 0. Go `otelaws`, for one, records no count, so an empty
  `ReceiveMessage` call counts as a consumer, and an idle queue that is polled shows orphans.
- **Instrumentations that record no message id** give no confirmed breaks.
- **Spans that were never exported.** tracegap sees one export. A producer that exports to another
  Collector, or a file that was not passed to the scan, looks the same as a lost context; scan
  every file of the same time window together.
- **Systems outside the table.** RabbitMQ, Pub/Sub, Service Bus and others are not recognised in
  this version; their spans are not hops.
