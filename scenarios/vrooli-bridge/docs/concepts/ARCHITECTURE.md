# Architecture — Vrooli Bridge

This document is the scenario's system map. It explains the invariant
shape inherited from the `react-vite` template, then points to the
specialized documents that own product domains, workflows, data,
integrations, deployment, operations, and business strategy.

Keep this file high-signal. Do not turn it into a warehouse for every
domain, endpoint, workflow, or decision. If a concern has a dedicated
document below, update that document and link it here.


This document owns:

- the scenario's system shape,
- the role of each surface,
- how contracts and data flow between surfaces,
- the shared infrastructure boundary,
- extension rules for future code,
- architecture maturity and intentional deviations.

This document does not own:

- product capability inventory: [`DOMAINS.md`](DOMAINS.md),
- temporal and user/system workflows: [`FLOWS.md`](FLOWS.md),
- storage details and retention: [`DATA.md`](DATA.md),
- resource and scenario dependencies: [`INTEGRATIONS.md`](INTEGRATIONS.md),
- test seams and fakes: [`../internal/SEAMS.md`](../internal/SEAMS.md),
- test strategy: [`../internal/TESTING.md`](../internal/TESTING.md),
- deployment and operations: [`../operations/DEPLOYMENT.md`](../operations/DEPLOYMENT.md),
- commercial strategy: [`../business/MONETIZATION.md`](../business/MONETIZATION.md).

## Scenario Shape

A scenario is one product expressed through three coordinated surfaces
and one canonical contract layer.

```
                       ┌─────────────────────────────┐
                       │  Generated proto types      │
                       │  packages/proto/schemas/    │
                       │   vrooli-bridge/v1/...    │
                       └──────────────┬──────────────┘
                                      │ canonical wire shape
              ┌───────────────────────┼───────────────────────┐
              │                       │                       │
              ▼                       ▼                       ▼
        ┌──────────┐            ┌──────────┐            ┌──────────┐
        │   ui/    │ Connect-JSON│  api/   │ Connect-JSON│  cli/   │
        │ React    │ ◀────────▶ │   Go     │ ◀────────▶ │   Go     │
        │ + Vite   │            │ HTTP     │            │ cli-core │
        └──────────┘            └────┬─────┘            └──────────┘
                                     │
                                     ▼
                                ┌─────────┐
                                │ SQLite  │
                                │ (local) │
                                └─────────┘
```

| Surface | Role | Owns | Does Not Own |
|---|---|---|---|
| API (`api/`) | Scenario core | Business rules, persistence, integrations, transport edge | Browser state, CLI formatting |
| UI (`ui/`) | Browser presentation | Components, i18n, accessibility, browser interaction | Business rules, persistence policy |
| CLI (`cli/`) | Operator/agent wrapper | Argument parsing, output formatting, API invocation | Business rules, duplicated validation |
| Contracts (`packages/proto/schemas/vrooli-bridge/`) | Wire shape | Proto messages/services and generated clients | Hand-written route/type mirrors |

The load-bearing principle: the API is the only surface that contains
business logic. UI and CLI translate user/operator intent into API
calls. Proto types flow from one source of truth so wire-shape drift
between surfaces is impossible.

### Bridge's defining shape: the fleet

The standard three-surface shape above describes the **control plane**
(one Vrooli install running this scenario). Bridge's defining
characteristic is the second half of the picture: a fleet of remote
**node-agents** on the owner's other machines, each of which holds a
persistent **dial-out** channel back to the control plane. Nodes never
expose an inbound port — the agent always initiates the connection
(the NAT/firewall-proof pattern used by Tailscale, GitHub Actions
runners, and Buildkite agents). Off-LAN nodes reach the control plane
through tunnel-manager.

```
        CONTROL PLANE (one Vrooli install)                 NODES (owner's other machines)
   ┌──────────────────────────────────────┐
   │  ui/ (React fleet dashboard)          │        ┌──────────────────────────────┐
   │  cli/ (operator/agent)                │        │  node-agent (Go, cross-built)│
   │  api/ (Go, Connect-RPC + SSE edge) ◀──┼── dial ─│   linux / darwin / windows   │
   │  SQLite (api-core/storage)            │   out   │   installed as OS service    │
   └──────────────────────────────────────┘  ◀──────│   ├─ holds outbound channel  │
                │   pushes typed jobs / provisioning │   ├─ validates typed job vs  │
                │   down the held channel            │   │   the CLI manifest        │
                │                                    │   └─ shells to local `vrooli` │
                ▼   streams results/logs back up     │       (full Vrooli install)  │
        aggregates verdicts                          └──────────────────────────────┘
```

