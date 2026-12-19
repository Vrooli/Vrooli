# Integrations — Personal Planner

## Purpose Of This Document

This document is the canonical dependency contract for Personal Planner:
which Vrooli resources it uses, which scenarios it depends on, which
third-party services it integrates, and how each fails. It is the
authority the "Dependency Decisions" gate (START-HERE Gate 4) reconciles
against [`../../.vrooli/service.json`](../../.vrooli/service.json).
Configuration keys for every integration live in
[`../reference/configuration.md`](../reference/configuration.md).

The governing principle is **reuse over rebuild** (plan §3): use shared
Vrooli owners first, then a scenario CLI/resource, then a direct API.
Personal Planner is itself the **single scheduling authority** — other
scenarios submit scheduling intent and read accepted schedules through
its contracts; a shared database is never the integration API (plan §15).

## Dependency Inventory

| Dependency | Kind | Required | Startup policy | Purpose |
|---|---|---|---|---|
| SQLite (in-process) | Storage substrate | Yes | n/a (embedded) | Authoritative per-domain persistence. |
| scenario-authenticator | Scenario | Conditional | optional | Upstream verifier for configured native Vrooli identities and selective-sharing recipients. |
| notification-hub | Scenario | No | try_start | Reminder + risk-notice delivery with quiet hours and receipts. |
| Shared event transport | Platform | No | reuse | Domain event envelope + receipts for outbox delivery. |
| Credential storage owner | Platform | Conditional | reuse | Read-only external-calendar provider tokens; never in logs/exports. |
| External calendar provider (Google fallback) | Third-party | No (optional feature) | on-connect | Read-only import of external obligations into capacity. |
| Portfolio steward | Scenario CLI contract | No (optional) | owner-triggered | Read versioned project milestones into Planner's private planning review; never write to Portfolio. |
| Daily / Cadence / agent work | Scenario (consumers) | No | contract | Submit scheduling intent; read accepted schedule. Personal Planner is their dependency, not vice versa. |

No mandatory Vrooli *resource* (Postgres/Redis/Qdrant/Ollama) is declared
for R1. Any future resource is added only when measured need justifies it,
through the Scenario Dependency Analyzer.

## Vrooli Resources

- **SQLite (in-process):** the default storage substrate; no external
  resource process. See [`DATA.md`](DATA.md) for the schema model and the
  single documented condition (the partial-unique one-exclusive-session
  guard at scale) under which a relational resource could later be
  adopted.
- **No AI resource in R1:** the deterministic scheduling/capacity/forecast
  core requires no model. If an optional assistant is added (R2), it is
  obtained through the repository's role/router mechanism, treated as
  data, and never made a prerequisite of the core workflow (plan §18.3).
- **Third-party packages** (npm/go/pip) are governed by the Scenario
  Dependency Analyzer, not hand-edited into
  `.vrooli/dependencies/approved-dependencies.json`. Notably a mature
  timezone/recurrence library (RFC 5545 semantics) will be needed for the
  `calendar` domain and must be found + installed through SDA.

## Scenario Dependencies

### Portfolio schedule projection (optional)

Planner consumes the published `portfolio.schedule-projection` v1 milestone
JSON via Portfolio's `portfolio-projection --line <ID>` CLI operation. It separately
consumes the `portfolio.schedule` v2 schedule via
`portfolio-schedule-projection` (Calendar date tags, Inbox changes, the daily
reminder). It does not
read Portfolio files or import Portfolio code. Configure
`PERSONAL_PLANNER_PORTFOLIO_READER` as a JSON argv array (for example,
`["python3","/path/to/steward.py"]`); Planner appends the public CLI
arguments without invoking a shell. If unset or unavailable, local
planning stays fully usable. Milestone observations are
bounded to 15 seconds and 1 MiB, validated for contract version, complete
scope, date-only semantics, and freshness, then stored only in the
authenticated Planner workspace. The schedule view persists its versioned
last-complete copy and shows stale, partial, unavailable, incompatible, or
legacy freshness state after source failures. Acceptance and undo are local
decisions. See [`../operations/PORTFOLIO.md`](../operations/PORTFOLIO.md) for
operations and the consumer contracts.

