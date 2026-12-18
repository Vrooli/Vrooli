# Product Requirements Document (PRD)

## 🎯 Overview

**Purpose** — Turn a manual check into a repeatable, verifiable journey across browsers and devices. A developer can demonstrate a task once, let an agent repeat it, take control for a sensitive decision and inspect exactly what succeeded on each build.

**Primary users** — Small release teams, developers and operators using their own equipment, and coding agents requesting independent verification. The first purchasable outcome is a bounded check of a customer-authorized web application with a retrievable report. A broken application can be a successfully delivered check. Missing evidence cannot.

**Deployment surfaces** — A responsive workspace, an embedded viewer, a local CLI and machine interfaces use the same inventory and decisions. A desktop installation supplies its own isolated browser. Access to a specific personal tab, phone, television, desktop or remote worker is a separate decision. A headless agent can use an isolated browser without setting up any of those devices.

## 🎯 Operational Targets

### 🔴 P0 – Must ship for viability

- [x] OT-P0-001 | Probed capabilities | When a surface is selected, Device Control MUST identify it and distinguish declared, detected, permitted and verified operations, including the cause of any missing prerequisite.
- [x] OT-P0-002 | Strategy conformance | When a provider is qualified, Device Control MUST report which observation, input, recording and execution checks it passed and which step types it can perform.
- [x] OT-P0-003 | Trusted device inventory | When a trusted machine is offline, Device Control MUST preserve its identity, explain why it is unreachable and prevent commands from reaching a replacement device.
- [x] OT-P0-004 | Exclusive session leases | Before any input, Device Control MUST verify a current lease on the selected surface, refuse conflicting ownership and expose release and expiry.
- [x] OT-P0-005 | Flow readiness and limits | Before running a flow, Device Control MUST report missing capabilities for each step and enforce bounded waits and settle policies with evidence of any timeout.
- [x] OT-P0-006 | Target resolution | When a step names a target, Device Control MUST prefer a fresh semantic match, then a verified visual anchor, then permitted inference and record which method succeeded or failed.
- [x] OT-P0-007 | Governed inference | When a task needs inference, Device Control MUST route the approved input through AI Gateway, honor the spending limit and report any missing capability without retaining provider credentials.
- [x] OT-P0-008 | Capture provenance | When retaining an authorized image, Device Control MUST record its checksum, size, creation time and redaction state, preserve the requested frame and refuse unsupported redaction.
- [x] OT-P0-009 | Audit and stop | When an operation is dispatched, Device Control MUST attribute the result to the actor, target and lease and allow immediate revocation through the operator interface and CLI.
- [x] OT-P0-010 | Machine control interface | When an agent works through the CLI, Device Control MUST expose structured discovery, pairing, diagnostics, strategy verification, application management, input, state and evidence with the same authorization checks as the workspace.
- [x] OT-P0-011 | Android phones, TVs and emulators | When Android access is authorized, Device Control MUST distinguish USB, trusted network and wireless debugging sessions and qualify application management, semantics, permissions, input, logs and capture on the actual target.
- [x] OT-P0-012 | Truthful recording | When a recording is requested, Device Control MUST identify native video or frame-derived evidence, disclose missing tracks and support command evidence on a screenless remote.
- [x] OT-P0-013 | Protected authentication | When an approved profile unlocks an Android device, Device Control MUST use a credential reference, limit attempts, exclude secrets from commands and verify the fresh keyguard state.
- [ ] OT-P0-014 | Measured agent reuse | When an agent reuses a successful procedure, Device Control MUST identify the device and version, retain repair and promotion evidence and measure repeated effort and intervention.
- [ ] OT-P0-015 | Desktop portability | When an authorized desktop is selected, Device Control MUST verify observation, Unicode input, semantics and geometry on each claimed Windows, macOS, X11, GNOME Wayland and KDE Wayland target and distinguish denial from missing support.
- [ ] OT-P0-016 | Desktop command receipts | When a desktop command arrives, Device Control MUST check actor, destination, session, capability, expiry and epoch, reconcile uncertain effects and release held input on lock, stop, takeover or helper loss.
- [ ] OT-P0-017 | Verified desktop procedures | Before promoting or repairing a procedure, Device Control MUST require outcome assertions and exact replay, preserve accepted versions and bound vision and demonstration inputs.
- [ ] OT-P0-018 | Remote desktop sessions | When an authorized user opens a desktop in Web Console, Device Control MUST stream one selected display with permission state, bounded clipboard and lease-bound input and reconcile expiry, revocation, lock, disconnect and helper loss.
- [ ] OT-P0-019 | Private inventory | When the workspace loads, Device Control MUST withhold private inventory and previews until the owner authorizes discovery, distinguish a tab from its machine and expose only the selected target to each viewer.
- [ ] OT-P0-020 | Browser access for ordinary agents | When an ordinary agent requests a browser, Device Control MUST provide an isolated workspace for public sites and local scenarios without manual provisioning and keep existing profiles, tabs and devices out of scope.
- [ ] OT-P0-021 | Supervised handoff | When a personal surface or a sensitive decision is needed, Device Control MUST require a current explicit grant, let the human take over immediately and keep credentials, consent and account decisions under human control.
- [ ] OT-P0-022 | Durable sessions | When the viewer disconnects, Device Control MUST retain a resumable workspace for its authorized lifetime, restore the same page on reconnect and honor any expiry or revocation during the gap.
- [ ] OT-P0-023 | Live interaction | When viewing a live surface, Device Control MUST deliver responsive native input, preserve the latest usable frame for a slow observer and keep decorative movement separate from control and measurements.
- [ ] OT-P0-024 | Private demonstrations | While recording is active, Device Control MUST identify the actor, correlate steps with available evidence, exclude secret input and create a reviewable draft with no duplicate actions from retries.
- [ ] OT-P0-025 | Journey library | When a user organizes recordings, programs and scenario tests, Device Control MUST preserve external sources, isolate private folders, retain revision history and require review of changed inputs or environments.
- [ ] OT-P0-026 | Repeatable execution | When the operator approves a program, Device Control MUST run the exact reviewed revision on authorized surfaces, reject changed steps and reconcile retries to a single result.
- [ ] OT-P0-027 | Configurable checks | When a release check runs, Device Control MUST record its environment, distinguish blocking, advisory and missing checks, and link functional, accessibility, application and usability findings to evidence.
- [ ] OT-P0-028 | Bounded schedules | When an action, program, suite or goal becomes due, Device Control MUST honor its approved revision, timezone, expiry, execution allowance, pause state and required outcome and prevent concurrent duplicate starts.
- [ ] OT-P0-029 | Pay per verification | When a buyer requests a check, Device Control MUST expose its limits before purchase, require a bounded authorization for paid work and distinguish service failure from a verified defect in the application.
- [ ] OT-P0-030 | Worker isolation and erasure | When a commercial worker runs, Device Control MUST limit access to the approved target and allowance, withhold private resources, bind reports to the buyer and support expiry and deletion.
- [ ] OT-P0-031 | Portable browser | When a desktop installation runs without development tools, Device Control MUST open its packaged browser in isolation or identify the missing runtime before admitting a check.
- [ ] OT-P0-032 | Open by default | When a person opens Device Control on this machine or through the access-protected tunnel, Device Control MUST work without sign-in or a terminal step, keep verified agent and service identities bounded, and refuse operator access to requests from other websites.
- [ ] OT-P0-033 | Saved devices stay connected | When a saved phone, TV or Cast device is reachable after a restart, cable change or network drop, Device Control MUST reconnect it over its saved route and verified identity without a scan, sign-in or terminal step, MUST leave a device that needs its owner untouched, and MUST keep retired observations out of the device list.
- [ ] OT-P0-034 | Wake and unlock from Studio | Device Control MUST show a locked or sleeping device in its frame. Offer one-step unlock on configured physical Android phones and private Apple Screen Sharing sign-in for eligible linked Macs. Only a human owner can sign in. Switch to native Mac control only after its first frame.
- [ ] OT-P0-035 | Choose how a device unlocks | The workspace operator MUST be able to save, change and remove how each physical Android device unlocks (swipe, PIN, password or pattern) from one data-defined list of methods. The code MUST go only to the credential store, MUST NOT be returned, and a code the device refused MUST NOT be entered again.
- [ ] OT-P0-036 | Lock a device and lock it again on leave | The workspace operator MUST be able to lock a physical Android device from Studio. A device that was found locked and opened from the workspace MUST be locked again when it is left or no longer used; a device found unlocked MUST NOT be locked by leaving.

