# Java fixtures

Instrumentation: aws-sdk-2.2 of opentelemetry-java-instrumentation; botocore for the other consumer
Version: v2.34.0 (Java), v0.67b1 (botocore)
Source: https://github.com/open-telemetry/opentelemetry-java-instrumentation/tree/v2.34.0/instrumentation/aws-sdk/aws-sdk-2.2
Capture: synthetic

Names and shapes follow the Java source, with its default (older) messaging conventions: scope
`io.opentelemetry.aws-sdk-2.2`; `PRODUCER` `orders publish` and `CONSUMER` `orders process`;
`rpc.system`, `rpc.service`, `rpc.method`, `messaging.system`, `messaging.destination.name`,
`messaging.operation`, `messaging.message.id`, `aws.request_id`, `server.address`. By default context
travels in the `AWSTraceHeader` system attribute, so a Java consumer's process span is a child of the
send.

The consumer of `broken.json` mirrors botocore
(https://github.com/open-telemetry/opentelemetry-python-contrib/tree/v0.67b1/instrumentation/opentelemetry-instrumentation-botocore),
which does not read that header: scope `opentelemetry.instrumentation.botocore.sqs`, `CLIENT`
`SQS.ReceiveMessage` with `rpc.*`, `cloud.region`, `server.address`, `server.port`,
`aws.queue_url`, `messaging.system`, `messaging.url`, `messaging.destination`,
`messaging.message.id`, `aws.request_id`.

Invented: ids, times, service names, the queue, the account number, the request ids and the HTTP
server spans above the sends.
