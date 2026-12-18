# Decisions — Device Control

Use these decisions to resolve conflicts between code, guides and former product plans. The [product contract](../../PRD.md) defines the user outcomes. [Progress](PROGRESS.md) records evidence. [Open problems](PROBLEMS.md) identifies missing qualification.

## Decision Log

| ID | Date | Decision | Revisit Trigger |
|---|---|---|---|
| D-000 | 2026-12-17 | Document the operations users can exercise. | A new reader or deployment needs its own guide. |
| D-001 | 2026-08-10 | The strategy contract requires stable identity and a declaration; observation, input, media, properties, and other modalities are optional and probed. | A transport needs a mandatory interface beyond identity and declaration. |
| D-002 | 2026-08-10 | Capabilities are probed, never inferred from device kind. | Never — this is the scenario's core honesty property. |
| D-003 | 2026-12-17 | One scenario owns browser and device execution. Preserve domain-specific operations and external test references. | Another runtime can prove equivalent effects, isolation and evidence. |
| D-004 | 2026-08-10 | Target resolution is a ladder, not a strategy choice. | A fourth rung appears, or rung ordering stops holding. |
| D-005 | 2026-08-10 | All inference goes through `ai-gateway`; the generated `locate.visual` role unblocks the vision rung without reversing the boundary. | A fourth inference transport or a change to the gateway's provider-neutral contract. |
| D-006 | 2026-08-10 | Leases are P0, not a later refinement. | Never while any single-session strategy exists. |
| D-007 | 2026-12-17 | Humans and agents use the same owner through Studio, CLI, API or governed programs. | A capability lacks an appropriate caller surface. |
| D-008 | 2026-08-13 | `vrooli-bridge` owns reach and the short-lived device-lease authorization record; this scenario owns lease semantics and operation. Device-scoped bridge dispatch requires a matching held lease record and is audited on refusal. | Bridge changes its fleet model, or a device class fits neither side. |
| D-009 | 2026-12-17 | Label recorded interactions, native video and reconstructed frame sequences separately. | A new source of evidence has different reliability or privacy properties. |
| D-010 | 2026-08-10 | A capability gap report is a successful response, not an error. | Never — making it an error would hide the scenario's most common honest answer. |
| D-011 | 2026-08-10 | Errors carry identifiers and reasons, never device content. | Never — this is a redaction bypass, not a style preference. |
| D-012 | 2026-08-10 | Every declared capability is exercisable by some flow construct. | Never — an unexercisable capability is an unfalsifiable claim. |
| D-013 | 2026-08-13 | Scenario to Android proves the generated application. Device Control tests the provider. | A device capability cannot be exercised without a specific application. |
| D-014 | 2026-09-06 | Keep the native desktop adapter in the lifecycle-managed Go helper and do not add Terminator as a runtime dependency. | A pinned Terminator release must expose a supported, embeddable adapter boundary with equivalent helper-owned identity, lease/session checks, and packaging evidence. |
| D-015 | 2026-09-17 | Treat Android TV and TV boxes as first-class Android targets of `android-adb`, with controller-owned network transport profiles and owner-asserted composition with Cast/Android TV Remote. Application install and launch stay behind the same lease, artifact-identity, capability-probe, audit, and postcondition gates as phone control. | A future Android transport or vendor API provides a stronger identity and application-control contract without weakening the common strategy boundary. |
| D-016 | 2026-11-09 | Cast, Android TV Remote and ADB-over-network are transports of one TV. A same-host candidate is confirmed explicitly (`device relation-confirm`, or `onboard-network --attach-to`); the non-ADB identity stays canonical; model disagreement refuses unless forced. | A transport offers a hardware claim shared with Cast, making confirmation automatic and safe. |
| D-017 | 2026-11-09 | One-call verbs (`screenshot`, `record`, `open`) own wake and evidence download; capture gaps and failures always carry `next_actions`; `device list` is compact by default. | A verb needs a side effect the owner has not authorized (for example Home), or callers need the full inventory by default. |
| D-018 | 2026-11-09 | Inventory reconnects an absent network ADB endpoint once, gated by a 60 s backoff per device; a display name resolves without inventory only when freshly observed and available. | A transport reports presence cheaply enough to poll, or name collisions make cached resolution unsafe. |
| D-019 | 2026-11-09 | Governed programs use typed service operations for capture and launch. | A new verb needs a different binding. |
| D-020 | 2026-11-09 | Owner-held resources with a fallible close (pairing handshake, native recording) share one explicit protocol: open, closing, uncertain; an uncertain close is never replayed. | A third owner needs a retry-from-uncertain policy. |
| D-021 | 2026-11-09 | Executable specifications of user journeys are Gherkin `.feature` files run by `internal/testutil/gherkin` (`TestFeatures`); unit-level Go tests remain for pure functions and fixtures too rich for plain steps. | A maintained Gherkin framework is approved as a dependency and replaces the in-repo runner. |
| D-022 | 2026-11-09 | The lifecycle provider declares `OPERATION_DURABLE` fence persistence, reports not-drained while owner quiescence is owed, and serves `/health` and `/api/v1/health` behind a closed fence. | The shared `api-core` lifecycle provider replaces the local one. |
| D-023 | 2026-11-09 | Hands-free unlock: when a swipe does not unlock a locked phone, `screen ready` (and so every one-call verb) uses the device's own active unlock profile; a profile whose last outcome was wrong, failed or unconfigured is never retried automatically. Lock-screen security settings are never changed. | A stronger unattended-unlock mechanism (for example a trusted-place or trusted-device policy the owner configures) replaces the PIN path. |
| D-024 | 2026-11-09 | "Try an app on a phone" is one verb (`device install --apk --open --screenshot`, RPC `InstallApp`) and one program (`device-control.check-app`); `check-app` also covers screenshot-only and the install-free TV path. The separate `observe` and `open-app` programs were folded into it. | Programs need recording or log capture, or a second program shape (then reinstate `observe`). |
| D-025 | 2026-12-05 | Device agent inference defaults to the local source and local-only profile. Explicit own-key or Vrooli-credit requests carry the caller bearer and source-scoped consent receipt to AI Gateway; the gateway alone authenticates, validates consent, selects providers, and bills. Never expose provider/model identifiers or silently cross funding sources. | Gateway source/consent contract changes or Device Control gains a verified first-party caller identity and consent exchange. |
| D-026 | 2026-12-17 | Studio opens locally without account setup. | A new ingress path changes which caller is local. |
| D-027 | 2026-12-17 | The viewer can leave and rejoin without changing the controller or closing the target. | New streaming transports have their own termination rules. |
| D-028 | 2026-12-17 | Approvals pin an execution revision and its allowed targets. | Adding shared or editable schedules changes review scope. |
| D-029 | 2026-12-17 | Sell an isolated verification outcome. | A future offer needs broader access or variable charges. |
| D-030 | 2026-12-17 | A saved desktop pairing can outlive many helper launches. | Another platform takes over process ownership. |
| D-031 | 2026-12-17 | Execution substrates are declared, not assumed. A strategy names the substrates that can host it (`Declaration.Substrates`); placement resolves them against a fleet inventory and reports local, remote or unsupported with explicit gaps and consent. No implicit machine substitution, and no evidence-class upgrade when a weaker substrate is chosen. `vrooli-emulator` is removed; its intended work belongs to Device Control and `scenario-to-desktop`. | A substrate cannot be named declaratively, or a caller needs a capability with no honest substrate to host it. |
| D-032 | 2026-12-17 | A device verb runs on a trusted node through the Bridge dispatch gate as typed `{scenario, verb, args}` tokens (`DispatchService` → `RunsService`), never a shell string. A device-scoped verb carries the device id and the short-lived lease token; Device Control stays the authority for lease semantics. A remote request is refused when dispatch is unconfigured, never run locally. | Bridge changes its dispatch contract, or a device transport needs an out-of-band channel dispatch cannot carry. |
| D-033 | 2026-12-17 | A dispatched verb is the qualified `device-control <command>` Bridge manifest vocabulary. A node-scoped inventory verb is declared in the dispatch manifest and exempt from the lease gate; every other device-control verb is device-scoped by default. Device Control registers the short-lived reach record with Bridge (`HoldDeviceLease`/`ReleaseDeviceLease`) around a device-scoped dispatch, keyed by the device's cross-node reach id. `RemoteDeviceState` reads a remote device and screenshot capture routes a remote device automatically (fetching the produced artifact's bytes back from Bridge). | A verb needs a lease but has no device, or a device has no stable cross-node identity. |
| D-034 | 2026-12-17 | A routed actuation is authorized by a lease the node verifies against Bridge's reach record (`GetDeviceLease`), not a session the node holds; a locally invoked actuation still needs a local session. The node never trusts an unverifiable assertion. | Bridge exposes no lease read, or the node cannot reach Bridge. |

