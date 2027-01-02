# Deployment — Vrooli Bridge

This document records supported delivery tiers, packaging assumptions,
runtime dependencies, and deployment readiness for the bridge control
plane and the per-node agent service.

Bridge has two distinct deployable units:

- **Control plane** — the bridge scenario (Go API + React UI + Go CLI)
  running as a normal Vrooli scenario inside the owner's Vrooli stack.
- **Node-agent** — a single cross-compiled Go binary installed on each
  trusted node as an OS-native background service. The node-agent dials
  **out** to the control plane and holds a persistent channel; nodes
  expose **no inbound ports** (NAT/firewall-proof, like Tailscale or
  GitHub Actions runners). A node is a complete Vrooli install or a
  verified selective closure plus the agent, because a node is a real
  build/test environment, not a thin runner.

> The control plane, the cross-compiled node-agent, the OS-native
> service install, and the one-shot onboarding path are **built and
> tested**. Deployment mechanics below note where a step is real versus
> where a convenience (code-signing, automated
> backup wiring) is still intended-but-unimplemented.


Use this document to answer:

- Where can the control plane and node-agents run?
- What runtime assumptions must hold on the control plane and on each node?
- How is the cross-compiled node-agent packaged per OS?
- What must pass before a control-plane + agent rollout?
- How do we roll back a control-plane change or a bad node provision?

## Supported Tiers

| Tier | Status | Requirements | Blockers |
|---|---|---|---|
| Local Vrooli stack (control plane on Linux) | supported | Vrooli lifecycle, Go, Node/pnpm, SQLite path; owner token (cli-core `configure token` or `VROOLI_BRIDGE_API_TOKEN`) | Built and running as an ordinary Vrooli scenario. |
| Per-node agent service (Linux) | supported | Full Vrooli install with `vrooli` CLI on the node; node-agent installed as a systemd user service (requires linger) | Cross-compiled agent + `vrooli-bridge-agent service install` + one-shot onboarding are built and tested. Code-signing is still a convenience gap. |
| Per-node agent service (macOS) | build-verified | Full Vrooli install with `vrooli` CLI on the node; node-agent installed as a launchd LaunchAgent (requires a logged-in user) | Darwin builds and Linux-runnable launchd contract tests pass. Real-Mac lifecycle, reconnect, and onboarding evidence are required before support can be claimed; see the [platform support matrix](../../../../docs/reference/platform-support.md). |
| Per-node agent service (Windows) | build-verified | Signed native Vrooli/Bridge node bundle; node-agent installed as a passwordless Task Scheduler S4U task | The shared `platform-go` Task Scheduler installer, node-status contract, native PowerShell installer, no-code pairing request path, and `bridge-node.ps1` machine-side entrypoint are implemented and cross-built; real Windows install, reboot, removal, and clean-host evidence are still required. |
| Control plane on macOS | build-verified | Vrooli-the-platform installable/runnable on macOS | Real-Mac qualification is still required; Bridge does not add a separate platform gate. See the [platform support matrix](../../../../docs/reference/platform-support.md). |
| Control plane on Windows | gated P2 | Vrooli-the-platform installable/runnable on Windows | Native Windows full-project lifecycle remains outside the current qualification. |

### Bridge advertised endpoint

Bridge reserves API port `18767`. The endpoint selection order is an explicit
saved owner configuration, `BRIDGE_CONTROL_PLANE_URL`, `BRIDGE_TUNNEL_URL`,
then the control plane's concrete outbound IPv4 derived address. Auto-mDNS
names are not selected because remote nodes can resolve them differently. Set
and inspect the saved default through
`vrooli-bridge readiness configure` and `vrooli-bridge readiness status`.
`swarminator.local` is only a candidate name an operator may choose; Bridge
never enables mDNS or silently changes host naming. Tunnel mode is for
off-LAN/segmented nodes and is never selected automatically after a LAN block.
| Managed cloud / SaaS | out of scope (v1) | — | Bridge is single-owner fleet infrastructure, not multi-tenant SaaS. |

