# Component Library Integration

Personal Planner uses versioned components from `react-component-library` and
configures its shared AppShell. This record tracks verified cases where a
current Planner requirement cannot be met by an existing asset. Do not list
speculative gaps or treat product-owned scheduling behavior as a shell
ejection.

## Current adoption baseline

| Area | Current implementation |
|---|---|
| Application shell | `AppShell/2` is mounted by `ui/src/layout/AppShell.tsx`; Planner supplies route links, labels, brand, theme classes, and shell settings. |
| Shared controls | Planner imports versioned RCL buttons, form fields, inputs, selects, switches, checkboxes, textareas, dialogs, popovers, empty states, and action bars. |
| Plan range | `ScheduleRangeRegionLayout.generated.tsx` is generated from the RCL `schedule-range` workspace region. The Planner wrapper supplies the composer, feedback, status, and proposal slots; scheduling rules remain in Planner. |
| Observatory scene and time geometry | These are Planner presentation and scheduling behavior. Their local implementation is not an ejection unless a specific RCL asset is copied and then changed. |

## Ejections and verified gaps

No shell ejection or confirmed missing shared asset is currently recorded.
The AppShell remains the shared component; the Plan region remains connected
to its RCL-generated layout. Add an entry only after a current caller shows a
reproducible requirement that the available asset and its supported slots
cannot meet. Include the caller, asset/version, observable failure, and the
revisit condition. Use the documented `react-component-library` ejection
workflow only for a real copied component.

## Cross-references

- [`../concepts/UI-ARCHITECTURE.md`](../concepts/UI-ARCHITECTURE.md) — Planner shell and navigation mapping
- [`../guides/choosing-ui.md`](../guides/choosing-ui.md) — when to use or eject a shared asset
- `../../../react-component-library/docs/contracts/workspace-region-source-v1.md` — source contract for the generated Plan region
