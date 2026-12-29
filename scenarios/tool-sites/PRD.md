# Product Requirements Document (PRD)

> **Template Version**: 2.0
> **Canonical Reference**: `/scenarios/business-health/docs/reference/canonical-prd-template.md`
> **Validation**: Enforced by `business-health` (the test-genie `business` phase)
> **Policy**: Generated once and treated as read-only (checkboxes may auto-update)

## 🎯 Overview
- **Purpose**: Tool Sites is the owner of original custom site structure and immutable private releases. It builds, previews, deploys, rolls back and attributes the visible buyer action of a site without owning offers, checkout, receipts, entitlements, analytics or delivery; those remain with their existing owners.
- **Primary users/verticals**: Internal site operators and agents producing custom service, self-serve and bundle sites for O1 freelance work and O14 small paid online services; future recipient clients receiving a rebuildable site bundle.
- **Deployment surfaces**: Direct operator UI for release review, Go Connect/API service, reusable CLI for import/build/inspect/deploy/rollback, and programmatic contract for producers and recipient tooling.
- **Value promise**: A release becomes an inspectable, hash-bound artifact with a known last-good rollback target and an exact buyer-action join to the existing LPBS checkout owner. No second checkout, offer, receipt or storage owner is introduced.

## 🎯 Operational Targets

### 🔴 P0 – Must ship for viability
- [ ] OT-P0-001 | Immutable release manifest and build | A fresh owner build creates an immutable, hash-bound private release from ordinary offer input and retains the intended custom phone/desktop site structure.
- [ ] OT-P0-002 | Preview, private deploy, rollback and served-hash readback | Preview, private deploy, deliberate failed release, exact rollback, revised deploy and served-hash readback are all recorded with durable release receipts.
- [ ] OT-P0-003 | Exact LPBS PS2 buyer-action join | The visible primary action on a release reaches the existing LPBS PS2 service-order operation with the exact Offer Desk offer/version and supported site/visit attribution; the LPBS receipt joins to the exact delivered artifact or entitlement, and wrong-offer, stale-version and duplicate-callback cases refuse or replay safely.
- [ ] OT-P0-004 | Honest unavailable and owner-boundary behavior | When Offer Desk, LPBS or required approved dependencies are unavailable, Tool Sites returns a typed unavailable result and stops before checkout; Tool Sites never creates a second payment, order, entitlement, analytics, offer or storage owner.

### 🟠 P1 – Should have post-launch
- [ ] OT-P1-001 | Recipient-only bundle rebuild and recovery | A recipient receives only the client bundle and independently rebuilds, edits with the named tool, deploys, fails safely, restores and verifies the exact final release without rescue.
- [ ] OT-P1-002 | New-session phone journey and release review UX | A new-session phone journey verifies the private action and recovery, and the release review UI exposes loading, empty, error, unavailable and rollback states for the exact release.

### 🟢 P2 – Future / expansion
- [ ] OT-P2-001 | Additional release profiles and supported deployment tiers | Additional site profiles or supported deployment tiers follow the same release, attribution and recovery contract without creating parallel owner state.
- [ ] OT-P2-002 | Reusable producer and qualification evidence | Future producers and F20 recipient trials reuse the versioned release manifest and evidence surface instead of building another site generator or checkout owner.

## 🧱 Tech Direction Snapshot
- **Preferred stacks / frameworks**: Go API with Connect-RPC generated from proto contracts, Go-native CLI, React/Vite direct UI using the shared component library, and per-domain SQLite with API Core storage contracts for immutable artifacts.
- **Data + storage expectations**: Release records and state live in the scenario-owned SQLite database; immutable release artifacts and mutable runtime files use existing API Core storage contracts. No global storage resource is created for Tool Sites.
- **Integration strategy**: Offer Desk owns the ordinary offer/scope identity and version. LPBS owns PS2 checkout, order, receipt, entitlement and delivery. SEO Optimizer and SP6 own search qualification. Tool Sites passes only the supported offer id/version and attribution to those owners and returns typed unavailable if they are unavailable.
- **Non-goals / guardrails**: No new global resource, site generator, payment/order/entitlement/analytics/offer owner, public release, indexing request, real buyer, message, charge, credential or client data in the first slice; no F18/F19/F20 holdout opening; one-slice passage is not full F19 qualification.

## 🤝 Dependencies & Launch Plan
- **Required resources**: None external for the first slice; local SQLite through the scenario-owned API Core path.
- **Scenario dependencies**: Optional Offer Desk for offer/version and scope identity; optional Landing Page Business Suite (LPBS) for the existing PS2 service-order operation and receipt/entitlement join. Both must be declared optional in `.vrooli/service.json` with explicit degraded behavior; unavailable dependencies never fall back to a local checkout or fake receipt.
- **Operational risks**: Wrong or stale offer versions must have no durable effects; duplicate callbacks must not duplicate accepted outcomes; absent LPBS rehearsal dependencies must stop before checkout; synthetic evidence must never be reported as real buyer demand or payment.
- **Launch sequencing**: Foundation and truthful contracts → immutable release domain and manifest contract → preview/deploy/fail/rollback/served-hash private slice → LPBS PS2 buyer-action join and refusal/idempotency proofs → recipient bundle transfer and new-session phone proof → evidence, official F19 verifier boundary and handoff.

## 🎨 UX & Branding
- **Look & feel**: Calm evidence-oriented release workspace with clear release identity, state, hash/proof evidence and last-good rollback target; restrained visual language using the installed `vrooli-default` kit.
- **Accessibility**: Meet WCAG 2.2 AA for keyboard navigation, focus visibility, semantic regions, contrast, reduced motion, loading/error/empty-state announcements and phone-width layouts.
- **Voice & messaging**: Use precise release, proof, preview, private deploy, rollback and unavailable language; always distinguish a private synthetic release from a public site, real buyer action or qualified client handoff.
- **Branding hooks**: Use the generated shell and design tokens; keep the seeded PWA/branding assets valid and replace generic icons through the brand owner when a real Tool Sites mark is chosen.

## 📎 Appendix
- Governed plan: `tool-sites-owner-route` (Plan Manager) — Tool Sites owner route and LPBS buyer action.
- Approved decision: `F19-TOOL-SITES-OWNER-ROUTE` build (operator, 2026-12-15) in the `freelance-workflow-readiness` research topic.
- Owner-route brief: `/home/matthalloran8/.vrooli/research/topics/freelance-workflow-readiness/work/F19-TOOL-SITES-OWNER-ROUTE/BRIEF.md`.
- Current status: foundation scaffold generated from `react-vite`; release domain, API/CLI/UI implementation and vertical-slice evidence remain future phases.
