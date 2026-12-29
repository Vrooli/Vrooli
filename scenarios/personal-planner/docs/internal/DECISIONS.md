# Decisions — Personal Planner

## Purpose Of This Document

This document records durable decisions and tradeoffs future agents
should not accidentally relitigate.

Use this document when a choice:

- affects multiple files or future agents,
- rejects a plausible alternative,
- changes architecture, deployment, data, security, monetization, or
  testing direction,
- needs a revisit trigger.

Routine implementation log entries belong in [`PROGRESS.md`](PROGRESS.md).
Known unresolved issues belong in [`PROBLEMS.md`](PROBLEMS.md).

## Decision Log

D01–D09 are the operator-accepted decisions from the "Adaptive Personal
Planner — Complete Vrooli Implementation Plan" (§1.3). R1–R10 are the
redesign decisions (BUILD.md D1–D10, taken by the lead on the 2026-12-18
commission; the operator may refine them). The rest are Vrooli-shape choices.

| Date | Decision | Context | Consequences | Revisit Trigger |
|---|---|---|---|---|
| 2026-09-18 | D01 — Suggestions and previews are applied by the user, not automatically. | The product must never silently rewrite a plan or promise. | Proposals return candidate operations that write nothing; apply is a separate explicit, revalidated command; what-if has no side effects. | Opt-in automatic flexible rescheduling within declared bounds (R3, OT-P2-004). |
| 2026-09-18 | D02 — Hybrid planning model. | Fixed events, flexible timed sessions, date-assigned effort, and an unscheduled backlog must coexist without double-counting. | Allocations conserve demand on split/move (INV-07); a child allocation shares the parent's quantity rather than cloning it. | Only if the model proves insufficient for a real journey. |
| 2026-09-18 | D03 — Individual private workspaces (single-user R1). | Household/team collaboration is deferred to keep isolation simple and correct. | Every read/write/job/projection/cache is workspace-scoped (INV-01); no multi-person aggregation in R1. | Household/team collaboration expansion (R3, OT-P2-005). |
| 2026-09-18 | D04 — Optional read-only external calendars. | External obligations should inform capacity without the product owning them. | Provider access is read-only at scope and adapter; no writeback path in R1; feature degrades cleanly when absent. | Two-way provider writeback (R3, OT-P2-006). |
| 2026-09-18 | D05 — Optional timers and reviews. | Tracking friction must not drive abandonment. | Manual planning is fully usable without ever starting a timer or completing a review; both are optional and skippable. | Only if evidence shows the optional path harms the core loop. |
| 2026-09-18 | D06 — Selective read-only sharing. | Owners share chosen commitment fields, not their whole plan. | Shares are server-side field-masked DTOs to a recipient-bound viewer, revocable, read-only, and non-leaking (INV-12). | Richer collaboration/editing (R3). |
| 2026-09-18 | D07 — One shared scheduling owner. | Multiple apps (Daily, Cadence, agent work) need availability/scheduling without duplicating a scheduler. | Personal Planner is the single scheduling authority; consumers submit normalized intent and read accepted schedules through contracts; a shared DB is never the integration API. | Only if a second authoritative scheduler is ever justified (strongly discouraged). |
| 2026-09-18 | D08 — Observatory day/night UX. | Beauty and calm are explicit product requirements, not decoration; the coordinated landscape is the retention wedge. | Coordinated day/night scenes, Auto/Day/Night control, truthful time geometry, and WCAG 2.2 AA as a visual release gate; the scene is decorative and never blocks content. | Only on an approved successor visual direction. |
| 2026-09-18 | D09 — Local Vrooli implementation, deterministic no-AI core. | The core planning loop must work with no model configured. | Scheduling/capacity/forecast logic is a pure deterministic Go kernel; any assistant (R2) is optional, treated as data, and never a prerequisite. | Optional conversational assistant / calibrated statistical forecasts (R2). |
| 2026-09-18 | Scenario name `personal-planner`; "Planner"/"Observatory" are working labels, not a permanent brand. | A permanent product name/logo/slogan has not been chosen. | Working labels are replaceable configuration; branding hooks stay valid but generic until a name is selected through brand-manager. | When a permanent product name is chosen. |
| 2026-09-18 | SQLite is the default storage substrate. | Start scenario-owned and in-process; no external resource process for R1. | Per-domain schema co-located via SchemaProvider/EnsureSchemas; a relational resource (e.g. Postgres) is adopted only when measured scale or the partial-unique one-session guard justifies it, through the Scenario Dependency Analyzer. | Measured scale or the one-exclusive-session concurrency guard at scale. |
| 2026-09-18 | Deterministic no-AI core (scenario-level restatement of D09). | The product must not depend on a model for correctness. | The scheduling/capacity/forecast kernel is pure and side-effect-free; a missing model never breaks the core workflow. | R2 optional assistant. |
| 2026-09-18 | The unused legacy `calendar` scenario was removed before generation. | It was undeveloped and held no live scheduling data. | Nothing to migrate at R0; if legacy/external data appears later, follow plan §3.3 (stable ID mapping, dry-run counts, provenance, rollback) rather than treating old events as actuals. | If real legacy or external scheduling data appears. |
| 2026-09-18 | scenario-authenticator required; notification-hub optional. | Identity and private-workspace isolation are non-negotiable; notification delivery is not. | Scenario refuses to start without an identity provider; without notification-hub, notices stay in-app and the product remains fully usable. | Only if the dependency model changes. |
| 2026-12-18 | The approved v4 Observatory redesign is the UI, matched element for element. | Operator commission 2026-12-18: match the v4 design exactly, debt-first. | `ui/src/observatory` ports the v4 DOM and stylesheet; the old UI is deleted; D08's principles stand with v4 as their oracle. | An approved successor design. |
| 2026-12-18 | The Observatory draws its own frame (file-scoped shell ejection). | The v4 frame moves with the page over a scenery world; `AppShell` has no slot for it. | `Shell.tsx` and `Chrome.tsx` own the frame; the library supplies `ErrorBoundary/1` and `useLocale/1`; recorded in `../reference/component-library-gaps.md`. | `AppShell` gains world, top-bar and phone-sheet slots. |
| 2026-12-18 | R1 — Owner sees connected-calendar titles. | v4 shows meeting names; hiding them is not seamless. | Titles are owner-only; sharing projections and exports keep their privacy. | A privacy requirement that forbids storing titles. |
| 2026-12-18 | R2 — Capacity follows the day's hours. | "Free" must equal hours − meetings − planned − buffer. | No hidden daily cap; the clamp derives from availability. | Never without a visible control. |
| 2026-12-18 | R3 — Someday is a durable triage state. | A far-future snooze is a hack. | `triage_state=someday`, out of Inbox and Today, listed under Someday. | — |
| 2026-12-18 | R4 — FYI is a per-source kind. | v4: "FYI never counts". | Sources are `me` or `fyi`; FYI items never count against the day; native events keep per-event availability. | — |
| 2026-12-18 | R5 — ISO weekdays on the wire. | One conversion point. | Mon=1..Sun=7 on the wire; the UI model is Mon=0 and converts only in its data adapter. | — |
| 2026-12-18 | R6 — Weekly priorities record. | "Choose next week's top 3" had no model. | Up to three work items or goals per ISO week, owned by Review; Today and Calendar show them. | — |
| 2026-12-18 | R7 — One goal per task. | v4 shows one goal chip per task. | `work_items.goal_id`; milestones keep their single link; goal rollups read it. | A need for multi-goal work. |
| 2026-12-18 | R8 — Task kinds `deep`, `admin`, `errand`, `other`. | v4 kinds; a routine is not a work kind. | Labels are i18n; estimate padding is per kind. | — |
| 2026-12-18 | R9 — Sources are data, no fake ones. | No Health scenario exists; v4's Health row was sample data. | The source registry drives Calendar, Inbox and Settings; a new app appears without UI work. | — |
| 2026-12-18 | R10 — Google OAuth connect is not in the UI. | Authorization rules: connection is credential-authority owned. | Settings shows connections and sync only. | A credential-owner OAuth route. |
| 2026-12-18 | Machine activity is FYI from Vrooli Events. | Agent runs, image jobs and cleanups are worth seeing, never worth planning around. | Stored apart from work (`source_activity`), never schedulable or counted; "tell me when it ends" is a watch. | — |
| 2026-12-18 | The server resolves "open in app" links. | Hosts differ by how the browser reached Planner (tunnel, LAN). | `open_url` is absolute for the request's host, empty when unresolvable; the UI shows Open only when set. | — |
| 2026-09-19 | Use the generated `react-vite` scenario documentation contract. | Scenario scaffold was generated from the template. | Docs start with stubs and maturity metadata in `docs/manifest.json`. | Revisit when scenario adopts a different template or doc contract. |
| 2026-12-22 | A flexible block whose time passes un-finished is kept as non-counting "missed" history, not erased. | The autoplacer previously moved the same allocation forward, so Today/Calendar lost every passed un-done block and the "slipped" group could never populate. | A passed, still-open flexible block becomes state `missed` on its original day; the placer places the remaining work as a new accepted block; the calendar feed returns misses with `status: "missed"` and `counts: false`; Today shows them with a "moved to" link; capacity and the placer read only `accepted`, so a miss never counts twice. | If misses should stop being auto-replaced (owner-rescheduled only), or if a same-day miss should not re-place until the owner acts. |

## Superseded Decisions

| Date | Superseded Decision | Replacement | Details |
|---|---|---|---|
| 2026-12-18 | 2026-09-18 — `react-vite` + `vrooli-default` kit re-themed to Observatory on the token plumbing and library shell. | The v4 Observatory with its own frame and stylesheet. | Tailwind, the design-token files and the library shell were removed on 2026-12-19. |
| 2026-12-18 | 2026-09-21 — one fixed procedural sky with a zodiac motif on Goals. | The v4 world: procedural stars and Milky Way, constellations on Goals at night, per-page plates, scroll camera. | `ui/src/observatory/world`. |
| 2026-12-19 | 2026-12-11 — G4 Month calendar empty states for Portfolio completeness. | Retired with the old Month view. | Re-decide if the v4 Calendar shows Portfolio rows with partial or stale state. |

## Cross-References

- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — system decisions
- [`../concepts/DATA.md`](../concepts/DATA.md) — storage substrate and migration decisions
- [`../concepts/INTEGRATIONS.md`](../concepts/INTEGRATIONS.md) — dependency decisions
- [`PROBLEMS.md`](PROBLEMS.md) — unresolved drift and debt
- [`PROGRESS.md`](PROGRESS.md) — completed work history
