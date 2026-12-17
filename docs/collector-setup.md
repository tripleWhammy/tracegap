# Collector setup

tracegap reads files; it receives nothing. To get its input, have an OpenTelemetry Collector
write the traces it receives to a file with the file exporter, then scan that file.

## A pipeline that writes the input

The file exporter is part of the Collector's contrib distribution (`otelcol-contrib`), not of the
core distribution. This configuration receives OTLP over gRPC and HTTP on the local host and writes
every trace to one file:

```yaml
receivers:
  otlp:
    protocols:
      grpc:
        endpoint: localhost:4317
      http:
        endpoint: localhost:4318

processors:
  batch: {}

exporters:
  file:
    path: /var/tmp/tracegap/traces.json

service:
  pipelines:
    traces:
      receivers: [otlp]
      processors: [batch]
      exporters: [file]
```

Point the services you want to check at this Collector (for example with
`OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318`), make sure the directory of `path` exists and
is writable by the Collector, and send some messages through the queues and topics you care about.
Change the endpoints to `0.0.0.0` only if the services run on other hosts.

Keep the file exporter's default JSON format: tracegap reads OTLP JSON, one document per line or
one document per file, and does not read the protobuf format.

## Scan the file

```sh
tracegap scan --min-consumers 1 /var/tmp/tracegap/traces.json
```

Drop `--min-consumers 1` once the file holds 20 or more consumers per destination, and add
`--max-orphan-pct 5` to make the exit code fail over a 5 % orphan rate. tracegap reads the file
and never writes to it, so it can scan a file the Collector is still writing; a line cut off at the
end is counted as one unparsed line.

## Things that make the report wrong

- **Sampling.** A sampler in this pipeline or in the services (a probabilistic or tail sampler)
  drops producer spans and makes consumers look orphaned. tracegap stops with exit code `2` when it
  sees a sampling threshold in a span's trace state; head sampling that leaves no trace state is
  not detected. Capture with every span kept. See [method.md](method.md#sampling---allow-sampled).
- **Missing services.** A producer that exports to another Collector looks the same as one that
  lost its context. Send both sides of every queue to this Collector, or scan the files of every
  Collector together: `tracegap scan a.json b.json`.
- **Rotation.** If the file exporter rotates files, scan every file of the time window at once.
  A span that appears in two files is counted once.
