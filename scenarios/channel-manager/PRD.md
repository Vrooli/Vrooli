# Channel Manager Product Requirements

## 🎯 Overview

**Purpose** — A founder promoting a product needs to know which account will carry the next post, who needs a reply and what evidence connects that work to a customer. Channel Manager brings these decisions together. Its first useful commercial test is one portfolio launch with an attributable order.

An operator can prepare campaign copy, plan a manual handoff and record what happened. Content Desk owns editorial approval of its drafts. Asset Studio owns released media. Booking systems handle attendance and refunds. Platform automation requires a separate decision for each platform and action.

The following targets cover both the operator workspace and the underlying account and release services. The [verification matrix](docs/internal/TESTING.md) distinguishes local checks from external qualification.

## 🎯 Operational Targets

> Checkboxes auto-update from requirements sync; do not hand-edit them.

### 🔴 P0 – Must ship for viability

- [ ] OT-P0-001 | Identity registry | The system shall persist each platform identity with its platform, purpose tag, persona reference, lane grants, and lifecycle status.
- [ ] OT-P0-002 | Credential isolation | The system shall store only a credential-authority reference for an identity and shall reject any write carrying a credential value.
- [ ] OT-P0-003 | Declarative platform descriptors | The system shall load per-platform formats, limits, cadence ceilings, and disclosure requirements from validated descriptors, so that adding a platform requires no code change.
- [ ] OT-P0-004 | Declarative warming programs | The system shall express a warming program as a validated descriptor carrying preconditions, session policy, phases, gates, graduation, maintenance, and provenance.
- [ ] OT-P0-005 | Precondition gate | The system shall refuse to start a warming program for an identity until every required precondition is recorded as satisfied.
- [ ] OT-P0-006 | Unified action queue | The system shall route every platform action for an identity — warming, engagement, and publishing alike — through one queue.
- [ ] OT-P0-007 | Cadence enforcement | The system shall refuse to schedule an action that would breach the identity's per-platform ceiling counted across all action kinds combined.
- [ ] OT-P0-008 | Session scheduling | The system shall group scheduled actions into sessions honouring the program's session count, duration, and minimum inter-session gap.
- [ ] OT-P0-009 | Recorded randomization | The system shall roll each action's count and time within the declared ranges and shall persist the roll and its seed.
- [ ] OT-P0-010 | Phase action guards | The system shall reject any queued action that the identity's active warming phase forbids.
- [ ] OT-P0-011 | Gate evaluation with terminal quarantine | The system shall evaluate a program gate against its declared measurement and shall support a terminal quarantine outcome that stops all scheduled actions for that identity.
- [ ] OT-P0-012 | Graduation by earned criteria | The system shall grant lane eligibility only when every graduation criterion passes, and shall never grant it on elapsed time alone.
- [ ] OT-P0-013 | Eligibility query | The system shall answer whether an identity is eligible for a lane, returning unknown on any internal failure and never returning eligible by default.
- [ ] OT-P0-014 | Idempotent release | The system shall accept an approved draft, return its post identifier and URL, and shall not create a second publish record when a release is retried.
- [ ] OT-P0-015 | Manual executor | The system shall render any queued action as an operator checklist item and shall accept completion with optional evidence.
- [ ] OT-P0-016 | Signal capture and baseline | The system shall record per-identity distribution metrics over time and shall maintain a rolling baseline per metric.
- [ ] OT-P0-017 | Flag on distribution decay | The system shall raise a flag carrying the evidence that triggered it, shall pause that identity's queue, and shall take no corrective action automatically.
- [ ] OT-P0-018 | Program provenance surfaced | The system shall carry each program's provenance and shall expose it wherever that program is displayed or applied.
- [ ] OT-P0-019 | Operator console | The system shall provide a UI for the identity roster, the day's due actions, warming progress, and signal history.
- [ ] OT-P0-020 | Exact timed publication package admission | The system shall bind an immutable exact draft/package/media revision, authorized actor, destination identity, route and original-zone requested instant/window in release admission; enforce current eligibility, consent, cadence and asset-use reservation at final admission; return same-request replay and reject changed payload under the same key without immediate-release substitution.
- [ ] OT-P0-021 | Route-aware uncertain and partial outcome recovery | The system shall retain stable ordered-item and attempt identities, admission/dispatch/provider-held/scheduled/cancel-requested/partial/unknown outcomes and durable reconciliation lookup; recover lost responses and late receipts without duplicate external effects, report actual provider amend/cancel/control limits, and record manual owner reports distinctly from verified outcomes.
- [ ] OT-P0-022 | Versioned observation and correction lineage | The system shall retain release/item/package/account identity with metric definition/version, interval, source, observation time, unit/denominator and limits; deduplicate identical samples, preserve unknown values and append correction/conflict/supersession lineage for Content Desk learning without fabricating causality.
- [ ] OT-P0-023 | Launch setup and Today | Guide a new operator from a blank workspace to a campaign and surface pending conversations, publication work and blockers from saved data.
- [ ] OT-P0-024 | Planner and composer | Plan an account-specific post, preview copy and media, schedule an absolute instant and preserve the exact revision and receipt across manual handoff.
- [ ] OT-P0-025 | Customer conversations | Preserve the account, source, thread and reply history. Distinguish a suggested or drafted reply from a confirmed response.
- [ ] OT-P0-026 | Attributable results | Trace recorded outcomes through tagged visits to published posts. Show unlinked outcomes separately, deduplicate evidence and distinguish unknown metrics from measured zero.
- [ ] OT-P0-027 | Account previews and history | Combine imported and planned posts in the appropriate account layout while preserving source, status and links to the original.
- [ ] OT-P0-028 | Operator and business settings | Separate private profile, appearance, notifications, publishing policy, integration permissions, business usage and activity. Claim only verified service access.
- [ ] OT-P0-029 | Durable campaign workspace | Preserve edits across API restarts, reject stale or invalid updates, and recover without replacing existing campaign data or release history.

