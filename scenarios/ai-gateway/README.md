# AI Gateway

Policy-driven AI inference gateway for routing scenario AI requests across local and hosted providers

This scenario is Vrooli's policy-driven AI inference gateway. It exposes
provider-neutral API, CLI, UI, and Test Genie conformance surfaces while
delegating concrete provider credentials and model catalogs to the
`resource-ollama`, `resource-openrouter`, `resource-orcarouter`,
`resource-prose`, `resource-abliteration`, `resource-subq`,
`resource-pii-detector` and `resource-ollaya` resources.

The public feature-route contract is documented in
[`docs/reference/feature-routes.md`](docs/reference/feature-routes.md). That
document owns request paths and their relation to the LPBS feature contract;
this README remains the scenario entry point.

The gateway exposes inference capabilities over one role catalog and candidate walk:

- **Typed inference** (`inference run`): a generative model produces a value
  that is validated against a JSON Schema. Use it when the answer needs
  reasoning, extraction, or prose.
- **Decide** (`inference decide`): a non-generative decision model answers
  typed `choice`, `score` and `noul` questions with calibrated probabilities in
  one forward pass, locally first (Laya via `resources/ollaya`), hosted Jev or
  Clef when their keys are provisioned, and an enum LLM fallback for
  choice-only sets. Use it for closed-set judgments at volume. See
  [`docs/reference/decisions.md`](docs/reference/decisions.md).

- Go API (`api/`)
- React + TypeScript + Vite UI (`ui/`)
- CLI wrapper (`cli/`)
- Lifecycle + health wiring (`.vrooli/service.json`)
- Requirements registry, generated L0 experience contract, and progress log
  (`requirements/`, `experience/`, `docs/internal/PROGRESS.md`)

> **Start here:** open [`docs/START-HERE.md`](docs/START-HERE.md). It
> owns the first-session initialization protocol — charter, requirements,
> domain map, design language, placeholder replacement, and first real
> vertical slice. Run `make orient` for a machine-readable gate status.

## What You Get

- A product charter in [`PRD.md`](PRD.md) that defines AI Gateway as the
  provider-neutral routing and conformance boundary for scenario AI work.
- Requirements modules with concrete `[REQ:...]` anchors for the future
  gateway contract, provider execution, role inventory, routing evidence,
  conformance phase, operator surface, and expansion work.
- Experience specs for the intended operator pages: dashboard, route
  preview, providers/roles, conformance, and policy settings.
- Reference docs for role/profile/policy ownership and the test-genie AI
  conformance maturity ladder.
- Go API (`api/`), Go CLI (`cli/`), and React/Vite UI (`ui/`)
  coordinated through generated proto contracts.
- Lifecycle metadata, Makefile entrypoints, health checks, endpoint
  metadata, testing config, and CLI install wiring.
- Domain-first API shape with per-domain service, repository, schema,
  handler module, mocks, and tests.
- SQLite by default for local evidence/settings. Full-server execution may
  use resource commands; packaged inference uses the resource-owned catalog
  and direct HTTP adapters without requiring resource CLIs or a repository.
- UI/CLI guardrails for i18n, accessibility, API base resolution,
  declarative command args, generated Connect clients, and report-shaped
  output.
- Baseline PWA/native-readiness metadata: web app manifest,
  standalone-mode mobile tags, proxy-safe relative install asset URLs,
  a minimal app-shell service worker, safe-area CSS tokens, and generic
  placeholder icons ready for scenario-specific replacement.
- Root-level `DESIGN.md` plus generated UI token assets from the
  selected design kit.
- Product-specific `experience/` specs for intended AI Gateway routes.
  They are draft intent contracts, not implemented UI claims yet.
- A documentation contract in `docs/manifest.json`, with stubs for
  domains, flows, data, integrations, monetization, deployment,
  runbooks, observability, security, performance, and durable
  decisions.

## Customize Safely

The generated notes example has been removed. The current product surface
is the gateway contract, provider inventory, route preview/execution,
route evidence, AI conformance provider, CLI commands, and operator UI.
When extending it, preserve these durable seams:

- i18n wiring (`SUPPORTED_LOCALES`, `useTranslation`, `setLocale`).
- Accessibility primitives (`role`, `aria-*`, `data-testid` selectors).
- Design tokens (`bg-app-background`, `rounded-panel`, etc.).
- The feature-folder pattern under `ui/src/features/<name>/`.
- The proto → API → CLI → UI vertical-slice shape.

**Connect-RPC is the default transport.** Every domain endpoint goes
through a proto service and generated Connect handlers/clients. If
you find yourself writing `Path: "/api/v1/..."` as a literal string in
an `EndpointDescriptor`, stop — use a proto service method instead.
Codegen rejects literal Paths that lack an explicit `RESTException`
tag; the allowed REST reasons (multipart upload, webhook receiver,
third-party shape, ops probe) are enumerated in
`api/internal/module/module.go`.

[`docs/START-HERE.md`](docs/START-HERE.md) describes the replacement
workflow in full.

## Running The Scenario

```bash
# Build API + UI, install pnpm deps, install scenario CLI
make setup   # wraps `vrooli scenario setup`

# Start API + UI in the background
make start   # wraps `vrooli scenario start`
```

