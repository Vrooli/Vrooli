# API Endpoints — Scenario to Plugin

Human-readable reference for the API. The machine-readable
source of truth is [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) —
doc generators, Postman collection builders, and SDK stubs read it
directly. The CI gate fails if the JSON drifts from the registered
handlers or from the CLI commands it claims to mirror.

Wire shapes for every endpoint live in
`packages/proto/schemas/scenario-to-plugin/v1/<domain>/<file>.proto`.
Proto-typed calls use generated Connect-RPC handlers and clients.
Tests, handlers, UI clients, and CLI handlers all consume generated
types — no hand-written struct mirror exists to drift.

Connect-RPC errors use Connect's canonical error envelope and code set.
REST exceptions, such as multipart uploads, use the template error
envelope (`packages/proto/schemas/scenario-to-plugin/v1/shared/errors.proto`):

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
| **CLI** | `scenario-to-plugin status` |

```bash
curl "http://localhost:${API_PORT}/health"
```

The proto type lives at `packages/proto/schemas/scenario-to-plugin/v1/shared/health.proto`
and mirrors `api-core/health.Response` field-for-field.

---

## Domain endpoints

The domain tables include planned operations. The package publication routes below are implemented HTTP projections.
> Regenerate it from the proto once the first domain ships.

Each product domain exposes its endpoints under
`POST /vrooli.scenario_to_plugin.v1.<domain>.<Domain>Service/<Method>`
for proto-typed Connect-RPC calls, with REST exceptions (such as
multipart uploads) mounted at explicit REST paths.

Errors use standard Connect codes. Two conventions are specific to this
scenario and are load-bearing:

- **`failed_precondition` means a gate is closed.** It is the response
  for every ordering refusal — signing before conformance, publishing
  before a release decision. The message names the closed gate and the
  remedy. It is never a generic error.
- **A refusal is a successful response, not a fault.** Callers must not
  treat `failed_precondition` as a transport problem to retry.

### `declaration` — `DeclarationService`

| Method | Purpose | Notes |
|---|---|---|
| `GetDeclaration` | Resolve and return a scenario's plugin declaration snapshot. | `not_found` when the scenario declares nothing. `invalid_argument` when the declaration fails schema validation. |
| `ListReadiness` | Fleet publish-readiness for every scenario. | Returns each prerequisite with its state and marks the first blocking one. Backs the readiness board. |
| `GetReadiness` | Publish-readiness for one scenario. | Names the blocking prerequisite explicitly; never a bare boolean. |

### `composition` — `CompositionService`

| Method | Purpose | Notes |
|---|---|---|
| `BuildPackage` | Compose an Agent Plugins tree for a scenario at a source commit. | `failed_precondition` when readiness reports a blocking prerequisite. A failed build is terminal; retry produces a new package. |
| `GetPackage` | One package with its gate-ladder position. | The primary read for "why can't I publish this". |
| `ListPackages` | Packages filtered by scenario, state, or commit. | |
| `ListComponents` | Per-component status for one package. | Components validate independently; one invalid component does not mark others invalid. |
| `GetArtifact` (REST) | `GET /api/v1/packages/{id}/artifact` | REST exception for opaque bytes, mirroring the example domain's attachment path. Metadata stays proto-typed. |

### `conformance` — `ConformanceService`

| Method | Purpose | Notes |
|---|---|---|
| `RunCheck` | Run every conformance rule against a composed package. | All rules run even after the first failure, so one call returns the complete finding list. |
| `GetRun` | One conformance run with its findings. | |
| `ListFindings` | Findings filtered by rule, severity, or file. | Each finding carries file, offset, and rule id — never skill body content. |
| `GetDriftDetail` | Drift outcome plus the pinned `cli-manifest` revision. | The revision is what distinguishes a skill regression from a CLI change. |
| `GetHistory` | Recent persisted checks for one package (bounded to the newest 50). | Read-only; returns package/digest, checked manifest revision, complete vs unavailable, pass/fail, and redacted findings. Unavailable has no pass bit and is not a drift failure. |

### `attestation` — `AttestationService`

