# API Endpoints — Scenario to Android

Human-readable reference for the API. The machine-readable
source of truth is [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) —
doc generators, Postman collection builders, and SDK stubs read it
directly. The CI gate fails if the JSON drifts from the registered
handlers or from the CLI commands it claims to mirror.

Wire shapes for every endpoint live in
`packages/proto/schemas/scenario-to-android/v1/<domain>/<file>.proto`.
Proto-typed calls use generated Connect-RPC handlers and clients.
Tests, handlers, UI clients, and CLI handlers all consume generated
types — no hand-written struct mirror exists to drift.

Connect-RPC errors use Connect's canonical error envelope and code set.
REST exceptions, such as multipart uploads, use the template error
envelope (`packages/proto/schemas/scenario-to-android/v1/shared/errors.proto`):

```json
{ "code": "<canonical_code>", "message": "<human readable>", "details": [...] }
```

Canonical REST codes used today: `invalid_request` (400),
`not_found` (404), `internal` (500). Add to the proto enum when a new
REST-exception failure mode appears.

---

## Current API surface

This route table is generated from [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json), which `make endpoints` builds from registered handler modules and validates against the CLI manifest. After changing route owners, run `make endpoint-docs`; `make endpoint-docs-check` verifies the committed table.

<!-- BEGIN GENERATED ENDPOINT TABLE -->
| Method | Path | Summary | Transport |
|---|---|---|---|
| `GET` | `/api/v1/capabilities/describe` | Describe declared scenario dependencies and their current recovery actions. | REST · ops_probe |
| `GET` | `/api/v1/android/artifacts/apk` | Fetch verified APK bytes by immutable artifact ref | REST · ops_probe |
| `GET` | `/api/v1/android/artifacts/metadata` | Resolve immutable Android artifact metadata | REST · ops_probe |
| `GET` | `/api/v1/android/artifacts` | List recent path-free Android artifact candidates | REST · ops_probe |
| `POST` | `/api/v1/android/build` | Build a debug APK and AAB from a scenario web bundle | REST · ops_probe |
| `GET` | `/api/v1/android/conformance-plan` | Show the generated-app Android conformance contract | REST · ops_probe |
| `GET` | `/api/v1/android/distribution` | Show independent Android distribution channels | REST · ops_probe |
| `POST` | `/api/v1/android/generate` | Render a generated Android project without building artifacts | REST · ops_probe |
| `POST` | `/api/v1/android/matrices` | Create an Android validation matrix from a producer-owned immutable artifact ref | REST · ops_probe |
| `GET` | `/api/v1/android/readiness` | Show Google Android release readiness rungs | REST · ops_probe |
| `POST` | `/api/v1/android/signing/provision` | Generate and store the Android upload key through secrets-manager | REST · ops_probe |
| `GET` | `/api/v1/android/targets` | Probe local and device-control Android targets | REST · ops_probe |
| `GET` | `/health` | Service health check | REST · ops_probe |
<!-- END GENERATED ENDPOINT TABLE -->

The health probe returns 200 with an unhealthy status when a dependency fails. The Android build operation accepts JSON with `source_ref` and optional `package_name`, `app_name`, `version_name`, `version_code`, and `target_sdk`; it returns an immutable artifact descriptor with APK checksum and AAB metadata. Build endpoints never accept or create release signing material.

## Adding a new endpoint

For a new domain, add its proto service and generated handler, then
register the module's endpoint metadata and regenerate the route table.

For an endpoint inside an existing domain:

1. Add or extend the `.proto` messages and service in
   `packages/proto/schemas/scenario-to-android/v1/<domain>/`, then run
   `make generate`.
2. Implement the generated handler method in
   `handlers/<domain>/connect_handler.go`; keep it thin.
3. Update endpoint metadata in `handlers/<domain>/module.go`.
4. If the endpoint has a CLI mirror, bind it (or list it in `omitted[]`
   with a reason) in `cli/manifest.json` — the single source of truth for
   the CLI surface.
5. Run `make endpoints`; do not edit
   [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) by hand.
6. Regenerate this table with `make endpoint-docs`, verify it with
   `make endpoint-docs-check`, and add tests for the touched layers.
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
