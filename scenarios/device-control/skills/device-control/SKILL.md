---
name: "device-control"
description: "Browse or test a local scenario, access a shared Chrome tab, start an isolated Android emulator, control an authorized desktop, TV or phone, inspect app state, capture media or replay a device flow."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["tools"]
  tags: ["browser", "chrome", "agent", "tv", "turn-on-tv", "press-home", "home-screen", "google-tv", "android", "desktop", "emulator", "phone", "screenshot", "screen-recording", "open-app", "wake-tv", "test-on-device", "adb", "volume"]
  icon: "play"
  status: "active"
  revision: 82
  createdAt: "2026-09-04T00:00:00Z"
  updatedAt: "2026-12-21T00:00:00Z"
  requires:
    scenarios: ["device-control", "program-runtime", "vrooli-memory"]
    commands: ["device-control", "program-runtime", "vrooli-memory", "ajv"]
  learning:
    scope: "device-control-usage"
    capture: "every attempt"
  origin:
    kind: "authored"
---
## Tools focus: Device Control

Start with the surface the user intends. An ordinary signed Agent Manager
run can use a fresh browser or isolated Android guest without scanning
hardware or asking the operator to pair a device. Existing tabs, authenticated
profiles and physical targets require their own authorization.

For website research or a local scenario, run
`device-control browser capabilities --json` and read
`prompt-manager skill read browser-agent-access`. That skill covers
element references, personal Chrome sharing, handoff and browser harnesses.
For a website verification report, read `prompt-manager skill read verify-website`.

For physical devices, resolve the durable ID before acting. Inventory order,
a remembered IP or a matching model alone cannot identify the target.
See [capabilities](../../docs/reference/capabilities.md) for unfamiliar
modalities and `device-control-improve` for capability repairs.

### Isolated Android testing

When a clean Android environment fits the request, run
`device-control agent emulator --json` under the current Agent Manager
identity. This creates a fresh guest or recovers the same run’s active
guest. No operator device selection or Connect prompt is involved.
Use the returned `id` and `control_id` with `device-control agent frame`,
`tap`, `swipe` or `key`. Read
`path:scenarios/device-control/docs/reference/cli-commands.md` for exact
arguments. End the guest with `device-control agent release`.

If the operator supplies the exact ID of a temporary guest they created
in Devices, `device-control agent attach "$target" --json` requests one
turn. A pending request conveys no access. Ask the operator to match
the run in Live, take control and use Review request. After approval,
attach again for the active control ID. On release the guest remains
available to the operator. Never approve your own turn on an operator's
device.

If the request needs a personal phone or existing profile, have the
operator share the exact target in Web Console. Attach with
`device-control agent attach "$target" --json` and use that turn’s control
ID. Leave credentials, consent and sensitive account decisions to the
operator. If the operator takes control, wait for them to return it and
attach again. An existing personal target must never substitute for an
unavailable clean guest.

### One reviewed Linux desktop turn

Use a personal screen only when the operator requests it. For isolated
scenario testing use a fresh browser or guest. An eligible Web Console run
can request `device-control agent attach host-desktop --json`. Show the
operator your run ID, then wait for them to verify it in Studio and approve
on that computer. Never answer that prompt yourself.

