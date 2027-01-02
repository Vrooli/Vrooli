# Architecture — Compute Manager

This document is the scenario's system map. It points to the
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

Compute Manager acquires, tracks and retires remote compute, and knows what it
costs. It owns **capacity and cost, and nothing else.**

The scenario is the standard surface shape plus jobs that run by themselves:

- **API** (`api/`) - Go with Connect-RPC over proto-owned wire contracts. The
  only place business logic lives.
- **CLI** (`cli/`) - full headless parity, with every verb manifest-declared so
  it is dispatchable and governable through `vrooli-bridge`. A verb that exists
  only as Go code cannot be relayed.
- **UI** (`ui/`) - React with Vite and TypeScript. Computers first, with cost and
  end time beside each. Its parts are in `packages/compute-ui`.
- **Storage** - one scenario-owned SQLite database. No external service, no
  cache, no queue.
- **Unattended jobs** - `api/internal/app` runs the rental engine, the comparison
  with providers and the rest under one runner. Each can stop at any point and go on
  from the record.

There is no local resource dependency of any kind. A scenario that provisions
infrastructure looks like it should need infrastructure; it does not. The
machines it creates live at a provider, not here.


## System Boundaries

The boundary is the whole design. Four neighbours already own everything
adjacent to capacity, and this scenario asks them instead of absorbing any of
them.

| Concern | Owner | This scenario's part |
|---|---|---|
| Node identity, pairing, scopes, dispatch | `vrooli-bridge` | Asks once to join each server it rented |
| SSH, first touch, bootstrap | `vrooli-bridge` | **None.** Contains no SSH code and never will |
| Credit, entitlements, wallets, invoices | `landing-page-business-suite` | Holds and settles credit, only for rentals paid with it |
| Agent spend limits | `treasury` | Asks it before an agent spends |
| Public hostnames, DNS, ingress | `tunnel-manager` | None |
| Deploying scenarios onto a machine | `scenario-to-cloud`, `deployment-manager` | None. Delivers a node, not a workload |
| The sellable definition | `offer-desk` | None today |

Two boundary rules are load-bearing:

**The object is an Instance, not a Machine.** Bridge already owns a Machine,
meaning durable operator intent for a node. A second Machine in the fleet would
make every cross-scenario conversation ambiguous. The two are joined by pointer,
never by name.

**Bridge trust is never copied here.** This database stores a bridge machine
identifier and nothing else. No node key, no pairing state, no scope list.


## Contracts And Data Flow

Wire contracts live in proto. The service block in the proto is the transport
contract, and generated Connect handlers and clients are the boundary. REST
remains intentional only where a payload is genuinely not proto-typed.

The ordering rules below are the substance of this scenario. Most of its failure
modes are ordering mistakes rather than logic mistakes.

**Record the operation, hold the money, then call the provider.** The operation and its key
are written first, and the limit is checked in the same transaction that promises the money.
So a refusal means the provider was never called, and a create whose answer was lost is found
again by its mark and never bought twice.

**Joining Bridge comes after running and may fail.** The server is real, costs money and ends
on time whether or not Bridge answers.

**Usage derives from transitions this scenario caused**, never from a loop that
observes what is running. A dead observer stops billing while the provider keeps
charging.

**Comparing with the provider never writes there.** A server we did not rent is shown, and a
person decides. Only an exact "not found" from the provider means that a server is gone.

The provider boundary has no stop, because a server that is switched off usually still costs
the full price. Each provider's billing facts, scope and adapter are one row in
`api/internal/provider/catalog/catalog.go`: see [provider support](../reference/provider-support.md).

See [`FLOWS.md`](FLOWS.md) for the sequences and state machines, and
[`DATA.md`](DATA.md) for what each step writes.


## Shared Infrastructure

Shared infrastructure is allowed only when the code is
business-vocabulary-free and used by unrelated domains or surfaces.

| Package/Folder | Purpose | Why Not Domain-Owned | Consumers |
|---|---|---|---|
| `api/internal/server/` | Compose modules and middleware into one HTTP server. | Server lifecycle is not a product capability. | API entrypoint and handler modules. |
| `api/internal/module/` | Shared module and endpoint descriptor types. | Domain modules return this common shape. | Handler packages, server, endpoint codegen. |
| `api/internal/modules/` | Thin registry for schemas and endpoints. | Boot/codegen need central lists; logic stays domain-owned. | `api/internal/app`, `gen-endpoints`. |
| `api/internal/database/` | System schema and DB reachability seam. | Cross-cutting DB infrastructure, not one domain's data. | API boot, health. |
| `api/internal/middleware/` | Request logging, recovery and correlation. | Cross-cutting HTTP concerns, not one domain's behaviour. | Server composition. |
| `api/internal/capabilities/` | Capability descriptor registry for the describe endpoint. | Platform-level introspection, not a product capability. | Capabilities handler. |
| `api/internal/testutil/` | Cross-domain test harnesses and fakes. | Used by unrelated domains; domain fakes stay domain-local. | API tests. |
| `ui/src/test-utils/` | Cross-feature render helpers, a11y helpers, and model tests. | Used by unrelated UI features. | UI tests. |

Time comes from a `Now` function that each domain is given, so its tests can let hours
pass without sleeping.

If shared infrastructure starts using product vocabulary, move that
piece back into the owning domain or split a new domain first.

## Extension Rules

Add product behavior by adding or updating the owning domain, not by
growing generic buckets.

For a normal proto-backed domain:

1. Add proto messages and service methods under
   `packages/proto/schemas/compute-manager/v1/<domain>/`.
2. Add API domain code under `api/internal/<domain>/`.
3. Add transport code under `api/handlers/<domain>/`.
4. Register its schema and endpoints in `api/internal/modules/registry.go`, and put it
   together in `api/internal/app`.
5. Add CLI commands under `cli/domains/<domain>/` and in `cli/manifest.json`.
6. Add the page under `ui/src/pages/`, and parts that System Monitor needs too in
   `packages/compute-ui`. See [UI-ARCHITECTURE.md](UI-ARCHITECTURE.md).
7. Run `make endpoints`, and update strings, tests, `requirements/` and
   `docs/manifest.json`.

Never edit generated files. Change dependencies through Scenario Dependency Analyzer.

For detailed product ownership, update [`DOMAINS.md`](DOMAINS.md).
For persistence and retention, update [`DATA.md`](DATA.md). For
temporal behavior, update [`FLOWS.md`](FLOWS.md).

## Architecture Maturity

Everything in [PRD.md](../../PRD.md) but the proof on a real provider is built.
[The requirements](../../requirements/README.md) name what proves each target, and
[PROBLEMS.md](../internal/PROBLEMS.md) what stays open.

## Intentional Deviations

| Date | Deviation | Reason | Revisit Trigger |
|---|---|---|---|
| 2026-09-03 | The provider interface has no stop, snapshot or reset, unlike the shape used by the existing local-virtual-machine provider seam elsewhere in the fleet. | Stop, snapshot and reset were shaped by local virtual machines where stopping is free. On most cloud providers a stopped instance still bills at the full rate. | A provider whose stopped instances genuinely cost nothing, and a workload that needs suspension rather than destruction. |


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

Every durable scenario document should be registered in
`docs/manifest.json`. Put deep domain-specific documentation under
`docs/domains/<domain>/` when `DOMAINS.md` would become noisy.

## Cross-References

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