## Decision Details

### D-000 — Keep one user contract

The documentation index follows the [product](../START-HERE.md). Link to the
owning implementation for technical limits, flag unqualified integrations and
keep environment-specific proof in the work record.

### D-001 — Identity and declaration are mandatory; modalities are optional

Every strategy supplies stable identity (`ID()`) and `Describe()`. Observation,
input actuation, media, properties, sensors, and other modalities are optional
interfaces backed by the declaration and an inventory-time probe.

*Why this size:* a screenless transport such as Google Cast can provide media
and property control without claiming a frame or input channel. Requiring
those modalities would exclude useful transports and make capability claims
less honest. Shared capabilities are composed from the interfaces each
transport actually implements.

*Rejected alternative:* require observation and input. It would exclude
screenless media transports and incorrectly imply that every useful device has
a visual surface.

### D-002 — Capabilities are probed, never inferred from device kind

A capability that cannot be proven at probe time is `unavailable` with a
named prerequisite and next action.

*Why:* the failure this prevents is a release gate believing a device
validated something it never ran. "Android phones usually have X" is not
evidence about *this* phone right now.

### D-003 — Keep the target and the action explicit

Device Control owns the isolated browser, shared Chrome, device targets and
WebViews. A surface names what a caller may operate. Browser element references
expire with the observation. Native input uses the current display and lease.
A WebView attachment also binds an application and transport. Preserve the
distinction through execution, recording and review.

