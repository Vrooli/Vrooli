# Open qualification work

Record the observable gap, its owner and what would close it. Keep secrets, captured screens, machine identifiers and buyer data in the private receipt. Earlier experiments live in [the research archive](goal/device-control-maturity/archive/) and repository history.

## Entries

### 2026-12-17 — Placement inventory and remote transport

Placement resolves a declared substrate requirement against a Bridge-backed inventory: `NodeRegistryService.ListNodes` supplies fleet nodes, and the projection maps the node's operating system, online state, and any substrate the node agent reported ready (`SubstrateObservations` in the Bridge agent, capability id `substrate`). The local host and the node agent probe the same facts through the shared `substrate` package, including `windows-whpx` (via `WHvGetCapability`) on Windows, `linux-kvm` / `android-container` / `wine` on Linux and `macos-host` on macOS.

A non-desktop transport now runs over the lane. A device reachable only through a trusted node routes its state read, direct actuation, screenshot/recording capture, multi-step flows, human/agent workspace native input (tap, swipe, key, text, media, property, controller hold/clear), workspace frame observation/live batches and turn handoff to the host node through the Bridge dispatch gate (D-033, D-034, D-065, D-068, D-069). The node resolves the control plane's cross-node serial or Bridge id to its own inventory row, confirms the reach record with Bridge, and rechecks it across flow steps; produced artifacts, frame bundles and flow evidence return through Bridge references with bundle bounds/digests verified before use. Workspace surfaces project the node's declared actions (including frame/frame-stream only when the node declares screenshot observation) through the node-scoped `device describe` read, cached briefly against inventory polling; a control-plane viewer session owns and renews its observation lease across a persistent Bridge session media byte stream (D-077), with bounded frame batches retained for stills and fallback. Guests run on placement-selected nodes through a persistent routed session with observed liveness (D-073, D-074), and Windows/macOS guest runtimes are compile-verified. What remains: live Windows/macOS guest qualification, published external release artifacts (media pins and signed bundles), and physical TV playback/capture qualification. Owner: Device Control with Bridge and the Android SDK resource; closure needs target hardware and external artifact approval.

### 2026-12-17 — Commercial admission

A local check and a synthetic purchase establish that the result can be delivered. They leave live-value reconciliation, deployment trust, provider billing and real public egress isolation unverified. Keep [hosted admission](../../verification/RELEASE.md) closed until Compute Manager, the worker, Commerce and Treasury agree on the approved deployment, exact limits and customer recovery path. A failed application can still be a delivered evaluation. A worker that never starts cannot.

### 2026-12-17 — Real accounts and devices

A private Chrome fixture can prove tab sharing, expiry, extension restart and denial. Only an explicitly shared test tab can prove the installed extension on an operator’s machine. Credentials, provider consent and account selection stay with the person. Exercise [reconnect](../guides/connecting-a-device.md) with a disposable profile before involving a personal account.

The Android emulator, a simulated Apple target and Linux test displays leave gaps in physical coverage. Verify a signed companion on the approved macOS login, native Windows controls, the intended physical Android and iOS hardware, and an authorized television or speaker. A receiver key pinned when selected can prove continuity on reconnect. It cannot attest the manufacturer or establish that the initial choice was correct. Exercise the affected transport, screen state and immediate revocation on each actual target.

### 2026-12-17 — Inference and specialist checks

Keep AI-assisted evaluation optional. Compare against a held-out task set with expected results, time, failure classifications, human interventions and measured cost before advertising measured task success. Confirm the signed principal, credit authority and provider route for each paid inference path. An absent evaluator must remain visible in the report. A required check cannot silently become advisory. See [integrations](../concepts/INTEGRATIONS.md).

### 2026-12-17 — Recovery and retained evidence

The original local migration found pre-existing missing files and separately hosted project roots. Record unavailable evidence explicitly. Preserve quarantined historical usage deliveries for accounting review without replaying them. Verify each installation with the [recovery procedure](../operations/RECOVERY.md), including a retained start. A new backup cannot recreate an absent original.

### 2026-12-17 — Release coverage

Use [targeted acceptance](TESTING.md) and [the performance procedure](PERFORMANCE.md) to classify failures. A successful Linux package, a single long reconnect and a local emulator journey do not establish fleet-wide latency or availability. Retain the operating system, driver and target, number of samples, environment and measured result with each claim.

