# API Endpoints — Prose Studio

Human-readable reference for the API. The machine-readable
source of truth is [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) —
doc generators, Postman collection builders, and SDK stubs read it
directly. The CI gate fails if the JSON drifts from the registered
handlers or from the CLI commands it claims to mirror.

The declaration, session and document services use generated Connect-RPC types. Studio editing, writing, training and file formats have dedicated HTTP handlers. Check [studio registration](../../api/handlers/studio/module.go) and the operation descriptor for the path, method and response envelope. Clients must handle failure on the actual operation even when health checks pass.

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
| **CLI** | `prose-studio status` |

```bash
curl "http://localhost:${API_PORT}/health"
```

The proto type lives at `packages/proto/schemas/prose-studio/v1/shared/health.proto`
and mirrors `api-core/health.Response` field-for-field.

---

## Studio HTTP operations

| Base | Operations | Implementation |
| --- | --- | --- |
| `/api/v1/studio` | Browse projects, resume intake, update a working copy, resolve notes, save and restore versions | [Desk routes](../../api/handlers/studio/desk.go) |
| `/api/v1/studio` | Request a change, compare selected edits, decide and export | [Editorial routes](../../api/handlers/studio/editorial.go) |
| `/api/v1/models` | Manage writing sets, review imports, prepare jobs and inspect results | [Training guide](../guides/training.md) |
| `/api/v1/formats` | Import, render or inspect document text | [Formats service](../../api/internal/formats) |

## Job readiness HTTP operations

| Endpoint | Purpose | Implementation |
| --- | --- | --- |
| `POST /api/v1/jobs/acceptance` | Run the acceptance criteria for one résumé or cover letter: local AI-text detection plus employment-gap, ATS/HR-style parse, used-fact source verification, one-company materials, and stale-posting checks. Returns each criterion's `pass`/`warn`/`fail`/`skipped` with evidence, `claimSources`, and the detector reading (an uncalibrated prior is advisory `warn`, never blocking). | [Acceptance review](../../api/internal/jobs/acceptance.go) |
| `POST /api/v1/jobs/packet/acceptance` | Run the acceptance criteria over a saved résumé and cover letter paired to the same opening; reject a mismatched pair and return both reports with a combined `verdict`. | [Acceptance review](../../api/internal/jobs/acceptance.go) |

`POST /api/v1/jobs/acceptance` accepts `kind` (`resume` or `cover-letter`) with either a saved `id`
or inline `content`. An optional `openingId` resolves the target company, description, and capture
date; `factIds`/`facts` supply the linked evidence (a fact may carry a `source`); `postedAt` and
`now` accept RFC3339 times for a reproducible run. `POST /api/v1/jobs/packet/acceptance` accepts
`resumeId`, `coverLetterId`, optional `openingId`/`company`/`postedAt`/`now`, and returns `resume`,
`coverLetter`, and a combined `verdict`. See the
[job-material acceptance guide](../guides/job-material-acceptance.md).

Read [write preconditions and recovery](../operations/DESK.md) before automating mutations. A current generation controls concurrency. An idempotency key identifies a particular command payload. The generation and key have different purposes.

## Adding a new endpoint

For an endpoint inside an existing domain:

1. Add or extend the `.proto` messages and service in
   `packages/proto/schemas/prose-studio/v1/<domain>/`, then run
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

### `ProseStudioService.ExportBookSource`

Read-only export of a durable document as `manuscript-source/v1`. The request
contains the document `id`; the response contains typed source, brief, and
ordered authored front matter, chapter, and back matter text. AI-generated
source is revalidated from canonical stored section and part text and durable
generation provenance at export; missing, stale, reordered, lexically
unsupported, or quality-rule-violating source fails closed. Caller-authored
non-AI source does not need chunk-generation records. The CLI mirror is
`prose-studio prose document-export-book-source --id <id>`.

- [`cli-commands.md`](cli-commands.md) — CLI commands that mirror these endpoints
- [`configuration.md`](configuration.md) — env vars (e.g., `API_PORT`)
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md#proto-as-the-canonical-contract) — proto bridge details
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — handler/service/repository seams
- [`../internal/TESTING.md`](../internal/TESTING.md) — endpoint test patterns
