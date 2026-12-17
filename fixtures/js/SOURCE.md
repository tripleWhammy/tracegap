# JavaScript fixtures

Instrumentation: @opentelemetry/instrumentation-aws-sdk
Version: 0.81.1
Source: https://github.com/open-telemetry/opentelemetry-js-contrib/tree/instrumentation-aws-sdk-v0.81.1/packages/instrumentation-aws-sdk/src
Capture: synthetic

Copied: for SNS, `PRODUCER` `order-events send` with `rpc.system`, `rpc.method`, `rpc.service`,
`cloud.region`, `messaging.system`, `messaging.destination_kind`, `messaging.destination`,
`messaging.destination.name` (the topic ARN) and `aws.sns.topic.arn`. For SQS, `CONSUMER`
`shipping-queue receive` with `messaging.system`, `messaging.destination.name`, `url.full`,
`messaging.operation.type`, `messaging.batch.message_count` and one link per message that carries
context.

`connected.json` is raw message delivery on (the receive links to the publish); `broken.json` is raw
delivery off (the context stays in the envelope, so there is no link).

Invented: ids, times, service names, the topic, the queue, the account number and the HTTP server
spans above the publishes.