Attach again after approval. Follow the short turn in
`path:scenarios/device-control/docs/guides/portal-desktop-owner.md`.
Each click or navigation key needs a fresh local frame. Keep images local
and release the turn before credentials, consent or sensitive decisions.
A takeover ends the assignment. Never replay an uncertain action.
To see which apps are running on a desktop and where their window is, use
`device-control desktop applications --socket <owner.sock> --request <request.json>`
with the desktop `session`; the catalog is ordered focused-first and reports
`focused`/`minimized`, window `bounds` and any declared `data_dirs` only when
the backend can establish them (absent means unknown). To discover databases
and files inside those declared locations without returning file contents, use
`device-control desktop app-data --socket <owner.sock> --request <request.json>`
with the same `session`, `application_id`, `application_revision`, an optional
root-relative `path` and `limit`; the bounded listing marks SQLite-header files
and is read-only under the same observation lease. To read at most a bounded
prefix of one regular file (default 64 KiB, max 256 KiB), use
`device-control desktop app-data-read` with the same session/application handles,
a clean relative `path` and optional `max_bytes`; directories and paths escaping
the declared root are refused and the response returns base64 `data` with
`truncated`. To query a discovered SQLite database without shelling out, use
`device-control desktop app-data-query` with the same handles plus `query` and
optional `max_rows`/`max_bytes`; only one read-only `SELECT`/`WITH` statement is
accepted, rows come back as columns plus scalar arrays and the result reports
`query_authority: "on-device"` from the helper's own SQLite engine. For files larger than the inline prefix or snapshot bounds, use
`device-control device app-data-export` (or `desktop app-data-export`) with
`path`, optional `offset` and `max_bytes`; each response carries
`next_offset`, `size_bytes`, `eof` and a per-chunk `sha256`, and offsets above
32 MiB are supported. Android SQLite queries run on the device through the same
pinned helper as writes, so large databases query at default bounds without a
host snapshot; the result reports `query_authority: "on-device"` and bounded
`columns`/`rows`/`truncated` only. To change one discovered
SQLite database safely, quiesce or close the application, then use
`device-control desktop app-data-write` with the same handles, `path`,
`confirmed: true` and either one `statement` (`INSERT`/`UPDATE`/`DELETE`/
`REPLACE`) or a bounded `statements` migration list (up to 64 atomic DML/DDL
entries); it requires a control session with `act` authority, creates a
consistent pre-write backup with SQLite `VACUUM INTO` (default cap 32 MiB,
optional `max_snapshot_bytes` up to 512 MiB), applies the change in one live
transaction through the helper's SQLite engine, checks integrity before commit
and returns `write_authority: "on-device"`, `backup_path`, content hashes,
chunk count and a receipt (add `--stream` for bounded JSON-line progress events
and the terminal result or error). Observation-only leases and unconfirmed
requests are refused.

### Find a physical device

`device-control device list --all --json` reads inventory without scanning.
If the operator wants to find or enroll hardware, choose the narrowest
discovery scope. Discovery does not grant an agent control.

| Owner intent | Next step |
|---|---|
| Browse nearby TVs and Cast receivers without enrollment | `device-control device discover --scope nearby --json` **[S1]** |
| Save the chosen receiver | `device-control device discover --scope google-tv --device-id <exact-service-id> --json` **[S1]** |
| Refresh Android and retry enrolled wireless routes | `device-control device discover --scope android --json` **[S1]** |
| Connect another supported device | Use the [connection guide](../../docs/guides/connecting-a-device.md) for the exact platform, prerequisites and consent. **[S1]** |

### Physical test access

Before asking Connect or Defer, read
`path:scenarios/device-control/.vrooli/device-test-access-policy.json` and
validate it with
`ajv validate -s scenarios/device-control/.vrooli/schemas/device-test-access-policy.schema.json -d scenarios/device-control/.vrooli/device-test-access-policy.json`.
Match only the exact stable `id` from current Device Control inventory.
Use the policy table below; a missing file, invalid JSON/schema, unavailable
validator, or missing device entry requires an explicit Connect/Defer answer.

| Policy | Availability question | Scope |
|---|---|---|
| `required` | Ask before physical tests. Defer means do independent work. | No test access until Connect. |
| `skip_for_reversible_tests` | Do not ask again for that device. | Only the listed reversible tests; still run live connect, identity, health, capability, and lease checks. |

The current policy skips the repeated question for Moto G7
`android-6affcac615a281a2` for read-only inspection and reversible UI testing.
All unlisted devices require an explicit answer. Pairing or OS consent,
destructive changes, and high-load tests always need separate authorization.
A Connect answer or test-purpose label never grants those actions.

### One call for the common asks

Run these first; each wakes the screen when needed, verifies its own result, and on
failure prints the exact next command. Device is an id or a unique name from
`device-control device list` (one short row per device, with the verbs it supports).

