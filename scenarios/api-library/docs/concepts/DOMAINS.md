# Domains — API Library

This inventory is the canonical map of API Library product responsibilities.
Update it when ownership or source boundaries change.

## Domain Inventory

| Domain | Responsibility | Primary Archetype | Owns Data | Surfaces | Source Paths |
|---|---|---|---|---|---|
| api | Own searchable API records, catalog workflows, code generation, recipes, version history, lifecycle status, structured export, and API/database readiness and status ownership. | workflow | Local API metadata, versions, recipes, notes, webhooks, and usage projections. | API routes, CLI operations, operator UI | `api/main.go`, `api/main_test.go`, `api/comprehensive_test.go`, `api/integration_test.go`, `api/catalog_mutations.go`, `api/costs.go`, `api/costs_test.go`, `api/codegen.go`, `api/recipes.go`, `api/recipes_test.go`, `api/recommendations.go`, `api/recommendations_test.go`, `api/version_history_test.go`, `api/status_test.go`, `api/export_test.go`, `api/snippets_handlers.go`, `api/snippets_handlers_test.go`, `api/webhook_http.go`, `api/webhooks.go`, `api/webhooks_test.go`, `api/internal/api/` |
| discovery | Project built-in integration capabilities and attributed external provider and OpenAPI listings into searchable directory results; own directory-feed freshness and status. | query | Bounded, pinned community and OpenAPI snapshots; trust labels are derived from source ownership, not listing claims. | Integration directory API, CLI and UI | `api/internal/discovery/`, `api/directory_checks_test.go` |
| modelrates | Project public model pricing into precise, versioned rates and serve refresh and comparison workflows. | workflow | Model-rate snapshots, deltas and refresh state. | Model-rate API, CLI and UI | `api/internal/modelrates/`, `api/model_rates_test.go`, `cli/domains/catalog/rates_test.go`, `ui/src/ModelRates.jsx`, `ui/src/App.test.jsx` |

## Ownership boundaries

- Integration Hub owns saved connections, secret authority, provider checks and
  MCP protocol/call status. The API Library's local configuration metadata
  does not establish provider connectivity.
- The discovery domain owns source attribution and directory snapshot
  freshness. Community and OpenAPI records remain unreviewed until independently
  reviewed.
- `api/internal/feeds/` supplies shared bounded persistence and scheduling
  mechanics to discovery and model rates. It is shared infrastructure, not a
  product domain; each consumer owns its feed projection and meaning.
- PostgreSQL keyword search is the default for local API records. Qdrant and
  Redis are optional accelerators with a working primary path when absent.

## Non-domains

- `api/main.go` composes routes and lifecycle-owned workers; domain behavior
  remains in its owning package.
- `api/internal/feeds/` is the shared feed lifecycle mechanism used by the
  discovery and model-rate domains.
- The operator UI presents API Library and directory capabilities but does not
  own API metadata or provider credentials.
- Publisher supplied directory data cannot configure credentials or register
  executable integrations.

## Cross-references

- [`../../PRD.md`](../../PRD.md) — product outcomes and ownership contract
- [`../../requirements/index.json`](../../requirements/index.json) — imported
  requirements registry
- [`../../README.md`](../../README.md) — operator and developer usage
