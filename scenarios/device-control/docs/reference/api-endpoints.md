# Device Control API

Start with [the endpoint catalog](../../.vrooli/endpoints.json). It lists public paths by category, including [native contracts](../../../../packages/proto/schemas/device-control/v1), [browser protocols](../../../../packages/proto/schemas/browser-automation-studio/v1) and the following HTTP resources.

| Resource | Purpose | Authority |
| --- | --- | --- |
| [Surfaces](../../api/internal/surfaces/module.go) under `/api/v1/surfaces` | Inventory, sessions, interactions, media, recording and reconnect | Scoped to the caller and selected target. A preview grants no input authority. |
| [Workbench](../../api/internal/workbench/module.go) under `/api/v1/workbench` | Catalog, revisions, validation, runs and schedules | Review the exact revision and environment before a run. |
| [Verifications](../../api/internal/verification/module.go) under `/api/v1/verifications` | Preflight, submit and retrieve evidence | Keep private and purchased jobs separate. A buyer can retrieve only the purchased result within its lifetime. |
| [Live changes](../../api/handlers/live/module.go) Connect `vrooli.live_change.v1.ChangeFeedService/WatchChanges` | Follow the shared dataset cursor for connected applications | Independent human operator only, matching the desktop computers roster. No public or agent access. |

A browser procedure can retain an older wire name. Discover and call it on Device Control. For a CLI or agent, start with [the browser guide](../../cli/browser/README.md). The local operator gets Studio immediately. An identified service or agent keeps its own authority. Sensitive actions use an explicit handoff.

Connect handlers return canonical Connect status codes. HTTP handlers can also report domain failures such as an unavailable target, stale revision or missing approval. Inspect the response and refresh the relevant state before deciding whether an action is safe to repeat.

## Recover a saved browser workflow after a lost reply

The private local owner can attach one `Idempotency-Key` to the generated
`WorkflowsService.ExecuteWorkflow` and `ExecutionsService.GetExecution`
clients. Use one stable, opaque key per intended operation. The first character
must be an ASCII letter or digit. The remaining characters may also include
`.`, `_`, `:`, `/` and `-`. The maximum length is 192 characters.
Keep customer data, secrets and URLs out of keys.

1. Save the key with the original decision before making a request. All
   services running as that operating system owner share one namespace.
   Prefix keys with the service name. Public HTTP clients, the browser transport
   and agent identities cannot use this private operation.
2. Probe `GetExecution` with that key and an empty execution ID. A new key
   should return `not_found` with `X-Vrooli-Browser-Effect: unverified`.
   A server without this support may ignore the key on a write. Stop if
   the expected marker is missing.
3. For a new, authorized operation, send the saved workflow ID, a positive
   workflow version and the same key to `ExecuteWorkflow`. Leave options
   and `wait_for_completion` unset. Only `parameters.initial_params` and
   an optional read-only `parameters.session_profile_id` are supported.
   Use opaque references. Run a self-contained workflow in a fresh session.
   The key grants no permission to use an account or perform a new effect.
4. If the reply is lost, use the same read as in step 2. Preserve an
   uncertain outcome until you can independently check the destination.
   Even a missing lookup after a timeout can race with a pending admission.
   Hold alternate submissions and manual retries during reconciliation.

| Owner response | Meaning |
| --- | --- |
| Execution ID and status | Device Control admitted that workflow. The status describes the browser run. |
| `Idempotency-Replayed: true` | The identical request already has an execution ID. No new runner started. |
| `already_exists` | This key belongs to different inputs. Reconcile the original operation. |
| `unavailable` | The original result could not be established. Deleting a run leaves its key reserved. |
| `X-Vrooli-Browser-Effect: unverified` | No downstream effect has been verified. A completed workflow can leave no object. A failed or cancelled one may have created it. |

The operation index stores the verified owner identifier, key and request
digests, execution ID and creation time. Admission and the execution row
commit together. Keyed runs disable automatic profile writeback, saved
browser checkpoints and resumption. Verify the destination separately even
after a stop acknowledgement. A key bounds admissions in one owner database.
A workflow may still issue multiple actions.

