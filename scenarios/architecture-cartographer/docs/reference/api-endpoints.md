# API Endpoints — Architecture Cartographer

Human-readable reference for the API. The machine-readable
source of truth is [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) —
doc generators, Postman collection builders, and SDK stubs read it
directly. The CI gate fails if the JSON drifts from the registered
handlers or from the CLI commands it claims to mirror.

Wire shapes for every endpoint live in
`packages/proto/schemas/architecture-cartographer/v1/<domain>/<file>.proto`.
Proto-typed calls use generated Connect-RPC handlers and clients.
Tests, handlers, UI clients, and CLI handlers all consume generated
types — no hand-written struct mirror exists to drift.

Connect-RPC owns its canonical error envelope. The current `/health`
probe is the only REST exception; its proto response and error contracts
are in `packages/proto/schemas/architecture-cartographer/v1/health/health.proto`
and `.../errors/errors.proto`.

---

## Health probe

The generated inventory below lists the health route and its CLI mirror.
It is an operational probe that returns 200 with `status: "unhealthy"`
when a dependency fails, so lifecycle systems, load balancers, and curl
can use it without a Connect client. Its typed response contract lives at
`packages/proto/schemas/architecture-cartographer/v1/health/health.proto`
and mirrors `api-core/health.Response`.

---

## Current API surface

The endpoint inventory below is generated from [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json), which `make endpoints` derives from registered API modules and validates against the CLI manifest. Run `make endpoint-docs-check` to verify this table is current. Proto messages and transport policy remain documented in the linked owner references.

