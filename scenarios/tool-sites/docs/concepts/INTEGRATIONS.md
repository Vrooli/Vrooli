# Integrations — Tool Sites

This document is the canonical dependency contract for resources, other scenarios, and third-party services used by Tool Sites. Tool Sites composes existing owners; it must not create a second checkout, order, receipt, entitlement, analytics or offer owner.

## Dependency Inventory

| Dependency | Type | Required? | Used By | Contract | Failure Behavior |
|---|---|---|---|---|---|
| SQLite | embedded storage | yes | releases domain, API persistence | API Core storage resolves the scenario-owned database path. | API reports unhealthy if the database is unreachable. |
| API Core storage contracts | shared package | yes | releases immutable artifacts and mutable runtime files | Use the existing shared storage/blob contract; no global storage resource is created. | Typed storage-unavailable error; no partial release is marked deployed. |
| Vrooli lifecycle | local platform | yes | API, UI, CLI | `.vrooli/service.json`, Makefile/lifecycle targets. | Scenario starts through lifecycle; healthy checks report dependency state. |
| Offer Desk | optional scenario peer | no | releases offer/version and scope identity | Read/reference the ordinary offer id and version; Offer Desk remains canonical for offers, scope and terms. | Release remains unverified/typed unavailable for buyer action; Tool Sites does not invent an offer or copy offer definitions. |
| Landing Page Business Suite (LPBS) | optional scenario peer | no | releases primary-action checkout join | Existing PS2 service-order operation; pass only supported offer id/version and LPBS site/visit attribution. | Typed unavailable result; stop before checkout; no local fallback, charge, order, receipt or entitlement is created. |
| SEO Optimizer / SP6 | optional scenario owners | no | future search qualification and public-release evidence | Read-only qualification boundary; owned by their existing scenarios. | Private release review stays available; public/search claims remain explicitly unavailable. |
| browser-automation-studio / device-control | not first-slice dependency | no | future recipient/phone rehearsal | Do not add until an approved first-slice rehearsal needs a browser or device session. | Keep private synthetic evidence and local user journeys truthful. |

## Vrooli Resources

| Resource | Status | Reason | Revisit Trigger |
|---|---|---|---|
| None | not-applicable | Tool Sites uses its scenario-owned SQLite database and existing API Core storage contracts in the first slice. | A real deployment tier requires a shared resource; add through Scenario Dependency Analyzer and an explicit owner decision. |

## Scenario Dependencies

| Scenario | Status | Reason | Contract |
|---|---|---|---|
| `offer-desk` | optional (`try_start`) | Canonical offer/scope identity and version for a release. | Reader uses the offer id/version; unavailable is surfaced and never replaced by local offer state. |
| `landing-page-business-suite` | optional (`try_start`) | Existing PS2 checkout, order, receipt, entitlement and delivery owner. | The exact visible action calls the supported PS2 operation; unavailable stops before checkout. |
| `seo-optimizer` | deferred | Future public search qualification owner. | Read-only qualification evidence when a public release is separately authorized. |
| `search-and-web-presence` / SP6 | deferred | Future search-presence owner. | Read-only site qualification evidence; never duplicated locally. |

The optional peers are declared in `.vrooli/service.json` with `required: false`, `startup_policy: try_start` and explicit degraded behavior. No Go package import crosses scenario boundaries: call owners through their supported Connect/HTTP/CLI contracts.

## Third-Party Services

| Service | Status | Reason | Contract |
|---|---|---|---|
| Payment provider / Stripe | not-owned | Checkout and payment provider remain with LPBS. | Tool Sites never holds provider keys or creates charges; it only passes the supported buyer-action boundary to LPBS. |
| Public hosting/indexing provider | deferred | First slice is private and synthetic only. | No public deployment, indexing request or public URL exposure. |

## Failure Modes

| Dependency | Failure Signal | Expected Behavior | Tests |
|---|---|---|---|
| SQLite / API Core storage | ping/storage error | `/health` reports unhealthy dependency; release build/deploy refuses without marking deployed. | health handler and storage seam tests |
| Offer Desk | peer unavailable, missing offer/version | Return typed unavailable or invalid-offer result; no release buyer-action claim. | offer-binding refusal tests |
| LPBS PS2 | peer unavailable, rehearsal/test mode unavailable | Return typed unavailable and stop before checkout; no fallback or local order state. | action-join unavailable tests |
| Duplicate/stale callback | duplicate event or stale version/offer | One accepted outcome for duplicates; stale/wrong offers refused with no durable effects. | idempotency/refusal integration tests |

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system boundaries
- [`DATA.md`](DATA.md) — storage ownership
- [`../reference/configuration.md`](../reference/configuration.md) — environment and service manifest
- [`../operations/DEPLOYMENT.md`](../operations/DEPLOYMENT.md) — deployment readiness
