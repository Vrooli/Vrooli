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
dispatch` runs a typed verb on a node (see below).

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
authorize a later dispatch. A node-scoped verb (a device inventory) is declared
in the dispatch manifest and needs no lease; every other device-control verb is
device-scoped by default. A remote request is refused when Bridge dispatch is not
configured; it is never run locally.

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
  the `local_plan` a local guest would use. What remains: dispatch that plan to a
  remote node (a guest is long-lived, so it needs a session lane rather than a
  one-shot job), and implement the **Windows WHPX** / macOS **HVF** guest
  runtimes (only Linux is implemented today).
- Actuation and flow still run in-process against a remote device. Routing an
  input is gated on a node-lease contract: the node's `device actuate` requires a
  lease valid on the node, so the control plane must establish a node-side lease
  first (see [D-034](../internal/DECISIONS.md)). That is the next design step.
- **Host tools are resolved but not yet bundled.** Every host binary a
  transport shells out to — `adb` on the Android/Android TV path, and
  `ffmpeg`/`ffprobe` for recording, audio muxing and desktop streaming — is
  resolved through [`api/internal/hosttools`](../../api/internal/hosttools):
  the app's bundled `host-tools` directory first (`DEVICE_CONTROL_TOOL_DIR` and
  the directories beside the executable), then the governed-host locations
  (`ANDROID_HOME`/`ANDROID_SDK_ROOT` `platform-tools` and the android-sdk
  resource root), then `PATH`. The resolver answers readiness as data (`name`,
  `path`, `source`, `next_action`), so a packaged build can ship its own tools
  and a Linux or Windows desktop reaches a television without an SDK install.
  The remaining work is the packaging step that stages those binaries under
  `host-tools`; until then the `android-sdk` resource's shim on `PATH` is the
  source, and `GET /api/v1/strategies` reports each tool's source.
