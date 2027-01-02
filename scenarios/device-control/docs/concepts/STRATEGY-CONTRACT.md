# Strategy contract

## TV qualification target (22 October 2026)

Observation must perform no device writes. Flow cleanup restores only fields
the flow changed. Android rotation cleanup preserves raw settings, including
absent values, and authentication cleanup preserves the original keyguard.
Exact-device inspection must not depend on unrelated transport discovery.
Verified reconnect refreshes reachability; capability evidence retains its own
probe time. Application launch distinguishes command acceptance from observed
foreground and visible readiness. The operator sees both a captured frame and
directional controls when the selected healthy transport supports them.

Qualification uses bounded leases, repeated stock-Home/app/Back cycles, captured
frames, explicit assertions, and verified lease release. Stock Home stays selected.
Portal owns the native TV client; Device Control owns its maintenance and tests.
These are acceptance targets, not claims of current implementation or TV readiness.

The mandatory strategy floor is deliberately small:

```go
type Strategy interface {
    ID() string
    Describe(context.Context) (Declaration, error)
}
```

`Observe` and `Actuate` are not required. A screenless sensor cannot produce a
frame, and a read-only device cannot accept an input event. They are optional
interfaces, alongside the existing `SessionRecorder` and `SemanticResolver`:

- `Observer` — `Observe(context.Context) (Frame, error)`.
- `InputActuator` — `Actuate(context.Context, Actuation) error`. Declare the
  accepted commands in `Capabilities[CapInput].InputSteps`. Consumers use this
  list for program review and execution.
- `PropertyActuator` — typed `GetProperty` and `SetProperty` over declared
  attributes.
- `SensorReader` — read-only typed sensor readings.
- `MediaController` — the commands listed in `Operations`.
- `StateReader` — returns the typed mobile subset plus every declared property
  and explicit unavailable reasons.
- `StateObserver` — runs until cancellation and publishes one event per changed
  attribute. Push transports use it directly; poll transports declare their
  interval and use `StateReader` as a bounded fallback.
- `Pairer` — `BeginPairing` starts a prompt on the selected target and returns
  a short-lived `PairingSession`. Its `Complete` method consumes and clears one
  code. The transport stores the certificate and returns a redacted outcome.
  Call `Close` to dismiss a prompt or finish cleanup after submission.

The capability constants added by this model are `CapProperty`, `CapSensor`,
and `CapMedia`. `CapProperty` describes state that can be read or changed;
`CapSensor` describes observed readings; `CapMedia` describes transport
commands. A state-bearing device, such as a light, has a current value that can
transition. An event-bearing device, such as a doorbell button, reports an
occurrence without a durable current value. The distinction is preserved in
state-change events.

Strategies may also advertise semantic `Operations` such as `volume-up`,
`volume-down`, `volume-set`, or `mute`. Programs use those declarations and
writable property descriptors to choose a transport. They do not select a
transport from a room name, model name, or strategy-specific device label.

`DeviceState` keeps the existing named mobile fields and adds a typed property
bag. Every property declared by a transport is either present with its value
and supplying transport or appears in `Unavailable` with a reason; a zero value
is never used to hide an unreadable television property. Cast declares push
observation, while transports without push observation may declare a poll
interval.

Unavailable capabilities are never omitted. A declaration includes the
capability with `status: unavailable` and a reason or next action. This lets an
operator distinguish “not supported by this transport” from “not probed yet”.

## Learning loop for device operations

Device intent carries an explicit device and operation key. The learning trace
records the selected transport and verified outcome so later runs can recall
the decision or replay a cached fragment without hiding unavailable capability
state.

```mermaid
flowchart LR
    I[Device intent + operation key] --> N[learn.task]
    N --> R[learn.recall / learn.choose]
    R --> A[Author or actuate]
    A --> V[Verified outcome + trace]
    V --> M[(vrooli-memory)]
    M --> R
    V --> P[Replay / cached fragment]
    P --> V
```

```mermaid
flowchart TB
    FLOOR[ID + Describe]
    FLOOR --> OBS[Observer?\nframe capability]
    FLOOR --> INPUT[InputActuator?\ninput capability]
    FLOOR --> PROPERTY[PropertyActuator?\nproperty capability]
    FLOOR --> SENSOR[SensorReader?\nsensor capability]
    FLOOR --> MEDIA[MediaController?\nmedia capability]
    PHONE[Android phone] --> OBS & INPUT
    TV[Google TV Remote] --> INPUT & MEDIA
    LIGHT[Smart light] --> PROPERTY
    SENSORDEV[Motion sensor] --> SENSOR
```

