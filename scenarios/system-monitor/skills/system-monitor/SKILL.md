---
name: "system-monitor"
description: "Check how this machine is doing: CPU, memory, disk and GPU usage, which processes or scenarios are consuming resources, active alerts, and recent history. Run or read a host investigation, generate a daily or weekly host report, and inspect GPU capacity claims."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  status: "active"
  modes: ["tools"]
  tags: ["system-monitor", "cpu", "memory", "disk", "gpu", "host-health", "resource-usage", "processes", "alerts", "monitoring"]
  requires:
    scenarios: ["system-monitor", "program-runtime"]
    commands: ["system-monitor metrics current", "system-monitor alerts"]
  origin:
    kind: "authored"
---

## System Monitor

Read the host's live state before guessing at it. Every command below is read-only
unless marked.

| You want | Command |
|---|---|
| Is the monitor itself healthy | `system-monitor health` |
| CPU, memory, disk right now | `system-monitor metrics current` (`metrics detailed` for more) |
| Free space for a build | `system-monitor metrics storage --json` reads volume inventory. Compare available bytes on the intended mount with the expected working space. Check status and observation time. Directory and file scans are separate opt-ins and may reveal private paths. |
| What is using CPU or swap | `system-monitor metrics processes`; over a window, grouped by owner: `metrics process-timeline` (`--rank swap` to surface the largest measured swap consumers with coverage counts) |
| Recent history | `system-monitor metrics timeline` |
| Active alerts | `system-monitor alerts` |
| Can a job fit locally? | Run `vrooli capacity usage --json` on the intended host. Preview with `system-monitor capacity check --cpu-millis 2000 --memory-mib 8192 --json` using actual demand (1000 per core, 1024 MiB per GiB). For GPU jobs include both `--gpu-index 0 --gpu-memory-mib 4096` adjusted to the requested device and size. Read `fits`, each decision and warnings. Add `--duration-minutes 120` for a two-hour run (adjust to actual duration). Read `windows` for hourly starts. Only `room` indicates forecast space. Missing history is unknown. Recheck before starting. Nothing is reserved. |
| What runs on any computer, and where a task would fit | `system-monitor tasks list` names what it could not read. `system-monitor tasks places --memory 8GB --takes 45m -- make build` only looks. Planning (`tasks plan`) writes, and an agent may do it on this computer only. |
| GPU contention / capacity claims | Aggregate utilization: `system-monitor capacity overview`. List up to 40 claims: `program-runtime library run system-monitor.capacity-claims-read`; inspect `signals.claims`, `count`, `truncated`, and envelope `status` before treating it as complete. Leave caller/provenance unset; the verified session harness supplies identity. |
| Why was the host slow | `system-monitor investigations latest` or `investigations list`; start one with `investigations trigger` (writes; has a cooldown, see `investigations cooldown`) |
| Daily report (writes) | `system-monitor reports generate daily`, then `reports get` |
| Weekly per-owner host-headroom report | `program-runtime library run system-monitor.owner-headroom-weekly` (writes one weekly report and returns up to ten attributed owners, a separate unattributed row, resource coverage states, and actionable follow-ups). System Monitor also persists this report every Monday at 09:00 local time through its report service. If Program Runtime is unavailable, use `system-monitor reports generate weekly --json`, then `system-monitor reports get <report_id> --json`. |

Run `system-monitor <group> --help` for flags. Do not change settings,
maintenance or capacity policy (`settings`, `maintenance`, `capacity policy set`)
from this skill; those change host behaviour and belong to the operator.

For a GPU job, check the selected device. Treat missing capacity counters and
an `unsensed` refusal as unknown. Never assume an empty GPU from a missing
reading. Reservations can overlap measured use. Use broker free capacity and
recheck fit before running or recommending paid compute.

For sustained CPU alerts, compare the opening group and sample window with
`system-monitor metrics process-timeline --window 15m --rank cpu_seconds --json`.
This is a fresh ranking. A missing group cannot prove recovery. Check the
matching resolution in Vega's Incidents history. Report unavailable or partial
coverage explicitly. If using the historical CPU replay endpoint, compare
`supported_passes` with `evaluation_passes` and report `last_gap_reason` before
interpreting an empty result. Keep command arguments and session IDs private.

Timeline owners may be scenario/resource names or explicit host identities such
as `desktop-app:chrome`, `agent-scope:vrooli-agent-codex-…`,
`systemd-unit:system.slice/dbus.service`, and `vrooli-service:…`. These labels
make process groups traceable; they do not authorize stopping a process. Resolve
an agent scope through `vrooli agent list` and use its owner/approval path before
preparing any reclaim decision.

For an overdue owner response, inspect the original condition in Incidents.
Only the attached owner can acknowledge an agent-scoped alert. Follow the
[owner API instructions](../../docs/reference/api-endpoints.md#alerts) when
authorized to take responsibility. Keep the identity token out of prompts,
logs and shell arguments. A conflict means another run already responded or
the alert changed. Refresh before acting. Record the workload change and
verify recovery separately.
