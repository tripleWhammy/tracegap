# Go fixtures

Instrumentation: otelaws (go.opentelemetry.io/contrib/instrumentation/github.com/aws/aws-sdk-go-v2/otelaws)
Version: v0.64.0
Source: https://github.com/open-telemetry/opentelemetry-go-contrib/tree/instrumentation/github.com/aws/aws-sdk-go-v2/otelaws/v0.64.0/instrumentation/github.com/aws/aws-sdk-go-v2/otelaws
Capture: synthetic

Copied: `CLIENT` spans `SQS.SendMessage` and `SQS.ReceiveMessage` with `rpc.system`, `rpc.service`,
`rpc.method`, `aws.region`, `messaging.system`, `server.address` (which holds the queue URL),
`http.response.status_code` and `aws.request_id`. The instrumentation records no
`messaging.destination.name`.

The process span of `connected.json` is not from otelaws: it follows the helper proposed for the
consumer side (`CONSUMER` `process orders`, linked to the send), and its scope name is invented.
That consumer's SQS client is not instrumented, so the file has no `ReceiveMessage` span.

Newer releases name these attributes differently (`rpc.method` `SQS/SendMessage`, no `rpc.service`,
`messaging.system.name`); these fixtures do not cover them.

Invented: ids, times, service names, the queue, the account number and the request ids.
