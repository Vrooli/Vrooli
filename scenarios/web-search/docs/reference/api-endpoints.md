# API Endpoints — Web Search

Human-readable reference for the API. The machine-readable
source of truth is [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) —
doc generators, Postman collection builders, and SDK stubs read it
directly. The CI gate fails if the JSON drifts from the registered
handlers or from the CLI commands it claims to mirror.

> **Current status (2026-09-06):** Product endpoints are registered for
> livesearch, findings, research, federation, and health. The generated
> endpoint manifest is authoritative; this document supplies operator
> context and known validation limits.

## Current Surface

These are the endpoints the four product domains will expose. Exact
proto message shapes are authored when each domain lands; the table is
the high-level contract derived from `PRD.md`. All proto-typed calls use
generated Connect-RPC procedures under
`/vrooli.web_search.v1.<domain>.<Service>/<Method>`.

| Domain | Planned RPC / endpoint | Purpose | Requirements |
|---|---|---|---|
| livesearch | `LiveSearchService/Search` | L0 live web search — query SearXNG, normalize to `SearchHit`, served via cache + budget governor. Backs the `web-search.live` provider. | OT-P0-001, OT-P0-007 |
| livesearch | `LiveSearchService/SearchBound` | Owner-only search on a specific Integration Hub connection. Uses the live budget and skips the shared cache. | [Connection setup](configuration.md#search-with-an-owner-connection) |
| livesearch | `LiveSearchService/Synthesize` | L1 optional cited snippet synthesis over returned snippets; additive, abstains on conflict, never blocks raw hits. | OT-P0-002 |
| findings | `FindingsService/SearchFindings` | Semantic search of the learnings corpus (active + disputed, excludes superseded). Backs the `web-search.learnings` provider. | OT-P0-005 |
| findings | `FindingsService/ListFindings` / `GetFinding` | Browse/read findings with citations, confidence, age, status. | OT-P0-005, OT-P0-006 |
| findings | `FindingsService/AddFinding` | Manual operator-authored finding + citation. | OT-P0-006 |
| findings | `FindingsService/EditFinding` / `SupersedeFinding` / `FlagFinding` / `PruneFinding` | Mutate finding lifecycle (never hard-delete; supersede/archive only; every mutation audited). | OT-P0-006, OT-P1-005 |
| research | `ResearchService/StartRun` | Start an L2 (fetch+synthesize) or L3 (agent-manager iterative) research run; emits a cited brief. | OT-P1-001, OT-P1-002 |
| research | `ResearchService/GetRunStatus` | Poll long-running research run state (planning → gather → synthesize → distill → reconcile → done/failed). | OT-P1-002, OT-P1-003 |
| research | `ResearchService/ListDisputes` / `ResolveDispute` | Dispute review queue: list flagged contradictions; resolve / re-research / dismiss (explicit, audited — never silent). | OT-P1-005, OT-P1-007 |
| federation | livesearch + findings Search procedures (above) are the provider-facing endpoints; self-registration runs at boot from `.vrooli/search.json`. Mutating verbs (reindex / config / query-overrides) are gated by the search-hub control token. | OT-P0-003, OT-P0-004 |
| curation *(P2)* | TBD | Usage telemetry, classifier auto-routing, GC. Deferred. | OT-P2-001..003 |

The real surface (paths, request/response messages, error codes) is
generated and pinned in [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json)
when each domain's proto and handlers are implemented.

Wire shapes for every endpoint live in
`packages/proto/schemas/web-search/v1/<domain>/<file>.proto`.
Proto-typed calls use generated Connect-RPC handlers and clients.
Tests, handlers, UI clients, and CLI handlers all consume generated
types — no hand-written struct mirror exists to drift.

Connect-RPC errors use Connect's canonical error envelope and code set.
REST exceptions, such as multipart uploads, use the template error
envelope (`packages/proto/schemas/web-search/v1/errors/errors.proto`):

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
| **CLI** | `web-search status` |

```bash
curl "http://localhost:${API_PORT}/health"
```

The proto type lives at `packages/proto/schemas/web-search/v1/health/health.proto`
and mirrors `api-core/health.Response` field-for-field.

---

## Notes (CRUD reference)

The `notes` domain is the canonical worked example. Copy its layering
when adding the first non-trivial mutation in your scenario.

### `POST /vrooli.web_search.v1.notes.NotesService/ListNotes`

List notes through the generated Connect-RPC service, newest-first.

| | |
|---|---|
| **Auth** | None (template default; scenarios add auth as needed) |
| **Response** | `ListNotesResponse { notes: Note[] }` (capped at 100 by `notes.Service`) |
| **Errors** | `500 internal` — repository read failure |
| **CLI** | `web-search notes list` |

```bash
curl -X POST "http://localhost:${API_PORT}/vrooli.web_search.v1.notes.NotesService/ListNotes" \
  -H 'Content-Type: application/json' \
  -d '{}'
```

UI and CLI code should normally use the generated client instead of
calling this path by hand.

### `POST /vrooli.web_search.v1.notes.NotesService/CreateNote`

Create a note through the generated Connect-RPC service.

| | |
|---|---|
| **Auth** | None (template default) |
| **Request** | `CreateNoteRequest { title: string (required), body: string (optional) }` |
| **Response** | `CreateNoteResponse { note: Note }` |
| **Errors** | `invalid_argument` — missing/whitespace-only title<br>`internal` — repository write failure |
| **CLI** | `web-search notes create --title <title> [--body <body>]` |

```bash
curl -X POST "http://localhost:${API_PORT}/vrooli.web_search.v1.notes.NotesService/CreateNote" \
  -H 'Content-Type: application/json' \
  -d '{"title":"first","body":"hello"}'
```

Title validation (non-empty after whitespace trim) lives in
`internal/notes/service.go`, **not** the handler. The Connect handler
only translates `notes.ErrInvalidNote` into `invalid_argument`.

### `POST /vrooli.web_search.v1.notes.NotesService/GetNote`

Fetch a note by id through the generated Connect-RPC service.

| | |
|---|---|
| **Auth** | None (template default) |
| **Request** | `GetNoteRequest { id: string }` |
| **Response** | `GetNoteResponse { note: Note }` |
| **Errors** | `not_found` — no note with that id<br>`internal` — repository read failure |
| **CLI** | `web-search notes get <id>` |

```bash
curl -X POST "http://localhost:${API_PORT}/vrooli.web_search.v1.notes.NotesService/GetNote" \
  -H 'Content-Type: application/json' \
  -d '{"id":"abc123"}'
```

`notes.ErrNoteNotFound` returned by the service is translated into the
typed `not_found` Connect error at the handler edge.

### `POST /api/v1/notes/{id}/attachments`

Upload opaque file bytes through the documented REST multipart exception.
The response is still proto-typed metadata.

| | |
|---|---|
| **Auth** | None (template default) |
| **Path params** | `id` — note identifier |
| **Request** | `multipart/form-data` with `file` part |
| **Response** | `UploadAttachmentResponse { attachment: Attachment }` |
| **Errors** | `400 invalid_request` — malformed multipart or missing file<br>`404 not_found` — no note with that id<br>`500 internal` — blob or metadata persistence failure |
| **CLI** | `web-search notes attach <id> --file <path>` |

```bash
curl -X POST "http://localhost:${API_PORT}/api/v1/notes/abc123/attachments" \
  -F file=@./example.png
```

### `Note` shape

| Field | Type | Notes |
|---|---|---|
| `id` | string (UUID) | Server-generated |
| `title` | string | Required, non-empty after trim |
| `body` | string | Optional |
| `created_at` | `google.protobuf.Timestamp` | Server-set on create |
| `updated_at` | `google.protobuf.Timestamp` | Server-set on create / future update |
| `attachment_keys` | `string[]` | Keys of uploaded note attachments |

Defined in `packages/proto/schemas/web-search/v1/notes/notes.proto`.

---

## Adding a new endpoint

For a new domain, copy the notes vertical slice first, then replace it
once your real domain is green.

For an endpoint inside an existing domain:

1. Add or extend the `.proto` messages and service in
   `packages/proto/schemas/web-search/v1/<domain>/`, then run
   `make generate`.
2. Implement the generated handler method in
   `handlers/<domain>/connect_handler.go`; keep it thin.
3. Update endpoint metadata in `handlers/<domain>/module.go`.
4. If the endpoint has a CLI mirror, update
   `api/cmd/gen-endpoints/cli_commands_seed.json`.
5. Run `make endpoints`; do not edit
   [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) by hand.
6. Update this document and add tests for the touched layers.
7. Add a row to [`internal/SEAMS.md`](../internal/SEAMS.md) if you
   introduced a new interface that production wires once and tests
   substitute.

The CI gate enforces endpoint-manifest freshness and command-seed
consistency.

## Cross-references

- [`cli-commands.md`](cli-commands.md) — CLI commands that mirror these endpoints
- [`configuration.md`](configuration.md) — env vars (e.g., `API_PORT`)
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md#proto-as-the-canonical-contract) — proto bridge details
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — handler/service/repository seams
- [`../internal/TESTING.md`](../internal/TESTING.md) — endpoint test patterns
