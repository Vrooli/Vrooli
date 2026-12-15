# Monetization

Vega belongs to the business suite. Users can monitor a machine, inspect
history, diagnose pressure, compare existing machines, plan jobs and copy
agent instructions without purchasing compute. Linking an existing machine
requires its owner's permission. Vega has no local usage meter.

## When a job needs more capacity

Plan first checks the local machine and any trusted alternatives. Keep the
option to adjust the job or run it later visible. If capacity falls short,
a user can open Compute Manager to review a rental. Opening that review
must never reserve funds, provision a machine or transmit the job contents.

| Route | Who handles payment | Release condition |
| --- | --- | --- |
| Existing machine | No Vega charge | Confirm the target and trust scope before access. |
| Provider account | The provider bills the customer directly | Verify the configured account, quote and authority. Require explicit confirmation and retain the receipt. |
| Vrooli-managed capacity | Proposed Vrooli billing | Keep unavailable until supplier and channel eligibility, prices, enforceable limits and settlement are approved and verified. |

Provider charges do not establish Vrooli revenue. Account disconnect does
not cancel a rental. Keep unresolved costs visible until the owner can
verify shutdown and reconcile the invoice. [Compute Manager](../../../compute-manager/docs/business/MONETIZATION.md)
owns the purchase terms. The bundle catalog controls distribution.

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
