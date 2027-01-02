# How Device Control works

A **surface** is the smallest environment the operator can grant for a task. An Android screen, the WebView inside its selected application and a signed-in Chrome tab need different authority. All three can contribute evidence to one journey.

## Follow an action

1. The CLI, Web Console or Studio identifies the actor. A signed agent can request an isolated browser immediately. Private inventory, physical devices and retained owner workspaces need their own authority.
2. The [surface service](../../api/internal/surfaces/module.go) resolves an opaque target in that actor's scope. It exposes available inputs, viewing options and recording support. A permission probe reads no inventory.
3. The selected controller grants one turn. The native service checks a device lease. The browser target owner checks its grant and current controller. These handles belong to the target. A viewer, a saved program or a payment receipt cannot issue another one.
4. For a semantic action the provider checks the current observation, target and readiness. Human input uses the active viewport. The driver performs the operation and records a receipt. Stop on uncertain delivery and observe the destination before considering another write.
5. The viewer renders the latest authorized frame and optional interaction feedback. Recording is an independent user action. Evidence and replay consume confirmed, privacy-filtered events. A reduced-motion preference cannot change what the application receives.

## Where decisions live

| Question | Source of truth |
| --- | --- |
| Can this requester use the private workspace? | [Operator identity](../../api/internal/operator) and [browser ingress](../../api/browser/ingress.go) |
| Which sessions can the actor see? | [Inventory](../../api/internal/surfaces/inventory.go), [browser targets](../../api/browser/automation/browsertargets) and [native control](../../api/internal/control) |
| Can an agent attach or continue? | [Agent access](../../api/browser/automation/agentaccess) and the native grant and lease checks |
| Can a device actually execute the operation? | [Strategy capabilities](../../api/strategy) and observed state. Bridge owns trust in another machine. |
| Which transport should serve an operation, and why not the others? | [Route planner](../../api/strategy/routeplan.go) over declared profiles and health; [routing reference](../reference/routing.md). |
| What does this host need to run a transport, and what fixes a gap? | [Component contract](../../api/strategy/components.go), [readiness](../../api/internal/components/readiness.go), [action catalog](../../api/strategy/actions.go). |
| Who owns browser-specific execution? | [Browser automation](../../api/browser/automation), [managed driver](../../playwright-driver) and [Chrome extension](../../extension) |
| What did the user approve? | [Workbench](../../api/internal/workbench) stores the reviewed revision, targets, check policy and run receipt. |
| Can a customer retrieve a paid result? | [Verification](../../api/internal/verification) binds buyer evidence to an authorized request. Commerce owns orders, payment and settlement. |

## Runtime

The [service entry point](../../api/main.go) opens the routed store and mounts native controls, browser services, Studio, authoring and verification. Both a managed browser and a shared tab appear in the same product. The Node sidecar drives Chromium. The extension acts only on the shared target. Desktop helpers, native media adapters and Android transports retain their platform-specific protocols.

```mermaid
flowchart LR
  User[Studio or Web Console] --> Access
  Agent[CLI or agent] --> Access
  Access[Identity and scope] --> View[Surface and control turn]
  Access --> Draft[Reviewed program or suite]
  Draft --> View
  View --> Browser[Managed or shared browser]
  View --> Native[Device or display]
  Browser --> Media[Frames and receipts]
  Native --> Media
  Media --> Viewer[Viewer]
  Media --> Record[Authorized recording]
  Record --> Draft
  Buyer[Verification client] --> Job[Admitted isolated job]
  Job --> Report[Buyer evidence]
```

The buyer route never enters the owner's inventory. A paid request cannot use a saved profile, the extension or an operator's existing browser session.

## Session lifetimes

| Event | Effect |
| --- | --- |
| Viewer sleeps | Detach its media subscription. Retained browser state follows the session policy. |
| Human takes over | Fence the agent's turn and release outstanding input. Keep password entry and consent with the person. |
| Grant expires | Deny new commands even if the tab or connection is still open. |
| Browser or device becomes unreachable | Report unavailable and preserve the intended destination. Never choose a different account, node or provider implicitly. |
| A run finishes | End its authority according to the grant and retain only the permitted evidence. A named profile can outlive the run. |
| Service stops | Cancel and join capture work, release owned inputs and reconcile pending effects on restart. |

## Interactive agent sessions

A persistent interactive session (`/api/v1/agent-sessions`, CLI
`device-control agent-session`) is the control channel a coding agent or person
uses instead of one-shot CLI calls. It retains owner-scoped goal, context,
selected observation modalities, steering notes with consumption marks, action
history, delegated run summaries and events. Snapshots persist in
`device_control_agent_sessions` and rehydrate after an API restart; restored
non-terminal sessions become `suspended` with automation off, any in-flight run
is marked `interrupted`, and `resume` re-arms the session deliberately.

- `create` validates the device and observation selection
  (`NormalizeSessionObservationModalities`; live channels plus one-shot direct
  acquisitions such as screenshot) and holds no exclusive lease while idle.
