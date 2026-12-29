# Domains — Tool Sites

This document is the canonical map of product capabilities, bounded contexts, and ownership for Tool Sites.

## Domain Inventory

| Domain | Responsibility | Purpose | Owns Data | Primary Archetype | Secondary Traits | Glossary | Source Paths |
|---|---|---|---|---|---|---|---|
| health | Report runtime readiness and dependency reachability. | Expose API/database readiness and show the UI can read live backend state. | No product data. | reporting | query | HealthHandler | `api/handlers/health/`, `ui/src/features/health/` |
| releases | Own original site release structure, immutable release manifests, private preview/deploy/rollback, served-hash receipts and the visible primary-action attribution contract to LPBS. | Make an exact site release reviewable, reproducible, recoverable and safely attributable without duplicating checkout, offer, receipt or entitlement ownership. | Release manifests, immutable artifacts, release state/events, deploy and rollback receipts, action-attribution facts. | service | orchestration, provider seam | Release, ReleaseVersion, PrimaryAction, RollbackTarget | `api/internal/releases/`, `api/handlers/releases/`, `cli/domains/releases/`, `ui/src/features/releases/`, `packages/proto/schemas/tool-sites/v1/releases/` |

<!-- EXAMPLE-DOMAIN:notes START -->
### Example domain — `notes` (removed by `template-manager detemplate`)

The template ships `notes` as a worked CRUD vertical slice with a binary upload exception. It is **not** Tool Sites product scope. Copy its implementation shape for the real `releases` domain, prove the release domain green, then remove every fenced example with `template-manager detemplate tool-sites`.

| Domain | Responsibility | Purpose | Owns Data | Primary Archetype | Secondary Traits | Glossary | Source Paths |
|---|---|---|---|---|---|---|---|
| notes | Worked CRUD reference with attachment upload exception. | Demonstrate the expected vertical slice for a real domain. | Notes and attachment metadata. | crud | service | Note, Attachment | `api/internal/notes/`, `api/handlers/notes/`, `cli/domains/notes/`, `ui/src/features/notes/`, `packages/proto/schemas/tool-sites/v1/notes/` |
<!-- EXAMPLE-DOMAIN:notes END -->

## Domain Details

### health

- Purpose: expose API/database readiness and show the UI can read live backend state.
- Primary archetype: reporting / query.
- Owns: health response construction and dependency status mapping.
- Does not own: product data, business rules, or release behavior.
- API: `api/handlers/health/`.
- CLI: built-in health/status command through cli-core.
- UI: `ui/src/features/health/HealthCard.tsx`.
- Storage: none; probes configured database reachability.
- Related docs: [`../reference/api-endpoints.md`](../reference/api-endpoints.md).

### releases

- Purpose: own the complete private lifecycle of an original Tool Sites release and the exact contract for its visible primary action.
- Primary archetype: service / domain state machine with an immutable-artifact storage seam.
- Secondary traits: orchestration of build, preview, deploy, rollback and served-hash verification; provider seam to existing Offer Desk and LPBS PS2 owners.
- Owns:
  - Release identity/version and source-input digests.
  - Ordinary Offer Desk offer id/version and terms references (ids only; Offer Desk is the offer/scope source of truth).
  - Proof/evidence digest references, primary-action contract, served document/asset hashes, build identity and last-good rollback target.
  - Release state (draft/built/previewed/deployed/failed/rolled-back/retired), deploy/rollback receipts and action-attribution records.
  - Private preview and site-serving routes for an exact release.
- Does not own:
  - Offer definitions, scope or pricing (Offer Desk).
  - Checkout, orders, receipts, entitlements or delivery (LPBS PS2).
  - Search qualification/SEO verdicts (SEO Optimizer and SP6).
  - Global storage resources, analytics warehouses or buyer CRM data.
- API: `api/internal/releases/`, `api/handlers/releases/`.
- CLI: `cli/domains/releases/` — import/build/inspect/preview/deploy/rollback.
- UI: `ui/src/features/releases/` — release review workspace with loading, empty, error, unavailable and rollback states.
- Storage: domain-owned SQLite schema in `api/internal/releases/schema.sql`; immutable artifacts and mutable runtime files through API Core storage contracts.
- Requirements: `requirements/01-must-ship/module.json`, `02-post-launch/module.json`, `03-future/module.json`.
- Related docs: [`ARCHITECTURE.md`](ARCHITECTURE.md), [`FLOWS.md`](FLOWS.md), [`DATA.md`](DATA.md), [`INTEGRATIONS.md`](INTEGRATIONS.md).

## Shared Concepts

| Concept | Meaning | Owner |
|---|---|---|
| Release | An immutable, hash-bound site artifact plus its manifest/state and rollback target. | `releases` domain |
| Primary action | The visible action on a release, bound to an exact offer id/version and handled by LPBS PS2. | `releases` owns the binding; LPBS owns the action outcome |
| Surface | API, UI, CLI, or contract layer exposing the same release capability. | `ARCHITECTURE.md` |
| Seam | Test-substitutable boundary wired once in production (storage, Offer Desk, LPBS, clock). | `../internal/SEAMS.md` |
| Requirement | Implementation-facing measurement tied to the PRD. | `requirements/` |

## Deferred Domains

| Candidate Domain | Why Deferred | Revisit Trigger |
|---|---|---|
| Site authoring/design studio | The first slice imports an existing original site/offer release contract; it does not build a new site generator. | A separate approved authoring capability is scoped and reuse of existing design owners is evaluated. |
| Analytics/public SEO dashboard | Search qualification is owned by SEO Optimizer and SP6; private analytics is out of first-slice scope. | Real search/public release evidence is explicitly authorized. |

## Non-Domains

These are important but should not become product domains:

- `api/internal/server/` — HTTP composition substrate.
- `api/internal/module/` and `api/internal/modules/` — shared module descriptor/registry.
- `api/internal/database/` — cross-cutting database infrastructure.
- `api/internal/testutil/` — cross-domain test harnesses.
- `ui/src/components/` and `ui/src/test-utils/` — shared presentation/test support.
- Checkout, order, entitlement, receipt, offer definition, analytics, search-ranking and public-release policy remain with their existing owners.

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system shape and extension rules
- [`FLOWS.md`](FLOWS.md) — workflows and state transitions
- [`DATA.md`](DATA.md) — data ownership and storage
- [`INTEGRATIONS.md`](INTEGRATIONS.md) — dependency contracts
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — boundary registry
- [`../internal/TESTING.md`](../internal/TESTING.md) — test strategy