### Vrooli identity

Planner opens with the existing Vrooli Desktop owner connection or verified
managed Access on its own origin. A configured scenario-authenticator
verifies native Vrooli identity proof for API and CLI callers. The verified
subject selects one private workspace. Verified recipient identity is
required for selective shares. Identity supplied in a business payload has
no authority.

### notification-hub (optional)

- **Why:** deliver a small number of useful notices — upcoming fixed
  commitments, latest-safe-stopping-time, review reminders, material
  deadline-risk changes, provider reconnection, and failed queued owner
  updates — with per-type/channel controls, quiet hours, and lead times.
- **Contract:** the `notifications` domain emits an *intent* (recipient
  scope, dedup key, relevance/expiry, deep link, minimum safe content);
  delivery + receipts belong to notification-hub. Retries are idempotent
  and never produce duplicate human-facing messages; a private reason
  never appears in a message directed to a shared viewer.
- **Degraded behavior:** notices remain visible in-app only; no external
  channel delivery. The product stays fully usable.

### Nooch (formerly Daily), Cadence, and agent work

These scenarios consume Planner's scheduling contracts. Planner owns
availability and reservations, while each source owns content, eligibility,
and domain completion. The [source-intake workflow](../operations/SOURCE-INTAKE.md)
accepts human review observations exported from Agent Manager task records.
Nooch's saved meal plan can hand off active prep to the filtered Planner
source view. The owner records the observed revision and explicitly reserves
time through the same Calendar constraints used by native work.
The separate Agent work fixture exercises passive run milestones. The full
normalized contract design and remaining kinds are in plan §15.1–15.3.

Where a consumer scenario is absent or lacks an API, ship the **exact
contract + a fixture adapter** and keep that live-integration gate
explicitly open — do not fabricate a live integration or build an
unrelated substitute source (plan §15.8, §21.4). Examples:

| Source | Submits | Planner response | Source stays responsible for |
|---|---|---|---|
| Nooch (nutrition-planner) | Active prep from a saved meal plan and its civil date | Preview and explicitly accepted prep time | Recipe, effort evidence, meal date, and consumption status. |
| Cadence | Draft/review work, content milestone, publication marker | Human work sessions + conflict/forecast info | Draft body, channel versions, publication status. |
| Agent Manager | Owner-exported task review observations and withdrawals | Human attention reservations | Task status, execution, run results, artifacts. |

A dinner with 10 minutes active prep and 30 minutes unattended cooking is
**not** 40 minutes of exclusive attention; a publish-at-09:00 automation
may reserve zero human minutes while its review reserves 20 earlier. The
adapter supplies that distinction explicitly.

## Third-Party Services

### Read-only external calendars (optional feature, R1)

- **Provider:** provider-neutral adapter interface; **Google Calendar is
  the recommended first implementation/fallback target**, not an assertion
  the user uses it. Microsoft Graph and Apple/CalDAV are later adapters.
- **Access:** strictly **read-only**, enforced at both requested scopes
  and adapter implementation — there is no provider mutation path behind
  the UI in R1. Tokens are stored in the credential owner and never pasted
  into logs, bundles, exports, or docs.
- **Sync model:** adapters list calendars, do initial + incremental reads,
  normalize identities/time semantics, report deletions, refresh
  credentials through the owner, and expose health. One durable cursor per
  connection/calendar/query scope, advanced only after a batch is durably
  processed. Google's incremental flow (full read → retained sync token →
  changes incl. deletions; invalidated tokens force a scoped full
  resync) and Graph's calendar-view delta model are followed per their
  current official docs; a moved recurring instance keeps a stable
  original-instance key (never merged into a second appointment).
