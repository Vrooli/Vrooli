# AI Navigation Architecture

_Last reviewed: 2026-11-25_

## Purpose and ownership

AI navigation accepts a user goal, observes a leased browser session, chooses
and applies actions, then reports progress and a result. It is asynchronous and
session-scoped. The [BAS architecture map](../concepts/ARCHITECTURE.md) points to
this spoke for the focused behavior; the [owner map](owner-map.md) records its
current API, broker, driver and UI ownership boundaries.

Production composition currently registers one navigator:
[CODE: api/main.go] creates the Playwright implementation with the session
broker. The registry remains a selection interface, not a claim that several
production backends are installed. Its contract and source-policy behavior are
owned by [CODE: api/services/vision/navigator.go],
[CODE: api/services/vision/policy.go], and
[CODE: api/services/vision/registry.go].

```mermaid
flowchart LR
  UI[AI navigation UI] -->|Connect-RPC request| API[VisionNavigationService]
  API -->|broker-routed operation| DRIVER[Playwright driver]
  DRIVER -->|provider-neutral inference| GW[AI Gateway]
  DRIVER -->|step/completion webhook| API
  API -->|WebSocket events| UI
```

The API owns admission, navigation identity, session routing, status, and
recording callbacks. `PlaywrightVisionNavigator` routes start, abort, and resume
to the caller's exact BAS-owned session. The driver owns the observe/decide/act
loop and browser effects. AI Gateway owns concrete model choice, credentials,
provider request formats, retries, privacy/usage reservation, and reported
usage. BAS passes a provider-neutral route profile and keeps browser-specific
behavior in its own navigator and driver.

## Inference and credit boundary

The UI currently offers two provider-neutral routing profiles: `local_first`
and `remote_only`, defined in
[CODE: ui/src/domains/recording/ai-navigation/types.ts]. These names describe
routing preference, not concrete model IDs. The driver sends multimodal turns
and inline screenshots to AI Gateway; previous frames stay attached to their
original turns. Do not add a BAS-owned model/pricing table here.

For account-backed requests, the API checks the signed AI feature and consent
path; AI Gateway validates account source and consent, reserves usage, and
reports the final receipt. BAS does not precheck balances or charge from
callbacks. Local inference does not use account-backed authorization. The
Connect handler owns these admission rules in
[CODE: api/handlers/vision_navigation/connect_handler.go].

The `X-Client-Source` header is parsed as `ui`, `cli`, or `api`; missing or
unknown values default to `api`. The navigator's `ClientSourcePolicy` determines
which sources can use it. The current Playwright navigator allows all three.
These rules live in [CODE: api/services/vision/policy.go] and the navigator
implementation.

## Request and callback path

Public AI navigation uses the proto `VisionNavigationService` mounted by API
composition. Its operations list navigators, start navigation, get status,
abort, and resume; the service implementation is
[CODE: api/handlers/vision_navigation/connect_handler.go] and its contract is
[CODE: packages/proto/schemas/browser-automation-studio/v1/ai/ai.proto]. The
former `/ai-navigate/*` public REST routes were removed during the proto/Connect
migration. The only AI-navigation REST exception is the driver webhook
`POST /api/v1/internal/ai-navigate/callback`, registered in
[CODE: api/main.go].

The driver exposes session-scoped start, abort, resume, and status operations in
[CODE: playwright-driver/src/routes/session-ai-navigate.ts]. The start request
is admitted only for a ready or recording session, is bound to its owner lease,
and runs asynchronously. It validates the provider route and a bounded step
limit before starting. The CLI's old `ai navigators` / `ai navigate` commands
were replaced by the `vision-navigation` command group, bound from the same
proto service in [CODE: cli/vision_navigation/register.go].

Progress and terminal projections are delivered over the WebSocket events
`ai_navigation_step`, `ai_navigation_awaiting_human`,
`ai_navigation_resumed`, and `ai_navigation_complete`. The UI event types are
owned by the AI-navigation domain types; the API admits one callback projection,
redacts it once, and reuses it for bounded history, recording callbacks, and
WebSocket fan-out. Do not make each consumer reinterpret the same callback
payload.

