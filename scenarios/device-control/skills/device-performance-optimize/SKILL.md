---
name: "device-performance-optimize"
description: "Measure one device's performance, triage what is wrong, apply the safest reversible change, and prove the result with before/after evidence."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["device-control", "performance", "triage", "optimize", "android", "tv", "phone", "benchmark", "before-after"]
  icon: "gauge"
  status: "active"
  revision: 1
  createdAt: "2026-12-20T00:00:00Z"
  updatedAt: "2026-12-20T00:00:00Z"
  requires:
    scenarios: ["device-control"]
    commands: ["device-control"]
  origin: {kind: "authored"}
---

## Tools focus: Device performance optimization

Measure before you change anything, change one thing, measure again, and keep
the change only when the second measurement is better. A performance claim
without a before/after pair is a guess.

### Boundary

This skill optimizes a device that Device Control can already reach and
observe. It does not enroll, pair or reconnect a device; use the `device-control`
skill for that. It does not change another scenario. It never weakens device
security to gain speed.

### The loop

Run these four steps in order. Do not skip the first or the last.

1. **Measure.** Read the device name from inventory, then observe it.

   ```
   device-control device list --json
   device-control device performance "<exact id or unique name>" --sample-seconds 3 --out /tmp/opencode/before.json --json
   ```

   `--out` saves the snapshot so step 4 can compare against it. Capture one
   baseline with the device idle and, when a launcher or app is the subject,
   one more with that subject in the foreground.

2. **Triage.** Read `triage.findings` in the same response. Each finding names
   a severity, a category, the evidence that produced it, and one next step.
   The `verdict` is `healthy`, `watch` or `degraded`.

3. **Act.** Apply exactly one change, chosen from the safety table below.
   Record what you changed and why.

4. **Re-measure and compare.**

   ```
   device-control device performance "<id>" --sample-seconds 3 --baseline /tmp/opencode/before.json --json
   ```

   Read `comparison.verdict`. Keep the change only when the metrics that
   mattered improved and nothing regressed. Otherwise revert it.

### Reading the snapshot

| Signal | Means | Next step |
|---|---|---|
| `cpu.busy_percent` high | Real CPU load | Stop the top `top_cpu` consumer, then re-measure |
| `cpu.load1` above cores, `cpu.busy_percent` low, `cpu.uninterruptible_threads` present | Vendor driver threads in D sleep, not saturation | Ignore the load number; it is normal on TVs and embedded SoCs |
| `memory.available_kb` low | Memory pressure | Trim the largest `top_memory` holders |
| `memory.swap_used_kb` rising | Every launch is paging | Reduce resident background processes |
| `storage.used_percent` high | Slow writes across the device | Remove unused applications and caches |
| `thermal.status_level` >= 3 | Throttling | Reduce sustained load and let the device cool |
| One process far above the rest in `top_cpu` | The dominant cost | Stop or disable it if it is not required |

### Safety: the order to try changes

Take the highest row that applies. Never take a row the operator has refused.

| Rank | Change | Reversible by | Risk |
|---|---|---|---|
| 1 | Stop one non-essential background app (`device-control device app ... --operation stop`) | Launching it again | None to the system |
| 2 | Clear one app's cache | Re-downloading | Low |
| 3 | Disable one unused ordinary app the operator names | `package-enabled-set` back to `default` | Low; never a system app |
| 4 | Free storage the operator approves | Re-downloading | Low |

Never disable a package that provides Home, the Setup Wizard, the network stack,
or any vendor service the device boots with. `package-enabled-set` refuses a
Home handler on its own, but that guard does not cover the rest: check before
you act, and change one package at a time.

### Device-agnostic rules

- Compare snapshots from the same device, same transport, same foreground and
  same sample window. A comparison across those is not evidence.
- Trust an observed field, never a default. A field named in `unavailable` was
  not observed on this transport; do not read it as zero.
- Report what you measured and what you could not. A device that hides a metric
  is a measurement gap, not a healthy device.

### Output expectations

Return the baseline snapshot path, the one change you made, the comparison
verdict, and the exact revert command. State any metric you could not observe.
Do not claim a speed-up you did not measure.

### Troubleshooting & Edge Cases

| Symptom | Meaning | Move |
|---|---|---|
| `performance_unavailable` | The selected transport cannot observe performance | Select a transport that declares the `performance` capability; on Android this is the ADB route |
| Every metric is in `unavailable` | The device denied the reads | Confirm the device is reachable and unlocked, then retry once |
| `comparison` is absent | No baseline was supplied | Re-run with `--baseline <saved snapshot>` |
| Verdict is `mixed` | One metric improved and another regressed | Revert unless the operator accepts the trade |
| The same consumer returns after a stop | Something restarts it | Find the parent or the boot receiver before disabling it |
