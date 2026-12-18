# Observe a live session

Start with the person’s symptom. Identify the instance, surface class, active controller and last acknowledged action. Keep identifiers for private investigation only.

## Signals

| Question | Look at | What to do |
| --- | --- | --- |
| Can someone start work? | API and UI health, then a fresh local tab | Devices should open without a sign-in. Confirm a managed browser can render and respond. |
| Has a saved device returned? | Discovery in progress, transport state and last observation | Wait for the first inventory refresh. A saved entry can exist while the screen is asleep, locked or unreachable. |
| Did control change hands? | Current controller, turn revision and the first frame after handoff | Confirm the previous actor can no longer send input. Ignore stale client state. |
| Did a command land? | Confirmed receipt and observed state after the action | On an ambiguous write, inspect the target before retrying. |
| Did a check run? | Runs, environment, profile, findings and missing evidence | Distinguish a failing application from a check that could not execute. |
| Was an order fulfilled? | Authorized job ID, committed report digest, retrieval and seller reconciliation | One authorized order has at most one charge and one execution. Give support the order reference, never a payment proof. |

## Browser diagnostics

From an authorized operator session, use the lightest read that answers the question. A viewer does not need to run these commands.

```sh
device-control browser observability status --depth quick --json
device-control browser observability sessions --json
device-control browser observability metrics --json
```

When a cached answer conflicts with a fresh observation, use `status --depth standard --no-cache --json` in the same command group. Reserve deep inspection for reproductions. Treat the session list as private. An empty list says nothing about available Chrome tabs on someone’s machine.

## Metrics

| Driver measurement | Interpretation |
| --- | --- |
| `playwright_driver_instruction_duration_ms` | Time spent handling an instruction. Include waiting and retries separately when reporting task time. |
| `playwright_driver_frame_capture_latency_ms` | Delay at the capture source. Compare a moving screen and a static screen separately. |
| `playwright_driver_frame_processing_ms` | Time in the frame pipeline. Check encoder load and available CPU before reducing quality. |
| `playwright_driver_frame_skip_total` | Skipped frames. Compare with frame age and visible responsiveness before treating skips as a fault. A slow viewer should skip stale work. |

Keep the metrics listener private. Use bounded labels. Session IDs, URLs, element names and account data have no place in a metric series. See the [Prometheus instrumentation guidance](https://prometheus.io/docs/practices/instrumentation/).

The performance target is a useful picture. Test input to changed pixels alongside server timings. A decoded image alone gives a lower bound. See [budgets and measured conditions](../internal/PERFORMANCE.md).

## Logs and alerts

Run `vrooli scenario logs device-control` on the correct instance. Match a failure time to startup, the browser process, device presence or a run receipt. Keep the first error and the final outcome. Do not forward raw URLs, screenshots, raw text, clipboard content, tokens or helper configuration.

- Stop the affected operation on evidence of a cross-session action, a leaked private value, a duplicate side effect or duplicate settlement. Preserve the minimum private evidence needed to investigate.
- Treat a missing frame with a healthy controller as a viewing problem until inspection establishes otherwise. Do not reset a working browser to repair one spectator.
- If every saved Android device is unavailable immediately after startup, inspect the first discovery sweep. The [presence observer](../../api/internal/control/presence.go) runs after admission opens. The default sweep period is 30 seconds. Absent devices back off to a maximum of ten minutes.
- A maintenance report can show a discovery sweep in progress. Let it finish. If a failed replacement inherited closed admission, recover through the lifecycle owner with the original operation identity.

## What the measurements leave open

Local tests do not establish carrier-network latency, customer task success or availability across a physical fleet. Report sample counts and environment alongside percentiles. Keep commercial demand, conversion and repeat use separate from test orders.

[Incident recovery](RUNBOOK.md) · [Storage recovery](RECOVERY.md) · [Privacy](../internal/SECURITY.md) · [Commercial release](../../verification/RELEASE.md)
