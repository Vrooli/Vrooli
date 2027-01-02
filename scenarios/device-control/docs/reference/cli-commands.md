# Device Control commands

Run `device-control --help` to see the command tree for the installed build.
Device Control works by itself in a browser. `device-control studio` prints its
address, and `device-control studio --open` opens it. A local operator CLI
reaches the API through its owner socket. A running agent
uses its Agent Manager identity and receives only the actions for the target
it controls.

For an isolated guest, see [Android controls for agents](#android-controls-for-agents).
For browser work, use `device-control browser --help`. To preserve a session
or use an authenticated profile, first obtain the operator’s explicit share.

## Local Lighthouse checks

For an agent, use a fresh managed browser in the current Agent Manager run.
Open the exact local scenario page and keep that session on the page during
the check. The normal view and navigation grants apply.

```bash
vrooli browser lighthouse "$SESSION" --scenario "$SCENARIO"
```

The corresponding MCP tool is `browser_lighthouse`. Supply `session_id` and
`scenario`. The broker reads the URL directly from the active tab. It accepts
one declared local HTTP page and checks the grant again before returning
scores. The agent receives one anonymous cold load. The result includes the
four category scores from 0 to 1, any threshold findings, measurement duration
and largest contentful paint in milliseconds when available. A scored page
alone does not establish that the full journey passed.

To run it from Studio, open a saved browser program in **Library**. Its
first step must open a named local scenario on a path declared once in that
scenario’s `.vrooli/lighthouse.json`. Under **Test → Configure checks**, select
**Lighthouse** and choose a policy. Review the target, approve the run and
open **Runs → Checks**. Studio reports medians across three anonymous cold
loads. The browser timeline remains available while the audit runs.

| Policy | When evidence is missing or an error threshold is breached |
|---|---|
| Block | Mark the run blocked and skip a linked Android handoff. |
| Report | Keep the finding or missing-evidence reason visible. A linked handoff may continue after a successful browser journey. |
| Off | Skip this evaluator. |

Performance Health runs these measurements in a separate browser. Only static
resources from the same origin can load. Cookies, credentials, live API
responses and the journey’s network conditions stay outside the measurement.
The accessibility score is informational. To check rendered accessibility,
configure an axe checkpoint on the relevant step in Studio. An incomplete
audit supplies no score.

| Agent recovery code | Next action |
|---|---|
| `LIGHTHOUSE_SCOPE` | Use a fresh managed session with current view and navigation permission. Personal tabs cannot run this check. |
| `LIGHTHOUSE_ROUTE` | Open the canonical local route directly without credentials, redirects, queries or fragments. |
| `LIGHTHOUSE_UNAVAILABLE` | Check the declared page, its exact UI host and port, and the local Performance Health runner in this workspace. Host aliases are distinct. |

For a signed-in journey, use the [personal tab handoff](../agent-skill.md#sharing-a-personal-chrome-tab)
and review the actual result in that tab.

## Follow browser events

`device-control browser events --session <id> --modality console --modality network`
follows a managed browser session's or consented selected tab's console,
exceptions, browser log, requests, responses and load failures as server-sent
events at
`GET /api/v1/browser/sessions/{sessionID}/observations/stream?modality=console&modality=network`.
It prints one JSON event per data line. A managed session reads through the
Playwright driver's private, read-only CDP session; a selected tab reads through
the Vrooli Chrome extension's lease-scoped debugger attachment. No raw CDP
endpoint or handle is returned to the caller. The broker checks the agent
identity, session lease, view permission, URL scope, selected-tab consent and
current caller before opening the stream, and rechecks ownership, human
takeover, caller identity, profile drift and selected-tab consent while events
flow. A selected-tab share whose extension predates 1.9 fails with an explicit
unavailable reason. A private field or credential-bearing address in the
shared tab ends the stream with an explicit reason. An authorization or
takeover interruption after the stream opens arrives as a `gap` event with
`reason` and `next_action` rather than a silently closed channel.

## Global flags (provided by cli-core)

Every command supports the following flags. **Do not reimplement them
in scenario commands.**

| Flag | Purpose |
|---|---|
| `--api-base <url>` | Override the API endpoint for this invocation |
| `--auto-start` | Run `vrooli scenario start device-control` if the API is unreachable |
| `--json` | Emit machine-readable JSON instead of the human report |
| `--no-color` | Disable ANSI color (also respects the `NO_COLOR` env var) |
| `--color` | Force-enable color (overrides terminal detection) |
| `--help`, `-h` | Show command help |
| `--version`, `-v` | Show the CLI version |

## Built-in commands (auto-provided by `cli-core`)

### `device-control status`

Health check. Calls `GET /health` and renders status + dependency
details. The output uses the **operational contract**:
`Status → Triage → Next Steps`.

```bash
device-control status
device-control status --json
```

### `device-control configure <key> <value>`

Persist a setting to the per-user CLI config file (location resolved
per [`configuration.md`](configuration.md#cli-config-file)).

```bash
device-control configure api_base http://localhost:15001/api/v1
```

Read values back without an argument:

```bash
device-control configure api_base
```

## Device commands

`device list` reads saved inventory. Run `device discover` to look for new
connections. Its default `nearby` scope browses TV and Cast services without
saving them. Choose a returned service ID to add that receiver. An Android
search enumerates ADB devices and retries saved wireless routes. Further
scopes include `desktop`, `ios`, `ios-simulator` and `home-assistant`. Only
choose `all` to check every configured transport and Bridge attachment.

```bash
device-control device discover --scope nearby --json
device-control device discover --scope google-tv --device-id "<service-id>" --json
device-control device discover --scope android --json
device-control device reconnect "<device-id>" --json
```

The one-call verbs can wake the screen unless `--no-wake` is set. They
verify the outcome and return `next_actions` when an operation cannot finish.

```bash
device-control device list [--all|--full]            # compact rows: id, name, status, can: [screenshot, record, open, ...]
device-control device screenshot "<name>" [--home] [--out file]
device-control device record "<name>" --seconds 8 [--out file]
device-control device open "<name>" --app netflix    # name or exact package; verifies the foreground
device-control device open "id:<device-id>" --app com.Example.Player  # pin an inventory ID, preserve package case
device-control device evidence <evidence-id> [--out file]
device-control device relations                      # same-host transport candidates
device-control device relation-confirm <candidate-id> [--force]
device-control device onboard-network --endpoint <host>:5555 [--attach-to <device-id>]
```

`screenshot` and `open` are bound to the `CaptureDevice` and `LaunchApp` RPCs, which
the `device-control.check-app` program calls.

The device group also includes the LAN and identity operations:

```bash
device-control device discover --service _googlecast._tcp --timeout-seconds 10 --json
device-control device pair <id> --pin-stdin
device-control device actuate "<id>" --lease "<lease>" --key DPAD_DOWN
device-control device actuate "<id>" --lease "<lease>" --key DPAD_DOWN --repeat 1
device-control device actuate "<id>" --lease "<lease>" --media pause
device-control device actuate "<id>" --lease "<lease>" --property volume --value-json 0.25
device-control device watch "<id>"
device-control device merge "<canonical-id>" "<member-id>" --claim "cast-id=<receiver-id>"
device-control device split "<canonical-id>"
device-control device volume "<logical-device-id-or-name>" --goal "turn down by 50 percent" --actor operator --json
program-runtime library run device-control.volume --input 'device=<logical-device-id-or-name>' --input actor=operator --input 'goal=turn down by 50 percent'
```

`--pin-stdin` starts the Android TV Remote handshake before prompting for one
line of pairing-code input. The television displays a six-character hexadecimal
code after the handshake starts. Use this option to keep the code out of
command arguments and shell history. End of input cancels the attempt. A
rejected code requires a new attempt.

`merge` is an explicit owner assertion and is recorded as such; discovery
never merges by address, hostname, mDNS instance, or friendly name.

The semantic volume operation accepts `relative`, `absolute`, `mute`, and
`directional` modes. `by 50 percent` is a relative fraction of current, while
`set to 50%` is an absolute normalized value. It chooses a Cast state profile
when present and Android TV Remote for supported relative keys. Numeric absolute
control on Remote is refused. Every result includes operation identity, before
and after provenance, a verification class, evidence references, and any next
action. The normal command performs lease acquisition and one typed recovery
retry internally; operators do not acquire or release a lease for it.

Leases live in the `session` group, which also answers to `lease`
(`device-control lease list` is `device-control session list`). Audit records
are read with `device-control audit list`; narrow them instead of re-filtering
the full list, which keeps every record ever written:

```bash
device-control audit list --device "<id>" --actor operator --since 15m --limit 20 --json
```

Any filter returns the matching records newest first; `--since` takes an RFC
3339 time or a duration ago.

Transport candidates are exposed at `GET /api/v1/devices/relations` and retained
stale records at `GET /api/v1/devices/diagnostics`; stale records are excluded
from normal actionable selection.

### Android controls for agents

From an active Agent Manager run, open a clean Android guest on a host that
can run the guest runtime, or on a placement-selected trusted fleet node with
the Android SDK image installed.

```bash
device-control agent emulator --json
```

Use the returned `id` as `target` and `control_id` as `control_id` below.
Calling the command again during the same turn recovers that guest. Each
guest has a fresh profile, a private ADB server and its own inventory. It
closes on release, five minutes of inactivity, the grant deadline or provider
shutdown. A turn lasts at most 30 minutes. This command cannot select a
personal phone or an existing emulator. On a host without a usable local guest
runtime, placement routes the guest to a reachable trusted fleet node through
Bridge; the control plane keeps the same target and control requests while the
node hosts the temporary guest under a Bridge-confirmed reach.

For a temporary guest the operator created in Devices, use the guest ID
from the Live address and run `device-control agent attach "$target" --json`.
The first request asks for a turn and grants no access. The operator can
take control in Live, choose **Review request**, check the run ID and select
**Give this run control**. Retry attach after approval. The request expires
after two minutes. If interrupted, wait for the operator to choose **Access**
and **Return to agent**, then attach again. Releasing this turn leaves the
guest running until the owner chooses **End device** or its deadline expires.

For a personal device or a saved profile, have the operator share the exact target
with this conversation in Web Console. Run
`device-control agent attach "$target" --json` in the conversation to obtain
its current `control_id`. Leave passwords, account permissions and consent to
the operator.

```bash
device-control agent frame "$target" --control "$control_id" --out frame.png --json
device-control agent key "$target" --control "$control_id" --key home --json
device-control agent tap "$target" --control "$control_id" --x 40 --y 80 --width "$width" --height "$height" --json
device-control agent swipe "$target" --control "$control_id" --x 40 --y 280 --end-x 40 --end-y 80 --duration-ms 250 --width "$width" --height "$height" --json
device-control agent release "$target" --control "$control_id" --json
```

Use the PNG dimensions returned by `frame` for `width` and `height`. Capture
a new frame after a display size change. If the operator takes control of a
shared device, wait for them to return it and attach again for the new control
ID. Releasing a shared device leaves it running.

## Fleet commands

### `device-control fleet nodes`

List the fleet nodes and the execution substrates each offers. Read-only.

### `device-control fleet devices`

List each node's device inventory: the local host directly and every trusted
fleet node through the dispatch lane. Read-only.

### `device-control fleet device-state`

Read a device's live state from the node that hosts it, under the lease Device
Control holds. The device is named on the node by its cross-node identity (its
ADB serial, else its Bridge id). Read-only; moves no bytes.

### `device-control fleet artifact`

Fetch the bytes a dispatched run produced, from the artifact reference the run
returned (`bridge://run/<run_id>/<name>`), writing them to `--out` or stdout.

### `device-control fleet dispatch`

Run a device-control verb on a trusted node through the Bridge dispatch gate.

```bash
device-control fleet dispatch --node mac-mini --verb "device screenshot" \
  --arg simulator-1 --device simulator-1 --lease-token <token>
```

`--arg` is repeatable. Omit `--node` and pass `--device` to run the verb
wherever the device lives: the host node is resolved from the device, and a
purely local device is refused so it is never run remotely by accident.
`--timeout-seconds` bounds both the dispatch and the block-once wait (0 uses the
Bridge default). `--request-id` is an idempotency key: reusing it for an
identical job returns the earlier run instead of dispatching twice. The response
includes the run's bounded text `output` and any `artifact_refs`, so a read-only
verb's result is readable directly. The command is refused when Bridge dispatch
is not configured; a remote request is never run locally.

## Output contracts

The CLI also exposes live state, evidence capture and replay export.

```bash
device-control device state "<device-id>" --json
device-control device performance "<device-id>" --sample-seconds 3 --out /tmp/before.json --json
device-control device performance "<device-id>" --sample-seconds 3 --baseline /tmp/before.json --json
device-control device semantics "<device-id>" --json
device-control device observations "<device-id>" --json
device-control device surface "<device-id>" --json
device-control device surface "<device-id>" --state --json
device-control device routes "<device-id>" --json
device-control device routes "<device-id>" --operation key --key KEYCODE_TAB --transport remote --json
device-control device routes "<device-id>" --operation volume --media-action volume-set --state-domain receiver_volume --json
device-control device applications "<device-id>" --json
device-control device app-data "<device-id>" --package com.example.app --path shared_prefs --json
device-control device app-data-file "<device-id>" --package com.example.app --path files/state.json --max-bytes 65536 --json
device-control device app-data-query "<device-id>" --package com.example.app --path databases/app.db --query "SELECT name FROM sqlite_master LIMIT 5" --json
device-control device app-data-export "<device-id>" --package com.example.app --path databases/app.db --offset 34359738368 --max-bytes 1048576 --json
device-control device app-data-write "<device-id>" --package com.example.app --path databases/app.db --statement "UPDATE items SET name = 'x' WHERE id = 1" --lease <token> --actor operator --confirmed --expect-changes 1 --max-snapshot-bytes 67108864 --json
device-control device app-data-write "<device-id>" --package com.example.app --path databases/app.db --statement "CREATE TABLE audit (id INTEGER PRIMARY KEY)" --statement "INSERT INTO audit (id) VALUES (1)" --lease <token> --actor operator --confirmed --json
device-control device plan "<device-id>" --goal "open package:com.example.app" --json
device-control device plan "<device-id>" --goal "open Gmail" --probe --json
device-control device run "<device-id>" --goal "press down" --json
device-control device run "<device-id>" --goal "open package:com.example.app" --dry-run --json
device-control strategy observations --json
device-control strategy components --verify --json
device-control strategy actions --json
device-control strategy storage-catalog --json
device-control device follow "<device-id>" --modality state
device-control device follow "<device-id>" --modality semantics --modality state --interval-ms 500
device-control device follow "<device-id>" --modality logs --package com.example.app --interval-ms 500
device-control device follow "<device-id>" --modality property --interval-ms 1000
device-control device tap "<device-id>" --text "Sign in" --json
device-control device tap "<device-id>" --resource-id com.example.app:id/sign_in --json
device-control device tap "<device-id>" --description "Play" --lease "<token>" --json
device-control device screen "<device-id>" --operation wake --json
device-control device screen "<device-id>" --operation sleep --json
device-control device screen "<device-id>" --operation ready --auth-profile "<profile-id>" --json
device-control device screen "<device-id>" --operation ready --home --json
device-control device capture "<device-id>" --kind screenshot --json
device-control device capture "<device-id>" --kind recording --seconds 5 --json
device-control device capture "<device-id>" --kind recording --seconds 5 --require-audio --json
device-control device capture "<device-id>" --kind logs --package com.example.app --json
device-control flow export "<run-id>" --json
device-control agent start --device <device-id> --goal 'Open settings' --skill-available --dry-run --json
device-control agent start --device <device-id> --goal 'Open settings' --skill-available --ai-source own-key --json
device-control agent start --device <device-id> --goal 'Open TV apps' --skill-available --expect-selected 'TV apps' --json
device-control agent start --device "browser:<target-uuid>" --goal 'Select the Team workspace, type hello into Search notes, and save changes.' --skill-available --expect-text 'Outcome: Team workspace saved with note hello' --json
device-control agent start --device <device-id> --goal 'Launch the test app' --skill-available --expect-foreground-package com.example.generated --json
device-control agent start --device <device-id> --goal 'launch package:com.example.generated' --skill-available --expect-foreground-package com.example.generated --json
device-control agent start --device <device-id> --goal 'Keep display awake' --skill-available --expect-screen-state on --json
```

Screenshots and recordings preserve the full frame by default and are not
classified for private information. An explicitly redacted image flow must
provide exact sensitive regions; content-aware video redaction is unavailable.

`device observations` and `strategy observations` expose the observation
catalog. `strategy observations` lists every modality with its gating
capability, executor interface, snapshot/stream shape, whether a live channel
exists, and the exact verb, endpoint or flow step that acquires it.
`device observations` projects that catalog against one device's per-transport
declarations, so "what can I observe here, and why not" is one read: an
unavailable modality carries the capability's own reason and next action
instead of a bare gap. Both are read-only and never probe or take a lease.
`GET /api/v1/observations` and `GET /api/v1/devices/{id}/observations` serve the
same data to a program. The catalog read also lists the supported
`observation_preference` orderings (`semantic-first`, `image-first`,
`semantic-only`, `image-only`) that the agent loop accepts, so the routing policy
and the modality vocabulary come from one query. Both catalogs are first-class
Program Runtime reads: `StrategyService.ListObservations` (the
`device-control/strategy/observations` binding) returns the observer vocabulary,
and `StrategyService.ListOperations` (the `device-control/substrate/steps`
binding) returns the native step kinds with their route, risk class and agent
eligibility, so a program can reason about what device-control can do and observe
without a device. Host-component readiness is a Program Runtime read too:
`StrategyService.ListComponents` (`device-control/strategy/components`) returns
the resolved components with platform artifacts, installability, optional health
verification and guided actions; `StrategyService.ListActions`
(`device-control/strategy/actions`) returns the shared ActionSpec catalog; and
`StrategyService.RunComponentAction` (`device-control/strategy/component-action`)
executes one declared lifecycle action, preserving the honest `guided` outcome
for unpinned or host-package tools.

`device routes` (`GET /api/v1/devices/{id}/routes`) reads the server-owned
route plan for one device: without `--operation` it returns the standard
operation set, and with `--operation` it resolves one exact request with
optional `--transport`, `--key`, `--property`, `--state-domain`,
`--media-action` and `--writable`. Every candidate carries `status`, `reason`,
`next_action`, `basis` and `state_class`; an unavailable transport pin is never
substituted. `strategy components` (`GET /api/v1/components`) resolves declared
host components for this machine with artifacts, consumers and guided actions;
`--verify` runs each resolved health probe. `strategy component-action
<component> <action>` runs a declared lifecycle action such as `verify.adb` or
`install.android-sdk`; an unpinned or host-package artifact returns `guided`
with the declared instructions instead of downloading. `strategy actions`
(`GET /api/v1/actions`) lists the shared onboarding and component action specs.
The complete generated tables are in [routing, components and actions](routing.md).

`strategy storage-catalog` (`GET /api/v1/app-storage/catalog`) returns the
declared known-application storage catalog as `catalog`, its `source`
(`embedded` or `overlay`), `overlay_path`, live-reload `generation`,
`loaded_at` and any `error`. The server re-reads a changed operator overlay on
the next request and fails closed with `app_storage_catalog_invalid` when the
new declaration is malformed; correcting the file restores the catalog and
advances the generation.


`device surface` composes both catalogs into one per-device read
(`GET /api/v1/devices/{id}/surface`): each transport's executable flow steps
(with the exact interface or capability gap), its observation modalities (with
the gap and the follow command) and any declared operations, plus an aggregated
`next_actions` list of the fixes for every gap. Add `--state` for a bounded live
state read; a failed probe is recorded in `state_error` rather than failing the
read. The surface is the natural first call for an unfamiliar target: it answers
"what is this device, what can it do, what can I observe, and what is missing" in
one request. When a debug-enabled WebView is attached it also carries
`live_cdp_endpoint`, and a local desktop transport discovers a running Chrome
or Chromium-family browser's loopback `DevToolsActivePort`, so the same read
tells a caller that `console` and `network` are followable now. When a live
capture has run on a transport, that
transport also carries `capture_profile` — the last measured `profile`,
`observed_fps`, `observed_bytes_per_second`, `observed_dropped`,
`recent_failures` and `measured_at` — so adaptive capture selection and its
evidence are queryable; an unmeasured transport omits it rather than guessing.
Each transport also carries its declared
`guidance` (documentation title, scenario-relative path and kind), and the
surface aggregates the deduplicated union as `references`; read only the guide
for the transport you are about to use instead of loading every transport's
documentation up front. `device observations` carries the same per-transport
`guidance`.

The surface is a Program Runtime capability too: `DeviceService.SurfaceDevice`
(read) is the `device-control/device/surface` binding, and the built-in
`device-control.capabilities` program returns it as a bounded envelope
(`program-runtime library run device-control.capabilities --input
device=<id-or-name>`), so a program can query a device's whole capability plane
before planning or acting.

`device applications` (`GET /api/v1/devices/{id}/applications`) lists the
installed applications with each package's code path and the platform's standard
per-application data directory (`/data/data/<package>`), the current
`foreground_package`, and the reason any transport could not supply it.
Focused applications sort first and platform applications last, so the natural
question order ("what is open now, then what is installed") is the row order. A
data directory is reported as the path a package owns; its contents are never
read here — reading private application data is a separate, governed operation.
The read is bounded and read-only, and takes no lease.

`device app-data` (`GET /api/v1/devices/{id}/applications/{package}/data?path=&limit=`)
lists bounded metadata below one installed application's declared data
directory through the platform's own authority (on Android, `adb shell run-as`).
`device app-data-file` (`GET /api/v1/devices/{id}/applications/{package}/data/file?path=&max_bytes=`)
reads at most `max_bytes` (default 64 KiB, max 256 KiB) of one regular file and
returns base64 `data`, the declared `path`, `size_bytes` and `truncated`. Paths
must be clean relative paths with shell-safe segments; traversal, symlinks and
non-regular files are refused. `run-as` only authorizes packages the platform
permits (debuggable builds or shell-owned packages), and refusal is reported
with that exact reason rather than as an empty listing.

`device app-data-query` (`POST /api/v1/devices/{id}/applications/{package}/data/query`)
runs one bounded read-only `SELECT` or `WITH` SQL statement against a SQLite
database below the declared data directory. The JSON body carries `path`,
`query`, optional `max_rows` (default 50, max 200) and `max_bytes` (default
64 KiB, max 256 KiB). Android runs the query on the device through the same
pinned source-built helper dex used for writes: the helper verifies the SQLite
header, opens the database for reading (reopening read-write only when SQLite
must recover a WAL without a live shared-memory file), executes the validated
query as the app UID through a cursor and returns only bounded rows. No
database copy or host snapshot is created, so databases larger than 32 MiB
query at default bounds. `max_snapshot_bytes` is accepted and range-validated
for request compatibility but does not bound on-device execution. The response
returns the device `path`, `columns`, scalar `rows`, `truncated` and
`query_authority: "on-device"`; `snapshot_*` fields are omitted for on-device
queries. Writes, directives, non-SQLite files, traversal and symlinks are
refused.

`device app-data-write` (`POST /api/v1/devices/{id}/applications/{package}/data/write`)
applies one confirmed, lease-owned SQLite write or bounded atomic migration.
The JSON body carries `actor`, `lease_token`, `confirmed: true`, `path`, and
either one `statement` (`INSERT`, `UPDATE`, `DELETE` or `REPLACE`) or a
`statements` array of up to 64 DML/DDL entries whose total length is at most
64 KiB; optional `expected_changes` applies only to a single statement (a
row-count mismatch rolls back), and optional `max_snapshot_bytes` defaults to
32 MiB with a maximum of 512 MiB. Sending both forms or `expected_changes` with
a migration is refused. On the CLI, repeat `--statement` to build a migration
(`--statement "CREATE TABLE ..." --statement "INSERT ..."`). The call requires
an active **control** lease; observation-only leases are refused. Confirmation
is required (HTTP 428 `confirmation_required` when missing). On Android the
application process must be stopped (otherwise refused); the adapter stages a
pinned, source-built SQLite helper dex inside the application sandbox and runs
it as the application UID through `run-as` and `app_process`. The helper
checkpoints the database, copies a complete pre-write backup to
`<path>.dc-backup-<suffix>` inside app data, applies the statement or migration
in one SQLite transaction against Android's own SQLite engine, verifies
`PRAGMA integrity_check` before commit, checkpoints the result and hashes the
written image on the device. The live database is changed by SQLite itself on
the device; no host snapshot is copied back and no replacement file is pushed.
The response reports `backup_path`, `rows_affected`, `write_authority`
(`on-device`), `snapshot_bytes`, `backup_bytes`, `bytes_written`,
`snapshot_sha256` and `backup_sha256` (the checkpointed pre-write image digest),
`written_sha256`, `snapshot_limit_bytes`, `verified` plus an `app-data-write`
audit receipt; `snapshot_chunks` is omitted because no host snapshot transfer
occurs. A write that cannot confirm its postcondition returns `verified: false`
and tells the caller to inspect the backup before retrying. A database above the
bound returns HTTP 409 `app_data_snapshot_too_large` before staging or touching
the database rather than truncating; retry with an explicit `max_snapshot_bytes`
after checking the database size.

`POST /api/v1/devices/{id}/applications/{package}/data/write/stream` (CLI
`device app-data-write --stream`) runs the same confirmed, lease-owned write
and returns `text/event-stream`: a `starting` progress event, then bounded
`progress` events with `stage` (`backup`, `write`, `verify` on Android and
desktop), cumulative `bytes_done`/`bytes_total` and `chunks_done` where the
adapter streams or digests chunks, and finally one `result` event
with the full write response or one `error` event with `status`, `code` and
`message`. Validation, confirmation and lease refusals that happen before work
starts still return a JSON HTTP error; a failure after the stream starts is an
explicit `error` event, so a broken stream is never mistaken for a completed
write. `device app-data-write --stream` prints each event as one JSON line and
exits non-zero after an `error` event.

`device plan` (`GET /api/v1/devices/{id}/plan?goal=...`) resolves a goal against
one device's declared capabilities **before any inference** and reports the first
deterministic route the bounded agent would take: a typed direct route (for
example an explicit `open package:<id>` launch, a settings route, or a key), then
a declared media/key step. It carries a cost class (`free`) and the inference
fallback (`tokens`). When no deterministic route matches it names what must be
observed (`needs_observation`, usually `semantics`); `--probe` permits one bounded
semantic read to attempt the semantic-label route, which then appears as
`source: semantic-label`. Use it to decide the cheap path deliberately instead of
paying for a planner.

`device run` (`POST /api/v1/devices/{id}/run` with a `goal`, and optionally
`expect_foreground`, `probe`, `dry_run`) is the executable twin of `device plan`.
It resolves the same plan and, when a deterministic route exists, dispatches it
as one native step through the flow owner — lease, readback and honest
verification included — so the goal is performed **without spending inference**.
`--dry-run` resolves and validates the route but suppresses the actuation, so a
caller can confirm the cheap path without moving the device. When no
deterministic route exists the command reports the observation the goal needs
(`needs_observation`) and exits non-zero rather than guessing; use
`device-control.do-task` only then, to spend bounded inference deliberately.

Both are also first-class Program Runtime capabilities, so a program can take the
cheap route the same way the CLI does: `DeviceService.PlanDevice` (read) and
`DeviceService.RunDevice` (write) are the Connect bindings behind the
`device-control/device/plan` and `device-control/device/run` capabilities. They
call the same route selection the REST endpoints and the bounded agent use, and
they read the transport's live declaration, so the plan cannot promise a free
route the agent would not take. The built-in `device-control.run-goal` program
composes them: `program-runtime library run device-control.run-goal --input
device=<id-or-name> --input actor=<actor> --input goal="<goal>"` reads the plan,
runs the deterministic route through the flow owner, and reports
`needs_observation` (status `unavailable`) when no free route exists — it never
spends inference, so reach for it before `device-control.do-task`.

`device follow` selects what is being received live. It streams server-sent
events at `GET /api/v1/devices/{id}/stream?modality=<m>&interval_ms=<n>` for the
requested modalities (default `state`; add `semantics` to follow the
accessibility tree, `logs` with `&package=<pkg>` to follow an application log,
`property` to follow every property a TV/receiver declares, or `console` and
`network` to follow a debug surface's console and requests). Each event names its
`modality` and `kind` (`snapshot`, `change`, `gap`, or `health`): `semantics`,
`logs` and `property` are polled at `--interval-ms` and emit a snapshot on the
first read and a change when the window differs; `state` forwards the existing
state-change stream. A selected-but-unavailable modality yields a `gap` event
carrying the catalog's reason and next action, so a missing channel is never
silent. A `logs` follow without a package is refused before streaming. Following
takes no lease: like the state observer it is read-only. The server refuses an
unknown or non-live modality before streaming and names its one-shot acquisition
instead.

`console` and `network` are not transport-direct reads: they follow a
Chrome-DevTools-protocol surface. By default the stream reads the device's
currently attached WebView (`device-control device webview attach`), which opens
a loopback CDP endpoint. For a local desktop transport it otherwise discovers a
browser launched with remote debugging automatically: on Linux the bounded
process scan matches declared browser executables (`google-chrome`, `chromium`,
`msedge`, `brave-browser`) and resolves `--user-data-dir`/`--remote-debugging-port`;
on every platform the declared app-storage roots are scanned for a regular
bounded `DevToolsActivePort` file (Chrome, Chromium, Edge and Brave). A caller
can still pass `--cdp <endpoint>` (`&cdp=<endpoint>` on the stream URL) to
observe any browser started with remote debugging explicitly. The endpoint must
be loopback — `ws://…`/`wss://…`, or an `http(s)://` origin whose `/json/list`
is read — so a follow can never be turned into a request forwarder, and remote
devices never inherit a browser running on this host. The read enables the
console, browser-log and network domains and emits one event per occurrence
(`event` names the specific DevTools kind, for example `console`, `exception`,
`log`, `request`, `response` or `failure` under `detail`). It never evaluates a
script, navigates, or mutates the page. When no WebView is attached, no local
browser was discovered and no `--cdp` endpoint is given, each selected modality
gets an honest `gap` naming exactly how to acquire one.

A managed browser session exposes the same console/network event contract
through `GET /api/v1/browser/sessions/{sessionID}/observations/stream` (CLI
`device-control browser events`), read from the Playwright driver's own private
CDP session instead of an external endpoint. A consented selected-tab share
uses the same route, relayed through the Vrooli Chrome extension's
lease-scoped debugger attachment. See [Follow browser events](#follow-browser-events).

Agent inference defaults to local-only. Remote `own-key` or `vrooli-credits`
selection requires `VROOLI_AI_AUTH_TOKEN` (the Gateway user bearer) and
`VROOLI_AI_CONSENT_GRANT`; these are forwarded separately from the Device
Control API credential. AI Gateway authenticates the user and validates the
source-scoped consent receipt before a remote provider call. `own-key` currently
uses the configured Gateway provider credential. Agent Manager run-bound
`own-key` calls instead resolve the admitted user's Integration Hub account in
Gateway. The governed `device-control.do-task` Program Runtime contract accepts
an explicit source choice and receives verified run and Program Runtime
operation proof from its invocation; provider credentials and consent receipts
are not ordinary program inputs. Vrooli-credit calls require Device Control's
Credential Authority-backed LPBS `lpbs:ai-inference.call` principal; Agent
Manager run-bound credits also require Gateway's LPBS run-assertion issuer.
Those principals are declared, but their credentials are not confirmed issued
in this environment, and neither route has live qualification. Use direct
remote CLI only for an explicitly authorized task; do not pass provider
credentials or consent receipts through a governed program's ordinary inputs.

Agent runs default to at most 8 iterations and 90 seconds. Use
`--max-iterations` (1–8) and `--max-duration-ms` (1–90000) to lower either
ceiling for a task. The API enforces the same service maxima. The governed
`device-control.do-task` inputs `max_iterations` and `max_duration_ms` have the
same lower-only behavior.

The governed `device-control.do-task` agent input `observation_preference`
selects `semantic-first` (the default, with image fallback), `image-first`
(with semantic fallback), `semantic-only`, or `image-only`. The owner records
the selected observation modalities and fallback reasons in the run's stage
metrics. An only-mode fails the run when its requested observation is
unavailable.

`device state` returns live foreground, power/lock, orientation, battery,
thermal, and display data. Fields that cannot be probed retain the exact adb
command under `unavailable`. `flow export` returns the replayable flow,
resolution rung metadata, and explicit exclusions for failed steps.
`device semantics` returns a bounded, temporary accessibility snapshot with
labels, identifiers, bounds and actionable state. It acquires and releases a
lease unless `--lease` supplies an existing one; `--transport` may select a
transport. Editable and password content is omitted. Check `truncated` before
assuming the list is complete. Android ADB supports this observation when the
device can provide an idle accessibility hierarchy; other transports may report
it unavailable. Labels can still contain private information.
Android snapshots include `selected` where reported and `checked` for
checkable controls where reported; an omitted value is unknown, not false.

`device tap` performs one coordinate-free activation on an Android phone,
tablet or TV. Supply exactly one of `--text`, `--resource-id` or
`--description`; it resolves the live accessibility tree first and, when the
tree is absent or truncated, falls back to a verified visual match. The target
must resolve to one control (an ambiguous or missing selector fails without
sending input) and the recorded resolution rung is returned. The verb acquires
and releases its own lease unless `--lease` supplies one, uses `--auth-profile`
to unlock a locked device before tapping, and exits non-zero unless the run
passed. Prefer this over `actuate` coordinates or `device-control.do-task` for a
single known control, because it uses no planner inference and returns in one
call.
An agent dry run stops at its first actionable proposal and returns
`state: planned` and `proposed_step`; it does not simulate later screen
changes or verify the goal. A semantic proposal can contain a screen label.
The normal planner permits 30 seconds per inference and the default agent
policy permits 90 seconds overall; caller cancellation and shorter policy
limits still apply.
Agent run records also report elapsed `duration_ms`, `planner_calls`, executed
`action_attempts` and `action_completions`, and per-call Gateway provider/model
and usage when returned. Token and cost values retain Gateway provenance;
missing usage is omitted rather than reported as zero. Cost is in USD
micro-units and is not provider-specific credit accounting.
The semantic decision model's warm/cold deadline and confidence-threshold
policy is operator-configurable; see the [Device Control configuration
reference](configuration.md#environment-variables) for the policy path, bounds,
per-model overrides and example.
`--expect-selected` supplies an exact, operator-chosen outcome: when the model
reports completion, the current complete semantic snapshot must contain one
matching control whose reported `selected` state is true. Missing, ambiguous,
unselected or truncated observations fail verification. Without an explicit
expectation, model-reported completion is not independently verified.
`--expect-text` instead verifies one exact non-redacted visible semantic text
(line/status/outcome) from a complete semantic snapshot; the normalized text
must appear uniquely. Both `agent start` and `agent-session run` accept it. Pass
a multi-part goal normally and supply one terminal expectation (for example
`--expect-text 'Outcome: Team workspace saved with note hello'`); the planner
focuses editable controls before typing, records completed actions in history,
and rejects duplicate text actions with bounded correction. Direct `agent
start` resolves operator-owned `browser:<uuid>` and local desktop selectors
through the verified operator device path before running.
For Android app tasks, `--expect-foreground-package` instead verifies an exact
valid package identity against Device Control's fresh typed foreground read.
`--expect-screen-state` independently verifies `on` or `off` against a fresh
typed screen-power observation. All four expectation flags are mutually
exclusive. Missing or unavailable observed state, or a mismatch, fails the run;
the expectation is retained in the agent record.
The screen operation owns and releases its lease, reads the screen before and
after, and returns `verified` only for the device-reported requested state.
`ready` also verifies that the device is unlocked; the authentication profile
is optional when it is already unlocked. It leaves the current app in place
unless `--home` is explicitly requested; the Home outcome can be unverified
when a launcher override is active.
On a stale wireless connection use the identity-verifying `device reconnect`
operation first. A screenless transport or unknown state returns a failure,
not a successful wake claim.

`device-control flow run` routes automatically to the trusted host node when
the target device is remote-only, using the same file or a dispatched
`--encoded-flow` payload. The node returns the result and any evidence in a
bounded artifact bundle (`--bundle-out` for dispatch); normal callers keep
using `--file` and receive the same chapters, evidence references and canonical
device/lease binding. A dispatched node batch may carry the internal
`--step-hook-url`/`--step-hook-token` pair (both required together): before each
step the node POSTs `{step_id, kind}` with header `X-Device-Control-Batch-Hook`
and halts before any device effect on a `halt` decision or any hook failure.

`device-control device frames <id> --lease <token> --bundle-out <path>` captures
a bounded batch of workspace frames on the node that hosts the device. The
lease is admitted locally or confirmed with Bridge; the command writes a
versioned `framebundle` artifact (count 1-64, bounded window) used by remote
still and live viewing. The control plane owns the viewer's observation lease
and renews it across batches.

`device-control device media-open <id> --lease <token> --mode frames|h264`
opens a persistent node-side live-media session; `device media-pull <id>
--session <sid> --lease <token> --after <seq> --bundle-out <path>` pulls one
bounded `mediabundle` (latest-frame images or a gap-free H.264 picture run, or
an explicit `stale` continuation); `device media-close <id> --session <sid>
--lease <token>` stops capture and releases the node-local observation session;
`device media-stream <id> --lease <token> --mode frames|h264` writes
length-prefixed `mediabundle` records to stdout until stdin closes or the
command is interrupted (the node half of the persistent Bridge media stream).
Each pull rechecks the control plane's Bridge reach and renews the node-local
session; a released, expired or idle session stops capture.

`device-control device guest-open <reach> --lease <token>` starts a persistent
isolated Android guest on the node under a Bridge-confirmed reach and
`device-control device guest-close <reach> --lease <token>` stops it, and
`device-control device guest-status <reach> --lease <token>` reports structured
liveness under the same Bridge-confirmed reach without refreshing idle time. The
control plane's Studio/Agent guest pool selects the guest host through
placement (local first, then a trusted fleet node) and uses these verbs for
remote guests; node-local forwards, frames and media serve the guest through the
same routes as any Android target.

`device-control flow runs --json` lists cached completed run IDs and a
point-in-time active-flow count. It does not prevent new work, include every
uncached failure, or establish a safe restart. To retain a selected completed
run, use `device-control flow retain <run-id> --confirm-sensitive --expires-at
<future-RFC3339-timestamp>`; this stores the full flow and result, which may
contain private targets, URLs and text. Clipboard-step flows are refused; this
is not a general secret detector. `flow retained`, `flow retained-get <run-id>`,
and `flow retained-delete <run-id>` list, read and delete retained records.
Capture, list and get show the exact deadline. An expired row is removed on the
next read or list, not by a background job, so an idle expired row can remain on
disk. Existing records without a deadline remain unchanged. Expiry and deletion
do not remove live cache, evidence files, backups, or SQLite WAL remnants. The
endpoint requires an explicit `acknowledge_sensitive: true` request; that
acknowledgment describes the data and does not grant additional authority.

Flows may also declare a bounded `max_duration_ms`, per-step
`preconditions`/`postconditions`, `observation_required`, and a bounded
`retry_budget`. Read-only and observational steps may retry within that budget;
native effects remain one-shot unless the owning strategy supplies a stronger
idempotency contract. Repeated `idempotency_key` values in one flow are recorded
as duplicate commands without dispatching the effect again. Every result
includes its device, transport, lease, and optional application binding so a
replay consumer can reject a scope mismatch.

Every scenario command should render through one of three human
contracts. Proto-backed commands should use `cliapp.RenderProtoList`
or `cliapp.RenderProtoMutation`: human consumers see the report, while
`--json` consumers receive the proto JSON response shape.

| Contract | Used by | Structure |
|---|---|---|
| **Operational** | `status`, `health`, `audit`, `validate`, `doctor` | Status → Triage → Next Steps |
| **Data Retrieval** | `list`, `get`, `view`, `search` | Summary → Results → Retrieval Hints |
| **Mutation** | `create`, `update`, `delete`, `start`, `stop` | Result → What Changed → Next Command |

For commands that aggregate multiple API calls or produce a
non-proto report, use the `RunContext` render helpers directly
(`ctx.RenderList`, `ctx.RenderMutation`, or the operational report
helpers).

**`--json` is an output contract, never an operation selector.** Declare each
command's `architecture.primitive` in the manifest (`proto_list` /
`proto_mutation` / `operational` / `action`) and either bind the matching
cli-core primitive builder (`cliapp.ProtoList` / `ProtoMutation` /
`ProtoOperational`) or render inline with `RenderProtoList` /
`RenderProtoMutation` / `RenderProtoOperational`. Both keep the operation outside
any `if ctx.JSON()` branch — the top rung of CLI Health's command-architecture
maturity capability. Legitimate special cases (streaming, upload, passthrough,
external delegation, durable runs) go in the manifest's top-level `exceptions[]`.

## Adding a command

[The CLI entry point](../../cli/app.go) combines the native groups registered
in [domains](../../cli/domains/domains.go) with the browser command group.
[The manifest](../../cli/manifest.json) supplies declarative bindings to the
groups that use them. Native workspace actions live in
[workspace_agent.go](../../cli/domains/control/workspace_agent.go).
Keep authority, target selection, effects and cleanup in the owning API.
A new workspace action also needs an exact credential destination and tests
that reject stale targets, expired grants and invalid input before any effect.

## Desktop owner application catalog

`device-control desktop applications --socket <owner.sock> --request <request.json>`
returns the running desktop applications for the opened `session`, ordered
focused-first. Each row carries the opaque `application_id`, `name`,
`process_id`, and the window facts the backend could establish: optional
`focused`/`minimized` booleans, `bounds` (`x`, `y`, `width`, `height`) and
`data_dirs` (declared storage paths; reported, never read). Absent optional
fields mean unknown; a zero-sized window has no `bounds`. Use `application_id`
and the returned `revision` with `desktop observe`; never resolve a window by
name or PID.

`device-control desktop app-data --socket <owner.sock> --request <request.json>`
uses the same `session`, `application_id` and `application_revision` with an
optional root-relative `path` and `limit` (default 50, max 200). It returns a
bounded read-only listing below the app's declared `data_dirs` — `name`,
resolved absolute `path`, `directory`, `size_bytes`, `modified_at`, and
`sqlite` for files carrying the SQLite header — plus `truncated`. File contents
are never returned; paths escaping the declared root are refused or skipped and
the observation lease must still be current.

`device-control desktop app-data-read --socket <owner.sock> --request <request.json>`
takes the same `session`, `application_id` and `application_revision` plus a
root-relative `path` and optional `max_bytes` (default 64 KiB, max 256 KiB). It
reads at most that many bytes of one regular file below the declared roots and
returns base64 `data`, resolved `path`, `size_bytes` and `truncated`. Empty
paths, directories, traversal and symlinks resolving outside the root are
refused; the observation lease and application revision must be current.

`device-control desktop app-data-query --socket <owner.sock> --request <request.json>`
takes the same `session`, `application_id`, `application_revision` and `path`
plus `query`, optional `max_rows` (default 50, max 200) and `max_bytes` (default
64 KiB, max 256 KiB). It runs one bounded read-only `SELECT`/`WITH` query on the
target desktop helper's SQLite engine against the discovered database and
returns `path`, `columns`, scalar `rows`, `truncated` and
`query_authority: "on-device"`; no host snapshot copy is created.

`device-control desktop app-data-export --socket <owner.sock> --request <request.json>`
reads one resumable bounded chunk of a regular file below the declared roots:
the request carries `session`, `application_id`, `application_revision`, `path`,
optional `offset` (offsets above 32 MiB are supported) and `max_bytes` (default
1 MiB, maximum 4 MiB). The response returns base64 `data`, `offset`,
`next_offset`, `size_bytes`, `eof` and `sha256` (digest of the returned chunk
bytes only); a file that changes mid-export fails, and a stale observation
lease or application revision is refused.

`device-control desktop app-data-write --socket <owner.sock> --request <request.json>`
applies one confirmed SQLite write or bounded migration below the declared
roots. The request carries the same `session`, `application_id`,
`application_revision` and `path`, plus `confirmed: true` and either `statement`
(one `INSERT`/`UPDATE`/`DELETE`/`REPLACE`) or `statements` (up to 64 atomic
DML/DDL migration entries), with optional `expected_changes` for a single
statement. Optional `max_snapshot_bytes` raises the default 32 MiB pre-write backup bound
up to 512 MiB; oversized images are refused before work starts. It requires a
control session's `act` authority; observation-only leases and unconfirmed
requests are refused. The helper creates a consistent pre-write backup at
`<path>.dc-backup-<suffix>` with SQLite's online `VACUUM INTO`, then applies the
statements in one immediate live transaction through its local SQLite engine,
verifying `expected_changes` and `PRAGMA integrity_check` before commit and
rolling back on failure. It does not copy the database to a temporary snapshot
or replace the live file. The response returns `path`, `backup_path`,
`rows_affected`, `bytes_written`, `snapshot_bytes`/`backup_bytes` and their
hashes for the pre-write backup, `written_sha256`, `snapshot_chunks`,
`snapshot_limit_bytes`, `write_authority` (`on-device`), `verified` and
`receipt`. Quiesce or close the application before writing because it may hold
stale in-memory state. Add `--stream` to call the owner/account `AppDataWriteStream`
server-streaming RPC and print one JSON event per line using the same envelope
as the device write stream: `{"event":"progress","stage":...}` with cumulative
`bytes_done`/`bytes_total` and per-chunk `chunks_done`, then one
`{"event":"result","response":{...}}` event, or `{"event":"error","code":...,
"message":...}` followed by a non-zero exit. Progress is diagnostic and
bounded; a slow consumer may miss intermediate events, while the result or
error is authoritative.

## Cross-references

- [`api-endpoints.md`](api-endpoints.md) — API endpoints these commands mirror
- [`configuration.md`](configuration.md) — env vars and config-file precedence
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — fixes for "API unreachable", auth, stale binary
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md#follow-an-action) — request path


## Native X11 keyboard actions

The private desktop owner CLI accepts keyboard actions through `desktop act
--socket <owner-socket> --request <request.json>`. Include the exact opened
`session`, a unique `commandId`, and the current observation's
`geometryRevision`. The action field can contain:

```json
{"key":{"kind":"KIND_PRESS","key":"Enter"}}
```

Kinds are `KIND_DOWN`, `KIND_UP`, and `KIND_PRESS`. Supported key names include
Backspace, Tab, Enter, Escape, Home, End, Insert, Delete, Space, ArrowLeft,
ArrowRight, ArrowUp, ArrowDown, PageUp, PageDown, F1–F12, ShiftLeft/Right,
ControlLeft/Right, AltLeft/Right, MetaLeft/Right, lowercase a–z, and digits 0–9.
Names resolve to unshifted keysyms in the current X server map; missing symbols
are refused. This action does not promise text insertion or Unicode conversion.
Use separate down/up actions for explicit shortcuts. The helper refuses to
acquire a key already held outside its ownership and refuses unmatched up
requests. Stop and lease maintenance release keys held by the helper, including
after the session locks. A press cannot consume an already-held modifier.

This backend has isolated Xvfb validation and physical X11 acceptance for a
letter press, duplicate-command suppression, and modifier release on Stop.
The fixture restored prior focus and left no held keys or active lease. Unicode
text input remains pending; the live Portal UI currently exposes pointer clicks
and observation only.


## Native X11 wheel actions

`desktop act` also accepts a `wheel` action with `displayId`, observed `x`/`y`,
`horizontalTicks`, and `verticalTicks`. Positive horizontal ticks scroll right;
positive vertical ticks scroll down. Each tick is one discrete detent. Both axes
must total between 1 and 20 absolute ticks. Use the exact opened session, unique
command ID, and current geometry revision as for pointer and keyboard actions.
The backend positions the pointer before scrolling, rejects stale geometry,
and emits bounded native press/release pairs. Partial or uncertain outcomes
must not be retried under a fresh command ID without observing the result.

All four directions have Xvfb event-level validation. Physical application
scrolling remains pending. Portal now offers explicit directional scroll buttons
at the image center during control sessions, with observation refresh after a
confirmed action and input suspension after an uncertain result.

## Benchmark commands

Studio `/benchmarks` is the live benchmark sandbox: choose declared benchmark suites or individual benchmarks, compose controller arms and early-stop budgets, or launch a declared optimization space (with optional advanced space JSON) through the same early-stop engine, start an experiment and watch trial/stop events over SSE. `benchmark list` reads the declared catalog (including `suites` and `optimization_spaces`); all twelve local playground fixtures (`reaction-time`, `aim-trainer`, `whack-a-mole`, `typing-test`, `chrome-dino`, `flappy-bird`, `pong`, `rhythm`, `2048`, `snake`, `tetris`, `minesweeper`) are available and unavailable entries keep their status and setup reason. `benchmark playground` prints the live local playground address (add `--open` to launch it). `benchmark local-vlm [status|start|stop]` manages the local CUDA `llama-server` used by the `openai` backend: start auto-discovers the installed Ollama CUDA runner/model blob (overridable with `--lib-dir`, `--model-blob`), preflights port and free GPU memory (`--min-free-mib`, default 4600), launches detached with the proven Jinja/reasoning-disabled flags, waits for health and persists pid/state/log; status rechecks health; stop terminates the process group and clears state. `benchmark run <benchmark>` starts one experiment and follows its SSE events by default; `--no-watch` returns the experiment id. `benchmark experiment` screens a benchmark × controller matrix with early stopping. Controllers use `kind` or `id=kind,key=value,...`; repeatable options include `--benchmark` and `--controller`. `scripted-browser` accepts `observation`, `input_mode`, `poll_ms` and optional `max_moves`; `ollama-browser` accepts `backend` (`ollama` default or `openai` for OpenAI-compatible local servers such as `llama-server`), `endpoint`, `model` (or `DEVICE_CONTROL_BENCHMARK_OLLAMA_MODEL`), `max_tokens`, `timeout_ms`, `temperature`, `prompt_style` (`direct` or `guided`), `history` (0–8 recent actions), `seed`, `max_moves` and `poll_ms` for the turn-based fixtures (`2048`, `minesweeper`); `benchmark run` accepts model tuning flags `--backend`, `--max-tokens` (8–4096), `--timeout-ms`, `--temperature` and `--thinking auto|true|false`, plus `--trial-timeout-ms` (100–600000) to override the benchmark protocol timeout for slow models; `graph-browser` runs a declared component graph for frame fixtures (`reaction-time`, `aim-trainer`, `whack-a-mole`: `observer.frame`, declarative `detector.color`, `detector.blob` or `detector.vlm`, optional `tracker.linear`, `policy.reactive` or `policy.tracker`, `executor.browser`; `typing-test`: `observer.frame`, `observer.ocr`, `policy.text`, `executor.browser`; `chrome-dino`, `flappy-bird`, `pong`: `observer.frame`, `detector.color`/`detector.blob`/`detector.gap`, dual `tracker.linear` chains, `policy.control` with range/directional/actuator-predicted control, `executor.browser`) and turn-based fixtures (`2048`, `minesweeper`: `observer.oracle`, `transformer.project`, `memory.recent`, `policy.heuristic`, `policy.ollama`, `router.rule`, `select.first`, `verifier.action`, `executor.browser`) and is selected by `benchmark run --graph <yaml|json>` with shared `--backend` (`ollama` or `openai`), `--model`, `--endpoint`, `--max-moves` and `--poll-ms` options (per-node config carries color regions/blob predicates, blob `select`, gap `after_x`/`skip`, tracker smoothing/horizon/staleness (repeated identical observations within `stale_ms` keep velocity and do not count as fresh samples), reactive/tracker click and cooldown, OCR ROI/language/psm/scale/timeout, VLM prompt/mode/coordinates/refine, text normalization/focus/max_chars, control axis/deadband/max_delta/trigger/actuator/keys/cooldown plus optional bounded `preview_bias` with a third `tracker.linear` preview input, `prompt_style`, memory `max`, router rules and predicates; per-node telemetry is recorded under `evidence.graph`); `external-command` accepts a configured catalog `adapter_command` or controller `command`, `args`, `working_dir`, `env`, `task_id`, `task_set` and `probe_timeout_ms`; the stdin request carries schema `vrooli.device-control.benchmark-adapter/v1` with operation `trial` or `describe`, trial output validates optional `schema`/`outcome`/`task_id`/`metric_name` plus token accounting, and `benchmark adapter-check <benchmark> [--command <path>] [--arg <value>]... [--working-dir <dir>] [--env key=value]... [--task-id <id>] [--task-set <id>] [--probe-timeout-ms <n>]` probes adapter readiness, task inventory and setup issues without spending a trial (non-zero exit when not ready). The bundled `adapters/reference_adapter.py` is a conformance fixture for the contract. Policy flags are `--min-trials`, `--max-trials`, `--round-trials`, `--patience`, `--eta`, `--max-failures`, `--max-total-trials`, `--max-wall-ms`, `--max-actions`, `--target` and `--seed`. `benchmark run`, `experiment` and `optimize` accept repeatable `--context key=value` declarations that scope stored evidence; `benchmark optimize (--space <file> | --preset <id>)` expands a JSON/YAML grid or seeded-random controller or graph-component search space into candidate arms (including catalog preset `flappy-control-topology` over deadband, bird-tracker horizon and flap cooldown on `flappy-bird`) and runs the same experiment early-stop policy; dimensions may set flat options or a nested `path` into `base.options` (dot-separated map keys and numeric/id-addressed array elements, e.g. `graph.nodes.route.config.rules.0.value`) so graph node config and guard values are searchable, and optional declarative `variants` apply structural graph operations (`add_node`, `remove_node`, `set_inputs`, `set_output`) to deep-copied graph documents before dimensions so added/removed/rewired node topologies are searchable; `--preset <id>` resolves a declared catalog `optimization_space` (including its target benchmarks) through `GET /api/v1/benchmarks`, `--benchmark` selects/overrides targets and CLI policy flags override file/preset policy. `benchmark traces [--experiment-id <id>] [--limit <n>]` lists recorded observation traces; `benchmark trace <id>` reads one bounded trace; `benchmark replay <trace-id> [--detector <id> ...] [--policy <id> ...] [--graph <yaml|json> ...] [--backend ollama|openai] [--model <model>] [--model-id <id>] [--endpoint <url>] [--prompt-style direct|guided] [--history <0-8>] [--temperature <0-2>] [--max-tokens <n>] [--timeout-ms <n>] [--seed <n>]]` scores declared perception detectors (`replay_detectors`), turn-based state policies (`replay_policies`: `heuristic-2048`, `deduction-minesweeper`, `heuristic-snake`, `heuristic-chrome-dino`, `heuristic-flappy-bird`, `heuristic-pong`, `heuristic-tetris`, `heuristic-rhythm`), declared agent graphs (`--graph` over recorded states with per-node telemetry and model options when the graph contains `policy.ollama`) or an optional Ollama model policy (state policies over recorded turn states, vision detectors over recorded frames) offline against the trace without a browser or device; `record_trace=true` is accepted by `scripted-browser` on `reaction-time`/`whack-a-mole` frame loops and by `scripted-browser` on all turn-based fixtures (`2048`, `minesweeper`, `snake`, `chrome-dino`, `flappy-bird`, `pong`, `tetris`, `rhythm`) and by `graph-browser`/`ollama-browser` on `2048`/`minesweeper`. `benchmark simulate --fixture <fixture> [--policy <id> ...] [--seeds 1,2,3 | --seed <n> --trials <n>] [--max-steps <n>] [--max-moves <n>] [--trace <state-trace-id>] [--actions '<json>'|@file]` runs closed-loop deterministic fixture models offline for declared replay policies (`simulators` in the catalog), one explicit action script or the recorded actions of a state trace (reporting state agreement, first divergence and model outcome); `benchmark simulations [--fixture <fixture>] [--limit <n>]` lists persisted simulations and `benchmark simulation <id>` reads one. The `simulated-policy` controller kind runs the same models without a managed browser: `benchmark run 2048 --controller simulated-policy [--policy heuristic-2048] [--max-moves 5] [--max-steps 500]`, or `benchmark experiment`/`optimize` with `--controller sim=simulated-policy,policy=heuristic-2048,max_moves=5,max_steps=500`. `benchmark route <benchmark>` selects the best measured configuration under hard constraints (`--max-wall-ms`, `--max-cost-micros`, `--max-inference-calls`, `--min-success-rate`, `--require-target`, `--allowed-kinds`, `--excluded-kinds`) and repeatable `--context key=value` scopes the evidence to experiments whose context contains every pair; it reports rejection evidence plus the metric/relative gap to the best measured configuration. `benchmark evaluate-router [--task-set <id> | --holdout key=value ... [--train key=value ...] [--strip-context-key <key> ...]] [--benchmark <id> ...] [--policy <kind> ...] [--request <yaml|json>]` evaluates declared router policies (`global`, `context-exact`, `context-nearest`, `context-tree`, `context-linucb`, `rules`, `oracle`; learned policies fit from training evidence, accept options such as `max_depth`/`min_samples` or `alpha`/`ridge`/`max_features` in `--request`, and report fitted `models`) on held-out `(benchmark, context)` tasks, excluding held-out experiments from training and reporting per-policy coverage, unrouted/uncovered/constraint-violation counts and mean/max metric and relative gaps against the best eligible held-out configuration; `benchmark router-evaluations [--task-set <id>] [--limit <n>]` lists persisted evaluations and `benchmark router-evaluation <id>` reads one. `benchmark route-policy <benchmark> [--policy global|context-exact|context-nearest|context-tree|context-linucb|rules] [--context key=value ...] [--task-set <id>] [--strip-context-key <key> ...] [--request <yaml|json>] [--max-wall-ms ...] [--max-cost-micros ...] [--max-inference-calls ...] [--min-success-rate ...] [--require-target] [--allowed-kinds ...] [--excluded-kinds ...]` applies a deployable router policy to a new task context using stored training evidence (with task-set train scoping/holdout exclusion when `--task-set` is set), returning the selected configuration, selection source, training evidence and optional fitted `model` for learned policies; `oracle` is refused and no eligible configuration returns `routed:false`. `benchmark route-decision <id>` reads one persisted runtime decision and `benchmark route-decisions [--benchmark <id>] [--policy <id>] [--limit <n>]` lists them newest first. `benchmark route-feedback --decision <id> --metric <value> [--failed] [--wall-ms <n>] [--actions <n>] [--cost-micros <n>] [--inference-calls <n>] [--input-tokens <n>] [--output-tokens <n>] [--note <text>] [--request <yaml|json>]` records a live outcome for a persisted decision, scoring reward/regret/gaps against the best known eligible configuration for its context/constraints, refitting learned router models with successful measured feedback, and saving a versioned model snapshot; `benchmark router-feedbacks [--benchmark <id>] [--policy <id>] [--task-set <id>] [--limit <n>]` lists outcomes, `benchmark router-feedback <id>` reads one, and `benchmark router-state [--benchmark <id>] [--policy <id>] [--task-set <id>] [--drift-window <1-50>]` summarizes adaptive stream state including mean/cumulative regret, optimal rate, latest model version/model and recent-vs-previous regret drift (`improving`, `degrading`, `stable`, `insufficient`). `benchmark route-run <decision-id> [--route-note <text>] [policy/trial flags] [--no-watch]` executes the single benchmark, controller and task context selected by a persisted decision through the ordinary experiment engine and auto-records D-102 feedback (`route_capture` on the experiment). `benchmark get <id>` reads the final result including the per-benchmark `pareto_frontier` and any `optimization` summary, `benchmark watch <id> [--after <sequence>]` follows a running experiment or replays a stored event ledger after a restart (unknown/newer rows close after terminal events), `benchmark compare <id> [--baseline <id>] [--tolerance-percent <0-100>]` compares a candidate against an explicit baseline or the most recent older matching experiment and reports per-arm metric/success/latency/cost deltas plus a regressed/improved/mixed verdict, `benchmark export <id> [--out <file>] [--include-traces]` writes a checksummed portable record with the event ledger, trace summaries/full traces and routing lineage, `benchmark import <file>` validates and transactionally restores such a record without overwriting existing experiment ids (conflicting shared lineage fails closed), and `benchmark cancel <id>` cancels a running experiment. `GET /api/v1/benchmarks` returns controller option schema metadata (`type`: string/integer/number/boolean/enum/json, optional `values`/`default` and `multiline`), which Studio uses to render schema-generated sandbox controls; raw options JSON remains available as an advanced fallback. The catalog also declares an available `architecture-resilience` suite (dynamic capability loss, interface disagreement, live steering latency, model switching, shared hardware pressure, human interference, delegation efficiency) that runs through the `architecture-harness` controller on a deterministic in-process harness built on the real `agentgraph` engine; `benchmark run <id> --controller architecture-harness` accepts `--observation-preference state|semantics`, `--staleness-policy check|ignore`, `--steering-policy live|cached`, `--takeover-policy yield|ignore`, `--delegation direct|semantic|skill|agent`, `--pressure-workers <n>`, `--tokens-per-round-trip <n>` and `--disable-fallback`. Live-session fault injection accepts `--transport live-session --device <id|serial|name>` plus `--batch-actions`, `--action-settle-ms` and `--inject-delay-ms` for all seven architecture scenarios; delegation accepts `--delegation direct|semantic|skill|agent`: real observation-provider capability loss (`--observation-preference`, `--disable-fallback`), observation-lag stale-provider detection (`--staleness-policy`), live steering, session runtime variant and gateway inference-profile switching (`local-only`/`local-first`/`cheap-first`/`quality-first`; provider/model selection remains gateway-owned), human takeover, shared hardware pressure and direct/semantic/skill/agent delegation (skill records a named workflow/turn; agent runs a bounded wait-graph agent run with terminal screen-state verification). The catalog also declares the live-session-only `planner-decision-quality` benchmark (in the `planner-quality` suite), whose 9 declared `architecture.cases` goals (Enter/Tab/Escape keys, timed and untimed waits, completion cases) are probed through the live gateway planner against the session world and scored on `goal_met`/`step_kind`/action/value semantics with per-case evidence; the planner schema enum/descriptions and examples are generated from the declared step kinds/operation routes. A declared `architecture.fixture` backs the `rich-browser-planner-quality` benchmark (in the `rich-browser-planner-quality` suite): the embedded rich semantic settings page is served at `/benchmarks/playground/fixture/rich-browser`, and an architecture-harness run with `--transport live-session` opens an isolated managed browser target, navigates it to the fixture, probes 10 rich-browser goal cases (native selectable workspace option, semantic targets, text entry, key, waits, completion) and retires the target automatically (no `--device` required for fixture-backed benchmarks). Planner prompts use bounded structured `available_controls`, deterministic `visible_text` and a semantics summary; imperative action goals cannot report `goal_met` before an action is performed unless the goal explicitly asks for a report/no-action completion. The catalog also declares the live-session-only `session-action-throughput` benchmark (in the `live-session-throughput` suite) for real coordinate-free session action throughput: `--transport live-session --device <id|serial|name>` with `--action-kind wait|key|text|semantic-target`, `--action-target <value>` and `--action-settle-ms <n>`; it runs one wait setup probe, one warmup action and a measured 32-action batch, reporting actions/s plus fixed and incremental latency. Trial evidence states `surface=in-process` or `surface=live-session`/`engine=control-agent-session`; delegation tokens are explicitly modeled from counted parent round trips, and live model-switching evidence labels its target as the session runtime variant plus gateway inference-profile switch (`profile_switched`, from/to profiles) and requires one live gateway planner probe under the switched profile (`planner_verified`, `planner_profile`, `planner_provider`, `planner_model`, `planner_privacy_class`, `planner_cost_micros`); AI Gateway still owns concrete provider/model selection and privacy/consent/spend enforcement. When the preferred observation channel is unavailable, live model-switching uses the declared fallback and reports `observation_fallbacks`; `disable_fallback` remains strict.

## Agent session commands

For work on the local operator’s desktop, start here.

```bash
device-control device discover --scope desktop --json
device-control agent-session create host-desktop --modality state --json
# Set SESSION to the returned session ID.
device-control agent-session observe "$SESSION" --modality screenshot --inline-image --json
device-control agent-session cancel "$SESSION" --json
```

Only eligible Web Console runs use `agent attach host-desktop` to request a
[reviewed desktop turn](../guides/portal-desktop-owner.md). Its `control_id`
belongs to `agent frame`, `agent tap`, `agent key` and `agent release`.
Keep the same caller identity and respect any refusal.

`skill` queries the declared coordinate-free skill catalog: `skill list` returns every declared skill (`settle`, `launch-app`, `focus-app`, `open-settings`, `select-control`, `type-into-control`, `send-key`, `assert-foreground`, `assert-control-text`) with typed parameters and step templates, and `skill get <id>` reads one. `agent-session plan <id> [--goal <text>]` performs one non-actuating gateway planner call under the session runtime profile against the live session world (goal, state, semantics when declared, executable step kinds, pending steering; coordinate tap excluded without a frame) and returns the validated plan plus profile/provider/model/privacy/usage/cost evidence without changing revision or history. The planner's structured JSON schema is derived from the declared step kinds (`step_kind` enum and field descriptions in decision order) and includes bounded route-derived contract examples; planner prompts carry structured `available_controls` plus a deterministic semantics summary instead of raw semantic element trees, while strict typed validation remains the final boundary. A successful gateway response that fails typed plan decode/validation is retried once with a bounded correction turn; evidence reports `planner_attempts`, `validation_errors` and aggregated calls/tokens/cost/latency, and a failed probe includes that partial probe evidence with the error response. `agent-session` exposes persistent interactive control channels: `list`, `create <device>` (`--goal`, repeatable `--context key=value`, `--modality`/`--modalities`; an open managed browser target is addressed as `browser:<target-uuid>` from `/api/v1/surfaces`; its observations include frame/state/semantics and semantic-target actions activate accessibility refs; `host-desktop` uses the local signed desktop helper for the local operator without an approval prompt; an approved signed desktop turn remains fallback for Agent Manager runs), `get <id>`, `observe <id>` (optional replacement modalities; `--package` for logs, `--cdp` for console/network, `--inline-image` and `--image-timeout-ms` for screenshot), `follow <id>` (stream the selected live modalities; `--modality`/`--modalities` optionally replaces the selection, `--interval-ms` 250–60000, `--package`/`--cdp` for argument-bearing channels; selection changes from `observe`/`configure` switch the live source without reconnecting and emit a `selection` event), `act <id>` (`--action '<json object>'` repeatable in order or `--actions '<json array>'`, `--expected-revision` defaulting to the current snapshot), `run <id>` (`--expected-revision`, `--skill-available`, `--dry-run`, `--confirmed`, planning/observation flags and terminal assertions), `pause`/`resume`/`cancel`/`take-over`/`release`, `steer <id> --instruction ... [--replace-goal]`, `configure <id> [--goal] [--context] [--modality]`, `runtime <id> --variant <name> [--observation-preference semantic-first|image-first|semantic-only|image-only] [--planning-mode automatic|direct|decide_accurate_controller] [--expected-revision N]` (switch a live session runtime variant at the current revision while retaining goal, context, steering and history; missing/stale revisions fail 400/409; also `POST /api/v1/agent-sessions/{id}/runtime`), `events <id> [--after N]`, `skills <id>` (project the declared skill catalog against the session device with `applicable` and exact `gaps`), and `skill <id> <skill> [--arg key=value ...] [--args <json>] [--expected-revision N]` (resolve typed arguments, refuse inapplicable skills before actuation, and execute one catalog skill as a session turn using the ordinary flow owner). Action batches are coordinate-free (pointer gestures are refused), require the revision they were planned against (a mismatch returns 409 `agent_session_stale`), run under one lease through the flow owner, and return per-action outcomes plus the updated session; locally hosted batches execute the valid prefix as one flow run while still stopping before any action after pause, steering or cancellation; remote-hosted batches do the same under a configured reachable `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL` (token-authenticated per-step callback to `/api/v1/agent-sessions/{id}/batch-hooks`) and otherwise retain bounded per-action dispatch. `run` delegates the session goal to a bounded background agent run that waits through pause, interrupts on takeover/cancel, consumes steering between iterations and records run summaries/events; with `--expect-selected` a live browser fixture option (`role=option`/`aria-selected`) yields independent `goal_verified=true` completion, and `--expect-text` yields independent completion from an exact visible semantic outcome line after multi-step workflows. Sessions persist across API restarts as `suspended` with automation off and resume explicitly; observation projection is available for state, semantics, logs, property, console, network and screenshot, with honest gaps otherwise.

```bash
device-control agent-session create browser:<target-uuid> --goal "Activate the visible button" --modality state --modality semantics
# local operator host-desktop uses the signed desktop helper directly
# device-control agent-session create host-desktop --goal "Send a safe navigation key"
device-control agent-session observe <id> --modality semantics
device-control agent-session observe <id> --modality logs --package com.example.app
device-control agent-session follow <id> --modality semantics --interval-ms 500
# in another terminal, switch the live selection without reconnecting
device-control agent-session observe <id> --modality state
device-control agent-session act <id> --action '{"kind":"semantic-target","target":"Settings"}' --action '{"kind":"wait"}'
device-control agent-session run <id> --skill-available --planning-mode automatic --inference-profile local-first
device-control agent-session runtime <id> --variant alternate --inference-profile local-first
device-control agent-session plan <id> [--goal "Wait for the screen to settle"]   # non-actuating plan against the live session world under the selected profile
device-control agent-session steer <id> --instruction "Also verify the change persists"
device-control agent-session take-over <id>
device-control agent-session release <id>
```

```bash
device-control benchmark list --family playground --status available
device-control benchmark playground --open
device-control benchmark run reaction-time --controller scripted-browser --observation frame --no-watch
device-control benchmark experiment --benchmark reaction-time --benchmark typing-test \
  --controller frame=scripted-browser,observation=frame \
  --controller oracle=scripted-browser,observation=oracle \
  --controller typed=scripted-browser,input_mode=text --controller keys=scripted-browser,input_mode=keys \
  --min-trials 1 --max-trials 5 --patience 1 --eta 2
device-control benchmark optimize --space reaction-search.yaml --benchmark 2048 --eta 2
device-control benchmark run 2048 --graph cascade-2048.yaml --model mistral-nemo:12b-instruct-q4km --context platform=linux --max-moves 12 --no-watch
device-control benchmark route reaction-time --max-wall-ms 2000 --min-success-rate 0.8 --require-target --context platform=linux --context app=chromium
device-control benchmark evaluate-router --task-set simulated-context-holdout-v1 --benchmark 2048
device-control benchmark router-evaluations --task-set simulated-context-holdout-v1
device-control benchmark route-policy 2048 --task-set simulated-context-holdout-v1 --policy context-nearest --context platform=linux --context app=chromium
device-control benchmark route-run <decision-id> --max-trials 1 --seed 7 --route-note "live benchmark"
device-control benchmark route-feedback --decision <decision-id> --metric 128 --actions 5 --note "live outcome"
device-control benchmark router-state --benchmark 2048 --policy context-linucb --drift-window 5
```

Live executions can bind a route decision and capture their outcome automatically: `device-control flow run --file <flow> --device <id> --route-decision <decision-id> [--route-metric <value>] [--route-note <text>]` sends `route: {decision_id, metric?, note?}` and returns `route_capture`; `device-control agent-session run <id> --skill-available [--route-decision ...] [--route-metric ...] [--route-note ...]` binds one delegated run, retains `route_decision_id`/`route_capture` on its run summary, and emits a `route_capture` event. Unknown or unrouted decisions fail before execution; preview flows and dry runs are refused; capture failures are reported without masking the device result.