The Playwright request accepts `observation_mode`: `hybrid` keeps the existing
screenshot plus interactive DOM labels; `accessibility-first` sends the DOM
labels without an image when any are available and falls back to the image
otherwise; `accessibility-only` refuses when no interactive elements were
observed; `image-only` sends the screenshot without DOM labels. The driver
continues to attach the screenshot to local step events in every mode. Step
events record selected modalities, selection reason, observation time, and
inference time so mode comparisons can use owner evidence. This is a selector,
not performance qualification.

## Navigation lifecycle

The API tracker owns these statuses (source:
[CODE: api/services/vision/navigator.go]):

| Status | Meaning |
|---|---|
| `idle` | No active navigation |
| `navigating` | The driver is processing steps |
| `awaiting_human` | Progress pauses for user input; waiters wake to observe the pause |
| `completed` | The goal completed |
| `failed` | Navigation failed |
| `aborted` | The user stopped it |
| `max_steps_reached` | The configured step cap was reached |
| `loop_detected` | Repeated behavior stopped the run |

Resume returns a paused operation to `navigating`. Although `awaiting_human` is
not an operation-complete state, it is terminal for a waiter until the user
resumes. Status authority remains on the server.

### Current lifecycle ownership and recovery contract

The browser callback is admitted and normalized once by
`api/services/vision/playwright_navigator.go`. Under the session owner it
rejects terminal or duplicate steps, creates one redacted event projection,
then reuses that projection for bounded history, recording callbacks and
WebSocket fan-out. Consumers must not independently redact or reinterpret the
same callback envelope.

The UI has deliberately separate observation responsibilities:

- `navigationEvents.ts` parses the wire envelope and recovery snapshot.
- `useAINavigationEvents.ts` admits low-latency WebSocket events and fences
  stale generations.
- `useAINavigationRuntime.ts` owns identity refs, cancellation controllers,
  reset lifecycle and the shared command/event ref contract. It is the only
  owner that creates those refs; consumers use the same fenced object.
- `useAINavigation.ts` sends start/abort/resume through the API, projects the
  server-assigned navigation identity, and waits on server status after transport
  loss. WebSocket and recovery projections remain separate transport owners but
  share the same identity and generation fences.
- `useAIConversation.ts` owns conversation-message projection.
- `utils/actionDisplay.ts` is the presentation redaction boundary; it does not
  replace API-side redaction.

WebSocket delivery is the low-latency path. A status-wait failure means
`observation_unavailable`, not that navigation failed. The identity remains
available for stop/recovery, and a successor cannot start until the server
operation settles. A valid current-session live step restores `navigating` and
clears only the stale observer error. Abort, replacement and unmount cancel the
status wait. Managed shutdown gives HTTP drain and owner cleanup separate
budgets; cleanup remains mandatory after a drain deadline and active requests
are force-closed so browser and sidecar owners cannot outlive the process.

This recovery boundary is source- and focused-test verified, but a fresh
managed build and runtime qualification receipt have not been run.

## Driver loop and human intervention

The driver follows the observe/decide/act/emit loop in
[CODE: playwright-driver/src/ai/vision-agent/agent.ts]: capture a screenshot and
annotate elements; request the next action from the vision client; apply it to
the leased page; then emit the redacted progress callback. Its action executor,
loop detection and screenshot capture remain driver-owned.

Human intervention can pause for CAPTCHA, verification/login, complex
interaction, or another explicitly reported reason. The overlay is
[CODE: ui/src/domains/recording/ai-navigation/HumanInterventionOverlay.tsx]; the
wire type and supported reason values are owned by
[CODE: ui/src/domains/recording/ai-navigation/types.ts]. Resume continues the
same server-owned navigation identity.

## Further reading

- [Driver interface](driver-interface.md) — session and driver contracts.
- [Execution architecture](execution.md) — workflow run ownership and evidence.
- [Recording architecture](recording.md) — action and page-event history.
- [System architecture index](../SYSTEM_ARCHITECTURE.md) — product component map.
