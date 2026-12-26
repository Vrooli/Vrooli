# Architecture — Channel Manager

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
                       │   channel-manager/v1/...    │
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
| Contracts (`packages/proto/schemas/channel-manager/`) | Wire shape | Proto messages/services and generated clients | Hand-written route/type mirrors |

The load-bearing principle: the API is the only surface that contains
business logic. UI and CLI translate user/operator intent into API
calls. Proto types flow from one source of truth so wire-shape drift
between surfaces is impossible.

## Action Layering — the scenario-specific shape

On top of the standard scenario shape, this scenario has one structure that
governs everything: **every platform action for an identity flows through one
queue.**

```
  DESCRIPTORS ── versioned JSON, validated, reviewable.
     │           platforms/*.json declare what a platform allows.
     │           warming-programs/*.json declare how an identity is warmed.
     │           Authored by hand or by an agent; never written by runtime state.
     ▼  (plan generation rolls within declared ranges, and records the roll)
  QUEUE     ── one per identity. Warming steps, maintenance engagement, and
     │         content releases share it, because cadence is counted per
     │         ACCOUNT and not per workflow.
     │         THE ONLY PATH TO A PLATFORM.
     ▼  (executor chosen per platform × action)
  EXECUTION ── manual · browser · api. Same action record from all three.
     │
     ▼
  SIGNALS   ── observations, baselines, flags. Feeds gates and graduation.
```

Five invariants follow, and they are the ones to defend in review:

1. **One queue per identity, across every action kind.** Separate queues for
   warming and publishing would let an identity exceed its daily budget by doing
   both. Platforms count per account.
2. **The action record is identical regardless of executor.** That is what makes
   moving from manual to automated a swap rather than a rewrite — and manual stays
   permanently supported, not as a fallback but as the only executor with no
   terms-of-service exposure.
3. **Credentials never enter this scenario's storage.** An identity holds an authority
   reference. A schema change introducing a credential column is a defect.
4. **Eligibility never fails open.** Unknown is a valid answer; eligible-by-default
   is not. `content-desk`'s own contract states that a permissive default here
   would post from an unwarmed account.
5. **Signals pause; they never compensate.** A flag stops the queue and reports its
   evidence. Nothing automatic posts more, posts less, or changes strategy, because
   every plausible automatic response either worsens the situation or destroys the
   evidence needed to understand it.

### Why descriptors rather than code

Platform behaviour and warming practice both change faster than a release cycle,
and both are things an agent should be able to revise from evidence. Holding them
as validated JSON follows the idiom the fleet already uses twice — `.vrooli/search.json`
for search providers and the declarative harness adapters in `vrooli-memory`. Adding
a platform or a warming variant is a descriptor and a validation run, not a build.

The corollary matters as much: because a descriptor is data, it can carry its own
**provenance**. Every warming program states its source kind, confidence, capture
date, and revisit trigger, so a future agent editing a threshold can see whether it
is overriding measured data or a guess. The programs shipped at P0 are guesses and
say so.

### Where time lives

Nearly every rule here is temporal — session gaps, active windows, gate wait
intervals, baseline windows, cadence day boundaries. All of it goes through the
shared `api-core/schedule.Clock` seam, supplied once at API composition. A
production path that reads wall-clock time directly is a defect, and a test
that cannot control time is not testing this scenario's actual behaviour.

## System Boundaries

The scenario owns:

- source code under `api/`, `ui/`, and `cli/`,
- generated-scenario docs under `docs/`,
- scenario lifecycle metadata under `.vrooli/`,
- scenario-specific requirements under `requirements/`,
- scenario proto schemas relocated to
  `packages/proto/schemas/channel-manager/`.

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
packages/proto/schemas/channel-manager/v1/<domain>/<file>.proto
       │
       ▼
       make generate
       │
       ├──▶ packages/proto/gen/go/channel-manager/v1/...              (api, cli)
       ├──▶ packages/proto/gen/go/channel-manager/v1/...connect       (Connect-Go)
       ├──▶ packages/proto/gen/typescript/channel-manager/v1/...   (ui)
       └──▶ packages/proto/gen/python/channel_manager/v1/...    (future tools)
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
| `api-core/schedule.Clock` | Deterministic time seam shared by middleware, handlers, and the domain service. | Time is cross-cutting and test-substitutable. | API server, Channel Manager handlers and service. |
| `api/internal/testutil/` | Cross-domain test harnesses and fakes. | Used by unrelated domains; domain fakes stay domain-local. | API tests. |
| `ui/src/test-utils/` | Cross-feature render helpers, a11y helpers, and model tests. | Used by unrelated UI features. | UI tests. |

