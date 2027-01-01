# Atlas interaction design

## Intent

A person should be able to ask “Why are we building this?” at any level, inspect what is known, propose a different future and leave the next person enough evidence to challenge the answer. The reference is Compass in the Atlas — Living Systems Web Studio work. The scenario serves its own React application. No reference HTML, studio iframe or copied runtime state is needed.

### One selection, three perspectives

| Perspective | Primary interaction | A useful next decision |
|---|---|---|
| Plan | Move through a hierarchy of increasingly specific responsibilities. Change a measure without moving tiles. | Which gap deserves a closer look? |
| Connect | Inspect one responsibility, candidate implementations, competing interpretations and cross-world differences. | Should we reuse, combine, split, replace or leave the gap open? |
| Systems | Inspect declarations, observed imports and proposed releases as separate sets. Follow a dependency into its contracts and tests. | Which exact capability can we safely rely on? |

Keep the app bar and one contextual tool row. The map owns the remaining space. Selection travels with the user. The browser URL carries the world, perspective, target, system and optional panel. A world change clears unrelated object identities. Search crosses titles, IDs, aliases, notes and actions. Hiding a branch also hides its descendants in the ordinary search index. Undo and redo write new revisions. Navigating back changes only what is shown.

### Decisions in context

On desktop the inspector explains the selected measure, sample status, unknowns and the next action. On a narrow screen a bottom sheet provides that detail. Tile area represents app count while color and text encode the selected measure. A parent with overlapping markets displays the union. The largest-looking capability can therefore have little opportunity. Treat an inventory name match as a lead. Only an explicitly reviewed relation assigns a responsibility.

Open Compare paths to inspect competing release orders, elapsed time, cost, holding cash, prerequisites and stress cases. Keep financial assumptions and proof scope visible. Use the change in a decision to choose the next observation. An offer estimate, receipt, mapping and successful integration test can disagree.

Capture is available before the operator has chosen a category. Preserve the original statement and its later interpretations. A contributor receives a scoped problem, selected evidence, completion criteria and explicit unknowns. An imported reply needs review. Do not automatically export the whole workspace or grant permission to act.

## Feedback & State

- Empty, unknown, measured zero, unsupported, stale, disputed and failed have different meanings. Include words alongside geometry and color. A missing measurement cannot count as a successful check.
- Show the provider, scope, source time and limits before drawing a conclusion. Keep planned contracts and simulated states identifiable. Open a real app only when its owner supplies a usable location. A failed embed needs a separate opening path.
- Maintain a stable map while panning and changing metrics. Expand detail according to available space. The minimap follows pointer movement. Search moves to the selected region. Reduced motion, keyboard traversal, list views and visible focus provide alternate routes.
- Errors belong with the action. Retain the input after a failed save. Show stale revisions inside dialogs. A reload discards local edits, so preserve the draft before taking that action. Recovery forks old revisions without resetting another person's work.

## Request Lifecycle

Read the requested world at one pinned revision. For a large read, browse immediate children on the same revision while the full plan loads. Delay rollups until every page arrives. Read inventory independently. Cancel obsolete requests when switching context. A connectivity failure must never appear as an empty ecosystem.

A save sends the expected revision, an idempotency key and a coherent change set. Replay only identical bytes after an ambiguous response. On a conflict, inspect history against its pinned head and decide whether to revise or fork. A proposed artifact has its own immutable revision and selected entries. Check the exact base, selection and actor before any effect. Record per-entry receipts. A workspace change cannot publish a system by itself.

## Visual system

Inter uses tabular figures. Near-black canvas, graphite chrome, a lime primary action, light selected tab and a blue–teal–violet range follow Compass. Muted borders separate editable groups. Keep highlights local to the current selection. Day mode uses a separate contrast palette. Avoid a second navigation system inside a panel. Keep the escape route, source and state discoverable on a 320-pixel display.

Start with [the first session](docs/QUICKSTART.md). Interaction ownership is in [UI architecture](docs/concepts/UI-ARCHITECTURE.md). Use [the test guide](docs/internal/TESTING.md) when changing these behaviors.
