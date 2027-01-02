# CLI Commands Reference

## Installation

The control plane installs the CLI from the Go module declared in `.vrooli/service.json` when the scenario starts.

- `system-monitor` (primary installed command)

`[CODE: cli/app.go]`

## Commands

| Command | Description | API Endpoint |
|---------|-------------|-------------|
| `health` | Check API health and dependencies | `GET /health` |
| `status` | Operational summary: overall status from server alerts, monitoring state, thresholds | `MetricsService.GetCurrentMetrics`, `SettingsService.GetSettings`, `SettingsService.GetMaintenanceState`, `AlertsService.ListAlerts` |
| `alerts` | Server-evaluated alerts (active by default; `--all` adds resolved, `--events` adds threshold-violation/anomaly events, `--limit N`) plus rules that cannot evaluate | `AlertsService.ListAlerts` |
| `watch` | Streaming live metrics + server alert view | `MetricsService.GetCurrentMetrics`, `SettingsService.GetSettings`, `SettingsService.GetMaintenanceState`, `AlertsService.ListAlerts` |
| `dashboard` | Open or print the UI URL | None |
| `metrics current` | Current metrics snapshot | `MetricsService.GetCurrentMetrics` |
| `metrics detailed` | Detailed CPU, memory, GPU, network, and dependency metrics | `MetricsService.GetDetailedMetrics` |
| `metrics storage` | Read mounted volumes. Add `--mount /` and `--scan-depth 1` through `4` for directory usage. Optional `--include-files` also searches the whole mount for files over 50 MiB. | `MetricsService.GetDiskDetail` |
| `metrics network-diagnostic` | Bounded on-demand network owners and endpoint summaries | `MetricsService.GetNetworkDiagnostic` |
| `metrics processes` | Process health and hot process matrix | `MetricsService.GetProcessMonitor` |
| `metrics infrastructure` | Pool, queue, and storage I/O metrics | `MetricsService.GetInfrastructureMonitor` |
| `metrics timeline` | Recent metrics history | `MetricsService.GetMetricsTimeline` |
| `metrics process-timeline` | Rank historical samples with `--rank cpu_seconds` or `--rank rss`. Supply both `--start-utc` and `--end-utc` as RFC3339 timestamps for up to 24 hours. The start is inclusive and the end exclusive. Use `--window` only for relative queries. | `MetricsService.GetProcessTimeline` |
| `investigations list` | List recent investigations | `GET /api/v1/investigations` |
| `investigations latest` | Latest investigation | `GET /api/v1/investigations/latest` |
| `investigations get <id>` | Investigation by ID | `GET /api/v1/investigations/{id}` |
| `investigations trigger` | Queue a new investigation | `POST /api/v1/investigations/trigger` |
| `investigations cooldown` | Show cooldown status | `GET /api/v1/investigations/cooldown` |
| `investigations cooldown-reset` | Reset cooldown | `POST /api/v1/investigations/cooldown/reset` |
| `investigations cooldown-set` | Update cooldown duration | `PUT /api/v1/investigations/cooldown/period` |
| `reports generate <type>` | Generate a daily or weekly report | `POST /api/v1/reports/generate` |
| `reports list` | List generated reports | `GET /api/v1/reports` |
| `reports get <id>` | Fetch a report by ID | `GET /api/v1/reports/{id}` |
| `settings get` | Show monitor settings | `GET /api/v1/settings`, `GET /api/v1/maintenance/state` |
| `settings update` | Update settings and thresholds | `PUT /api/v1/settings` |
| `settings reset` | Reset settings to defaults | `POST /api/v1/settings/reset` |
| `settings maintenance` | Get or set maintenance state | `GET/POST /api/v1/maintenance/state` |
| `maintenance retention preview --days <n>` | Preview metrics that retention would prune (read-only) | `GET /api/v1/maintenance/metrics/retention/preview` |
| `maintenance retention apply --days <n> --confirm` | Prune metrics older than the window (destructive) | `POST /api/v1/maintenance/metrics/retention/apply` |
| `maintenance compact preview` | Preview reclaimable database space (read-only) | `GET /api/v1/maintenance/metrics/compaction/preview` |
| `maintenance compact apply --confirm` | Compact the database to reclaim space (destructive) | `POST /api/v1/maintenance/metrics/compaction/apply` |
| `tasks list` | Tasks on every computer, and what could not be read | `TaskService.ListTasks` |
| `tasks get <id>` | One task | `TaskService.GetTask` |
| `tasks kinds` | What can be run, and what each needs | `TaskService.ListKinds` |
| `tasks estimate` | What a task would need, and how that is known | `TaskService.Estimate` |
| `tasks places` | Where a task fits, or what is short. `--offers` adds computers to rent | `TaskService.FindPlaces` |
| `tasks plan` | Plan a task from `--kind`, or a command after `--` | `TaskService.PlanTask` |
| `tasks move <id> <computer>` | Move a task that has not started | `TaskService.UpdateTask` |
| `tasks reschedule`, `now`, `stop`, `cancel`, `skip`, `restore`, `stop-repeating`, `keep-going`, `retry` | Change one task | `TaskService.UpdateTask` |
| `tasks rental-change <id>` | The rental change a wish would need: `--longer`, `--when`, `--restore`, `--now` or `--go-on` | `TaskService.FindRentalChange` |
| `tasks trial`, `tasks trial-result <id>` | Measure a task in up to five minutes | `TaskService.StartTrial`, `GetTrial` |