Two architectural rules are specific to bridge and load-bearing:

- **Two trust tiers.** A privileged *provisioning* path (install/update
  Vrooli, run `vrooli setup`, sync a node to a target revision R) is
  structurally separated from a non-privileged *job runner* (executes
  only allowlisted, manifest-declared CLI verbs — never a raw shell
  string). The runner can never escalate to provisioning. See
  [`../internal/SECURITY.md`](../internal/SECURITY.md).
- **Compose, don't reinvent.** Bridge orchestrates; it delegates byte
  transport to device-sync-hub, durable run lifecycle to test-genie,
  off-LAN reach to tunnel-manager, secrets to secrets-manager, owner
  auth to scenario-authenticator, and audit to workspace-sandbox. The
  contracts live in [`INTEGRATIONS.md`](INTEGRATIONS.md).

The node-agent is bridge-owned (not part of the root `vrooli` CLI):
the root CLI stays scenario-agnostic, while bridge owns the
control-plane↔node wire protocol end to end. The node side is thin —
hold the channel, validate the job, call the node's own `vrooli`.

### Fleet UI surfaces

The browser UI is organized around fleet readiness. The overview leads with
the trusted node list and opens contextual node management for the selected
node; it does not make an operator hunt through an internal Machine record to
edit ordinary node metadata. That surface can update the registry-owned name,
endpoint, capabilities, scopes, and revision, and can revoke the node.

Machine lifecycle actions remain intentionally separate: archive/remove the
durable operator-intent record and record legacy cleanup intent are not
disguised as a node revoke. Remote cleanup is a separate Bridge-managed,
operator-confirmed operation with a frozen plan and receipt. This preserves the
security model: revocation severs a node's credential and live channel; a
history record never claims remote cleanup.

## System Boundaries

The scenario owns:

- source code under `api/`, `ui/`, and `cli/`,
- generated-scenario docs under `docs/`,
- scenario lifecycle metadata under `.vrooli/`,
- scenario-specific requirements under `requirements/`,
- scenario proto schemas relocated to
  `packages/proto/schemas/vrooli-bridge/`,
- the cross-compiled **node-agent** (the thin client installed on each
  node), including its control-plane↔node Connect protocol and its
  platform-native service installers (systemd / launchd / Windows
  Service).

The scenario does not own:

- shared package implementation under `packages/`,
- Vrooli resource implementation,
- scenario dependencies it calls,
- generated proto outputs under `packages/proto/gen/`.

Document dependency and resource decisions in
[`INTEGRATIONS.md`](INTEGRATIONS.md), not here.

## Contracts And Data Flow

Wire shapes do not live in TypeScript interfaces, Go structs, or
hand-written JSON schemas. They live in `.proto` files. For
proto-typed API calls, the `.proto` file also declares the service
block that generates Connect handlers and clients.

```
packages/proto/schemas/vrooli-bridge/v1/<domain>/<file>.proto
       │
       ▼
       make generate
       │
       ├──▶ packages/proto/gen/go/vrooli-bridge/v1/...              (api, cli)
       ├──▶ packages/proto/gen/go/vrooli-bridge/v1/...connect       (Connect-Go)
       ├──▶ packages/proto/gen/typescript/vrooli-bridge/v1/...   (ui)
       └──▶ packages/proto/gen/python/vrooli_bridge/v1/...    (future tools)
```

Use Connect-RPC by default:

- UI to API for proto-typed payloads,
- CLI to API for proto-typed payloads,
- API to API / inter-scenario calls with Vrooli-owned protos.

REST is allowed only for four enumerated reasons, defined as
`RESTReason` constants in `api/internal/module/module.go`:

| Reason | When it applies |
|---|---|
| `RESTReasonMultipartUpload` | Opaque file bytes via `multipart/form-data`. A binary/blob attachment-upload endpoint is the canonical case. |
| `RESTReasonWebhookReceiver` | Endpoint shape is dictated by a third-party system (Stripe, GitHub, etc.) we do not own. |
| `RESTReasonThirdPartyShape` | Request or response is an externally-defined contract (OAuth callbacks, OpenAPI passthrough). |
| `RESTReasonOpsProbe` | Lifecycle systems, load balancers, and `curl` must reach the endpoint without a generated client (plain `GET /health`, static iframe-facing HTML wrappers). |

Mechanical enforcement: `cmd/gen-endpoints` rejects any
`EndpointDescriptor.Path` that is not a generated Connect procedure
constant (i.e. does not start with `/vrooli.`) unless the descriptor
carries a `RESTException` with one of the four reasons. A REST
endpoint without that tag fails `make endpoints`, which fails
`make test`, which fails CI. The fix is either to author a proto
service method (the preferred path) or to tag the exception
explicitly. There is no "internal endpoint, REST is fine" path —
that rationalization is exactly what the validation pass prevents.

