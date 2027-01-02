# API Endpoints — Book Studio

Human-readable reference for the API. The machine-readable
source of truth is [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) —
doc generators, Postman collection builders, and SDK stubs read it
directly. The CI gate fails if the JSON drifts from the registered
handlers or from the CLI commands it claims to mirror.

Wire shapes for every endpoint live in
`packages/proto/schemas/book-studio/v1/<domain>/<file>.proto`.
Proto-typed calls use generated Connect-RPC handlers and clients.
Tests, handlers, UI clients, and CLI handlers all consume generated
types — no hand-written struct mirror exists to drift.

Connect-RPC errors use Connect's canonical error envelope and code set.
REST exceptions, such as multipart uploads, use the template error
envelope (`packages/proto/schemas/book-studio/v1/shared/errors.proto`):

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
| **CLI** | `book-studio status` |

```bash
curl "http://localhost:${API_PORT}/health"
```

The proto type lives at `packages/proto/schemas/book-studio/v1/shared/health.proto`
and mirrors `api-core/health.Response` field-for-field.

---

## Domain endpoints — `<domain>`

Each product domain exposes its endpoints under
`POST /vrooli.book_studio.v1.<domain>.<Domain>Service/<Method>`
for proto-typed Connect-RPC calls, with REST exceptions (such as
multipart uploads) mounted at explicit REST paths. Document your
domain's endpoints here as you build them — one section per RPC, with
its auth, request/response proto shapes, error codes, and CLI mirror.

The scaffold ships one fully worked CRUD vertical slice as a copyable
reference (see the fenced example below); `template-manager detemplate
<scenario>` removes it once your real domains are green.

<!-- EXAMPLE-DOMAIN:notes START -->
### Example domain — `notes` (removed by `template-manager detemplate`)

The `notes` domain is the canonical worked example. Copy its layering
when adding the first non-trivial mutation in your scenario, then
remove it.

#### `POST /vrooli.book_studio.v1.notes.NotesService/ListNotes`

List notes through the generated Connect-RPC service, newest-first.

| | |
|---|---|
| **Auth** | None (template default; scenarios add auth as needed) |
| **Response** | `ListNotesResponse { notes: Note[] }` (capped at 100 by `notes.Service`) |
| **Errors** | `500 internal` — repository read failure |
| **CLI** | `book-studio notes list` |

```bash
curl -X POST "http://localhost:${API_PORT}/vrooli.book_studio.v1.notes.NotesService/ListNotes" \
  -H 'Content-Type: application/json' \
  -d '{}'
```

UI and CLI code should normally use the generated client instead of
calling this path by hand.

#### `POST /vrooli.book_studio.v1.notes.NotesService/CreateNote`

Create a note through the generated Connect-RPC service.

| | |
|---|---|
| **Auth** | None (template default) |
| **Request** | `CreateNoteRequest { title: string (required), body: string (optional) }` |
| **Response** | `CreateNoteResponse { note: Note }` |
| **Errors** | `invalid_argument` — missing/whitespace-only title<br>`internal` — repository write failure |
| **CLI** | `book-studio notes create --title <title> [--body <body>]` |

```bash
curl -X POST "http://localhost:${API_PORT}/vrooli.book_studio.v1.notes.NotesService/CreateNote" \
  -H 'Content-Type: application/json' \
  -d '{"title":"first","body":"hello"}'
```

Title validation (non-empty after whitespace trim) lives in
`internal/notes/service.go`, **not** the handler. The Connect handler
only translates `notes.ErrInvalidNote` into `invalid_argument`.

#### `POST /vrooli.book_studio.v1.notes.NotesService/GetNote`

Fetch a note by id through the generated Connect-RPC service.

| | |
|---|---|
| **Auth** | None (template default) |
| **Request** | `GetNoteRequest { id: string }` |
| **Response** | `GetNoteResponse { note: Note }` |
| **Errors** | `not_found` — no note with that id<br>`internal` — repository read failure |
| **CLI** | `book-studio notes get <id>` |

```bash
curl -X POST "http://localhost:${API_PORT}/vrooli.book_studio.v1.notes.NotesService/GetNote" \
  -H 'Content-Type: application/json' \
  -d '{"id":"abc123"}'
```

