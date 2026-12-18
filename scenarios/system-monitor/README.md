# Vega (System Monitor)

Vega shows what is using a machine and whether there is room for the next
job. Its records can include private host metrics, process details, logs and
investigation notes.

## Privacy and deployment

Vega shows host metrics, process details, logs and investigation records, so
its API authenticates requests whenever authentication is configured. The
default `personal_local` mode keeps local evaluation and the bundled desktop
app private to this machine; desktop requests carry the runtime-owned loopback
local session. Multi-user and remote deployments configure the
`scenario-authenticator` provider and require verified principals with
`system-monitor:read`, `system-monitor:write` or
`system-monitor:destructive` capability. `/health` and `/api/v1/health` stay
public for supervisors. A production process with no authentication configured
fails closed for protected routes. Metrics and investigation records use the
scenario-owned SQLite store by default. In-memory storage is a development
mode and is not accepted for production.

## Open the app

Start and inspect Vega through the scenario lifecycle:

```bash
make start
vrooli scenario wait system-monitor
vrooli scenario status system-monitor --json
system-monitor --help
```

The lifecycle assigns the API and UI ports. The CLI is manifest-backed and
offers `overview`, `metrics`, `investigations`, `reports`, `settings`,
`maintenance` and `capacity` command groups. Use `system-monitor <group>
--help` for the current command contract.

## Start with this machine

On **Overview**, choose **Quick start** for guided checks. Under **Ask a coding
agent**, select **Slowdown** and **Use a snapshot without the CLI** to review
timestamped readings before copying. For a live investigation, storage check or
job preview, use the local CLIs. **Skill** downloads the reusable instructions.
See [the first-run guide](docs/QUICKSTART.md) for setup and privacy details.

| Question | Open |
|---|---|
| Where is the pressure? | **Overview** (`/`) shows CPU, memory and GPU readings over time. |
| When can my jobs run? | **Plan** (`/plan`) builds a live schedule preview for one or more jobs, handles repeats, and copies a prompt that queues them with your agent. |
| What is using resources now? | **Workloads** (`/workloads`) identifies current consumers. |
| When was it busy? | **History** (`/history`) shows recorded usage and admission decisions. |
| What triggered an alert? | **Incidents** (`/incidents`) shows alerts and their timeline. |
| How do my machines compare? | Open **Fleet** (`/fleet`) from the machine picker. |

See the [route and agent guide](docs/internal/VEGA-ROUTES.md) for machine
access, deep links and handoff instructions. The [metric contract](docs/internal/METRIC_CONTRACT.md)
explains how Vega handles stale samples, timelines and mount snapshots.

## Investigation and safety boundaries

Vega can create investigation records and use agent-manager where configured.
Investigation admission, cooldown, selected profile and record status are shown
separately; a timeout does not mean an investigation was accepted. Script
execution is gated by the script's declared capabilities. Terminal output is a
simulated example, not a host shell.

Process termination is not available through Vega's API and remains disabled
in the UI. Disk analysis is read-only. A remediation action, when supported,
belongs to its native owner rather than a private host-repair path in Vega.
Alert delivery and channel routing belong to Notification Hub.

## Architecture

- **UI:** React, Vite and TypeScript.
- **API:** Go with a proto-first Connect contract and a small set of REST
  exceptions.
- **Storage:** scenario-owned SQLite by default; development memory mode is
  non-durable.
- **CLI:** Go, generated from `cli/manifest.json` and backed by Connect clients.
- **Related scenario:** agent-manager for configured investigation work.

The dashboard is undergoing an operator-directed first-principles redesign;
visual target and preservation boundaries are recorded in
[`docs/internal/DESIGN-ADOPTION.md`](docs/internal/DESIGN-ADOPTION.md). The
metric state and timeline contract is in
[`docs/internal/METRIC_CONTRACT.md`](docs/internal/METRIC_CONTRACT.md).

## Development

```bash
make start
make status
make logs
make test
make stop
```

Use `make test` for the scenario-owned Test Genie suite. Do not start the API
binary or Vite server directly; lifecycle commands own process names, ports and
health checks.
