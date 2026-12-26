# Problems — Personal Planner

Persistent register of known issues, tech debt, and deferred work
specific to **this** scenario. Future agents read this file to avoid
re-discovering the same constraint.

Append entries as they appear.

## What belongs here

- **Known bugs** that are real but not yet worth fixing
- **Tech debt** — workarounds that need a real fix later
- **Deferred work** — features descoped from a phase, with the reason
- **Architecture drift** — code/docs/tests that no longer line up with
  the intended capability map or boundary model
- **Constraints discovered the hard way** that aren't visible from
  the code (e.g., "this resource needs warm-up before the first call;
  see commit X")

## What does NOT belong here

- **Generic template issues** — those go in
  [`../guides/troubleshooting.md`](../guides/troubleshooting.md)
- **Open feature requests** — track those in PRD operational targets
- **Code comments** — if the constraint is local to one file, a
  comment there is more discoverable
- **Test failures** — fix them, don't document them

## Entry template

Use this shape so entries are scannable. Append newest at the bottom.

```markdown
### YYYY-MM-DD — short title

**Symptom:** What goes wrong, observable from outside the system.

**Root cause:** What actually causes it (or "unknown" if not yet diagnosed).

**Workaround:** What to do today to keep moving.

**Real fix:** What needs to happen for this entry to be deleted.

**Owner:** Who should drive the fix (or "unassigned").

**Refs:** Code paths, related issues, prior commits.
```

## Entries

### 2026-09-19 — portability is blocked by shared trusted-base closure

**Symptom:** The comprehensive Test Genie gate's portability phase fails before
scenario validation starts.

**Root cause:** Scenario Dependency Analyzer reports the shared trusted-base
closure `agent-manager` requires `workspace-sandbox`, which is invalid in the
repository environment. Personal Planner does not declare that dependency.

**Real fix:** Repair the closure through the Scenario Dependency Analyzer
owner, then rerun portability.

**Owner:** dependency-governance owner.

**Refs:** Test Genie runs `20260919-122840-a6789844`, `20260919-123437-8b8b6355`.

### 2026-09-19 — Google calendar connect is not live

**Symptom:** Settings can show, sync and disconnect read-only calendar
connections, and a sample calendar can be added, but no Google account can be
authorized from the UI.

**Root cause:** Connection is credential-authority and environment owned by
decision D10.

**Real fix:** Wire the Google adapter to the credential owner's OAuth path and
verify with a real read-only account.

**Refs:** `api/internal/integrations`, `ui/src/observatory/pages/settings/CalendarsPane.tsx`,
[`../operations/GOOGLE-CALENDAR.md`](../operations/GOOGLE-CALENDAR.md).

### 2026-12-18 — machine activity: Agent Manager publisher and source proof

**Symptom:** Image Tools and Storage Manager publish activity; Agent Manager
does not. Planner accepts activity events without a verified source.

**Root cause:** The Agent Manager reporter (`internal/runactivity`) is built but
not wired into its `main.go`. Vrooli Events counts publisher proof but does not
stamp it on webhook deliveries.

**Real fix:** Wire the reporter and add the registry row; once the bus stamps
the proof, settle unverified events as ignored in
`api/handlers/sourceintake/activity_events.go`.

**Refs:** `.vrooli/work/personal-planner-redesign/BUILD.md` (Track BS).

### 2026-12-19 — validation tooling misreads the redesigned UI

**Symptom:** ui-health reports `ui_predates_template_layout` (16 of 24 slot
dirs missing), and unit-health may report a missing test-utils root.

**Root cause:** ui-health's slot check reads the template manifest plus
`.vrooli/ui-manifest.json` and ignores the scenario's own `ui/manifest.json`
(which the api-core loader prefers). unit-health's react-vitest analyzer
hard-codes `src/test-utils/renderWithProviders` and ignores the declared
`test_utils` policy in `.vrooli/testing.json`.

**Real fix:** Both checks read the declared contracts (owners: ui-health,
unit-health).

**Refs:** `scenarios/ui-health/api/internal/services/manifestvalidation/service.go`,
`scenarios/unit-health/api/internal/adapters/reactvitest/architecture.go`.

### 2026-12-19 — stale outside records of the old UI

**Symptom:** BAS cases and flows target the old UI's test ids. The
react-component-library adoption ledger records BaseStyles, ResponsiveDialog
and IconButton (no longer used) and not ErrorBoundary or useLocale (used).

**Root cause:** The old UI was deleted; linking ErrorBoundary is blocked by its
token contract and useLocale by unrecorded coverage measures.

**Real fix:** Rewrite the BAS cases against the Observatory after the restart;
remove the stale adoption records and link the used assets once preflight
passes.

### 2026-12-19 — v4 UI not yet accepted on devices or at scale

**Symptom:** Physical Portal TV acceptance and reference-scale UI timings were
measured on the retired UI.

**Real fix:** Re-run [`PP5-PHYSICAL-TV-CHECKPOINT-20261208.md`](PP5-PHYSICAL-TV-CHECKPOINT-20261208.md)'s
journey and the [performance](PERFORMANCE.md) replays on the v4 UI.

## Architecture Drift

Use this section for deferred findings from `architecture-lenses`.

| Area | Drift | Maturity Impact | Real Fix |
|---|---|---|---|
| Routine demand | Routine occurrences are generated projections; routine demand is not yet an accepted-block state. | Capacity counts routines as busy, not as conserved demand. | Add routine-demand conservation and provider recurrence semantics. |

## Cross-references

- [`PROGRESS.md`](PROGRESS.md) — what landed
- [`DECISIONS.md`](DECISIONS.md) — decisions
- [`../concepts/FLOWS.md`](../concepts/FLOWS.md) — flows these problems touch