## Global Flags

| Flag | Description |
|------|-------------|
| `--help` | Show help text |
| `--version` | Show CLI version |
| `--api-base <url>` | Override API base URL |
| `--auto-start` | Auto-start the scenario for API-backed commands |
| `--dry-run` | Validate command preflight without executing mutations |
| `--json` | Command-specific JSON mode where supported |

## Examples

```bash
# Operational overview
system-monitor status

# Fresh metrics snapshot
system-monitor metrics current --fresh --json

# Review process anomalies
system-monitor metrics processes

# Trigger an investigation
system-monitor investigations trigger --note "CPU stayed above threshold for 10m"

# Generate a weekly report
system-monitor reports generate weekly

# Plan a nightly build on another computer
system-monitor tasks places --memory 8GB --takes 45m -- make build
system-monitor tasks plan --computer node:<id> --title "Nightly build" \
  --when "2027-01-31 02:30" --every day --memory 8GB --takes 45m --dir /srv/app -- make build

# Put the monitor into maintenance mode
system-monitor settings maintenance --state active
```

## Compatibility Notes

- Legacy shortcuts still work:
  - `system-monitor investigate` maps to `system-monitor investigations latest`
  - `system-monitor report weekly` maps to `system-monitor reports generate weekly`
  - `system-monitor metrics` maps to `system-monitor metrics current`
- The old shell-only `simulate` command was removed because the referenced API endpoint does not exist.

## Alerts and overall status

The CLI never derives alerts from metric values. `status`, `alerts`, and
`watch` read the API's `AlertsService`, whose evaluator owns every rule
(CPU, memory %, TCP connections, GPU, memory pressure, orphaned agents,
missing metrics snapshot). See
[ARCHITECTURE.md § Alerting](../concepts/ARCHITECTURE.md#alerting).

`overall_status` is computed from that server state:

| Value | Meaning |
|-------|---------|
| `INACTIVE` | Monitoring is paused (`settings.active=false` or maintenance state `inactive`); alerts are not being evaluated |
| `UNKNOWN` | Monitoring runs but the evaluator has not completed a pass yet |
| `CRITICAL` / `WARNING` | The most severe active server alert |
| `HEALTHY` | The evaluator ran and no alert is active |

The maintenance state's wire value is the platform maintenance-orchestrator
contract: `active` means monitoring is running, `inactive` means it is paused.
It never means "under maintenance"; the CLI renders it as
`Monitoring: running|paused` (`monitoring_state` in `--json`, with the raw
`maintenance_state` kept for compatibility). Earlier CLIs showed `MAINTENANCE`
whenever monitoring was running normally.
