# Domains — Personal Planner

## Purpose Of This Document

This document is the canonical map of product capabilities, bounded
contexts, and ownership for this scenario. Keep it current whenever a
domain is added, renamed, split, merged, or removed.

The domain set below is derived from the approved implementation plan
(the *Adaptive Personal Planner* specification): its domain concepts
(plan §4), logical entity catalog (plan §19.2), and module boundaries
(plan §22.1). The single most load-bearing rule for this product is
**one authoritative owner per mutable fact** (INV-02): the planner owns
native planning records, accepted allocations, availability, private
activity, forecast snapshots, proposals, and sharing projections; source
apps own their content and authoritative domain status; external calendar
providers own their imported events. Imported and referenced objects are
*projections* that retain origin identity and revision.

The inventory identifies current owners. Capacity and proposal construction
are Calendar capabilities. Forecast comparisons live in Forecasts. Review
owns the Planner reminder projection and hands delivery to Notification Hub.
Observatory owns presentation and input for the Planner shell, including Today
and the surfaces that Portal opens on TV.

Use this document to answer:

- What product capabilities does this scenario expose?
- Which domain owns each concept, table, proto, endpoint, UI feature,
  CLI command, and test surface?
- Which concepts are shared, deferred, or deliberately not domains?

System-level architecture belongs in [`ARCHITECTURE.md`](ARCHITECTURE.md).
Workflow details belong in [`FLOWS.md`](FLOWS.md). Storage details
belong in [`DATA.md`](DATA.md). Dependency contracts belong in
[`INTEGRATIONS.md`](INTEGRATIONS.md).

## Domain Inventory

