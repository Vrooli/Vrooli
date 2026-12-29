# Data — Tool Sites

Canonical data ownership and storage map for Tool Sites.

## Storage Overview

The scenario uses the generated API Core SQLite path for release records and state/events. Immutable artifacts and mutable runtime files use existing API Core storage contracts. No global storage resource is created in the first slice; external storage backends are deferred until a supported deployment tier needs them.

The `health` domain owns no product data — it probes configured database reachability. The `notes` example remains a fenced template reference until the real release domain is green and `template-manager detemplate tool-sites` removes it.

## Data Ownership

| Data | Owning Domain | Storage | Source Of Truth | Retention | Notes |
|---|---|---|---|---|---|
| Release manifest and identity | releases | SQLite | `api/internal/releases/schema.sql` | Immutable versions retained while the release exists; retirement/archive policy set by product owner | Binds source/proof digests, offer id/version references, primary action, build identity, served hashes and last-good rollback target. |
| Release state/events | releases | SQLite | `api/internal/releases/schema.sql` | Event history retained for audit while release exists | Draft/built/previewed/deployed/failed/rolled-back/retired and deploy/rollback/refusal receipts. |
| Release artifacts and served files | releases | API Core storage contract | Storage manifest + SHA-256 digests | Immutable release artifact retained; mutable runtime files separate and replaceable | Opaque bytes stay outside proto payloads. |
| Buyer-action attribution references | releases | SQLite | `api/internal/releases/schema.sql` | Retained with exact release/offer version for audit | Stores only supported offer/version and LPBS attribution/outcome references; LPBS owns orders, receipts, entitlements, delivery. |
| Health status | health | none | probe result | not retained | API/database readiness only. |

## Schema Map

| Table/File/Object | Owner | Defined In | Used By |
|---|---|---|---|
| release tables | releases | `api/internal/releases/schema.sql` | releases repository/service/handlers |
| system schema | infrastructure | `api/internal/database/system.sql` | API boot and cross-cutting DB setup |

<!-- EXAMPLE-DOMAIN:notes START -->
### Example domain — `notes` (removed by `template-manager detemplate`)

The template ships `notes` as a worked CRUD slice with a binary upload exception. Its tables, attachment metadata and opaque blob bytes are reference data only and are removed with the example domain.

| Data | Owning Domain | Storage | Source Of Truth | Retention | Notes |
|---|---|---|---|---|---|
| Notes / attachment metadata | notes | SQLite | `api/internal/notes/schema.sql` | Removed with example domain | Template reference only. |
| Attachment bytes | notes | Filesystem BlobStore | notes handler module | Removed with example domain | Opaque bytes outside proto. |
<!-- EXAMPLE-DOMAIN:notes END -->

## Migrations And Compatibility

Use idempotent schema bootstrap (`CREATE TABLE IF NOT EXISTS`) beside the `releases` domain. For destructive production migrations, add a scenario migration plan here and a durable decision in `../internal/DECISIONS.md`.

## Import / Export

| Path | Format | Owner | Status |
|---|---|---|---|
| Recipient release bundle | Directory/archive with client source, manifest, hashes, build/deploy/restore instructions | releases | Planned for first slice |
| Existing original site input | Typed source plan/assets supplied by an ordinary offer/release workflow | releases | Planned for first slice |

## Retention And Deletion

| Data | Delete Trigger | Retention Rule | Current Gap |
|---|---|---|---|
| Release records/artifacts | Explicit release retirement/operator action | Preserve immutable history until retirement; no silent deletion | Policy details deferred to first implementation |
| Buyer-action references | Retained with release/offer version | Do not copy LPBS transaction/entitlement data | LPBS remains authoritative for its own records |

## Privacy Notes

First-slice data is private and synthetic only: no real buyer, client data, credential, charge or public visitor data. Future privacy classification and access rules must be updated here and in `../internal/SECURITY.md` before expanding beyond synthetic scope.

## Cross-References

- [`DOMAINS.md`](DOMAINS.md) — data ownership by domain
- [`INTEGRATIONS.md`](INTEGRATIONS.md) — external resources and scenarios
- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system boundaries
- [`../internal/SECURITY.md`](../internal/SECURITY.md) — privacy/security posture
