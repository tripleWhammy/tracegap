# Prior art

Last checked: 2026-12-06

Tools that sit near the question tracegap answers: where trace context is lost at messaging hops.
Star counts and dates are from the day above.

| Tool | What it does | Why it does not cover this |
| --- | --- | --- |
| [Instrumentation Score](https://github.com/instrumentation-score/spec) (154 stars, active) | A spec of 26 rules that score the quality of OpenTelemetry instrumentation. One span rule covers orphan spans | No rule covers messaging, span links or propagation. It has no official scorer. An orphan span is reported without a destination |
| [Tracetest](https://github.com/kubeshop/tracetest) (1,329 stars; last release October 2024, last commit June 2025) | Asserts on the trace of one triggered request, per written test | Dormant. It checks a trace you trigger and write a test for; it does not measure a recorded export per destination |
| [Weaver live-check](https://github.com/open-telemetry/weaver/blob/main/docs/usage.md) (v0.29.0) | Checks telemetry samples against the semantic conventions, one sample at a time | It cannot see a relationship between two spans, so it cannot tell that a consumer lost its producer |
| [Tempo service graphs](https://grafana.com/docs/tempo/latest/metrics-generator/service_graphs/) | Builds service-to-service metrics from client and server span pairs inside one trace, and counts unpaired spans | The count has no destination label and pairs spans inside one trace only, so a lost context shows up as an unexplained number |
| [trace-inspector](https://github.com/ulrichheringer/trace-inspector) (0 stars) | A small CLI that flags spans with a missing parent in OTLP files | It knows nothing about messaging systems, destinations or span links |
| [agent-trace-ledger](https://github.com/XingCEO/agent-trace-ledger) (0 stars) | A small CLI that finds retry loops and orphan spans in offline agent traces | It targets agent traces, not messaging hops, and does not group by destination |

No project listed does what tracegap does. Observability vendors (Coralogix, Splunk, Dynatrace,
Grafana Cloud) may cover parts of this question, but their features could not be checked here:
their pages sit behind products, so they are left out of the table.
