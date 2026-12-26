# System Monitor Operations Runbook

## Metrics Lifecycle: Retention & Compaction

The `metrics` table dominates `system-monitor.db` size. Left unbounded, it grows
~16–17 MB of JSON payload per full collection day. Retention prunes stale rows;
compaction reclaims the freed file space.

System-monitor cleanup is limited to its own metrics lifecycle. Broad host
disk-pressure remediation belongs to storage-manager: system-monitor observes
pressure and attribution, then operators preview and apply reclaim candidates
through storage-manager policy and audit.

### How it runs automatically

- A settings-driven scheduler prunes metrics older than `metrics_retention_days`.
- It runs once at startup when `retention_run_on_startup` is `true`, then every
  `retention_check_interval_seconds`.
- When `compact_after_retention` is `true`, each scheduled prune is followed by a
  `VACUUM`.
- Settings changes take effect on the next cycle — no restart required.
- See [reference/configuration.md](../reference/configuration.md#metrics-retention--compaction).

### Safe manual maintenance workflow

Run these from any host with the `system-monitor` CLI pointed at the API:

1. **Preview retention** — read-only; confirms how many rows/bytes and what time
   range would be removed.
   ```bash
   system-monitor maintenance retention preview --days 30
   ```
2. **Apply retention** — destructive; requires `--confirm`.
   ```bash
   system-monitor maintenance retention apply --days 30 --confirm
   ```
3. **Preview compaction** — read-only; shows reclaimable bytes (freelist pages).
   ```bash
   system-monitor maintenance compact preview
   ```
4. **Pause collection if desired.** Compaction serializes against metric writes,
   so it is safe to run live, but pausing reduces lock contention on a busy DB:
   ```bash
   system-monitor settings maintenance --state active   # suppress alerting noise
   system-monitor settings update --active false        # stop collection
   ```
5. **Apply compaction** — destructive (rewrites the file); requires `--confirm`.
   ```bash
   system-monitor maintenance compact apply --confirm
   ```
6. **Restart / resume and verify health.**
   ```bash
   system-monitor settings update --active true
   curl -s http://localhost:<API_PORT>/health
   ```

### Increasing retention before pruning

Retention defaults to 30 days. If you need to keep more forensic history, raise
the window *before* applying retention:

```bash
system-monitor settings update --metric-interval 10   # example settings edit
# raise metrics_retention_days via the Settings API / settings file, then:
system-monitor maintenance retention preview --days 90
```

## Vega desktop update and recovery

1. Record the installed artifact digest, the selected machine and a known history interval privately. Record open incident IDs and any pending Compute Manager request references. Keep the previous installer. Verify the replacement against the checksum from the trusted distribution channel.
2. Use the normal Quit action and wait for Vega to exit. Forcing the process to stop can lose recent preferences even when the database survives. Pause retention and compaction work during the backup. Copy the stopped profile to private storage, including database sidecars and preferences. The bundled Linux profile stores the database under `runtime/storage/data/vrooli/system-monitor/system-monitor.db`. A managed scenario uses its routed data root. Keep a separate SQLite backup if the database must be copied while open.
3. Verify the backup independently. With the SQLite CLI available, run `sqlite3 -readonly "$BACKUP_DB" 'PRAGMA quick_check;'` on the copy and require `ok`. Keep historical observations intact until recovery checks pass. Pruning and vacuuming are separate maintenance operations.
4. Launch the replacement against the same profile. Verify the selected machine, monitoring state, a known observation interval, an open incident and a saved preference. Confirm that the expected build loaded. Check pending rentals through Compute Manager using the existing reference. Never resubmit an order to test recovery.
5. If the update is interrupted or these checks fail, quit Vega and preserve a second copy of the affected profile for diagnosis. Test the previous binary on a private copy before reverting. If the schema is incompatible, use the verified pre-update backup with the prior binary and separately reconcile newer evidence. Restoring local history cannot undo provider activity.
6. After recovery, check current provider receipts and the original observations again. Keep rollout on hold for a missing incident, a changed machine, a duplicate order or an unresolved provider result.

## Support diagnostics

For a managed instance, confirm the CLI targets the affected installation. This projection allows only service status and collection flags through.

```bash
system-monitor health --json | jq -e '{version,status,readiness,processor_active,metrics_connected:.dependencies.metrics_collection.connected}'
```

For an isolated desktop, use the status control in the header tools menu. Report the platform, app version, affected screen, approximate time and the smallest repeatable sequence. Check screenshots for machine names, service addresses, paths, usernames, prompts, process names, billing references and account details before sharing. Keep the full profile, session files, raw telemetry, SQLite databases and logs private. Never attach credentials.

## Disk Pressure: Detection and Escalation

> Rewritten after the 2026-07-31 incident, in which the host filled to 100
> percent while three healthy safeguards did nothing.

### One command to read the current state

```bash
curl -s http://localhost:16914/api/v1/disk-pressure | jq
```

It reports current usage, the active band, the evaluation interval, the most
recent threshold violation, the observation that caused the last band
transition, and the most recent remediation result — everything needed to
answer "is there pressure, and did anything act on it".

The remediation result retains `run_id`, `status`, `reason`, and
`stopped_because`. A pressure admission reports an observation with zero
reclaimed bytes. The monitor waits once for that server-owned run in the
background, then records its terminal byte receipt. A failed completion wait
reports `status: unknown`; it does not claim that recovery succeeded or failed.
Read storage-manager's typed recovery history for the authoritative result.
An older completion cannot overwrite a newer run's status.

### The threshold loop

`ThresholdScheduler` evaluates disk usage every `threshold_check_interval`
seconds (default 20) whenever the monitor is active. It reads its settings
live on every tick, so changes take effect without a restart.

Usage is measured the way `df` measures it — `used / (used + available)`, not
`used / total`. The difference is the superuser reserve, which was 93 GB on the
incident host: reading free blocks reported 87 percent while `df` reported 93.

### Bands

Every boundary is settings-driven; none is hardcoded.

| Band | Default | Action |
| --- | --- | --- |
| normal | below `disk_threshold` | Record the sample. No alert. |
| warning | `disk_threshold` (80) | Forward to storage-manager; it records the observation and files a growth bug when needed. An explicit RATE or FLOOR trigger starts bounded recovery. |
| high | `disk_high_percent` (90) | Start bounded storage-manager recovery through safe/regenerable providers. |
| critical | `disk_critical_percent` (95) | Start bounded storage-manager recovery with no operator present. |

`disk_threshold` *is* the warning boundary — there is deliberately not a
separate setting meaning the same thing.

### Hysteresis

Three mechanisms keep escalation deliberate rather than noisy:

- **Cooldown** (`disk_escalation_cooldown_seconds`, default 1800): at most one
  record per band per window. During the incident the disk sat above its
  threshold for days; a level-only rule would have produced thousands of
  identical records.
- **Debounce** (`disk_escalation_debounce_ticks`, default 2): a new band must
  be observed on consecutive ticks before it takes effect, so one noisy sample
  cannot escalate.
- **Fast-fill bypass** (`disk_fast_fill_jump_percent`, default 5): a rise of at
  least this many points in a single tick escalates immediately. The incident's
  own growth was 3-5 GB per day, but a runaway process can fill 100 GB in
  minutes, and waiting for a confirming tick is the wrong response to that.

De-escalation is **not** debounced and resets the cooldown: dropping below a
boundary is good news, and holding a stale high band would keep remediation
armed after the pressure is gone.

### Two independent paths to remediation

system-monitor and vrooli-autoheal each report pressure to storage-manager on
their own. This is deliberate — two safeguards routed through a single mediator
share a failure mode, which is what the incident exposed. storage-manager
deduplicates reports on partition and band, so duplicate concurrent reports
produce one execution and reclaimed bytes are never double-counted.

Only `safe`-tier providers run unattended. `safe_with_owner`, `conditional`,
and `forbidden` are withheld and reported in the response.

Host pressure is a third remediation path. `vrooli-watchdog --report-only`
reads CPU pressure, stranded memory, process/fork growth, and workload
ownership from the shared setpoint and emits evidence without deleting or
restarting anything. Reclaim is available only through the governed lifecycle
action, with the saturation and serving-request brakes applied; abandoned
workloads go to the conditional `undeclared-workload` provider for operator
approval.

### Host floor

Underneath both sits the emergency watchdog at
`~/.vrooli/libexec/vrooli-watchdog`, installed by the `emergency_watchdog`
safeguard (`vrooli setup`) and run every five minutes by the native user
scheduler. It is a self-contained binary and does not depend on the running
scenario or a Go toolchain at runtime. It watches available (not free) space, requests
`high`-band cleanup below its floor and `critical` below half the floor, bounds
its own log, and tolerates a failed write — during the 2026-07-31 incident it
died with `printf: write error: No space left on device`.

Since 2026-08-19 it also holds its unit restarts while the host is saturated
(CPU PSI `some.avg10` at or above its threshold): restarting into a machine that
cannot schedule adds load to a load problem. Thresholds are safeguard config,
not edits to the script, which is managed and overwritten by setup.

Host-level steps (tmpfiles override, filesystem reserve, journal bounds) are in
[docs/reference/environment-management.md](../../../../docs/reference/environment-management.md#host-disk-floor-operator-steps).

### Manual handoff

When investigating by hand, identify pressure and likely owners first:

```bash
system-monitor metrics processes --json
storage-manager cleanup plan --json
```

Apply only an approved storage-manager plan with an idempotency key. Do not
add broad deletion, Docker prune, journal vacuum, package-cache cleanup, or
scenario-private cleanup paths to system-monitor; those are storage-manager
provider responsibilities, with private data delegated to owner scenarios.

## Collection headroom

Each built-in collector has a declared duration and subprocess budget in
`api/internal/services/collector_cost.go`. The policy reserves at least half of
the configured metrics interval for persistence, attribution, and the host.
The health payload exposes `metrics.self.headroom_ok` and
`metrics.self.headroom_reason`; a false value means the monitor is consuming
more than its declared collection share and should be investigated before
shortening the interval. Raspberry Pi qualification must record this field
over a representative run; build success alone is not hardware evidence.

## Lifecycle stop

Use the control plane to stop the scenario so it can signal the recorded API
and UI PIDs safely:

```bash
vrooli scenario stop system-monitor
vrooli scenario status system-monitor
```

Do not use `pkill`, `killall`, or a broad command-line pattern. Process
ownership belongs to the control plane and the structure-health validator flags
unscoped stop commands.
# Storage pressure and writer rate

System Monitor samples governed storage roots on its normal sensor tick. It
stores the byte delta and elapsed hours, then reports bytes per hour through
the shared pressure contract. A root above its declared hot-writer limit for a
complete sensor window emits `storage.writer.hot` with the root and measured
rate. A later cooled observation emits `storage.writer.cooled`.

Pressure classification is shared with the other senders. Do not map a
percentage to a different band in a scenario-specific fallback. The pressure
payload carries `fill_rate_bytes_per_hour`, `hot_writers`, and `trigger`.

Use `storage-manager storage writers --top 10 --json` to inspect persisted
writer snapshots. The storage-manager recovery controller owns deletion.

## Recover an interrupted Vega session

1. Confirm the selected machine and account before acting. Reopen Incidents and check the alert time, resource, severity and acknowledgement. Acknowledgement leaves the alert active until the condition clears.
2. For a rental, open Account → Rental requests → Find a previous request. Use the original reference. A lost response can follow a successful order. Keep new orders and destructive retries on hold until the provider and receipt agree.
3. In an authorized local session, the equivalent read-only lookups are `compute-manager instance spend-receipt <original-request-key>` and `compute-manager instance release-receipt <original-release-key>`. Keep keys private. A pending or ambiguous response, a missing local record, a disconnected account or an unreachable machine leaves the charge unresolved. Check the provider's resource list and billing record for the same target. Escalate conflicting records to the account owner.
4. Preserve the latest databases and journals before recovery. Use the owning service's consistent snapshot procedure. Keep restored copies isolated from real credentials and workers until the last known transactions and later provider activity have been reconciled. Rolling back local storage cannot undo an external order.
5. For support, send only the app version, operating system, UTC time range, affected screen, visible status category and reproduction steps. Remove account and machine identifiers, reference keys, command lines, paths, access tokens, provider URLs and notification contents. Keep raw databases, screenshots and logs local.

### Local recovery drill

Run these commands from the repository root. They create temporary databases and use a simulated provider and Bridge.

```sh
(cd scenarios/system-monitor/api && go test ./internal/repository/sqlite -count=1 -run 'TestAlertCheckpoint|TestEnsureProcessRollupColumnsMigratesExistingStore')
(cd scenarios/compute-manager/api && go test ./handlers/instance -count=1 -run 'TestManaged(Acquire|Enrollment)|TestReleaseRestart|TestRequestToDestroy|TestReviewTracksExactOwner')
```

Expect the restored alert to retain its acknowledgement, the existing spend receipt to identify the same instance, and recovery to issue no duplicate create, enrollment or destroy. The lost release response should remain ambiguous. These checks do not verify an external invoice or a packaged application downgrade.

### Trace an optional webhook

Use the alert ID to correlate a persisted finding with service logs. An enabled direct webhook sends a single POST for a qualifying opening or threshold event. Notification Hub manages its own channels separately.

| Service log | Meaning |
| --- | --- |
| `webhook accepted` | The configured receiver returned HTTP 2xx. Human acknowledgement remains separate. |
| `webhook rejected` | Check the status code. Configure the final URL directly because Vega does not follow redirects. |
| `webhook delivery unconfirmed` | Check the receiver before retrying manually. A lost response can follow a successful delivery. |
| `invalid webhook configuration` | Check the endpoint configuration locally. Keep secret URLs out of support exports. |

Receivers should treat IDs as opaque. The `system_alert` envelope retains system name and timestamp. Its alert includes ID, type, severity, metric name and value, timestamp, resolution time when present and a generated summary. Integrations that parsed free text or diagnostic details should retrieve evidence locally by ID. The original message and evidence stay in the incident record.

## Deploy or update the Vega node API on a trusted machine

Linked machines run their own Vega API process, resolved through Bridge on the
local scenario port. Use the checked-in node deployment workflow instead of
manually copying binaries or running a full scenario restart on a node with
unhealthy optional integrations:

```bash
scenarios/system-monitor/scripts/deploy-node-api.sh \
  --host user@node \
  --ssh-key ~/.vrooli/data/vrooli/vrooli-bridge/onboard-ssh/<machine-key>
```

The script resolves the exact local Go package directories imported by the API,
streams a self-contained source snapshot to the node, builds with
`CGO_ENABLED=1` (required for macOS Mach/IOKit/libproc collectors), installs the
binary atomically, preserves the previous process environment (including
`API_PORT`, `UI_PORT` and scenario identity), and waits for `/health`.

Service supervision is platform-specific:

- **macOS:** a user LaunchAgent `com.vrooli.vega.system-monitor-api`
  (`~/Library/LaunchAgents/com.vrooli.vega.system-monitor-api.plist`) with
  `RunAtLoad` and `KeepAlive`, logging to
  `~/.vrooli/logs/vega-system-monitor-api.log`. The node's system-monitor API
  does not need Local Network privacy because Bridge's root agent reaches it on
  loopback. The previous binary is kept at `system-monitor-api.prev`.
- **Linux:** a `systemd --user` unit (`vrooli-vega-system-monitor-api.service`)
  when available, otherwise a detached `nohup` process with the same log path.

Override `--remote-root` (default `~/vrooli`), `--build-root` (default
`/tmp/vega-src`) and `--go-bin` when a node uses different paths. The script
fails closed if the remote toolchain or `/health` verification is unavailable.
Do not run `vrooli scenario restart system-monitor` on nodes whose optional
Agent Manager/Autoheal/Ollama dependencies are unhealthy; that path waits on
those unrelated services. Use this deployment script for node updates.

## API authentication modes

Vega's manifest declares the `scenario_authenticator` profile with default
mode `personal_local`. Protected routes are `/api/v1/` and Connect
`/vrooli.*`; `/health` and `/api/v1/health` remain public.

- **Local development:** with no auth providers configured the API stays open
  on loopback for evaluation.
- **Desktop:** the desktop runtime writes `VROOLI_AUTH_LOCAL_TOKEN_FILE` and
  the UI attaches `X-Vrooli-Local-Session` on same-origin requests. Anonymous
  protected requests return `401`.
- **Hosted/multi-user:** configure `VROOLI_AUTH_PROVIDERS` and owner bindings.
  Reads require `system-monitor:read`, ordinary mutations require
  `system-monitor:write`, and retention/compaction apply requires
  `system-monitor:destructive`. Missing or invalid production configuration
  fails closed with `503`.
- **Self-verifying routes:** `/api/v1/auth/hosted/account` uses its verified
  owner flow; `/api/v1/owner/` alerts verify the attached Agent Manager
  session identity token inside the handler.

The auth policy is implemented in `api/internal/server/auth_policy.go` and
tested in `auth_policy_test.go` (public/development open, desktop local
session, capability enforcement, destructive boundary, production fail-closed,
invalid configuration fail-closed). See
[configuration reference](../reference/configuration.md#authentication-and-deployment-modes)
for the deployment-mode table.

## Machine lifecycle authorization

Machine mutations (pairing code, approval/decision, monitor-access grant,
rename, permissions and forget) require a verified human operator whenever
authentication is configured for the process:

- **Local evaluation development:** no auth providers are configured, so the
  existing local browser workflow remains available.
- **Desktop:** the desktop runtime supplies `VROOLI_AUTH_LOCAL_TOKEN_FILE` and
  the UI attaches `X-Vrooli-Local-Session`; the guard verifies that loopback
  session before the server uses its own Bridge owner token.
- **Hosted production:** configure `VROOLI_AUTH_PROVIDERS` (and owner bindings
  as needed) before rollout. A production process with no auth providers fails
  closed with `503` on machine mutations. Native-token callers also need the
  `system-monitor:write` capability; attached agents and conflicting credential
  channels are refused.
