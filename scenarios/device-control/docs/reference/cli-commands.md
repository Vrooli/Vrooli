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

From an active Agent Manager run, open a clean Android guest on a Linux KVM
host with the Android SDK image installed.

```bash
device-control agent emulator --json
```

Use the returned `id` as `target` and `control_id` as `control_id` below.
Calling the command again during the same turn recovers that guest. Each
guest has a fresh profile, a private ADB server and its own inventory. It
closes on release, five minutes of inactivity, the grant deadline or provider
shutdown. A turn lasts at most 30 minutes. This command cannot select a
personal phone or an existing emulator.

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
device-control agent start --device <device-id> --goal 'Launch the test app' --skill-available --expect-foreground-package com.example.generated --json
device-control agent start --device <device-id> --goal 'launch package:com.example.generated' --skill-available --expect-foreground-package com.example.generated --json
device-control agent start --device <device-id> --goal 'Keep display awake' --skill-available --expect-screen-state on --json
```

Screenshots and recordings preserve the full frame by default and are not
classified for private information. An explicitly redacted image flow must
provide exact sensitive regions; content-aware video redaction is unavailable.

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
For Android app tasks, `--expect-foreground-package` instead verifies an exact
valid package identity against Device Control's fresh typed foreground read.
`--expect-screen-state` independently verifies `on` or `off` against a fresh
typed screen-power observation. All three expectation flags are mutually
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
