# Capabilities — Device Control

The canonical registry of device capabilities: what each one is, which flow
step kinds it unlocks, and what each strategy is expected to provide.

`device-control strategy verify <id>` reports against this registry, and the
pre-execution capability gap report (`OT-P0-005`) is computed from the step
table below. Both surfaces read the same rows, so a capability that is not
listed here cannot be required by a step or reported by a probe.

## Host desktop readiness

The legacy `host-desktop` adapter probes capture by executing the capture path
and decoding the complete PNG. Command discovery and PNG headers alone do not
prove readiness. A probe has a five-second command deadline, a 32 MiB output
limit, and a 64-million-pixel decode limit. Inventory retains dimensions and the
probe timestamp, not captured pixels. Failed capture reports unavailable; the
legacy command interface cannot reliably classify permission denial separately
from other failures.

Input readiness remains unavailable until user-session admission is verified.
Discovery never sends a click to test permission. These checks do not establish
authenticated helper identity, OS-session isolation, native semantic control, or
live Windows/Wayland support rows; those remain separate helper and acceptance
evidence.

## Desktop helper transport

The experimental canonical `DesktopHelperService` defines Open, Observe, Act, and Stop
for a local user-session helper. Act has typed pointer, key, text, assertion,
and semantic invocation variants;
no shell command or arbitrary execution endpoint is present. Generated Go,
TypeScript, and Python messages live under the device-control desktop namespace.

`internal/sessions.DesktopUnixHelper` serves an existing Unix listener and uses
kernel peer credentials plus signed desktop grants on every request. The
lifecycle owner must authenticate the OS session, activate the helper generation,
and provision the socket directory and permissions before serving. The helper
runs lease maintenance and revokes control when its lifetime ends. This transport
is not mounted on Device Control's public API and does not yet ship as a managed
helper executable. Native backends and Windows transport remain required. Observe requires its own grant permission and
returns bounded PNG pixels with display identity, geometry revision, dimensions,
and capture time. Observation-only leases cannot actuate. The controller checks
revocation again after capture, and pixel bytes are not stored in the command
receipt journal.

## Native X11 backend

`internal/native/x11` connects to a resolved local display using an explicit
X cookie and an exact logind session ID through `NewForSession`. It captures root pixels and
checks the root dimensions plus RandR configuration timestamp before accepting
pointer input. It uses checked XTest requests, tracks pressed buttons, and
releases those buttons during cleanup. Layout validation and input execute
within a brief X server grab; connection deadlines bound the operation.

The current implementation supports one X screen with a 32-bit little-endian
TrueColor image format and up to 16 million pixels. It provides pointer input;
keyboard, Unicode text, semantic access, and richer monitor metadata remain
unfinished. The production constructor checks fresh control-plane session facts against
the kernel X-socket peer PID/UID and current helper UID before capture/input.
The injected session-check constructor is package-private for conformance tests;
X-server access alone does not establish session authority. The isolated Xvfb test
proves native pixels and pointer state, not a physical desktop support row.

## Native Wayland portal backend

`internal/native/wayland` is selected explicitly as `gnome` or `kde` in the
helper bootstrap for a Wayland user session. It uses the XDG Screenshot portal
for bounded PNG capture and the RemoteDesktop portal for keyboard, pointer, and
wheel notifications. The helper records and rechecks the user-session D-Bus
identity, stops the portal session on shutdown, and never falls back to an
XWayland `DISPLAY`. Absolute pointer and wheel actions are refused when the
portal does not return a usable stream. Semantic access remains optional and is
composed through an authenticated AT-SPI socket when provisioned. Protocol tests
cover both named backends; live GNOME and KDE support rows still require
compositor and permission evidence.

## Native macOS and Windows backend

`internal/native/host` binds non-Linux operations to the current interactive
user session. Windows uses bounded PowerShell capture/input and UI Automation
references. macOS uses bounded `screencapture` and System Events Accessibility
scripts for application/window discovery, exact opaque element resolution, and
checked text mutation. Every session-bound observe and input path rechecks the
user session; revoked or empty macOS capture returns permission evidence rather
than reusing an old image. These seams have deterministic and cross-build
coverage, while live Windows/macOS permission, artifact, and ScreenCaptureKit
acceptance remain required before those support rows can be claimed.