| Domain | Responsibility | Purpose | Owns Data | Primary Archetype | Secondary Traits | Glossary | Source Paths |
|---|---|---|---|---|---|---|---|
| health | Report runtime readiness and dependency reachability. | Expose API/database readiness and show the UI can read live backend state. | No product data. | reporting | query | HealthHandler | `api/handlers/health/`, `packages/proto/schemas/personal-planner/v1/shared/health.proto`, `ui/src/api/health.ts`, `ui/src/observatory/pages/settings/AboutPane.tsx` |
| access | Verify the existing Vrooli identity and dispatch to its private workspace. | Keep account entry at the existing Vrooli connection and isolate workspace data and browser caches. | Workspace routing and scope bindings. | orchestration | validation | WorkspaceAccess, WorkspaceSession | `api/handlers/access/`, `api/internal/workspaceaccess/`, `api/workspace_runtime_test.go`, `ui/src/features/access/` |
| workspace | Own planning profile, availability rules and exceptions, and planning preferences. | Provide timezone and capacity policy to the other domains. | Planning profile, availability rule, availability exception. | service | crud, validation | Workspace, PlanningProfile, AvailabilityRule, AvailabilityException | `api/internal/workspace/`, `api/handlers/workspace/`, `cli/domains/workspace/`, `packages/proto/schemas/personal-planner/v1/workspace/` |
| work | Own native work items, effort estimates and revisions, prerequisites, session rules, and the backlog. | Keep estimates, remaining effort and actual activity distinct. | Work item, effort revision, dependency edge, session policy, lifecycle and command receipts. | service | crud, mutation | WorkItem, EffortRevision, DependencyEdge, SessionPolicy, Backlog | `api/internal/work/`, `api/internal/workdeps/`, `api/internal/sessionpolicy/`, `api/session_policy_runtime_test.go`, `api/work_lifecycle_runtime_test.go`, `api/handlers/work/`, `cli/domains/work/`, `packages/proto/schemas/personal-planner/v1/work/` |
| calendar | Own native events, routines, interval-aware capacity, proposals, and accepted allocations. | Use the same calendar constraints for workload previews and atomic accepted-schedule changes. | Native event, routine, occurrence override, allocation, schedule proposal, proposal job and command receipts. | orchestration | mutation, validation | Event, Routine, Allocation, ScheduleProposal, Reserve, ScheduleRevision | `api/internal/calendar/`, `api/handlers/calendar/`, `api/capacity_runtime_test.go`, `api/schedule_runtime_test.go`, `api/temporal_runtime_test.go`, `cli/domains/calendar/`, `packages/proto/schemas/personal-planner/v1/calendar/`, `bas/cases/performance/p1-reference-scale-api-budget.json` |
| goals | Own goals, lightweight initiatives/references, and evidence-based milestones. | Connect time to intended outcomes and observable checkpoints without treating elapsed hours as achievement. | Goal, initiative reference, milestone. | service | crud | Goal, Initiative, Milestone | `api/internal/goals/`, `api/handlers/goals/`, `cli/domains/goals/`, `packages/proto/schemas/personal-planner/v1/goals/`, `ui/src/observatory/pages/goals/`, `ui/src/observatory/data/goals.ts` |
| commitments | Own explicit promises, their revision/acknowledgment history, and definition-of-done/beneficiary metadata. | Preserve original and renegotiated promises so a forecast can never silently rewrite what was promised. | Commitment, commitment revision. | service | mutation, validation | Commitment, CommitmentRevision, Acknowledgment | `api/internal/commitments/`, `api/handlers/commitments/`, `cli/domains/commitments/`, `api/commitment_history_runtime_test.go`, `packages/proto/schemas/personal-planner/v1/commitments/`, `ui/src/api/commitments.ts`, `ui/src/observatory/pages/goals/Promises.tsx` |
| forecasts | Own shared-workload forecast snapshots, comparisons, risk and change explanations. | Show central and cautious outlooks and what changed without reserving time. | Forecast snapshot, change record. | aggregation | scoring, reporting | Forecast, Scenario, RiskState, ChangeRecord | `api/internal/forecasts/`, `api/handlers/forecasts/`, `api/dependencies_runtime_test.go`, `cli/domains/forecasts/`, `packages/proto/schemas/personal-planner/v1/forecasts/`, `ui/src/observatory/pages/goals/Landing.tsx`, `ui/src/observatory/overlays/WhatIfDrawer.tsx` |
| focus | Own durable focus sessions, session segments, actual-activity records, and corrections. | Track working sessions and real elapsed effort as facts distinct from scheduled time and task completion. | Focus session, session segment, manual actual, correction history. | service | mutation | FocusSession, SessionSegment, Actual, Correction | `api/internal/focus/`, `api/handlers/focus/`, `api/focus_runtime_test.go`, `api/actuals_runtime_test.go`, `cli/domains/focus/`, `packages/proto/schemas/personal-planner/v1/focus/`, `ui/src/api/focus.ts`, `ui/src/observatory/data/focus.ts`, `ui/src/observatory/overlays/FocusScope.tsx` |
| review | Own review read models, learning insights, and the Planner reminder projection. | Turn history into descriptive review and inspectable settings suggestions, and surface reminders with safe content. | Review record, learning insight, reminder preferences and delivery receipts. | aggregation | reporting, classification | Review, LearningInsight, Coverage, Reminder | `api/internal/review/`, `api/learning_runtime_test.go`, `api/notification_runtime_test.go`, `api/handlers/review/`, `cli/domains/review/`, `packages/proto/schemas/personal-planner/v1/review/`, `ui/src/observatory/pages/review/`, `ui/src/observatory/data/review.ts`, `ui/src/api/review.ts` |
| integrations | Own read-only external calendar connections and imported events. | Bring authoritative external obligations into capacity as revisioned read-only projections with honest freshness. | Provider connection, provider calendar, imported event and sync cursor. | provider | service, mutation | ProviderConnection, ImportedEvent | `api/internal/integrations/`, `api/handlers/integrations/`, `cli/domains/integrations/`, `packages/proto/schemas/personal-planner/v1/integrations/`, `ui/src/api/integrations.ts`, `ui/src/observatory/pages/settings/CalendarsPane.tsx` |
| sharing | Own share grants and the server-side viewer projection layer. | Let owners expose selected commitment fields to a recipient-bound viewer without leaking private data. | Share grant, viewer projection. | provider | validation, query | ShareGrant, FieldMask, ViewerProjection | `api/internal/sharing/`, `api/handlers/sharing/`, `api/sharing_runtime_test.go`, `cli/domains/sharing/`, `packages/proto/schemas/personal-planner/v1/sharing/`, `ui/src/features/sharing/`, `ui/src/observatory/pages/settings/SharingPane.tsx` |
| requests | Own apps' time requests, the owner's per-app policies and the app registry's request kinds. | Let any app ask for the owner's time and read where it was placed, with the owner in control. | Time requests, request revisions, per-app policies. | orchestration | service, validation | TimeRequest, RequestApp, AppPolicy | `api/internal/requests/`, `api/internal/apps/`, `api/handlers/requests/`, `api/time_requests_runtime_test.go`, `cli/domains/timerequests/`, `packages/api-core/timerequests/`, `packages/proto/schemas/personal-planner/v1/requests/` |
| placement | Place every flexible item into free time: one deterministic engine and its store adapter. | Automatic, stable placement of the owner's work, app requests and Portfolio time inside working hours, before due days, keeping each passed un-done block as honest "missed" history. | Flexible block markers and per-item outcomes (calendar tables); missed blocks as non-counting allocations. | service | scheduling | Item, Window, Result, Pass | `api/internal/placement/`, `api/internal/placement/autoplace/`, `api/placement_runtime.go` |
| sourceintake | Receive machine activity (FYI) from Vrooli Events. | Show long-running jobs beside the owner's time without counting them. | Activity records and watch choices. | ingestion | service | Activity | `api/internal/sourceintake/`, `api/handlers/sourceintake/`, `api/machine_activity_runtime_test.go` |
| inbox | Compose everything waiting for the owner's decision and apply triage. | One queue for unplaced work, app requests that ask first and Portfolio changes, with only the decisions each allows. | Triage receipts and undo tokens; items stay with their owners. | aggregation | orchestration, mutation | InboxItem, Triage, UndoToken | `api/internal/inbox/`, `api/handlers/inbox/`, `packages/proto/schemas/personal-planner/v1/inbox/`, `ui/src/observatory/pages/inbox/`, `ui/src/observatory/data/inbox.ts` |
| estimates | Measure estimate accuracy and own padding by task kind. | Learn from actuals: ratios, the within-20% trend, the padding capture applies. | Estimate padding by kind. | reporting | scoring | EstimateRatio, Padding | `api/internal/estimates/`, `ui/src/observatory/pages/review/EstimatesView.tsx` |
| search | Read visible titles and canonical destinations from the current private workspace. | Provide literal title search across Work, goals, milestones, commitments, and native calendar events. | No mutable data. Each title and visibility rule remains with its source owner. | aggregation | query, navigation | WorkspaceSearch, SearchResult | `api/internal/search/`, `api/handlers/search/`, `api/search_runtime_test.go`, `ui/src/api/search.ts`, `ui/src/observatory/overlays/CapturePalette.tsx` |
| portability | Validate native workspace backups, coordinate private transfers, and adopt offline legacy SQLite data. | Preserve native records across private restore, legacy adoption, actuals CSV, and calendar ICS export. | Import/export jobs, private temporary files, and restore receipts. | orchestration | service, validation | NativeBackup, RestorePreview, TransferJob | `api/internal/portability/`, `api/handlers/portability/`, `api/cmd/adopt-legacy/`, `api/portability_runtime_test.go`, `api/import_runtime_test.go`, `cli/domains/portability/`, `ui/src/api/portability.ts`, `ui/src/observatory/pages/settings/DataPane.tsx` |
| observatory | Present the planner: the Observatory frame, pages, overlays, scenery and Auto/Day/Night. | Help the owner see what fits today, decide, work and review, by mouse, keyboard, remote or controller. | No planning records. Workspace preferences live in `workspace`; a device copy paints the sky early. | orchestration | presentation, navigation | Today, NextAction, Day, Night, Auto, PortalTV | `ui/src/observatory/`, `ui/src/App.tsx`, `ui/src/main.tsx` |