| The user wants | One call |
|---|---|
| Understand a device: what it can do, what you can observe, and what's missing | `device-control device surface "<name>" --json` (add `--state` for a live read) **[S1]** |
| A screenshot of the TV, Google TV, phone or tablet (add `--home` for the home screen) | `device-control device screenshot "<name>" [--home] --json` prints the saved PNG path **[S1]** |
| A short screen recording | `device-control device record "<name>" --seconds 8 --json` prints the saved MP4 path **[S1]** |
| Install an APK on the phone, open it and screenshot it (test my app) | `device-control device install "<phone>" --apk /abs/app.apk --open --screenshot --json`, or `program-runtime library run device-control.check-app` **[S1]** |
| Open Netflix, YouTube, Settings or any app | `device-control device open "<name>" --app netflix --json` verifies the app reached the foreground **[S1]** |
| Tap one control by its label or id, without coordinates | `device-control device tap "<name>" --text "Sign in" --json` (or `--resource-id`, `--description`; exactly one) **[S1]** |
| Wake the screen or go Home | `device-control device screen "<name>" --operation ready [--home] --json` **[S1]** |
| What is on the device now | `device-control device state "<name>" --json`, or `semantics` for controls and labels **[S1]** |
| What I can observe on a device, and how | `device-control device observations "<name>" --json` projects every modality against the device's transports with the exact acquisition, live channel and requirement **[S1]** |
| Watch a device change live | `device-control device follow "<name>" --modality state --modality semantics` streams state changes and the accessibility tree until interrupted; add `--modality logs --package <pkg>` for an application log, `--modality property` for a TV/receiver's application, volume and power, or `--modality console --modality network [--cdp <loopback-ws-url>]` for a debug-enabled WebView's or local desktop browser's console and requests; for a managed browser session or consented selected tab use `device-control browser events --session <id> --modality console --modality network` **[S1]** |
| Which apps are installed, and where each keeps its data | `device-control device applications "<name>" --json` lists installed apps with their data-directory paths, foreground app first; `device app-data` / `app-data-file` then list bounded metadata or read a bounded file below an Android app's declared data directory through `run-as`, and `device app-data-query` runs one bounded read-only SQL query against a SQLite database there on the device through the pinned helper (no host snapshot; `query_authority: "on-device"`) **[S1]** |
| Change one app SQLite database safely | Stop the app first, hold a control lease, then run `device-control device app-data-write <id> --package <pkg> --path databases/app.db --statement "UPDATE ..." --lease <token> --actor <actor> --confirmed [--expect-changes N] [--max-snapshot-bytes N] --json` (repeat `--statement` for an atomic DDL/DML migration; `--expect-changes` is single-statement only; add `--stream` to follow stage progress events and the final result or error). On Android it stages a pinned source-built SQLite helper inside the app sandbox and runs the transaction as the app UID on the device, keeping a pre-write backup in app data, verifying integrity before commit and returning `write_authority: "on-device"`, `backup_path`, `rows_affected`, device-side hashes and an audit receipt; the `max_snapshot_bytes` bound (default 32 MiB, optional up to 512 MiB) guards the pre-write image before work starts. For a desktop app use `desktop app-data-write`; the helper creates a consistent backup with SQLite `VACUUM INTO` and applies one live transaction, also returning `write_authority: "on-device"`. Observation-only leases and unconfirmed writes are refused. **[S1]** |
| Whether a goal has a free, deterministic route before spending inference | `device-control device plan "<name>" --goal "open package:com.example.app" --json` **[S1]** |
| Get a goal done without spending inference when a deterministic route exists | `device-control device run "<name>" --goal "press down" --json` executes the route in one call; `--dry-run` resolves it without actuating, and a goal with no deterministic route is reported instead of guessed **[S1]** |
| Which devices exist and what each can do | `device-control device list --json` (`--all` adds unreachable rows) **[S1]** |
| A saved screenshot or recording again | `device-control device evidence <evidence-id> [--out file]` **[S1]** |

Test an Android app on a phone: the `install` row above does install, verify, open and screenshot in one call. Permissions go through `device app` or a flow.

If a call ends in `capability_gap`, run the command in its `next_actions`. A TV known only
over Cast has no frame; the usual step is `device relations`, then
`device relation-confirm <candidate>` to fold its ADB endpoint in as another transport of
the same TV, or `device onboard-network --endpoint <tv-ip>:5555 --attach-to <tv-id>` when
no ADB identity exists yet (the TV needs Developer options, Network debugging, and the first
connection needs an "Allow USB debugging" tap on the TV).