`notes.ErrNoteNotFound` returned by the service is translated into the
typed `not_found` Connect error at the handler edge.

#### `POST /api/v1/notes/{id}/attachments`

Upload opaque file bytes through the documented REST multipart exception.
The response is still proto-typed metadata.

| | |
|---|---|
| **Auth** | None (template default) |
| **Path params** | `id` — note identifier |
| **Request** | `multipart/form-data` with `file` part |
| **Response** | `UploadAttachmentResponse { attachment: Attachment }` |
| **Errors** | `400 invalid_request` — malformed multipart or missing file<br>`404 not_found` — no note with that id<br>`500 internal` — blob or metadata persistence failure |
| **CLI** | `book-studio notes attach <id> --file <path>` |

```bash
curl -X POST "http://localhost:${API_PORT}/api/v1/notes/abc123/attachments" \
  -F file=@./example.png
```

#### `Note` shape

| Field | Type | Notes |
|---|---|---|
| `id` | string (UUID) | Server-generated |
| `title` | string | Required, non-empty after trim |
| `body` | string | Optional |
| `created_at` | `google.protobuf.Timestamp` | Server-set on create |
| `updated_at` | `google.protobuf.Timestamp` | Server-set on create / future update |
| `attachment_keys` | `string[]` | Keys of uploaded note attachments |

Defined in `packages/proto/schemas/book-studio/v1/notes/notes.proto`.
<!-- EXAMPLE-DOMAIN:notes END -->

---

## Proof library endpoints

These local REST endpoints expose the generated proof presentation library (`book_studio.proofs`); the canonical editions remain under the edition store and the proof presentation cache is bounded and regenerable. Like Video Studio, Book Studio mounts no scenario authentication or session endpoint.

### `GET /api/proofs`

List proof summaries from `~/.vrooli/cache/vrooli/book-studio/proofs/index.json`.

| | |
|---|---|
| **Auth** | None (local scenario, matching Video Studio) |
| **Response** | `{ schema_version, generated_at, count, proofs: [ { proof_id, edition_id, title, version, template_id, book_type, page_count, audit_passed, audit_failures, audit_warnings, cover_count, scene_count, spread_count, cover_front, first_cover_style, updated_at } ] }` |
| **Errors** | `503` proof library unavailable |

### `GET /api/proofs/{proof}`

Return the full proof presentation record (`proof.json`) for one 64-hex edition proof id, including audit gates, normalized cover directions, scene provenance and spread previews.

### `GET /api/proofs/{proof}/asset/{asset...}`

Serve a contained proof preview or cover artifact from `<proofs>/<proof>/assets/<asset...>`. The handler validates the proof id and relative path, rejects traversal/symlinks, serves only regular files and returns the extension-derived content type.

## Quality ledger endpoints

All quality routes are open on the local scenario API (no scenario authentication, matching Video Studio); write routes record the local actor as `local`.

A finding is one feedback message: text, verdict, per-aspect ratings, marks on covers, spreads or pages, and attachments, each optional as long as one carries content. The message contract (fields, aliases, derived facets and triage defaults, marks, attachments, review state) is [feedback-api.md](feedback-api.md). Failed writes return the worker's reason after the status text, for example `422 Could not create finding: marks[0].region must stay inside the image`.