## Domain Details

### health

- Purpose: expose API/database readiness and show the UI can read live
  backend state.
- Primary archetype: reporting / query.
- Secondary traits: operational health.
- Owns: health response construction and dependency status mapping.
- Does not own: product data, business rules, or scenario-specific
  domain behavior.
- API: `api/handlers/health/`.
- CLI: built-in `status` command is provided through cli-core.
- UI: Settings · About (`ui/src/observatory/pages/settings/AboutPane.tsx`).
- Storage: none; probes configured database reachability.
- Tests: handler and module tests.
- Related docs: [`../reference/api-endpoints.md`](../reference/api-endpoints.md).

### access

- Uses Vrooli Desktop owner context, managed Access or an existing native
  Vrooli credential to select a private workspace.
- The status operation reports the verified workspace. The workspace owns
  the private browser cache and clears it when the owner changes.
- Related docs: [Runbook](../operations/RUNBOOK.md) and
  [Security](../internal/SECURITY.md).

### workspace

- Purpose: own the planning profile and availability.
- Primary archetype: service (with crud + validation traits).
- Owns: planning profile (person/resource
  identity, capacity caps, reserve policy, focus preferences); availability
  rules (weekday/date, local intervals, timezone, effective dates,
  priority); availability exceptions (protected/extra time).
