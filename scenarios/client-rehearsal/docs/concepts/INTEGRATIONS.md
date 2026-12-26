# Integrations — Client Workflow Rehearsal

## Purpose Of This Document

This is the canonical contract for declared dependencies, simulated services, and planned owner integrations. Ordinary local rehearsal stays in-process. Task-scoped and native-engine capabilities have stricter Workspace Sandbox requirements and remain bounded by the verification gaps listed here.

## Dependency Inventory

| Dependency | Type | Required? | Used By | Contract | Failure Behavior |
|---|---|---|---|---|---|
| SQLite | Embedded storage | Yes | API persistence | Opened through `api-core/database` for `client-rehearsal`. | API startup fails if database setup or schema initialization fails. |
| Workspace Sandbox | Vrooli scenario API | Optional for ordinary local simulation; required for task-scoped and native n8n runs | Task ownership, task-scoped companion profiles, and native execution network | Declared optional with `try_start` in `.vrooli/service.json`. Configure `CLIENT_REHEARSAL_WORKSPACE_SANDBOX_URL` with a loopback HTTP URL; without it, native mode attempts scenario discovery. | Local simulation remains available. Task-scoped runs require the configured client. If native-mode discovery fails, native execution is disabled and ordinary simulation remains available. |
| `vrooli` CLI | Local host command | Only when native n8n mode is enabled | Owner-mediated n8n lifecycle and execution | Native mode checks for the executable on `PATH`; it is not a declared always-on resource. | Native mode fails to initialize if the CLI is missing. |

## Vrooli Resources

No resource is declared in `.vrooli/service.json`. The n8n runtime remains behind an owner-mediated, opt-in path; do not infer that it is installed or ready from the simulator's capabilities. A resource declaration requires an implemented lifecycle and isolation contract.

## Scenario Dependencies

| Scenario | Status | Reason | Contract |
|---|---|---|---|
| `workspace-sandbox` | Optional; `try_start` | Owns task directories and owner attribution for native task-scoped rehearsals. | The API mints the logical task ID. Workspace Sandbox resolves the task scope. Ordinary in-process simulator runs do not require Sandbox. |

## Third-Party Services

No third-party service is contacted by the ordinary simulator or its companion routes. Synthetic companions serve fixed fixtures and do not forward requests upstream. Imported OpenAPI descriptions and recorded exchanges are data sources for bounded synthetic routes, not permission to contact the described provider.

### Planned owner integrations

| Capability | Owner | Contract required before activation |
|---|---|---|
| Managed n8n engine | Resource owner | Managed lifecycle; secret-free typed import/trigger/evidence broker; per-task synthetic credential objects; short-lived API-key provisioning, expiry, revocation, and redaction; deny-by-default execution egress; license boundary preserved. |
| Simulator bridge | Rehearsal and resource/sandbox owners | Route exact documented service hosts to description-driven simulator; no fallback forwarding; test pinned-image HTTP, TLS, aliases, redirects, and external DNS denial. |
| Built-in app nodes | Rehearsal and resource owner | Prove Gmail, Sheets, and CRM node behavior with synthetic executable credentials and task-scoped routing. HTTP Request coverage is insufficient. |
| Native protocol nodes | Rehearsal and resource/sandbox owners | Provide a protocol-aware virtual service (for example, Postgres) or return an explicit fail-closed unsupported result. HTTP routing is insufficient. |
| Engagement-scoped companion services | Workspace Sandbox | Typed declaration, lifecycle, teardown, service isolation, and deny-by-default external egress. |

Do not declare an unverified resource dependency in `.vrooli/service.json`. Do not start or pull a container until host admission and the lifecycle/network isolation path are proven.

The owner must not return an n8n API key in `Start` or CLI/control-plane JSON. n8n documents API-key creation through Settings with an explicit expiration and the `X-N8N-API-KEY` header; a public REST key-minting operation is not established. The pinned self-hosted runtime needs a verified owner-controlled bootstrap path before the typed broker is available. Manual, webhook, scheduled, polling, chat, subworkflow, and error-trigger execution each need native-runtime proof with sanitized execution evidence. The local graph simulator and its HTTP test handler do not provide this proof.

## Failure Modes

| Dependency | Failure Signal | Expected Behavior | Tests or Evidence |
|---|---|---|---|
| Workspace Sandbox | URL unset/invalid, discovery failure, or API request rejected | Task-scoped setup fails closed without a valid loopback API. If native-mode discovery fails at startup, native execution is disabled and ordinary simulation remains available. | `api/internal/rehearsals/workspace_sandbox_client_test.go`; `api/internal/rehearsals/native_execution_compatibility_test.go` |
| n8n owner runtime | Missing owner CLI, unsupported trigger, or unavailable typed broker | Native mode stays unavailable or rejects unsupported execution; the local simulator does not certify native workflow behavior. | Native execution compatibility tests; full native runtime and trigger matrix remain unverified. |
| Companion synthetic API | No exact route/operation fixture or response exceeds the configured bound | Return a bounded not-found/unsupported error; do not forward to an external provider. | `api/internal/rehearsals/virtualapi_native_service_test.go`; `api/internal/rehearsals/simulator_test.go` |

Workflow import is capped at 512 KiB. The simulator streams and discards HTTP request bodies up to 16 MiB without storing payload bytes; larger requests are rejected before fixture matching. This proves bounded large-request handling only: larger workflow exports and end-to-end/native large-payload replay remain open. Higher limits or retained payload evidence need an explicit storage, retention, cleanup, and replay policy.

The source tests exercise the declared contracts, but actual API-to-task-network DNS/TLS routing and deny-by-default egress remain unverified.

## Cross-References

- [`../reference/configuration.md`](../reference/configuration.md) — environment variables and runtime modes
- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system boundaries
- [`DATA.md`](DATA.md) — storage ownership
- [`FLOWS.md`](FLOWS.md) — rehearsal and handoff flows