A live action goes straight to its owner. A recorded demonstration produces
a draft. A saved program binds typed steps to the selected surfaces. Repository
workflow files stay with their scenarios. Device Control's [browser compiler](../../api/browser/automation/compiler)
interprets the existing file vocabulary and Workflow Health owns safe selection.
Moving a Library reference cannot move the underlying file.

### D-004 — Target resolution is a ladder, not a strategy choice

`semantic` → `visual-anchor` → `vision`, highest supported rung wins, rung
and confidence always recorded.

*Why:* this is the mechanism that makes "shared capabilities work on any
strategy" true rather than aspirational. Vision is the universal fallback;
semantics are the fast, free, deterministic path. The flow author writes
intent once and does not choose — the strategy's declared capabilities
decide. Recording the rung is what lets a reviewer tell a proven result
from an inferred one.

### D-005 — All inference goes through `ai-gateway`

The `flows` domain sends visual understanding through the generated
`InferenceService` Connect client using role `locate.visual`. The caller
owns frame downscaling and the conversion from canonical normalized bounds
back to device coordinates. If the route is unavailable, the flow reports a
typed unavailable disposition or uses an existing visual anchor; it never
reaches for a provider client.

Model choice, provider credentials, metering and routing remain with the
gateway. A detector or planner returns a proposal. The execution owner checks
the target and permission again before acting.

### D-006 — Leases are P0, not a later refinement

*Why:* several strategies are physically single-session. Without a lease,
two consumers do not collide loudly — they interleave and quietly corrupt
each other's evidence. That is the hardest class of failure to diagnose
after the fact, and retrofitting exclusivity into an executor that assumed
it was free is expensive.

### D-007 — Keep interfaces useful on their own

The human entry point is Studio. Agents can observe and act through the CLI,
the governed program surface and their signed browser tools. All routes use
the same ownership and privacy checks. The [portable verification client](../../verification)
needs only its service offer, endpoint and approved job parameters.

### D-008 — `vrooli-bridge` owns reach; this scenario owns operation

A phone is modelled in bridge as an *attached device*: a fleet member that
does not run the bridge agent and is reachable only through a host node.

*Why the split:* bridge's value is being the single answer to "what do I
control and may I." Putting a second device registry here would split that.
But if bridge also held ADB, WebDriverAgent, and mirroring logic it would
become a mobile toolkit, and every new device platform would bloat the trust
plane. Reach and operation are different rates of change.

The reach gate also owns the short-lived authorization record needed to close
the out-of-band dispatch path. Device-control remains authoritative for lease
lifecycle semantics: it acquires, renews, expires, kills, and releases the
lease, then supplies the bridge gate with the device-scoped token and expiry.
Bridge never treats a non-empty token as proof by itself; it refuses a
device-scoped verb unless its own held record matches the device and token, and
it appends the refusal to the dispatch audit trail. This keeps the trust-plane
check at the point where reach is granted without moving device operation into
bridge.

### D-009 — Preserve capture provenance

A timeline can contain confirmed actions without containing any pixels.
Native recording needs a provider and a supported mode. A sampled sequence
must state its source, frame rate and gaps. A screenless remote still supports
the operations it declares. A successful dispatch can be promoted only after
the intended outcome has been checked.

### D-010 — A capability gap report is a successful response, not an error

Asking "can this flow run on this device?" and getting back "no, and here is
exactly which capabilities are missing" is a **successful** call carrying a
structured gap report. Only *dispatching* a flow despite a known gap is an
error.

*Why:* "this device cannot do X" is the single most common honest answer this
scenario gives. Modelling it as an error would make the normal case
indistinguishable from a broken request, and would force every caller to
parse error strings to recover structured data the API already holds.

