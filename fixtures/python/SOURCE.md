# Python fixtures

Instrumentation: opentelemetry-instrumentation-boto3sqs
Version: v0.67b1
Source: https://github.com/open-telemetry/opentelemetry-python-contrib/tree/v0.67b1/instrumentation/opentelemetry-instrumentation-boto3sqs
Capture: synthetic

Copied: scope `opentelemetry.instrumentation.boto3sqs`; `PRODUCER` `orders send`, `CONSUMER`
`orders receive` and `CONSUMER` `orders process` (a child of the receive, linked to the send);
`messaging.system`, `messaging.destination`, `messaging.destination_kind`, `messaging.url`,
`messaging.operation`, `messaging.message.id`.

Invented: ids, times, service names, the queue and the account number.

## Broken variant

`broken.json` mirrors a different pair from `connected.json`: a botocore producer, which sends
trace context only in an HTTP header, and a Lambda function that therefore has nothing to link to.

Instrumentation: opentelemetry-instrumentation-botocore
Version: v0.67b1
Source: https://github.com/open-telemetry/opentelemetry-python-contrib/tree/v0.67b1/instrumentation/opentelemetry-instrumentation-botocore

Copied: scope `opentelemetry.instrumentation.botocore.sqs`; `CLIENT` `SQS.SendMessage` with
`rpc.system`, `rpc.service`, `rpc.method`, `cloud.region`, `server.address`, `server.port`,
`aws.queue_url`, `messaging.system`, `messaging.url`, `messaging.destination`,
`messaging.message.id`, `aws.request_id`, `retry_attempts` and `http.status_code`.

Instrumentation: opentelemetry-instrumentation-aws-lambda
Version: v0.67b1
Source: https://github.com/open-telemetry/opentelemetry-python-contrib/tree/v0.67b1/instrumentation/opentelemetry-instrumentation-aws-lambda

Copied: scope `opentelemetry.instrumentation.aws_lambda`; per invocation (one record each) a root
`SERVER` span named after the function with `cloud.account.id`, `cloud.resource_id`,
`faas.invocation_id` and `faas.trigger`, and under it a `CONSUMER` `process orders` span with
`messaging.system`, `messaging.destination.name`, `messaging.operation.type` and no links.

Invented: ids, times, service and function names, the queue, the account number and the request ids.