- Does not own: workspace routing (owned by `access`);
  schedule content (owned by `calendar`).
- Invariants enforced: INV-01 (all reads/writes scoped to the authorized
  subject); profile version changes invalidate affected proposals;
  protected time is never silently relaxed.
- Build order: P01 (foundation) and P04 (availability/reserve accounting).
- Related docs: [`DATA.md`](DATA.md), [`FLOWS.md`](FLOWS.md).

### work

- Purpose: own native work items and the effort model that planning
  schedules.
- Primary archetype: service (crud + mutation).
- Owns: work item (title, definition of done, status, priority, context,
  optional initiative/milestone link); effort revision (original / current
  / remaining, minutes or range, author, method); dependency edges
  (finish-to-start with optional lag, cycle-rejected); quick-capture inbox
  and the unscheduled backlog.
- Distinctions preserved: original estimate, revised estimate history,
  explicit remaining effort, and actual activity never collapse into one
  field (plan §4.2, INV-03).
- Does not own: source-app content (referenced as a projection through
  `integrations`); scheduled placement (owned by `calendar`).
- Build order: P01 (capture/edit) and P03 (dependencies).
- Related docs: [`DATA.md`](DATA.md).

### calendar

- Purpose: own the authoritative accepted schedule and the temporal model.
- Primary archetype: service (mutation + validation).
- Owns: native fixed events (timed or all-day, timezone, busy/free effect,
  recurrence reference); routine definitions (fixed recurrence *and*
  flexible frequency as distinct variants); routine occurrences with
  stable original-occurrence identity; allocations (timed with instants,
  or date-level with local date + effort quantity), each accepted/draft/
  cancelled with links to a work item or routine occurrence; temporal
  normalization (Instant/CivilDate/LocalTime/TimeZoneId, DST policy).
- Invariants enforced: INV-07 (date-assigned work consumes capacity, a
  linked timed session must not count twice); INV-13 (routine exceptions
  keep stable occurrence identity); exactly one temporal representation
  per event.
- Native routines, bounded local occurrence generation, and skip-once
  occurrence overrides are implemented; edit/reschedule scopes and
  provider-owned recurrence remain open.
- Does not own: imported provider
  events (owned by `integrations`, referenced here as read-only busy
  facts).
- Build order: P02.
- Related docs: [`FLOWS.md`](FLOWS.md), [`DATA.md`](DATA.md).

### goals

