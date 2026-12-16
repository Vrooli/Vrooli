# API Endpoints — Content Desk

Human-readable reference for the API. The machine-readable
source of truth is [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) —
doc generators, Postman collection builders, and SDK stubs read it
directly. The CI gate fails if the JSON drifts from the registered
handlers or from the CLI commands it claims to mirror.

Wire shapes for every endpoint live in
`packages/proto/schemas/content-desk/v1/<domain>/<file>.proto`.
Proto-typed calls use generated Connect-RPC handlers and clients.
Tests, handlers, UI clients, and CLI handlers all consume generated
types — no hand-written struct mirror exists to drift.

Connect-RPC errors use Connect's canonical error envelope and code set.
REST exceptions, such as multipart uploads, use the template error
envelope (`packages/proto/schemas/content-desk/v1/shared/errors.proto`):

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
| **CLI** | `content-desk status` |

```bash
curl "http://localhost:${API_PORT}/health"
```

The proto type lives at `packages/proto/schemas/content-desk/v1/shared/health.proto`
and mirrors `api-core/health.Response` field-for-field.

---

## Domain endpoints — `<domain>`

Each product domain exposes its endpoints under
`POST /vrooli.content_desk.v1.<domain>.<Domain>Service/<Method>`
for proto-typed Connect-RPC calls, with REST exceptions (such as
multipart uploads) mounted at explicit REST paths. Document your
domain's endpoints here as you build them — one section per RPC, with
its auth, request/response proto shapes, error codes, and CLI mirror.

The scaffold ships one fully worked CRUD vertical slice as a copyable
reference (see the fenced example below); `template-manager detemplate
<scenario>` removes it once your real domains are green.

---

## Outreach (read-only control-plane projection)

All outreach endpoints are Connect-RPC `POST` calls under
`vrooli.content_desk.v1.outreach.OutreachService`. They read the scenario-owned
outreach registry/SQLite store (`scenarios/content-desk/outreach/`) and never
approve, send, contact or publish. Vrooli Mail and Notification Hub remain the
approval and send boundary.

| RPC | CLI mirror | Purpose |
|---|---|---|
| `GetOutreachOverview` | `content-desk outreach summary` | Cross-campaign counts: campaigns, leads and qualification, prepared/submitted/approved packets, delivery mirror, experiments, proof assets, rules register summary, next actions. |
| `ListOutreachCampaigns` | `content-desk outreach campaigns` | Campaign summaries with evidence-ledger counts, required gates, sequences and offer state. |
| `GetOutreachCampaign` | `content-desk outreach campaign <id>` | One campaign with its leads and per-gate evidence status. |
| `ListOutreachLeads` | `content-desk outreach leads [--campaign] [--qualification]` | Leads filtered by campaign and `qualified`/`held`/`failed`. |
| `ListOutreachPackets` | `content-desk outreach packets [--campaign] [--lead] [--state]` | Approval-gated packets mirrored from the operational store. |
| `ListOutreachProofAssets` | `content-desk outreach proof [--campaign]` | Deduplicated prepared proof assets; publication is not implied. |
| `ListOutreachExperiments` | `content-desk outreach experiments [--campaign]` | Experiments with arms and assignment counts. |

Wire contract: `packages/proto/schemas/content-desk/v1/outreach/outreach.proto`.
UI view: `/outreach` (`ui/src/pages/OutreachPage.tsx`). The API opens
`outreach/outreach.db` read-only; it owns no new API-database tables and no
write actions. Operational writes remain in `scripts/outreach.py`.

---

## Adding a new endpoint

For a new domain, copy the worked vertical slice in the fenced example
above first, then replace it once your real domain is green.

For an endpoint inside an existing domain:

1. Add or extend the `.proto` messages and service in
   `packages/proto/schemas/content-desk/v1/<domain>/`, then run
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