| Method | Purpose | Notes |
|---|---|---|
| `RunAttestation` | Scan, redaction-check, sign, and attach provenance and SBOM. | `failed_precondition` when the conformance record is absent or failing. Non-resumable: a failure restarts from scan. |
| `GetAttestation` | Signature, provenance, and SBOM references for a package. | References only; bytes are fetched from the capture store. |
| `VerifyAttestation` | Re-verify a signature and provenance against the recorded digest. | Read-only. Safe to call on published versions. |

### `rehearsal` — `RehearsalService`

| Method | Purpose | Notes |
|---|---|---|
| `StartRehearsal` | Provision a sandbox, install twice, exercise documented commands. | Long-running. `failed_precondition` unless the package is `attested`. |
| `GetRehearsal` | Journey manifest, gate dispositions, per-command results. | |
| `CancelRehearsal` | Cancel a running rehearsal. | Teardown is guaranteed. Result is `unavailable`, never `failed` — the package was not judged. |
| `StreamRehearsal` | Server-stream progress events. | Redacted at capture time. |

### `distribution` — `DistributionService`

Provision the declared read-only `scenario-to-plugin-deployment-reader` service identity through Scenario Authenticator. Configure `DEPLOYMENT_MANAGER_API_BASE` and map each scenario to its actual Deployment Manager profile ID in `PLUGIN_DEPLOYMENT_PROFILES` (a JSON object keyed by scenario). Missing mappings refuse publication before the gate call.

Preview setup with `scenario-authenticator service-principals sync --only scenario-to-plugin-deployment-reader`. This scope requires a password-authenticated administrator under the current issuance policy. The builder checks the credential authority on the next request after issuance. No builder restart is required.

| Method | Purpose | Result |
|---|---|---|
| `Publish` | Push a managed, attested package to the configured OCI registry | Requires a passing decision matching the package profile and source revision. Confirms the retrieved digest and evidence. |
| `Revoke` | Enumerate recorded registry channels for manual removal | Returns `complete=false` and `withdrawn=false` per channel. The registry and local publication history stay unchanged. Missing history storage returns unavailable. |

#### Package publication over HTTP

Deployment Manager uses the same API authentication as the other package routes.
Both operations require durable history. The package ID is the 16 lowercase hex
characters returned by composition.

`POST /api/v1/package/{id}/publication` checks the approved target before contacting
the release gate. Send all six fields. The requested `profile_id` must match the entry
for this scenario in `PLUGIN_DEPLOYMENT_PROFILES`. A different profile for the same
scenario is refused before any release decision is requested. The coordinate must exactly match the
manifest URL derived from `PLUGIN_REGISTRY` and the OCI tag.

```json
{
  "profile_id": "profile-1",
  "scenario": "hello-plugin",
  "source_revision": "a123456789abcdef0123456789abcdef01234567",
  "digest": "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
  "channel": "stable",
  "coordinate": "https://registry.example/v2/team/plugins/manifests/stable"
}
```

The same Publish operation handles this route and `POST /api/v1/publish`.
A 200 can include a refusal. Require `published: true` and check the returned
digest and coordinate. The registry must accept same-origin blob uploads.
Redirects and off-origin upload locations are rejected.

`GET /api/v1/package/{id}/publication?channel=stable` returns the five saved
fields above (excluding the request-only `profile_id`) plus `package_id` and boolean `listed`. Each call reads the configured
registry. A positive observation requires one plugin layer with the saved archive
digest and matching package ID, scenario, revision and channel annotations.
Missing tags, replaced tags and legacy manifests without those annotations
return `listed: false`. This checks manifest identity only. It does not download
the archive or reverify attestations.

Invalid inputs return 400. Missing publication history for the channel returns
404, local identity or destination conflicts return 409, and registry read
failures return 502. Missing configuration or unavailable history storage can
return 503. Treat these errors as unavailable evidence.

---

## Adding a new endpoint

For a new domain, copy the worked vertical slice in the fenced example
above first, then replace it once your real domain is green.

For an endpoint inside an existing domain:

1. Add or extend the `.proto` messages and service in
   `packages/proto/schemas/scenario-to-plugin/v1/<domain>/`, then run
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
