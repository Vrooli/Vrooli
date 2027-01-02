# Placement and execution substrates

Device Control runs one device operation on one machine. **Placement** is the
data-driven answer to *which machine, and what would it take to run it there?*
It replaces the old habit of hard-coding a host operating-system list and
letting a constant decide what an adapter could do.

The [decision](../internal/DECISIONS.md) is D-031. The model — kinds, catalogue,
probe, machine profile and resolver — is the single canonical package
[`packages/platform-go/substrate`](../../../../packages/platform-go/substrate);
the control plane only gathers the facts.

## The model

Three pieces stay separate on purpose:

1. **Requirement** — an adapter declares the execution *substrates* that can host
   it (`Declaration.Substrates`, for example `macos-host`). It is declarative
   data, not a probe result.
2. **Inventory** — the machines the operator may place work on, each with the
   substrates it currently offers. The local host is one node; trusted fleet
   nodes and rented cloud instances are others.
3. **Plan** — a verdict: an ordered candidate list (local first), an explicit
   gap when nothing satisfies the requirement, and the consent a remote or
   rented candidate needs.

```mermaid
flowchart TB
  REQ["Requirement<br/>adapter declares substrates<br/>(macos-host · linux-kvm · host-native)"]
  INV["Inventory<br/>local host · trusted fleet nodes · rented cloud<br/>each with observed substrates"]
  REQ --> RESOLVE
  INV --> RESOLVE
  RESOLVE["placement.Resolve<br/>pure, deterministic"]
  RESOLVE --> AVAILABLE["available<br/>local candidate"]
  RESOLVE --> REMOTE["remote<br/>reach a node · ask consent"]
  RESOLVE --> UNAVAILABLE["unavailable<br/>node known, not reachable"]
  RESOLVE --> UNSUPPORTED["unsupported<br/>no known substrate<br/>+ explicit gap"]
```

## The substrate catalogue

The catalogue is data, not behaviour. It records what each substrate needs, who
pays, which licence governs it, and the strongest evidence a result on it can
carry. Adding a substrate is a row, not a branch.

| Substrate | Hosts | Needs | Licence | Evidence |
| --- | --- | --- | --- | --- |
| `host-native` | any | — | operator-owned | release-grade |
| `macos-host` | macOS | Xcode/CoreSimulator | vendor terms | release-grade |
| `linux-kvm` | Linux | KVM | permissive | release-grade |
| `windows-whpx` | Windows | Hyper-V/WHPX | permissive | release-grade |
| `macos-hvf` | macOS | Hypervisor.framework | vendor terms | release-grade |
| `android-container` | Linux | — | permissive | release-grade |
| `wine` | Linux | Wine/Proton | vendor terms | advisory |
| `foreign-os-vm` | any | system emulator | vendor EULA | advisory |
| `cloud-device-farm` | any | reach + cost | vendor terms | release-grade |

Preference order is the declared catalogue order: when several substrates
satisfy one requirement, the more native one is offered first.

Two columns of that table are load-bearing, not documentation. `Resolve` reads
`Hosts`: a node that reports a substrate its operating system cannot host is not
a candidate, so the catalogue — not a caller — decides portability. The
`Inevitable` flag marks the substrates an operating system provides without a
probe (`host-native` everywhere, `macos-host` on macOS); a fleet node's per-OS
substrate set is derived from this table by `placement.InevitableFor` rather
than a second switch. Every other substrate still needs a live probe (D-002), so
an unproven hypervisor or compatibility layer is never inferred from the OS name.

## Two invariants

- **No implicit substitution.** The resolver never returns a machine the caller
  did not declare acceptable, and it never prefers a remote node over an
  unavailable local one. A remote candidate carries its own consent step, so the
  plan is something an operator can see and approve. This is the placement form
  of the session rule *never choose a different account, node or provider
  implicitly*.
- **No evidence upgrade.** A candidate's evidence is the **weaker of its
  substrate and its adapter** (`Declaration.EvidenceClass`), so an OCR-only
  adapter on a release-grade host and a release-grade adapter on a Wine
  substrate both report the honest, weaker class. A caller that demands
  release-grade sees the candidate marked degraded rather than being handed an
  overstatement. A declaration that names an **unknown substrate kind** fails
  `strategy verify` closed, so a requirement the resolver could never match is
  caught before placement rather than resolving to a silent gap.