### Local recovery exercise

From `scenarios/device-control/api`, with the scenario's driver built and
managed browser available, run

```bash
VROOLI_DEVICE_CONTROL_BROWSER_LIVE=1 go test -count=1 -v ./browser -run '^TestKeyedExecution'
```

The [managed browser test](../../api/browser/requests_browser_test.go)
uses an isolated local form and a temporary archive. It drops a reply,
reopens the owner, checks for one submission and counts destination files
independently. The [owner tests](../../api/browser/requests_integration_test.go)
exercise concurrent claims, stop after submit, missing receipts and
recovery reads. Neither exercise needs a provider account.

## System

### `GET /health`

Service health check. Returns API readiness plus dependency status.
Also mounted at `/api/v1/health` for client callers.
This is an operational REST exception by design: lifecycle systems,
load balancers, and curl probes must be able to read it without a Connect
client.

| | |
|---|---|
| **Auth** | None |
| **Response** | `Response { status: string, readiness: bool, service: string, timestamp: string, version: string, uptime_seconds: int64, dependencies: map<string, DependencyStatus> }` |
| **Errors** | None — always returns 200 and reports an unhealthy status if a dependency fails |
| **CLI** | `device-control status` |

```bash
curl "http://localhost:${API_PORT}/health"
```

The proto type lives at `packages/proto/schemas/device-control/v1/shared/health.proto`
and mirrors `api-core/health.Response` field-for-field.

---

## Temporary Android guests

Use the authenticated Studio owner route. `GET /api/v1/surfaces` includes
`android_guest` with current capacity, host readiness, lifetime and idle
timeout. Starting a temporary guest requires an installed image and a usable
guest substrate on this host or on a reachable trusted fleet node (selected
through placement; rented/cloud nodes require explicit cost approval).
No personal profile or serial is accepted.

| Owner request under `/api/v1/surfaces` | Result |
|---|---|
| `POST /emulators` with `{}` and a new `Idempotency-Key` | Boot receipt. Reuse the same key to recover a lost reply. |
| `GET /emulators/{boot}` | Owner-scoped `starting`, `ready` with a live target, or `failed` with a code. |
| `GET /{id}` | Current guest, expiry and any pending run request visible to its owner. |
| `POST /{id}/share` with `X-Surface-Lease`, `control_id` and `request_id` | Transfer this turn to the verified requesting run after owner approval. |
| `POST /{id}/close` with `{}` | 204 after the idle guest and private profile close. An active driver receives 409. |