- Purpose: connect time to outcomes and observable checkpoints.
- Primary archetype: service (crud).
- Owns: goals (name, purpose, progress method — manual/metric/milestone,
  baseline/target/observed values); lightweight native initiatives or
  references to a project owner; milestones (observable completion
  criteria, linked prerequisite work, optional target/commitment, derived
  or manual completion).
- Distinctions preserved: linked hours are effort exposure, not automatic
  outcome progress; a milestone does not consume time — its work does.
- Build order: P03.
- Related docs: [`DATA.md`](DATA.md).

### commitments

- Purpose: preserve explicit promises and their full history.
- Primary archetype: service (mutation + validation).
- Owns: commitments (promised result or availability, definition of done,
  promised boundary + timezone, optional beneficiary label, assumptions,
  scope exclusions, lifecycle proposed/active/fulfilled/cancelled);
  commitment revisions (original + every renegotiation, accepted-by,
  reason, optional acknowledgment status); an independently revisioned
  association to existing Work item IDs.
- Work remains authoritative for actionable details, effort/provenance, and
  prerequisite edges; an empty association leaves a promise unplanned.
- Invariants enforced: INV-04 (forecasts/proposals cannot alter accepted
  commitment revisions); acknowledgment is unknown until actually recorded.
- Does not own: risk assessment (derived by `forecasts`); the schedule
  (owned by `calendar`).
- Build order: P03 (create/accept/revise) and P05 (risk/forecast link).
- Related docs: [`FLOWS.md`](FLOWS.md).

### Calendar capacity

- Purpose: compute how much usable time exists and whether work fits.
- Primary archetype: aggregation (scoring + query).
- Owns: no product tables; derives an interval set and scalar summaries
  from workspace availability, calendar busy/allocations, and work demand
  (plan §10). Overlapping busy events subtract their *union*; reserve is
  counted exactly once. Calendar derives potential capacity, allocatable
  budget, safe spare and unallocated room before Today and Calendar render them.
  Remaining-today clips at now and debits elapsed accepted occupancy from
  the same daily cap. Outlook consumes Calendar's remaining capacity and
  keeps unestimated work explicit.
- Canonical implementation is `api/internal/calendar/schedule_constraints.go`
  and `api/internal/calendar/forecast_capacity.go`. `CalendarService.ListTodayAllocations`
  projects whole-day and remaining-day totals.
- Invariants enforced: INV-07, INV-08 (unknown effort/state never silently
  becomes zero), INV-16 (UI geometry, text, and API describe the same
  values).
- Owns the shared reference-scale Today read budget. The same workflow
  also measures the Work command acknowledgment budget.
- Build order: P04.
- Related docs: [`DATA.md`](DATA.md), [`FLOWS.md`](FLOWS.md).

### Calendar proposals

- Purpose: propose and apply schedule changes deterministically.
- Primary archetype: orchestration (service + validation).
- Owns: immutable proposals (scope, base revisions/fingerprint,
  assumptions, candidate operations, unresolved work, expiry); proposal
  applications (one per proposal, atomic local write set, undo relation);
  the deterministic scheduling kernel and the background preview queue.
- Work owns saved native session rules. `api/internal/calendar/schedule_chunks.go`
  applies them to previews. A draft can add stricter constraints. Each setup
  consumes occupancy without adding work effort. An authoritative rule edit
  invalidates the affected previews. `ApplyScheduleProposal` accepts all chunks
  for a selected work item together. `ChangeAllocation` preserves a timed
  child's dated demand lineage. Source-owned review work uses the bounded
  source reservation contract and remains contiguous within its eligible window.
- Owners lock and unlock accepted native placements through `ChangeAllocation`
  at a known allocation revision. Move, split, cancellation and carry-forward
  require an unlocked placement. An intervening lock invalidates an older
  proposal and prevents direct undo. Native backup preserves the lock.
- `CancelSchedulePreviewJob` cancels an in-progress search or discards an
  unapplied ready result. Discard revokes the workspace proposal before
  reporting cancellation. The draft cannot subsequently be accepted.
