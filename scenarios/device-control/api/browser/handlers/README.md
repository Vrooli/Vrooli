# Browser handlers

The [Device Control runtime](../runtime.go) mounts the browser HTTP routes under
`/api/v1/browser/`, the WebSocket routes under `/ws` and the generated Connect
procedures at their published paths. The [handler dependencies](handler.go)
supply the admitted caller, execution services and storage routes.

| Operation | Owner |
| --- | --- |
| Inspect projects, list workflows or save typed V2 definitions | [Projects](projects/service.go) and [workflows](workflows/service.go) |
| Start a saved or ad hoc run | [Workflow requests](workflows/service.go) and [project scope checks](workflows/project_scope.go) |
| Get, list, wait, stop or resume | [Execution requests](executions/service.go) and [execution scope checks](executions/project_scope.go) |
| Capture a reviewed target or record actions | [Capture](capture/service.go) and [recording](record_mode.go) |
| Inspect stored evidence | [Artifact routes](artifacts.go) and the [replay catalog](../services/replay/assets.go) |

Get, List and Wait use the [same public execution record](../services/workflow/execution_snapshot.go).
Resume returns the new lifecycle record and its parent ID. The service uses the
private admission receipt to recover a run. The [mounted receipt test](executions/receipt_test.go)
exercises all three read routes with a historical file.

The [WebSocket sink](../automation/events/ws_sink.go) orders updates for each
execution and translates internal events to `TimelineStreamMessage`. A client
can request the durable timeline after a disconnect.