*Rejected alternative:* raise on any unsatisfiable request. It reads as
stricter and is actually weaker — callers end up catching broadly and losing
the per-capability detail that makes the gap report useful.

### D-011 — Keep diagnostics separate from private evidence

Errors identify the operation, affected reference and reason. A general log,
analytics event or formatted error cannot carry typed values, page text,
clipboard data, headers, cookies, frame bytes or credentials. Deliver requested
private content only to the authorized consumer of that operation.

### D-012 — Capabilities must change behavior

An input gates a step. A semantic tree enables target resolution. A native
encoder changes the recording path. A capability needs an implementation,
an observable selection decision and a test for absence.

### D-013 — Test the provider and the application separately

Device Control verifies transport, install, launch, capture and teardown on
controlled fixtures. Scenario to Android owns the generated app's checks.
A successful provider check cannot certify an app release.

### D-014 — Native helper adapter selection

The bounded Terminator evaluation used the repository's pinned `main` commit
`73a381c0c1c33eda55f2c0ecb1d918bf5ec7561a` (MIT). Its upstream support table
and README describe Windows-only automation delivered through its own Rust,
Node, CLI, and MCP packages; macOS and Linux are explicitly unsupported. No
Vrooli helper IPC, lease/session binding, or artifact packaging contract is
provided for embedding. Device Control already has a Go helper with opaque
UI Automation references, signed local admission, and platform-specific
backend selection, so introducing Terminator would add a second authority and
would not satisfy the required cross-platform adapter boundary. Re-evaluate
only when a release provides an embeddable adapter and equivalent conformance
evidence.

### D-015 — Network ADB onboarding and default-transport routing (2026-09-17)

Android TV and TV boxes are first-class ADB targets that are typically reachable
only by network address (classic TCP 5555 or Wireless Debugging/TLS), never over
USB. `OnboardNetworkADB` adopts such an endpoint directly: it validates the
endpoint, connects, confirms authorization, and derives the durable identity from
the hardware serial so the network address is never treated as the device
identity. The endpoint-bound adapter is persisted as the device's transport
strategy, matching the existing wireless-promotion machinery.