Today's deployment tier is the **Tier 1 local stack** described in the
[Deployment Hub](../../../../docs/deployment/README.md): the control
plane runs as an ordinary Vrooli scenario, and each node runs a full
Vrooli install plus the node-agent service.

### Installation footprint contract

Bridge supports two explicit host installation modes:

| Mode | Source of truth | Activation rule | Current evidence status |
|---|---|---|---|
| Complete | The target's canonical onboarding selection expanded to the complete platform closure | The signed shipment manifest and content digest must match before activation | Contract and focused closure tests exist; clean-target native certification remains required |
| Selective | The same onboarding selection authority, expanded to the union of requested scenarios, resources, tools, safeguards, and shared runtime inputs | Unrelated repository content is excluded; a changed or incomplete digest refuses activation and preserves the previous generation | Bridge/onboarding integration is under qualification; no selective mode is certified from cross-compilation alone |

Selective mode is not a second configuration system. Presets and operator choices
are rendered into the same versioned onboarding document, and onboarding owns the
applied configuration. Bridge retains the target-addressed intent, shipment
reference, and activation receipt. The receipt must identify the target, closure
digest, artifact/item references, destination generation, and terminal outcome;
it must not contain credential values. A failed transfer, path escape, symlink
escape, platform mismatch, or digest mismatch must leave the previous active
generation untouched so the operator can resume or roll back safely.

## Runtime Requirements

### Control plane

- API port: fixed at **18767** by the Bridge service manifest (and injected as
  `API_PORT`). Lifecycle fails rather than silently moving it on collision.
- UI port: assigned by lifecycle as `UI_PORT` (React fleet dashboard).
- Storage: SQLite via `api-core/storage` holding control-plane
  metadata — nodes, pairings, capability snapshots, jobs, dispatch and
  provisioning audit, and version history. Schema is Postgres-compatible
  for forward scale.
- Owner identity: scenario-authenticator (fail-closed) gates control-plane access.
- Off-LAN reach: tunnel-manager supplies the public tunnel URL that
  off-LAN node-agents dial; on a trusted LAN, agents reach the control
  plane directly (mDNS auto-discovery is a P1 convenience).
- No third-party runtime resource is required for the core control plane.

### LAN discovery firewall permission

The optional trusted-LAN discovery path uses DNS-SD over UDP 5353: IPv4
multicast `224.0.0.251` and IPv6 multicast `ff02::fb`. The Bridge responder and
the agent browser need permission on the selected private interface; the
control-plane API still needs TCP `API_PORT` from the node.

- Linux: allow UDP 5353 multicast on the trusted interface in the host
  firewall (for example, the `mdns` service in firewalld or an equivalent
  narrow rule in ufw).
- macOS: approve the local-network/app-firewall prompt for the Bridge or
  installed agent when the operating system presents it.
- Windows: the native PowerShell installer and `bridge-node.ps1` machine-side
  join are implemented and cross-built (Task Scheduler S4U service, no-code
  pairing request, node-status ONLINE proof). Real Windows install, reboot,
  removal, and provisioning-helper IPC ACL evidence remain unqualified.

If multicast or the firewall permission is unavailable, use the documented
manual control-plane URL. mDNS is never required for off-LAN bootstrap.

### Control-plane firewall admission for machine joins

See the [Add a Machine guide](../guides/add-a-machine.md) for the end-to-end
join flow and exact copyable commands; generate one from the live endpoint with
`vrooli-bridge readiness join-command --os unix|windows --name <node>`.
A machine-initiated join (`bridge-node.sh` / `bridge-node.ps1`) dials the
control plane; the node still opens no inbound ports. If the control plane's
host firewall (for example UFW) blocks TCP 18767 before the joining machine can
submit its pairing request, the owner can admit that machine's candidate IP
through the same setup-managed broker used for onboarding admission:

