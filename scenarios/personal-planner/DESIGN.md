---
id: vrooli-default
version: 0.2.0
name: Observatory
description: Calm, editorial planning UI over a scenery world that follows the sun, ported rule for rule from the approved v4 redesign.
components:
  button-primary:
    tokenSource: ui/src/observatory/styles/observatory.css
  button-primary-loading:
    tokenSource: ui/src/observatory/styles/observatory.css
  button-disabled:
    tokenSource: ui/src/observatory/styles/observatory.css
  input-error:
    tokenSource: ui/src/observatory/styles/observatory.css
  alert-error:
    tokenSource: ui/src/observatory/styles/observatory.css
  toast-success:
    tokenSource: ui/src/observatory/styles/observatory.css
  empty-state:
    tokenSource: ui/src/observatory/styles/observatory.css
  skeleton:
    tokenSource: ui/src/observatory/styles/observatory.css
  inline-progress:
    tokenSource: ui/src/observatory/styles/observatory.css
  retry-action:
    tokenSource: ui/src/observatory/styles/observatory.css
constraints:
  letterSpacing: "0"
  cardRadiusMaximum: "16px"
  defaultMode: "auto"
  supportedModes: ["day", "night", "auto"]
  responsiveBaseline: "phone-composition-below-760px"
  dominantPalette: "warm-ivory-day-and-midnight-plum-night-with-stable-source-accents"
---

# Observatory Design

The design contract for Personal Planner. The visual oracle is the approved v4
redesign (Web Studio work `personal-planner-redesign`, versions in `v4/` with
renders in `shots/v3`, `shots/v4`); `ui/src/observatory/styles/observatory.css`
is its stylesheet, ported rule for rule. Where this file and v4 disagree, v4
wins and this file is corrected.

## Intent

A planner calm enough to open every morning: see what fits today, decide what
waits, work, and close the day honestly. Editorial, unhurried: a serif date
heading, generous space, tabular numerals for time, and a scenery world that
gives a sense of place without competing with the work. Never a stock
dashboard, a marketing hero, or a neon "AI product".

## Layout

- **Desktop:** a collapsible rail (wordmark, five destinations, Settings at
  the foot), a top bar (capture bar, Auto/Day/Night), and the page over the
  world. Page heads are an eyebrow and a serif heading; content sits on glass
  cards (`.glass`, radius 16 px).
- **Phone (below 760 px):** a different composition, not a reflow: top bar
  with search and You, a tab bar with capture in the thumb zone, sheets
  instead of popovers, a day strip instead of the week grid.
- Cards hold records, tools and drawers; page structure stays unframed.

## Color

Two themes share one set of roles (CSS variables on `body.day` / `body.night`):

| Role | Day | Night |
|---|---|---|
| Canvas `--bg` | `#f3f0e8` | `#141321` |
| Surface `--surface` | `#fffdf8` | `#201e30` |
| Text `--fg` / `--muted` | `#1c2634` / `#556171` | `#f5eedf` / `#c0b9cb` |
| Primary `--primary` | `#b9562d` | `#f2b75a` |
| Accent `--accent` | `#4f6f96` | `#b69de7` |
| Border `--border` | `#e2dacb` | `#3a3650` |

Status roles (`--success`, `--warning`, `--danger`, `--info`) always come with
a label or icon. Source colours (`--src-*`: tasks, routine, work, personal,
family, portfolio, nooch, health, content, agent, training, backup, deploy)
keep their meaning in both themes.

## Typography

Serif headings (`--serif`, Georgia stack); UI sans (`--sans`, Noto Sans stack);
tabular numerals for clocks, durations and totals; zero letter spacing.

## Time Geometry

Binding, not styling: on any time axis, position and size are real time. A
45-minute block is never drawn as 90 to fit a label. FYI items (machine
activity, FYI calendars) are drawn apart and never count toward the day.

## Scenery

The world (`ui/src/observatory/world`) is decorative and `aria-hidden`: a sky
gradient, procedural stars and Milky Way at night, clouds and a balloon by day,
a rare comet, constellations on Goals at night, and one plate per page and
theme (`ui/public/public/scenes/`). Plates crossfade between pages; the scroll
camera dollies the world slowly. No text, data or controls are ever baked into
a plate, and no surface may lose contrast over it.

## Appearance Behavior

