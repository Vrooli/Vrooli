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
  revision: 68
  createdAt: "2026-09-04T00:00:00Z"
  updatedAt: "2026-12-17T18:38:00Z"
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
| A screenshot of the TV, Google TV, phone or tablet (add `--home` for the home screen) | `device-control device screenshot "<name>" [--home] --json` prints the saved PNG path **[S1]** |
| A short screen recording | `device-control device record "<name>" --seconds 8 --json` prints the saved MP4 path **[S1]** |
| Install an APK on the phone, open it and screenshot it (test my app) | `device-control device install "<phone>" --apk /abs/app.apk --open --screenshot --json`, or `program-runtime library run device-control.check-app` **[S1]** |
| Open Netflix, YouTube, Settings or any app | `device-control device open "<name>" --app netflix --json` verifies the app reached the foreground **[S1]** |
| Wake the screen or go Home | `device-control device screen "<name>" --operation ready [--home] --json` **[S1]** |
| What is on the device now | `device-control device state "<name>" --json`, or `semantics` for controls and labels **[S1]** |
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
| Operation or inputs are unknown | Read `device-control <group> help`. **[S1]** |
| Wake, sleep, or prepare one device | Run `device-control device screen <exact-id-or-unique-name> --operation wake|sleep|ready --actor <actor> --json`. Ready requires a verified unlocked state; supply `--auth-profile <id>` when needed. It does not navigate home. **[S1]** |
| Capture a screenshot, short recording, or app logs | Run `device-control device capture <exact-id-or-unique-name> --kind screenshot|recording|logs --actor <actor> --json`; recordings accept `--seconds` from 1 to 30 and logs require `--package`. Add `--require-audio` only when playback audio is needed. Android then requires on-device consent for each session and fails if the result has no verifiable audio track; the default recording is video-only and does not prompt. Inspect the disposition and evidence method. Screenshots and recordings preserve the full frame and are not content-classified by default. **[S1]** |
| Inspect controls and labels without a screenshot | Run `device-control device semantics <exact-id-or-unique-name> --json`. Check availability and `truncated`; editable content is omitted, but other labels may be private. **[S1]** |
| Device is not paired/onboarded | Run `device-control device connect` for its kind and follow the first unavailable rung. **[S1]** |
| Need one device task with identity resolution and outcome capture | Run `device-control.do-task` with device, context_key, actor, and a selected flow/revision or candidate. **[S4]** |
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
