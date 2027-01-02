# Vega component library fit

## Navigation

Vega uses the navigated console archetype. The production entry in
`ui/src/App.tsx` renders [VegaShell](../../ui/src/shared/components/VegaShell.tsx).
This single frame owns the skip link, brand, primary links and scrolling
main region. The header receives the machine selector, time range, pause
and tools controls. Desktop places six destinations in the top row. Smaller
windows move five links into a bottom bar and keep Fleet in machine access.

The installed `AppShell/2.1.12` declares `AppShellDensity` as `sidebar | rail`.
Its mobile navigation supports tabs, but the desktop frame always reserves
a side column. The header slot cannot move the primary links out of that
column. Mounting both frames would duplicate navigation and change the
available plot width. The route adapter also preloads on focus and pointer
intent while retaining the machine in native link targets.

Retire this exception when the library provides a horizontal desktop
navigation mode with a shared utility row and phone tabs. Verify one
navigation landmark, native modified clicks, keyboard focus recovery,
subject preservation, chart width and the bottom safe area at 320, 390
and 1390 pixels. Keep route content and visualizations outside this scope.

```shell-ejection
{"archetype":"navigated-console","reason":"AppShell 2.1.12 supports desktop sidebar and rail only. Vega requires horizontal desktop links alongside machine and pause controls, with the same primary destinations moving to phone tabs.","files":["ui/src/shared/components/VegaShell.tsx"]}
```
