# Brand Manager domains

Find the owner of a behavior before changing the UI, wire contract or persisted state.

## Domain Inventory

| Domain | Responsibility | Owns Data | Primary Archetype | Source Paths |
|---|---|---|---|---|
| Workspace | Save drafts, approvals, settings and projected lookup records | Yes | mutation | api/internal/workspace |
| Catalog | Discover apps and inspect deployed identity | No | classification | api/internal/catalog |
| Intake | Read website metadata, gather name leads and package a library | No | aggregation | api/internal/intake |
| Delivery | Stage finished app files and update version locks | Yes | mutation | api/internal/delivery |
| Validation | Translate catalog answers into Test Genie findings and fixes | No | validation | api/internal/validation, api/handlers/validation |
| Identities | Serve typed brand lookups, styles, palettes and assignments | Yes | service | api/internal/brands, api/internal/styles, api/internal/assignments |
| Artwork | Keep source assets and direct generation, refinement and vector preparation | Yes | orchestration | api/internal/assets, api/internal/candidates, api/internal/generation, api/internal/render |
| Guide sharing | Save, validate and expire read-only guide snapshots | Yes | service | api/internal/guides, api/handlers/guides |
| Agent access | Govern delegated actions and time-limited decisions | Yes | service | api/internal/agentpolicy |
| Authoring | Edit layered artwork, present it in context and export files | No | service | ui/src/features, ui/src/main.ts |

## Domain Details

The workspace owns Manual documents. Typed clients continue to use the brands, assignments and asset services. The workspace writes identity and palette fields into the same index. Use the editor document for layers, presentation controls and approval history.

Catalog inspection is read-only. Its metadata repair function takes an explicit apply flag. Delivery owns approved artwork installation. Existing Connect apply, discovery and design services retain their own request formats and narrower operations.

## Shared Concepts

An **app** is a scenario found through the repository contract. A **brand** has a stable identifier and may be linked to zero or more apps. A **version** records an approval. A **place** records where an identity is used. A **candidate** records one attempt, even when two attempts reference the same source asset.

## Deferred Domains

The name check gathers leads. It does not certify trademark clearance or domain availability. External publication and store submission remain separate operations.

## Non-Domains

Lighting, camera position and finish affect presentation. They do not define a separate brand, app or approval.

## Cross-References

[Architecture](ARCHITECTURE.md) · [Flows](FLOWS.md) · [Data](DATA.md) · [Seams](../internal/SEAMS.md)