### 2026-12-22 — On-device Android SQLite authority

Android governed SQLite writes and bounded queries execute on the device
through the pinned source-built helper dex
(`api/strategy/androidadb/appdatahelper`) run as the app UID via `run-as` and
`app_process` (D-066, D-067). It is live-qualified on the Moto G7 (Android
10/API 29, arm64-v8a) for single-statement writes, DDL/DML migrations,
expected-changes rollback, failing-migration rollback, WAL checkpointing, a
34.6 MiB write under the elevated bound, and bounded SELECT/WITH queries
including WAL reads and a 34.6 MiB database at default bounds with no host
snapshot. Desktop governed queries and writes now use the desktop helper's own
SQLite engine too (D-070): queries report `query_authority: "on-device"`, and
writes create a consistent `VACUUM INTO` pre-write backup then run one live
transaction with pre-commit integrity verification and report
`write_authority: "on-device"`; no snapshot copy or file replacement remains.
Android helper staging now uses a read-only (0400) dex inside app data so
Android 14+ accepts `app_process` loading; the full contract is qualified on
API 36 x86_64 and existing API 29 arm64-v8a, with an API 30 armeabi-v7a
physical TV bounded query verified before that device dropped off the network.
Android 4.4.2/API 19 Dalvik cannot load the raw app-data dex because it cannot
write `/data/dalvik-cache` or find a valid odex; supporting it requires a
signed helper APK packaging or precompiled odex decision. What remains:
complete the physical TV write contract after reconnect, qualify
`app_process`/desktop live SQLite behavior on macOS/Windows helper backends,
and decide signed helper distribution. Owner: Device Control; closure needs a
physical TV reconnect, platform helper qualification and a packaging/signing
decision for API 19 or explicit non-support.

### 2026-12-22 — Remote live media session ownership

Remote live frames and H.264 now use a persistent node-side capture session
opened under the control plane's observation lease (D-072): the node captures
continuously under its normal workspace display guard, renews its local
observation session only after each Bridge-confirmed pull, returns bounded
latest-frame or ordered H.264 bundles with explicit stale continuations, and
stops capture on lease release, expiry, idleness or failure. Remote surfaces
advertise `h264-stream` only when the node transport declares that live channel
from its adapter interfaces. The delivery gap recorded here (bounded Bridge
pull cadence) was closed by the persistent session byte stream in D-077; routed
guest placement was closed by D-073/D-074. What remains: physical TV
playback/ADB-call qualification, licensed media pins and signed/bundled host
artifacts. Owner: Device Control with Bridge; closure needs physical hosting and
external release artifacts.

### 2026-12-22 — Routed Android guest session owner

Isolated Android guests now execute their placement plan (D-073). The node
hosts a persistent routed guest under a Bridge-confirmed reach, attaches its
adapter as an exact per-device strategy override so normal node verbs and the
D-072 persistent media lane serve it, and removes it on close, exit, five-minute
idle or thirty-minute lifetime. `StartGuest` tries a local provider first and
falls back to a trusted fleet node; rented/cloud candidates still require cost
consent. Studio/Agent `GuestPool` readiness and opening use this placed path.
Control-plane synthetic guest metadata and pool identities now survive a
control-plane restart with the reach credential held by the credential
authority (D-078); node-side guest processes still end with their node API
process by design. What remains: physical TV qualification, media redistribution
pins and signed/bundled host artifacts remain external. The node-guest
liveness/status probe was added in D-074, cross-platform runtimes in D-075,
persistent remote media in D-077, and metadata durability in D-078 (see the next
entries). Owner: Device Control with Bridge; closure needs on-target
qualification and external artifacts.

### 2026-12-22 — Routed Android guest liveness observation

