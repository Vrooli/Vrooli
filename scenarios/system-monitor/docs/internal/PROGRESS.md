# System Monitor delivery status

## State

The redesign remains an unaccepted source candidate. DTI5 holds exact-build
capture and the DTI3 restart gate. Do not render the product, run BAS against it,
or restart it while the hold remains. See [design decisions](DESIGN-ADOPTION.md),
[signal contract](METRIC_CONTRACT.md), and [open defects](PROBLEMS.md).

## Current source candidate

- **Truth and recovery:** signal contracts validate units, ranges, freshness,
  and counts. Bounded reads expose retryable failure and retain last-good
  evidence; timed-out writes reconcile through readback. The broad direct-read
  audit and end-to-end storage/report proof remain open.
- **Overview:** the assessment and current signal ledger lead into diagnosis
  tools and chronology. Five overview mini-charts and their duplicate navigation
  state were removed; full history and sample inspection remain in metric
  details. Remote identity, local-only capability, and recovery paths remain.
  Desktop grid placement emphasizes the signal ledger and naturally closes gaps
  when data-dependent regions are absent; at a 64rem content width the five
  signals form a single scan row with vertical separators. Phone reading order
  is signals, recent changes, then supporting tools. On wide screens, signals
  span the first row and chronology and supporting tools sit side by side below,
  using DOM order directly rather than a second CSS `order` sequence.
- **Visual hierarchy:** state now colors the assessment heading instead of
  drawing a leading stripe, and stale evidence no longer adds a second stripe
  to every diagnostic surface. The stale state remains in the DOM and is still
  named by the assessment/machine context.
- **Loading:** the app route boundary owns the async fallback and reserved page
  geometry, including lazy metric details; detail routes retain their own error
  boundary. Deferred workspaces use a compact progress region. Route navigation
  uses React transitions to retain the outgoing view during normal navigation.
  Metrics and other data reads reserve their own geometry. The incident timeline
  suppresses metric changes from a prior time range while the selected range is
  loading, rather than presenting stale-window events as current.
  The timeline reserves a compact row while history loads, reports a settled
  quiet window explicitly, and shows one latest change by default at every
  width; the rest expands on demand.
- **Shell controls:** desktop keeps machine, range, pause, agent, and collection
  status visible. Appearance, settings, and system output are grouped under one
  labeled Tools control; phone uses Overview, Forensics, Logs, and Capacity as
  thumb tabs, with Scripts and Reports in the full route menu.
- **Remote context:** one persistent machine strip now owns remote identity,
  presence, freshness, retry, and return-to-local across routes. The Overview's
  duplicate machine card and its conditional layout slot are removed. Unreachable
  checks and refresh errors remain available on demand.
- **Shared assets:** System Monitor uses RCL shell, controls, cards, time inputs,
  and theme tokens. RCL BaseStyles now owns the shared visually-hidden utility;
  System Monitor's local `.sr-only` clone is removed. PageHeader and Progress
  changes remain drafts pending release. The shell imports `AppShell/2` in
  sidebar density, and the installed RCL package exposes version 2.1.12, but
  the live component catalog omits AppShell and adoption preflight returns
  `not_found`; registry-level adoption evidence is unresolved. The open Menu
  draft repairs a malformed reduced-motion rule
  (`@media` was missing); Menu is absent from the RCL live index despite its
  manifest and draft files. From the RCL scenario, list/get/test/draft-begin
  cannot resolve it. Indexing currently fails the release-repair digest check
  for CollectionList 1.3.6, whose source is deleted in the shared worktree.
  That integrity conflict was left untouched. A minimal JSDOM check did not
  reproduce the reported consumer failure, so Menu remains unverified and
  unadopted.
  Popover selector changes were not established as the cause. A Button draft is
  also being edited in the shared tree; preserve that concurrent work.
- **Visual candidate:** dark and light themes now share a graphite/porcelain
  hierarchy with restrained teal action and chart accents. All 10 theme
  contract tests pass; appearance and chart balance remain unreviewed.
- **Stale evidence:** remote snapshots retain full text contrast and use a
  warning edge as the secondary cue; the machine strip remains the explicit
  freshness label. This replaces whole-surface opacity and saturation loss.
  Its relative age now uses the same compact formatter as machine presence,
  alerts, and signal evidence.
  Supporting regions stack with a flex column instead of a nested single-column
  grid.
- **Reports:** saved reports are flat rows inside one RCL panel; report details
  use a section divider. Removed the repeated type badge and long visible
  timestamp while retaining the exact timestamp in the time element and title.
- **Chart inspection:** pointer selection now shows an aligned cursor, selected
  series points, and a compact in-plot value readout without changing plot
  height. The slider remains the precise keyboard/touch path; focused chart
  suites pass (32 tests).
- **Capture integrity:** BAS source now treats HTTP error responses as partial
  evidence and waits for fonts plus a quiet layout window. Its browser capture
  remains held.

## Offline verification

The current source passes the UI production type-check and build. The full
single-worker suite passed before the latest phone-navigation adjustment (105
files, 936 tests); focused phone-navigation coverage passes after it (1 test).
Assessment and composition suites passed after the state hierarchy cleanup (64
tests). After consolidating remote context, the focused machine, composition,
and App integration suites pass (66 tests); the App's detail-section helper now
waits for lazy content before interacting with it. The monitoring hook's
subject-switch, request-order,
pause/resume, and suspended-render suites pass (77 tests). Signal provenance is
available through a compact RCL tooltip without adding routine source strings to
the overview. The focused overview composition/timeline suites (21), signal-ledger
suites (33), and theme contract (10) pass. API `go test ./...` and race checks on
repositories, services, and collectors pass; Linux arm64, macOS arm64, and
Windows amd64 cross-builds pass. These builds do not qualify native hosts.
Offline BAS tests cover request/browser failures, readiness, wait budgets, and
layout flicker, but not the served product. DTI5 still holds rendered review,
capture, and restart; source checks do not establish product acceptance.

## Debt measurement

The latest authored-line census is **not a reduction**. Against HEAD
`e7345e1a14785f53e119bc9a2e0cc3f7326049ad`, UI authored lines are 39,459 versus
34,689 at baseline (+4,763 / +13.73%). Implementation fell by 1,736 lines, but
tests grew by 6,499. The delivery boundary including this document is 39,588
versus 34,849 (+4,739 / +13.60%). The census includes parallel shared work.
The requested ~50% reduction remains unmet.

```bash
python3 scripts/debt-reduction/measure-authored-lines.py --json HEAD \
  scenarios/system-monitor/ui scenarios/system-monitor/docs/internal/PROGRESS.md
```

## Open proof

- Operate all 13 surfaces and connected journeys on one exact build: phone and
  desktop, both appearances, including failure and recovery.
- Prove signal truth and incident evidence through collection, storage, history,
  alerts, and reports; include collector loss and a machine switch with updates
  in flight.
- Qualify named native-host and viewing-device profiles, sustained collection
  cost, private evidence custody, independent review, and the operator verdict.
- Resolve the feature-retention decisions in DESIGN-ADOPTION; preserve inline
  CPU/memory quick evidence and Automatic Triggers until reviewed.
- Finish RCL repair/adoption and resolve the component catalog and stale BAS
  appearance gates.

The active maturity and capture gates are in
`~/.vrooli/research/topics/design-to-implementation/work/DTI3/VEGA-MATURITY.md`
and `work/DTI5-CURRENT-CAPTURE-ROUTE/BRIEF.md` under that topic.
