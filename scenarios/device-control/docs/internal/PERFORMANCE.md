# Device Control performance

## Budgets

Start the timer at the action the operator takes. Stop it when the expected change appears. An HTTP acknowledgement, a decoded frame and the paint the person sees are different measurements.

| Local target | Goal | Failure signal |
| --- | --- | --- |
| Open an already running stream | First complete frame under one second at p95 | A connection without a usable picture |
| Interactive action | Changed pixels within 150 ms at p95 | Input queues behind capture, encoding or a slow spectator |
| Viewer reconnect | Return after eight hours with the same authorized workspace | Repeated navigation, lost state, duplicate tabs or a stale grant |
| Correctness | Zero duplicate effects or cross-session grants | Stop release qualification even when timing passes |

For a fresh installation, measure extraction, helper launch, startup checks, renderer, first browser creation and first interactive session separately. Never disable the browser sandbox to meet these budgets.

## Current Measurements

Local engineering samples from 17 December 2026. The samples have different observation points. Do not combine them into a single latency claim.

| Path | Observations | Scope |
| --- | --- | --- |
| [Browser receipt and stream](../../api/acceptance/surface_test.go) | First frame 25.9 ms. POST p95 3.6 ms. Decoded median 33.1 ms, p95 39.2 ms. | 40 sequential clicks with a second viewer stalled. Includes JPEG decode, excludes monitor scanout. |
| Studio in Chromium | Button release to changed canvas pixels median 41.6 ms, p90 43.5 ms | Ten local clicks. The test observed canvas changes independently of cursor feedback. |
| Paced field entry | First visible frame during a 1,043 ms edit arrived 53 ms after dispatch. Six distinct changes appeared on video. | A 25 fps capture of the real Studio viewer. The same one-second task previously showed a single change at the end. |
| [Takeover during entry](../../playwright-driver/tests/integration/interruptible-input.test.ts) | Operator requested control at 397 ms and acquired it 7 ms later. Studio displayed **Release** after 158 ms. | One local Chrome run. The old turn made zero additional edits over 3.18 s. Grant latency was 2,748 ms when frames and agent commands used one queue. |
| [Retained page](../../api/acceptance/surface_test.go) | 8 h 5 min away, one page load and two accepted clicks | Local fixture with a fresh control lease after return. No viewer traffic during the gap. |
| Desktop WebRTC | First displayed change 959 ms, reconnect 460 ms, changed pixels median 67.5 ms and p90 81 ms | Ten inputs on an isolated X11 display through a loopback relay. Lock during held input cleared the view within 20 ms in that trial. |

Keep browser revision, host load, display geometry, reduced motion, capture method, relay and sample counts with the measurements. The figures describe fixtures. Mobile networks, real desktops, idle-tab throttling, sleep and provider starts require separate measurements.

## Known Constraints

- An agent holds a place in its own turn's queue while Chrome executes. [Frames and human takeover](../../api/browser/automation/browsertargets/concurrency_test.go) still need to progress. The provider interrupts paced input before the next character, fences the previous scope, waits for instruction settlement and only then grants control. A late reply cannot update the next turn.
- Navigation waits for the document's DOMContentLoaded event. A commit notification alone missed six consecutive immediate interactions on a delayed-script fixture. Waiting for all images would stall the same fixture. Test both navigation and reload.
- A viewer can skip stale frames. A recording must report gaps or interruption. Preserve native encoded video and apply flow control independently to each audience.
- Choose semantic or device-native input before requesting a screenshot and inference. Verification needs an observable result. An animation is never proof of delivery.
- Browser startup and rebuilding the Go closure can dominate cold tests. Reuse a running test instance where the measurement permits. A mutable source tree invalidates build evidence.
- Persistent profiles and checkpoints consume I/O. Keep release of control independent of optional preview generation and distinguish a failed restore from a new session.

## Regression Procedure

Run only on a dedicated, empty **longevity** variant. From the repository root, after provisioning the variant and checking its scope, use a new fixture per measurement.

```sh
cd scenarios/device-control/api
export VROOLI_VARIANT=longevity VROOLI_VARIANT_DEPENDENCIES=device-control
export DEVICE_CONTROL_SURFACE_PROBE=1
go test -race ./browser/automation/browsertargets -run '^TestViewerAndTakeoverDoNotQueueBehindAgentInput$'
go test -v ./acceptance -run '^TestControlAfterNavigation$' -count=1
go test -v ./acceptance -run '^TestBrowserStreamLatency$' -count=1 -timeout=100s
DEVICE_CONTROL_VIEWER_SLEEP=8h5m go test -v ./acceptance \
  -run '^TestPageSurvivesViewerSleep$' -count=1 -timeout=12h
```

The stream probe checks exactly forty delivered clicks, a single first frame and the p95 decoded budget. One first frame cannot establish a percentile. The viewer sleep probe leaves the page untouched while the viewer is absent. Run it only for lifecycle qualification. A keepalive directed at the target, a browser refresh or a simultaneous load probe invalidates the sleep experiment.

For renderer regressions, use a repeatable color change behind the cursor and read the canvas on animation frames. Measure pointer, held input, touch and human takeover separately. Place the slow consumer on its own connection. Record misses, duplicates, timeouts and transport failures alongside successful samples.

## Cross-References

[Observation and logging](../operations/OBSERVABILITY.md) · [Desktop acceptance](TESTING.md#desktop-acceptance) · [Privacy](SECURITY.md)