The Go binding is `github.com/jezek/xgb` v1.3.0, approved and installed through
Scenario Dependency Analyzer for Device Control only. API references:
[XGB](https://pkg.go.dev/github.com/jezek/xgb@v1.3.0) and
[XTest](https://www.x.org/releases/X11R7.5/doc/man/man3/XTestFakeKeyEvent.3.html).

## How to read this document

**The probe is the source of truth. This document is the expectation.**

The strategy matrix near the end records what each adapter is *expected* to
provide, based on what its underlying transport can do. It is reference
material for planning, never an input to a runtime decision. A capability is
`available` only when probing proves it on that device at that moment
(`D-002`). Where this document and a probe disagree, the probe is right and
this document is stale.

That distinction is not pedantry. "Android phones usually have X" is exactly
the inference this scenario exists to refuse.

### Capability result semantics

Every live capability result has one of four meanings: `available` (the
operation was probed and can be exercised now), `unavailable` (the strategy
supports the operation but a named prerequisite or transport condition is
missing), `unsupported` (the target or transport cannot provide it), or
`degraded` (the operation exists but its evidence quality is below the
declared threshold). Probes are independent. A screenshot decode failure must
not hide package inventory, input, logs, or lifecycle if those probes succeed.
Static `strategy verify` output is a conformance expectation; inventory and
device description are the live authority. An implementation must never turn
an old successful snapshot into a current success claim.

Android TV is an Android target, not a Cast-only special case. The same
`android-adb` strategy serves phones, emulators, TV devices, and TV boxes, but
the onboarding and transport profiles differ. Cast and Android TV Remote are
screenless companion transports: they can expose receiver, media, navigation,
pairing, or volume capabilities without exposing Android packages, a
screenshot, or a semantic tree. Those capabilities must remain distinct until
the owner explicitly merges transport identities.

## The mandatory contract

Every strategy supplies stable identity and a declaration. Modalities are
optional interfaces, and each declared modality is verified by probing.

| Operation | Signature intent | Guarantees |
|---|---|---|
| `ID()` | returns a stable strategy identifier | Inventory can correlate transports without guessing from names or addresses. |
| `Describe()` | returns a `CapabilityDeclaration` | What this strategy claims; claims are verified separately — see [`../internal/SEAMS.md`](../internal/SEAMS.md#why-describe-and-capabilityprober-are-two-seams). |
| Optional `observe()` / `actuate()` | returns frames or accepts input events | Only the corresponding declared capabilities and step kinds are available. |

The contract is deliberately this small because screenless transports such as
Google Cast can provide media and property control without claiming a frame or
input channel (`D-001`).

## Optional capabilities

The canonical list. Each has a stable ID used in declarations, probe results,
and gap reports.

| ID | Capability | What it means |
|---|---|---|
| `semantic-tree` | Semantic tree | An accessibility or view hierarchy with addressable elements. |
| `app-lifecycle` | App lifecycle | Inventory, inspect, launch, focus, stop, uninstall, clear data, and report package state for a named application. Verified-artifact installation is a required but not yet complete operation. |
| `permission-control` | Permission control | Grant, revoke, or respond to OS permission prompts. |
| `network-control` | Network control | Toggle or condition the device's connectivity. |
| `wireless-debugging` | Native wireless debugging | Set and verify Android's paired Wi-Fi debugging setting through an authorized USB transport. Pairing and reachability are separate. |
| `orientation` | Orientation | Set or read device orientation. |
| `clipboard` | Clipboard | Read or write the device clipboard. |
| `file-transfer` | File transfer | Move files to or from the device. |
| `native-recording` | Native video recording | The transport provides its own video capture. |
| `recording-audio` | Recording with playback audio | The transport implements an explicit audio-recording session; a requested audio track is verified in the result. |
| `device-logs` | Device logs | Read the device's system or application log stream. |
| `webview-attach` | WebView attach | Attach a debugger to an application WebView. Required by `bas.*` delegation. |
| `multi-touch` | Multi-touch pointer streams | Two simultaneous normalized pointer streams are available for gestures such as pinch. |
| `property` | Property control | Read or write typed, declared device properties. |
| `sensor` | Sensor readings | Read typed observations that may change over time. |
| `media` | Media transport | Play, pause, stop, next, previous, or set absolute volume. |
| `pairing` | Interactive pairing | Complete a secret-bearing transport pairing exchange without serializing the secret. |
| `screen-control` | Explicit screen state | Request screen on or off without a toggle. A separate fresh state read is required to verify the result. |

### Wake, sleep, and readiness

`device-control device screen <device-id-or-unique-name> --operation wake|sleep|ready`
selects a live transport with `screen-control` and a state reader, holds a
device lease, and verifies the device-reported screen state. `ready` additionally
requires a verified unlocked state and accepts `--auth-profile <id>` for the
existing credential-authority-backed unlock. It does not navigate home unless
`--home` is explicitly requested; this may change the foreground app. The
default Home foreground is checked when available, and launcher overrides may
leave the result `unverified`. Locked,
unknown, unsupported, and unreachable states are not reported as ready.
Android ADB implements this capability for phones, TV devices and boxes when
its input probe succeeds; other transports must implement and declare it before
selection. For an Android device with a locked keyguard and no profile, ready
may request credential-free keyguard dismissal and then must verify unlocked;
secure or unknown keyguard states remain unavailable. Device-reported screen state does not independently prove the
physical panel is lit. Network reachability is not screen-state evidence.

Flows may use a `screen` step targeting `wake` or `sleep` with `screen-on` or
`screen-off` postconditions. Unknown screen state fails these conditions. Flows
that require authentication can use `require_unlocked` and an `auth_profile_id`;
the authentication owner verifies the keyguard and restores the initial lock
state when the flow ends. Existing frame and recording capabilities remain
independently probed; Cast and Remote transports do not acquire screenshots
merely because a related Android transport can capture them.

Android ADB also exposes a bounded accessibility observation through
`device-control device semantics <device>`. It excludes editable and password
content, reports truncation, and can be unavailable while the device cannot
produce an idle hierarchy. Agent planning can use a complete snapshot and
bounded action history locally; semantic targets are checked for uniqueness,
actionability and policy before the existing flow owner resolves them again.
When semantics are absent or truncated, a bounded agent iteration may attach a
fresh screenshot to the dedicated `device-control.visual-plan` Gateway role,
only when the display is known awake and unlocked. A visual target is then
resolved from a second fresh frame through `locate.visual` and the normal flow
owner before lease-bound input dispatch. Both routes default to local-only;
real-resource/task qualification remains open. The plan contract does not accept
arbitrary pointer coordinates. The model's assertion that a goal is complete
is not independent verification: unverified agent runs cannot be promoted into
reusable flows. Agent runs default to a local-only AI source. The CLI can select
`local`, `own-key`, or `vrooli-credits`; remote runs require the caller's
Gateway Bearer token plus `X-Vrooli-AI-Consent-Grant`. The CLI reads the
Gateway token from `VROOLI_AI_AUTH_TOKEN` and receipt from
`VROOLI_AI_CONSENT_GRANT`, keeping them separate from the Device Control API
credential. Device Control forwards these request-scoped values to AI Gateway,
which authenticates the caller, verifies source-bound consent, and selects the
provider. The caller cannot name a provider or model, and a remote selection
does not fall back to local or a different funding source.

`device-control device capture <device> --kind screenshot`, `--kind recording
--seconds 5`, and `--kind logs --package <package>` select a capable transport and use the existing flow/evidence
owner. Recordings are limited to 1–30 seconds. Screenshots and recordings preserve the full frame by default and do not
classify its content. Explicit image redaction requires known sensitive regions;
content-aware video redaction is unavailable.
If no transport provides the modality, the result is `capability_gap`.
For transition recordings, one frame or materially less than the requested
interval is `no_evidence`, even when the encoded stream advertises a high frame
rate. Screenshot fallback is labeled separately and its effective rate reflects
captured samples, not duplicated encoder frames.

Recording evidence reports `audio_track_present` when the container can be
inspected. A present track does not prove that it contains audible or
synchronized playback; an absent track means the delivered file has no sound.
Android ADB `screenrecord` and its screenshot fallback produce video without an
audio track unless `--require-audio` selects the Device Control Capture
companion. Recording is video-only by default and does not open audio or
screen-capture consent prompts. `--require-audio` is an explicit opt-in: the
command may bring the companion to the foreground and requires the operator to
accept Android's prompts on the device for that recording. The flag is a
requirement, not a best-effort preference; if consent is unavailable or the
result cannot be verified to contain an audio track, the request fails without
delivering a video-only substitute. The companion captures playback audio through Android
MediaProjection, which requires per-session system consent and may be restricted
by the source app's capture policy. Its availability probe requires the
companion installed on the device and host `ffmpeg` available for muxing.
Android's audio and video start timestamps share the device elapsed-realtime
clock; alignment is estimated around the host start request and is not a
precision synchronization guarantee.

Review recordings preserve the audio tracks of their input chapters. If only
some chapters contain an audio track, the review inserts silence for the
others and reports `audio_track_coverage: some_chapters`; `all_chapters` and
`no_chapters` describe the other cases. Coverage concerns track presence, not
whether the source audio was audible. Delayed audio start times are preserved.
New recording chapters are bound to the device and lease that produced them,
and review creation checks those identities and the retained content digest.
Older chapters without this provenance remain readable but cannot be used in
new review recordings. If a successor lease stops an abandoned recording, its
output remains attributed to the lease that started it.

Use `device-control device capture <device> --kind recording --require-audio`
when an audio track is required. It returns a capability gap if no transport
implements audio recording, rather than silently producing a video-only file.
If a provider claims audio but the resulting track is absent or cannot be
inspected, the retained evidence is degraded. An audio track can still be silent.

The Android companion holds one MediaProjection session in a foreground
service, requests consent for each recording, caps capture at 40 seconds, and
keeps intermediate PCM and status files in app-specific storage. Device Control
starts it before `screenrecord`, stops it with the video session, trims the
pre-video audio interval, and muxes AAC into the retained MP4. A required-audio
capture fails closed if consent is denied, capture fails, synchronization inputs
are invalid, muxing fails, or the output track is absent/uninspectable. A
present track alone still does not establish audible content. The companion is
built through `scenario-to-android`; installing it remains an explicit app
lifecycle action. Android requires user consent for every MediaProjection
session, so audio recording cannot run unattended; the operator must accept
the on-device audio and screen-capture prompts for each requested session
([Android MediaProjection guidance](https://developer.android.com/media/grow/media-projection)).
Physical-device consent, sound, and synchronization qualification remain
required before calling this path release-qualified.

`device-control device inspect <device>` reports Android's video encoder
inventory when it can read and recognize it. Each entry names the MIME type,
encoder, and any explicitly reported software-only or hardware-acceleration
flags. An absent flag is unknown. The inventory does not establish which
encoder a recording will select, its achieved frame rate, or its effect on
playback; use performance observations and recording evidence to assess those.

Android application logs are a distinct optional modality; the bounded snapshot
is limited to one identified application process, 500 logcat lines and 256 KiB.
An empty snapshot is `no_evidence`; missing or ambiguous processes are not
treated as proof of no logs. Logs do not
guarantee JavaScript console messages or network requests. A debuggable WebView
may be attached through the existing WebView/BAS integration; native-app traffic
and non-debuggable WebViews do not thereby gain a network-inspection claim.
Direct `--kind console` and `--kind network` requests currently return
`no_evidence` with the available WebView route; they do not claim that no
console messages or requests occurred.

## App lifecycle control

The target application surface has two classes of operation. Read operations are
package inventory, package inspection, and package state. Mutating operations
include verified-artifact install, `launch`, `focus`, `close`, `minimize`,
`restore`, `stop`, `uninstall`, `clear-data`, `grant-permission`, and
`revoke-permission`. Every mutating request must hold a live device lease and
must carry explicit confirmation. Install additionally records an artifact
reference, checksum, package identity, version information when available,
and the post-install package-state verification. The artifact authority owns
the APK and release meaning; device-control owns only the bounded install and
verification operation.

**Current implementation boundary (2026-11-02):** Android flows now have a
separate `install-artifact` step. It requires `artifact_ref` and the expected
fully-qualified `package` in step arguments, plus optional `version_name`.
`device-control flow run --confirmed` supplies one-shot confirmation outside
the replayable flow definition. Capability discovery advertises this step only
for the `android-adb` strategy; other app-lifecycle providers do not claim
immutable Android artifact support. Device Control resolves the producer's exact
immutable reference, checks descriptor identity, package/version and APK
checksum, stages only bounded verified bytes in a private temporary file, and
inspects the compiled APK manifest with the Android SDK's `aapt`. The embedded
package name, version name and version code must match the descriptor before
the staged APK can reach the lease-owned install path. Device Control then
revalidates the lease, sends the install through the Android strategy, and
requires matching installed package/version state. The flow chapter and audit
details retain the immutable ref,
producer/APK checksums, expected/observed version and verification result;
they do not retain the staging path.

`scenario-to-android` owns the retained APK/AAB pair and exposes exact-ref
metadata and APK-byte endpoints. Device Control's HTTP consumer resolves the
scenario through api-core discovery and independently checks the downloaded
APK length and SHA-256 against the producer descriptor, then checks embedded
manifest identity before installation. The existing flow
`install` step remains for explicit local developer workflows; it accepts a
host path and is not evidence of verified-artifact installation. The producer
endpoints follow the scenario's existing plain JSON operator API and add no
separate authentication layer. The producer API binds to loopback, and both
artifact routes reject requests stamped by the network-facing UI proxy. Runtime
checks confirmed 403 from the UI proxy and loopback-only listening. This is a
local-operator boundary, not route authentication.

Physical install passed on Moto G7 Android 10 (serial `ZY226TG2BM`) using exact
immutable ref `android-debug:a4571098c6ec6ce4a12739faa287a2070367ee4761ee5304b3a88bd325852571`.
The response verifies APK SHA-256, package `com.vrooli.devicecontrol.capture`,
version `1.0.0` and post-install package state. Flow
`1d5c512e-26e6-46cb-bc58-2ee139df3eeb` is the retained run evidence. The APK
is debug-only, signing continuity is unverified, and no TV install has been
performed through this flow. After the embedded-manifest gate was added, a
managed Device Control restart and confirmed reinstall on the same exact Moto
G7 also passed; audit `62f101f5-66d9-4667-8fdb-4aa026659cc7` records the APK
digest, package, version code/name and post-install verification. The companion
was not launched and no projection/audio prompt was requested.

The prior live boundary (2026-09-17) remains: governed network-ADB
onboarding, live capability probing, `device state`, and verified `package-state`
are implemented and proven live against an Android TV (a SmartTV 4K at
`192.168.1.158:5555`): onboarding publishes `app-lifecycle`, and `launch`/`stop`
complete under lease with audit receipts. `package-state` reports a verified
`installed` flag and `version` from `pm list packages`/`dumpsys package`, not a
canned reply. Still in progress: the public CLI does not yet expose the full
package inventory/inspect surface, and live install/uninstall/clear-data have not
been exercised against a TV (destructive on an owner device without a vetted
artifact). This section is the target contract that implementation and
conformance must earn; it is not a claim that every connected device supports
every operation today.

Package names are validated as fully-qualified identities. Executable paths,
shell fragments, arbitrary ADB arguments, and implicit package selection are
refused. Launch must identify the package explicitly and verify that the
requested package became the foreground package when the target can expose
that state. A successful install or launch is never inferred from an exit code
alone.

The control plane requires both an available `app-lifecycle` declaration and
the typed `strategy.AppLifecycle` implementation. A declaration without an
executable adapter returns a typed unavailable/unsupported result. Every
attempt receives a command ID and an audit record; lifecycle attempts do not
claim evidence-backed completion without a separate verification step.

### Android ADB transport profiles

The Android adapter may use trusted USB, classic authorized TCP ADB (usually
port 5555), or Android Wireless Debugging/TLS. A directly-addressable endpoint
(the common case for an Android TV or TV box) is onboarded with `device-control
device onboard-network --endpoint host:port`, which connects, confirms the
endpoint is an authorized device, derives the durable identity from the hardware
serial, persists the endpoint-bound transport profile, and probes live
capabilities. A raw `adb connect` is useful for diagnosis but is not the
supported product boundary because it bypasses identity, lease, audit, and
stale-endpoint checks. An unselected transport resolves to the device's current
governed transport — USB for a USB device, the verified endpoint-bound strategy
for a promoted phone or network-onboarded TV; the ambient ADB server is never
used for a device that has a registered governed transport. Select `--transport`
explicitly to override.

Local Android Virtual Devices use an identity derived from the emulator's AVD
profile path and Android installation ID. Device Control resolves that identity
to the current ADB transport before native operations. An ordinary stop and
start can change the console port while retaining the same target, lease and
evidence history. Copies at different profile paths and installations with a
different Android installation ID get distinct targets. An emulator that has
yet to provide identity evidence or is present on multiple indistinguishable
transports stays unavailable for control.

Existing emulator targets identified only by a console port remain readable as
historical records. Their leases cannot drive a current emulator. The recorded
port alone cannot establish which AVD should own the older evidence.

## Step kinds and what they require

The mandatory floor is identity plus declaration. Every device step below is
capability-gated; a screenless or read-only transport is valid and simply has
fewer executable steps.

### `device.*`

| Step | Requires |
|---|---|
| `device.observe` | `screenshot` |
| `device.tap` | `input` |
| `device.swipe` | `input` |
| `device.long-press` | `input` |
| `device.double-tap` | `input` |
| `device.drag` | `input` |
| `device.fling` | `input` |
| `device.pinch` | `input` + `multi-touch` |
| `device.scroll-to` | `semantic-tree` or a resolver rung |
| `device.type` | `input` |
| `device.key` | `input` |
| `device.record` | `screenshot` or `native-recording` |
| `device.install` | `app-lifecycle` |
| `device.launch` | `app-lifecycle` |
| `device.share` | `app-lifecycle` |
| `device.stop` | `app-lifecycle` |
| `device.uninstall` | `app-lifecycle` |
| `device.permission` | `permission-control` |
| `device.network` | `network-control` |
| `wireless-debugging` / `wireless-debugging-assert` | `wireless-debugging` over authorized USB |
| `device.orientation` | `orientation` |
| `device.clipboard` | `clipboard` |
| `device.push` / `device.pull` | `file-transfer` |
| `device.logs` | `device-logs` |
| `device.property-get` / `device.property-set` | `property` |
| `device.sensor-read` | `sensor` |
| `device.media-play` / `device.media-pause` / `device.media-stop` | `media` |
| `device.media-next` / `device.media-previous` / `device.media-volume` | `media` |

### `ai.*`, `flow.*`, `wait.*`, `bas.*`

| Step | Requires | Notes |
|---|---|---|
| `ai.see` | `screenshot` + `ai-gateway` visual request kind | Requires a frame-bearing transport. |
| `ai.extract` | `screenshot` + `ai-gateway` visual request kind | Requires a frame-bearing transport. |
| `ai.verify` | `screenshot` + `ai-gateway` visual request kind | Requires a frame-bearing transport. |
| `ai.decide` | `ai-gateway` text generation | Not blocked — takes prior step results, not a frame. |
| `flow.*` | — | Executor-level. Never touches a device. |
| `wait.*` (fixed duration) | — | Executor-level. |
| `wait.*` (until target appears) | at least one resolution rung | Inherits the rung's requirements. |
| `bas.*` | `webview-attach` | Delegates to `browser-automation-studio`. |

### The `device.record` recording paths

`device.record` requires a frame or native-recording capability. It is not
available to a screenless transport such as Google Cast.

| Strategy declares | Path taken | Evidence records |
|---|---|---|
| `native-recording` | Transport's own capture (`adb screenrecord`, `simctl recordVideo`) | `method: native`, plus effective frame rate |
| `screenshot` without `native-recording` | Synthesized from the `observe()` frame stream | `method: synthesized`, plus effective frame rate |

Both are legitimate evidence. They support different claims, so the method
and the effective frame rate are structural fields on the result, not
optional metadata — a reviewer must be able to distinguish a 2 fps
reconstruction from a 60 fps native capture without opening the file. See
the provenance rule in [`../internal/SEAMS.md`](../internal/SEAMS.md#the-provenance-rule).

This fallback exists because frame-bearing devices may lack native capture;
the declaration still makes the frame prerequisite explicit.

## Resolution rungs

The target resolution ladder (`D-004`) picks the highest rung the strategy
supports. Rung requirements are capability requirements:

| Rung | Requires | Cost | Deterministic |
|---|---|---|---|
| `semantic` | `semantic-tree` | Free, local | Yes |
| `visual-anchor` | `screenshot` + a captured reference in the anchor library | Free, local | Yes |
| `vision` | `screenshot` + `ai-gateway` visual request kind | Tokens + round trip | No |

Note that **`visual-anchor` and `vision` both require a frame**. A screenless
transport can still use typed state and declared non-visual step kinds; it is
not forced to claim a visual rung. The chosen rung and its confidence are
always recorded.

## Profiles, not tiers

`OT-P0-002` says `strategy verify` reports "which capability tiers it
satisfies." **Implemented as unordered profiles rather than a linear tier
ladder, because the capabilities do not nest.**

The evidence that they do not: `ios-xcuitest` is expected to have
`semantic-tree` (high value, hard to obtain) but *not* `native-recording`
(low value, easy on other transports). A linear ladder would have to place
one below the other, and would then under-report a strategy that has eight of
nine capabilities but is missing a low-numbered one. Any ordering we picked
would be an artifact of the ordering, not of the device.

So a strategy is defined by **its capability set**. Profiles are convenient
labels for recognizable combinations, and carry no authority:

| Profile | Means | Typical use |
|---|---|---|
| `observer` | `screenshot` + `input` | Can watch and drive, but cannot manage applications. |
| `driver` | `screenshot` + `input` + `semantic-tree` | Deterministic targeting. |
| `manager` | `app-lifecycle` plus the modalities it declares | The app is under our control — install, relaunch, upgrade, remove. |
| `full` | All ten optional capabilities | Reference class. |

A strategy may match several profiles, or none. **Matching no profile is not
a failure** — it means the capability set is unusual, and the set is what
`strategy verify` reports. A profile summarizes the declared capability set;
it does not carry authority of its own.

`manager` is called out separately from `driver` because it is the profile
the delivery ramps actually need: the mobile conformance chapters
(`install_cold_start`, `process_death_restore`, `update_migration`) are all
app-lifecycle work. A `driver`-only strategy can validate a running app but
cannot run a conformance journey.

## Expected strategy matrix

**Expectation only. The probe decides.** `?` marks a genuine unknown that
implementation will resolve — recorded as unknown rather than guessed.

| Capability | `android-adb` | `android-tv-remote` | `google-cast` | `ios-simctl` | `ios-xcuitest` | `ios-mirror` | `host-desktop` |
|---|---|---|---|---|---|---|---|
| ID + declaration | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| `screenshot` | ✅ | ❌ | ❌ | ✅ | ✅ | ❌ | ✅ |
| `input` | ✅ | ✅ | ❌ | ✅ | ✅ | ✅ | ✅ |
| `media` | ✅ | ✅ | ✅ | ? | ? | ❌ | ? |
| `property` | ✅ | ❌ | ✅ | ? | ? | ❌ | ? |
| `sensor` | ✅ | ❌ | ✅ | ? | ? | ❌ | ? |
| `pairing` | ❌ | ✅ | ❌ | ❌ | ❌ | ❌ | ❌ |
| `push` observation | ❌ | ❌ | ✅ | ❌ | ❌ | ❌ | ❌ |
| `semantic-tree` | ✅ | ❌ | ❌ | ✅ | ✅ | ❌ | ? |
| `app-lifecycle` | ✅ | ❌ | ❌ | ✅ | ✅ | ❌ | ? |
| `permission-control` | ✅ | ❌ | ❌ | ✅ | ⚠️ | ❌ | ➖ |
| `network-control` | ✅ | ❌ | ❌ | ⚠️ | ❌ | ❌ | ✅ |
| `orientation` | ✅ | ❌ | ❌ | ✅ | ✅ | ❌ | ➖ |
| `clipboard` | ✅ | ❌ | ❌ | ✅ | ? | ? | ✅ |
| `file-transfer` | ✅ | ❌ | ❌ | ✅ | ✅ | ❌ | ✅ |
| `native-recording` | ✅ | ❌ | ❌ | ✅ | ❌ | ❌ | ✅ |
| `device-logs` | ✅ | ❌ | ❌ | ✅ | ✅ | ❌ | ✅ |
| `webview-attach` | ✅ | ❌ | ❌ | ✅ | ✅ | ❌ | ✅ |
| **Expected profile** | `full` | `remote` | `cast-state` | `driver`+`manager` | `driver`+`manager` | `observer` | `manager` |

Legend: ✅ expected · ❌ expected absent · ⚠️ partial · ➖ not meaningful · ? unknown

Notes on the non-obvious cells:

- **`ios-xcuitest` / `permission-control` — partial.** WebDriverAgent can
  respond to a permission prompt when it appears, but cannot pre-grant or
  revoke the way `adb pm grant` or `simctl privacy` can. A flow that needs a
  known starting permission state must reinstall.
- **`ios-xcuitest` / `native-recording` — absent.** `simctl recordVideo` is
  simulator-only. Physical iOS has no equivalent, which is the single
  strongest justification for the synthesized fallback.
- **`ios-simctl` / `network-control` — partial.** No `simctl` equivalent;
  conditioning happens on the host, so it affects the whole simulator rather
  than one app.
- **`ios-mirror` — visual/input only, by design.** Mirroring exposes pixels and
  synthetic HID. Everything else is `unsupported` rather than `unavailable`:
  no action makes a semantic tree exist over a mirroring session
  (`../internal/ERROR-HANDLING.md`).
- **`host-desktop` / `semantic-tree` — unknown.** Depends on whether the
  platform accessibility API (AT-SPI on Linux) is reachable and populated for
  the target application. Genuinely varies per app; the probe must answer it
  per target rather than per strategy.

## What `strategy verify` reports

| Field | Content |
|---|---|
| Identity/declaration conformance | Pass or fail. The only mandatory gate. |
| Declared capabilities | What `describe()` claimed. |
| Interface conformance | Whether each declared modality has its matching strategy interface. `observe-interface` and `actuate-interface` are structural checks; verification does not call `Observe` or dispatch input. |
| Delta | Declared-but-unimplemented interfaces, reported per capability with the missing prerequisite. |
| Executable step kinds | Derived from the step tables above. |
| Available resolution rungs | Derived from the rung table. |
| Matched profiles | Zero or more. Informational. |

`strategy verify` may call `Describe`, which can perform adapter-specific
capability probes. It never captures through `Observe` or dispatches through
`Actuate`: the earlier “neutral” pointer and `ENTER` probes were not neutral
across transports and could change the active screen. Verify reports the
adapter's declared capabilities and implemented interfaces, not proof that a
live target can currently perform those actions. Use an explicitly authorized,
lease-scoped task for live behavior evidence.

A non-empty delta is the finding the suite exists to produce. The realistic
cause is not malice: an adapter author copies a richer strategy's declaration
and does not notice that one capability never worked on their transport.

## Registry consistency

**Every capability in this registry is exercisable by some flow construct, and
every construct's requirement names a capability in this registry.** That
round-trip is the property this document exists to hold (`D-012`), and it is
checkable: a capability nothing exercises can be declared and probed but never
proven, and a construct requiring an unlisted capability cannot appear in a
gap report.

Exercisable covers three mechanisms — a step **requires** it
(`device.install` → `app-lifecycle`), a resolution **rung** requires it
(`semantic` → `semantic-tree`), or a step's execution **path** selects on it
(`device.record` → `native-recording`). Checking only the first would flag
`semantic-tree` and `native-recording` as orphans, and they are not.

| Capability | Exercised by | Mechanism |
|---|---|---|
| `semantic-tree` | `semantic` rung | rung |
| `app-lifecycle` | `device.install` / `install-artifact` / `launch` / `stop` / `uninstall` | step |
| `permission-control` | `device.permission` | step |
| `network-control` | `device.network` | step |
| `wireless-debugging` | `wireless-debugging` / `wireless-debugging-assert` | step |
| `orientation` | `device.orientation` | step |
| `clipboard` | `device.clipboard` | step |
| `file-transfer` | `device.push` / `device.pull` | step |
| `native-recording` | `device.record` | path |
| `device-logs` | `device.logs` | step |
| `webview-attach` | `bas.*` | step |

Two mismatches surfaced while first assembling the registry. Both are now
closed, and the registry, the step vocabulary, and `OT-P0-001` agree on the
same ten optional capabilities.

1. **Five capabilities had no step verb.** ✅ **Resolved 2026-08-10.**
   `network-control`, `orientation`, `clipboard`, `file-transfer`, and
   `device-logs` were declarable but unreachable. `device.network`,
   `device.orientation`, `device.clipboard`, `device.push` / `device.pull`,
   and `device.logs` joined the vocabulary in
   [`../concepts/DOMAINS.md`](../concepts/DOMAINS.md); see `D-012` for the
   rule this established.

2. **`bas.*` required a capability the PRD did not list.** ✅ **Resolved
   2026-08-10.** Attaching to an application WebView requires
   debuggable-WebView access, which was absent from `OT-P0-001`'s original
   nine. `webview-attach` was added to the PRD and to `DVC-P0-001`, making
   ten. Without it, `bas.*` steps would have had no declarable prerequisite
   and would have failed at execution instead of appearing in the
   pre-execution gap report — precisely the failure `OT-P0-005` exists to
   prevent.

## Cross-References

- [`../concepts/DOMAINS.md`](../concepts/DOMAINS.md) — the `strategies` and `flows` domains
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — the `Strategy`, `CapabilityProber`, `Recorder`, and `TargetResolver` seams
- [`../internal/ERROR-HANDLING.md`](../internal/ERROR-HANDLING.md) — `unavailable` versus `unsupported` for a missing capability
- [`../internal/DECISIONS.md`](../internal/DECISIONS.md) — `D-001`, `D-002`, `D-004`, `D-009`
- [`../guides/adding-a-strategy.md`](../guides/adding-a-strategy.md) — implementing against this registry, and reading a `strategy verify` report

The session authority is the read-only control-plane command
`vrooli host desktop-session --session-id <id> --peer-pid <pid> --json`.
It checks logind user/type/activity/lock state and exact process cgroup membership,
with a process start-time check against PID reuse during inspection. Missing or
ambiguous facts fail matching. These observations are not a grant, and the helper
continues to enforce signed lease authority separately. No unlock or host repair
is performed. The helper bootstrap must still supply the authenticated session
ID and X cookie; managed startup is not implemented by this probe.

## Lifecycle-managed helper bootstrap

The `desktop-helper` sidecar builds `api/cmd/desktop-helper` and is enabled only
when `DEVICE_CONTROL_DESKTOP_HELPER_CONFIG` is set. Use the ordinary scenario
lifecycle to launch it. Its process guard rejects direct unmanaged execution.
Unavailable or locked bootstrap retries without claiming capture/input readiness.

The private JSON config has these fields: `version` (1), `surface` (shared
SurfaceRef for the local Bridge host), `session_id`, `display` (number),
`xauthority_file`, `public_key` (base64 Ed25519 public key), `grant_status_file`,
and `state_directory`. All paths are absolute. Config, Xauthority and grant status
must be regular files owned by the helper user with no group/other permissions;
symlinks and oversized files are refused. State lives in a private directory.
The helper selects only the exact local display's MIT cookie and rejects
conflicting matching records.

The admission owner provisions the public-key pin and publishes grant status as
`active` grant IDs, `observed_at`, and `expires_at`; status spans at most one
second and stale/missing status denies authorization. The helper contains no
private signing key. The publisher uses atomic private files, refreshes every
250 milliseconds, excludes competing writers, and clears grants on exit. The
owner snapshot checks existing leases and caps status expiry at lease expiry.
Owner provisioning uses the shared credential authority for the private signing
seed and writes only the public pin to the helper configuration. Reprovisioning
retains the key; a lost credential with an existing pin refuses automatic
replacement. Lifecycle wiring is still unfinished.
An exclusive lock serializes helper bootstrap. A stale socket is removed only
under that lock after a refused connection; an active listener is not displaced.
Private `registration.json` identifies the new helper generation, initial epoch,
session, surface and local socket for the admission owner. It is not a public
surface descriptor or proof of capture/input permission.

The helper persists the accepted grant ID with its lease, never the bearer token.
Lease maintenance checks that ID against current owner revocation state and
checks native login/lock state even when the client is idle. Revocation, missing
status, expiry, or failed session verification revokes the lease and attempts to
release held input. Failed release remains durable for cleanup retry. The Xvfb
integration test verifies button release after grant revocation without a further
helper request; physical lock/revocation acceptance remains required.

Local desktop admission now has an internal Unix-peer owner that signs grants
only after acquiring the existing device lease. Ordinary device/flow sessions
and desktop grants share that exclusion. Actor identity comes from the kernel
peer, and kill/release/expiry revoke the grant. Public SessionService actor
strings do not authorize this path. Protected helper registration is resolved
against current durable epoch and generation. The grant-status publisher is
implemented and tested, as is credential-backed configuration provisioning.
The local owner IPC/proxy is implemented; configured X11 observation launch is now verified.

The API starts optional desktop owner provisioning/publication when
`DEVICE_CONTROL_DESKTOP_OWNER_CONFIG` names a private JSON file. Its fields are
`device_id`, `helper_config_path`, and `helper` (the helper configuration above,
with `public_key` omitted). For Portal access, pin the signed-in account using
[Wayland desktop confirmation](../guides/portal-desktop-owner.md) or set
`operator_subject` during provisioning. Without either, web admission is denied. Observation requires `device-control:read` and
control additionally requires `device-control:write`. The owner checks the
subject and token expiry independently of the local socket peer. On Wayland,
set `helper.wayland_backend` to `gnome` or `kde` and omit `xauthority_file`.
Keep compositor consent with the signed-in desktop user.

Set the lifecycle sidecar's
`DEVICE_CONTROL_DESKTOP_HELPER_CONFIG` to that `helper_config_path`. Configuration
failures remain optional availability failures and retry every five seconds.
API shutdown cancels publication before closing the database. The owner mounts
`DesktopOwnerService` only on private `desktop-owner.sock` beside the bootstrap
file. Every request checks kernel peer identity. Open acquires the existing
device lease, publishes its grant before contacting the helper, and keeps the
helper token server-side. Observe/Act require exact session references; Stop
releases helper input and owner exclusion. Failed Open rolls back exclusion.
Normal lifecycle startup with both configuration variables absent is verified;
configured X11 helper launch and observation are now verified.

On the live swarminator X11 session, the managed owner/helper completed
observation-only Open/Observe/Stop and captured a valid 1920×1080 PNG. Stop
left no active grant or helper lease. This establishes live managed capture,
not physical input or full platform acceptance. GDM empty-display Xauthority
records are accepted as cookie wildcards; the destination remains the explicit
Unix display and kernel-peer/logind session binding. Conflicting cookies fail.

The installed CLI exposes `device-control desktop open|observe|act|stop`.
Each command requires `--socket /absolute/path/desktop-owner.sock` and
`--request request.json`; the request uses the canonical DesktopOwnerService
message for that operation. Open names `surface`, `ttl_seconds` (1–600), and
`control` (false for observation only). Observe/Stop name the returned `session`;
Act additionally names `command_id`, `geometry_revision`, and typed `action`.
Observe requires `--output capture.png`, creates a new0600 file, and omits pixels
from `--json` output. Existing output files are never overwritten. The installed
CLI completed live1920×1080 X11 observation and Stop through the configured
owner. CLI native pointer acceptance is now verified against a disposable X11 fixture.

Physical X11 pointer acceptance through the installed CLI verified movement,
one native press/release pair for a duplicated click command, identical durable
receipts, pointer restoration and successful Stop. The fixture was verified
under the pointer before clicking and destroyed afterward. No active grant,
helper lease or pending cleanup remained. Keyboard/Unicode/semantic and broader
platform acceptance remain incomplete.

DesktopOwnerService.Describe returns the protected desktop surface/OS-session
identity over authenticated local IPC. It performs no capture or lease
acquisition. Catalog capability facts remain unknown until owner admission.
Portal can consume this projection with server-side
`PORTAL_DESKTOP_OWNER_SOCKET`; the socket and helper authority are not exposed
in the surface descriptor. Live Portal catalog discovery is verified; opening
and routing a desktop session from Portal remains unfinished.

For browser-mediated access the protected owner bootstrap pins
`operator_subject`. A forwarded `Authorization: Bearer` token must verify
through the shared owneridentity validator, match that subject, and carry
`device-control:read`; control Open/Act also require `device-control:write`.
The lease actor is the verified account and helper expiry cannot exceed token
expiry. Invalid forwarded credentials never fall back to local Unix authority.
Omitting the bearer cannot reuse an account-bound session. The bare local CLI
path remains kernel-peer authenticated. Portal browser session routing and
live account enrollment are still unfinished.

Account-mediated desktop operations use the distinct DesktopAccountService
namespace. It requires a bearer credential even on the local Unix transport,
then applies the configured operator pin and scope checks. An older owner
that only exposes DesktopOwnerService cannot accept these requests. Portal
DesktopSessionService forwards through this account namespace with no-store
responses and bounded requests; local CLI commands retain OwnerService.
Portal login/session UI and live authorized browser validation remain pending.

## Observed foreground assertions

The `assert-foreground` flow step compares its bounded `target` application
identity with a fresh `StateReader` foreground observation. It never launches,
replays input, or treats launch acknowledgement as success. Unknown/unavailable
foreground state fails. A bounded retry budget repeats reads only, using the
normal step deadline. This permits native app entry to be a terminal assertion
in a reusable flow without requiring a particular app's text to be stable.
Use a separate redacted observation to establish what actually rendered.

Example step: `{"id":"actual-app","kind":"assert-foreground","target":"org.smarttube.stable","timeout_ms":12000,"retry_budget":3}`.
The visible-surface gate and normal failure-frame privacy policy apply. A passed
foreground check establishes the selected app, not media playback, authentication
or complete app readiness. Unsupported transports must report the missing state
rather than substituting a command acknowledgement.

### Checked Home selection and device restart

`home-set` is a typed app lifecycle operation. Its package is the desired Home
application; `value` is the expected previous Home component from fresh device
inspection. The owner requires a confirmed held lease and an unlocked, lit
screen, resolves the active Android user and a real HOME activity for that
package, compares the previous default, then invokes Android's supported Home
selection command. `home_verified` requires matching readback. A command's
`Success` without matching readback is an uncertain effect that requires fresh
inspection, never an automatic retry. Stock launcher packages stay enabled.
The result retains previous/current Home components and Android user identity.
Home inspection now explicitly resolves the active Android user.

A flow may also contain `home-set` with `target` as the package and
`arguments.value` as the expected prior component. It requires
`require_unlocked: true` and zero flow/step retries. The existing direct
`device app --operation home-set --package … --value … --lease … --confirmed`
command is suitable for a checked selection or restoration. UI selection is
preferred when it persists on the OEM device.

`restart-device` uses a separate typed adapter seam and `device-restart`
capability. The Android capability probe reads boot-complete state; executing
it requests one restart of the exact bound ADB target. It accepts no target,
arguments, boot modes or retries, must be the only step of an unlocked flow,
and cannot be promoted as an outcome-verified saved flow. Its passed chapter
means the restart request was accepted, not that boot completed. Reconnect the
same durable device and independently verify Home/foreground/visible state.
The owner does not automatically retry a restart with an uncertain effect.

`assert-foreground` is also accepted as a terminal saved-flow assertion. A
launch acknowledgement remains insufficient for promotion. Device readiness,
visible rendering and media playback remain separate claims.

`home-state` is a read-only, lease-owned app query. It separates effective Home
resolution, each HOME activity's priority and current-user enabled setting,
and the selected Home role when readable. Missing role facts remain unknown.
Only the bounded Home facts are returned; raw package/role dumps are not exposed.

`accessibility-state` is another read-only, lease-owned app query. `package`
and `value` identify one service's installed application and class. It reads
the active Android user's configured service list and accessibility enabled
setting, returning only that target's exact component and configured/enabled
booleans. Recognized active-user runtime dumps can additionally report bound,
binding and crashed state; unrecognized facts remain absent. An empty Bound
services set proves absence; a vendor dump without exact service identities
cannot prove this target is bound. UI automation activity is reported separately
when its dump format is recognized. Unknown configuration fails with no invented
false value. This query changes no services and returns no other service names,
raw dumps or screen contents. Permission, binding and Home behavior are separate
claims.

`foreground-state` retains independent top-resumed/activity and focused-window
components, boot count and uptime when readable. It explicitly reports a
package disagreement instead of declaring one physical screen from it. Raw
task/window contents are never returned. Foreground assertions and ordinary
state prefer an explicit top-resumed activity, then a unique legacy resumed
package. Window focus is a fallback only when resumed activity is unknown;
a stale focused window must not replace a known resumed app. Ambiguous legacy
resumed packages remain unknown.

`app-status` queries an optional app-owned provider at the fixed URI
`content://<exact-package>.vrooli.status/state`, scoped to the active Android
user. It accepts at most 32 strictly validated metadata rows; duplicate keys,
invalid values and unrecognized output fail closed. The app owns this provider's
semantics and access protection. No arbitrary URI, write or screen-content
query is exposed. An absent provider remains unavailable. Launcher-specific
Home behavior stays in Portal rather than this adapter.

`performance-state` reports exact-package Android graphics counters and, when a
unique SurfaceView is available, presentation frame rate over at most the last
five seconds of available timestamps, interval p95,
and slow intervals. It reports the age and window of the presentation samples;
stale or ambiguous surfaces do not produce an active frame rate. Graphics
counters are cumulative since the reported start time, so compare snapshots only
when that start time matches. These measurements describe Android presentation,
not independently measured physical display output. Sampling itself has a cost;
compare a baseline and a capture interval under the same workload. Some apps do
not expose a SurfaceView or graphics counters, and that is an observation gap.

`process-state` returns at most three
recognized exact-package process exits on supported Android versions: process
identity, timestamp and whitelisted numeric reason. Private descriptions and
trace paths are excluded; absent/unrecognized history stays unknown.

For an app that has exited, `device-logs` with target `crash` and the exact
package in `arguments.package` selects its Java crash blocks from at most 500
recent crash-buffer records. PID reuse and prefix package collisions are
excluded before the normal evidence capture path, whose reference records whether redaction was requested. No matching record is not
proof of no crash: older exits, native crashes and OS process kills remain
unknown. The ordinary live PID log path is unchanged.

`package-enabled-set` is a direct app operation for a separately authorized
package configuration or exact restoration. `value` is `default`, `enabled` or
`disabled-user`; `expected_value` is the observed prior setting from the same
set. It requires the existing confirmed lease and an unlocked, lit device,
verifies exact package installation for the active Android user, compares the
prior state and reads the result back. Unknown/stale state stops before mutation.
No raw command, component disable, arbitrary boot mode, uninstall or data clear
is accepted by this operation. It has no automatic retry. Restoring original
`default` uses Android's DEFAULT state, rather than inventing explicit ENABLED.

This capability's implementation does not authorize disabling a TV system app.
The TV Home rollout must choose that route explicitly, retain original states,
rehearse exact restoration and qualify the TV services affected before adoption.
