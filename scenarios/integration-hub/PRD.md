# Product Requirements Document (PRD)

> **Template Version**: 2.0
> **Canonical Reference**: `scenarios/business-health/docs/reference/canonical-prd-template.md`
> **Validation**: Enforced by `business-health` (`validate scenario integration-hub`)
> **Policy**: Generated once and treated as read-only (checkboxes may auto-update)

## 🎯 Overview

- **Purpose**: Integration Hub provides owner-controlled provider connections, health evidence, and protocol status so portfolio projects can use external tools without owning credential lifecycles. API Library owns the searchable external API and repository catalog; Integration Hub owns supported connections and their operational status.
- **Primary users / verticals**: Vrooli operators, authorized agents, and portfolio scenarios doing research, software development, and business operations.
- **Deployment surfaces**: Owner workflows in Web Console → Integrations; provider-neutral Connect/HTTP API; `integration-hub` CLI; direct built-in public MCP operations.

## 🎯 Operational Targets

> Checkboxes auto-update from requirements sync; do not hand-edit them.

### 🔴 P0 – Must ship for viability

- [x] OT-P0-001 | Owner-scoped connection lifecycle | When an owner manages a provider connection, the Hub shall create, inspect, bind, rotate, revoke, and delete metadata idempotently while keeping credential values in Credential Authority.
- [x] OT-P0-002 | Honest provider health evidence | When connection status is requested, the Hub shall distinguish saved credentials, credential-authority availability, and provider acceptance, and shall check only registered provider destinations.
- [x] OT-P0-003 | Built-in integration discovery | When an operator searches locally, the Hub shall find supported connector and MCP tool metadata offline and direct external listings to API Library.
- [x] OT-P0-004 | MCP health and tool status | When a server is checked or called, the Hub shall report launcher, authentication, protocol, tool-surface, call outcome, freshness, and next action as separate evidence.
- [x] OT-P0-005 | Verified and scoped Google Mail access | When Google accounts or Gmail operations are requested, the Hub shall bind verified owner identity and current Mail scopes to each staged account and operation.

### 🟠 P1 – Should have post-launch

- [x] OT-P1-001 | Bound owner-requested web search | When an authorized owner requests a search, the Hub shall make one bounded call through the selected saved provider and exact binding without returning credentials, caching shared results, or selecting another provider.

### 🟢 P2 – Future / expansion

- [x] OT-P2-001 | Expand portfolio connector coverage | When a new portfolio or research provider is adopted, the Hub may add its connection metadata and setup guidance with an explicit provider-check capability and honest unsupported state.

## 🧱 Tech Direction Snapshot

- **Preferred**: Go Connect service with generated clients, an owner-facing Web Console, and a task-first CLI.
- Credential Authority owns secret values and versions; Integration Hub stores opaque references and owner-scoped connection metadata.
- Provider checks use fixed destinations from the shared connector catalog. Public MCP checks and direct tool-call receipts remain distinct.
- API Library owns external source attribution, snapshot freshness, and trust classification; directory listings never create connectors or receive credentials.
- No secrets in logs, URLs, catalog snapshots, or unauthenticated responses.

## 🤝 Dependencies & Launch Plan

- Required: Credential Authority, the shared key catalog, scenario authentication, and Web Console owner assertion for owner mutations.
- Built-in MCP endpoints are independently reachable; a missing endpoint or credential must remain an actionable attention state without disabling unrelated integrations.
- Launch sequence: validate owner and credential boundaries; expose catalog and connection lifecycle; check provider and MCP health; compose with Web Console and approved consumers.
- Provider calls may cost money and require explicit owner action; status reads remain offline.

## 🎨 UX & Branding

- Make connection setup, verification, binding, and recovery task-first and understandable to an operator who does not know provider-specific internals.
- Show saved, verified, stale, failed, missing, and unsupported states with visible timestamps and a concrete next action; never let a green protocol check imply authorization.
- **Accessibility**: keyboard-operable controls, labeled inputs, screen-reader announcements for status changes, and color-independent status text.
- Keep provider descriptions factual and source links visible; credential values are never rendered.
