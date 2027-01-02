# Browser automation contracts

The [compiler](../compiler/compiler.go) turns a typed V2 workflow into an
[ExecutionPlan](plan.go). The ordered instructions describe browser actions,
page bindings and execution settings. The plan graph also retains outgoing
edges and nested loop bodies. The [executor](../executor/flow_executor.go)
follows the selected branch and evaluates a fresh action for each visit.

A [StepOutcome](contracts.go) records the result of an action. A failed step
carries a `StepFailure` with its category, code and retry information. The
[file writer](../execution-writer/file_writer.go) records the evidence for
each visit. A compiled step index alone cannot identify repeated loop visits.

An [EventEnvelope](events.go) carries progress, outcomes and telemetry within
the service. The [WebSocket sink](../events/ws_sink.go) applies the configured
queue limits for each run and publishes typed timeline messages. Its [tests](../events/ws_sink_test.go)
cover conversion, dropped telemetry and queue shutdown.

Use [EncodeJsonValue and JsonValueMapToAny](primitives_values.go) at the
boundary between raw user data and typed protobuf values. A JSON object with
a field named `boolValue` can be ordinary user data. The [recovery tests](../../services/workflow/execution_results_test.go)
check that such objects survive a checkpoint.