### Choose one operation

Read rows in order; the first matching row is the next step.

| Situation | One step |
|---|---|
| Unfamiliar device, or the first turn on a target | Run `device-control device surface <exact-id-or-unique-name> --json` to read its executable flow steps, observation modalities, live follow commands, every gap with its fix, the last measured `capture_profile` when a transport has captured live video, and the `guidance`/`references` for the transports present in one request; read only the guide for the transport you choose instead of scanning every command here. Add `--state` for a bounded live state read. **[S1]** |
| Query a device's whole capability plane from a program | Run `program-runtime library run device-control.capabilities --input device=<exact-id-or-unique-name> [--input state=true]`. It reads the same surface (the `DeviceService.SurfaceDevice` binding) as a bounded envelope: per-transport status, executable steps, available observation modalities, gap count, the live CDP endpoint when a WebView is attached, and the exact next actions. Use it to self-orient before planning or acting. **[S3]** |
| Enumerate every step kind or observation modality from a program | `StrategyService.ListOperations` and `StrategyService.ListObservations` (the `device-control/substrate/steps` and `device-control/strategy/observations` bindings) return the two declared catalogs — each step's gating capability, route, risk class and agent eligibility; each modality's gating capability, shape, whether it is live, and its exact requirement. Use them to reason about the vocabulary without a device. **[S1]** |
| Tell whether this machine can run a transport's host component and run its declared fix | `StrategyService.ListComponents` (the `device-control/strategy/components` binding) reports each host component's resolved path, source, platform artifact, installability, health and guided actions; `StrategyService.ListActions` (`device-control/strategy/actions`) returns the shared ActionSpec catalog; `StrategyService.RunComponentAction` (`device-control/strategy/component-action`) runs verify/install/update/repair and returns `guided` instructions rather than downloading an unpinned artifact. The CLI equivalents are `device-control strategy components --verify`, `strategy actions` and `strategy component-action <component> <action>`. **[S1]** |
| Operation or inputs are unknown | Read `device-control <group> help`. **[S1]** |
| Wake, sleep, or prepare one device | Run `device-control device screen <exact-id-or-unique-name> --operation wake|sleep|ready --actor <actor> --json`. Ready requires a verified unlocked state; supply `--auth-profile <id>` when needed. It does not navigate home. **[S1]** |
| Capture a screenshot, short recording, or app logs | Run `device-control device capture <exact-id-or-unique-name> --kind screenshot|recording|logs --actor <actor> --json`; recordings accept `--seconds` from 1 to 30 and logs require `--package`. Add `--require-audio` only when playback audio is needed. Android then requires on-device consent for each session and fails if the result has no verifiable audio track; the default recording is video-only and does not prompt. Inspect the disposition and evidence method. Screenshots and recordings preserve the full frame and are not content-classified by default. **[S1]** |
| Inspect controls and labels without a screenshot | Run `device-control device semantics <exact-id-or-unique-name> --json`. Check availability and `truncated`; editable content is omitted, but other labels may be private. **[S1]** |
| Select a way to observe a target | Run `device-control device observations <exact-id-or-unique-name> --json` for the per-transport projection, or `device-control strategy observations` for the catalog. Each modality names its gating capability, state class, snapshot/stream shape, whether a live channel exists, and the exact verb or endpoint that acquires it; an unavailable modality carries the capability's own reason and next action. Prefer a declared modality over a screenshot. **[S1]** |
| See a WebView or browser's console and network live | Attach a debug-enabled Android WebView (`device-control device webview attach ...`) and follow `device-control device follow <id> --modality console --modality network`; on the local desktop, a running Chrome/Chromium/Edge/Brave browser started with remote debugging is discovered automatically from its loopback `DevToolsActivePort` or process flags; for a managed browser session or consented selected tab use `device-control browser events --session <id> --modality console --modality network` (the driver or the Vrooli Chrome extension 1.9+ attaches its own read-only CDP session and never exposes raw CDP; a selected tab's lease, view permission, URL scope, consent, private-content guard and human takeover are rechecked); or pass an explicit loopback endpoint with `--cdp <ws-url-or-http-origin>`. The stream reads CDP read-only (no evaluate, no navigation): console, exceptions and the browser log arrive on `console`, requests, responses and load failures on `network`. A non-loopback endpoint is refused and remote devices never inherit a local browser session. **[S1]** |
| Need the installed-app inventory or an app's storage location | Run `device-control device applications <exact-id-or-unique-name> --json`; the foreground package sorts first and platform apps last. Each app reports its code path and its standard data directory, and the read never touches private application data. **[S1]** |
| See which app storage locations are declared (and whether the operator overlay loaded) | Run `device-control strategy storage-catalog --json` (`GET /api/v1/app-storage/catalog`): it returns the merged catalog, source, overlay path and reload generation, and fails closed with the reason when an overlay is invalid. **[S1]** |
| Activate one known control without coordinates | Run `device-control device tap <exact-id-or-unique-name> --text\|--resource-id\|--description "<selector>" --json`. Exactly one selector; resolves the live accessibility tree first, then a verified visual match. It acquires and releases its own lease unless `--lease` is supplied, and exits non-zero unless the run passed. Prefer this over `actuate` coordinates or `do-task` for a single known control. **[S1]** |
| Device is not paired/onboarded | Run `device-control device connect` for its kind and follow the first unavailable rung. **[S1]** |
| Need one device task with identity resolution and outcome capture | Run `device-control.do-task` with device, context_key, actor, and a selected flow/revision or candidate. **[S4]** |
| Choose the cheapest route for a goal before inference | Run `device-control device plan <exact-id-or-unique-name> --goal "<goal>" --json`. It reports the first deterministic route the agent would take (a typed direct launch/key/settings route, or a declared media/key step), a `free` cost, and the `tokens` fallback; when nothing matches it names the observation needed and, with `--probe`, attempts one bounded semantic-label read. The bounded agent takes the same route in the same order — a typed direct route, then a declared media/key step — before observing or inferring, so the plan and the agent cannot diverge. Prefer a deterministic route over `do-task`. **[S1]** |
| Perform a goal on its cheapest route without spending inference | Run `device-control device run <exact-id-or-unique-name> --goal "<goal>" --json`. It resolves the same plan and, when a deterministic route exists, executes it as one step through the flow owner (lease, readback, honest verification) — no inference. `--dry-run` resolves and validates the route without actuating. When no deterministic route exists it reports the observation it needs and exits non-zero rather than guessing; use `device-control.do-task` only then. **[S1]** |
| Do a goal cheaply from a program, before reaching for inference | Run `program-runtime library run device-control.run-goal --input device=<exact-id-or-unique-name> --input actor=<actor> --input goal="<goal>"`. It reads the plan (a free, lease-free read), executes the deterministic route through the flow owner, and reports `needs_observation` with `status=unavailable` when no free route exists — it never spends inference. Its bindings `device-control/device/plan` (read) and `device-control/device/run` (write) are the program form of `device plan`/`device run`. Use it before `device-control.do-task`. **[S3]** |
| One task must act in both a browser and a device | Use `program-runtime.cross-surface-task` with the current browser session and its independent assertion, exact `device_id`, actor, device goal, terminal assertion and explicit `device_dry_run`. The browser runs even in device dry-run mode. Device access requires verified browser success and its own Agent Manager grant. Respect the selected inference policy and spend limit. **[S4]** |
| Need a volume change on a device | Run `program-runtime library run device-control.volume --input device=<logical-id-or-unique-name> --input actor=<actor> --input goal='turn down by 50 percent' --input confirm=true`. The service resolves the selected device's declared volume operations, owns the lease, one recovery retry, and honest verification. `confirm=true` is required for this governed write and is never sent to the device. **[S3]** |
| Need the intended device and reusable task flows | Run `device-control.prepare-task` with exact device ID or unique name and context_key. **[S3]** |
| Multiple devices match | Ask the operator to identify the target; never select the first row. **[S0]** |
| Have an authorized saved flow and exact revision | Run `device-control.replay-flow` with device_id, context_key, flow_id, version and actor. **[S3]** |
| Need to inspect a candidate before reuse | Run `device-control flow get` with id and version. Verify its goal, device, context, preconditions and assertions. **[S1]** |
| Have a new typed flow with an outcome assertion | Run `device-control.author-flow` with flow, device_id, context_key and actor. **[S3]** |
| Have a repair candidate for a failed saved flow | Run `device-control.author-flow` with the same inputs plus flow_id and expected_version. **[S3]** |
| No reusable flow exists and bounded AI control is appropriate | If the operator gives one independent terminal assertion, run `device-control.do-task` with `goal`, exact `device`, `actor`, and exactly one of `expect_selected`, `expect_foreground_package`, or `expect_screen_state`. This governed path defaults to local inference and limits runs to 8 iterations and 90 seconds; lower `max_iterations` or `max_duration_ms` for a task. Set `observation_preference` to `semantic-first` (default, image fallback), `image-first` (semantic fallback), `semantic-only`, or `image-only` when the task calls for a specific observation route. Set `planning_mode` to `automatic`, `direct`, or `decide_accurate_controller` to select a supported route; the last option requires the local `decide.accurate` controller. For direct remote `device-control agent start`, the operator must select the source and supply `VROOLI_AI_AUTH_TOKEN` plus its matching `VROOLI_AI_CONSENT_GRANT`. Direct `own-key` uses the configured Gateway provider key; per-user connected accounts are resolved only on an admitted Agent Manager run. Agent Manager run-bound calls use the approved source, provider account, role, and spend policy plus Program Runtime operation proof; do not pass bearer tokens or consent receipts as program inputs. Vrooli-credit calls require Device Control's LPBS caller principal; run-bound credit calls additionally require Gateway's LPBS assertion issuer. Those declarations are present but credentials are not confirmed issued, and neither route has live qualification. **[S1]** |
| Successful agent exploration should become reusable | Promotion requires independently verified goal completion and a terminal outcome assertion. If unavailable, author and validate a flow with an explicit assertion; do not treat the model's success claim as proof. **[S1]** |
| Need the promoted candidate definition | Run `device-control flow export <run-id>`. Export alone does not save or validate a reusable library revision. **[S1]** |
| Need one live state snapshot | Run `device-control device state <id>`. **[S1]** |
| Need to wait for live state changes | Run `device-control device watch <id>`; it prints changes until interrupted, so do not poll `device list` or `device state` in a loop. **[S1]** |
| Need to follow several observation modalities live | Run `device-control device follow <id> --modality state --modality semantics --interval-ms 500`. It streams events labelled by `modality` and `kind` (`snapshot`, `change`, `gap`, `health`); `semantics` polls the accessibility tree, `state` forwards the state stream, `logs` polls a bounded application log when `--package <pkg>` is supplied, `property` polls every property a TV/receiver declares (application, volume, power), and a selected-but-unavailable modality arrives as a `gap` event with the capability's own reason rather than silence. It takes no lease. **[S1]** |
| Saved wireless endpoint is stale | Run `device-control device reconnect <id>`; it verifies hardware identity. **[S1]** |
| Need to stop a leased operation | Run `device-control session kill <id>`. **[S1]** |

