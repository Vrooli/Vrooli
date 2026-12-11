# API Endpoints — Device Control

Human-readable reference for the API. The machine-readable
source of truth is [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) —
doc generators, Postman collection builders, and SDK stubs read it
directly. The CI gate fails if the JSON drifts from the registered
handlers or from the CLI commands it claims to mirror.

Connect-RPC wire shapes live in
`packages/proto/schemas/device-control/v1/<domain>/<file>.proto`.
Proto-typed calls use generated Connect-RPC handlers and clients.
Tests, handlers, UI clients, and CLI handlers all consume generated
types — no hand-written struct mirror exists to drift.

Connect-RPC errors use Connect's canonical error envelope and code set.
REST exceptions, such as multipart uploads, use the template error
envelope (`packages/proto/schemas/device-control/v1/shared/errors.proto`):

```json
{ "code": "<canonical_code>", "message": "<human readable>", "details": [...] }
```

Canonical REST codes used today: `invalid_request` (400),
`not_found` (404), `internal` (500). Add to the proto enum when a new
REST-exception failure mode appears.

---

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

See the [capture policy](../concepts/redaction-policy.md#android-workspace-history)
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

`POST /api/v1/recordings/inspect` accepts `device_id`, `lease_token`, and
`handle_id` for a recording retained by Device Control. It returns the owner's
current state plus an optional read-only native process/artifact observation.
The Android ADB strategy checks the exact encoder process and output-path
availability; it does not signal the encoder or read artifact bytes. Inspection
never clears an uncertain stop or replays it. Strategies without native
inspection support return `process_state: "unknown"` with a reason.

`GET /api/v1/devices/discover` performs a bounded DNS-SD browse and returns
every service instance with its transport, endpoint, and TXT-derived identity
keys. A browse failure returns `health: unreachable` and a named `reason`.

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

`POST /api/v1/devices/{id}/pair/complete` accepts the session id and the
owner-entered pairing code, completes the exchange, and stores the resulting
certificate. The code is passed only through the pairing request, then
discarded; it is not logged, audited, serialized in declarations, or returned
in the response. The legacy `POST /api/v1/devices/{id}/pair` route remains
available for non-interactive callers, and the CLI `--pin-stdin` path uses the
two-stage handshake.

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

`GET /api/v1/devices/{id}/events` streams `text/event-stream` state-change
events from the existing local event bus. Each event is emitted as an SSE
`data:` record.

## Domain endpoints — `<domain>`

Each product domain exposes its endpoints under
`POST /vrooli.device_control.v1.<domain>.<Domain>Service/<Method>`
for proto-typed Connect-RPC calls, with REST exceptions (such as
multipart uploads) mounted at explicit REST paths. Document your
domain's endpoints here as you build them — one section per RPC, with
its auth, request/response proto shapes, error codes, and CLI mirror.

---

## Adding a new endpoint

For a new domain, copy the worked vertical slice in the fenced example
above first, then replace it once your real domain is green.

For an endpoint inside an existing domain:

1. Add or extend the `.proto` messages and service in
   `packages/proto/schemas/device-control/v1/<domain>/`, then run
   `make generate`.
2. Implement the generated handler method in
   `handlers/<domain>/connect_handler.go`; keep it thin.
3. Update endpoint metadata in `handlers/<domain>/module.go`.
4. If the endpoint has a CLI mirror, bind it (or list it in `omitted[]`
   with a reason) in `cli/manifest.json` — the single source of truth for
   the CLI surface.
5. Run `make endpoints`; do not edit
   [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) by hand.
6. Update this document and add tests for the touched layers.
7. Add a row to [`internal/SEAMS.md`](../internal/SEAMS.md) if you
   introduced a new interface that production wires once and tests
   substitute.

The CI gate enforces endpoint-manifest freshness and the API↔CLI mapping
contract (every Connect endpoint is bound or omitted in `cli/manifest.json`).

## Cross-references

- [`cli-commands.md`](cli-commands.md) — CLI commands that mirror these endpoints
- [`configuration.md`](configuration.md) — env vars (e.g., `API_PORT`)
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md#proto-as-the-canonical-contract) — proto bridge details
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — handler/service/repository seams
- [`../internal/TESTING.md`](../internal/TESTING.md) — endpoint test patterns
