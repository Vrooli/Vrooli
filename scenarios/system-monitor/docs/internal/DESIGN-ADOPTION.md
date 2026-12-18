# System Monitor design adoption contract

Status: operator-directed redesign is active; exact-build product acceptance is unverified.

## Authority and design direction

Redesign from real diagnosis tasks. The product should be clean, professional, fast to scan, truthful under failure, and concise. Simplify composition, styling, code, and navigation; use feature-owned layout and governed RCL assets where their contracts fit. Phone and desktop are full product surfaces. The operator’s Vega Rive brief now governs composition. Follow the reference dashboard, floating navigation and compact header. Use the [route disposition](VEGA-ROUTES.md) when changing entry points. Earlier design notes below document the previous iteration.

Preserve useful behavior, data, accessibility, integrations, and operator-controlled effects. The PRD, REQ-P0-007, metric contract, and dossier constrain product behavior; they do not prescribe the visual design. Source changes and passing tests are implementation evidence, not visual acceptance. Current work and evidence are summarized in [PROGRESS.md](PROGRESS.md).

## Design disposition

### Operator feedback (open)


> It looks like your progress is still very slow and we STILL aren't anywhere closer to having the ux clean and professional and production-ready. In my previous message, I encouraged you to take on a debt reduction minded approach to get further. I think that helped some, but clearly not enough. You are still not being bold and ambitious enough. The ui I'm seeing still looks garbage and not very usable. It fails at very basic things like loading/async behavior and avoiding layout flicker, failing to have a consistent, clean design, hiding/reducing text (way too much text), and much more. Your debt reduction efforts do seem (from the limited time I've watched your changes come through) to be making things slightly better to work with. Like it seems like you are getting rid of some (but not nearly enough) hard-coded strings and values, adopting more rcl assets, and in general deduplicating code and making things easier to work with. But you still aren't going far enough in true debt reduction, as I still see a lot of issues. And you clearly haven't done anything to make the ui more professional and clean - not one iota. So try harder please because this is really frustrating

Address the open issues through larger reversible improvements to composition,
async states, and shared ownership. Keep this feedback open until exact-build
review and the required recovery evidence demonstrate the result.

### Visual candidate · graphite and sea-glass

The shared theme now uses a neutral graphite field, one card tone, one raised
tone, and a restrained sea-glass teal for action, selection, focus, and traces.
Light appearance uses the same hierarchy on porcelain-neutral surfaces. Status
colors remain semantic. The change replaces the old close stack of blue-gray
surfaces and its competing lavender accent; no routes, signals, or interactions
were removed. The design-intelligence craft references recommend one accent,
clear neutral steps, and deleting competing emphasis (01 UI Craft Rules §§1, 4,
5, 7; 08 AI-slop tells §§9–10). Tokens remain owned by `ui/src/styles/tokens.css`,
and `index.html` mirrors only the initial page colors to avoid a first-paint
flash. The theme contrast contract passes in both appearances. This is a
reversible source candidate, not an accepted design: the held exact-build render
is still required to judge hierarchy, color proportion, and real chart balance.
Rollback is limited to the palette values in those two files.

The operator rejected all earlier UI redesigns as visual targets. This includes
the Signal Desk palette and composition and the other dashboard sketches; those
mockups were removed from the working tree. Retain only original asset custody
records. Design from diagnosis tasks and product requirements; do not recreate
the rejected layouts. No concept becomes accepted through source tests or a
passing build.

The current assessment is the page headline. For local machines, actionable
alerts stay inside that attention region. On wide app containers, current
signals span a single scan row; recent changes and supporting diagnosis sit side
by side beneath it. Phone reading order places signals before chronology and
supporting tools, matching the diagnosis task. One DOM tree owns both
compositions; DOM order stays the reading order without CSS `order`. A source
test had locked in the opposite phone priority; it now asserts the contract's
signal-first order.
The supporting aside directly owns its regions without a redundant inner grid.
The recent-change region reserves a row during the selected history read,
distinguishes a settled quiet window from pending data, and shows one latest
event by default at every width; the rest expands on demand. This reduces default
desktop chronology density while retaining the full list and investigation
paths. Exact-build balance, scan speed, phone scroll cost, and visual quality
remain unverified under DTI5.

The Scripts route and Investigations panel share one bounded inventory/source
request owner and one row presentation. Rows prioritize name, availability,
description, and execution context; advanced requirements remain discoverable
in the accessible description, host-specific unavailability stays visible, and source loading is
shown in the row. This keeps recovery and meaning consistent without removing
the panel's recent-run and show-more actions. Exact-build fit remains unverified.

The shared corner-shape switch now defaults to `round`. RCL BaseStyles applies
the shape globally; System Monitor only supplies its `--corner-shape` token to
the app and portal roots. This removes a duplicate global rule and keeps a
single-token shape change. The default remains a visual candidate until the
exact-build comparison is available.

PageHeader's 2.0.5 draft now responds to its own available width. Its actions
move below the title when a pane is narrow, including a desktop content pane
constrained by the sidebar. The RCL story contract covers that narrow-pane
composition. This fixes the shared owner rather than adding a System Monitor
override; adoption still waits on the RCL release.

The Overview now uses its current system assessment as the single page headline;
the selected navigation item already identifies the route, so a second generic
"Overview" heading is redundant. This source-level hierarchy candidate retains
every assessment state and recovery action; exact-build visual review is still
required.

The five primary signals share one RCL surface. The overview now shows only
current identity, value, evidence, and the detail action. Its five mini charts,
chart-specific loading labels, and cross-route selected-sample/zoom state have
been removed: they duplicated detail history while forcing five chart models
into the always-open page. Full metric histories, time-range controls, sample
inspection, and gaps remain on the metric detail routes; the incident timeline
remains the overview's chronology. Narrow layouts use a compact ordered ledger;
wide layouts align identity, value, and action. Shared row separators provide
grouping. This is a source-level composition candidate; diagnosis speed, phone
and desktop balance, and both appearances still require exact-build review.

VegaShell owns a single five-link navigation bar for desktop and phone. BrowserRouter supplies the hosted base path. Each destination preserves machine identity. Plan, Workloads, History and Incidents currently require the local host. Incident diagnostics link to the retained log, forensics, report and script routes. Time controls belong only on pages that consume them.

Remote machine identity, reachability, reading freshness, and retry used to be
split between the persistent shell strip and a second Overview card. The
candidate consolidates them into one machine context on every route. It keeps
last-reading time, actual retry interval, paused and first-sample states, one
single-flight retry, deliberate return to the local machine, and on-demand
refresh/readiness details. The overview no longer reserves a second machine
card or a separate layout branch. This is a reversible source change; exact
phone/desktop density and screen-reader review remain held.

The phone signal ledger keeps each reading's label and value together and leaves
the detail action at the row edge. It replaces the narrow-screen four-part
vertical stack while retaining freshness, unavailable reasons, units, and
detail access. A source audit found the narrow-card
fallback at 24rem also replaced this layout on standard phones: with the current
16px app gutters, card inset, and borders, 360–375px viewports leave 294–309px
for a row.
The fallback now starts below 18rem, preserving the compact ledger at those
widths and stacking only in narrower panes. Rollback is the single container
threshold in `MetricCard.css`; exact viewport fit and trace legibility remain
unverified under the hold.

Plan combines scheduling and capacity into one view rather than separate Schedule and Capacity tabs. Order is deliberately sparse: a compact snapshot/action bar, a one-line verdict, the adaptive Memory / CPU / GPU memory tiles (Pool Atlas, aggregating multi-GPU or multi-CPU pools into per-pool rows, honest unknown states, no GPU sections when none exist), then the live multi-series capacity timeline with actual queue work (Scheduled work) and local Planned runs beneath it. Long hero copy, example templates and the timeline fold are gone; planned rows keep draggable 15-minute time tracks and the Undo/Confirm bar outside the form, and the composer stays compact. The planner is useful without the reservation model: plain-language cards explain **Reserved space** (apps/jobs that asked Vega to keep room free), **GPU use to review** (unreserved or over-reserved GPU activity; no CPU/memory noise), and **Good times for heavy work** (tightest pool, most headroom, quietest weekly window, best and tightest next-24h forecast hours). The Monday–Sunday weekly rhythm and next-24-hour forecast room follow, and one Details card switches between Reservations (plain wording over the claims table, sizing evidence and GPU reconciliation), Queue, Policy and Run history; "claims" jargon stays in deeper diagnostics rather than leading. This is a reversible source change (`SchedulePlanner.tsx`, `ScheduleBoard.tsx`, `JobComposerDialog.tsx`, `SchedulePlanner.css`, `CapacityTimeline.tsx`, `scheduleModel.ts`, `CapacityPage.tsx`, `PoolAtlas.tsx`, `CapacityOperations.tsx`, `CapacityInsights.tsx`, `ScheduledWorkList.tsx`, `UsageHeatmap.tsx`); forecasts never reserve capacity.

Capacity's weekly usage grid and 24-hour forecast preserve their pointer
readout and now share it with keyboard users: one grid stop moves by weekday
and hour, and one horizontal listbox stop moves through the forecast. The live
readout and selected evidence stay the same for both inputs. The interaction
can be rolled back in `UsageHeatmap.tsx`; focused component and page tests cover
both paths. The visible focus ring remains in the feature stylesheet because
BaseStyles 1.3.6 scopes its ring to RCL-marked controls and surfaces; attempts
to open a governed BaseStyles draft by either library or catalog ID returned
`not_found`. Move this rule to the shared owner once its draft route is
available.

Route, metric-detail, and deferred Overview code loading now share one delayed,
absolute RCL progress rail instead of generic card skeletons. It does not claim a
destination layout or move content; quick chunk loads stay silent, sustained
loads expose one polite status, and reduced-motion users receive no sweep. Data
reads keep their real reserved skeletons. This is a source behavior contract,
not a visual acceptance claim. Published Progress 1.0.8 does not honor reduced
motion for linear indeterminate bars, so the app keeps a narrowly scoped
cascade override while Progress 1.0.9-draft.1 carries the shared fix. Removing
that override depends on a released and adopted RCL version.

Recent-change rows place relative time beside the concise event summary to
reduce vertical scan cost. Opening an entry retains its exact time and full
comparable evidence. The source tests preserve the detail action contract;
rendered density remains unverified under the capture hold.

### Independent source review and response — 2026-12-11

A read-only hostile review found the missing inline CPU/memory process evidence,
the unresolved Automatic Triggers summary, an unbounded investigation-cooldown
read, and nested card framing in unknown-run recovery. The signal rows now
restore opt-in CPU and memory attribution from the existing detailed-metrics
response. The observation time gates the figures; stale, future, or missing-time
data stays hidden. Remove the `quickProcesses` wiring and disclosure styles to
roll this candidate back. Cooldown reads now use the shared request deadline and
leave Retry available after timeout. Unknown-run recovery uses one warning alert
inside its existing spawn surface rather than another card. These are source
changes; their visual weight remains unreviewed on the held exact build.

Automatic Triggers remains unresolved: current source and the service contract
do not establish an authoritative five-family proximity/readiness source. No
summary values are inferred from the unrelated investigation cooldown. Resolve
through the existing DTI3 EX8/EX12 choice and operator review when the capture
hold clears.

## Scope

Deliver all existing routes: `/`, `/metrics/cpu`, `/metrics/memory`, `/metrics/disk`, `/metrics/network`, `/metrics/gpu`, `/forensics`, `/logs`, `/capacity`, and `/scripts`. Cover the thirteen dossier surfaces: Overview; CPU/ownership; Memory/paging; Disk; Network; GPU; Forensics; Capacity/policy; Logs; Scripts; Investigations/reports; Settings/shared controls; Devices/infrastructure. Include cross-cutting shell, editors, motion, appearance, accessibility, unknown-result recovery, and source/build identity on every affected surface.

Repair the UI, API/domain, and governed shared assets/contracts needed for those journeys. Inspect and improve shared RCL assets through drafts so other scenarios inherit genuine component fixes. Fix all six named product defects (sidebar adoption, missing disk history, chart navigation, hard-coded storage capacity, mount inventory, and pervasive spacing/nesting/polish), restore retained features, and remove orphaned code in the same change. Preserve PRD obligations and existing webhook, profile, and storage behavior. New prediction/correlation features, custom collectors, distributed tracing, a dashboard builder, a separate native mobile app, new transport protocols, commercialization, and external publication are outside this redesign.

## Unresolved feature-retention decision

**Inline signal quick-evidence disclosures remain an operator choice.** The
current candidate restores a compact in-row CPU/memory process disclosure while
retaining the detail routes. The expanded CPU, memory, disk, network, and GPU
evidence remains in the corresponding detail views; the shortcut does provide
faster in-place access, especially for CPU and memory attribution, so equivalent
data does not prove equivalent diagnostic effort.

The exact-build card must compare the current one-action row with the explicit
quick-evidence control on phone and desktop, using a CPU incident and a memory
pressure task. Record whether operators identify the top contributing process
and reach the relevant history/evidence faster, alongside visual clutter,
reflow, keyboard use, and unavailable-data behavior. Keep the control only if
it improves diagnosis enough to justify its extra action; otherwise accept the
single detail route. Until EX8/EX12 review and the operator's exact-build choice,
the source simplification is a candidate, not an approved feature removal.

**Automatic Triggers remains an owner decision; do not imply it was intentionally removed.** The former Dashboard showed threshold proximity and cooldown readiness for disk, CPU, memory, network, and process-anomaly triggers. The current Dashboard lacks that five-family summary. Current System Settings is authoritative for monitor activation and its exposed thresholds/policies, but it does not provide the summary's per-family proximity or cooldown readiness. A cooldown read remains available, but its in-memory value resets when the API service restarts; it does not establish durable history. Notification Hub controls delivery preferences, not trigger readiness.

Evidence: [lost-function survey](<~/.vrooli/research/topics/design-to-implementation/runs/vega-issue-survey-20261112/LOST.md#1-automatic-triggers-panel-gone>), [InvestigationsSection.tsx](../../ui/src/features/investigations/components/InvestigationsSection.tsx), and [SystemSettingsModal.tsx](../../ui/src/features/settings/components/SystemSettingsModal.tsx).

Prepare one phone-readable choice card through DTI3 EX8/EX12. Explain trigger, threshold proximity, and cooldown. Offer: (1) restore a read-only summary from an identified authoritative source, with proximity, freshness, and unsupported states; (2) place verified status in an existing screen with a clear path from Investigations; or (3) remove the capability. Show the exact build on affected phone and desktop states in both appearances, and record build identity and the operator's choice. Feature removal requires an explicit operator choice; it never auto-approves. Do not invent write controls or remove compatibility code before that decision. The DTI5 capture hold currently prevents this proof.

## Preparation dispositions

| Item | Preserve and verify |
|---|---|
| D1 Remote subject | Preserve verified remote capability. Never show local data under a remote label. Make local-only actions explicit and provide an intentional return path. Test switching and late results. |
| D2 Pause and follow | State what is frozen; presentation pause must not imply collection or evaluation stopped. Preserve history selection and deliberate return to latest. Test polling and off-screen behavior. |
| D3 Investigation | Preserve actual profile/auto-fix authority, launch review, lifecycle, and read-only reconciliation of unknown outcomes. No blind retry or implied time-range input. Prove with qualified disposable fixtures. |
| D4 Settings and policy | Distinguish draft, effective, and readback values; preserve real units, bounds, whole-object Settings and per-key Capacity semantics, and honest partial/unknown outcomes. Test save, reset, failure, delay, newer drafts, and subject changes. |
| D5 Light and identity | Use verified original Vega logo bytes unchanged. Calibrate light appearance within the new design and inspect both appearances, contrast, and compact identity. |
| D6 Simulation | Preserve useful demo/debug access with persistent simulation labeling. Canned output must not appear to be host evidence. Prove discoverability and provenance. |
| D7 Scripts | Preserve inspection and qualified execution, built-in read-only behavior where required, and verified custom authoring. Do not invent persistence. Prove content, authority, output, and unknown-run recovery. |
| D8 Inspection | Prior chart proposals are not visual requirements. Choose evidence by diagnosis value; compare matching tasks, states, and viewports. |
| D9 Adoption | The operator's first-principles mandate governs visual design; PRD and REQ-P0-007 govern product obligations. Verify source precedence, coverage, originals, and exact build. |
| D10 View entry | Viewing a route must not silently change effective monitoring or collection state. Preserve explicit activation and verify entry/return with collection on and off. |

## Acceptance gate

Independently review each complete surface against real tasks on one exact build. Record source and served build identity, governing originals, applicable decisions, and matching phone/desktop captures in both appearances. Operate the journeys and relevant failure/recovery paths; classify expected differences, unresolved behavior, and defects. Route feature-removal cards through DTI3 EX8/EX12. A screenshot or passing suite alone is not acceptance.

Verify keyboard and focus, labels, dense-data legibility, contrast, 44px targets, responsive bounds, safe areas, 200% zoom, and reduced motion where applicable. Use qualified disposable fixtures for effects. Record unavailable device or assistive-technology proof and its return condition rather than claiming a pass. Synthetic evidence must be labeled. Missing, invalid, stale, unsupported, or failed observations must never appear healthy or as measured zeroes.

The DTI5 exact-build capture and DTI3 restart hold remains active. Do not capture or restart until released. Continue independent offline work. Whole-product acceptance, phone/desktop review in both appearances, named native-host qualification, and end-to-end incident recovery remain unproven.
