# API Endpoints Reference

**Base URL**: `http://localhost:${API_PORT}` (port assigned by lifecycle system, default 8080)

**Authentication**: Manifest-declared (`scenarios/system-monitor/.vrooli/service.json`).
`/health` and `/api/v1/health` are public. When authentication is configured
(desktop local session or hosted providers), other `/api/v1/` and Connect
routes require a verified principal with `system-monitor:read` (reads),
`system-monitor:write` (ordinary mutations) or `system-monitor:destructive`
(retention/compaction apply). Local evaluation with no configured providers
stays open on loopback, except for changing tasks, which always needs proof. Production with no authorization configuration fails
closed with `503` on protected routes. `/api/v1/auth/hosted/account` is owned
by its verified-owner flow; `/api/v1/owner/` routes verify an attached Agent
Manager session token themselves.

**Runtime contract**: Proto-owned operations are served through generated
Connect procedure paths such as
`/vrooli.system_monitor.v1.metrics.MetricsService/GetCurrentMetrics`. The
`/api/v1/...` paths in the proto-owned sections below are HTTP annotation
inventory and historical compatibility context; they are not mounted as manual
REST routes after the bright-window cleanup. Runtime REST exceptions include
health probes, development pprof, logs, forensics, explicitly requested
process read activity, and attached-session owner alert actions.

---

## Health

| Method | Path | Description |
|--------|------|-------------|
| GET | `/health` | Basic health check |
| GET | `/api/v1/health` | Detailed health check with dependency status |

`[CODE: api/internal/handlers/health.go]`

---

## Metrics

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/metrics/current` | Current system metrics snapshot |
| GET | `/api/v1/metrics/pressure` | Typed Linux memory PSI/OOM snapshot; unavailable evidence is explicit |
| — | `MetricsService/GetDetailedMetrics` → `memory_details.memory_pressure` | Cross-platform memory-pressure level, every raw signal with its state, and (at elevated/critical) top paging contributors |
| GET | `/api/v1/metrics/detailed` | Comprehensive metrics (CPU, memory, network, GPU, disk, processes, system health); optional `node` relays to that machine |
| GET | `/api/v1/metrics/timeline` | Bounded history; `window` selects seconds, optional `interval` selects bucket seconds, and an omitted interval is chosen to cover the requested window in at most 1,000 buckets (minimum 5 seconds); optional `node` relays the request to that machine's System Monitor instance. The response reports actual bounds and effective interval. |
| GET | `/api/v1/metrics/processes` | Process monitoring data (zombies, high-thread, leak candidates); optional `node` relays to that machine |
| GET | `/api/v1/metrics/processes/timeline` | Ranked process consumers grouped by owner or scenario. The Connect method `GetProcessTimeline` also accepts paired `start_utc` and `end_utc` timestamps instead of `window_seconds` for up to 24 hours. The returned interval includes the start and excludes the end. Coverage timestamps describe the first and last returned samples only. |
| GET | `/api/v1/forensics/processes` | Bounded CPU, RSS, or GPU-VRAM-ranked process attribution (`rank=cpu|rss|gpu`); accepts a 24-hour max explicit `start_utc`/`end_utc` RFC3339 interval |
| GET | `/api/v1/forensics/process-cpu-replay` | Read-only 15-minute historical replay of the sustained owner CPU alert rule; requires exact RFC3339 `start_utc` and `end_utc`, ends in the past, does not persist alerts or notify |
| GET | `/api/v1/forensics/process-samples` | Timestamped raw process observations for one required `owner` and exact RFC3339 `start_utc`/`end_utc` interval (maximum 24 hours); `limit` defaults to 1000 and is capped at 5000. Returns `truncated` when the result limit omits rows and `raw_retention_seconds` for the configured raw-sample window. Older observations may already be rolled up and are not returned here. Command lines and working directories are excluded. |
| GET | `/api/v1/forensics/gpu` | Retained GPU utilization and VRAM timeline (`window=1h`) |
| GET | `/api/v1/forensics/pressure` | Retained memory PSI and OOM-kill timeline (`window=1h`) |
| GET | `/api/v1/metrics/infrastructure` | Infrastructure monitoring (DB pools, HTTP pools, queues, storage I/O) |
| GET | `/api/v1/metrics/disk` | Disk partition and usage detail through the generated Connect method |
| GET | `/api/v1/metrics/disk/read-activity` | Explicit bounded two-sample host-wide process read activity; reports process identity, coverage and partial/unsupported states |

### Machine inventory and connection

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/machines` | Local machine plus one reconciled current Bridge node per active machine. The local control-plane node is projected as `bridge` on the local row. |
| GET | `/api/v1/machines/connect` | Local Bridge enrollment, pending pairing requests, and permission presets with their resolved grant level and whether they require explicit write/destructive confirmation. Bridge or pairing failure is reported without hiding local monitoring. |
| POST | `/api/v1/machines/{id}/monitor-access` | Adds the minimum `system-monitor:read` and transport read scopes to an active node, preserving existing grants and never granting write or destructive authority. Revoked nodes must be relinked first. |
| POST | `/api/v1/machines/{id}/rename` | Renames one linked remote node through Bridge's revision-guarded update, preserving its scopes and transport fields. The local control-plane enrollment is managed in Bridge. |
| POST | `/api/v1/machines/{id}/permissions` | Replaces one linked node's grant with a server-resolved Bridge preset. Presets that add write or destructive authority require `confirm: true`. The local control-plane node is not managed here. |
| POST | `/api/v1/machines/{id}/forget` | Revokes and removes one linked remote Bridge node after `confirm_name` matches the machine name. Bridge keeps the durable machine history. |

