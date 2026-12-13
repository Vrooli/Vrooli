# Product Requirements Document

> Scenario: api-library
> Template: Canonical PRD v2.0
> Last Reviewed: 2026-12-13

The curated source map is in [`docs/concepts/DOMAINS.md`](docs/concepts/DOMAINS.md).
Tracked implementation requirements are in [`requirements/index.json`](requirements/index.json).

## 🎯 Overview

API Library is the searchable inventory for API records, built-in integration
capabilities, attributed external directories, model rates, and integration
guidance. PostgreSQL keyword search is the default for local records. The
directory also supports built-in MCP and scholarly capabilities, plus external
community and OpenAPI leads with source attribution and trust labels.

**Purpose:** Give operators and research workflows one searchable place to find
APIs and integration tools while keeping listing provenance, configuration
metadata and live provider health distinct.

Integration Hub owns saved provider connections, credential authority, live
provider checks, and public MCP protocol/call status. API Library's local
`configured` metadata is an operator-maintained inventory field; it does not
prove that a key exists, works, or is accepted by a provider. The API Library
health endpoint checks its own API and database. Directory source checks report
snapshot freshness and attribution, not provider availability.

## Operational targets

Requirement IDs remain stable for linked tests and evidence. Current status is
maintained in `requirements/index.json`.

### 🔴 P0 – Must ship for viability

- [x] OT-P0-001 | API metadata inventory | Store and retrieve API metadata, endpoints, pricing, rate limits and authentication methods.
- [x] OT-P0-002 | Searchable API inventory | Provide PostgreSQL keyword search; Qdrant semantic search is an optional accelerator.
- [x] OT-P0-003 | Configuration inventory | Record manually declared local configuration state without storing secrets or claiming provider verification.
- [x] OT-P0-004 | Integration guidance | Capture notes, gotchas and code examples for maintainers.
- [x] OT-P0-005 | Research intake | Accept discoveries from a configured research-assistant service.
- [x] OT-P0-006 | Metadata lineage | Track source URLs and record timestamps.
- [x] OT-P0-007 | Scenario API | Expose REST operations for catalog search and supported record management.
- [x] OT-P0-008 | Operator interface | Provide a web UI for searching and managing the local API inventory and browsing the integration directory.

### 🟠 P1 – Should have post-launch

- [x] OT-P1-001 | Optional Redis cache | Use Redis when configured and retain the uncached path when unavailable.
- [x] OT-P1-002 | Pricing refresh | Refresh additional provider pricing from reviewed source URLs. Current automated rates cover OpenRouter only.
- [x] OT-P1-003 | Cost estimates | Estimate usage cost from the recorded usage profile and available rates.
- [x] OT-P1-004 | Categories and tags | Maintain catalog classification and filtering.
- [x] OT-P1-005 | Version history | Record API version changes and migration metadata.
- [x] OT-P1-006 | Integration recipes | Store code examples and integration guidance with provenance.
- [x] OT-P1-007 | Catalog lifecycle status | Track declared active, beta, deprecated and sunset states. These are catalog metadata, not live provider health.
- [x] OT-P1-008 | Export | Export filtered catalog records as JSON or CSV.

### 🟢 P2 – Future / expansion

- [x] OT-P2-001 | Comparison | Compare selected APIs across supported catalog fields.
- [x] OT-P2-002 | Usage analytics | Summarize recorded usage and recommendations.
- [x] OT-P2-003 | Change webhooks | Notify subscribers about supported catalog changes.
- [x] OT-P2-004 | Code generation | Generate client templates from supported auth and API metadata.
- [x] OT-P2-005 | Health and status ownership | Report API Library/database readiness and directory-feed freshness here; route credential/provider and public MCP health to Integration Hub without duplicating provider monitors.

## 🧱 Tech Direction Snapshot

**Preferred architecture:** A small Go REST service with PostgreSQL as the
durable catalog, optional accelerators behind explicit boundaries, and a React
operator UI. Search endpoints remain useful when semantic services are absent.

- PostgreSQL owns local records and keyword search.
- Qdrant and an embedding provider are optional; ordinary search works without them.
- Redis is optional; cache failure leaves the primary catalog path available.
- Publisher snapshots are bounded, attributed inputs. Their presence does not certify listing claims or provider health.
- Integration Hub is the single operator surface for provider connections and MCP health evidence.
- Scenario lifecycle owns service startup. `GET /health` is local readiness, not an external provider probe.
- Database-backed tests require explicit disposable test-service configuration; they do not fall back to shared production services.

## 🤝 Dependencies & Launch Plan

- PostgreSQL is required for the local API catalog and search.
- Qdrant and the embedding provider are optional; keyword search remains available without them.
- Redis is optional and is disabled in the current service manifest.
- Integration Hub owns provider credentials, checks and MCP health; API Library owns directory attribution and catalog records.
- Build order: catalog and source snapshots, federated integration search, then operator workflows and pricing expansion.
- Database tests use an explicitly configured disposable test database and never fall back to production data.

## 🎨 UX & Branding

**Accessibility:** Keep search and integration browsing keyboard-operable and
label source, trust and configuration state in text. WCAG conformance has not
been independently qualified.

Keep the local API inventory and external integrations directory searchable from
one place. Show provenance, trust and freshness for external listings. Keep
credential management and live provider checks in Integration Hub, and make
that boundary clear wherever a configured flag or directory result appears.
Use the shared component system and keyboard-accessible controls; full WCAG
conformance has not been independently qualified.