- **ICS** import/export is a separate manual fallback (see
  [`DATA.md`](DATA.md)).

Google Calendar is available for an installation-provisioned grant bound to
one verified Planner workspace. The runtime uses the platform credential
authority for the refresh credential, obtains a short-lived access token,
and requires Google to attest the exact `calendar.readonly` scope. Open
Settings → Integrations and select **Sync calendar**. The primary calendar
is selected by default. An installation can select a different calendar by ID.

The first refresh imports expanded occurrences from the previous month through
the end of the same month next year in the planning timezone. Later refreshes
apply changes and deletions against the stored cursor. A new month, a change
of timezone or calendar, or an expired cursor triggers a complete replacement.
An incomplete refresh keeps the previous snapshot. Planner reserves last-known
busy time and marks coverage stale after a failed refresh, after 30 minutes
without a successful refresh, or outside the imported date window. Transparent
events and working locations consume no capacity. Busy all-day events keep
their dates across timezone changes.

**Disconnect** retains the imported snapshot and excludes it from capacity.
**Reconnect** refreshes it before including it again. If Google revoked or
expired the grant, renew it through the installation's credential authority
before synchronizing. Provider sync currently runs on demand in Planner.

The [operator setup and evidence gate](../operations/GOOGLE-CALENDAR.md)
documents the configuration and consent prerequisite.

## Failure Modes

| Dependency | Failure | Behavior |
|---|---|---|
| scenario-authenticator | Unavailable | Vrooli Desktop and configured managed Access can still open their workspaces. Native identity verification is unavailable. |
| notification-hub | Unavailable/degraded | Notices remain in-app; delivery retried idempotently; no duplicate messages. |
| Credential owner | Token expired/revoked | `PROVIDER_REAUTH_REQUIRED`; last-known busy facts retained with a reconnect path. |
| External provider | Outage / rate limit | Bounded exponential backoff with jitter; retain stale busy intervals with a freshness warning; feasibility marked uncertain. Never treat provider failure as new free time. |
| External provider | Cursor invalidated | Scoped full resync into a replacement snapshot, switched in only after success; native tasks/schedules/history untouched. |
| Consumer source (Daily/Cadence) | Absent or no API | Ship contract + fixture adapter; keep the live-integration gate open; local manual use stays complete. |
| Consumer source | Constraint revision changed mid-plan | Apply detects the mismatch, leaves accepted allocations unchanged, and requests refreshed inputs (`SOURCE_CONSTRAINT_STALE`, fixture F08). |
| SQLite | Corruption / write failure | Command returns a failed state; user input preserved with retry/export; never claims saved. |

## Cross-References

- [`DOMAINS.md`](DOMAINS.md) — domains that own each integration
- [`DATA.md`](DATA.md) — projections, cursors, import/export
- [`FLOWS.md`](FLOWS.md) — source/provider/notification flows
- [`../reference/configuration.md`](../reference/configuration.md) — configuration keys for every integration
- [`../internal/SECURITY.md`](../internal/SECURITY.md) — credential and token handling
- [`../operations/RUNBOOK.md`](../operations/RUNBOOK.md) — operating integrations

### Nooch

Nutrition Planner meal, prep, cooking, shopping, and fasting handoffs open an
editable proposal in the owner’s Personal Planner session. The proposal carries
versioned `nutrition_origin` separately from the event's editable title, notes,
and time. Opening a handoff never creates an event; the owner saves the proposal.
For prep and cooking, the owner chooses local time and resolves a repeated daylight
saving time before save. Typed source command keys are scoped to the verified owner.
The linked editor reconciles a saved event by source, reopens it by event ID, and
can edit, cancel, or restore it while retaining immutable provenance. Older prep
and cook links continue to read and preserve their legacy `meal_origin` records.
Meal dates, leftovers, recipes, and food history remain in Nutrition Planner. See
[`../nutrition-event-contract.md`](../nutrition-event-contract.md) for request shapes
and revision behavior.
