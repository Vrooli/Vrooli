# Architecture — Decentralized Deploy

## Purpose Of This Document

Describe the current deployment architecture and its trust boundaries. The
scenario owns storage adapters and deployment records; compute-provider
selection stays with the caller and Compute Manager.

## Scenario Purpose

Record this scenario's actual system shape and durable architecture decisions. Describe the shared React-Vite pattern only where it affects this scenario. Read the scenario's [service declaration](../../.vrooli/service.json) before describing runtime behavior.

## Scenario Shape

The scenario is an external-integration adapter for decentralized storage and naming. Its reusable surface is programmatic (CLI plus API); the generated direct UI is not yet scenario-specific. The Go deployment domain in `api/internal/deployment/` is wired through the API Connect handlers and CLI manifest. It contains storage/naming contracts, a shared effect gate, fault hooks, orchestration, a local Kubo adapter, and an ar.io Turbo free-testnet adapter.

## System Boundaries

CI1 owns decentralized storage and naming adapters, their devnet lifecycle, operation receipts and the provider/path catalogue. It consumes a compute reference supplied by its caller. Compute Manager owns compute providers; Deployment Manager governs the operation. This scenario must not add a compute-provider or provider-target interface.

The Kubo adapter uses only the exact managed Kubo executable passed to it and an isolated task-owned repository. Repository initialization disables bootstrap peers, swarm listeners and routing. It never opens the operator's default IPFS repository. Turbo's fixed free-testnet path is configured for explicit `turbo-sandbox` selection; it uploads one public artifact entry and cannot guarantee remote deletion. ENS/anvil and ArNS/arlocal naming adapters remain unimplemented. Funded/live effect authorization is not wired into the production composition root.

## Contracts And Data Flow

The API/CLI deployment operation accepts the reference artifact bundle and routes storage to Kubo by default or to Turbo when explicitly selected. Kubo recursively adds the bundle, pins the returned root, retrieves a declared relative entry by CID, renews by re-pinning, and tears down only the owned local repository. Turbo instead uploads one selected entry through the public free sandbox, checks a zero-cost receipt, and verifies exact retrieval; it has no renewal API and remote deletion is not guaranteed. The API/CLI lifecycle is wired, but a complete served deployment/resolve/renew/teardown journey and live provider behavior are not established by this architecture record.

Provider acceptance and dead ends are read from `data/provider-path-catalog.json`; it is a recorded-fixture catalogue and must not poll provider listings. Unknowns such as BitLaunch remain explicitly unqualified.

## Shared Infrastructure

The API uses `api-core/database` and the scenario-scoped SQLite store for
deployment records. `api-core/storage` resolves the scenario's durable file
roots. Kubo is a pinned managed host tool and receives an isolated,
task-owned offline repository; it is not a shared IPFS daemon. The optional
Turbo path contacts the fixed public free testnet sandbox described in
[`INTEGRATIONS.md`](INTEGRATIONS.md). There is no Compute Manager API
dependency: its reference is required input data only.

## Extension Rules

Add storage backends behind `StorageAdapter` and name backends behind
`NamingAdapter`; keep provider paths and effect categories in the validated
catalog and shared gate. Keep orchestration and provider replacement in the
deployment domain. Do not add compute-provider selection here. New public or
funded effects require a reviewed authorization path before they are wired
into the API composition root.

## Architecture Maturity

Focused source tests cover gate refusal, provider faults, compensation, catalogue validation, Kubo lifecycle, and Turbo request/receipt/retrieval behavior against a local HTTP fixture. A retained Kubo run used managed Kubo 0.43.1 with a task-scoped offline repository and retrieved a 22-byte synthetic payload after pinning, followed by renewal and repository cleanup. These checks do not establish live Turbo behavior, naming adapters, provider-loss recovery, public IPFS retrieval, funded/live authorization, or the CI1 showcase. The API/CLI wiring is present in source; an end-to-end lifecycle journey remains unverified.

## Ecosystem Fit

- Role: external integration. Interfaces: programmatic CLI/API (other scenarios consume it) and operator UI for lifecycle state and gate readiness. Programmatic completion requires a stable, receipt-bearing deploy/renew/teardown contract; UI completion requires production loading, error and empty states.
- Compound-value seam: replaceable storage and naming interfaces, plus a machine-readable provider/path catalogue; Compute Manager's compute reference stays an input seam.
- Objective: I1 Capability compounding, served by Director Swarm and Scenario QA. No LLM step is needed in the operation path.
- Retirement claim: nothing is currently retireable. Identify exact repository scripts only after the CLI lifecycle is green, then delete those scripts in the same change that replaces them.
- Bundle/capability posture: self-hosted operation remains free/BYOK; any provider-funded action remains gated and is not enabled by this assignment. Monetization choices stay with operator canon.

## Intentional Deviations

The generated direct UI remains generic; deployment lifecycle management is
through the programmatic CLI/API. This is intentional until a scenario-specific
owner UI can show provider effects, receipts, and teardown limitations. The
free Turbo sandbox is an explicit exception to the offline Kubo path and can
retain public content after local teardown.

## Documentation Architecture

Keep domain ownership in [`DOMAINS.md`](DOMAINS.md), lifecycle behavior in
[`FLOWS.md`](FLOWS.md), persistence in [`DATA.md`](DATA.md), and provider
contracts in [`INTEGRATIONS.md`](INTEGRATIONS.md). Stable implementation
seams and validation procedures live in
[`../internal/SEAMS.md`](../internal/SEAMS.md) and
[`../internal/TESTING.md`](../internal/TESTING.md). The service manifest
remains authoritative for lifecycle dependencies and managed tools.

## Cross-References

- [Scenario integrations](INTEGRATIONS.md)
- [Scenario data](DATA.md)
- [Domain ownership](DOMAINS.md)
- [Lifecycle flows](FLOWS.md)
- [Implementation seams](../internal/SEAMS.md)
- [Testing contract](../internal/TESTING.md)