If shared infrastructure starts using product vocabulary, move that
piece back into the owning domain or split a new domain first.

## Extension Rules

Add product behavior by adding or updating the owning domain, not by
growing generic buckets.

For a normal proto-backed domain:

1. Add proto messages and service methods under
   `packages/proto/schemas/channel-manager/v1/<domain>/`.
2. Add API domain code under `api/internal/<domain>/`.
3. Add transport code under `api/handlers/<domain>/`.
4. Register schemas/endpoints in `api/internal/modules/registry.go`
   and mount the module in `api/main.go`.
5. Add CLI commands under `cli/domains/<domain>/`.
6. Add UI API wrappers under `ui/src/api/<domain>.ts` and UI feature
   code under `ui/src/features/<domain>/`.
7. Update selectors, strings, endpoints, tests, and the docs contract
   in `docs/manifest.json`.

For a new platform or warming program, do **not** follow the steps above. Add a
validated descriptor under `data/` and run the validation command. If a descriptor
cannot express what you need, that is a schema change with a decision behind it —
not a reason to write per-platform Go.

For detailed product ownership, update [`DOMAINS.md`](DOMAINS.md).
For persistence and retention, update [`DATA.md`](DATA.md). For
temporal behavior, update [`FLOWS.md`](FLOWS.md).

## Architecture Maturity

| Area | Maturity | Evidence | Remaining Drift |
|---|---|---|---|
| API | Domain-owned | `api/internal/channelmanager/` owns identity policy, descriptors, the action ledger, scheduling, release records, and metric delivery; `api/handlers/channelmanager/` is its Connect transport edge. | The consolidated domain should stay cohesive; do not recreate the removed design-only packages. |
| UI | Operator console | `DashboardPage` presents identity configuration, due actions, manual evidence, previews, browser-dispatch status, and the redacted activity timeline. | Keep UI policy-free and derive platform behavior from descriptors returned by the API. |
| CLI | Operator wrapper | `channel-manager channel` exposes the same non-secret lifecycle, queue, evidence, timeline, and guarded-browser-dispatch operations as the API. | New RPCs must either receive a manifest command or an explicit omission reason. |
| Docs | Active | The requirements registry, data model, security boundary, seams, temporal flows, and runbook describe the shipped account-operations domain. | Preserve the controlled-live-acceptance boundary until D-009 evidence exists. |

Use `docs/manifest.json` as the documentation contract. The declared
`maturity` values are expected to be maintained by agents and later
grounded by Knowledge Observatory validation.

## Intentional Deviations

Record deviations from the template or from Vrooli scenario standards
when they are deliberate and durable.

| Date | Deviation | Reason | Revisit Trigger |
|---|---|---|---|
| 2026-07-28 | Platform and warming behaviour live in JSON descriptors rather than Go, unlike most policy in the fleet. | Both change faster than a release cycle and both should be revisable by an agent from evidence. Descriptors also carry provenance, which Go constants cannot. | If descriptor validation becomes more complex than the code it replaced. |
| 2026-07-28 | Manual execution is a first-class permanent executor, not a development fallback. | It is the only executor with no terms-of-service exposure, and it works on every platform for every action on day one. | Never — the exposure does not go away. |
| 2026-07-28 | The scenario records environment attestations it cannot itself verify. | Device fingerprint, proxy, and region are provisioned upstream. An unverifiable attestation that blocks program start is still strictly better than no gate. | If an environment provider exposes a programmatic check. |
| 2026-07-28 | No account state, warming detail, or credential is exposed to any caller. | `content-desk`'s contract deliberately restricts the boundary to two questions. A wider surface would let editorial logic depend on account internals. | Never. |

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