## iOS on Linux and Windows

There is no native iOS Simulator on Linux or Windows. Placement makes that a
*remote* answer instead of a dead end, without pretending otherwise:

```mermaid
flowchart LR
  subgraph Linux["Linux/Windows control plane"]
    IOS["ios-simctl declares<br/>substrate: macos-host"]
  end
  IOS --> RESOLVE2{placement.Resolve}
  RESOLVE2 -->|local lacks macos-host| GAP["gap: needs macOS toolchain host"]
  RESOLVE2 -->|trusted macOS node present| REMOTE2["remote candidate<br/>transport: bridge<br/>consent: select the node"]
```

The same shape covers a macOS VM (`foreign-os-vm`, advisory evidence, vendor
EULA), a rented device farm (`cloud-device-farm`, cost consent), and the
Android isolated guest on a Windows host (`windows-whpx`) as those substrates
are added by a probe rather than assumed.

## Observing it

`GET /api/v1/strategies` returns each strategy's `substrates` and a `placement`
verdict (`status`, ordered `candidates`, `gap`), and beside them three things
that make "what can this host do?" a single query rather than a code reading:
`substrate_catalogue` (the whole table above), `local_node` (this machine's
operating system and the substrates it offers), and `host_tools` (each external
binary a transport shells out to, with its `name`, `path`, `source` and, when
missing, a next action). The inventory is:

- the local host, probed for the substrates it actually provides;
- the trusted fleet read from Bridge (`NodeRegistryService.ListNodes`). Each
  node contributes its operating system, its online state, and any substrate its
  agent probe reported **ready** — never a missing, unknown or non-substrate
  observation;
- any operator-declared nodes in `DEVICE_CONTROL_PLACEMENT_NODES`:

```json
[{"id":"mac-mini","os":"macos","kind":"fleet","substrates":["macos-host"],"reachable":true}]
```

`Service.PlacementFor` is the only seam: a different fleet source can replace
Bridge without touching resolution. `device-control strategy placement [id]`
projects the strategy list into a per-strategy plan (candidate
`node/substrate/transport/evidence` rows, any gap, this host's substrates and
its host-tool readiness), which is the fastest way to answer "can this machine
run that, and if not why". `device-control fleet nodes` (or
`GET /api/v1/fleet/nodes`) lists the same inventory, `device-control fleet
devices` aggregates every node's device inventory, and `device-control fleet
dispatch` runs a typed verb on a node (see below). Linked computer screen
readiness is served only by the authorized desktop roster at
`GET /api/v1/surfaces/desktop/computers`.

## Running on a remote node

A `remote` candidate is actionable through the Bridge dispatch lane, which
already exists as a typed protocol (`DispatchService.DispatchJob` →
`RunsService.WaitRun`). Device Control now carries the client:

```bash
device-control fleet dispatch --node mac-mini --verb "device screenshot" \
  --arg simulator-1 --device simulator-1 --lease-token <token>
