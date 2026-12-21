# Where did the pickup hours go?

A synthetic coffee shop has one button labelled “Show hours”. The same Chromium check ran before and after a CSS repair on 17 December 2026. The example.com address in the reports was mapped to a disposable local page.

| Viewport | Before | After | What changed |
|---|---|---|---|
| Desktop, 1440 × 900 | 7 of 7 passed | 7 of 7 passed | The screenshot stayed identical. |
| Emulated mobile, 390 × 844 | 6 of 7 passed | 7 of 7 passed | Horizontal overflow fell from 126 pixels to zero. |

The button worked in both versions. The original row had a minimum width of 492 pixels. The word “Saturday” appeared but the hours were outside the visible area. Removing that minimum let both weekend times fit.

Inspect the mobile screenshot and the layout result together. The private ZIP for a standard check includes the JSON report and both screenshots. An observed defect counts as delivery. The person reviewing the change decides whether to ship.

This example uses one anonymous page. It does not cover signed-in flows, physical phones or every accessibility requirement.