### 🟠 P1 – Should have post-launch

- [ ] OT-P1-001 | Browser executor | The system should execute queued actions through `device-control`, binding each identity to its own session profile.
- [x] OT-P1-002 | Portfolio separation | The system should enforce minimum posting separation across identities so that portfolio activity does not appear coordinated.
- [x] OT-P1-003 | Asset uniqueness | The system should refuse to queue a post carrying an asset already published by another identity.
- [x] OT-P1-004 | Disclosure enforcement | The system should require the platform's declared AI-content disclosure on any post from a persona-actor identity.
- [x] OT-P1-005 | Retry classification | The system should classify execution failures as retryable or terminal per platform and should back off accordingly.
- [x] OT-P1-006 | Observation capture | The system should append run outcomes to the program's observation log so that unvalidated defaults can be revised from evidence.
- [x] OT-P1-007 | Publish metrics handoff | The system should return post performance to `content-desk` so that its ledger can answer how published work performed.
- [x] OT-P1-008 | First-comment atomicity | The system should treat a post and its first comment as one unit of work, and should report partial completion rather than success when the comment does not land.
- [ ] OT-P1-009 | Per-platform post preview | The system should render how a post will appear on its target platform — truncation, media cropping, and disclosure placement — before it is released.
- [x] OT-P1-010 | Environment liveness | The system should periodically verify that an identity's environment still presents the attested region and should flag divergence.

### 🟢 P2 – Future / expansion

- [ ] OT-P2-001 | Platform API executors | The system may execute actions through official platform APIs where one exists and the identity qualifies.
- [ ] OT-P2-002 | Cannibalization detection | The system may detect audience overlap across persona identities operating in the same niche.
- [ ] OT-P2-003 | Window optimization | The system may propose posting windows derived from an identity's observed reach rather than from a declared window.
- [ ] OT-P2-004 | Multi-operator handoff | The system may assign manual actions to a named operator and track completion per assignee.
- [ ] OT-P2-005 | Deliberate re-release | The system may release a previously published draft again as a distinct release with its own record, so that cadence can be held without producing new material.

## 🧱 Tech Direction Snapshot

**Preferred stacks** — React and Vite render the workspace. The Go API owns SQLite persistence, evidence and account policy. CLI and Connect clients share the account and release service. Keep the operator’s display identity, public account and business payer independent. A planned time does not establish provider acceptance.

## 🤝 Dependencies & Launch Plan

Start with one manually operated account. Confirm its public receipt, the source of one conversation and a tagged visit matched to an order. Test retries and missing evidence before expanding automation. Keep setup and planning available without a billing grant. [Service ownership](docs/concepts/INTEGRATIONS.md) and [commercial gates](docs/business/MONETIZATION.md) define the additional evidence required for connected and paid work.

## 🎨 UX & Branding

Use the [v7 design contract](DESIGN.md). Give first-time operators a guided start and experienced operators direct access to Today, Planner, Inbox, Results, Accounts and Settings. Explain blocked actions where the operator can resolve them. **Accessibility** — Preserve keyboard access, readable narrow layouts and reduced motion. State what was observed and avoid inferring account penalties or customer intent.

## 📎 Appendix

Accepted full Marketing I16 implementation, owner approval Sentinel_7062584135208191865fc82f43a4ded8 (2026-10-04 20:54 UTC), adds the following specialist-owned outcomes. Governing sources and native goal: ../content-desk/docs/internal/goal/; exact sources in its materials/marketing-accepted-v1/. Existing status/evidence and unsupported runtime routes are not certification of this scope. No activation, external publication, new grants or credentials follow from source reconciliation.