### 🟠 P1 – Should have post-launch

- [ ] OT-P1-001 | iOS simulators | On an authorized Mac, Device Control SHOULD support installation, launch, input, semantics, screenshots and video in a selected simulator.
- [ ] OT-P1-002 | Signed iPhone control | When a physical iPhone requires signed automation, Device Control SHOULD check enrollment and signing, provide the next setup action and verify semantic control before advertising it.
- [x] OT-P1-003 | iPhone Mirroring | When only mirroring is available, Device Control SHOULD label pixel-derived observations and prevent their use as verified semantic release evidence.
- [x] OT-P1-004 | Host desktop | When a local desktop is explicitly granted, Device Control SHOULD support it through the same flow and evidence model as a remote machine.
- [ ] OT-P1-005 | Goal-directed control | When a goal is assigned, Device Control SHOULD use the lowest-cost reliable capability, bound inference and stop for an operator decision at sensitive steps.
- [ ] OT-P1-006 | Promotion from a goal | When an agent achieves an observed result, Device Control SHOULD offer a parameterized draft and require a successful independent replay before recommending reuse.
- [x] OT-P1-007 | Embedded web content | When a flow reaches an Android WebView, Device Control SHOULD bind browser actions to the granted application and device lease and preserve native and web events in one timeline.
- [ ] OT-P1-008 | Operator workspace | When a user opens a device, Device Control SHOULD offer compatible remotes, application management, scoped agent context, live control, editable steps, run evidence and a clear setup action for each missing capability.
- [ ] OT-P1-009 | Reusable visual anchors | When an application lacks semantics, Device Control SHOULD allow a reviewed reference image to identify a repeatable target with verifiable match evidence.
- [ ] OT-P1-010 | Hosted providers | When a hosted environment is requested, Device Control SHOULD disclose the provider, account, isolation boundary, cost limit and lifetime, require explicit authorization and release the exact allocation on exit.
- [ ] OT-P1-011 | Optional analysis | When a user requests analysis of a run, Device Control SHOULD disclose what will leave the workspace, preserve access to deterministic results and limit each charge to the approved evidence and budget.
- [ ] OT-P1-012 | Playable first run | When a person opens the start page with nothing connected, Device Control SHOULD let them record and replay a short tour in place, show one opening tour that any touch or key interrupts, never start that tour when motion is reduced, and keep the tour in page memory only.

