# PP5 proxy replay and PP8 browser-check canaries — 2026-12-07

## Planner build replay

Replayed the current production build in five fresh 1280×720 Chromium contexts through Portal's JavaScript gateway middleware. Session and API replies were synthetic; the run did not read or mutate Planner data and did not control the attached TV or phone.

| Sample | Today ready (ms) | D-pad arrow focus (ms) | Enter to visible Plan (ms) |
|---|---:|---:|---:|
| 1 | 291 | 5 | 119 |
| 2 | 122 | 5 | 114 |
| 3 | 116 | 5 | 116 |
| 4 | 124 | 6 | 115 |
| 5 | 115 | 5 | 115 |

Same-context reopen: 71 ms. All five contexts reported no HTTP failures or uncaught page errors. The run verified the proxied deep route, same-origin assets, service-worker scope, retention of an unrelated same-origin cache, keyboard navigation, controller D-pad/select/back, manual quick-capture text entry, dialog focus containment, and focus return. It did not save the typed task.

Production artifact identities:

- `ui/dist/assets/index-tS7Tm1EW.js`: `sha256:244bd1b61f1ca96333421589f2fbab8c6072758066864e84b25772a03acfa690`
- `ui/dist/assets/PlanPage-xmq319EK.js`: `sha256:98018313b9ffbc8a19761225d84efffb2b6d748f507b59f56949e097d8509ec5`
- Gateway fixture and original replay driver: `~/.vrooli/research/topics/personal-planner-maturity/runs/20261202-planner-maturity/tv/portal-fixture.mjs` and `portal-browser.py`.

Screenshots: [Today](~/.vrooli/research/topics/personal-planner-maturity/runs/20261202-planner-maturity/capture/pp5-proxy-20261207/today-browser-1280x720.png) and [focus restored after capture](~/.vrooli/research/topics/personal-planner-maturity/runs/20261202-planner-maturity/capture/pp5-proxy-20261207/capture-focus-return-browser.png).

An additional read-only first-use pass at 390×844 portrait and 844×390 landscape found no document or body horizontal overflow, no HTTP/page errors, and a visible Today heading in both. The portrait layout exposed Today, Plan, Focus and Review navigation; the short landscape layout exposed the full sidebar. These are single synthetic browser observations, not interaction-completion or physical-phone evidence. Screenshots: [portrait](~/.vrooli/research/topics/personal-planner-maturity/runs/20261202-planner-maturity/capture/pp5-proxy-20261207/phone-portrait-390x844.png) and [landscape](~/.vrooli/research/topics/personal-planner-maturity/runs/20261202-planner-maturity/capture/pp5-proxy-20261207/phone-landscape-844x390.png).

These timings are synthetic gateway diagnostics, not physical-TV measurements and not a substitute for the predeclared device targets in the TV checkpoint. The authorized physical launch, separate remote/gamepad trials, voice path, and device timing remain open.

## Shared BAS canaries

Added a real-browser regression canary in `scenarios/browser-automation-studio/playwright-driver/tests/integration/typed-action-semantics.test.ts`. It induces an HTTP 503, a failed request and a console error and asserts each reaches the telemetry collector. It also delays a visible readiness target, then proves a missing target fails within its requested 100 ms wait bound. The complete focused BAS semantics integration suite passed **32/32**.

Added `scenarios/browser-automation-studio/ui/src/domains/recording/shared/StablePreviewWrapper.test.tsx`. A healthy preview retains the same canvas node across style changes; the negative control deliberately conditionally removes and remounts it, which the same mount sensor detects. The focused record-mode suite passed **1/1**.

During the full BAS semantics run, a preexisting detached-frame case surfaced the runner's current 403 scope refusal while its assertion still expected an in-band handler failure. Updated that assertion to the observed authorization contract; the case then passed in the complete 32-test run. This evidence is synthetic runner coverage, not independent participant usability evidence.