`Tiers` and `StepKinds` come from the declaration. `ExecutableStepKinds`
also checks that the selected adapter implements the required Go interfaces.
Review and dispatch check the selected target again. Property writes require
a writable descriptor. Controller holds require an observed controller
profile. A property-only transport exposes no gestures or screenshots.

| Transport | Commands supported by the current adapter |
|---|---|
| Android ADB | Touch and key input, screenshots and Android operations with successful probes. A private guest may also expose a controller. |
| Android TV Remote | Paired key and text input, digital controller holds and advertised media commands. |
| Cast | Receiver volume and mute through typed properties and direct controls. |
| iOS Simulator | Screenshots and `navigate` on the exact selected, booted simulator. |
| Physical iPhone | The XCUITest adapter reports unavailable. |
| Desktop | A separate admitted session checks each capture and control permission. |

Android TV Remote uses one negotiated connection for live controls and
reviewed replay within a lease. Each attempt checks the current route and
pairing certificate. A changed endpoint or certificate retires the old
connection. Release, revocation and expiry close it. An independent state
read owns and closes its own connection.

## Native flow previews

The native executor accepts `suppress_actuation: true` to compare observations
without sending commands. It still validates the flow and requires a lease.
It can observe frames, wait, read properties and sensors, and check frame,
foreground, property and wireless debugging assertions. A locked target stays
locked. Command chapters say `actuation suppressed`, with zero attempts and
dispatch status `not_applicable`. A preview leaves the idempotency key
available for a subsequent live run. A passing preview proves only the
observations it made.

## Flow-scoped reverse TCP development target

A `reverse-tcp` flow step may temporarily map one unprivileged device TCP port to one unprivileged host-loopback TCP port through the selected authorized ADB transport. It requires its own probed capability and typed strategy interface. The listener and destination use explicit `tcp:localhost:PORT`; bare device TCP listeners can bind all interfaces on Android 11. A narrowly typed owner client uses the existing default local ADB server protocol for creation because the CLI forwarding parser rejects explicit hostnames. List/remove remain owner CLI operations; nondefault daemon configurations are refused until qualified. A flow accepts at most four distinct device ports, refuses existing bindings and rebinding, and registers bounded cleanup under the current lease. Normal completion, failed downstream steps, and request cancellation remove and verify only mappings owned by that flow. Unknown or failed cleanup fails the run; a successful setup is not proof that an application used the route. Host firewalls, VPNs, assistant roles, and default Home are outside this operation. Abrupt process/host death is not equivalent to verified cleanup.

Android 11 rewrites a resolved listener's listed name to `tcp:PORT` even when
creation explicitly bound localhost. Verification and cleanup recognize that
listed alias while requiring the exact host-loopback destination. A successful
exact-name absence check alone is insufficient. `reverse-tcp-remove` provides
explicit recovery under the flow lease: the operator supplies the device port
and exact expected host port; a mismatched or ambiguous destination is refused.
It verifies removal and never restores the removed route. This recovery is not
permission to remove an unrelated binding.

## Read-only TV voice qualification

Runtime inspection may report the microphone feature flag, current Assistant
role holders, selected Assistant/voice-interaction components, installed voice
interaction services and input-type names mentioned by the OEM audio policy.
Each failed or unparseable probe remains unknown. These facts do not establish
permission to record, remote microphone delivery to ordinary apps, usable audio,
role replaceability or Assistant-button routing. The vocabulary is fixed and
read-only; recording, granting permissions, key injection and role mutation are
outside inspection. Raw audio policy dumps and device addresses are not returned.

## Server-owned routing, components, actions and typed failures

Routing is no longer reconstructed in the UI or in per-operation control
branches. `strategy.PlanRoute` is a pure function of each transport's declared
profile, capabilities, properties, operations, input steps and observed health.
It returns an ordered `RoutePlan`: every candidate has `status`, `reason`,
`next_action`, `basis` and `state_class`; the first available candidate is
selected (state-bearing before event-bearing for media, property and volume).
A transport pin filters the plan to that transport, so an unavailable pin is
never silently substituted. `GET /api/v1/devices/{id}/routes`
(`device-control device routes <id>`) resolves one operation with exact
arguments; `GET /api/v1/devices/{id}/surface` includes the standard operation
plans in `route_plans`. Input key support is declared through
`Capability.KeySupport`, so the browser asks the same declaration instead of
knowing a transport id. The operation table is data; adding a route operation
or capability rule is a row, not a new branch in control.