This exposed a latent routing assumption. `strategyForFlow` previously defaulted
an unselected transport for any wireless device to USB ("wireless must be
explicit"), which assumed every wireless device had a USB origin. A
network-onboarded TV has no USB base, so that default routed to the ambient base
adapter — precisely the "stale or ambient endpoint" DVC-P0-011 says to refuse.
The corrected contract: an unselected transport resolves to the device's current
governed transport; a wireless device (USB-promoted phone or network-onboarded
TV) resolves to its verified endpoint-bound strategy when one is registered, and
falls back to USB only when no wireless strategy exists. Explicit transport
selection is still honored and unknown transports are still refused. See
`TestFlowTransportResolvesWirelessToEndpointBoundStrategy`.

### Desktop ownership

Device Control owns local desktop, authenticated companion and WebRTC
sessions. Bridge verifies the trusted remote route. Web Console renders
the shared display. Consent to a selected display is separate from consent
to act, inspect fields or use the clipboard.

### D-016 — One TV, several transports (2026-11-09)

*Evidence.* A Cast TV, its Android TV Remote endpoint and its ADB endpoint appear as separate identities; the
agent session of 2026-11-07 minted a fourth ephemeral one and could not take a screenshot. The relation
candidate (same normalized host, confidence 0.72) already existed and nothing surfaced it.

*Decision.* The owner confirms the relation. The merge asserts the ADB hardware serial (`adb-serial`), keeps the
identity the owner already knows canonical, retains every transport profile across restart, and routes the ADB profile
by serial plus network endpoint (`strategyForFlow` no longer requires the identity's primary transport to be
`wireless`). Confirmation refuses when both sides report a model and the names disagree unless forced.

*Alternatives.* Auto-merge at 0.72 confidence: rejected, same-host is not same-device (bridges, containers, NAT).
One identity per host: rejected, it loses the per-transport capability honesty of D-002. A new "ADB rung" as a
separate identity kind: rejected, it recreates the second identity the owner cannot name.
*Switch cost.* Auto-confirmation would be a one-function change in `ConfirmRelation`'s caller; the merge, routing and
persistence are already transport-agnostic.

*Why the identity "vanished" (2026-11-07).* It did not: it was retained but reported `device not present on host
node local`, so `device list` hid it. Network ADB endpoints never reconnected after the host's adb server dropped
them. D-018 fixes the cause; the hidden-row presentation is now explicit through `device list --all`.

### D-017 — One-call verbs and next actions (2026-11-09)

`screenshot`, `record` and `open` wake the screen first (`--no-wake` opts out; Home is opt-in because it can change the
foreground app), download evidence to a file, and exit non-zero with `next_actions` on a gap or failure. The service-level
`Capture` keeps wake opt-in (`wake`, `home`) so flow callers see no new side effect.
*Alternatives.* Default wake inside `Capture`: rejected, an invisible actuation for programmatic callers. A single
`observe` verb with `--kind`: rejected, a TV owner searches for "screenshot" and "record".
*Switch cost.* Defaults live in `cli/domains/control/verbs.go` and the program inputs; changing one is a flag default.

### D-018 — Reconnect and name resolution (2026-11-09)

`startPromotedDiscoveries` reconnects an endpoint-bound adapter whose endpoint is absent, behind `reconnectGate` (one
attempt in flight, 60 s after a failure). Name resolution used to run a full inventory (about 7 s) per call; a unique,
available, recently observed identity (2 minutes) now resolves directly, and anything else still inventories.
*Alternatives.* Periodic background reconnect: rejected, it pings a sleeping TV forever. Longer freshness window:
rejected, stale `available` rows would route to a dropped endpoint.
*Switch cost.* Two constants (`reconnectBackoff`, `freshNameWindow`).

### D-019 — Programs bind to typed RPCs (2026-11-09)

Governed program bindings derive from `cli/manifest.json` commands with `connect-rpc` bindings. A canned flow through
`flow/run` cannot select a frame-bearing transport or wake the device, so `CaptureDevice` and `LaunchApp` were added
to `DeviceService` (single repeated response field each, so the binding has an unambiguous primary field).
*Switch cost.* Proto regeneration through the governed owner command; consumers are the two programs and the CLI manifest.

### D-020 — Close protocol (2026-11-09)

`closeState` replaces the `closing`/`uncertain` and `Stopping`/`Uncertain` boolean pairs. A completion arriving at an
uncertain pairing session is now refused (previously it could proceed with the flags in a contradictory state).

### D-021 — Gherkin specifications (2026-11-09)

`api/internal/control/features/*.feature` hold the journeys: one TV many transports, open an app, close protocol,
pairing close, reconnect gating. The runner supports Feature, Background, Scenario, Scenario Outline with Examples,
and regex steps, in about 200 lines with its own tests. *Alternative:* godog, rejected for now because a dependency
needs analyzer approval and the runner covers current needs.

### D-022 — Lifecycle provider contract (2026-11-09)

`vrooli scenario restart device-control` failed in three separate ways, found by running it:
(1) the standing carried no `fence_persistence`, so the control plane could not prove a durable fence across the
replacement; (2) an idle provider with quiescence still owed reported `drained` and `quiescence_pending` together,
which the control plane rejects; (3) `/health` returned 503 behind the closed durable fence, but the control plane waits
for a healthy replacement *before* resuming the fence, so every restart stranded the scenario with admission closed.
All three are fixed in `api/handlers/lifecycle/provider.go` with tests; a restart now completes in about 7 s.
A stranded fence was recovered by resuming it with its exact operation id, token and revision (the same Resume the
control plane issues), then verified with two further ordinary restarts.
*Alternative.* Move to the shared `packages/api-core/lifecycle` provider, which already serves health under a closed
gate: deferred, because this provider's durable (SQLite) fence and component quiescence hooks are device-control specific.

### D-023 — Hands-free unlock (2026-11-09)

*Finding.* The moto had an active, provisioned PIN profile (credential provider available, last outcome
`already_unlocked`), yet `screenshot`, `open` and `observe` reported "locked". `screen ready` only used a profile when
`--auth-profile` was passed, so no one-call verb ever unlocked. The Galaxy A03s's only active profile last failed with
`wrong_credential` and its credential version metadata is absent, so it needs one re-provision.
*Decision.* Choose (a): a profile-backed unlock inside the ready path, after a swipe attempt, selecting the newest active
profile whose last outcome is not wrong/failed/unconfigured (`auth.UnlockCandidate`). Wrong-PIN retries would burn the phone's
lockout counter, so such a profile is surfaced as a re-provision step instead. The onboarding ladder (`connect --kind android`)
has an `unattended-unlock` rung with the exact setup commands, and every locked-screen gap prints them. The PIN is only ever
piped to `auth provision`.
*Alternatives.* (b) keep-awake plus a swipe-only lock screen: rejected as the default because it weakens the phone's security
and the operator asked that lock settings stay untouched; it remains the owner's own choice. (c) both: the profile path already
covers a swipe-only screen through the dismissal step that runs first.
*Switch cost.* One selector function and one call site in `Service.Screen`.

### D-024 — One program for try-an-app (2026-11-09)

*Install* was only reachable through the verified-artifact flow step; a local APK had no one-call path. `InstallApp` reads the package identity from the APK
itself (aapt), installs through the transport that declares app lifecycle, proves it with package-state and the APK's version code, then reuses `LaunchApp` and
`Capture`. A failed install never reaches open or screenshot.
*Why programs were merged.* Adding install and check-app pushed the skill out of the top five for phone queries (recall 15/16 fell to 10/16): five device-control
leaves filled the list. Folding `observe` and `open-app` into `check-app` restored 15/16. Recall budgets leaf count, not only wording.
*TV.* The TV path of `check-app` sends no install: `app` given, open then screenshot only.
*Switch cost.* Reinstating a program is a JSON and Python file pair over existing bindings.

### D-025 — Keep inference funding explicit

Ask AI Gateway for the selected source and role. Local work stays local.
Using a personal key or Vrooli credits requires the matching consent.
An unavailable role leaves the deterministic result intact.

### D-026 — Open locally by default

Open Studio directly. No sign-in, account, link from a terminal or startup
token is required on the machine. The [operator boundary](../../api/internal/operator/local.go)
keeps identified agents and services in their scopes. Cross-site requests
cannot acquire local authority. A fresh agent starts with isolated browser
access. Personal tabs, physical devices and sensitive decisions require a
separate, explicit handoff.

### D-027 — Separate viewing from execution

A stream can reconnect or shed stale frames. Human takeover cancels pending
agent input. Returning from sleep does not repeat a command or open another
tab. A viewer may animate confirmed targets and click feedback. Decorative
cursor travel stays out of measured interaction distance.

### D-028 — Pin what the operator reviewed

A schedule or manual approval identifies the revision, surfaces and limits
it covers. Do not follow later edits under a prior approval. Check current
permissions and device availability again at dispatch. Preserve uncertainty
after interrupted writes and record skipped, unavailable and failed checks
separately.

### D-029 — Keep commercial fulfillment narrow

A completed check can find a defect. Failure to supply the promised worker
is a service failure. Bind the result, receipt, retry key and permitted
target to the buyer's order. Commerce owns collection and accounting.
A paid job has no route to the operator's devices, profile or private
workspace. See [worker isolation](../../verification/DEDICATED.md).

### D-030 — Bind maintenance to the actual desktop launch

A private per-login owner can survive an upgrade. The [helper](../../api/cmd/desktop-helper)
may wait for that login without any input permission. The [API](../../api/desktop_runtime.go)
compares each receipt with the current runtime instance and registers only
its exact launch generation for process-owner shutdown. A controller cleanup
receipt records release of desktop state. Only the launcher can confirm
process exit. An unrelated, absent or uncertain receipt must stay visible.

### D-031 — Execution substrates are declared, not assumed (2026-12-17)

*Finding.* Host support was a compile-time/runtime gate: each adapter listed
operating systems and compared them against a mutable `strategy.HostOS`, and
the emulator guest path was Linux/KVM-only with no way to express "this can run
on a trusted macOS node." That made "iOS on Linux/Windows" architecturally
impossible rather than merely unimplemented, and it hard-coded host facts — GPU,
hypervisor and evidence class — as constants.

*Decision.* An adapter declares the **execution substrates** that can host it
(`Declaration.Substrates`, for example `macos-host` or `linux-kvm`). A pure
resolver (`packages/platform-go/substrate`) matches those requirements against an
inventory of machines the operator may place work on — local, trusted fleet
nodes, and rented cloud — and returns an ordered plan: local first, remote
second, with an explicit gap when nothing satisfies the requirement. The
substrate catalogue is data (host requirements, hypervisor need, licence, cost,
evidence class), so "best substrate for this machine" is a lookup rather than a
constant.

*Invariants.* No implicit substitution: the resolver never returns a machine the
caller did not declare acceptable, and a remote or rented candidate carries the
consent a caller must obtain. No evidence upgrade: a Wine, emulated or OCR
substrate is rated at the evidence it can actually produce, and a result can
never inherit a stronger class than its substrate. This extends D-002 (probe is
truth) from a device to a machine, and D-008 (Bridge owns reach, this scenario
owns operation) from desktop to every device transport.

*Alternatives.* Hard-code a per-OS matrix of emulator capabilities: rejected, it
is the constant this replaces. Add a second resolver in Bridge: rejected, it
would duplicate authority (D-008). Silently fall back to a weaker local
substrate: rejected, it violates the "never choose a different node implicitly"
rule and would upgrade evidence.

*Migration (complete).* `SupportedHostOS`, `ResolveHostSupport`,
`WithSupportedHostOS`, `UnsupportedReason` and the host-list branch of the
requirement are removed. Every adapter declares substrates: the phone/ADB,
Android TV Remote, Cast and host-desktop adapters declare `host-native`; the iOS
adapters declare `macos-host`. The catalogue `Hosts` field and the new
`Inevitable` flag are now load-bearing: `Resolve` refuses a node whose operating
system the catalogue does not scope a substrate to, and `InevitableFor(hostOS)`
derives the substrates a machine provides without a probe (native everywhere,
plus the macOS toolchain host on macOS), so the OS-to-substrate knowledge lives
in exactly one place. `strategy.HostOS` remains only for adapter-local runtime
behaviour such as a desktop session's Wayland branch; it no longer gates a
declaration. The Android isolated guest should still declare `linux-kvm` (and
`windows-whpx` where it becomes available) once that guest path is
substrate-driven, because conformance accepts any catalogued substrate.

*`vrooli-emulator`.* Removed from the tree. It carried forked
desktop-live-session and screen-recording code with no live consumer; the work
belongs to Device Control (operation) and `scenario-to-desktop` (delivery). The
RCL fleet-adoption budget baseline was regenerated after removal.

### D-032 — Remote device verbs use the Bridge dispatch gate (2026-12-17)

*Finding.* Placement can name a trusted node as the substrate for a device
operation, but nothing could act on that verdict: Device Control had no client
for the Bridge dispatch lane, so a "remote" candidate was advisory only. The
`interactive` proto is WebRTC signaling, not a command transport, so it is not
the lane for a device verb.

*Decision.* A device verb runs on a node through the existing Bridge dispatch
protocol — `DispatchService.DispatchJob` for `{scenario: "device-control", verb,
args}` and `RunsService.WaitRun` for the durable terminal result. Device Control
carries the client (`FleetDispatch`, wired via `Service.SetFleetDispatch`),
exposed as `device-control fleet dispatch` and `POST /api/v1/fleet/dispatch`.
Bridge owns node trust, the verb allowlist and the node's granted scopes; the
job is carried as typed tokens and never a shell string. A device-scoped verb
carries the device id and the short-lived lease token so the node fences the
operation against the lease Device Control holds, keeping Device Control the
authority for lease semantics (D-008). A remote request is refused with
`fleet_dispatch_unavailable` when dispatch is unconfigured; it is never run
locally.

*Alternatives.* Generalize the `interactive` WebRTC lane to carry device verbs:
rejected, it is a media/signaling protocol and would rebuild a command transport
that dispatch already provides. A second device-specific channel: rejected, it
would duplicate Bridge's trust and allowlist authority.

*Remaining.* Each operation (capture, actuate, flow) still runs in-process. The
transport is no longer the blocker; routing an operation to prefer a remote
candidate when placement selects one is the next step.

### D-033 — The device lease is registered with Bridge; a remote read is the reference (2026-12-17)

*Finding.* D-032 carried a device id and a lease token on a device-scoped
dispatch, and Bridge checked them against a held lease — but nothing ever
recorded that lease, and the verb Device Control sent was unqualified
(`device list`), so Bridge's manifest allowlist rejected it. The remote lane was
therefore unreachable: a device-scoped verb could never be authorized, and a
node-scoped inventory verb could never be admitted.

*Decision.* Three rules close the contract.

1. **Qualified verbs.** A dispatched verb is the Bridge manifest vocabulary,
   `device-control <command>`. Device Control normalizes any caller form to it
   (`qualifyDeviceVerb`); the node strips exactly one leading scenario token and
   runs its own CLI. A verb is device-scoped unless the dispatch manifest
   declares it node-scoped.

2. **Node-scoped verbs are declared, not inferred.** A device-control verb that
   reads a node's device inventory without targeting one device
   (`device-control device list`) is listed in the dispatch manifest's
   `node_scoped` set, so it is exempt from the lease gate. Every other
   device-control verb is device-scoped by default, so a new verb can never
   silently run against hardware without a lease. A node-scoped verb is still
   gated by the manifest allowlist and the node's granted scopes.

3. **Device Control registers the reach record.** Bridge stores only a
   short-lived reach record; Device Control remains the authority for lease
   semantics (D-008). Before a device-scoped dispatch, Device Control validates
   the lease it holds, records the device's cross-node reach key with Bridge
   (`DispatchService.HoldDeviceLease`), dispatches, and releases the record
   (`ReleaseDeviceLease`) as soon as the dispatch returns. A released or expired
   token can never authorize a later dispatch. A device-scoped remote verb with
   no reach registrar is refused rather than dispatched unauthorized.

*Identity.* A device's cross-node reach key is its Bridge device id when it is
Bridge-attached, else its local id. The node resolves the device by its stable
serial (its ADB serial, else its Bridge id), passed as the verb's positional.
This is the identity handshake: the control plane and the node may name the same
hardware differently, and the serial is the shared identity.

*Reference.* `Service.RemoteDeviceState` is the first operation routed by
placement rather than run in-process: a device reachable only through a trusted
node is read there, under the lease Device Control holds, and the node's JSON
state is decoded. It is read-only and moves no bytes — bounded structured text
rides the run's output. `device-control device state <id>` routes automatically
through the same path (acquiring a short observation lease); `device-control
fleet device-state` and `POST /api/v1/fleet/device-state` expose it explicitly
with a caller-supplied lease.

Screenshot capture routes automatically. `Service.Capture` detects a routable
remote device, acquires a short observation lease, dispatches `device
screenshot` to the host node — the dispatch manifest declares the verb's `--out`
artifact, so the node uploads the PNG under its run — fetches the produced bytes
by reference, and persists them as local evidence. The existing screenshot CLI
and evidence-download surface therefore work unchanged on a remote device.
Routing requires a configured Bridge dispatch and a stable cross-node identity
(a serial or Bridge id); otherwise the honest capability gap is kept rather than
a guess.

*Alternatives.* Key the lease on the verb prefix alone without a node-scoped
set: rejected, the inventory verb has no device and could never be admitted.
Key the lease on the presence of a `device_id`: rejected, a caller could put the
device in the verb's args and bypass the lease gate. Store the lease only in
Device Control: rejected, the node runs the verb and Bridge must gate the reach
before any node is contacted.

*Remaining.* Screen recording follows the same artifact path as screenshot.
Actuation is gated on a node-lease contract: the node's `device actuate`
requires a lease valid on the node, so routing an input needs Device Control to
establish a node-side lease first — the next design step. A produced artifact's
bytes are fetched from Bridge by their reference (`GetRunArtifact`); the node
uploads a produced artifact to Bridge under its run.

### D-034 — Remote actuation needs a node-side lease, verified against Bridge (2026-12-17)

*Finding.* A screenshot and a state read route to a device's host node because
the node's CLI executes them without a local lease. Actuation is different: the
node's `device actuate <serial> --lease <token>` requires a lease the node's own
device-control holds, and the control plane's lease (which Bridge admits a
dispatch against) is not that lease. So a routed input would be rejected at the
node. Recording and screenshots are unaffected because neither requires a node
lease to execute.

