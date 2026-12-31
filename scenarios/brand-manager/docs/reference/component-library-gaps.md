# The Manual navigation

Web Studio’s selected Manual design uses a printed brand rail at desktop size, a compact header at tablet size, and an independent action row on phones. The new-brand action moves into the middle of that row, while the activity badge and the search shortcut keep their state. At 360 × 800 the fixed bar previously intercepted cover taps. The editor now owns a bounded scrolling pane between the two phone rows.

```shell-ejection
{"archetype":"navigated-console","reason":"The Manual needs a typographic rail, an intermediate horizontal header and a five-action phone row including New. Its canvas and dialog editor uses DOM focus and a dedicated scroll pane, which the React AppShell routing slots cannot own without remounting the editor.","files":["ui/src/layout/ManualShell.ts"]}
```
