# Domains — API Library

## Domain Inventory

| Domain | Responsibility | Purpose | Owns Data | Primary Archetype | Secondary Traits | Glossary | Source Paths |
|---|---|---|---|---|---|---|---|
| Catalog | Search and retrieve API and integration metadata. | Provide a searchable and manageable inventory with provenance. | Normalized catalog records and provenance. | service | query | API, Catalog, Provider | `api/catalog_mutations.go`, `api/catalog_handlers.go`, `api/search.go`, `api/search_handlers.go`, `api/catalog_reports.go`, `api/api_versions.go`, `api/codegen.go`, `cli/domains/catalog/`, `cli/domains/apis/`, `cli/domains/search/`, `cli/domains/compare/`, `cli/domains/export/` |
| Discovery | Fetch and normalize external indexes. | Expand catalog coverage from attributed external indexes. | Source revision and refresh receipts. | service | aggregation | Discovery, Source, Attribution | `api/internal/discovery/`, `api/feed_services.go`, `api/directory_checks.go`, `cli/domains/catalog/` |
| Persistence | Provide the shared database access and PostgreSQL value-adapter boundary used by functional domains. | Keep SQL operations and database-specific conversions behind one governed infrastructure boundary. | No catalog records; implements persistence for Catalog, Research, and Rates. | infrastructure | service | Persistence, Repository, PostgreSQL, SQL | `api/internal/repository/`, `api/internal/postgres/` |
| Presentation | Compose the operator interface for catalog discovery, research, and pricing workflows. | Provide one accessible browser surface while preserving the owning domains' data and operations. | No domain data; holds transient UI state and delegates to Catalog, Research, and Rates. | service | query | Console, Integration Directory, Catalog | `ui/src/` |
| Research | Save notes, recipes, snippets, webhooks, and usage observations. | Preserve integration knowledge and operator usage evidence. | User authored research records. | service | orchestration | Research, Recipe, Snippet, Webhook | `api/research_handlers.go`, `api/recipes.go`, `api/snippets_handlers.go`, `api/webhook_http.go`, `api/webhooks.go`, `api/recommendations.go`, `cli/domains/recipes/`, `cli/domains/snippets/`, `cli/domains/webhooks/`, `cli/domains/recommend/`, `cli/domains/research/` |
| Rates | Track model pricing snapshots. | Provide dated pricing evidence for cost estimation. | Provider pricing history. | provider | aggregation | Rate, Cost, Model | `api/internal/modelrates/`, `api/costs.go`, `cli/domains/cost/`, `cli/domains/recommend/` |

## Shared Substrate

- `api/main.go` — process composition, routing, startup, and health lifecycle.
- `api/internal/discovery/` — shared external catalog normalization used by catalog refresh and research discovery.
- `api/internal/feeds/` — shared external-feed transport and parsing support.
- `api/internal/httpjson/` — shared HTTP JSON response helpers.
- `api/internal/api/` — shared API schema and migration assets.
- `api/internal/testutil/` — test-only support.
- `cli/internal/` — shared CLI runtime and cross-domain command wiring.

## Non-Domains

- `api/comprehensive_test.go` — API contract coverage across catalog and research domains.
- `api/integration_test.go` — API integration behavior coverage.
- `api/main_test.go` — lifecycle, health, and research integration tests.
- `api/costs_test.go` — pricing and comparison behavior tests.
- `api/directory_checks_test.go` — external source check behavior tests.
- `api/export_test.go` — catalog export behavior tests.
- `api/model_rates_test.go` — provider rate behavior tests.
- `api/recipes_test.go` — recipe domain tests.
- `api/recommendations_test.go` — recommendation and code generation behavior tests.
- `api/status_test.go` — catalog lifecycle status tests.
- `api/version_history_test.go` — version history tests.
- `api/webhooks_test.go` — webhook behavior tests.
- `ui/src/App.test.jsx` — operator console behavior tests.
- `ui/src/App.a11y.test.jsx` — operator console accessibility tests.

## Ownership Boundaries

Credential Authority owns provider secrets. Integration Hub owns live connections and provider health. API Library owns discovery metadata and research records; it never executes imported listings automatically.