Select capabilities per device/transport. Android TV Remote can supply directional
and media input without a frame; never retry screenshot requests on a screenless
transport. Use typed state where available. Use semantic targeting first, visual
anchors next. When semantic state is absent or truncated, the agent can use a
bounded fresh screenshot for visual planning if the display is known awake and
unlocked. The `device-control.visual-plan` role is local-only by default; remote
inference requires an explicit source, caller credential, and consent grant.
Visual targets are resolved against a fresh frame by Device Control before any
lease-bound action. Screenless, sleeping, and locked displays do not use this
fallback, and real-device qualification remains an open evidence requirement.
A fast command acknowledgement does not prove the requested screen or media state.
Agent run evidence reports elapsed duration, planner calls, executed action
attempts/completions, and Gateway provider/model usage when available. Compare
token and USD micro-cost fields with their provenance; absent usage is unknown,
not zero. These measures support comparisons but do not establish task success
without an independent terminal assertion.

For volume, `by 50 percent` means a relative reduction
(`fraction_of_current=-0.5`), while `set to 50%` means an absolute normalized
setpoint (`0.5`). Android TV Remote accepts relative volume keys, not numeric
absolute values. When its live state identifies an ARC/eARC amplifier route, the
planner uses a writable Cast `MASTER` setter and verifies the resulting Remote
readback; directional Remote keys are retained as the plain-speaker fallback.
Same-host transport candidates are diagnostic evidence until confirmed with
`device relation-confirm`; a confirmed merge retains both transport profiles
across restart and makes the ADB route reusable by screenshot, record and open.

