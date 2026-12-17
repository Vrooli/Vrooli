# Vega route and operation disposition

The scenario owns the following routes. The browser carries the machine in the query string. A remote read workspace mounts only after the selected machine has a verified reading binding; remote writes stay disabled and local-only actions carry an explicit return path.

| Entry | Destination | Operations and callers retained |
|---|---|---|
| / and /metrics/* | Overview | Live readings, device graph, metric details, alert evidence, infrastructure and investigation hashes |
| /fleet | Fleet | Compare ten-minute CPU and memory snapshots, see owner-verified monthly terms, and open one machine. |
| /capacity | /plan | Preserve search and fragment on replacement. Consumer and admission fragments go to their new pages. |
| /plan | Plan | Broker occupancy, forecast, waiting jobs, claims, reconciliation, sizing and explicit policy changes |
| /workloads | Workloads | Consumer sample and broker ordering. No claim or policy changes. |
| /history | History | Recorded hourly summaries and admission decisions. Compare one tab-local RAM forecast by issue time with completed hourly readings. Missing or partial hours do not count. |
| /incidents | Incidents | Active alerts and event timeline. Investigation requests open the existing workspace for review. |
| /logs and /forensics | Incident evidence | Retain direct links, time filters, incident timeline links and inspection tools. |
| /scripts | Incident diagnostics | Retain editor, execution review, results and direct links. Opening the page runs no script. |
| /reports | Incident reports | Retain direct links, previously generated reports and explicit daily and weekly generation. |

No API, CLI or saved policy is retired by the navigation change. The system-monitor owner should retain the capacity redirect until shared links have migrated and a usage observation window supports removal.

## Hand a check to a coding agent

On local **Overview**, choose **Ask a coding agent**. For a text-only review, select **Slowdown** and **Use a snapshot without the CLI**. The prompt captures fresh, unit-checked readings at selection time. It excludes provenance strings, host identifiers and raw diagnostics. A snapshot cannot identify a cause or establish current status later.

For a live check, pick **Slowdown** to investigate a symptom, or **Job fit** to size a workload. Copy the prompt into an agent with access to the local machine and both CLIs. Add when you saw the problem or what you plan to run. Expect the agent to identify the observation time, limiting resources and gaps in the evidence.

For repeat use, choose **Skill** and download or copy the file to `vega-machine-check/SKILL.md` under the agent’s skills directory. Ask the agent to use `vega-machine-check` before the next build.

After a local **Check fit** in **Plan**, choose **Ask an agent to recheck**. The preview uses the broker’s numeric request, including device zero and optional duration. Editing the job clears the old handoff. Neither linked host identifiers nor diagnostic text belong in the prompt. The reusable skill stays independent of the selected job.

## Move waiting work

Use **Plan** to read the waiting reason, start time and deadline. Inspect the
same job with `vrooli capacity queue show <id>`. An operator can move its
earliest start with `vrooli capacity queue reschedule <id> --after 2h` or
withdraw it with `vrooli capacity queue cancel <id>`. Refresh Plan to verify.
Neither operation orders a rental. A job fit preview creates no queue entry.
See the [host queue guide](../../../../docs/configuration/host/capacity.md).

## Plan a local batch run

Start with the editable 2-core, 8 GiB example. Choose a memory and duration preset
or enter exact requirements, including overhead. GPU memory is requested only
when a device is selected. The memory forecast charts hourly room, leaves
missing hours unknown and marks requested memory with a dashed line. Check fit
evaluates every requested resource together. A local opening suggests when to
recheck. Toggle the timeline to inspect individual starts in your time zone.

A linked machine can lead the recommendation only after an explicit check
returns a fit with the current binding, within a minute of the local reading.
The local prompt is hidden while the recommendation points to another host.
No reservation, purchase or transfer follows from a preview.

Plan and the agent handoff use the same read-only operation. For example, preview two CPU cores, eight GiB of memory and two hours of work with

```sh
system-monitor capacity check --cpu-millis 2000 --memory-mib 8192 --duration-minutes 120 --json
```

Add both `--gpu-index 0` and `--gpu-memory-mib 4096` for four GiB on device zero. Omit duration for a live check alone.

- `fits` reports whether every requested pool received an unqualified grant at the observation time. Read the decisions and warnings even on denial.
- `windows` contains hourly starts after the current recording hour. Each run must finish within the next 24 complete recording hours. A 120-minute job has 23 candidates. An exact end boundary excludes the following hour.
- `room` requires evidence for every touched hour and pool. The broker compares demand with capacity after expected firm use. Its weekly profile uses the highest hourly firm mean for CPU and highest firm peak for memory. `tight` names the limiting pools. `unknown` marks incomplete evidence. A failed history read carries a separate warning.
- Forecasts use elapsed UTC hours. The browser shows the viewer’s local clock with offsets so repeated times remain distinct. The CLI reports UTC.
- A forecast cannot promise future admission. Recheck the live ledger, pressure and downtime before scheduling. Checking creates no claim, queued job or charge.

## Fleet

Open **View fleet** from the machine picker or visit `/fleet`. The page groups four machines at a time. Each eligible machine gets one ten-minute timeline with 30-second buckets, with at most two in flight. Switching pages cancels pending reads. Refresh reloads the registry and snapshots. Background inventory checks leave unchanged snapshots alone. Times are the actual observation times in the viewer's time zone. An older snapshot or a gap is not a current health verdict.

Bridge lineage is reconciled before the fleet is shown. One current, active node represents each durable machine: superseded enrollment generations and archived machines stay in Bridge history instead of appearing as extra rows. The local Bridge control-plane node is projected onto **This machine** as its bridge enrollment, so the same computer is not listed twice as both local and remote. If Bridge lineage cannot be read, a revoked duplicate with the same name and platform is still collapsed while an unrelated revoked machine keeps its identity.

The fleet exposes the next connection action on each card: **Investigate** or **Open** for readable machines, **Grant access** when an online node is missing Vega read scope, and **Retry** when a node is offline or unavailable. Cards also summarize the recorded memory trend when the ten-minute series is complete. **Switch or link** opens the in-app connect dialog and flags the number of machines waiting to join; the Fleet navigation item marks the same pending count across the shell. **Linked machines** inside the dialog lists one reconciled row per remote node. An operator can rename a machine, apply a server-resolved Bridge permission preset, or forget it after typing the machine name. Presets that request write or destructive authority stay disabled until an explicit confirmation is checked, and the local control-plane node is never renamed, rewritten or forgotten from Vega. **Forget** uses Bridge's revoke-before-remove sequence and keeps durable machine history. The dialog silently refreshes enrollment while open and expires pairing codes on a live countdown.

The connect dialog also shows this computer's Bridge enrollment and monitor grant, pending join requests with the three confirmation words and server-derived permission presets, a one-time pairing-code flow, and a link to Bridge for full lifecycle management. Approval only proceeds after the operator confirms the words; the server resolves the preset scopes and Bridge validates the words again. Granting monitor access only adds read scopes and preserves every existing grant. It never grants write or destructive authority.

The typed timeline request accepts `fleet_summary`. The HTTP projection uses `view=fleet`. Both keep cycle IDs, timestamps and typed CPU and memory observations. Upgraded remote peers compact before sending. Older peers may still return the full timeline to the controller, which projects it before responding to Vega.

Fleet requests monthly terms through `GET /api/v1/machines?view=fleet`. The ordinary picker and Plan use unpriced discovery. Optional pricing uses one local Compute Manager read and a 1.5 second deadline covering authentication, discovery and lookup.

| Session | Conditions for displaying terms |
|---|---|
| Personal desktop | Both services verify the presented proof against the same configured local session file. Rotating this proof changes the local subject. |
| Scenario Authenticator | Both services verify the signed human session. Vega accepts one native provider, one bearer or configured session cookie, a signed `compute-manager:read` grant and a shared default or explicit Compute Manager audience. The token must also match Vega’s configured audience. The owner is resolved by Compute Manager. |

Only the selected credential reaches the discovered loopback service, bound to the Fleet read procedure with redirects disabled. Vega never forwards a cookie jar or substitutes a server credential. An agent identity, Bridge grant or hosted subscription alone cannot unlock pricing. The browser discards prices and invalidates outstanding Fleet requests when hidden. Returning to Fleet checks the current caller again. Unavailable proof, a changed enrollment or a failed lookup leaves monitoring available without prices.

The Compute Manager read joins the current owner, approved intent and quote with one active Bridge machine lineage. Vega checks the resulting node and enrollment against the readable registry entry. An owner-declared monthly amount has no cleanup deadline. A managed cleanup deadline remains a scheduled action until the provider confirms release.

## Remote readings

Vega rechecks inventory on machine selection, when a remote view or Plan becomes visible, and once per minute while either is visible. This is one registry lookup for the fleet. A fresh heartbeat, dispatchability and a current enrollment binding are required for remote monitoring. Legacy nodes enrolled before Bridge recorded lineage generations use their node ID and owner revision as the binding (`<node>/0/<revision>`); re-enrollment creates a new node ID. If discovery fails or the binding disappears, Vega hides remote readings. Retry checks discovery first for an unavailable machine. Changed enrollment or ownership clears history and cancels pending reads even if the machine ID stays the same. Vega sends the discovered binding alongside the node ID for every machine-scoped read.

The Overview keeps the same reading structure for local and remote subjects: assessment, resource focus, top processes, active alerts, recent changes, diagnosis tools and device inventory all read the selected node's own data. Alerts, investigations, scripts, reports, capacity reads, logs, crash forensics and explicit disk read-activity sampling relay through Bridge's governed Connect procedure proxy with the binding checked before and after each call. The server-side relay permits read-only procedures only; mutations such as acknowledging alerts, generating reports, saving or running scripts, and changing capacity policy stay disabled for remote subjects. Plan, Workloads, History, Incidents, Scripts, Reports, Logs and Crash Forensics open for remote machines with read-only controls. Genuine platform limits stay explicit in the same UI: macOS reports journald logs unavailable, crash-forensics evidence unavailable with its reason, and disk read-activity unsupported. Workloads consumer accounting works on macOS by grouping processes with the same executable into synthetic host units (macOS has no cgroup scopes); other platforms without a host-scope backend report the explicit unsupported state. The controller checks that one registry record before dispatch and again before releasing the response. It rejects an empty, ambiguous or outdated binding. ID-only callers retain direct Bridge dispatch. Bridge authorizes each read independently of these selection checks.

## Compare a linked machine

If discovery returns only this machine, choose **Link a machine** after checking fit. Vega opens its in-app machine linker so the job stays in Plan. Verify the pairing words on both machines before approval. Return to Plan and choose **Refresh machines**. A failed lookup offers a retry and leaves the local result intact. Refreshing never initiates a remote check.

The machine picker shares this handoff inside Vega's Machines drawer. When an operator wants the owning scenario's full console, Vega resolves its URL through the server-side `/api/v1/scenario-links?scenario=...` endpoint; the browser never builds a host, port or `/apps/<scenario>/proxy` path. Pairing credentials and approval stay in Bridge. Compute purchase and rental management use the shared `@vrooli/compute-ui` surface and Vega's `/api/v1/compute/*` relay, so they do not depend on the Compute Manager UI being installed.

On local Plan, run the local check first. Select one linked machine and press its check button to send the same CPU, RAM, optional indexed GPU and duration demand. This does not copy work or reserve a slot. The two observation times can differ. GPU indices are machine-local and the same index need not identify equivalent hardware.

Machine discovery supplies the comparison binding for a fresh, dispatchable enrollment with both Vega and Bridge read access. An absent binding keeps the machine unavailable for comparison. Refresh machines to discover enrollment changes. Editing the job, switching targets or refreshing discovery discards the remote result.

The local comparison controller checks the registry before and after a bounded Bridge call. Only the target's local `CapacityService.CheckJobFit` is in the governed CLI catalog for this flow. The controller rejects a replaced enrollment, changed owner revision, lost read access, unavailable target or mismatched answer. Bridge remains responsible for owner authentication and dispatch. A target running an older API may be listed but cannot answer this procedure. The UI keeps local results available on failure.