Note: even for REST exceptions, the **payload shape** stays
proto-typed wherever possible. A multipart attachment-upload handler
should return a proto-typed metadata message (e.g.
`UploadAttachmentResponse`); only the request transport is multipart.
Drift between API/UI/CLI is eliminated as long as the wire payload type
is shared.

## Shared Infrastructure

Shared infrastructure is allowed only when the code is
business-vocabulary-free and used by unrelated domains or surfaces.

| Package/Folder | Purpose | Why Not Domain-Owned | Consumers |
|---|---|---|---|
| `api/internal/server/` | Compose modules and middleware into one HTTP server. | Server lifecycle is not a product capability. | API entrypoint and handler modules. |
| `api/internal/module/` | Shared module and endpoint descriptor types. | Domain modules return this common shape. | Handler packages, server, endpoint codegen. |
| `api/internal/modules/` | Thin registry for schemas and endpoints. | Boot/codegen need central lists; logic stays domain-owned. | `main.go`, `gen-endpoints`. |
| `api/internal/database/` | System schema and DB reachability seam. | Cross-cutting DB infrastructure, not one domain's data. | API boot, health. |
| `api/internal/clock/` | Deterministic time seam. | Time is cross-cutting and test-substitutable. | Middleware, repositories. |
| `api/internal/testutil/` | Cross-domain test harnesses and fakes. | Used by unrelated domains; domain fakes stay domain-local. | API tests. |
| `ui/src/test-utils/` | Cross-feature render helpers, a11y helpers, and model tests. | Used by unrelated UI features. | UI tests. |

If shared infrastructure starts using product vocabulary, move that
piece back into the owning domain or split a new domain first.

## Extension Rules

Add product behavior by adding or updating the owning domain, not by
growing generic buckets.

For a normal proto-backed domain:

1. Add proto messages and service methods under
   `packages/proto/schemas/vrooli-bridge/v1/<domain>/`.
2. Add API domain code under `api/internal/<domain>/`.
3. Add transport code under `api/handlers/<domain>/`.
4. Register schemas/endpoints in `api/internal/modules/registry.go`
   and mount the module in `api/main.go`.
5. Add CLI commands under `cli/domains/<domain>/`.
6. Add UI API wrappers under `ui/src/api/<domain>.ts` and UI feature
   code under `ui/src/features/<domain>/`.
7. Update selectors, strings, endpoints, tests, and the docs contract
   in `docs/manifest.json`.

For detailed product ownership, update [`DOMAINS.md`](DOMAINS.md).
For persistence and retention, update [`DATA.md`](DATA.md). For
temporal behavior, update [`FLOWS.md`](FLOWS.md).

## Architecture Maturity

Generated scenarios start with a mature template shape and starter
reference domains. Replace this table as the scenario becomes real.

| Area | Maturity | Evidence | Remaining Drift |
|---|---|---|---|
| API | Reference-ready | Domain-owned vertical-slice stack, module registry, per-domain schema, documented seams. | Starter domains must be replaced with scenario-specific capabilities. |
| UI | Reference-ready | Feature folders, typed API clients, selector/i18n registries, modeltest helpers. | Real scenarios may need routing/state patterns once multiple screens exist. |
| CLI | Reference-ready | Domain command groups wrap API calls and render reports. | New domains must add commands intentionally; CLI should remain thin. |
| Docs | Contract-ready | Manifest v2 registers docs, maturity, stages, and validation hints. | Scenario-specific stubs must be filled or marked not-applicable. |

Use `docs/manifest.json` as the documentation contract. The declared
`maturity` values are expected to be maintained by agents and later
grounded by Knowledge Observatory validation.

## Intentional Deviations

Record deviations from the template or from Vrooli scenario standards
when they are deliberate and durable.

| Date | Deviation | Reason | Revisit Trigger |
|---|---|---|---|
| 2026-06-18 | A cross-compiled **node-agent** process runs on remote machines beyond the standard single-host ui/api/cli shape. | Bridge is a fleet control plane; remote execution requires an agent on each node. | If the platform gains a generic node-agent the root CLI could host. |
| 2026-06-18 | The API hosts a persistent **dial-out** channel (SSE edge) for node presence and job push, alongside Connect/REST. | Nodes must be reachable without inbound ports; the agent initiates the connection. | If a different transport (e.g. WebTransport) supersedes SSE for fan-out. |
| 2026-06-18 | Two distinct trust tiers (privileged provisioning vs non-privileged allowlisted runner) rather than one execution path. | Remote code execution and remote provisioning are different risk classes and must be separated structurally. | If provisioning is ever delegated to an external orchestrator. |

