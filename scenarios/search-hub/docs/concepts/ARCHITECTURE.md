# Architecture — Search Hub

This document is the scenario's system map. It explains the thin-router
invariants and points to the specialized documents that own provider
registration, workflows, data, integrations, deployment, operations, and
business strategy.

Keep this file high-signal. Do not turn it into a warehouse for every
domain, endpoint, workflow, or decision. If a concern has a dedicated
document below, update that document and link it here.

## The load-bearing invariant: thin router

Search Hub is a **federated search router**, not a search engine. It
owns the registry, provider-selection strategy, fan-out, reranker, metrics,
and eval mirrors. It does **not index provider corpus content**. A derived
provider-description index may retain description vectors and metadata for
bounded owner selection; registry descriptors remain authoritative, and
each searchable corpus plus its `search.json` tests stays with its owning
scenario (a *provider*) behind a declarative, self-registered descriptor. Two boundaries
follow and are mechanically guarded (plan §6 Validation #4/#5):

- **No corpus data accretion.** The router imports no qdrant client and has no
  authoritative corpus-content tables. Embedded SQLite holds provider
  descriptors, telemetry, and eval suite/run mirrors; the bounded routing
  index is derived from provider descriptions, never owner corpus contents.
- **No conditional monolith.** Ordinary providers use one generic adapter
  driven by each descriptor's `ResultMapping`; adding one is a registry row.
  Protected integrations use a narrow handler adapter when owner-specific
  proof or release checks cannot be expressed by that descriptor. The
  Source Ledger adapter owns only that transport boundary; Source Ledger keeps
  authority over corpus contents and access decisions. `internal/routing`
  invokes it through generic provider-extension hooks. The adapter rechecks
  memory access and file citations before releasing grouped results. Research
  files use private owner ingress and support `path:topics/<topic>`. A missing
  revision, an unavailable check or a changed projection withholds the file
  group and its query-part references. Other providers retain their evidence.
  Publish the Source Ledger service and its revision mapping before enabling
  this Search Hub build.

Provider availability state is intentionally equally thin: the router retains
only a short-lived circuit-breaker count and recovery time per provider ID. A
repeatedly failing leaf is reported as unavailable without consuming the query
budget; one half-open recovery probe later returns to the provider's live
endpoint. Graded-empty demotions are checked by a low-rate unattended recovery
loop after their decay window. Each sweep waits for the previous one to finish,
then waits `SEARCH_HUB_ZERO_YIELD_PROBE_INTERVAL` (one minute by default)
plus up to 10% jitter. Probes target the demoted provider and count as automatic
recovery evidence. It never retains prior hits, so mutable provider data is
never shown as current while that provider is down.

These are two independent state machines. `circuit_state` reports transport
availability (`closed`, `open`, or `probe_due`); `recovery_state` reports only
the successful-zero-yield demotion lifecycle (`healthy`, `demoted`,
`probe_due`, `probing`, or `stuck`). A provider can therefore be unreachable
with a healthy zero-yield state. Transport errors never count as empty corpus
evidence, and clearing a zero-yield demotion does not close an open transport
circuit. Read both fields together when diagnosing provider health.

### Honest routing signals

Transport errors and successful empty answers are separate signals. Errors open
the circuit; only a non-degraded, graded-empty response contributes to the
zero-yield demotion policy. Demotion is persisted, decays into probation, and
reports its trigger and deadline. The unattended recovery probe is not treated
as explicit operator traffic: a useful hit clears demotion, while an empty or
unavailable response restarts the decay window. `fixture` and `experimental`
provider lifecycle values are explicit-only routing states.

The latest fresh, non-degraded eval run is also a routing-quality gate. A
provider is withheld from automatic routing only when a case tagged `gibberish`
exceeds the run's strongest real-case score by the configured margin. An exact
tie or sub-margin difference is not sufficient evidence. This junk-leak verdict
names the run as evidence; explicit provider selection remains available for
repair and diagnosis.

### Data-defined retrieval ladder

Bare queries use the strategy named by `api/internal/routing/strategies.json`.
The measured production incumbent is a deterministic lexical provider shortlist
followed by cross-encoder provider selection and a bounded six-leaf fan-out.
The semantic provider-description ladder ranks the full eligible leaf set and
keeps a bounded dense/lexical evidence union as an explicit guarded candidate;
lexical-only remains the zero-dependency fallback. Strategy arms are compared
through `EvalService.CompareStrategies`; a held-out pass is necessary but not
sufficient for promotion, which also requires a statistically significant
paired improvement. Rejected experimental arms remain named and inspectable,
but never silently become production behavior.

The selector is provider-agnostic. It ranks descriptor data, filters lifecycle,
freshness, evidence, quality, and demotion state, and preserves provenance in
the response. Multi-owner answer cells are therefore served by generic bounded
fan-out; they are not recognized through query-specific provider branches.

Scenario address resolution is cached briefly by scenario and port key, with
failure invalidation so a re-reported endpoint is reached promptly. Fan-out
uses a bounded concurrency/timeout budget; completed groups are returned with a
`partial` marker when the deadline expires rather than being discarded as an
empty degraded response.

See [`DOMAINS.md`](DOMAINS.md) for the five product domains (`registry`,
`providers`, `routing`, `rerank`, `metrics`) and the pipeline that
composes them.

The thin-router invariant extends to **search maturity judgment**: Search
Hub is the Test Genie `search` phase provider (descriptor at
`.vrooli/test-genie.json`, served via the shared
`scenario-validation/v1.ScenarioValidationService` in
`handlers/validation` + `internal/validation`). It judges the *contract
shape* of a target's `.vrooli/search.json` — provider descriptors,
registry invariants, eval corpus declaration, status/control posture,
tuning budgets — and never the corpus content itself. Corpus-specific
relevance stays provider-owned and is measured through eval suites, not
centralized checks.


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
                       │   search-hub/v1/...    │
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
                          ┌──────────┴───────────┐
                          ▼                      ▼
                   ┌────────────┐         ┌──────────────┐
                   │   SQLite   │         │  Provider    │
                   │ providers  │         │ selection    │
                   │ + telemetry│         │ strategy     │
                   └────────────┘         └──────────────┘
                          │
                          ▼  fan-out (HTTP+JSON / CLI), base URL
                   ┌──────────────────────────────────────┐
                   │ provider scenarios (own their corpora)│
                   │ cli-health · ui-health · swarm-manager│
                   │ knowledge-observatory · prompt-manager│
                   └──────────────────────────────────────┘
```

> Storage note (2026-06-03, Phase 3): the `registry` domain reuses the
> template's embedded SQLite (the `notes` worked example was removed).
> Phase 2 had proposed PostgreSQL; Phase 3 stayed on SQLite — see the
> Intentional Deviations table below and [`DATA.md`](DATA.md).

| Surface | Role | Owns | Does Not Own |
|---|---|---|---|
| API (`api/`) | Scenario core | Business rules, persistence, integrations, transport edge | Browser state, CLI formatting |
| UI (`ui/`) | Browser presentation | Components, i18n, accessibility, browser interaction | Business rules, persistence policy |
| CLI (`cli/`) | Operator/agent wrapper | Argument parsing, output formatting, API invocation | Business rules, duplicated validation |
| Contracts (`packages/proto/schemas/search-hub/`) | Wire shape | Proto messages/services and generated clients | Hand-written route/type mirrors |

The load-bearing principle: the API is the only surface that contains
business logic. UI and CLI translate user/operator intent into API
calls. Proto types flow from one source of truth so wire-shape drift
between surfaces is impossible.

## System Boundaries

The scenario owns:

- source code under `api/`, `ui/`, and `cli/`,
- generated-scenario docs under `docs/`,
- scenario lifecycle metadata under `.vrooli/`,
- scenario-specific requirements under `requirements/`,
- scenario proto schemas relocated to
  `packages/proto/schemas/search-hub/`.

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
packages/proto/schemas/search-hub/v1/<domain>/<file>.proto
       │
       ▼
       make generate
       │
       ├──▶ packages/proto/gen/go/search-hub/v1/...              (api, cli)
       ├──▶ packages/proto/gen/go/search-hub/v1/...connect       (Connect-Go)
       ├──▶ packages/proto/gen/typescript/search-hub/v1/...   (ui)
       └──▶ packages/proto/gen/python/search_hub/v1/...    (future tools)
```

Use Connect-RPC by default:

- UI to API for proto-typed payloads,
- CLI to API for proto-typed payloads,
- API to API / inter-scenario calls with Vrooli-owned protos.

REST is allowed only for four enumerated reasons, defined as
`RESTReason` constants in `api/internal/module/module.go`:

| Reason | When it applies |
|---|---|
| `RESTReasonMultipartUpload` | Opaque file bytes via `multipart/form-data`. The notes attachments endpoint is the worked example. |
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
proto-typed wherever possible. The notes attachments handler returns
the proto `UploadAttachmentResponse` message; only the request
transport is multipart. Drift between API/UI/CLI is eliminated as
long as the wire payload type is shared.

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

## The self-tuning authority (sweep / corpusgen / control)

search-hub's role expands beyond *router + eval tracker* to the
**search-tuning authority**: it owns the closed optimization loop that
sweeps a provider's tuning factors against that provider's golden
corpus and writes the winner back, and the corpus-generation capability
that grows + grades those corpora. Any scenario that adopts
`.vrooli/search.json` gains auto-tuning for free — the compound-value
seam.

Three internal domains carry it, all built to the thin-router
invariant (no provider-corpus vectors, injected embedders, no provider-specific
code) and the boundary-of-responsibility rule (a transport-free core behind small
seams):

| Domain | Role | Owns | Seams (test-injection boundaries) |
|---|---|---|---|
| `api/internal/sweep/` | The two-tier, overfit-safe optimizer. Pure functions: enumerate arms (query-time full-factorial, index-time coordinate-ascent), score each immutable run, apply the four guards, pick a winner. | The algorithm + the four overfit guards (significance, held-out, constraints, complexity tie-break). | suite reader, provider reader, arm runner, config controller, clock — satisfied in `handlers/eval` by the real eval Runner/store, the registry store, and the `control` client. |
| `api/internal/corpusgen/` | Grow a provider's golden corpus from its own index (sample → invert → validate → negatives → de-dup). Transport- and store-free. | The generation orchestration; every proposal marked `tags:["generated", …]` and `status:"candidate"` until promoted. | `Sampler` (reach the index), `Inverter` (LLM query inversion, via `ollama`), `Deduper` (near-duplicate judgement), provider search prober (referential validation). |
| `api/internal/control/` | Registry-side client for a provider's **token-gated** control plane (`SearchControlService` reindex + config-write). The mutating counterpart to the eval read path. | Call-time URL resolution via discovery, control-token presentation, transient-only retry. | the outbound HTTP/Connect seam; resolves base URL per call (never client-computed). |

The `eval` domain expands too: it remains the suite mirror + run tracker,
but now also hosts `Sweep`, `Generate`, `ValidateCorpus`, and `PromoteCases`.
Both eval tiers load and validate the same owner-reviewed denominator, restore
frozen labels, and grade the hits already returned by the search. Federated
grading preserves routing and margin verdicts alongside retrieval evidence.
Strategy comparison, tuning sweep, and maturity validation use the eval owner's
gradeable outcome vocabulary for current and stored runs.
`ValidateCorpus` re-probes positive labels and classifies them LIVE/HARD/STALE
advisory-only; `PromoteCases` flips reviewed candidates by writing through the
provider's `search.json` before refreshing the eval mirror. The domain also
hosts the **adequacy** grader (`eval/adequacy.go`, warn-level — distinct from
`eval/validate.go`, the hard structural gate). The shared
`api/internal/aigateway/` client sends corpus inversion and fallback reranking
through local-only confidential requests. It requires validated responses.
The fallback judge receives query and candidate text separately from its
scoring instructions and returns a bounded score vector. The interactive LLM
classifier is retired. Provider-description selection uses a bounded semantic
index when trusted identity and storage are available, with a lexical fallback
when that path is unavailable.

Both new factor-bearing contracts are **consumed, not redefined**: the
factor taxonomy and the `search.json` schema are owned by
`packages/ai-go/search` (`tuning.go`, `searchjson.go`); the control plane
is the shared `search-hub.v1.control` proto. See
[`../reference/configuration.md`](../reference/configuration.md#search-tuning-control-surface)
for the operator recipe and [`../internal/SEAMS.md`](../internal/SEAMS.md)
for the seam registry.

## Extension Rules

Add product behavior by adding or updating the owning domain, not by
growing generic buckets.

For a normal proto-backed domain:

1. Add proto messages and service methods under
   `packages/proto/schemas/search-hub/v1/<domain>/`.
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

Search Hub is a production-oriented federation scenario. The table below
records the current implementation evidence and the remaining certification
drift; it is not a claim that provider corpora or live resources are owned by
this scenario.

| Area | Maturity | Evidence | Remaining Drift |
|---|---|---|---|
| API | Implemented / live-degraded | Registry, routing, eval, metrics, validation, and health domains are wired through the thin router. | Qdrant-backed description-index cutover and fleet certification have not been proven in this mission; Ollama rerank fallback is degradable. |
| UI | Implemented / focused-tested | Typed operator surfaces cover query, federation, eval, insights, providers, and maturity. | Scenario-level browser certification remains a separate lifecycle gate. |
| CLI | Implemented | Domain command groups expose status, routing, eval, metrics, and maturity evidence. | Keep provider-specific behavior in provider scenarios. |
| Docs | Reconciled / evidence-bound | Manifest, architecture, flows, decisions, seams, performance, and problems describe current ownership and failure semantics. | Live maturity remains at 23 blocking findings, equal to the phase baseline. |

Use `docs/manifest.json` as the documentation contract. The declared
`maturity` values are expected to be maintained by agents and later
grounded by Knowledge Observatory validation.

## Intentional Deviations

Record deviations from the template or from Vrooli scenario standards
when they are deliberate and durable.

| Date | Deviation | Reason | Revisit Trigger |
|---|---|---|---|
| 2026-06-03 | Embedded SQLite (the template default) for the registry + metrics stores. Phase 2 proposed PostgreSQL; Phase 3 reversed it. | The registry holds a handful of provider rows (plus later telemetry); every sibling scenario on this template's `RoutedDB`+modules pattern uses SQLite; staying on SQLite keeps the pure-Go test harness intact with no new test dependency. The provisioned `vrooli_search_hub` postgres DB is left unused. | If the registry ever needs concurrent multi-writer throughput or shared-DB analytics that outgrow SQLite. |
| 2026-06-03 | Soft scenario deps (`cli-health`, `ui-health`, `swarm-manager`, `knowledge-observatory`, `prompt-manager`) use `startup_policy: ignore`, not `try_start`. | They are *runtime federation targets*, not boot prerequisites. `try_start` force-boots all five on start (observed a 4+ min hang); the hub degrades gracefully when a provider is absent. | If a provider must be guaranteed up for a core flow (none in v1). |
| 2026-06-03 / superseded 2026-11-24 | A no-Qdrant posture was chosen when Search Hub stored no vectors. | Query-time routing now has a separately gated provider-description index using derived embeddings; this is not provider-corpus indexing. See `INTEGRATIONS.md`. | Retire the resource if the owner-approved semantic description path is removed. |
| 2026-12-07 | Source Ledger recall and research files use a dedicated adapter for owner ingress, caller proof, and release-time policy revision checks. | The router no longer contains Source Ledger-specific transport or access branches; the adapter forwards proof to the owner and drops recall results if the owner cannot confirm the same policy revision at release. | Replace the adapter only when Source Ledger exposes an owner-supported provider contract that preserves the same proof and revision guarantees. |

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
