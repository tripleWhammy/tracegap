# Kafka fixtures

Instrumentation: kafka-clients-0.11 of the opentelemetry-java-instrumentation agent
Version: v2.34.0
Source: https://github.com/open-telemetry/opentelemetry-java-instrumentation/tree/v2.34.0/instrumentation/kafka/kafka-clients
Capture: synthetic

Copied, with the default (older) messaging conventions: scope `io.opentelemetry.kafka-clients-0.11`;
`PRODUCER` `payments publish`, `CONSUMER` `payments process` (a child of the send) and `CONSUMER`
`payments receive` (no links); `messaging.system`, `messaging.destination.name`,
`messaging.operation`, `messaging.client_id`, `messaging.destination.partition.id`,
`messaging.kafka.message.offset`, `messaging.kafka.consumer.group`,
`messaging.batch.message_count`.

The receive spans of `broken.json` need receive telemetry, which is off by default
(`otel.instrumentation.messaging.experimental.receive-telemetry.enabled`).

Invented: ids, times, service names, the topic and the HTTP server spans above the sends.