`[CODE: api/internal/handlers/machines_inventory.go]`
`[CODE: api/internal/handlers/machines_connect.go]`

These REST routes are the explicit machine-connection exceptions beside the
Connect metrics/capacity APIs. They use the same owner-authenticated Bridge
client as remote reads; pairing credentials and approval stay in Bridge.

### Scenario links and other apps

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/scenario-links?scenario=<slug>` | Resolves the browser-openable URL of another scenario relative to the request origin (LAN/tunnel host or loopback port). Returns an empty `url` when the scenario is unavailable; callers omit dead links. `[CODE: api/internal/handlers/scenario_links.go]` |

This app's pages call Compute Manager (`ComputersService`, `RentalService`, and
the reads they need of `WatchService`, `CostsService`, `AccountsService` and
`ActivityService`) and Bridge's `PairingService` at this app's own address. Each
listed call goes on to its owner with the caller's own proof. System Monitor adds
none, never passes on an agent's call, and keeps no price or provider detail. A
change without proof is refused.

`[CODE: api/internal/handlers/tasks.go]` (`relayed`, `NewAppRelay`)

### GET /api/v1/metrics/current

Query parameters:
- `fresh` (optional): Set to `1` or `true` for real-time collection instead of cached values

Response:
```json
{
  "cpu_usage": 45.2,
  "memory_usage": 62.1,
  "tcp_connections": 128,
  "gpu_usage": 0.0,
  "timestamp": "2026-02-18T10:30:00Z"
}
```

`[CODE: api/internal/handlers/metrics.go]`

The `node` parameter is supported on current metrics, detailed metrics,
process-monitor, timeline, disk-detail, disk read-activity (relayed; macOS
returns its explicit `unsupported` platform state), infrastructure, device-graph
and process-timeline reads, and on `/api/v1/logs*` and `/api/v1/forensics/*`.
Governed read-only system-monitor Connect procedures (alerts, investigations,
scripts, reports, capacity, logs and forensics) also relay through Bridge when
the request carries `node=<id>` and the optional
`binding=<node>/<generation>/<owner-revision>` stale-selection guard. The
LogsService (`QueryLogs`, `ListLogUnits`, `ListLogBoots`) and
ForensicsService (`GetForensicsSummary`, `GetPstore`, `GetBootHistory`,
`GetMCE`) procedures keep the REST payload shapes stable for the browser.
Mutations stay denied on remote nodes; local data is never relabeled as remote
evidence. Platform-specific unavailability is preserved rather than flattened
to a generic outage: macOS logs/forensics reasons and unsupported host-scope
platforms surface as explicit messages. `GetCapacityConsumers` has a native
macOS process-grouped host-scope backend (processes sharing an executable
basename form one synthetic `/darwin/<name>` host unit); platforms without a
backend return `unimplemented` and the UI renders the platform-unsupported
state. The Connect procedure `GetDiskReadActivity` on `MetricsService` backs
the remote read-activity relay.

---

## Alerts

| Connect procedure | HTTP annotation | Description |
|-------------------|-----------------|-------------|
| `AlertsService/ListAlerts` | `GET /api/v1/alerts` | Persisted alerts plus per-rule evaluation state. `status`: `active` (default), `resolved`, `all`; `include_events` adds point-in-time `threshold_violation` and `anomaly` records; `limit` (default 100, max 1000). The response carries `evaluated_at`, `evaluation_interval_seconds`, `sustain_seconds`, and `monitoring_active`. A client can use the configured cadence to withdraw an all-clear when the last evaluation becomes stale. |
| `GET` | `/api/v1/alerts/{id}/notification-outbox` | Read-only System Monitor-owned publication status for the alert's lifecycle notifications. `queued`, `retryable_failure`, `accepted` (Vrooli Events accepted or deduplicated), and `terminal_failure` are durable outbox states; retries back off from 1 second to 5 minutes and stop after 10 failed attempts. Downstream Notification Hub delivery remains separately tracked by Vrooli Events. |
| `AlertsService/AcknowledgeAlert` | `POST /api/v1/alerts/{id}/acknowledge` | Records the first acknowledgment for an active alert outside agent scopes. Agent scopes require the verified owner endpoint. The agent-run prefix is reserved. Overdue notices are read-only. |
| `GET` | `/api/v1/owner/alerts` | Lists active condition alerts for the caller's exact attached Agent Manager session. Requires one `X-Agent-Identity-Token`; Agent Manager verifies the token and persisted Web Console session binding. `complete=false` means the 1000-row global bound was reached before owner filtering. |
| `POST` | `/api/v1/owner/alerts/{id}/acknowledge` | Acknowledges only an active condition alert whose owner matches the verified attached session. Identical retries preserve the first timestamp. Competing runs receive 409. The server records `agent-run:<run-id>`. acknowledging does not resolve the alert or count as an owner fix receipt. |

An attached coding session can use its injected `VROOLI_AGENT_IDENTITY_TOKEN` to
read and acknowledge its own alerts. Keep the token in the header; do not print
or copy it into logs. Resolve the local API port through the control plane:

```sh
export SYSTEM_MONITOR_API_URL="http://localhost:$(vrooli scenario port system-monitor --json | jq -r '.ports[] | select(.key == "API_PORT") | .port')"

python3 - <<'PY'
import json
import os
import urllib.request

base = os.environ["SYSTEM_MONITOR_API_URL"].rstrip("/")
token = os.environ["VROOLI_AGENT_IDENTITY_TOKEN"]
request = urllib.request.Request(base + "/api/v1/owner/alerts")
request.add_header("X-Agent-Identity-Token", token)
with urllib.request.urlopen(request, timeout=5) as response:
    result = json.load(response)
print("Complete listing:", result["complete"])
for alert in result["alerts"]:
    rule = alert.get("details", {}).get("rule_id") or alert["metric_name"]
    if rule != "owner_action_age" and alert["type"] == "condition":
        print(alert["id"], rule, alert["severity"], alert.get("acked_at", "pending"))
PY

```

After reviewing the pending source condition, use its ID only if you intend
to take responsibility. A partial listing cannot establish that all is clear.

```sh
ALERT_ID="<alert-id>" python3 - <<'PY'
import json
import os
import urllib.request

base = os.environ["SYSTEM_MONITOR_API_URL"].rstrip("/")
token = os.environ["VROOLI_AGENT_IDENTITY_TOKEN"]
from urllib.parse import quote
alert_id = quote(os.environ["ALERT_ID"], safe="")
request = urllib.request.Request(
    base + "/api/v1/owner/alerts/" + alert_id + "/acknowledge",
    method="POST",
)
request.add_header("X-Agent-Identity-Token", token)
with urllib.request.urlopen(request, timeout=5) as response:
    receipt = json.load(response)
print("Acknowledged:", receipt["acknowledged"], "Fix receipt needed:", receipt["fix_receipt_needed"])
PY
```

Acknowledgement records that the owner saw the condition. The owner still needs
to change the owning workload and retain a fix receipt; acknowledgement alone
does not mark the issue fixed.

Condition alerts (`type=condition`) carry `rule_id`, `key`, `escalated`,
`anomaly_id`, and rule evidence in `details` (for `memory_pressure`: level,
level source/reason, measured signals, and top contributors with owner).

`[CODE: api/internal/handlers/alerts.go]`

---

## Investigations

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/investigations` | List investigations (query: `limit`, default 20) |
| GET | `/api/v1/investigations/latest` | Get latest investigation |
| GET | `/api/v1/investigations/{id}` | Get investigation by ID |
| POST | `/api/v1/investigations/trigger` | Trigger new investigation |
| POST | `/api/v1/investigations/agent/spawn` | Alias for trigger investigation |
| GET | `/api/v1/investigations/agent/current` | Get currently running agent status |
| GET | `/api/v1/investigations/agent/{id}/status` | Get agent status by investigation ID |
| POST | `/api/v1/investigations/agent/{id}/stop` | Stop agent for investigation |
| PUT | `/api/v1/investigations/{id}/status` | Update investigation status |
| PUT | `/api/v1/investigations/{id}/findings` | Update findings |
| PUT | `/api/v1/investigations/{id}/progress` | Update progress (0-100) |
| POST | `/api/v1/investigations/{id}/step` | Add investigation step |
| GET | `/api/v1/investigations/cooldown` | Get cooldown status |
| POST | `/api/v1/investigations/cooldown/reset` | Reset cooldown period |
| PUT | `/api/v1/investigations/cooldown/period` | Update cooldown duration |
| GET | `/api/v1/investigations/scripts` | List investigation scripts |
| GET | `/api/v1/investigations/scripts/{id}` | Get script by ID |
| POST | `/api/v1/investigations/scripts/{id}/execute` | Execute investigation script |

### POST /api/v1/investigations/trigger

Request:
```json
{
  "auto_fix": true,
  "note": "High CPU detected"
}
```

Response:
```json
{
  "id": "inv-20260218-001",
  "status": "queued",
  "message": "Investigation triggered"
}
```

`[CODE: api/internal/handlers/investigations.go]`

---

## Reports

| Method | Path | Description |
|--------|------|-------------|
| POST | `/api/v1/reports/generate` | Generate report |
| GET | `/api/v1/reports` | List all reports |
| GET | `/api/v1/reports/{id}` | Get report by ID |
| GET | `/api/v1/reports/schedule-runs` | Read durable weekly report scheduler receipts, including failed and interrupted runs |

### POST /api/v1/reports/generate

Request:
```json
{
  "type": "daily"
}
```

Valid types: `daily`, `weekly`

`[CODE: api/internal/handlers/reports.go]`

---

## Settings

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/settings` | Get all settings |
| PUT | `/api/v1/settings` | Update settings |
| POST | `/api/v1/settings/reset` | Reset to defaults |

`[CODE: api/internal/handlers/settings.go]`

---

## Maintenance

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/maintenance/state` | Get maintenance state |
| POST | `/api/v1/maintenance/state` | Set maintenance state (active/inactive) |

`maintenance_state` follows the maintenance-orchestrator contract: `active`
means monitoring runs normally; `inactive` means it is paused.

`[CODE: api/internal/handlers/settings.go]`

### Metrics lifecycle (retention & compaction)

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/maintenance/metrics/retention/preview?days=<n>` | Read-only estimate of rows/bytes/time-range a prune would remove, with DB stats |
| POST | `/api/v1/maintenance/metrics/retention/apply` | Prune metrics older than the window. Body: `{"retentionDays": <n>, "confirm": true}`. Requires `confirm=true` |
| GET | `/api/v1/maintenance/metrics/compaction/preview` | Read-only DB stats and estimated reclaimable bytes |
| POST | `/api/v1/maintenance/metrics/compaction/apply` | Compact the DB (`VACUUM`). Body: `{"confirm": true}`. Requires `confirm=true` |

Destructive applies without `confirm=true` return `400` validation errors.
Compaction on a non-SQLite backend returns `503` (unsupported).

`[CODE: api/internal/handlers/maintenance.go]`

---

## Capacity

GPU byte counters and memory utilization in the overview are optional. Reports
also preserve absent byte counters. Check field presence before reading a value.
A measured zero is valid. A missing or inconsistent device usage reading leaves
GPU job fit unconfirmed (`unsensed`). It cannot support admission or supply a
usage sample. Free capacity comes from the broker. For example, 12 GiB measured
with 10 GiB reserved and 6 GiB already visible accounts for 16 GiB in total.
Use the returned `free` for the current pool and `room` for forecast hours.

Read surface over the platform capacity engine (`internal/app/capacity`).
Every figure is the engine's own; system-monitor projects it and mutates only
policy. Procedures are served only over Connect, at
`/vrooli.system_monitor.v1.capacity.CapacityService/<Procedure>`. The
annotation paths are the contract's names for each procedure; no REST route
is mounted at them.

| Procedure | Annotation path (not served) | Returns |
|-----------|-----------------|---------|
| `GetCapacityOverview` | `GET /api/v1/capacity/overview` | Per-GPU contention (device used, broker free/claimed), active claims, sensing warnings |
| `ListCapacityClaims` | `GET /api/v1/capacity/claims` | Claims with sizing: `rung`, `basis` (measured/sourced), `declared_bytes`, `sized_bytes`, `sizing_note`, observed and peak bytes |
| `GetCapacityUsage` | `GET /api/v1/capacity/usage?pool=&days=` | Usage record per pool: `now` (measured/used/firm/held/free), `week` (7 host-local weekdays × 24 hours, firm % of pool, -1 = no history), `ahead` (next 24 h forecast), quiet hours, the host's `zone` and `utc_offset_seconds` at the reading (the week and quiet hours are host local time), and admission answers by owner family with denial reasons. Optional `include_recent=true` adds the current and preceding 23 UTC hour slots in `recent_hours`. Only sampled hours appear. Each carries its own capacity and sample count. Missing hours have unknown usage. |
| `GetCapacityQueue` | `GET /api/v1/capacity/queue` | Deferred-work queue: waiting and running jobs (hold kind and reason, demand, due, deadline, run estimate) and recently finished jobs (estimated vs actual seconds) |
| `GetCapacityFootprints` | `GET /api/v1/capacity/footprints?resource=` | Sizing evidence: per resource and rung, the measured peak, sample count, first/last seen, and the engine's markers `seed_equal` (not a measurement) and `partial` (measured in part; raises only). Read only |
| `GetCapacityConsumers` | `GET /api/v1/capacity/consumers?sort=&limit=&include_rankings=true` | Who is using the machine now: every unit (service, resource, agent session; on macOS processes grouped by executable basename into `/darwin/<name>` host units) with memory that cannot be dropped, cache, swap, CPU over a one second window and threads, beside what its claims reserve. `sort` is `memory` (default), `cpu` or `tasks`; `limit` keeps the first n units (0 keeps all) while totals cover every unit. A figure the host did not expose is `-1`, never 0. With a positive limit, optional `include_rankings=true` returns the other two rankings from the same one-second sample. Each ranking is limited separately after sorting all units. Read only |
| `ReconcileCapacity` | `GET /api/v1/capacity/reconcile` | Observed GPU consumers classified against the ledger |
| `GetCapacityPolicy` / `SetCapacityPolicy` | `GET`/`POST /api/v1/capacity/policy` | Policy levers; set validates through the engine |

`pool` accepts `vram`, `ram`, `cpu` or empty (all); `days` 0–366, zero reads
all retained history. Other values return `invalid_argument`.

`[CODE: api/internal/handlers/capacity.go]`

The queue is changed with three procedures. Other computers reach them through
Bridge, at the level each needs there.

| Procedure | Level | Does |
|-----------|-------|------|
| `QueueKindJob` | `operate` | Queues a ready-made kind. This computer makes the command |
| `ControlJob` | `operate` | `cancel`, `withdraw` (only while it waits), `reschedule`, `start_now`, `extend` or `get` |
| `QueueJob` | `full-control` | Queues a typed command |

The other computer has every level, unless a person at this one set a limit:
[Calls from another computer](configuration.md#calls-from-another-computer).
This computer's own programs need [no proof while no sign-in is set
up](configuration.md#without-signing-in). Anyone else without proof is refused,
a device at home too.

An id is remembered for good: sending it again returns the first record.
`GetCapacityQueue` takes `ids` and returns those records in `jobs`, also after
they finished.

---

## Tasks

`/vrooli.system_monitor.v1.tasks.TaskService/<Procedure>` keeps one list of tasks
for every computer. This app stores what was asked. Each computer's own queue
decides when a task starts, and is the only source of its state.

| Procedure | Does |
|-----------|------|
| `ListTasks` | Every task, read from all computers at once within 2.5 seconds. `read_computer_ids` are the computers whose queue answered, `unread_computer_ids` and `unread_apps` name what did not; an app that is not installed is left out. Defaults to the last 7 days and everything still open |
| `GetTask` | One task of any age |
| `ListKinds` | What can be run, what each needs and what to install |
| `Estimate` | What a task needs, from its last runs, then the model's size, then a guess. `basis` and `runs` say which |
| `FindPlaces` | Every computer, and offers when asked, with its first start or exactly what is short. The task may still be missing its command, its choices or its time (now is assumed), so a page can ask while a person chooses. `PlanTask` refuses such a task. What could not be checked is `unknown`, never free. `memory_pressure` means enough is free, but programs there are held up waiting for memory. A paid place is never suggested while a free one fits. `leaving_computer_id` leaves out a computer that is about to end or park |
| `PlanTask` | Makes a task. With `rental_digest` the task and its computer are made together or not at all. `Aborted` (409) means the price or the plan moved since the review: nothing was done, review again |
| `UpdateTask` | Reschedule, move, start now, stop, cancel, skip or restore a round, stop repeating, keep going, retry |
| `FindRentalChange` | The rental change that a wish would need, to review first: more time, another time, a round back, starting now, or going on next month |
| `StartTrial`, `GetTrial` | Runs it for up to five minutes and returns the most it used |
| `RestTasks` | For Compute Manager, before it saves the image of a rented computer that it is parking. Takes the tasks sent from here out of that computer's queue and reads the queue back. Repeat it until `resting`: `ending` are not out yet, `starts_over` ran and start again in their folder, `staying` were planned on that computer itself, are in the image and may run twice. `ListTasks` shows those before, with the same id, which starts with `queue:`. The tasks wait here until Compute Manager lists the computer as back, or as not parked after all. A computer that does not answer is `unavailable`. Refused unless Compute Manager says the computer is being parked, to agents, and from anywhere but this computer |

`PlanTask`, `UpdateTask` and `StartTrial` take an idempotency key: sending it again
returns the first answer. Someone [at this
computer](configuration.md#without-signing-in) plans without signing in; from
elsewhere every call here needs a sign-in. A verified agent stays an agent, and a caller with an agent
identity that cannot be verified is refused. What a task may do on another
computer is what the person allowed that computer in Bridge.

Money needs the owner's own proof. Planning with `rental_digest`, and every change
that touches a rental, answers `unauthenticated` without it and
`permission_denied` for someone else, and changes nothing. `/api/v1/auth/` is the
sign-in, shared with Compute Manager.

A repeating task on a rented computer gets a new computer each round. Compute
Manager holds the person's yes for the rounds they reviewed, this month only, and
rents each one itself. This app finds a round's computer by looking, and never
rents. Skipping, moving, stopping and removing change that yes first: when
Compute Manager does not answer they fail with `unavailable` and change nothing.
A task that nobody agreed to for next month waits with `hold` = `needs_yes`.

A task for a computer that is off is `WAITING_FOR_COMPUTER`. It is sent once, with
the same id, when that computer returns. With `hold` set the computer did answer,
and `hold_detail` says what is in the way (`permission` or `error`). A task whose computer went away keeps its
last known state with `stale` and `observed_at`.

When a rented computer is replaced by another one, what is planned on it goes there
and keeps its time. What runs goes on until the old computer ends, and then starts
over on the new one. When a rental ends without a successor, its tasks wait for a
person to choose a computer (`NEEDS_COMPUTER`).

A task may name a folder to send and one for what comes back
(`files.send_path`, `files.return_path`). The task starts once its folder has
arrived, and runs inside it. Afterwards the folder comes home, beside anything
already there. On a rented computer the return is prepared while the task runs, so
the files also leave in time when this computer is off, and wait on the watcher.
`files.state` and `files.place` say where they are. A failed return never turns a
finished task into a failed one. On this computer a folder is used where it is.

The folder made on that computer is removed 7 days after its files are home and
checked (`files.copy_goes_at`), if it is still the one that was sent. Of a
repeating task the newest round that came home always stays. Once the
task stops repeating it goes too; if its 7 days are over by then, it gets 7 more,
so nobody is surprised. A folder whose
files did not come home stays, and so does one that only sends. A run that is
moved or called off before it starts leaves nothing behind.

Compute Manager keeps what a person set for each other computer, and this app asks
for it: "It can run tasks", for everyone, and "Agents can use it". It counts when a
task is placed, when it is sent, and while it waits in that computer's queue. When
"It can run tasks" goes off, a waiting task leaves the queue within about half a
minute and waits here with `hold` = `permission` and the reason in `hold_detail`. It goes back when the
setting is on again. If it is still off at its time, that run fails with `refused`.
What already runs goes on. When Compute Manager does not answer, what it last said
counts, and otherwise a person's task goes on.

An agent may plan on this computer only. Whether it may is this computer's own
`agent_tasks` policy ("Tasks from agents"), which is off until a person turns it on.
Its queue reads it when a task comes in and again at the start, so work queued with
`vrooli capacity defer` keeps to it too. Compute Manager is not asked. An agent can
read the list, change only the tasks it asked for, and rent nothing.

`[CODE: api/internal/handlers/tasks.go]`

---

## Agent Manager status

| Method | Path | Description |
|--------|------|-------------|
| GET | `/api/v1/agent/status` | Get agent status |

System Monitor does not select runners, models, or profile defaults. Its
scenario-owned `.vrooli/agent-profiles/default.json` declares portable
`roleRef` intent and is reconciled through Agent Manager. Operators inspect
role and native-resource state in Agent Manager; System Monitor only reports
its integration availability and active investigation count.

`[CODE: api/internal/handlers/investigations.go]`

---

## Volume health and analysis

Call `/vrooli.system_monitor.v1.metrics.MetricsService/GetDiskDetail` with
`{"volumesOnly":true}` for mounted volume readings and pressure notes. The
response has depth zero, which protobuf JSON may omit. Empty directory and
file arrays in this mode say nothing about space consumption.

For a read-only directory scan, supply a known mount and a depth from one
through four. The default depth is two. Setting `includeFiles` also walks the
selected filesystem for files over 50 MiB. That search has no depth limit.
Inventory takes precedence if both options are true. Nested mounts, including
virtual filesystems and bind mounts, are excluded. Check notes for partial
results and individual partition status before interpreting percentages.

## Connect Migration Notes

Proto schemas and generated clients exist under `packages/proto/schemas/system-monitor/v1/` and `packages/proto/gen/`. The runtime mounts generated Connect handlers through `http.ServeMux`; gorilla/mux and proto-owned manual REST routes have been removed. Current non-blocking drift and REST exceptions are tracked in [`SEAMS.md`](../internal/SEAMS.md#ui-and-api-contract-seam).
