# Decisions — Tool Sites

Durable decisions and tradeoffs future agents should not relitigate.

## Decision Log

| Date | Decision | Context | Consequences | Revisit Trigger |
|---|---|---|---|---|
| 2026-12-15 | Tool Sites is an **interface enabler** with direct UI, programmatic CLI/Connect and a reusable release contract; it is not a new site generator or checkout owner. | Operator approved the F19 owner-route build slice; ecosystem-fit lens applied before scaffolding. | Release surface owns site structure, immutable releases, preview/deploy/rollback and primary-action attribution; Offer Desk and LPBS remain canonical for offers and checkout. | A separately approved authoring/design-studio capability or checkout change. |
| 2026-12-15 | One immutable **release manifest** binds ordinary offer id/version, source/proof digests, primary action, build identity, served document/asset hashes and last-good rollback target. | Needed to make a release independently inspectable, reproducible and safe to roll back. | Immutable artifacts live through API Core storage contracts; mutable runtime files stay separate; release records own state/events/receipts. | A required deployment tier or contract change proves the manifest insufficient. |
| 2026-12-15 | Offer Desk remains offer/scope owner; LPBS remains PS2 checkout/order/receipt/entitlement/delivery owner. | Avoids duplicate commerce state and patches; existing owners already define those facts. | Tool Sites passes only supported offer id/version and LPBS site/visit attribution; unavailable dependency yields typed unavailable and stops before checkout. | An owner contract changes or a new approved peer is required. |
| 2026-12-15 | Use per-domain SQLite in the scenario-owned API Core path plus existing API Core storage contracts; create no global storage resource. | First slice is private/synthetic and the approved brief says not to invent a global resource. | Storage choice is explicit and local; external engine selection remains deferred to a supported deployment tier decision. | A later deployment tier or owner contract requires a shared resource. |
| 2026-12-15 | Primary action outcome is owned by LPBS PS2; Tool Sites only owns the binding and attribution. | Keeps payment, order, receipts, entitlements and delivery with their existing owner; prevents a second checkout. | Wrong-offer, stale-version and duplicate-callback behavior is tested at the join; Tool Sites never writes local order/payment/entitlement state. | LPBS moves the authoritative PS2 contract or Tool Sites is given a different owner decision. |
| 2026-12-15 | First slice stays private, synthetic and limited to one service site and one self-serve/bundle site; no public release, real buyer, charge, credential, message or client data. | Approved 40–80 agent-hour slice in F19-TOOL-SITES-OWNER-ROUTE; full F18/F19/F20 qualification remains open. | Evidence is useful for owner-path proof but cannot be reported as public demand or full six-site qualification. | Operator explicitly widens scope or public-release gate is separately approved. |

## Superseded Decisions

| Date | Superseded Decision | Replacement | Details |
|---|---|---|---|
| None yet. | n/a | n/a | Add when a durable decision is replaced. |

## Cross-References

- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — system architecture
- [`PROBLEMS.md`](PROBLEMS.md) — unresolved drift and debt
- [`PROGRESS.md`](PROGRESS.md) — completed work history