```bash
vrooli-bridge readiness firewall-preview --candidate-ip <machine-ip>
vrooli-bridge readiness firewall-allow --candidate-ip <machine-ip> --confirm true
```

The Bridge UI exposes the same controls in the "Add a machine" join panel and
prefills the candidate reported by a pending pairing request. Rule mutations
stay narrow (one unicast IP, TCP 18767), owner-confirmed, and recorded.

### Node

- A complete Vrooli install, or a verified selective closure for the requested
  capabilities, with the root `vrooli` CLI present (bootstrap can install this
  as part of provisioning).
- The node-agent service, plus an **outbound** path to the control plane
  (direct on LAN, or via the control plane's tunnel URL off-LAN). No
  inbound ports are opened on the node.
- Toolchain/runtime headroom appropriate to the work the node accepts
  (the agent self-reports readiness: toolchain present, disk headroom,
  container runtime up).

## Packaging

| Surface | Packaging Details |
|---|---|
| Control-plane API | Go binary built by the scenario lifecycle. |
| Control-plane UI | Vite production bundle served by `ui/server.js`. |
| Control-plane CLI | Go CLI installed through scenario manifest install hooks; full headless parity with the UI. |
| Proto | Wire contracts for control-plane↔CLI and control-plane↔node live under `packages/proto/schemas/vrooli-bridge/`; generated clients are shared artifacts. The node↔control-plane protocol is proto-versioned with a `DiscardUnknown` backward-compat policy. |
| Node-agent | One Go codebase cross-compiled `CGO_ENABLED=0` for `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64`, and `windows/arm64`. Cross-compilation is **built** (`agent/Makefile` `matrix` target + the `agent/build/crosscompile_test.sh` gate, all six targets green). Each build registers as the platform-native service via the rendered unit (see Node-agent below). Code-signing is not yet implemented. |
| Node bundle contract | `packages/node-bundle` owns the shared target matrix, asset/installed filenames, and freshness suffix; `internal/nodebundle` and `cmd/vrooli-dist --node-bundle` own the build orchestration for the Vrooli CLI, Bridge CLI, node-agent, emergency-watchdog, and autoheal-loop for every target. Release packaging, Bridge onboarding prebuilds, and `vrooli node install-release` consume that same contract; the prebuilt support binaries let the minimal profile satisfy required watchdog safeguards without Go. The release installer resolves the selected setup profile too: `minimal` (or explicit `--no-resources`) skips managed-service resource artifacts, so a presence-only node stages only the CLI, source tree, and node bundle. |

Onboarding a fresh node requires no separate per-node installer executable.
Two sanctioned entry surfaces exist:

- **One-shot onboarding (recommended).** The owner points the control
  plane at a raw SSH host (`vrooli-bridge onboard start …`, or the UI
  OnboardNodeForm). The `onboard` domain establishes passwordless SSH
  first-touch and drives either source mode. With `--source working-tree`, it
  ships the live tree, detects the node target, cross-builds `vrooli`,
  `vrooli-bridge`, and the node-agent on the control plane, transfers them with
  freshness sidecars, pushes `bootstrap/bootstrap.sh`, and issues a single-use
  pairing code server-side (injected over SSH stdin, never argv/logs),
  runs the script, and confirms the node is ONLINE — as one durable,
  cancellable, restart-reconciled `OnboardingOp` the operator blocks on
  with `onboard watch`. See
  [`RUNBOOK.md`](RUNBOOK.md#onboarding-a-node-one-shot) and
  [`../concepts/FLOWS.md`](../concepts/FLOWS.md#one-shot-node-onboarding).
  On Darwin, the bootstrap then rebuilds the Vrooli CLI and Device Control
  companion on the target with CGO and the Apple SDK; the native companion is
  verified as Mach-O with ScreenCaptureKit/CoreGraphics linkage before pairing.
  After pairing, Bridge verifies the agent and the final SSH identity. A
  machine profile can still request configuration, even if the initial setup
  selected no workloads. For a configuration handoff over a POSIX shell,
  Bridge looks for `vrooli-onboarding` in the account's runtime directory and
  on its command path. If the command is missing after Bridge has decoded
  the selection into a temporary file, the installed `vrooli` CLI
  runs `VROOLI_SETUP_COMPONENTS=api vrooli scenario setup vrooli-onboarding`
  to prepare the command and API. Onboarding then starts as needed, applies
  the selection and reports readiness. A readiness check cannot install a
  missing command. An online agent alone proves pairing.
  Startup checks tools for the environment saved by the joining account's
  completed setup. A production node can therefore accept a selection over
  a new SSH session without installing development-only code generators.
  A failed application change fails the operation even if the subsequent
  readiness check also finds a pending credential or safeguard. Once all
  changes have applied, outstanding readiness items appear separately as
  `configuration_incomplete` in the node registry. Inspect the operation's
  per-item results before retrying the same machine.
- **Manual bootstrap (fallback / air-gapped first touch).** Run
  `bootstrap/bootstrap.sh` directly on the node with
  `BRIDGE_PAIRING_CODE` in the environment (or run `vrooli node join`). The
  launcher uses an explicit `--vrooli-bin` or the signed release CLI, installing
  only that CLI from the authenticated release (`install.sh --cli-only`) when
  absent, and delegates orchestration to the shared Go engine. The engine
  clones Vrooli at a pinned revision. On Linux and macOS, the joining account
  runs `vrooli setup` so it owns the resulting tools and package snapshots.
  System operations can use passwordless sudo when available. Setup reports
  any root-required requirements it had to skip. The engine then builds the
  agent and CLI, generates the node key, redeems the pairing code (pinning the
  control-plane key **before** the code is burned), installs the OS-native
  service, enables headless auto-start, and verifies the dial-out channel
  is live. It is idempotent — a re-run after a partial failure converges,
  and a fully-onboarded node re-run changes nothing. Marker grammar, step
  list, and exit codes are documented in
  [`../../bootstrap/README.md`](../../bootstrap/README.md).

The one-shot path never pulls a GitHub release: working-tree mode cross-builds
from the copy of the local tree that it sends, and pinned mode cross-builds from a clean temporary
worktree at the resolved commit when that commit is available in the
control-plane checkout. Linux and Windows can therefore reach ONLINE from the
transferred bootstrap bundle without building on the node; Darwin is the
deliberate exception because cross-builds cannot represent its Keychain and
ScreenCaptureKit/CoreGraphics linkage. Darwin setup installs Go, then rebuilds
and verifies the native Vrooli CLI and Device Control companion from the exact
tree sent over SSH. If pinned prebuild is unavailable, profiles that install Go
fall back to a node-side source build; low-resource profiles fail early because
they require prebuilt artifacts.

For a working-tree transfer, Bridge checks that the offline Proto sources
will travel with the checkout. That includes the Go packages listed in
`packages/proto/vendor/modules.txt` and both Buf source trees. If the error
names a missing file, check the ignore rules and follow the
[Proto package instructions](../../../../packages/proto/README.md).
The new computer verifies the committed contracts and publishes its own
first snapshot during **Generate packages**.

After onboarding, a Mac with restricted outbound access can use the
[verified SSH link](RUNBOOK.md#macos-desktop-activation). A green presence
indicator confirms connectivity only. Qualify desktop access independently
under the signed-in user before offering a remote display.

## Node-agent

The node-agent is the cross-compiled client installed on each trusted node
(OT-P0-007). It holds a dial-out channel to the control plane, runs allowlisted
jobs as the **non-privileged runner** (`internal/exec`), and runs provisioning
through the **structurally separate privileged helper** (`internal/privsep`) —
two distinct OS principals, never one flagged process (DECISIONS.md two trust
tiers).

The runner keeps cancellation bounded to the launched job tree: Unix uses a
dedicated process group, while Windows uses a kill-on-close Job Object. This
prevents a cancelled allowlisted command from leaving child processes behind;
the Windows path is cross-built and unit-covered, while native Windows
execution evidence remains part of the gated host qualification.

**Service install (built — `agent/internal/service`).** The agent both renders
and installs its own platform-native background-service unit. The rendered unit
and the installed unit share one `serviceDefinition`, so the running service argv
byte-matches what `--print-service-unit` prints.

- `vrooli-bridge-agent service install|status|uninstall` — install writes the
  native unit to the OS location and enables it; status reports whether the unit
  is loaded/running; uninstall stops and removes it. Install is idempotent (a
  re-run converges to the same enabled unit).
- `vrooli-bridge-agent --print-service-unit …` still emits the native unit as
  text (for review or hand-install) without touching the system.
- Native unit per OS (`service.NewManager()` selects by `runtime.GOOS`; there are
  no scattered GOOS checks and no hardcoded paths):
  - **Linux** → a `systemctl --user` unit `vrooli-bridge-agent.service` under
    `~/.config/systemd/user`. Headless auto-start requires
    `loginctl enable-linger <user>` (the onboarding path runs this in the
    `autostart` step).
  - **macOS** → launchd. SSH-only/headless sessions use the machine-wide
    `com.vrooli.bridge.vrooli-bridge-agent` LaunchDaemon under
    `/Library/LaunchDaemons`, so auto-login is not required. A GUI-domain
    session may use a LaunchAgent under `~/Library/LaunchAgents`; that mode
    retains macOS's auto-login prerequisite (see [`RUNBOOK.md`](RUNBOOK.md#mac-mini-onboarding)).
  - **Windows** → the platform-native Task Scheduler installer registers a
    boot-triggered S4U task for the configured user (no stored password), and
    status verifies the on-disk task definition matches the requested service.
    The helper uses a principal-bound named pipe. Live install, onboarding,
    reboot, and removal are not yet exercised on a native Windows host.
- The two trust tiers install as distinct OS principals: the non-privileged
  runner as its service user, and the **privileged provisioning helper** as its
  own separately-installed unit.

**Provisioning (built — `internal/privsep` + control-plane `internal/provision`).**
A `provision sync <node> --revision R` brings the node to revision R via a typed
step plan — `git fetch` → `git checkout R` → `vrooli setup` — never a shell
string. It is idempotent (re-running converges) and rolls back to the prior
revision on a failed setup so a bad revision never strands the node. Progress,
the resulting version, and the terminal outcome stream back as durable, audited
`ProvisionEvent`s the operator blocks on with `provision wait <op-id>`.

## Release Checklist

### Control plane

- [ ] `make setup` passes.
- [ ] `make test` passes.
- [ ] PRD operational targets have linked requirements.
- [ ] Proto wire contracts are regenerated and drift-checked; the
      node↔control-plane protocol version is bumped if the wire changed,
      and the compatibility window for older agents is documented.
- [ ] `docs/manifest.json` maturity reflects current docs.
- [ ] `RUNBOOK.md`, `OBSERVABILITY.md`, and `SECURITY.md` are active or
      explicitly not-applicable.

### Node-agent / fleet rollout

- [ ] New agent build is cross-compiled and packaged for every supported
      OS, and protocol-compatible with the control plane being shipped.
- [ ] Roll the agent to a canary node first; confirm dial-out presence,
      health, and a no-op typed job succeed before fleet-wide rollout.
- [ ] Compatibility gate: nodes on an agent too old for the new protocol
      are flagged "needs update" and excluded from incompatible work
      rather than dispatched to (OT-P1-001).
- [ ] Provisioning to a target revision R is idempotent and re-runnable;
      verify a node already at R is a clean no-op.
- [ ] Audit trail records the rollout (who, which nodes, outcome).
- Explicit node subsets are validated against the current registry before
  dispatch; any unknown or stale ID rejects the request instead of silently
  shrinking the requested fleet. Registered but offline/incompatible nodes
  remain explicit skipped results. After provisioner recovery, retry with the
  same pinned revision creates a new rollout record and preserves the failed
  attempt for audit.

## Rollback

## Desktop companion deployment

The macOS companion is deployed and upgraded by the Bridge onboarding and
provisioning path, but runs in the approved desktop user's LaunchAgent/user
context. It is not a Bridge root daemon and it is not installed by a routine
SSH session. Deployment must report binary version, active user, display
readiness, Screen Recording status, Accessibility status, and companion
health as typed facts. A release is not desktop-ready until a control-plane
probe can collect those facts from minimouse and the node can be revoked
without leaving an input-capable process behind.

## Managed services

Bridge can keep a small background program of another scenario running on a node.
`packages/platform-go/managedservice` lists each one: its file, its folder, the
owner-only socket it answers on and the only calls passed on to it. Bridge, the
agent and the owning scenario read the same row, and an unlisted program is
refused. Adding one means adding a row.

- `vrooli-bridge companion install <node-id> --service <id> --artifact-source
  <file>` installs or replaces it as a service of the node's own user: systemd,
  launchd or Task Scheduler. `inspect` and `remove` take the same `--service`.
- The agent fetches the program over its signed channel and replaces the old one
  only when size and SHA-256 are exactly what was announced.
- `remove` deletes the service, the program and its folder.
- The agent reports whether the node can host each one. `needs_full_access`: the
  node only sends readings. `store_needs_a_person`: its credential store does not
  open by itself after a restart. `starts_after_sign_in`: programs there belong to
  a desktop session, as on a Mac whose agent isn't a system daemon.
- On Linux, installing one lets the node's user run services without a login
  (`loginctl enable-linger`) if they don't yet. The node says so beforehand with
  the detail `will_start_without_sign_in`. Removing the last one puts it back,
  unless another unit was set up to start by itself since. With nobody signed in
  the agent waits, because the change would end it too.

### Control plane

Control-plane rollback is source-control based: revert the bridge
scenario to the prior project revision and restart via the lifecycle
(`make restart`). If a release changed the SQLite schema, restore the
control-plane database from backup before downgrading — see the
[`RUNBOOK.md`](RUNBOOK.md) backup/restore procedures. If the wire
protocol was bumped, downgrading the control plane may strand nodes on a
newer agent; pin or roll those agents back in step.

### Node

A failed provision must not strand a node. The privileged provisioning
tier is designed to automatically roll a node back to its prior revision
when `vrooli setup` fails (OT-P1-001), leaving the node on a known-good
build. For a bad agent rollout, re-provision the affected node(s) to a
known-good agent + revision, or revoke and re-bootstrap a node whose
trust or install is in doubt (revocation atomically kills its job and
provisioning rights). Automatic re-provisioning is the intended path;
manual re-bootstrap is the fallback. Self-healing re-provisioning of
drifted nodes is a later capability (OT-P2-004).

## Cross-References

- [`RUNBOOK.md`](RUNBOOK.md) — operator procedures, onboarding, backup/restore, fleet maintenance
- [`../../bootstrap/README.md`](../../bootstrap/README.md) — node bootstrap script contract (marker grammar, steps, exit codes)
- [`OBSERVABILITY.md`](OBSERVABILITY.md) — fleet health and telemetry signals
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — control plane / node-agent / dial-out design
- [`../concepts/INTEGRATIONS.md`](../concepts/INTEGRATIONS.md) — composed scenarios (device-sync-hub, test-genie, tunnel-manager, scenario-authenticator)
- [`../internal/SECURITY.md`](../internal/SECURITY.md) — trust tiers, mutual auth, allowlist posture
- [`../reference/configuration.md`](../reference/configuration.md) — env vars and lifecycle config
- [`../../PRD.md`](../../PRD.md) — scope, operational targets, launch sequencing