A context_key names the task, app/profile and relevant versions. Reuse that key
across attempts under comparable conditions; change it when assumptions change.
The library retains immutable revisions across service restarts. Repairs preserve
assertions, authentication, redaction and transport policy and reject stale versions.
A terminal outcome assertion is required for promotion. Retain unsupported or
unavailable observation as an explicit verification gap.

### In-use settings

| Symptom | Allowed move | Record |
|---|---|---|
| A saved flow matches the current task/context | Supply its exact ID/revision | Reuse, result, and measured effort |
| A device needs wireless reconnect | Use the owner reconnect command | Verified device identity and result |
| Transport cannot observe frames | Use its typed state capabilities or select an authorized frame-bearing transport | Actual evidence scope |
| Device is locked | Use declared authentication profiles and the auth unlock operation | Profile reference and verified unlock outcome |
| AI loop reaches a bound | Retain its run and choose a narrower next attempt | Failure fingerprint; no silent budget increase |

For property-capable adapters, use a terminal `property-assert` step with
`arguments: {"name":"volume","equals":20}` for an exact observed state check.
It reads through the device adapter and needs no screenshot; an unsupported
property remains a capability gap. Choose the expected value from the task.

### Verification and authority

Programs call the scenario's lease-owned execution. Never drive raw ADB or remote
control protocols, manufacture a lease, expose renderer control, or place secrets
in flows or memory. Credentials remain owned by the credential authority.
A promoted agent candidate still needs replay validation and an outcome assertion
before it enters the durable library. Never label a dry-run as successful actuation.
For physical validation, use an explicitly requested device task; general code
validation uses fakes and replay fixtures without sending commands to a household TV.