- `GET /api/quality/config` — data-driven quality vocabulary and guidance posture definitions.
- `GET /api/quality/snapshots` — production snapshot summaries.
- `GET /api/quality/snapshots/{edition}` — exact `book-studio.production-snapshot.v1` record.
- `GET /api/quality/check/{edition}` — own and shared open findings (feature, shared-entity or linked matches) plus provenance warnings and `pass`/`warn`/`blocked` status.
- `GET /api/quality/causes` — open findings grouped by shared root cause/owner with affected editions.
- `GET /api/quality/compare/{from}/{to}` — structured diff of two exact production snapshots.
- `GET /api/quality/verify/{finding}` — review evidence for a finding's recorded fix edition.
- `GET /api/quality/findings?edition=&facet=&status=&severity=&kind=` — structured findings in the normal form (`facets`, `ratings`, `marks`, `attachments` plus the older `facet`, `rating`, `scope`); `facet=` matches any of a finding's facets.
- `POST /api/quality/findings` — send a feedback message (JSON body up to 128 KiB; operation `book-studio.quality.finding.create` on the edition). See [feedback-api.md](feedback-api.md).
- `GET /api/quality/findings/{finding}` — one finding with history.
- `PATCH /api/quality/findings/{finding}` — update any message or triage field except `edition_id`; `ratings`, `marks`, `attachments` and `facets` replace the whole field (operation `book-studio.quality.finding.update` on the finding). 404 when the finding does not exist.
- `POST /api/quality/attachments?edition={edition}` — upload one `multipart/form-data` `file` part (25 MB limit, 413 above it) for a later message on that edition; returns 201 with `{id, edition_id, name, media_type, size, sha256, created_at}`. The media type is sniffed from the bytes and the name is reduced to a safe base name (operation `book-studio.quality.attachment.create`).
- `GET /api/quality/attachments/{attachment}` — the bytes, with `X-Content-Type-Options: nosniff` and `Content-Security-Policy: sandbox; default-src 'none'`. Images, PDF, plain text, audio and video are `inline`; everything else, and always HTML, SVG and XML, is a download. Supports range requests.
- `DELETE /api/quality/attachments/{attachment}` — 204 when no finding refers to it, 409 when one does (operation `book-studio.quality.attachment.delete`).
- `GET /api/quality/findings/{finding}/propagation` — related editions sharing production features, with matched reasons.
- `GET /api/quality/flags?status=&edition=&finding=` — automatic investigation flags on related editions created from blocker/high findings or revise/reject verdicts; each facet is judged on its own rules and anchors, and a flag records the facets that qualified for that book in `finding_facets`.
- `PATCH /api/quality/flags/{flag}` — update a flag status/note/resolution note (operation `book-studio.quality.flag.update`).
- `GET /api/quality/prompt?posture=&template=&book_type=&edition=&skills=&deviations=&ambition=` — resolved agent guidance prompt for a posture and context, including current review evidence.
- `GET /api/quality/trust` — evidence/open-finding trust summary across production dimensions.
- `POST /api/quality/sync` — rebuild production snapshots, import exact verdicts from the retained edition store and remove attachments no finding has referred to for `attachments.orphan_retention_days` (operation `book-studio.quality.sync`).
- `POST /api/quality/import-verdicts` — import exact operator/critic deliverable verdicts into findings idempotently (operation `book-studio.quality.import_verdicts`).

## Concepts and books endpoints

The full contract (shapes, grouping, cover and review rules) is
[concepts-and-books-api.md](concepts-and-books-api.md). Routes are open on the
local scenario API; writes record the local actor as `local` and log
`book-studio.portfolio.<command>`. Errors return plain text: 400 invalid body,
404 unknown key or item, 415 non-JSON body, 422 rejected by
`config/portfolio.json` or a lifecycle rule.

- `GET /api/portfolio/config` — lifecycle states, channels, analytics source kinds, event kinds, shelf groupings.
- `GET /api/concepts` · `GET /api/concepts/{key}` — concept summaries with counts; one concept with versions and its book.
- `PUT /api/concepts/{key}/preferred-cover` — choose or clear the preferred cover.
- `POST /api/concepts/{key}/complete` · `POST /api/concepts/{key}/reopen` — complete at an exact edition (counts as operator approval for release readiness) or withdraw it.
- `GET /api/books` · `GET /api/books/{key}` · `PATCH /api/books/{key}` — shelf, book detail, lifecycle/category/note.
- `POST|DELETE /api/books/{key}/listings[/{id}]` · `POST|DELETE /api/books/{key}/analytics-sources[/{id}]` — listings and analytics sources.
- `POST /api/books/{key}/events` — append an operator-entered event to the release ledger.

## Adding a new endpoint

For a new domain, copy the worked vertical slice in the fenced example
above first, then replace it once your real domain is green.

For an endpoint inside an existing domain:

1. Add or extend the `.proto` messages and service in
   `packages/proto/schemas/book-studio/v1/<domain>/`, then run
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
