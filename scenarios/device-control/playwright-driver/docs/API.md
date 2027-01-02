# Private browser driver contract

The Device Control API starts the driver. Its
[Go client](../../api/browser/automation/driver/client.go) supplies the
private command channel. Only `GET /health` is available without that
channel. A valid command also needs the current session lease and permissions
for its effects. Never copy the process keys into a CLI, browser, test
configuration or log.

The [router](../src/server.ts) defines the complete private surface. This
guide covers the ordinary instruction path. Application clients should use
the Device Control API or CLI.

## Sessions

| Request | Contract |
| --- | --- |
| `POST /session/start` | Supply execution, workflow and session options. Keep the returned `session_id`, `lease_id` and `last_instruction_sequence`. |
| `POST /session/:id/run` | Send a JSON instruction. A completed operation returns one binary receipt. |
| `POST /session/:id/release` | Release the owned session so a compatible request can acquire a new lease. |
| `POST /session/:id/close` | Close the owned session and finish authorized evidence collection. |

The [session contract](../src/types/session.ts) defines the JSON fields.
A session ID alone cannot authorize a read or a write. The current
execution and lease accompany each command. A later owner cannot replay
the previous owner's command.

## Instructions

Send `Content-Type: application/json` and `Accept: application/protobuf`.
The request includes `execution_id`, `lease_id`, positive
`operation_sequence`, nonempty `invocation_id`, positive `attempt` and
`instruction`. The Go client sets `X-Idempotency-Key` to
`<lease_id>:<operation_sequence>`. The instruction carries `index`,
`node_id` and a generated typed action. The invocation identifies a logical
step. The operation number identifies one dispatch within the lease.

| HTTP result | Meaning and caller action |
| --- | --- |
| 200, `application/protobuf` | Decode [execution.StepOutcome](../../../../packages/proto/schemas/browser-automation-studio/v1/execution/driver.proto). Inspect `success`, `failure` and typed evidence, even for a failed assertion. |
| 400, 401, 403 or 404 | The driver refused the request. Correct the input or obtain the required authority through Device Control. |
| 409 | Inspect the error code. A busy session, stale reference, conflicting payload and evicted receipt require different recovery. |
| Transport failure or invalid receipt | Treat the effect as uncertain. Reconcile the observed page and owner state before another action. |

Each completed response sets `Content-Length` and `Cache-Control: no-store`.
The schema version is `automation-step-outcome-v1` and the payload version
is `1`. The [Go decoder](../../api/browser/automation/driver/outcome.go)
checks these along with the execution, node, index, action, attempt and
`notes.invocation_id` and `notes.operation_sequence`. The driver and client
ship together. Previously stored workflow evidence stays on its own
versioned storage path.

## Retry and recovery

The [run route](../src/routes/session-run.ts) admits one in-flight operation
per session. For an admitted retry, keep the same lease, sequence,
invocation, attempt and instruction. A matching retained command returns
the original bytes without repeating its effect. An altered payload for
that sequence returns `INSTRUCTION_OPERATION_CONFLICT`.

The [lease cache](../src/session/instruction-receipts.ts) retains up to
1,000 receipts and 32 MiB in total, evicting the oldest first. Its sequence
high-water mark prevents an evicted effect from running again. A missing
old receipt returns `INSTRUCTION_RECEIPT_UNAVAILABLE`. This guarantee
ends with the lease or process. An effect whose response could not be
reliably built or fit in 32 MiB gets a nonretryable
`INSTRUCTION_OUTCOME_UNCERTAIN` receipt.

## Evidence

The [builder](../src/outcome/outcome-builder.ts) puts the original image
bytes in `screenshot.data`. DOM, console and network metadata are bounded.
Request and response headers and bodies stay outside step telemetry.
A private text input suppresses automatic evidence capture for that step.
The generated assertion and condition fields retain typed false, zero,
null and nested values. A false condition can be a successful instruction.

[DOM evidence](../src/telemetry/dom.ts) records a bounded view of public
structure, visible text and selected identifiers. It skips form values,
scripts, embedded documents, arbitrary attributes and [marked private
regions](../src/telemetry/privacy.ts) inside the browser. It leaves the
live document unchanged. Screenshots, visible text and explicitly requested
values may still contain personal data. Apply the workflow's evidence
policy before capturing them.

The selector count and element bounds describe the observed target.
`click_position` records a measured point only. A viewer that estimates
the centre of a unique target must keep the estimate separate from
observed contact. Audio notes retain strategy and bounded status codes.
Keep screenshots, DOM and extracted values within their authorized evidence
scope. Do not print a whole receipt in a failure message.

## Tests

The [standalone checks](../README.md#run-targeted-checks) use synthetic
pages and disposable keys. Go HTTP fixtures can use
[`drivertest.Reply`](../../api/browser/automation/drivertest/receipt.go) to
write a generated receipt tied to the actual request. A test that needs to
inspect the instruction first can call `drivertest.ReadRun` and `run.Reply`.