- Invariants enforced: INV-04, INV-06 (fixed commitments/protected time/
  source constraints/locks constrain placement), INV-11 (apply
  revalidates all inputs and commits atomically), INV-15 (forecast/
  proposal allocation is hypothetical, never accepted reserved time).
- Accepted rows remain under Calendar authority. Forecasts owns the five
  side-effect-free what-if comparisons, and source owners retain their facts.
- Build order: P05.
- Related docs: [`FLOWS.md`](FLOWS.md).

### forecasts

- Purpose: show explainable completion outlooks and why they changed.
- Primary archetype: aggregation of Calendar capacity and Work demand, with scoring and reporting.
- Owns the reference-scale refresh workflow from acknowledged capture to
  the visible current Outlook.
- Owns: immutable forecast snapshots (subject/scope, input fingerprint,
  model version, generated time, central/cautious scenarios, limitations)
  and compact change records between successive material forecasts.
- Source-managed work receives forecast effort credit only from its current
  accepted source reservation. Expired or superseded source constraints leave
  the hold in Calendar and leave completion unresolved.
- Invariants enforced: INV-04, INV-15; no accepted allocations created;
  R1 uses labeled scenarios, never statistical probabilities.
- Build order: P05.
- Related docs: [`FLOWS.md`](FLOWS.md).

### focus

- Purpose: record working sessions and real elapsed effort as facts.
- Primary archetype: service (mutation).
- Owns: focus sessions (person identity, work reference, state, mode,
  device metadata, revision); session segments (work/break/interruption/
  unclassified with correction provenance); manual actuals (duration or
  interval, precision, reported-by); correction history.
- Invariants enforced: INV-03 (passing scheduled time, running a timer,
  and completing a task are separate events); INV-09 (at most one running
  exclusive session per person; breaks/pauses are not active effort).
- Build order: P06.
- Related docs: [`FLOWS.md`](FLOWS.md), [`DATA.md`](DATA.md).

### review

- Purpose: turn history into descriptive review and inspectable insights.
- Primary archetype: aggregation (reporting + classification).
- Owns: daily/weekly review records (confirmed corrections, carry-forward
  choices, optional reflection) and learning insights (rule/model version,
  eligible sample, evidence IDs, recommendation, status).
- Invariants enforced: INV-14 (learning never silently rewrites promises,
  hard constraints, or historical measurements); completed-only samples
  disclose their limitation.
- Build order: P07.
- Related docs: [`FLOWS.md`](FLOWS.md).

### integrations

- Purpose: bring authoritative external state in as read-only projections.
- Primary archetype: provider (service + mutation of projections only).
- Owns: provider connections and calendars (opaque account ID, credential reference,
  cursor/query scope, busy policy, freshness); imported events (provider/
  series identity, occurrence identity, revision, tombstone).
- Invariants enforced: INV-02 (projections retain origin + revision),
  INV-10 (replayed events cannot create duplicate projections); external
  calendars are strictly read-only in R1; secrets live in the credential
  owner, never in records/logs/exports.
- Build order: P08.
- Related docs: [`INTEGRATIONS.md`](INTEGRATIONS.md), [`FLOWS.md`](FLOWS.md).

### sharing

- Purpose: expose selected commitment fields without leaking private data.
- Primary archetype: provider (validation + query).
- Owns: share grants (owner, recipient-bound viewer identity, explicit
  record set, field mask, expiry, revocation, version) and the server-side
  viewer projection layer that builds shared DTOs from the allowlist.
- Invariants enforced: INV-12 (shared views expose only explicitly allowed
  fields and records, including nested data and derived explanations);
  revocation applies on the next authorized fetch.
- Build order: P09.
- Related docs: [`FLOWS.md`](FLOWS.md), [`../internal/SECURITY.md`](../internal/SECURITY.md).

### Review notices

