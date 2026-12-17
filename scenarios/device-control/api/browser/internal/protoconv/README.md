# Browser protobuf projections

| Source | Projection |
| --- | --- |
| Indexed execution | [ExecutionToProto](convert.go) returns identity, lifecycle timestamps, status, error and the optional parent execution ID. |
| Project aggregate | [ProjectStatsToProto](projects.go) binds counts and last execution time to the requested project. |
| Typed workflow validation | [WorkflowValidationResultToProto](workflows.go) carries issues, field pointers, statistics and check time. |
| Recording responses | [Recording converters](record_mode.go) validate timestamps and map driver payloads to their wire messages. |

[Enum conversions](../enums/enums.go) and [JSON value conversions](../../automation/contracts/primitives_values.go)
are shared by handlers and execution code. The [workflow reader](../../services/workflow/protostore_workflow.go)
decodes authored V2 files. The [compiler](../../automation/compiler/compiler.go)
consumes the typed graph directly.

## Execution details and privacy

[HydrateExecutionProto](../../services/workflow/execution_snapshot.go) starts with
the index and accepts details only from a receipt with the same execution and
workflow IDs. Get, List and Wait show the revision, trigger type, schedule ID,
result counts and the following settings when present.

- Viewport dimensions, headless mode, timeout and navigation and failure policies
- Artifact collection settings
- Simulated network and CPU conditions, motion preference, viewport, locale,
  time zone and color scheme
- The complete Scenario to Cloud target identity in `cl2_target_machine_id`,
  `cl2_target_node_id` and `cl2_target_generation`

The private recovery path retains input variables, store values and execution
parameters. Public history omits the start URL, project root, session profile
IDs, general environment, headers, proxy, user agent, location, trigger source
and extracted result data. This projection applies to historical receipts on
read. It leaves their stored contents unchanged. [Resume](../../services/workflow/execution_resume.go)
returns the compact index record for the new execution.
