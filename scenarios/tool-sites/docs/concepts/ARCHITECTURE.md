# Architecture — Tool Sites

## Scenario Purpose

Tool Sites owns original custom site structure and immutable private site releases. It turns ordinary offer input and proof/evidence references into a release that can be previewed, privately deployed, intentionally failed, rolled back exactly and attributed to the existing LPBS buyer-action owner. It does not own offers, checkout, orders, receipts, entitlements, delivery, analytics or search ranking.

## Scenario Shape

- **API** (`api/`): Go Connect-RPC service with domain-first `releases` bounded context under `api/internal/releases/`, transport modules under `api/handlers/releases/`, and health reporting under `api/handlers/health/`.
- **CLI** (`cli/`): Go-native commands for the release domain (import/build/inspect/preview/deploy/rollback) and report-shaped output; installed through the declared lifecycle CLI boundary.
- **UI** (`ui/`): React/Vite operator UI using the shared component library shell and design tokens; the release workspace owns review/list/detail states (loading, empty, partial, error, unavailable, rollback).
- **Contracts**: Proto/Connect methods are the default transport; immutable release artifacts and mutable runtime files use API Core storage contracts, never a new global storage resource.

## System Boundaries

| Owner | Owns | Tool Sites relationship |
|---|---|---|
| Tool Sites `releases` domain | Release identity/version, source/proof digests, Offer Desk offer/version references, primary-action binding, build identity, served hashes, deploy/rollback state/receipts and attribution records. | Source of truth for the release and its private serving boundary. |
| Offer Desk | Ordinary offer/scope identity, version, terms and offer definitions. | Read/reference only by exact offer id/version; never duplicated locally. |
| LPBS (PS2) | Checkout, order, receipt, entitlement, delivery and buyer-action outcome. | The visible primary action reaches the existing PS2 operation; Tool Sites stores only the binding/attribution reference and typed outcome. |
| SEO Optimizer / SP6 | Search qualification and public SEO evidence. | Deferred read-only qualification boundary; no local ranking or public-release claim. |
| API Core storage | Scenario-owned storage path and immutable artifact/file contracts. | Used for release records and artifacts; no parallel global resource. |

## Contracts And Data Flow

1. Import/read ordinary offer id/version and supplied original site structure/proof input.
2. Build an immutable site artifact + manifest; compute source/artifact hashes, preserve intended phone/desktop structure and set the last-good rollback target.
3. Preview privately; deploy privately only after manifest checks pass.
4. On a deliberate failed release, keep the last-good target and execute exact rollback; revised deploy records new hashes and served-hash readback.
5. Bind the visible primary action to exact Offer Desk offer/version and LPBS attribution; when the user acts, call only the supported LPBS PS2 boundary. Wrong-offer/stale-version/duplicate callbacks are refused or replayed in the release domain.
6. Recipient bundle contains only the client source/manifest/build/restore instructions; recipient rebuild/edit/deploy/fail/restore produces independent evidence.

## Shared Infrastructure

- SQLite via the generated scenario database path and per-domain schema.
- API Core storage contracts for immutable artifacts and mutable runtime files.
- Shared UI component library shell/tokens, i18n and accessibility primitives.
- Shared Go CLI core and generated Connect clients; no literal REST paths without documented REST exception.

## Extension Rules

- New release behavior belongs in `api/internal/releases/` with proto/API/transport, CLI and UI vertical slices completed in that order.
- New owners must be added as typed optional peers in `.vrooli/service.json` and documented in `INTEGRATIONS.md`; never duplicate offer, checkout, receipt, entitlement, analytics or storage ownership.
- Keep state machines in `FLOWS.md` and data ownership in `DATA.md`; update decisions in `../internal/DECISIONS.md` for durable tradeoffs.

## Architecture Maturity

Foundation scaffold generated from `react-vite`; truthful foundation docs and contracts authored on 2026-12-15. Release domain implementation, API/CLI/UI vertical slice, LPBS PS2 join and evidence remain planned under Plan Manager plan `tool-sites-owner-route`; no runtime capability is claimed yet.

## Intentional Deviations

- The generated `notes` example domain remains temporarily as the only working vertical slice until the real `releases` domain is green; `template-manager detemplate tool-sites` will remove the example only after that proof.
- No global storage resource is declared; the first slice uses per-domain SQLite and API Core storage contracts.

## Documentation Architecture

Keep one source per concern: domain ownership in `DOMAINS.md`, data ownership in `DATA.md`, flows in `FLOWS.md`, dependencies in `INTEGRATIONS.md`, durable decisions in `../internal/DECISIONS.md`, and operational detail in the remaining docs.

## Cross-References

- [Scenario integrations](INTEGRATIONS.md)
- [Scenario data](DATA.md)
- [Scenario domains](DOMAINS.md)
- [Scenario flows](FLOWS.md)
- [Durable decisions](../internal/DECISIONS.md)
