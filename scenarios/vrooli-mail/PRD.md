# Product Requirements Document (PRD)

> **Template Version**: 2.0
> **Canonical Reference**: `scenarios/business-health/docs/reference/canonical-prd-template.md`
> **Validation**: Enforced by `business-health` (`validate scenario vrooli-mail`)
> **Policy**: Generated once and treated as read-only (checkboxes may auto-update)

## 🎯 Overview

Purpose: Provide a trustworthy multi-account mail workspace for people and authorized agents. Users review conversations, find evidence, prepare drafts, and track approved communications and replies. Deploy as a Vrooli scenario with a responsive web UI and reusable programmatic interfaces.

## 🎯 Operational Targets

> Checkboxes auto-update from requirements sync; do not hand-edit them.

### 🔴 P0 – Must ship for viability

- [ ] OT-P0-001 | Account isolation and connection | Connect multiple Gmail accounts through Integration Hub and enforce independent account-scoped grants and state.
- [ ] OT-P0-002 | Mailbox and synchronization | Read account-scoped messages, threads, labels and attachments with safe rendering, resilient sync and truthful freshness.
- [ ] OT-P0-003 | Draft and send review | Prepare drafts and raise contextual Notification Hub decisions bound to the exact sender, recipients, body and attachments.
- [ ] OT-P0-004 | Safe delivery and follow-through | Persist provider receipts, reconcile uncertain delivery before retry, and route replies and follow-up state to the work owner.
- [ ] OT-P0-005 | Scoped retrieval | Provide exact and natural-language search with source provenance and access checks before private results are exposed.
- [ ] OT-P0-006 | Assisted triage | Provide evidence-backed summaries, classifications and proposed commitments that preserve source content and require appropriate acceptance.
- [ ] OT-P0-007 | Full-client organization | Support authorized reply, forwarding, draft recovery and reversible mailbox organization with per-account results.

### 🟠 P1 – Should have post-launch

- [ ] OT-P1-001 | Advanced assistance | Extend evidence-backed assistance and correction workflows without weakening source provenance or scoped authority.

### 🟢 P2 – Future / expansion

- [ ] OT-P2-001 | Provider extension | Support additional providers through the existing mail adapter contract when qualified.

## 🧱 Tech Direction Snapshot

Preferred stack: Go API and CLI, React UI, typed contracts and domain-owned durable storage. Integration Hub owns OAuth and credentials; Mail owns mailbox state and provider adapters; Notification Hub owns shared decisions; Search Hub federates authorized retrieval; Document Manager owns attachment derivation. Never duplicate those authorities or retry an uncertain send blindly.

## 🤝 Dependencies & Launch Plan

Qualify Google connection and read-only synchronization before provider write capabilities. Prove two-account isolation with controlled fixtures, including colliding provider IDs. Owner connection of one existing account is separate live evidence; do not connect accounts or send messages during development. Provider outages and stale grants must be visible per account.

## 🎨 UX & Branding

Use the selected Vrooli Mail v1.1.1 specification and visual atlas for responsive inbox, thread, search, compose and review journeys. Show sender, recipient verification, exact message, review files, outgoing attachments and follow-up plan clearly. Accessibility includes keyboard navigation, screen-reader labels, focus management, and readable phone layouts. Distinguish loading, stale, partial, denied, empty and error states.

## 📎 Appendix

Selected source: .vrooli/work/delivery/external-knowledge-delivery/email-acceptance-v1.1.1/spec.txt and EMAIL-ACCEPTANCE-AMENDMENT.md. The approved visual originals are indexed by email-design-v1.1/acceptance-mapping.json.
