# UI Architecture

## Shared contract

Read the [UI Architecture shared guide](/scenarios/template-manager/docs/concepts/UI-ARCHITECTURE.md). Template Manager owns
the common contract: the slot taxonomy, the archetype catalog and the rule that
a scenario configures the react-component-library shell unless it records an
ejection. This document records only what is specific to Personal Planner.

## Scenario details

The product UI is the **Observatory**, a rule-for-rule port of the approved v4
redesign (Web Studio work `personal-planner-redesign`). It lives entirely in
`ui/src/observatory`. The look is owned by [`../../DESIGN.md`](../../DESIGN.md);
the surface set by [`EXPERIENCE.md`](EXPERIENCE.md).

### Layers

| Layer | Folder | Owns |
|---|---|---|
| Look | `observatory/styles/observatory.css` | The v4 stylesheet. Theme, device and motion are classes on `<body>`: `night`/`day`, `desktop`/`phone`, `calm`. |
| Pieces | `observatory/ui/` | Icon (one data map), Chk, Ring, Slider, ISeg, Chip, ItemRow, Drawer, Popover, Presence, states. Same DOM and class names as v4. |
| World | `observatory/world/` | The scenery behind every page: sky gradient, procedural stars and Milky Way, clouds, balloon, comet, constellations, one plate per page. Decorative (`aria-hidden`). |
| Sky | `observatory/sky/` | NOAA sun times and Auto/Day/Night resolution for the workspace's place. Pure. |
| Domain | `observatory/model/` | Pure view-model functions: day fit, gaps, lane layout, capture parser, hours maths, inbox decisions, handoff parsing, review charts, goal landing. No React, no API. |
| Data | `observatory/data/` | React Query hooks and mutations over the Connect clients. The only place protos appear. |
| State | `observatory/state/` | Preferences, appearance, the overlay state machine and toasts. |
| Shell | `observatory/shell/` | Rail, top bar (capture bar, sky control), phone tab bar, scroll camera, global keys. |
| Pages | `observatory/pages/<page>/` | Today, Inbox, Calendar, Goals, Review, Settings. |
| Overlays | `observatory/overlays/` | Task, event, inbox, place, nutrition, routines and what-if drawers; capture palette; focus scope; mini-bar. |

Outside the frame: `ui/src/api/` (thin Connect and REST clients),
`features/access` (workspace gate), `features/sharing` (public shared view),
`components/` (crash fallback and `StandaloneScreen`), `i18n/` (en, ar, ja).

Rules: components render view models only; server engines own every figure
(capacity, free time, forecasts, ratios), and the UI projects them, never
recomputes; every visible string goes through `t(strings…)`; phone is a
different composition chosen by `useAppearance().device` (below 760 px), not CSS
reflow; no sample data in production code.

### Shell

The Observatory draws its own frame. This is a recorded, file-scoped ejection
(`shell/Shell.tsx`, `shell/Chrome.tsx`) in
[`../reference/component-library-gaps.md`](../reference/component-library-gaps.md):
the v4 frame moves with the page over a scenery world, which `AppShell` has no
slot for. Landmarks: the rail and the phone tab bar are `<nav>`, the top bar is
`<header>`, page content is `<main>`. The library still provides
`ErrorBoundary/1` and the `useLocale/1` strings provider.

Routes (`observatory/routes.tsx`): `/`, `/inbox`, `/calendar`, `/goals`,
`/goals/:goalId`, `/review`, `/settings`, `/settings/:pane`, and the public
`/shared` outside the shell. Old addresses redirect and keep their query and
fragment: `/plan` and `/plan/meal-block` to Calendar, `/plan/source-intents` to
Inbox, `/plan/work` to Calendar, `/focus` and `/search` to Today.

Overlays are one state machine (`state/overlays.tsx`): pages ask for a drawer,
popover, palette, focus scope, sheet or schedule preview; the shell renders it.
Each drawer, popover and the palette is a lazy chunk registered in
`overlays/layers.tsx`; they preload when the browser is idle. English is
bundled; other catalogs load when chosen (`i18n/index.ts`).
A page change closes them. `?focus=1` opens the focus scope (notifications use
it).

### Data flow and sync

- **Reads** are React Query hooks keyed by area. Mutations carry the revision
  they saw, so the server refuses a stale write. Undoable commands return an undo
  token; the toast's Undo sends it, and a lapsed token reads "can no longer be
  undone" (`data/undo.ts`).
- **Preferences** are one workspace document (WorkspaceService). A device copy
  (`state/preferenceCache.ts`) paints the right sky before the workspace
  answers; the workspace copy wins on load.
- **Day rollover**: `data/queryKeys.ts` lists every day-scoped read
  (`DAY_SCOPED_KEYS`) beside the area query keys. When the workspace date changes, the shell refreshes
  each prefix once.
- **Inbox** is composed on the server (ListInbox): work the planner has not
  placed, app time requests that ask first (Place / Drop) and Portfolio
  changes, each with the decisions the server allows. Triage returns an undo
  token. Flexible work is placed automatically; the calendar feed marks those
  blocks `flexible` (and `misses_due` when late).
- **Nooch handoffs**: Nutrition Planner meal-block proposals arrive as Calendar
  addresses (`pages/calendar/handoff.tsx`); the nutrition drawer books them as
  native calendar events by idempotency key (`api/calendar.ts`). Nooch prep
  time arrives as a time request from Nooch's API (no link handoff); the
  retired source-intake addresses answer 410 Gone.
- **Machine activity** (agent runs, image jobs, storage cleanups) is FYI: apps
  publish `<source>.activity.v1` on Vrooli Events, Planner stores it apart from
  work, and the calendar feed shows it without counting it against the day.
- **Open in app**: the server resolves each item's owning route to an absolute
  `open_url` for the host the browser used (calendar feed, Inbox, activity);
  the UI shows Open only when it is set.

### Tests

One rig, `observatory/testing/rig.tsx` (providers, RPC stubs, empty replies);
lint forbids production imports of it. `src/App.a11y.test.tsx` runs axe over
every destination in both skies on the whole document. See
[`../internal/TESTING.md`](../internal/TESTING.md).

### Cross-references

- [`../../DESIGN.md`](../../DESIGN.md): the design contract
- [`EXPERIENCE.md`](EXPERIENCE.md): surfaces and information architecture
- [`ARCHITECTURE.md`](ARCHITECTURE.md): system shape
- [`../operations/TIME-REQUESTS.md`](../operations/TIME-REQUESTS.md): app time requests, the app registry, owner policies
- [`../operations/MACHINE-ACTIVITY.md`](../operations/MACHINE-ACTIVITY.md): machine activity, open URLs
- [`../nutrition-event-contract.md`](../nutrition-event-contract.md): the Nutrition Planner event contract
- [`../reference/ui-manifest.md`](../reference/ui-manifest.md), [`../reference/component-library-gaps.md`](../reference/component-library-gaps.md)
