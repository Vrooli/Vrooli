# Ownership in Channel Manager

Locate the service responsible for enforcing each behavior before adding a route or a new source of truth.

## Domain Inventory

| Domain | Responsibility | Owns Data | Primary Archetype | Source Paths |
| --- | --- | --- | --- | --- |
| channelmanager | Campaign work, evidence, account policy and release operations | Workspace, identity ledger and result receipts | service | `api/internal/channelmanager/`, `api/handlers/channelmanager/`, `api/integrations/`, `cli/domains/channelmanager/`, `ui/src/v7/` |
| assistance | Hand off a draft task or read a selected execution | No local task or run store | orchestration | `api/handlers/assistance/` |
| settings | Check services and delegate notification and business requests | Local display preferences belong to the campaign workspace | aggregation | `api/handlers/settings/` |
| health | Report service readiness | None | reporting | `api/handlers/health/` |

## Domain Details

- **Campaign** owns operator choices, account previews, conversations, content, timing and publication reports. A published post is the unit of result attribution.
- **Account operations** own platform identities, environment references, programs, sessions, action cadence, observations, flags and the release ledger. Warming thresholds are hypotheses recorded in versioned descriptors. A distribution change alone cannot prove a platform penalty.
- **Results** own deduplication and linkage of externally observed facts. They cannot verify a checkout on the operator’s behalf.

## Shared Concepts

A private profile identifies the person working here. A public account identifies the audience-facing destination. A business account identifies a potential payer. Matching display names do not authorize a join. Retain the original reference when passing work between services.

## Deferred Domains

Multi-operator workspaces, provider polling, direct checkout import and automatic customer messaging require separate ownership and verification.

## Non-Domains

Editorial claim review belongs in Content Desk. Rendering belongs in the creative studios. Global alert delivery belongs in Notification Hub. Registration, walk-ins and refunds stay with the booking system.

## Cross-References

[Architecture](ARCHITECTURE.md) · [Flows](FLOWS.md) · [Data](DATA.md) · [Service boundaries](../internal/SEAMS.md)