- `observe` reads the selected modalities once and returns compact bounded
  projections: `state`, `semantics`, `logs` (exact package from argument or
  session context, last 25 lines), `property` (declared reader values),
  `console`/`network` (bounded shared CDP window) and `screenshot` (evidence
  metadata plus optional bounded inline data URL). Unavailable channels report
  the declared reason and next action; unrelated modalities return
  `not_projected`. Supplying modalities changes the selection persistently.
  The response also carries the deduplicated declared `references` for the
  transports serving the selected modalities. Semantic controls include their
  opaque provider `ref` and non-zero bounds when the observation source supplies
  them.
- `follow` streams the session's selected live modalities over SSE
  (`GET .../follow`). A live selection or argument change made through `observe`
  or `configure` replaces the underlying source without reconnecting and emits
  a `selection` event; selected channels that cannot be served emit honest
  `gap` events.
- `act` executes an ordered batch of up to 32 **coordinate-free** actions
  (`semantic-target`, `key`, `text`, `launch`, `wait`, assertions, media,
  properties, ... as declared by the operation catalog; pointer-coordinate
  gestures and one-shot-confirmed steps are refused). The caller supplies
  `expected_revision`; a mismatch returns 409 `agent_session_stale` without
  actuating. One lease covers the batch, and locally hosted targets execute the
  valid prefix as one flow run (one preflight, run id, evidence bundle and
  publish) while preserving per-action outcomes and stopping before any action
  whose session/steering boundary changed. Remote-hosted devices use one flow
  dispatch when a control-plane step-hook base URL is configured and reachable
  (`DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`): the node calls the token-bound
  `POST /api/v1/agent-sessions/{id}/batch-hooks` before every step and halts
  before the next device effect on pause, takeover, cancellation or new
  steering. Without a safe reachable hook URL, remote devices retain bounded
  per-action dispatch so pause and steering stay consistent with the node.
- `skills` projects the declared coordinate-free skill catalog
  (`api/internal/skills`, operator-overlayable) against the session device's
  executable surface with exact gaps; `skill` resolves typed arguments from
  one declared skill and executes its coordinate-free steps as one session
  turn through the same flow owner, recording `skill_executed` with catalog
  version, arguments, run id and outcome counts. Skills are data, so they are
  queryable before execution (`GET /api/v1/skills`, CLI `skill list|get`) and
  never bypass lease, readback or evidence.
- `run` delegates the session goal to the bounded agent loop in the background.
  Before/after-iteration hooks honor pause (wait without losing the run) and
  takeover/cancel (interrupt), and consume new steering notes into the planner
  world model at the next iteration boundary.
- `pause` stops at the next action boundary (or suspends the delegated run);
  `resume` continues; `take_over` yields control to a person and cancels any
  action or run in flight; `release` returns control; `cancel` ends the
  session and interrupts work. `steer` records a correction or replaces the
  goal; `configure` updates goal, context or modalities without discarding
  history. Observation remains available while paused or taken over.
- Events carry monotonic sequence numbers and replay over SSE
  (`GET .../events?after=` / `Last-Event-ID`).
- Studio `/benchmarks` composes experiments and declared optimization searches
  from catalog data, runs them through the same early-stop engine and streams
  events/regression comparisons; the CLI uses the same endpoints.
- Studio exposes the same channel at `/sessions`: create a session, inspect
  observations and retained steering/runs, steer, observe, follow the selected
  live observation modalities on one connection (selection changes switch
  sources and appear as events), switch the live runtime variant, observation
  preference, planning mode and gateway inference profile at the current
  revision, probe one live planner inference call under the selected profile
  against the session's live state, semantics, declared steps and steering
  without acting (`POST /agent-sessions/{id}/plan`, optional `goal`; one bounded
  corrective retry on a malformed typed plan with attempt/validation evidence),
  inspect the session
  event timeline, inspect the session-scoped declared skill catalog with
  applicability and exact gaps, execute an applicable skill with
  schema-generated typed arguments at the current revision, execute an action
  batch, take over/release, pause/resume or cancel, and delegate a dry run.

## Extend the product

Add a provider at its protocol boundary. Describe its operations and probe availability. Implement the relevant observation, actuation or capture capability. Qualify refusal, cancellation, reconnect and receipt behavior on a controlled target. Keep cost, location and existing authentication explicit when selecting a provider. Do not decode media just to pass it between modules.

A live interaction needs no workflow graph. A reusable browser graph, a device flow and a reviewed demonstration each retain their own semantics. The execution owners share control, evidence and eligibility rules. Use [Program Runtime](../../.vrooli/program-runtime) for orchestration and [specialist services](INTEGRATIONS.md) for validations.

The stable browser protocol namespace and the `bas/` directory in scenario repositories identify wire contracts and source files. They do not name another running service. Device Control is the sole execution owner. See [flows](FLOWS.md), [storage](DATA.md), [UI](UI-ARCHITECTURE.md) and [decisions](../internal/DECISIONS.md).

Follow the [domain map](DOMAINS.md) to find the implementation. For a change that crosses processes, use the [boundary guide](../internal/SEAMS.md) and the [acceptance checks](../internal/TESTING.md) for both ends. To answer where an operation can run — local, a trusted node or rented compute — see [placement and execution substrates](PLACEMENT.md).