See [`docs/QUICKSTART.md`](docs/QUICKSTART.md) for the full clone-to-running flow.

Run tests with `make test` (which runs `vrooli scenario test`) or invoke
`test-genie execute ai-gateway --preset comprehensive` directly for
finer-grained presets.

## Documentation Map

| Need | Start Here |
|---|---|
| Initialize after generation | [`docs/START-HERE.md`](docs/START-HERE.md) |
| Establish UI design language | `DESIGN.md` at this scenario's root |
| Author UX intent | [`experience/README.md`](experience/README.md) |
| Run the scenario | [`docs/QUICKSTART.md`](docs/QUICKSTART.md) |
| Understand the architecture | [`docs/concepts/ARCHITECTURE.md`](docs/concepts/ARCHITECTURE.md) |
| Map product domains | [`docs/concepts/DOMAINS.md`](docs/concepts/DOMAINS.md) |
| Track workflows, data, and integrations | [`docs/concepts/FLOWS.md`](docs/concepts/FLOWS.md), [`docs/concepts/DATA.md`](docs/concepts/DATA.md), [`docs/concepts/INTEGRATIONS.md`](docs/concepts/INTEGRATIONS.md) |
| Capture monetization and launch strategy | [`docs/business/MONETIZATION.md`](docs/business/MONETIZATION.md), [`docs/business/GO-TO-MARKET.md`](docs/business/GO-TO-MARKET.md) |
| Prepare deployment and operations | [`docs/operations/DEPLOYMENT.md`](docs/operations/DEPLOYMENT.md), [`docs/operations/RUNBOOK.md`](docs/operations/RUNBOOK.md), [`docs/operations/OBSERVABILITY.md`](docs/operations/OBSERVABILITY.md) |
| Write tests | [`docs/internal/TESTING.md`](docs/internal/TESTING.md) |
| Add or update seams/fakes | [`docs/internal/SEAMS.md`](docs/internal/SEAMS.md) |
| Understand roles, profiles, and resource policies | [`docs/reference/roles-profiles-policies.md`](docs/reference/roles-profiles-policies.md) |
| Choose decide vs classify; decision contract and roles | [`docs/reference/decisions.md`](docs/reference/decisions.md) |
| Understand the AI conformance phase | [`docs/reference/validation-provider.md`](docs/reference/validation-provider.md) |
| Configure env vars, ports, CLI config | [`docs/reference/configuration.md`](docs/reference/configuration.md) |
| Add API endpoints | [`docs/reference/api-endpoints.md`](docs/reference/api-endpoints.md) |
| Add CLI commands | [`docs/reference/cli-commands.md`](docs/reference/cli-commands.md) |

## Working Rules

1. **Read [`docs/START-HERE.md`](docs/START-HERE.md) first.** It owns the first implementation workflow.
2. **Run `make orient`** as a progress check — it reports initialization gates from `.vrooli/orientation.json`.
3. **Update `PRD.md` and `requirements/`** before feature work. Operational targets drive code + tests.
4. **Read root `DESIGN.md` before UI work.** Tokens, motion, and status semantics are binding; specific component lists in the design are illustrative — implement everything your scenario actually needs.
5. **Keep `experience/` aligned with routes.** Start at L0, then add priorities, claims, bindings, states, and journeys before flipping pages active.
6. **Update `docs/concepts/DOMAINS.md`** before adding product code.
7. **Keep `docs/manifest.json` accurate.** Durable docs should be registered there with a truthful maturity value.
8. **Append progress entries** to `docs/internal/PROGRESS.md` whenever you land work.
9. **Preserve provider ownership.** Follow the [provider boundary](docs/concepts/ARCHITECTURE.md#provider-boundary): resource commands and packaged HTTP adapters consume owner declarations and credential authority.
10. **Keep boundaries**: only edit within this scenario's directory.

## pnpm Everywhere

This scenario assumes pnpm. If you run another package manager, convert
lockfiles yourself before committing. Scripts use `pnpm` directly (no
`npm` fallbacks) to reduce drift.

## Need Inspiration?

Open `scenarios/browser-automation-studio/` to see the same template
shape taken to completion.

Packaged Gateway builds carry credential-free resource policies and the inference
role catalog. Run `make provider-catalog` after changing their canonical owners;
`make verify-provider-catalog` detects projection drift. Compatible suppliers
without resource wrappers are declarations under `config/suppliers/*.json` with
`id`, `family: openai-compatible`, `locality`, `endpoint`, credential identity/field,
and `policy` (the resource model-policy shape). Duplicate declaration owners are
refused. Proposed rules remain denied until the exact human Hub decision verifies.
The public hosted fallback uses `LPBS_AI_DOOR_URL` and the credential authority's
`vrooli/ai-device:key`; it never forwards a consumer access token as an AI key.

```mermaid
flowchart LR
  App[App owns its prompt] --> Discovery[Call-time peer discovery]
  Discovery --> Full[Compatible full-server Gateway]
  Discovery --> Embedded[Embedded Gateway]
  Embedded --> Local[Local model]
  Embedded --> Own[Own router key]
  Embedded --> Door[LPBS public door with device key]
  Door --> Private[Private hosted Gateway]
  Private --> Supplier[Approved supplier]
```