- Purpose: send a small number of useful, deduplicated notices.
- Primary archetype: orchestration (service).
- Owns: notification intents (recipient scope, type, dedup key, relevance/
  expiry, deep link, minimum safe content) and per-type/channel
  preferences with quiet hours and lead times; publishes delivery through
  notification-hub and keeps delivery receipts with that owner.
- Invariants enforced: INV-10 (idempotent retry never sends duplicate
  human-facing messages); a private reason never reaches a shared viewer.
- Build order: P09.
- Related docs: [`INTEGRATIONS.md`](INTEGRATIONS.md).

### observatory

- Owns the Planner's presentation: the frame, the six pages, overlays,
  scenery and the Auto/Day/Night sky, plus controller and keyboard focus.
- Reads every domain through `ui/src/observatory/data`; every user action is
  the owning domain's command. Preferences are the `workspace` document.
- Portal owns launcher routing and native device input; access owns opening
  the private workspace.
- Tests: page, overlay and model tests on the rig, gamepad Select on the sky
  control, an axe sweep of every page in both skies. Physical device
  acceptance is an operator gate.

## Shared Concepts

| Concept | Meaning | Owner |
|---|---|---|
| Domain | Product capability boundary that should be easy to find, test, and delete. | `DOMAINS.md` defines the map; code owns implementation. |
| Surface | API, UI, CLI, or contract layer exposing the same product capability. | `ARCHITECTURE.md`. |
| Seam | Test-substitutable boundary wired once in production. | `../internal/SEAMS.md`. |
| Requirement | Implementation-facing measurement tied back to the PRD. | `requirements/`. |
| Projection | A read-only copy of an external authoritative fact carrying origin identity + revision. | `integrations` / `sharing`. |
| Allocation | An accepted or draft reservation of effort (timed or date-level), separate from task identity, estimate, and actuals. | `calendar`. |
| Snapshot | An immutable derived result (forecast/proposal) computed from a fingerprinted input set. | `calendar` / `forecasts`. |

## Deferred Domains

Add future or intentionally deferred capabilities here only when they
are real enough to affect architecture or requirements.

| Candidate Domain | Why Deferred | Revisit Trigger |
|---|---|---|
| collaboration | Household/team editing, shared availability aggregation, and assignment are an R3 product expansion; R1 is single-user (D03). | When OT-P2-005 is scheduled and multi-subject availability semantics are designed. |
| assistant | A conversational planning interface over the same bounded commands is R2; the core loop must work with no model. | When OT-P2-002 is scheduled and the command surface is stable. |
| calibration | Statistical, calibrated probability forecasts need enough data, a documented method, and held-out evaluation (R2). | When OT-P2-001 is scheduled and adequate history exists. |
| billing | Commercial metering/subscription is R3, gated behind proven retention. | When monetization moves past the free personal product. |

## Non-Domains

These are important but should not become product domains:

- `api/internal/server/` — HTTP composition substrate.
- `api/internal/module/` — shared module descriptor type.
- `api/internal/modules/` — thin registry for boot/codegen.
- `api/internal/database/` — cross-cutting database infrastructure.
- `api/internal/temporal/` — shared timezone/interval/recurrence helpers used by many domains (a library, not an owner).
- `api/internal/httpc/`, `httpx/`, `middleware/` — transport plumbing.
- `api/internal/testutil/` — cross-domain test harnesses.
- `ui/src/observatory/{ui,state,shell,world,sky}` — Observatory pieces, state, frame and scenery.
- `ui/src/components/` — crash fallback and the standalone screen.
- `ui/src/observatory/testing/` — the test rig.

If one of these starts using product vocabulary, split the product
piece into an owning domain instead of growing infrastructure.

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system shape and extension rules
- [`FLOWS.md`](FLOWS.md) — workflows and state transitions
- [`DATA.md`](DATA.md) — data ownership and storage
- [`INTEGRATIONS.md`](INTEGRATIONS.md) — dependency contracts
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — boundary registry
- [`../internal/TESTING.md`](../internal/TESTING.md) — test strategy
