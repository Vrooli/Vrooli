# Driver Interface Architecture

_Last reviewed: 2026-11-25_

## Runtime ownership

BAS runs the Playwright driver as an HTTP service. The Go `driver.Client` owns
its typed request contract and transport behavior; callers preserve session,
execution, and lease identity. The driver owns browser operations. The current
production navigator registry contains one Playwright navigator; the registry
is retained for discovery and request validation, not as evidence of multiple
live implementations. See the [BAS owner map](owner-map.md) for current caller
and composition boundaries.

| Work | API owner | Driver path |
|---|---|---|
| Workflow execution | `automation/session.GoSession` owns execution and lease identity; it sends one typed instruction through `driver.Client.RunInstruction`. | Executes the compiled instruction and returns its step outcome. |
| Manual recording | Recording handlers and live-capture accept driver callbacks, resolve page identity, then commit timeline entries before broadcasting. | Emits action, lifecycle, and frame observations through their owned callback/stream paths. |
| AI navigation | `VisionNavigationService` admits start/abort/resume; `PlaywrightVisionNavigator` routes each operation through BAS's session broker. | Runs the browser-specific observe/decide/act loop and posts progress to the API callback. |

Recording and AI navigation have separate operation paths: recording events
callback into the API, while AI navigation sends session-scoped operations to
the driver. Both are documented at their focused owners:
[recording](recording.md) and [AI navigation](ai-navigation.md).

## Driver client contract

[CODE: api/automation/driver/client.go] is the concrete HTTP client. Its
`ClientInterface` is only the subset used by handlers for recording status and
actions, navigation state/stack, viewport and stream settings, selector/replay,
screenshots, and frames. It is not the complete driver API. Keep method
signatures and the larger operation set in Go rather than copying them here.

The default recording timeout is 30 seconds; execution uses five minutes and
can be raised with `BAS_DRIVER_EXECUTION_TIMEOUT_MS`. The client owns the
resilience breaker and its options. Exact defaults/options are maintained in
[CODE: api/automation/driver/client.go].

## Target-owned application attachment

Cross-platform validation uses one `AppTarget` descriptor. Its `target_kind`
selects an admitted-URL policy (`electron` or `android-webview`); BAS attaches to
the target-owned renderer and never launches the application or opens a
debugging port. The executor calls the resolver seam for every scenario
navigation, so adding a WebView kind does not create a parallel target field.
The attach also requires the matching immutable `ValidationContext` and
isolation lease. These contract types are owned in
[CODE: api/automation/driver/types.go]; navigation admission is owned by
[CODE: api/automation/executor/electron_navigation.go].

## Navigator selection

`VisionNavigator` and `NavigatorRegistry` define discovery, availability,
client-source checks, and preferred/automatic selection in
[CODE: api/services/vision/]. Production composition registers the broker-backed
Playwright implementation in [CODE: api/main.go]. The API's Connect contract,
provider/consent boundary, status recovery, and event projection are described
in [AI navigation](ai-navigation.md).

## Further reading

- [System architecture index](../SYSTEM_ARCHITECTURE.md) — component navigation.
- [Execution architecture](execution.md) — workflow and instruction ownership.
- [Recording architecture](recording.md) — callback, timeline, and frame contracts.
- [AI navigation architecture](ai-navigation.md) — navigator session and recovery contract.