## Documentation Architecture

Scenario docs follow the same ownership rule as code: one durable
question, one canonical home.

| Concern | Canonical Document |
|---|---|
| System map and extension rules | `docs/concepts/ARCHITECTURE.md` |
| Product capabilities and bounded contexts | `docs/concepts/DOMAINS.md` |
| Workflows and state transitions | `docs/concepts/FLOWS.md` |
| Data ownership, retention, and migrations | `docs/concepts/DATA.md` |
| Resources, scenarios, and external services | `docs/concepts/INTEGRATIONS.md` |
| Monetization and packaging | `docs/business/MONETIZATION.md` |
| Go-to-market strategy | `docs/business/GO-TO-MARKET.md` |
| Deployment tiers and readiness | `docs/operations/DEPLOYMENT.md` |
| Operator procedures | `docs/operations/RUNBOOK.md` |
| Telemetry, metrics, and alerts | `docs/operations/OBSERVABILITY.md` |
| Seams and test doubles | `docs/internal/SEAMS.md` |
| Testing strategy | `docs/internal/TESTING.md` |
| Known drift and deferred work | `docs/internal/PROBLEMS.md` |
| Change history | `docs/internal/PROGRESS.md` |

Every durable scenario document should be registered in
`docs/manifest.json`. Put deep domain-specific documentation under
`docs/domains/<domain>/` when `DOMAINS.md` would become noisy.

## Cross-References

## Interactive Desktop Boundary

Bridge is the fleet-side transport and trust boundary for remote desktop
sessions. It does not capture pixels, inject OS input, own clipboard content,
or decide which desktop is active. Those semantics belong to Device Control.
Web Console is a presentation client. The complete ownership map, protocol
lanes, readiness states, and first-release decisions are canonical in
[Remote desktop control](../../../../docs/architecture/remote-desktop-control.md).

```mermaid
flowchart LR
  WC[Web Console desktop pane] -->|typed open / input / clipboard| B[Vrooli Bridge]
  B -->|authorized signaling + dial-out channel| A[Bridge node-agent]
  A -->|local companion RPC| DC[Device Control desktop companion]
  DC -->|ScreenCaptureKit + CGEvent| MAC[macOS user desktop]
  A -.->|WebRTC media/data, direct or TURN| WC
```

The Bridge implementation must therefore remain limited to identity,
reachability, signaling, authorization, lease/revocation propagation, and
audit-safe session metadata. A future implementation that places capture or
input code in Bridge is an architectural defect.

- [`START-HERE.md`](../START-HERE.md) — first implementation workflow
- [`QUICKSTART.md`](../QUICKSTART.md) — clone-to-running flow
- [`DOMAINS.md`](DOMAINS.md) — bounded contexts and ownership
- [`FLOWS.md`](FLOWS.md) — workflow and state-transition map
- [`DATA.md`](DATA.md) — data ownership and storage
- [`INTEGRATIONS.md`](INTEGRATIONS.md) — dependency contracts
- [`../business/MONETIZATION.md`](../business/MONETIZATION.md) — commercial story
- [`../operations/DEPLOYMENT.md`](../operations/DEPLOYMENT.md) — deployment readiness
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — seam registry
- [`../internal/TESTING.md`](../internal/TESTING.md) — test patterns
- [`../internal/ERROR-HANDLING.md`](../internal/ERROR-HANDLING.md) — error semantics
- [`../internal/PROBLEMS.md`](../internal/PROBLEMS.md) — known issues / tech debt
- [`../internal/PROGRESS.md`](../internal/PROGRESS.md) — lifecycle log

## The way back from a rented server

The node agent always dials Bridge. A rented server cannot reach a home address,
so in `ssh` reachability mode it dials `127.0.0.1:47767` on itself, and Bridge's
SSH connection to the server carries that here (`onboard/ssh/return.go`).
`desktoplink` owns its life: the same kept link as a desktop machine, marked
`via=ssh`, held during onboarding and then for as long as the machine is
registered. There is no separate status: a lost way back shows as the node
being offline.

## Browser desktop transport

Bridge exposes the typed `vrooli-bridge.v1.interactive` contract for a
Device Control desktop channel. It authorizes the node, protocol, lease epoch,
role, expiry, signaling payload size, route metadata, and revocation. It never
captures pixels, injects OS input, or stores clipboard text. The node agent
rechecks the Bridge grant before forwarding signaling to the user-session
companion; terminal transport remains a separate lane.