*Decision.* The node verifies a dispatched device-scoped lease against Bridge's
short-lived reach record rather than expecting a local session. Concretely:
Device Control already registers the lease with Bridge (`HoldDeviceLease`) before
a device-scoped dispatch; Bridge gains a narrow read (`GetDeviceLease`) that
answers whether a token is currently held for a device; and the node's
device-control accepts, for an actuation dispatched with a device id and lease
token, a token Bridge confirms is held. A locally invoked actuation (no dispatch)
still requires a session the node itself holds, so operator leases keep their
current semantics. The node never trusts an unverifiable assertion: it asks
Bridge, the same authority that admitted the dispatch.

*Alternatives.* Have the control plane dispatch a `session adopt` verb to the
node before each actuation: rejected, it is a two-step dance with its own race
and teardown, and it would need a node-scoped adoption verb that could register
an arbitrary token. Inject the lease token into the node job's environment and
trust it: rejected, it lets the node execute an unverifiable assertion. Relax the
node's lease requirement for any dispatched verb unconditionally: rejected, it
removes the fence entirely.

*Implemented.* `GetDeviceLease` reads Bridge's reach record (owner-gated), and
the node's `ActuateDevice` consults it. A token Bridge does not confirm keeps the
ordinary lease error; a token Bridge confirms held authorizes the operation — the
node asks Bridge rather than trusting the assertion, then applies the input under
its own short-lived, bounded session (`routedActuationTTL`). That keeps this
scenario the authority for its own lease semantics (D-008) while Bridge stays the
authority for reach, so the node never acts on an unverifiable assertion and a
released or expired token can never authorize a later effect. Screen recording
routes through the artifact path (D-033). The identity handshake for actuation is
the same serial-or-Bridge-id rule as capture.

## Superseded Decisions

| Date | Superseded choice | Current decision |
| --- | --- | --- |
| 2026-12-17 | A separate scenario owns web actions. | D-003 assigns them to Device Control. Existing workflow documents retain their meaning. |
| 2026-12-17 | A person needs a private launch link to open the local workspace. | D-026 uses the existing local entry boundary. |
| 2026-12-17 | A saved login alone can supply a helper generation for maintenance. | D-030 checks the current runtime before draining. |

## Cross-References

See [Architecture](../concepts/ARCHITECTURE.md), [Capabilities](../reference/capabilities.md) and [Security](SECURITY.md).