<!-- BEGIN GENERATED ENDPOINT TABLE -->
| Method | Path | Summary |
|---|---|---|
| `POST` | `/vrooli.architecture_cartographer.v1.analytics.AnalyticsService/GetStats` | Get stats roll-up |
| `POST` | `/vrooli.architecture_cartographer.v1.analytics.AnalyticsService/ListEvents` | List append-only events |
| `POST` | `/vrooli.architecture_cartographer.v1.analytics.AnalyticsService/ListPlacements` | List placement outcomes |
| `POST` | `/vrooli.architecture_cartographer.v1.analytics.AnalyticsService/RecordOverride` | Record an operator override |
| `POST` | `/vrooli.architecture_cartographer.v1.apply.ApplyService/GetBuildBaseline` | Get the current build baseline |
| `POST` | `/vrooli.architecture_cartographer.v1.apply.ApplyService/ListApplyHistory` | List apply runs |
| `POST` | `/vrooli.architecture_cartographer.v1.apply.ApplyService/PlanApply` | Plan a per-domain apply |
| `POST` | `/vrooli.architecture_cartographer.v1.apply.ApplyService/RunApply` | Run an apply plan (v0.1: unimplemented) |
| `POST` | `/vrooli.architecture_cartographer.v1.apply.ApplyService/WriteSuppression` | Write an in-repo suppression marker |
| `POST` | `/vrooli.architecture_cartographer.v1.graph.GraphService/InferArchetype` | Infer and converge each domain's archetype (Q20) |
| `POST` | `/vrooli.architecture_cartographer.v1.audit.AuditService/Run` | Run a CI-shaped drift audit |
| `POST` | `/vrooli.architecture_cartographer.v1.audit.AuditService/RunAll` | Sweep every discoverable scenario |
| `POST` | `/vrooli.architecture_cartographer.v1.campaign.CampaignService/ApplyItem` | Apply an item fix (status-only) |
| `POST` | `/vrooli.architecture_cartographer.v1.campaign.CampaignService/CloseCampaign` | Close a campaign |
| `POST` | `/vrooli.architecture_cartographer.v1.campaign.CampaignService/CreateCampaign` | Open a campaign and ingest findings |
| `POST` | `/vrooli.architecture_cartographer.v1.campaign.CampaignService/ListCampaigns` | List a scenario's campaigns |
| `POST` | `/vrooli.architecture_cartographer.v1.campaign.CampaignService/NextCampaignStep` | Get the next worklist chunk |
| `POST` | `/vrooli.architecture_cartographer.v1.campaign.CampaignService/ReauditCampaign` | Reconcile a re-audit |
| `POST` | `/vrooli.architecture_cartographer.v1.campaign.CampaignService/ResolveItem` | Mark an item resolved |
| `POST` | `/vrooli.architecture_cartographer.v1.campaign.CampaignService/GetCampaignStatus` | Get campaign status |
| `POST` | `/vrooli.architecture_cartographer.v1.conflicts.ConflictsService/DetectConflicts` | Detect conflicts |
| `POST` | `/vrooli.architecture_cartographer.v1.conflicts.ConflictsService/GetConflict` | Get one conflict |
| `POST` | `/vrooli.architecture_cartographer.v1.conflicts.ConflictsService/ListConflicts` | List persisted conflicts |
| `POST` | `/vrooli.architecture_cartographer.v1.conflicts.ConflictsService/ListDetectors` | List registered detectors |
| `POST` | `/vrooli.architecture_cartographer.v1.conflicts.ConflictsService/ListResolvers` | List registered resolvers |
| `POST` | `/vrooli.architecture_cartographer.v1.conflicts.ConflictsService/ValidateConflicts` | Validate cartographer-clean closure |
| `POST` | `/vrooli.architecture_cartographer.v1.domains.DomainsService/ConvergenceReport` | Report cross-surface domain convergence |
| `POST` | `/vrooli.architecture_cartographer.v1.domains.DomainsService/DraftDomains` | Draft a DOMAINS.md inventory |
| `POST` | `/vrooli.architecture_cartographer.v1.domains.DomainsService/ExtractDomains` | Derive the domain map for a scenario |
| `POST` | `/vrooli.architecture_cartographer.v1.domains.DomainsService/GetDomainMap` | Show the derived domain map |
| `POST` | `/vrooli.architecture_cartographer.v1.graph.GraphService/ClearGraphSnapshots` | Clear cached snapshots |
| `POST` | `/vrooli.architecture_cartographer.v1.graph.GraphService/ExportGraph` | Export snapshot bytes |
| `POST` | `/vrooli.architecture_cartographer.v1.graph.GraphService/ExtractGraph` | Extract and persist a graph snapshot |
| `POST` | `/vrooli.architecture_cartographer.v1.graph.GraphService/GetGraphSnapshot` | Get a persisted snapshot by id |
| `POST` | `/vrooli.architecture_cartographer.v1.graph.GraphService/ListGraphSnapshots` | List persisted snapshots |
| `POST` | `/vrooli.architecture_cartographer.v1.search.SearchService/Search` | Search scenario domains across the fleet |
| `POST` | `/vrooli.architecture_cartographer.v1.search.SearchService/Status` | Report search backend availability |
| `POST` | `/vrooli.search_hub.v1.control.SearchControlService/Reindex` | Start a reindex job (token-gated) |
| `POST` | `/vrooli.search_hub.v1.control.SearchControlService/ReindexCancel` | Cancel a reindex job (token-gated) |
| `POST` | `/vrooli.search_hub.v1.control.SearchControlService/ReindexStatus` | Poll reindex job status (token-gated) |
| `POST` | `/vrooli.search_hub.v1.control.SearchControlService/WriteConfig` | Write a tuning block back to search.json (token-gated) |
| `POST` | `/vrooli.search_hub.v1.control.SearchControlService/WriteCorpus` | Write an evaluation corpus back to search.json (token-gated) |
| `POST` | `/vrooli.architecture_cartographer.v1.signals.SignalsService/BoundaryHealth` | Domain boundary-health scores |
| `POST` | `/vrooli.architecture_cartographer.v1.signals.SignalsService/ExplainVerdict` | Explain a verdict |
| `POST` | `/vrooli.architecture_cartographer.v1.signals.SignalsService/ListSignals` | List registered signals |
| `POST` | `/vrooli.architecture_cartographer.v1.signals.SignalsService/ScoreChunk` | Score a chunk |
| `POST` | `/api/v1/slices/search` | Search one scenario implementation slices |
| `POST` | `/vrooli.architecture_cartographer.v1.graph.GraphService/GetSlice` | Show the implementation slice for one domain |
| `GET` | `/health` | Service health check |
| `POST` | `/vrooli.scenario_validation.v1.ScenarioValidationService/ApplyFix` | Apply architecture autofixes |
| `POST` | `/vrooli.scenario_validation.v1.ScenarioValidationService/PreviewFix` | Preview architecture autofixes |
| `POST` | `/vrooli.scenario_validation.v1.ScenarioValidationService/ValidateScenario` | Validate architecture posture |
| `POST` | `/vrooli.architecture_cartographer.v1.graph.GraphService/GetZoneMap` | Show the template-derived zone map |
<!-- END GENERATED ENDPOINT TABLE -->

## Adding a new endpoint

For a new domain, define its proto contract and domain-owned implementation first; do not copy a generic sample domain.

For an endpoint inside an existing domain:

1. Add or extend the `.proto` messages and service in
   `packages/proto/schemas/architecture-cartographer/v1/<domain>/`, then run
   `make generate`.
2. Implement the generated handler method in
   `handlers/<domain>/connect_handler.go`; keep it thin.
3. Update endpoint metadata in `handlers/<domain>/module.go`.
4. If the endpoint has a CLI mirror, update
   `api/cmd/gen-endpoints/cli_commands_seed.json`.
5. Run `make endpoints`; do not edit
   [`.vrooli/endpoints.json`](../../.vrooli/endpoints.json) by hand.
6. After a successful `make endpoints`, run `make endpoint-docs` and `make endpoint-docs-check`; add tests for the touched layers.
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