Each adapter profile declares its host components as
`ComponentRequirement` values. The component catalog owns per-OS/arch
artifacts, license/notice, health probe and install/repair/verify action ids;
`GET /api/v1/components` (`device-control strategy components`) resolves
availability, path, source, selected host artifact and consumers, and
`?verify=1` runs the declared health probe. An artifact without a pinned
SHA-256 is reported as unpinned and never treated as verified. Packaged builds
ship the pinned host tools; development hosts get the guided install action.

Onboarding and component setup share one `ActionSpec` catalog
(`GET /api/v1/actions`, `device-control strategy actions`) with owner,
inputs, instructions, verification probe and whether the scenario can run it.
Onboarding rungs carry both `action_id` and the matching `action_spec`.
Component readiness also reports `installable` when a reviewed pinned artifact
can be delivered by the app itself; `POST /api/v1/components/{name}/actions/{action}`
runs verify or install/update/repair, returning a `guided` outcome with the
declared instructions when no pinned artifact applies.

Operational failures are typed. `strategy.FailureError` carries a stable
failure code (`device-locked`, `screen-off`, `surface-unavailable`,
`precondition-failed`, `postcondition-failed`); `execution.Chapter` records
`failure_code`, and recovery guidance maps the code to an action instead of
searching error prose. The reference tables live in
[Routing, components and actions](../reference/routing.md).

## Declared transport topology

Profiles also declare a closed `transport_kind` (`adb`, `tv-remote`, `cast`,
`desktop`, `ios-simulator`, `ios-device`, `home-assistant`) and
`transport_roles` (`display`, `input`, `state`, `media`, `property`, `sensor`,
`lifecycle`, `recording`, `controller`, `pairing`). Adapters set `DeviceClass`
on enumerated devices when known, and the transport kind/class are persisted
with each device transport profile. Control-plane presentation and routing
prefer these declarations over model regexes or strategy ids; the legacy
fallback resolves only retained rows written before the fields existed.
Transport kind/roles are declarative topology, never a substitute for a probed
capability. Device projections and LAN discovery services carry
`transport_kind`, and Studio reads transport kind plus declared capabilities
rather than branching on concrete strategy ids. The versioned vocabulary is
listed in
[Routing, components and actions](../reference/routing.md#transport-topology).

Typed `failure_code` is carried over the Connect proto contracts too:
`flows.v1.Chapter.failure_code` and `devices.v1.CaptureDeviceResponse.failure_code`
expose the same stable code as the REST JSON chapter.

## Optional workspace interfaces

Control-plane code does not assert concrete adapters to read display geometry
or start live capture. `strategy.WorkspaceScoper`, `DisplayReader`,
`TVDisplayReader`, `WorkspaceH264Capturer`, `WorkspaceLiveCapturer` and
`WorkspaceIdentityVerifier` are small optional interfaces; `androidadb`
implements them structurally and a future transport can do the same without a
control-plane branch. `InventoryEndpointScoper`, `ObservedDeviceScoper` and
`LeaseEffectPreparer` likewise replace concrete discovery/effect assertions for
connection-backed transports.

The Android workspace display guard collects its declared filtered probes
(policy, window geometry and either the text power dump or the TV display-engine
fields) in one bounded shell transaction with explicit section markers and a
final zero status. A TV additionally reads the protobuf power dump concurrently,
so the fast path needs two shell calls instead of four; the generic text power
probe runs only as a fallback. Missing markers or truncated output fail closed.

## Discovery, pairing and adaptive capture profiles

LAN discovery is contract-driven: a transport implements
`strategy.ServiceDiscoverer` (`DiscoveredServiceTypes`, `DiscoverTargets`), and
returns `strategy.DiscoveredTarget` values. Pairing uses
`PairingTargetScoper`/`PairingAvailability`; Cast receiver selection uses
`ReceiverTargetScoper`; the credential owner implements
`PairingCertificateStore`. No control branch needs a concrete adapter type.

Live capture profiles are declared data (`strategy.CaptureProfiles`, exposed at
`GET /api/v1/operations` as `capture_profiles`) and selected by the pure
`PlanCaptureProfile` planner. The planner starts from the route class, keeps a
healthy remembered profile, and steps down on failures, dropped pictures, low
fps or byte-rate backpressure with an explicit `degraded` reason. An adapter
that captures live video may implement `strategy.CaptureProfileReporter`
(`CaptureProfileStatus`); the device surface then carries the last measured
`capture_profile` (profile, FPS, bytes/s, dropped frames, recent failures and
measurement time), and omits it for a device that has not captured yet.

Cast and Android TV Remote wire envelopes, plus the bounded Android TV power
guard dump, are generated from
`packages/proto/schemas/device-control/v1/wire/`. Production adapters use the
generated Go types with `proto.Marshal`/`proto.Unmarshal`; captured byte
fixtures remain the regression oracle.