The control plane no longer assumes a routed guest lives between operations
(D-074). The node's authenticated `guest status` probe returns structured
alive/not-found/closed/exited answers under a Bridge-confirmed reach without
refreshing the idle deadline; each synthetic remote guest is polled under a
short-lived reach, and reported loss or three consecutive unreachable probes
close the synthetic target and `Done` promptly. Explicit close and node watchdog
idle/lifetime bounds remain authoritative. The cross-platform
runtime paths for Windows WHPX and macOS HVF were implemented in D-075 and are
compile-verified, but live qualification on real Windows/macOS hosts remains.
What remains: Windows/macOS guest runtime live qualification and external
physical-TV/media-pin/signed-bundle qualification. Remote media moved to the
persistent Bridge session stream in D-077 and control-plane guest metadata
became durable in D-078. Owner: Device Control with Bridge and the Android SDK
resource; closure needs on-target runtime qualification and external artifact
qualification.

### 2026-12-22 — Cross-platform isolated Android guest runtime

`resource-android-sdk` now implements the isolated guest runtime for every
substrate declared by the shared model: Linux KVM, Windows WHPX and macOS HVF
(D-075). Launch plans and readiness come from `substrate.GuestKind()` rather
than a hard-coded Linux constant; AVD lifecycle locks work on Unix and Windows;
process-tree cleanup is platform-owned (Linux subreaper/process group, macOS
session process group, Windows kill-on-close job object); and isolated Windows
guests keep their private home plus the host-only system variables needed by
child processes. The resource suite passes on Linux, `avd-session --check`
reports ready live on this KVM host, and package/CLI artifacts compile for
Windows amd64, Darwin arm64 and Linux amd64. What remains: live boot/close
qualification on real Windows WHPX and macOS HVF hosts with an installed system
image. Owner: Android SDK resource with Device Control; closure needs on-target
guest qualification hardware.

### 2026-12-22 — Control-plane strategy-ID policy cleanup

Onboarding family, retained target kind reclassification, ADB target detection,
capture guidance, relation canonicalization and wireless-heal selection now read
declared transport kinds, and the wireless healer discovers the optional
`WirelessDebuggingController` capability instead of naming a strategy (D-076).
Protocol-specific identity/evidence and legacy retention paths still use IDs
where they encode claim semantics. Covered by the control/handler/surfaces
suites and a new optional-controller test. Remaining policy debt is limited to
those protocol-specific paths and external qualification gates.

### 2026-12-22 — Persistent remote media across Bridge

Remote live frames and H.264 now use the Bridge interactive-session byte
stream instead of a dispatch/artifact round trip per batch (D-077). The control
plane opens a `device-media` session under its observation lease, sends a typed
media-open command, validates incremental length-prefixed `mediabundle`
records while renewing lease/reach, and closes the node-local capture on exit;
the node agent runs the installed device-control CLI through an argv-only
adapter and forwards bytes unchanged. Bridge extends session deadlines on node
output and bound transports emit digest-only evidence rather than raw media
audit chunks. A first-record timeout or `device_media_unavailable` close falls
back to the bounded D-072 lane. What remains: physical TV playback/ADB-call
qualification, licensed redistributable media pins, signed/notarized
macOS/Windows bundles and live Windows/macOS guest qualification. Owner: Device
Control with Bridge; closure needs target qualification hardware and external
release artifacts.

### 2026-12-22 — Routed guest metadata persistence

Control-plane synthetic routed guests now survive an API restart (D-078).
`device_control_routed_guests` stores only reach/node/device identity, owner,
pool key, studio flag, launch plan, expiry and an optional exact agent-turn
binding; the Bridge reach token lives in the credential authority under an
opaque digest identity. `RestoreRemoteGuests` rebuilds the synthetic remote
target, reuses the stored token for liveness and close, re-establishes agent
turns, and drops expired or tokenless rows. `GuestPool.RestoreRoutedGuests`
reclaims Studio boot ids and Agent run slots; explicit close or reported loss
removes both the metadata row and token. Node-side guest processes remain owned
by the node API's provider stdin lifetime, so a node restart kills its guest and
the control-plane status probe reaps the synthetic target. What remains: live
Windows/macOS guest qualification, physical TV qualification, licensed media
pins and signed/notarized bundles. Owner: Device Control with Bridge; closure
needs target qualification hardware and external release artifacts.

## Prevent regression

Add a focused reproduction to the owning [boundary](SEAMS.md). Close an item when the next consumer can observe the corrected result. Record that change in [progress](PROGRESS.md) and revise the [decision log](DECISIONS.md) when the responsibility changes.