### 🟢 P2 – Future / expansion

- [ ] OT-P2-001 | Multi-device handoff | When a journey crosses devices, Device Control MAY coordinate separate leases and a correlated report covering every transition.
- [ ] OT-P2-002 | Event triggers | When a deployment or other authorized event occurs, Device Control MAY enqueue an eligible journey under its existing schedule limits and evidence policy.
- [ ] OT-P2-003 | Additional device classes | When new equipment is trusted, Device Control MAY add providers through the existing capability and qualification model.
- [ ] OT-P2-004 | Sharing programs | When an owner shares a program, Device Control MAY carry its declared capability requirements to another workspace and validate them against the destination inventory before execution.

## 🧱 Tech Direction Snapshot

**Preferred approach** — A surface identifies the exact tab, display, application or remote that the actor can use. Each session binds an owner to one surface. Providers supply observation, input, capture and transport independently. Keep the native payload intact through the media path. Separate the lifetime of a viewer from the lifetime of the session and its authority.

Use the Go service for access, coordination, durable records and receipts. Keep browser control in the isolated Playwright sidecar or the explicitly shared Chrome extension. Compose platform drivers behind capability checks. The React workspace reads the resulting capabilities. Retain typed workflow graphs and native flow files as authored sources. A live action requires no program. A reviewed recording can become a versioned one.

## 🤝 Dependencies & Launch Plan

Device Control owns control, recording, journey execution and evidence. Bridge supplies trust in a machine. Agent Manager and Web Console consume bounded sessions. Program Runtime supplies orchestration. Workflow Health, UI Health, Performance Health and Experience Manager own specialist evaluations. Test Genie coordinates release checks. AI Gateway handles approved inference.

Start with an isolated browser on the customer's own host. Qualify shared Chrome, desktop, Android, emulator and remote-only controls separately. Gate each operating system and transport on a real result. Publish reproducible checks for findings, retries, cost, erasure and interrupted delivery before offering verification for sale. Offer Desk describes the job. Landing Page Business Suite owns the order. Treasury and Money Ledger reconcile payment. Hosted capacity must be independently qualified and explicitly selected.

## 🎨 UX & Branding

Devices is the front door. Offer an immediate isolated browser, guided connection and clearly separated examples. Use warm surfaces, dark evergreen actions, private covers and recognizable device illustrations. In Live, give the screen the space, show who holds control and make takeover immediate. Reduce motion on request. Display measured connection state and a recovery action on failure.

**Accessibility** — Every action is reachable by keyboard with visible focus. Announce control changes, unavailable evidence and recording state to assistive technology. Preserve touch targets and reflow at phone widths. Respect reduced motion.

Library organizes recordings, editable steps and referenced scenario tests. Runs links a verdict to its affected step, environment and evidence. Schedules shows upcoming work in local time with its owner, limits and pause control. Keep diagnostics and personal data controls accessible from Settings. The embedded and mobile experiences preserve the same ownership, consent and recording indicators.
