# API Endpoints — Vrooli Bridge

Human-readable reference for the API. The machine-readable
source of truth is [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) —
doc generators, Postman collection builders, and SDK stubs read it
directly. The CI gate fails if the JSON drifts from the registered
handlers or from the CLI commands it claims to mirror.

Wire shapes for every endpoint live in
`packages/proto/schemas/vrooli-bridge/v1/<domain>/<file>.proto`.
Proto-typed calls use generated Connect-RPC handlers and clients.
Tests, handlers, UI clients, and CLI handlers all consume generated
types — no hand-written struct mirror exists to drift.

Connect-RPC errors use Connect's canonical error envelope and code set.
REST exceptions, such as multipart uploads, use the template error
envelope (`packages/proto/schemas/vrooli-bridge/v1/errors/errors.proto`):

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
| **Errors** | None — always returns 200 with `status: "unhealthy"` if a dependency fails |
| **CLI** | `vrooli-bridge status` |

```bash
curl "http://localhost:${API_PORT}/health"
```

The proto type lives at `packages/proto/schemas/vrooli-bridge/v1/health/health.proto`
and mirrors `api-core/health.Response` field-for-field.

---

## Domain endpoints — `<domain>`

Each product domain exposes its endpoints under
`POST /vrooli.vrooli_bridge.v1.<domain>.<Domain>Service/<Method>`
for proto-typed Connect-RPC calls, with REST exceptions (such as
multipart uploads) mounted at explicit REST paths. Document your
domain's endpoints here as you build them — one section per RPC, with
its auth, request/response proto shapes, error codes, and CLI mirror.

The scaffold ships one fully worked CRUD vertical slice as a copyable
reference (see the fenced example below); `vrooli scenario detemplate
<scenario>` removes it once your real domains are green.

---

## Limits of a node, and asking for more

`vrooli.vrooli_bridge.v1.access.AccessService`

| Call | Who | What |
|---|---|---|
| `AskForMore` | everybody known to Bridge, agents too | Asks a person at a node to lift the limit they set there. Refused with a sentence when that is not what is in the way. Asking again gives the same open question; after a no it waits a day. |
| `GetAsk`, `ListAsks` | the same | Waiting, allowed, refused or expired, whether it arrived, and who answered. |
| `ListReceivedAsks` | on the asked computer | What others ask of it, its limit, who set it, and whether it can be read. |
| `AnswerReceivedAsk` | a verified person on the asked computer | Refused for an agent, and for any call that came through Bridge. |
| `SetLimit` | the same | The most that the first computer may do here: `look-only`, `operate`, or `full-control` for no limit. Counts at once. |
| `ReportAnswer` | the node's agent | Brings the answer home. |

## Folders

`/vrooli.vrooli_bridge.v1.artifacts.ArtifactsService/<Method>`, for the owner
and for apps acting for the owner.

| Method | Does |
|---|---|
| `SendFolder`, `ReturnFolder` | Start a transfer. The same `idempotency_key` returns the first one |
| `StartFolderReturn`, `ChangeFolderReturn` | Act on a return that was prepared with `leave_at` |
| `GetFolderTransfer`, `ListFolderTransfers` | State, reason, progress and digest. `sent` [can carry a reason](../concepts/FLOWS.md#folder-transfer) |
| `CancelFolderTransfer` | Stop one. What arrived only in part is removed; a folder that is in its place stays, and the state says so |
| `RemoveSentFolder` | Remove from the node the folder a send made in its files folder, also when the send was cancelled as it arrived. `stays_because` says why it was left |
| `CheckFolderPlaces` | Whether files of a size fit here and on a standby node |

Nodes move the pieces under `/api/v1/channel/folders/`, with their own
signature. Another node's transfer does not exist for them.

## Roster live changes

`POST /vrooli.live_change.v1.ChangeFeedService/WatchChanges` watches the same
owner-visible roster returned by `ListNodes`.

| | |
|---|---|
| **Auth** | Same owner gate as `ListNodes` (`RequireOwner`) re-checked on every read. |
| **Request** | `WatchChangesRequest { after: string }` — only the caller's last opaque cursor. |
| **Response** | `WatchChangesResponse { cursor: string }` — opaque `ScopedCursor` for the roster dataset; `Cache-Control: no-store`. |
| **Wakes on** | Stable node identity/name/OS/arch/revision/endpoint/deployment changes, capability or capability-inventory changes, scope/own-limit permission changes, enrollment-generation changes, revocation, and stable live readiness booleans (online/status, HeartbeatFresh independently of online, ChannelHeld, ProtocolCompatible, Dispatchable). |
| **Ignores** | Heartbeat, probe, and update timestamps; derived ages; record ordering; secret material; and per-node older-self lookups (normal `ListNodes` derives those after enrollment/revocation changes). |
| **Errors** | Unauthenticated when no owner identity is present; Unavailable on internal read failure; Canceled/DeadlineExceeded on request cancellation; InvalidArgument for an overlong `after`. |

The stream returns immediately when `after` is empty or differs from the
current cursor. When `after` matches, the shared `livechange` handler holds for
at most eight seconds, re-reading roughly every 400 ms, and returns the changed
cursor or the same cursor at timeout. Clients then re-read `ListNodes`. Bridge
adds no store, migration, probe, publication, anonymous route, or extra watcher
loop.

## Readings

`/vrooli.vrooli_bridge.v1.readings.ReadingsService/ListReadings` returns the last
hour of each joined machine, or only the newest reading with `latest_only`. What counts
as current is in [DOMAINS.md](../concepts/DOMAINS.md#readings).

## Adding a new endpoint

For a new domain, copy the worked vertical slice in the fenced example
above first, then replace it once your real domain is green.

For an endpoint inside an existing domain:

1. Add or extend the `.proto` messages and service in
   `packages/proto/schemas/vrooli-bridge/v1/<domain>/`, then run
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