```

or `POST /api/v1/fleet/dispatch` with `{node_id, verb, args, device_id,
lease_token, timeout_seconds, request_id}`. Bridge owns node trust, the verb
allowlist and the node's granted scopes; the job is carried as typed tokens and
is never a shell string. A dispatched verb is normalized to the qualified
`device-control <command>` manifest vocabulary; the node strips the scenario
token and runs its own CLI. A device-scoped verb carries the device id and the
short-lived lease token so the node fences the operation against the lease
Device Control holds — Device Control stays the authority for lease semantics
(D-008). Before a device-scoped dispatch, Device Control records the device's
short-lived reach record with Bridge (`HoldDeviceLease`), dispatches, then
releases it (`ReleaseDeviceLease`), so a released or expired token can never
authorize a later dispatch. A node-scoped verb (a device inventory or one device's
description) is declared in the dispatch manifest and needs no lease; every
other device-control verb is device-scoped by default. A remote request is
refused when Bridge dispatch is not configured; it is never run locally.

The first operation routed by placement is a read: `device-control device state
<id>` detects that the device is hosted on a trusted node, acquires a short
observation lease, and decodes the node's JSON state — so the plain state command
works unchanged on a remote device. `device-control fleet device-state` (or
`POST /api/v1/fleet/device-state`) exposes the same read explicitly with a
caller-supplied lease. The device is named on the node by its cross-node identity
(its ADB serial, else its Bridge id).

Screen capture routes automatically. `device-control device screenshot <id>` and
`device-control device record <id>` detect that the device is hosted on a
trusted node, acquire a short observation lease, dispatch the matching verb to
the node — Bridge declares each verb's `--out` artifact, so the node uploads the
PNG or MP4 under the run — fetch the produced bytes, and persist them as local
evidence (the video is re-measured from the bytes, not asserted). The existing
screenshot/record CLI and evidence-download surface therefore work unchanged on
a remote device. A device without a stable cross-node identity (no serial or
Bridge id) keeps its honest capability gap rather than routing a guess, and a
host with no Bridge dispatch configured falls back to the local path.

`device-control device actuate <id>` routes the same way. The control plane
validates the lease it holds, registers the short-lived Bridge reach record,
and dispatches `device actuate` to the host node with the serial, lease,
transport, command and typed `--value-json` payload. The node resolves that
cross-node serial/Bridge id to its own inventory row, asks Bridge to confirm the
reach record, and applies the input under its own bounded session; the audit
receipt is returned to the caller under the canonical control-plane device id.
The node-side resolver also makes the existing `device state`, `device
screenshot` and `device record` dispatch names work when the node's local
inventory id differs from the serial.

Multi-step flows route through the same lane (D-068). `flow run` keeps the
control plane's lease and dispatches one bounded `flow run` job with the flow
encoded as base64url JSON (`--encoded-flow`). The node resolves the serial,
confirms the Bridge reach, mints one bounded local session for all steps, and
rechecks that reach before each step. It returns the result and any retained
evidence in a bounded gzip/tar bundle declared as a Bridge artifact
(`--bundle-out`). The control plane verifies every evidence size and digest,
retains the bytes in its own evidence store, canonicalizes the device and lease
binding, and publishes the run for export and retention. A hand-written flow
with WebView, artifact, recording or diagnostic evidence keeps the same
contract; a missing or corrupt bundle fails closed.

Interactive-session batches on a remote-only device use the same flow lane
with one additional node callback when `DEVICE_CONTROL_REMOTE_STEP_HOOK_BASE_URL`
names a control-plane base URL the node can reach. The control plane dispatches
all steps as one `flow run` carrying a single-batch hook URL and token
(`--step-hook-url`/`--step-hook-token`); before each step the node posts
`{step_id, kind}` to `/api/v1/agent-sessions/{id}/batch-hooks` with the
`X-Device-Control-Batch-Hook` bearer header. A `halt` decision stops before any
device effect, preserving pause, takeover, cancellation and steering boundaries.
The token is compared in constant time, expires when the batch returns, and an
unreachable or malformed response fails closed. When no safe hook base URL is
configured, remote session batches retain bounded per-action dispatch.

Human workspace native input uses that flow lane under the workspace lease.
The workspace inventory projects a remote-only device from the node's
node-scoped `device describe` read (cached briefly so inventory polling does
not create a Bridge run each time), offering only the input, media, property
and controller actions the node declares. Claim/input/actuation/controller
requests revalidate the workspace lease, register the reach record with Bridge,
and dispatch a bounded tap, swipe, key, text, media, property or controller flow
under the reserved workspace actor. The node confirms that lease with Bridge,
applies the normal screen and geometry checks, and rejects a revoked reach
before a later step. `controller-clear` is a declared flow step for an explicit
neutral release. Remote workspace frame viewing uses bounded node frame
batches for one-shot stills (D-069), and a persistent node-side capture session
for live viewing (D-072, D-077): the control plane holds one observation lease
for the viewer, renews it, opens a `frames` or `h264` session, and receives
length-prefixed `mediabundle` records over a persistent Bridge session byte
stream (latest-frame images or ordered, gap-free H.264 pictures with an
explicit `stale` continuation status). The node agent runs the node-local
`device media-stream` pipeline through an argv-only adapter; the node captures
continuously under its normal workspace display guard, reconfirms the control
plane's Bridge reach and renews its local observation session, and stops
capture on close, release, expiry, idleness or failure. Nodes without the media
stream adapter fall back to the bounded `device media-open`/`media-pull`/
`media-close` dispatch lane. Still observation normalizes a single frame to PNG.
Remote surfaces advertise `frame`/`frame-stream` when the node declares
screenshot observation and `h264-stream` only when the node transport declares
the `live_capture` channel from its adapter's optional capture interfaces.
Remote workspace turns and agent handoff use the same lane: share/take/return
accept a remote-only target, agent input dispatches the workspace flow under
the exact agent session actor, and a private workspace dispatch token registers
its Bridge reach without exposing a human bearer. Remote screenshots,
recordings, shared turns, frames and H.264 live pictures now route across nodes;
delivery still polls the node through bounded Bridge dispatch jobs rather than
one persistent byte stream, and long-lived remote Android guest sessions still
need a host session owner.

## What is not done yet

*Substrate probes and the machine profile.* The local host and the node agent
probe the substrates they can prove through the shared `substrate` package:
`host-native`, plus `macos-host` on macOS, `linux-kvm` / `android-container` /
`wine` on Linux, and `windows-whpx` on Windows (via `WHvGetCapability`). The
probe is a presence check, not an inference from the OS name, so `windows-whpx`
is reported only when the Windows Hypervisor Platform is actually present.

The same package exposes the **machine profile** (architecture, cores, memory,
hypervisors, GPU) and a pure `PlanLaunch` that turns it into a guest launch
decision, so a guest runtime derives acceleration, GPU and resource flags from
the machine instead of a constant. `resource-android-sdk` consumes it;
`ANDROID_EMULATOR_ACCEL`, `ANDROID_EMULATOR_GPU`, `ANDROID_EMULATOR_CORES` and
`ANDROID_EMULATOR_MEMORY_MB` override any derived field.

An operator or agent reads and checks the same facts with `vrooli-substrate`
(`report` / `catalogue` / `probe` / `machine` / `check` / `doctor` /
`providers` / `plan <kind>`), with `device-control substrate report|doctor`, or
over `GET /api/v1/substrates` and `GET /api/v1/substrates/doctor`. `check` fails
closed on an inconsistent catalogue; `doctor` names the exact remedy for every
gap; `plan` shows the launch decision for a guest kind before anything boots.

A guest runtime is a substrate **Provider** (`substrate.Provider`): a typed seam
that realizes one substrate kind and returns a `Guest` with a `Close` and a
`Done` channel. Device Control's `internal/androidguest` is the first
implementation; it drives `resource-android-sdk` behind the interface, so the
control plane never names the process and a second backend for the same
substrate drops in without touching it.

- The Android isolated guest runs through that provider, and its **host
  requirement is the shared substrate model's decision**, not an operating-system
  switch: the resource asks `substrate.GuestOnHost()`, so a Windows host with
  WHPX reports `android_whpx_unavailable` rather than a generic refusal, and a
  host that offers the substrate but lacks the runtime reports
  `android_guest_runtime_unimplemented`. The guest is **placement-planned**:
  `Service.GuestPlacement` (and `GET /api/v1/substrates/guest`) resolve the guest
  substrate requirement against the fleet and report a local candidate, a remote
  node with its consent step, or an explicit gap. The machine-derived **launch
  plan** travels with the boot: the resource reports it in its receipt, the
  provider carries it on the `Guest`, and `GET /api/v1/substrates/guest` returns
  the `local_plan` a local guest would use. `Service.StartGuest` now executes
  that plan: it tries a local provider when this host can host the guest and
  falls back to a trusted Bridge fleet candidate when local boot is unavailable
  (rented/cloud candidates still require explicit cost approval). The remote
  host runs a persistent node-side guest session (`guest open`/`guest close`)
  under a Bridge-confirmed reach and attaches the guest adapter as an exact
  per-device strategy override, so the node's normal describe/state/flow/frame/
  media verbs serve the temporary target; the control plane binds a synthetic
  remote service to that reach so Studio/Agent claims, input, agent turns,
  frames and media use the existing Bridge lanes (D-073). The control plane
  polls the node's authenticated `guest status` probe under a short-lived
  Bridge reach, so guest exit, expiry or repeated unreachability closes the
  synthetic target and `Done` promptly (D-074). The local runtime is now
  substrate-driven across **Linux KVM**, **Windows WHPX** and **macOS HVF**
  (D-075): launch plans use the shared guest substrate, lifecycle locking and
  process-tree ownership are cross-platform, and isolated Windows guests keep a
  private home with required host system variables. The Windows and macOS paths
  are compile-verified but await live qualification on those hosts. Control-plane
  synthetic routed guest metadata is durable across a control-plane restart
  (D-078): the database stores reach/node/device/owner/pool/plan/expiry and an
  optional exact agent-turn binding, the Bridge reach token lives in the
  credential authority, and restored guests reuse that token for liveness/close
  while `GuestPool.RestoreRoutedGuests` reclaims Studio and Agent entries.
  Node-side guest processes still end with their node API process by design.
- Remote workspace media now uses a persistent Bridge session byte stream
  (D-077) over the persistent node capture session (D-072), with length-prefixed
  `mediabundle` records and a bounded-dispatch fallback for nodes without the
  media-stream adapter. Remote state reads, direct actuation, capture,
  multi-step flows, human/agent workspace input, frame/H.264 observation and
  turn handoff route through the Bridge lane with Bridge reach revalidation
  (D-034, D-065, D-068, D-069, D-072, D-077), and isolated Android guests run on
  a placement-selected node through the persistent routed-guest session
  (D-073), with liveness observed through the authenticated status probe
  (D-074) and control-plane metadata restored across API restarts (D-078).
  Physical TV qualification and signed/bundled host artifacts remain external.
- **Host tools are declared, resolved and bundled.** Every host binary a
  transport shells out to — `adb` on the Android/Android TV path, and
  `ffmpeg`/`ffprobe` for recording, audio muxing and desktop streaming — is
  declared once in `.vrooli/service.json` `hostTools` and resolved through
  [`api/internal/hosttools`](../../api/internal/hosttools): the app's bundled
  `host-tools` directory first (`DEVICE_CONTROL_TOOL_DIR` and the directories
  beside the executable), then the governed-host locations
  (`ANDROID_HOME`/`ANDROID_SDK_ROOT` `platform-tools` and the android-sdk
  resource root), then `PATH`. The resolver answers readiness as data (`name`,
  `path`, `source`, `next_action`), and `hosttools.Tools()` is the single Go
  source of the list (a guard test keeps it equal to the manifest). A desktop
  bundle stages the binaries with `make host-tools-assets`
  (`bundle/stage-host-tools.mjs`) into `resources/host-tools`. The stager reads
  the same declared component catalog the API embeds
  (`api/strategy/components.catalog.json`), so the tool set, the platform matrix
  and the per-platform file names cannot drift from the resolver. It stages one
  target platform at a time (`PLATFORM=linux-amd64`, `darwin-arm64` or
  `windows-amd64`), copies the declared files including the Windows `adb.exe`
  sidecars, records a `release.json` with each file's digest, license and
  source, and refuses an undeclared platform. The reviewed lock
  (`host-tools-freeze`) is the authority on what a release ships:
  `host-tools-release` stages exactly the pinned tools, refuses any byte the
  reviewed pin has not seen and leaves the rest host-provided. The committed
  lock pins `adb` for `linux-amd64`, `macos-amd64`, `macos-arm64` and
  `windows-amd64` from the official Android Platform-Tools r37.0.3 (artifacts are
  versioned with a publisher-verified SHA-256; the macOS binary is a universal
  x86_64/arm64 build). Deployment
  Manager adds that directory to the bundle and points
  `DEVICE_CONTROL_TOOL_DIR` at it, so a desktop reaches a television without an
  SDK install, and `GET /api/v1/components` reports the `staged` provenance of a
  bundled install. What remains: a reviewed redistributable `ffmpeg`/`ffprobe`
  build to bundle the media tools, and on-target runtime qualification of the
  reviewed `adb` on macOS and Windows.
