# Monetization

Vega belongs to the business suite. Users can monitor a machine, inspect
history, diagnose pressure, compare their computers, plan tasks on them and copy
agent instructions without paying for compute. Linking an existing machine
requires its owner's permission. Vega has no local usage meter.

## When a job needs more capacity

Plan looks at the person's own computers first and never suggests paying while one of
them fits. When nothing does, it shows what to change, when there is room, and computers
to rent with the price and the most it can cost. Looking and reviewing cost nothing.
Renting needs the owner's sign-in and their own provider account or credit.

Vega charges nothing for this and never holds the money or the right to spend.
[Compute Manager](../../../compute-manager/docs/business/MONETIZATION.md) owns the prices,
the monthly limit, the receipts and who bills whom.

## Local capabilities

- Monitoring, storage triage, and investigations run locally; nothing in the
  scenario charges per use.
- AI-driven anomaly investigations use the buyer's configured model and
  provider (local Ollama works without an account). Any routed inference is
  owned by the scenario that routes it (`ai-gateway`), not by System Monitor.
- The agent skills that ship with deployment are part of the deliverable, not
  a separate SKU. They are why this app opens the **agentic deployment ramp**:
  the buyer's agents gain instruments (health checks, triage, storage sweeps)
  the moment the app is installed.

Positioning inside the bundle: Vega complements Aquila (`web-console`) for the
same buyer. Aquila is where you run your agents; Vega is how you see what that
work does to the machine — CPU, memory, GPU, storage, thermals — with
plain-language investigations and reports.

## Distribution evidence

1. `.vrooli/monetization.json` declares bundle membership
   (`bundle_key: business_suite`, `app_key: system-monitor`) with no meters
   and no entitlement requirement.
2. The landing-page-business-suite delivery catalog row (`download_seed.json`)
   and the public presentation (`/apps/vega`) are branded from this scenario's
   brand-manager output via `sync-bundle-catalog.mjs`; the catalog is the only
   place install artifacts are declared.
3. Capability claims on the public page stay at `preview`/`coming-soon` until
   a release owner records a qualified attestation; `available` claims are
   rejected by the presentation validator without one.

Go-to-market posture: reach developers and agent operators through the bundle
page (`/`) and Vega's own route (`/apps/vega`); the catalog source of truth
for lifecycle is Offer Desk (see
`docs/monetization/catalogs/skus/base/business.md`).