Use the normal frame, claim, input, recording and release routes on the
returned target. Release ends control. A saved recording remains in the
owner's library after the guest ends. Review the exact destination before
replaying a recorded draft on a fresh guest. See [agent controls](cli-commands.md#android-controls-for-agents)
for handoff and release behavior.

## Live changes

The canonical generated Connect procedure
`/vrooli.live_change.v1.ChangeFeedService/WatchChanges` lets an open Studio
view follow shared dataset changes. There is no REST alias. It uses the same
independent-human admission as the desktop computers roster
(`GET /api/v1/surfaces/desktop/computers`): the read-scope operator owner gate,
`RequireIndependentHuman`, and no test-mode route. Public, service and agent
callers are refused with Connect `PermissionDenied`.

The request carries only `after`, the opaque cursor from the caller's previous
response. An `after` longer than 512 bytes fails with Connect
`InvalidArgument` without echoing it. Each call forwards once to Bridge's same
generated `WatchChanges` procedure through Device Control's existing lazy
Bridge reader (owner-session HTTP client and dynamic `vrooli-bridge`
discovery). Device Control adds no local cursor, cache, companion probe or
polling loop; Bridge owns the authenticated dataset scope and the bounded
long-poll hold. Device Control uses the shared `livechange.NewForwardingHandler`
for cursor limits, one-call forwarding, timeout margin, sanitization and
no-store policy. Request cancellation propagates to Bridge. Responses and
refusals carry `Cache-Control: no-store`, and Bridge errors are reduced to
safe canonical Connect statuses: typed authentication and permission errors
keep `Unauthenticated` / `PermissionDenied`, older servers keep
`Unimplemented`, while transport and secret detail never reach the caller.

### UI connection details

Use the generated Connect client for the same Device Control API origin already
used by Studio. Send `WatchChangesRequest{after}` with the last cursor observed
for this view, persist the returned cursor byte-for-byte without parsing it,
and issue the next request with that cursor. The call is a bounded long-poll
(up to Bridge's eight-second hold); cancel it when the view closes or replaces
the subscription. Do not add a URL, workspace, tenant, user, or authorization
parameter. The UI relies on the existing operator session; it needs no new
grant. On `Unauthenticated`, `PermissionDenied` or `Unavailable`, stop or show
the existing access/unavailable state instead of presenting stale data.

---

## Android workspace preparation, input and history

`GET /api/v1/device/targets/{id}/state` includes `can_prepare: true` when
the requesting human owner has an exact Device Control binding for an idle
physical Android handset with a known sleeping or locked screen and an eligible
saved numeric profile.

`POST /api/v1/device/targets/{id}/ready` accepts an empty request from the
verified Web Console gateway and prepares that exact handset under a temporary
exclusive lease. On success it returns the refreshed target directly. Busy
targets return 409, unauthorized owner bindings return 403, and unavailable or
unverified preparation returns 503. The Device Control provider keeps
credential selection and fulfillment local. The workspace offers Prepare
explicitly and leaves discovery, observation, and reconnect as separate actions.

`POST /api/v1/device/targets/{id}/input` accepts the following bodies from the
verified Web Console gateway when the requesting human holds the current
exclusive input lease for the target.

| Kind | JSON body |
| --- | --- |
| Tap | `{"kind":"tap","x":100,"y":200,"width":320,"height":640}` |
| Swipe | `{"kind":"swipe","x":100,"y":420,"end_x":100,"end_y":120,"width":320,"height":640,"duration_ms":250}` |
| Device Back | `{"kind":"back"}` |
| Device Home | `{"kind":"home"}` |

Tap and swipe use native frame pixels. A swipe must move between distinct
in-bounds points with an integer duration from 1 to 1000 milliseconds. Device
Control checks dimensions against a fresh frame and checks for a rotation
during swipe verification. A rotation completed before verification that
preserves both dimensions is indistinguishable from unchanged geometry on
this request shape. All actions require an awake, unlocked display. Successful
dispatch returns 204. Invalid fields or values return 400, a lease or geometry
conflict returns 409, and unavailable screen or input returns 503.

The verified Web Console gateway reads private Android checkpoints at
`GET /api/v1/device/targets/{id}/history`. The canonical target stays readable
while offline. The response contains an oldest-first `checkpoints` array with
`id`, `agent_run_id`, `action` (`attach` or `tap`), `captured_at`, `width`,
`height`, and `availability` (`available`, `unavailable`, or `withheld`).

`GET /api/v1/device/targets/{id}/history/{checkpoint}` returns the retained
`image/png` for the same owner and target. An unavailable, withheld, expired,
or out-of-scope image returns 404. The gateway binds both routes to the
authenticated workspace owner and disables caching.

See the [capture policy](../concepts/REDACTION.md#android-workspace-history)
for eligibility and retention.

## LAN device operations

`POST /api/v1/devices/{id}/screen` accepts `operation` (`wake`, `sleep`, or
`ready`), `actor`, optional `auth_profile_id`, and optional `home` for `ready`.
It owns a device lease, selects a screen-control transport and reports fresh
device state. Home is an explicit foreground-changing request; a launcher
override can leave its result unverified.

`POST /api/v1/devices/{id}/capture` accepts `kind` (`screenshot`, `recording`,
`logs`, `console`, or `network`), `actor`, a 1–30 second `seconds` value for
recording, and an exact `package` for app logs. It uses the flow and evidence
owner and returns its disposition and evidence references. Direct console and
network capture currently return `no_evidence` with the WebView route; they do
not assert that events were absent. Screenshots and recordings preserve the full frame by default and are not
classified for private information. Explicit image redaction requires known
sensitive regions; content-aware video redaction is unavailable.

`POST /api/v1/devices/{id}/frames` accepts `actor`, `lease_token`, `count`
(1-64) and `max_ms`, and returns a bounded `framebundle` (`application/vnd.vrooli.frame-bundle`)
of workspace frames. The lease must be held locally or confirmed by Bridge's
Bridge reach record; the node resolves the cross-node identity and uses its
normal workspace display guard. Count 1 is a still observation; larger counts
follow the live display and fall back to the current still when idle.

`POST /api/v1/devices/{id}/media-sessions` accepts `actor`, `lease_token` and
`mode` (`frames` or `h264`) and opens a persistent node-side live-media session
under a locally held or Bridge-confirmed observation lease. `POST
/api/v1/devices/{id}/media-sessions/{session}/pull` accepts `actor`,
`lease_token`, `after` and `max_ms` and returns a bounded `mediabundle`
(`application/vnd.vrooli.media-bundle`) with latest-frame images or an ordered,
gap-free H.264 picture run; `status: "stale"` reports a dropped continuation
that must restart from a keyframe. `POST
/api/v1/devices/{id}/media-sessions/{session}/close` stops the session and
releases its node-local observation session. Every pull rechecks the control
plane's Bridge reach token.

`POST /api/v1/routed-guests` accepts `reach_id`, `actor` and `lease_token`
and starts a persistent node-side isolated Android guest under a
Bridge-confirmed reach; it returns the guest id, cross-node serial, name and
launch plan. The guest's adapter is registered as an exact per-device strategy
override on the node so normal describe/state/flow/frames/media endpoints serve
it. `POST /api/v1/routed-guests/{id}/close` stops the guest and removes its
local target; closing is idempotent for a matching reach token and the node
also closes on guest exit, five-minute idle or thirty-minute lifetime. `POST /api/v1/routed-guests/{id}/status` accepts `actor` and `lease_token`
and reports structured liveness under the same Bridge-confirmed reach: alive
answers include guest identity, last use, idle deadline and expiry, while a
missing, stopping or exited guest returns `alive: false` with a reason and does
not refresh the idle deadline. The control plane polls this probe for remote
guests so a dead or unreachable guest closes its synthetic target promptly.

`POST /api/v1/recordings/inspect` accepts `device_id`, `lease_token`, and
`handle_id` for a recording retained by Device Control. It returns the owner's
current state plus an optional read-only native process/artifact observation.
The Android ADB strategy checks the exact encoder process and output-path
availability; it does not signal the encoder or read artifact bytes. Inspection
never clears an uncertain stop or replays it. Strategies without native
inspection support return `process_state: "unknown"` with a reason.

`HEAD /api/v1/surfaces` checks Studio access without loading inventory.
An admitted operator receives 200 and an opaque `X-Surface-Scope` matching
the inventory response. A rejected request receives 403 and no scope.
The header partitions local previews and cannot authorize a request.

Inventory reads are passive. `GET /api/v1/surfaces`, `GET /api/v1/devices`,
the workspace target list and ConnectRPC `ListDevices` return known identities.
A fresh installation can return an empty list. Saved transports start offline
after a restart. `POST /api/v1/devices/{id}/reconnect` checks one saved route
and accepts an empty JSON object. The caller cannot supply a replacement address.

`POST /api/v1/devices/discover` requires owner write authority. Supply one
JSON object with an explicit `scope`. The optional `timeout_seconds` can
shorten the host discovery limit. Query overrides and duplicate keys fail.

| Scope | Operation |
| --- | --- |
| `nearby` | Browse TV and Cast services without saving them. Return the services and host checks from this search. Optional `services` narrows the transports by DNS-SD service type. |
| `google-tv` | Refresh TV and Cast inventory. Pass `device_id` from a nearby result to save just that receiver. An unknown selection cannot fall back to another result. |
| `android` | Refresh host ADB inventory, including saved wireless routes. |
| `ios`, `ios-simulator` | Check the selected Apple device family. |
| `desktop` | Refresh desktop adapters. |
| `home-assistant` | Read entities from an already configured Home Assistant instance. |
| `all` | Refresh every configured adapter and Bridge attachment. |

A nearby result can include network addresses and TXT records. Keep these
details in operator diagnostics. Card labels use human names and models.
A failed browse reports `health: unreachable` and a named `reason`. Partial
success retains reachable results with `health: degraded`.

`POST /api/v1/devices/onboard-network` accepts `{ "endpoint": "host:port" }` and
adopts a directly-addressable Android ADB endpoint (classic TCP 5555 for a TV or
TV box, or Wireless Debugging/TLS) as a first-class governed device. It runs
`adb connect`, confirms the endpoint is an authorized device, derives the durable
identity from the hardware serial (never the network address), persists the
endpoint-bound transport profile, and returns the device with a live capability
probe. An unauthorized, offline, or non-answering endpoint returns
`network_onboarding_failed` with a typed, owner-actionable reason.

`POST /api/v1/devices/{id}/pair/start` opens the Android TV Remote handshake
through the configuration acknowledgement and returns a short-lived pairing
session id. The television displays its six-character hexadecimal pairing code
at this boundary.

`POST /api/v1/devices/{id}/pair/complete` accepts `pairing_id` and the
owner-entered six-character hexadecimal `pin`. Each attempt belongs to its
initiating owner and television, expires after two minutes and can be submitted
once. Start a fresh attempt after an incorrect code. Only the resulting
certificate goes to the credential store. Pairing codes stay out of logs,
audit records, declarations and replies.

`POST /api/v1/devices/{id}/pair/cancel` accepts `pairing_id` and closes the
handshake. Cancellation returns 204 when the attempt is already gone. Both
Studio and the CLI use these same owner-bound operations.

`POST /api/v1/devices/{id}/actuate` accepts exactly one lease-owned direct key,
text, media, or property command. Media uses `{ "media": "pause" }`; a key may
include a bounded `repeat` count. It writes exactly one interactive audit
record and produces no flow document or evidence artifact. A lease token is
required.

`POST /api/v1/devices/{id}/merge` accepts `{ "member_id": "…", "claim":
"cast-id=…" }` and records the claim as `owner-asserted` before combining the
two identities. `POST /api/v1/devices/{id}/split` restores the snapshots from
the most recent merge. Historical audit aliases remain queryable from both
resulting identities.

`POST /api/v1/devices/{id}/performance` observes one device's performance and
triages it. The body is `{ "sample_ms": 3000, "top": 25, "package": "…",
"transport": "…", "baseline": <snapshot> }`; every field is optional. The
response carries `snapshot` (the raw measurement), `triage` (ranked findings
and a `verdict`), and, when `baseline` is supplied, `comparison` (the measured
change since that baseline). It is read-only, needs no lease, and requires a
transport that declares the `performance` capability.

`GET /api/v1/devices/{id}/events` streams `text/event-stream` state-change
events from the existing local event bus. Each event is emitted as an SSE
`data:` record.

## Linked desktop computers

### `GET /api/v1/surfaces/desktop/computers`

Authorized independent human only; agents, cross-site callers and test-mode
requests are refused. One authoritative Bridge roster read returns every
legitimate active linked computer, including reachable machines whose desktop
companion is absent, and resolves `origin` for the workspace desktop viewer when
available. Bounded latency applies to the roster plus companion readiness
probes; no desktop session, lease or control grant is opened.

Response:

```json
{
  "computers": [
    {
      "id": "windows-laptop",
      "name": "Windows laptop",
      "os": "windows",
      "online": true,
      "readiness": "setup_needed",
      "screen": {
        "available": false,
        "state": "setup_needed",
        "reason": "artifact_not_installed",
        "recovery": "deliver_verified_companion_artifact"
      },
      "can_view": false,
      "can_control": false,
      "reason": "artifact_not_installed",
      "recovery": "deliver_verified_companion_artifact",
      "last_seen_at": "2026-12-29T12:00:00Z"
    }
  ],
  "origin": "http://localhost:31007",
  "unavailable": false
}
```

`computers` stays an array when empty. `online` is Bridge reachability.
`readiness` is `ready`, `setup_needed`, `offline`, `stale` or `unknown`.
`setup_needed` means reachable with companion absent/removed/degraded/failed/
installing; `unknown` means readiness was not observed. `can_view` is true only
for a ready screen; `can_control` also requires the computer's own limit not to
be `look-only`. Revoked nodes, the local/control-plane identity, attached-device
nodes and duplicates are excluded. `unavailable: true` with an empty array means
the Bridge roster could not be read, never stale data. Companion data is limited
to the screen readiness fields above for this authorized human route.

## Fleet

### `GET /api/v1/fleet/nodes`

List the placement inventory: this host, any operator-declared nodes and the
trusted fleet read from Bridge, each with the execution substrates it offers
(`host-native`, `macos-host`, `linux-kvm`, `android-container`, `wine`), its
operating system, and whether it is reachable. Read-only.

### `GET /api/v1/fleet/devices`

Aggregate each node's device inventory in one call: the local host directly and
every trusted fleet node through the dispatch lane (a read-only device-list verb
per node, fanned out). A node that cannot be read is reported `unavailable`
rather than dropped, so a broken edge never hides behind a healthy one.
Read-only.

### `POST /api/v1/fleet/device-state`

Read a device's live state from the node that hosts it, under the lease Device
Control holds. A device reachable only through a trusted node is read there; the
node returns the state as JSON and it is decoded here. The device is named on
the node by its cross-node identity (its ADB serial, else its Bridge id).
Read-only; moves no bytes. Body: `{device_id, lease_token, actor}`.

### `GET /api/v1/fleet/artifact?ref=<ref>`

Fetch the bytes a dispatched run produced, from the artifact reference the run
returned (`bridge://run/<run_id>/<name>`). The node uploads a produced artifact
to Bridge under its run; Bridge is the fetch seam. Returns the raw bytes with
the artifact's media type. Read-only; the bytes are not retained.

### `POST /api/v1/fleet/dispatch`

Run a typed device-control verb on a trusted node through the Bridge dispatch
gate, then block once for the durable run's terminal result.

`POST /api/v1/fleet/dispatch`

Body: `{ "node_id": "...", "verb": "device screenshot", "args": ["simulator-1"], "device_id": "...", "lease_token": "...", "timeout_seconds": 30, "request_id": "..." }`

Bridge owns node trust, the verb allowlist and the node's granted scopes; the
verb and args are typed tokens and are never joined into a shell string. A
device-scoped verb carries the device id and the short-lived lease token so the
node fences the operation against the lease Device Control holds (`D-008`).
When `node_id` is omitted and `device_id` is given, the target node is resolved
from the device's host — the verb runs wherever the device lives. A device with
no remote host node is refused with `device_has_no_host_node` (400) so it is
never run remotely by accident.
The response carries the run id, node id, status, exit code and a `timed_out`
flag, plus the run's bounded text `output` (its log chunks) and any
`artifact_refs` so a read-only verb's result is readable inline while binary
evidence stays a reference. A remote request is refused with
`fleet_dispatch_unavailable` (503) when Bridge dispatch is not configured; it is
never run locally.

## Adding a new endpoint

1. Choose the [domain owner](../concepts/DOMAINS.md). Add a method to its protocol when the operation is typed. Follow [the schema owner’s generation instructions](../../../../packages/proto/README.md).
2. Mount the handler and register its descriptor in the [module inventory](../../api/internal/modules/registry.go). The [browser list](../../api/internal/modules/browser.go) reads product methods directly from descriptors.
3. If the CLI mirrors the operation, update the [command manifest](../../cli/manifest.json) and handler together. From the scenario root, run `make endpoints` and inspect the changed catalog.
4. Exercise the new method through its real caller. Include an unauthorized request, cancellation and duplicate submission where applicable. Check parity with `(cd api && go test ./internal/modules -run TestProtoConnectParity)`.

## Cross-references

- [`cli-commands.md`](cli-commands.md) — CLI commands that mirror these endpoints
- [`configuration.md`](configuration.md) — env vars (e.g., `API_PORT`)
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — execution and ownership
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — handler/service/repository seams
- [`../internal/TESTING.md`](../internal/TESTING.md) — endpoint test patterns