- **Sky:** Auto (follows NOAA sunrise and sunset for the workspace's place:
  device location if allowed, otherwise near the time zone), Day or Night.
  A running focus session keeps its sky.
- **Scenery:** Full, Reduced or Off (plain colour). **Ambient life:** on/off.
- **Calm** turns off transitions and ambient movement; the device's
  reduced-motion setting does the same.
- A theme change runs as a view transition when motion is allowed and never
  moves content or changes data.

## Components

The Observatory pieces in `ui/src/observatory/ui`: segmented control with a
sliding thumb (`ISeg`), slider, chips and source chips, checkboxes and rings,
item rows, drawer shell, popover menus, toast with Undo. One dominant action
per surface. Text never overflows or overlaps at any width.

## Feedback & State

Every action acknowledges at once and shows its state until the server
answers. Completions, triage, estimate changes and moves offer Undo when the
server returns a token; a lapsed token reads "can no longer be undone". Writes
carry the revision they saw; a refused write says why and keeps the user's
input. Distinguish honestly: free time vs buffer, promise vs forecast, planned
vs actual, an app's state vs Planner's, an empty view vs a failed read.

## UX-State Contract

Every major surface declares the lifecycle states users can encounter:
`idle`, `pending`, `success`, `loading`, `saving`, `syncing`, `refreshing`,
`empty`, `partial`, `stale`, `validation-error`, `request-error`, `retrying`,
`permission-denied`, and `offline`. A scenario may add a more specific state
(e.g. `at-risk`, `beyond-horizon`, `over-capacity`, `nothing-fits`) but must
keep the generic state legible and actionable. The state must appear in the
accessibility tree with a role, name, status, or alert that explains what
changed and what the user can do next. Experience-manager's state-coverage
check uses this section as the contract source.

## Baseline Capture Matrix

The default machine-evidence run uses a bounded covering set of at most 12
captures per active surface: every declared viewport, light (Day) and dark
(Night) desktop coverage, English and Arabic direction coverage, both motion
preferences, and rest/hover/focus-visible/pressed interaction states. The
matrix is a covering set, not a Cartesian product, so capture cost stays
predictable; a claim scoped to an additional axis (e.g. landscape contrast in
the brightest/darkest regions) opts into the smallest targets needed for it.

## Request Lifecycle

For every network call, long-running local task (proposal generation, provider
sync, forecast refresh), file operation, or resource mutation, design the
lifecycle deliberately: idle, pending, success, failure, retrying, and
disabled/unavailable. Slow operations show progress, skeletons, or queued
status with stable layout; if progress is unknown, show an indeterminate but
visible pending state. Optimistic updates are allowed **only** when rollback is
clear (simple reversible fields with revision-aware rollback); proposal apply,
source completion, share creation, and timer start always wait for canonical
success. Background sync exposes freshness, last-updated time, stale data, and
reconnection status when the result affects decisions.

## Accessibility

Target **WCAG 2.2 AA as a release gate** (plan §6.7). Verify ≥4.5:1 normal-text
contrast in both appearances *and* over the brightest and darkest landscape
regions, relevant non-text contrast, visible focus, disabled/hover/active
states, and target-size rules (~44px where practical). Every drag operation has
a keyboard and menu alternative; task start/stop needs no precise pointer;
announce meaningful timer-state changes without narrating every second. Ensure
sensible focus return from dialogs, semantic headings, reflow, text zoom to
200%, honored reduced motion, RTL, and no color-only status.

## Do's and Don'ts

### Do

- Match v4 element for element, then fix only what v4 got wrong against
  truthful behavior (and say why in a comment).
- Keep the world entirely decorative; all meaning lives in real UI.
- Make position and size on any time axis mean real time.
- Support Auto/Day/Night, Calm, and Full/Reduced/Off scenery.
- Preserve source colors as stable semantic accents across appearances.
- Design honest empty/over-capacity/nothing-fits/stale states with distinct copy.

### Don't

- Substitute library chrome or a stock dashboard for the v4 frame.
- Bake text, the date, buttons, or the timeline into a scene plate.
- Require a third-party image host or regenerate art on every visit.
- Stretch a 45-minute block to 90 minutes to fit a label.
- Move content during a theme transition, or transition mid-focus-session.
- Let the scene reduce contrast or legibility of any working surface.