### Learning and program use

Use `device-control-usage` for comparable task evidence. Keep target, profile, and
relevant version contexts distinct; remembered selectors and endpoints require
current verification.

The declared `device-control.volume`, do-task, author-flow, and replay-flow programs use automatic learning.
Inspect their outcome and delivery receipt; nested calls share the parent attempt.
For direct operations without automatic learning, use the manual path in
`prompt-manager skill read vrooli-memory`. That skill owns attempt fields,
advice decisions, measurements, and capture recovery. Never record device or
browser contents, credentials, or private URLs in memory.

Read `prompt-manager skill read program-runtime` when invocation or result
handling is unfamiliar. The selected program contract owns inputs and statuses.
Use Memory's receipt recovery for pending capture; repeating a domain operation
does not repair capture. Domain success requires the assertions described above.

### Troubleshooting & Edge Cases

| Result | Next action |
|---|---|
| device_selection_required | Select an exact ID or resolve ambiguous naming with the operator |
| capability_gap | Follow the owner's missing capability and next action; no actuation occurred |
| identity_mismatch | Stop using the selected flow; verify device and comparison context |
| flow_failed | Retain run evidence and failed step; create one repair candidate |
| flow version conflict | Re-read current revision before changing the candidate |
| promotion refused | Preserve the refusal; add real outcome proof or deterministic targeting and replay |
| scenario_unreachable | Read lifecycle status; retain the unknown observation |
| no_grant / not_run_eligible | Use the exact runtime grant path under existing task authority |
| No improvement across uses | Read setpoint-read and compare equivalent learning windows |

Recurring discovery, selection and execution joins belong in programs.
Device identity, leases, replay validation and recovery guarantees remain in the
scenario. Simplify the faster layers after the owner absorbs a workaround.
