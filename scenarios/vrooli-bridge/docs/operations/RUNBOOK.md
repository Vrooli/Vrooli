# Runbook — Vrooli Bridge

This document records operator procedures for running, diagnosing,
recovering, and maintaining the bridge control plane and the fleet of
node-agents it manages.

Bridge is the fleet control plane for an owner's trusted Vrooli nodes.
Operations span two surfaces: the **control plane** (a normal Vrooli
scenario) and the **nodes** (each a full Vrooli install running the
node-agent service that dials out to the control plane). The control
plane, node-agent, OS-native service install, and one-shot onboarding are
built and tested; procedures below note where a step is real versus where
a capability (automated backup wiring, retention pruning) is still
intended-but-unimplemented.

## LAN endpoint and admission

Bridge reserves API port **18767**. Before an onboarding operation transfers
source, runs setup, or issues a pairing code, it executes a bounded remote
probe from the candidate over the already-established SSH channel against the
exact selected endpoint's `/health`. A failed `control_plane_unreachable`
admission therefore consumes no pairing code and is not a pairing failure.
The selected endpoint and reachability mode are saved on the durable onboarding
operation; use `vrooli-bridge onboard status <op-id>` or `onboard list` to audit
the exact URL and mode that were tested after a run completes.
The Fleet dashboard obtains the same host-level summary from the owner-only
`GET /api/v1/readiness` endpoint: it reports the fixed port, configured/tunnel/
derived endpoint source, local API health, and the latest candidate evidence.
Use `vrooli-bridge readiness status` for the authenticated operator view. Set a
durable default with `vrooli-bridge readiness configure --endpoint <url>
--reachability-mode <lan|tunnel|manual>`; an explicit `onboard start
--control-plane-url` continues to take precedence for that single attempt.

For a Linux host using UFW, the owner can inspect, verify, allow, and revoke a
scoped rule for Bridge port **18767** from the Fleet dashboard ("Bridge
readiness" or the "Add a machine" firewall controls) or owner CLI once setup has
installed the privilege broker. For a failed SSH onboarding admission, actions
are bound to the **exact source IP recorded for the latest failed admission**;
a different IP is rejected. A machine-initiated join has no SSH admission
record: the agent reports its route-selected local endpoint in the pairing
request, the join panel prefills that candidate, and the owner may supply the
joining machine's IP explicitly when the firewall blocks the request before it
can reach Bridge:

```bash
vrooli-bridge readiness firewall-inspect --candidate-ip <candidate-ip>
vrooli-bridge readiness firewall-preview --candidate-ip <candidate-ip>
vrooli-bridge readiness firewall-allow --candidate-ip <candidate-ip> --confirm true
vrooli-bridge readiness firewall-verify --candidate-ip <candidate-ip>
vrooli-bridge readiness firewall-revoke --candidate-ip <candidate-ip> --confirm true
```

Read `readiness status --json` under `.host` for the advertised endpoint and local API health. Firewall reports preserve `.admission.status` and `.admission.evidence`. A verified inspection only confirms the broker completed its check. Check `available`, `active`, `rule_found` and `managed` separately. A missing observation is unknown. A missing exact rule does not exclude another rule, route failure, access point isolation or a different source address. Test the path from the joining computer.

Every change requires owner authentication and `--confirm true`. The setup-managed broker accepts fixed UFW arguments on its local Unix socket for one unicast address and TCP port 18767. If unavailable, use the supported elevated `vrooli setup` flow from the account that runs Bridge. Keep passwords out of scenario terminals.

Confirm the joining machine's current address on that machine, inspect and preview before allowing, then verify the exact rule and retry from the peer. A temporary trial needs a cleanup owner. Record whether this attempt added the rule and whether it is managed. Revoke only that new managed rule after the trial or a failed join, then inspect again. Existing and ambiguous rules need independent review. Rules persist across restarts and addresses can be reassigned. Network access supplies no device or job authority.

A hostname or `hostname.local` is only valid when the node can resolve it;
`.local` depends on mDNS, not on macOS. Prefer a DHCP reservation or managed
DNS for stable LAN addressing. The derived endpoint uses the control plane's
concrete outbound IPv4 address rather than auto-selecting `hostname.local`,
because multi-homed hosts can advertise a Docker bridge or IPv6-only mDNS
records that remote nodes cannot reach. Tunnel and manual URLs are also probed
from the candidate; Bridge does not silently select a tunnel to evade a blocked
firewall.

A Mac can reach Bridge during SSH setup while its background app lacks
[Local Network access](https://developer.apple.com/documentation/technotes/tn3179-understanding-local-network-privacy).
Keep the paired login and [select its connection](#macos-desktop-activation).
The system daemon can report presence at the login window. A desktop link also supports [owner sign-in](#macos-desktop-activation) through Apple Screen Sharing.

Use this document to answer:

- How do I start, stop, and inspect the control plane?
- How do I onboard a new node (including a headless Mac mini)?
- What do I check when a node goes offline, a provision fails, or a job hangs?
- How do I back up and restore the control-plane store?
- How do I pin a fleet revision, revoke a node, or prune history?
- Where should operational issues be recorded and escalated?

### A rented server (`ssh` mode)

A server that cannot reach this computer joins with reachability mode `ssh`
(Compute Manager chooses it for what it rents). Leave the endpoint URL empty and
name the machine. Bridge holds the way back open for as long as the machine is
registered, and reopens it after a dropped line or a restart of either side.

When such a node shows offline:

- Bridge's log says `way back from <machine> is down: <why>`.
- `the port is still in use there, or its SSH service does not allow
  forwarding`: right after a lost line, wait a minute; if it stays, check
  `AllowTcpForwarding` on the server.
- `would open the way back to its network`: turn off `GatewayPorts` there.
- `host key no longer matches`: the server was rebuilt. Remove the machine and
  join the new one.

Removing the machine closes the way back and forgets the server's host keys.

## Start / Stop / Status

### Control plane

Use lifecycle-managed commands from the scenario directory:

```bash
make setup
make start
make status
make logs
make stop
make test
```

The CLI alternative is `vrooli scenario start vrooli-bridge`, followed once by
`vrooli scenario wait vrooli-bridge`; use `vrooli scenario status vrooli-bridge`
only for a point-in-time diagnostic snapshot. Do not start the API/UI binaries
directly — the lifecycle owns process naming, ports, health checks, and
logs.

### Nodes

Nodes are not started from the control-plane host. Each node-agent is
installed as an OS-native service (systemd / launchd / Windows Task Scheduler
S4U task) and starts with the machine; it dials out to the control plane and
maintains presence. Operate nodes **through** the control plane:

- List fleet + presence/health: `vrooli-bridge nodes list`.
- Inspect one node: `vrooli-bridge nodes get <node>`.
- Revoke a node: `vrooli-bridge nodes revoke <node>` — atomically kills its
  job and provisioning rights.

All owner-gated verbs require an owner token. Sign the CLI in once with
`vrooli-bridge auth login --email "you@example.com"`; it prompts for the
password without echoing it and saves the returned owner session in the
per-user CLI config. For non-interactive use, pipe the password to
`vrooli-bridge auth login --email "you@example.com" --password-stdin`.
`VROOLI_BRIDGE_API_TOKEN` remains available for managed environments. In the
normal CLI flow, `vrooli-bridge auth refresh` can rotate the saved owner
session explicitly, and owner-gated commands make one transparent refresh
attempt on an expired access token.
**UI**, the console shows a sign-in screen instead: sign in (or create the
owner account) and it proxies same-origin to scenario-authenticator via the
bridge's `IdentityService`, keeping the JWT in browser storage until you sign
out; an expired token returns you to the sign-in screen. To add a
new node, use **onboarding** below (SSH first-touch) or the machine-side
`bridge-node.sh` / `bridge-node.ps1` one-command join, which installs the signed
node bundle, requests pairing, and waits for owner approval.

On the node itself, the agent service is managed with the platform's
service manager (`systemctl`, `launchctl`, or the Windows Task Scheduler task)
only for local recovery; routine fleet operations go through the control plane.

### Attached Android and iOS devices

Bridge stores the host-bound trust and reachability record for a peripheral;
device-control remains the owner of platform verbs and leases. Inspect the
inventory before selecting a device:

```bash
vrooli-bridge attached list
vrooli-bridge attached pair --host-node-id <node-id> --kind <android|ios> \
  --serial <device-serial> --transport <transport> --host-node-online true
vrooli-bridge attached revoke <attached-device-id>
```

The target projection exposes operation-specific readiness. A locked,
unauthorized, disconnected, stale, or missing adapter is an actionable
refusal, not a selectable target. A stable Android identity cannot move to a
different host or be reactivated after revocation; revoke and re-enroll only
after the operator has verified the replacement identity. Device-control
re-reads Bridge trust at the lease input boundary, so a revoked peripheral
cannot actuate through an already-held lease.

Physical install, launch, semantic assertion, capture, and stop evidence must
come from the platform owner on the attached device. A simulator or emulator
may provide repeatable fault-injection coverage, but it does not satisfy the
physical-device certification cell. If no controlled Android or iOS hardware
is available, leave that cell explicitly unmet.

## Onboarding A Node (one-shot)

For copyable commands and the two supported connection modes, start with the
[Add a Machine guide](../guides/add-a-machine.md); the
[Windows Node Qualification](WINDOWS-QUALIFICATION.md) checklist covers real
Windows-host acceptance, and this runbook owns the detailed recovery and
operational contract.

Onboarding turns a raw, SSH-reachable host into a paired, ONLINE,
auto-starting fleet node in **one durable operation**. A machine can also join
itself with the signed `bridge-node.sh` / `bridge-node.ps1` one-command
entrypoint, which submits a no-code pairing request and prints the confirmation
words for approval with `vrooli-bridge pair approve <id> --preset inventory --confirm ...`.
Compare the request ID and all three words on both machines first. Follow the
[release and setup checks](../guides/add-a-machine.md#join-from-the-machine)
before generating the machine command with
`vrooli-bridge readiness join-command --os windows --profile minimal --limit look-only --release-version "$APPROVED_TAG"`.
On Windows, `vrooli node join` needs an elevated Administrator token: use the
interactive self-elevating `bridge-node.ps1` path, or ensure the non-interactive
SSH logon itself carries an elevated token. The `onboard` domain drives SSH
 first-touch → candidate DNS/TCP/HTTP admission probe → push `bootstrap/bootstrap.sh` (a thin launcher that uses transferred prebuilt binaries or installs a signed release CLI) → issue a single-use pairing
code server-side (injected over SSH stdin, never argv/logs) → run the shared
`vrooli node join` engine → confirm the node is ONLINE. The op is server-owned: it survives
your client disconnecting and is re-attachable by id.

After the node is ONLINE, the canonical `connect` flow performs a named
target-bound protection step. On an interactive terminal it asks for a
break-glass passphrase, seals that passphrase locally to the node's pinned
identity key, and sends only the opaque envelope to Bridge. Bridge dispatches
the typed cleanup helper and waits for its terminal result; it never sees the
plaintext. Type the explicit token `SKIP` when protection must be declined;
an empty read is never treated as a decline because an Enter key pressed while
the long onboarding wait is still running can remain buffered until this
prompt appears. Running headlessly records the protection capability as
missing rather than claiming the node is protected.
The step is idempotent: matching material already present on the node is
reported as unchanged, while foreign or incomplete material is refused.

To complete protection later for an already-succeeded onboarding operation,
use the explicit recovery command. It uses the same opaque authorization JSON
contract as the standalone cleanup protection command:

```bash
cat "authorization.json" | vrooli-bridge onboard complete-protection --onboarding-op-id "<onboarding-op-id>" --machine "<machine-id>" --node "<node-id>" --target mini-01.local --scope all
```

The `onboard status` event history shows the `break-glass-provision` step as
completed, skipped/declined, or failed, so a node that declined protection is
visible as incomplete in both CLI output and fleet readiness.

## Remote desktop companion checkpoint

On Linux, provision the same-user systemd service and owner socket through the
[Device Control Linux runbook](../../../device-control/ops/desktop-companion/README.md).
Bridge companion inspect, install, upgrade, and revoke operate on those
provisioned units. A node that a person limited to looking still accepts the exact
opt-in desktop routes. The owner UI
shows ready only after Device Control verifies the bound graphical session.

When a node is online but desktop calls time out, inspect its Bridge agent
rejected-frame telemetry. A heartbeat proves the node can authenticate to the
control plane. It does not prove the node trusts the control plane’s current
signer. Repair a mismatched pin through the owner’s verified pairing authority.
Keep signed frame verification enabled. The node reader also exits when a lifecycle
fence closes admission, then reconnects through its normal backoff. A parked
SSE connection can therefore release its ingress admission during restart.


### macOS desktop activation

Use the [Mac qualification checklist](../../../device-control/ops/desktop-companion/README.md#macos-and-minimouse-qualification)
with the owner of the approved GUI account. The Bridge node agent and the
Device Control companion upgrade separately and use an owner-only local socket.
There is no companion TCP port to expose or configure. The desktop also works on a
node that a person limited to looking.

Use `vrooli-bridge onboard connect` with the approved host and login. Choose
one option during installation or an intended upgrade.

| Option | Connection after setup |
|---|---|
| `--desktop-companion` | The Mac connects directly. Allow the named Bridge app on the local network if macOS asks. |
| `--desktop-link` | Includes the companion. Bridge keeps a verified SSH fallback for this Mac pairing and prefers a live direct channel. |

For [remote sign-in](../../../device-control/docs/guides/portal-desktop-owner.md#when-a-screen-locks) use the verified desktop link and the system daemon running as the paired account. The Mac owner configures [Apple Screen Sharing](https://support.apple.com/guide/mac-help/turn-screen-sharing-on-or-off-mh11848/mac) or [Remote Management](https://support.apple.com/en-euro/guide/mac-help/mh11851/27/mac/27) for that account. For Remote Management, review the Observe and Control privileges. Leave the separate VNC password option off. Keep sharing private to trusted networks.

A status request checks the console and system service without opening a display. Before each check, review and connection, the Mac compares the system service’s local short name with the SSH account in the verified enrollment. A mismatch returns `account_mismatch` before contacting Screen Sharing. Both endpoints must support the account-bound protocol. Update a stale peer using the paired agent update flow. The policy field describes the evidence available for the paired account. Only Apple can accept sign-in.

| Policy | Evidence |
| --- | --- |
| `member` | Directory Services confirmed membership in the Screen Sharing group. |
| `managed` | A Remote Management launch marker was present. Current control rights are unknown. |
| `managed_control` | The applicable local setting lists control. Apple still decides access. |
| `managed_observe` | The applicable local setting indicates view-only access. |
| `managed_unassigned` | No direct control setting was found. A group or profile could provide access. |
| `no_group` | Directory Services reported that the Screen Sharing group was absent. |
| `unknown` | The agent could not confirm a policy. |

The local service checks general sign-in policy with Open Directory for its own account. A temporary lock, password change or policy refusal stops before the password form. An unavailable lookup leaves the decision with macOS. The service checks both the Apple Remote Desktop application support folder and the older system configuration path for an enabled launch marker. It consults the all-local-users setting or the paired user's direct setting only. These local hints never grant access. Screen Sharing group membership alone cannot confirm Remote Management privileges.

An explicit exclusion returns `account_restricted` and prevents a connection. **Sign in to Mac** gives the human owner a one-use ticket and the short name from their verified pairing. While typing, the owner has no connection to Apple's service. On submission the viewer can renew an unused ticket for the same owner. An account change ends the attempt before any login data is submitted. A renewal cannot displace an attached viewer.

After a refusal, **Check last sign-in** is a separate human operator action. Bridge signs a review request bound to the current node and challenge. The unprivileged Mac agent inspects only failed local Apple account events from the last 30 minutes. It reports whether the most recent visible name matches, differs, is missing or is private. It can also report no matching event or an unavailable check. This result can describe another local viewer during that window. It cannot establish a password error or grant access. No log lines leave the Mac. No screen opens and no sign-in ticket is issued. Do not grant extra log permissions for this feature.

Web Console connects over the authenticated link to the Mac’s loopback service. Only the Apple account method is accepted. No password goes in a Bridge API request. A different console owner, revoked link, or five-minute deadline ends the temporary session. Bridge records open and close events without recording the sign-in or desktop.

Both options build the native helper with the Mac SDK, including for a
minimal install. The fallback needs working SSH and initial pairing. It
carries signed Bridge messages over one local socket. It grants no new
scopes, display access or input lease. A different host key, SSH login,
client key or enrollment requires a new decision.

For an existing paired Mac with the new agent, keep the current enrollment.
Check the machine ID, active node and generation with `configuration get`.
If direct connectivity is blocked, enable the fallback for that exact tuple.
Use `--mode off` to remove it. Disabling the only available transport will
leave the node offline until it can dial out or you enable the link again.

```bash
vrooli-bridge configuration get "$MACHINE_ID" --json
vrooli-bridge machines desktop-link "$MACHINE_ID" --expected-node "$NODE_ID" \
  --expected-generation "$GENERATION" --mode on --json
vrooli-bridge nodes get "$NODE_ID" --json
```

Enabling is asynchronous. Confirm the node is online before updating the
agent or activating the companion.

### Update a paired Mac agent

Use `machines update-agent` for a locally signed Bridge app with a verified
desktop link. Repeating onboarding or repair can replace the enrollment.
Review the current IDs with `configuration get` as shown above. The preview
checks the controller's enrollment, link, presence and active work without
building or contacting the Mac.

```bash
vrooli-bridge --dry-run machines update-agent "$MACHINE_ID" \
  --expected-node "$NODE_ID" --expected-generation "$GENERATION" --json
vrooli-bridge machines update-agent "$MACHINE_ID" \
  --expected-node "$NODE_ID" --expected-generation "$GENERATION" --json
```

The controller builds only the agent from its configured checkout. An
update briefly interrupts connectivity. The paired user must already be
able to restart the exact launchd job, including noninteractive permission
for a system job. Bridge preserves the plist, login, companion, pairing,
desktop link and privacy choices. It verifies the new process connected
and returns the controller and locally signed binary digests. An identical
build skips the restart.

On a failed reconnect the Mac attempts to restore the prior signed app.
If the receipt is missing or recovery is unconfirmed, inspect the node,
the original launchd job and any retained backup under
`~/Applications/.bridge-update-*` before retrying.

### Activate the desktop companion

Inspect the registered online node first.

```bash
vrooli-bridge companion inspect "$NODE_ID"
```

When the verified executable is already staged under that account and the
owner wants to proceed, activate it for the primary display.

```bash
vrooli-bridge companion install "$NODE_ID" --display main --version "$VERSION"
```

For a separate delivery, build on a Mac with the Apple SDK and matching target
architecture. Set `TARGET_HOME` to the absolute path of the approved GUI
account's home directory on the target Mac. Use the chosen release in `VERSION`.

```bash
cd scenarios/device-control
CGO_ENABLED=1 GOOS=darwin GOARCH="$(go env GOHOSTARCH)" make companion-build COMPANION_VERSION="$VERSION"
otool -L api/device-control-companion
vrooli-bridge companion install "$NODE_ID" --display main --version "$VERSION" \
  --artifact-source "$PWD/api/device-control-companion" \
  --artifact-name device-control-companion \
  --artifact-dest "$TARGET_HOME/.vrooli/bin/device-control-companion"
```

Verify ScreenCaptureKit, CoreGraphics and CoreVideo in the `otool` output
before delivery. A portability
build with cgo disabled cannot capture the Mac display. With artifact delivery,
the typed operation stays in `artifact_pending` until the authenticated
placement receipt arrives. A rejected placement cannot start the LaunchAgent.
The agent accepts only the exact executable path under its own account.

Inspect the live readiness result before attempting a connection. A valid
control-plane signature, exact typed method and authenticated local peer are
required for desktop calls. Web Console uses same-origin Connect JSON. Bridge
keeps signaling and revocation on their signed channels. Native capture needs an active, unlocked Aqua desktop. A loaded LaunchAgent can still report
`mac_console_inactive` at the login screen or `mac_console_mismatch` when
another account owns the console. See the [Mac readiness guide](../../../device-control/docs/internal/TESTING.md#macos-and-minimouse)
before retrying. The local user grants Screen Recording and Accessibility to
the installed Device Control companion. The Bridge app has a separate network
role. WebRTC requires FFmpeg with libvpx VP8. HTTPS frames can work without it.

Use `vrooli-bridge companion revoke "$NODE_ID" --reason "$REASON"` with
confirmation to unload the agent and prevent it from restarting at login.
Wait for the revoke receipt before a separately approved
`vrooli-bridge companion remove "$NODE_ID"`. Removal deletes the companion
binary and its private configuration. No clipboard content, personal screenshots,
keys, SDP credentials or input traces belong in operational evidence.

### Canonical one-command connection

Use this command for the normal operator flow:

```bash
vrooli-bridge onboard connect --host mini-01.local --user admin
```

For a known Mac, include its machine ID, the paired operating system
login and the existing Credential Authority reference for recovery.

```bash
vrooli-bridge onboard connect --host "$HOST" --machine-id "$MACHINE_ID" \
  --user "$LOGIN" --password-credential "$LOGIN_REFERENCE" --desktop-link
```

Bridge resolves the password only if first touch or recovery needs it.
Onboarding retains the SSH trust record. Keep credentials in Credential
Authority and out of arguments, transcripts and terminal history.

After successful first touch, subsequent runs reuse Bridge's per-Machine SSH
key and do not resolve or prompt for the password.

When Bridge must pair a replacement Node for that same durable Machine, it
reads the current non-revoked Node's registry-approved execution scopes and
copies those exact grants into the new pairing request. An empty list keeps
the replacement at zero execution permissions even if it needs a new key.
A revoked Node's replacement joins like a new computer, with full control
by default.
The `machines repair <machine-id>` recovery command follows the same rule.

#### Wallet recovery reconnect contract

For Scenario-to-Cloud wallet recovery, the approved Bridge scope is exactly
`scenario-to-cloud:read`. The consumer checks `nodes get <node-id> --json`,
`machines get <machine-id> --json`, and `nodes doctor <node-id> --json` before
fetching any recovery artifact; it requires the selected Node to be the
Machine's current lineage entry and the exact scope to be present. It repeats
these checks before the signed post-restart proof. A mismatch, revoked/old
lineage, missing scope, stale heartbeat, disconnected channel, or
non-dispatchable node stops the consumer before DBM restore or Treasury proof.

After any second disconnect, use the canonical `onboard connect` command above
with the same `--machine-id`. Once it reports success, inspect `machines get`
and `nodes doctor`, then pass the current Node ID and Machine ID to the
Scenario-to-Cloud restore/proof commands documented in the
[portable wallet recovery guide](../../../scenario-to-cloud/docs/guides/treasury-portable-wallet-recovery.md).
The connect path reuses Bridge's per-Machine key after first touch; it does not
ask for the stored SSH password again. Recovery still requires the operator to
provide the off-host wallet secret once through stdin. Connection/readiness is
not evidence that the remote DBM destination is qualified or that recovery
completed.

The target must be a remote machine. Bridge rejects its own control-plane
hostname, loopback address, or local interface address so an operator working
inside an SSH session cannot accidentally onboard the machine running Bridge.
If multiple active Machines share a locator, pass `--machine-id` after the
duplicate identity has been reconciled; Bridge never guesses between them.

On first touch, Bridge preflight resolves one durable Machine and the command
opens one masked SSH-password prompt. Bridge installs its own per-Machine key,
records only key/host fingerprints and non-secret connection metadata, pairs the
node, performs a final key-only SSH check, and waits for ONLINE. The same
command after a Bridge restart reuses that Machine and key without prompting.

If the key is missing or revoked, `connect` stops before starting an operation
unless an explicit password recovery path is supplied. Ambiguous Machines and
changed host keys fail closed and require operator review. The SSH password is
never placed in argv, SQLite, operation events, logs, or evidence. Use
`--password-credential` with the existing Credential Authority identity shown
above when one is available; Bridge resolves it only after preflight requires a
password. Use `--password-stdin` or `$BRIDGE_SSH_PASSWORD` for headless recovery
when no approved stored credential applies. The lower-level `onboard start`
verb remains available for automation and uses the same server-owned preflight
resolver.

CLI path (owner-authenticated; `auth login` first):

```bash
# `start` NEVER prompts automatically. Supply the SSH password one of three ways (or the
# UI onboard form on the fleet dashboard — the equivalent browser path):
#   --password-stdin       pipe it in (e.g. from `read -s` or a secret manager)
#   --prompt-password      explicit opt-in masked TTY prompt
#   $BRIDGE_SSH_PASSWORD   ambient env var for programmatic runs
# With none of these, start proceeds only when preflight proves the Bridge key is trusted.
# The password rides once in the request body — never argv, never stored.
# Passwordless sudo is provisioned at first touch by default
# (--provision-sudo); pass --no-provision-sudo to opt out and let
# root-required setup steps degrade loudly.
read -rs SSH_PW && printf '%s' "$SSH_PW" | vrooli-bridge onboard start \
  --host mini-01.local --user admin --password-stdin && unset SSH_PW

# Shape the node's setup with an explicit profile (else its own defaults apply):
vrooli-bridge onboard start --host mini-01.local --user admin --prompt-password --preset production

# Block ONCE on the terminal outcome (never poll); exits non-zero on failure:
vrooli-bridge onboard watch "<op-id>"

# Inspect full step history at any time:
vrooli-bridge onboard status "<op-id>"
vrooli-bridge onboard list --host mini-01.local
```

Key flags: `--revision` (default `@cp` = the control plane's current
commit; pass an explicit already-pushed SHA/branch when HEAD is
unpushed), `--name`, `--capabilities`, `--control-plane-url` (the dial-back
URL the node pairs to; defaults to the server's `$BRIDGE_CONTROL_PLANE_URL`,
else the control plane's own derived LAN address — zero configuration
required), `--verify-timeout`, `--skip-setup`, `--skip-prereqs`. A non-empty
`--capabilities` value during onboarding enables the agent's typed control
frame handler; it does not grant authority. The registry's approved execution
scopes still decide which jobs may run. The UI path
is the **OnboardNodeForm** on the fleet dashboard (same durable op, live step
states, failure-taxonomy rendering), including the same password,
control-plane-URL, setup-preset, and source-mode inputs.

**Profile-driven setup.** The node-side `vrooli setup` is the sole
machine-provisioning authority. Setup runs as the target user. On Linux Bridge
may invoke the whole setup under verified passwordless sudo; on macOS it remains
unprivileged so Homebrew can run, and only a genuinely privileged operation may
use its explicit policy. Without available privilege, **blocked root-required
requirements are named loudly** in the `setup` step detail — a warning in the op
step events / `onboard watch` / UI, not a platform-gate failure. The setup
profile is operator-chosen through one preset flag on the Bridge CLI and UI and
reaches the node's `vrooli node join` flags and then `vrooli setup` directly:

| Flag (CLI + UI) | Maps to | Values |
|------|---------|--------|
| `--preset` | `vrooli setup --profile` | `presence` \| `minimal` \| `development` \| `production` (plus registered policy presets) |

**Default:** `production` for a new computer, in the UI and in the CLI, so that
it can run apps and the first computer can do everything with it. A computer that
is already known keeps what it is set up for. `presence` (setup profile
`minimal`) only connects it. Presets are validated and resolved
through the shared `packages/setup-contract` registry, then passed as argv to
`vrooli setup` without shell interpolation. The setup sentinel is keyed on the profile **and** exact source
identity (working-tree digest, release source digest, pinned commit, or prebuilt
fingerprint), so a new release/commit or profile change re-runs setup while an
identical re-run no-ops. Re-running the machine command preserves pairing and
converges the service onto the new binaries.

`rental` is for a rented server that another app joins: it is set up like
`presence`, and then receives the apps it is rented for (System Monitor) as
finished packages, so it needs no Go, Node or build. This computer makes each
package with `vrooli scenario package` and sends it over the join's SSH
connection (step `packaged-apps`). It needs that command in the installed CLI,
the app's screens already built here, and a server with the same system and
processor. A dry run of a `rental` join says whether all that holds. A package
that fails to arrive leaves the computer joined and named in the step.
`rental-apps` then sends only the packages: it logs in, puts them into the
checkout that is there and changes nothing else, so files changing here don't
matter to it.

A server's address and SSH port together are what a Machine claims, so several
servers behind one address are separate Machines.

Preview the resolved work with `vrooli node plan` (`--json` for the
schema-versioned machine-readable form): it reports platform, setup profile and
posture, source and pairing modes, native service manager, ordered steps with
static skip reasons, prerequisites, expected artifacts, and warnings without
running commands or writing state.

Local checks use `vrooli node status` (`--json` for machine output,
`--check` for a non-zero exit when unhealthy). It combines the agent's fresh
online record with pairing files, saved non-secret join intent
(`join-config.json`), the last non-secret `bootstrap-report.json` join outcome
(including failed step/detail), install-ledger service evidence, native service
state, setup sentinels, and canonical runtime/safeguard artifacts, and prints
exact next commands. After the first join, bare `vrooli node join` reuses saved
intent to converge/repair; `--ignore-config` discards it for a fresh join.

When a machine re-runs `bridge-node.sh` / `bridge-node.ps1` (or
`vrooli node join` after a release update), the engine:
- runs setup again for the new source identity,
- compares linked/prebuilt binary hashes against the service-install marker,
- removes the stale local `node-status.json`, restarts/reinstalls the native
  service (removing the old Windows task first), and
- requires a fresh connected status record from the restarted agent before
  reporting ONLINE.

For Darwin working-tree onboarding, omitted resource and scenario selections are
finalized as `none` so the target does not inherit enabled workloads from the
shipped checkout before typed onboarding selection is applied.

**Source mode — pinned vs working-tree.** By default the node clones the
`--revision` from the clone remote, which must be **pushed** (the control-plane
preflight hard-fails an unpushed commit). For owner **development/validation**,
`--source working-tree` ships the control plane's **local working tree** over SSH
so uncommitted work onboards without a commit or push:

```bash
vrooli-bridge onboard start --host mini-01.local --user admin --source working-tree
```

In both source modes, after the node target is known, the control plane
cross-builds exactly one target for `vrooli`, `vrooli-bridge`, and
`vrooli-bridge-agent`. Working-tree mode first copies the files it will send
into Bridge's cache folder (`checkout/1`, about 1.3 GB, kept for the next time)
and builds from that copy, so changes made here meanwhile reach neither the
files nor the programs. A copy that doesn't build is taken again, up to three
times, if the files are different by then. The cache folder can be deleted while
nothing is being sent;
pinned mode materializes the resolved commit into a clean temporary worktree and
builds from that. The node receives the binaries plus `.fp` sidecars, runs the
transferred `vrooli setup`, and performs no `go build`; a node that starts
without Go can therefore reach ONLINE with a low-resource profile. Watch output
includes the `prebuilt-artifacts` step and `received prebuilt binaries` detail.
Pinned mode falls back to node-side source build when the commit is unavailable
locally, but low-resource profiles fail early because they require the prebuilt
bundle.

A working-tree node records **dirty provenance** — its revision renders
`"<base>+dirty"` in `nodes list`, node detail, and the fleet UI.

**A ship updates the node's checkout in place.** The node reports which files it
already has, by content, and only the others are sent, so a ship that breaks off
goes on where it stopped (the `sync-tree` step says `sent N of M file(s)`).
Afterwards a file is removed only if an earlier ship delivered it, or the
checkout there has it committed, and the tree no longer has it. Everything else
stays: a new file somebody made on that computer, gitignored scenario data
(`scenarios/*/data`), build output, `node_modules`, and `.git`.

**Private work is never sent.** A ship carries what is committed, and new files
in the product's folders or beside a committed file. It leaves out what the
repository contract leaves out of a copy (`mini_vrooli_bundle`), and everything
else kept in the checkout, such as `output/`, `artifacts/` or a note at the top.
After setup, running scenarios whose build is stale are restarted
(`restart-stale` step), and earlier onboarding artifact directories are pruned
(`prune-artifacts`).

### Updating a node

For an existing linked Mac that only needs a new Bridge agent, use
[Update a paired Mac agent](#update-a-paired-mac-agent). It preserves the
current enrollment. A full checkout update has two separate options.

- **Ship the working tree** — re-run `vrooli-bridge onboard connect --host <host>
  --user <user> --source working-tree` to push your current uncommitted work.
  Nothing needs to be committed.
- **Follow a branch** — `vrooli-bridge follow set --node <id> --branch agi` keeps
  the node on the branch's newest commit. Bridge checks the branch every five
  minutes (`BRIDGE_FOLLOW_INTERVAL`) and, when it moves, runs `provision sync`
  to the new commit (audited as `bridge:follow:<branch>`). `--now` also sends
  the current head immediately. `follow list`, `follow check --node <id>`, and
  `follow unset --node <id>` inspect, force, and stop it.

Following starts with the branch's *next* commit, so a node carrying a
working-tree ship keeps it until the branch actually moves. A provision then
replaces the shipped overlay with the commit (ignored files survive). A head
that was sent is never re-sent, even if its provision failed; a refused send
(node offline, helper missing) is retried on the next check.

Provisioning needs the node's privileged helper and a git checkout. Onboarding
installs both: with passwordless sudo the helper runs as root from
`/usr/local/libexec/vrooli-bridge/vrooli-bridge-agent` (never a file the
runner can replace) and does its git, setup, and restart steps as the checkout
owner; a working-tree checkout gets a shallow git base from `--repo-url`.
`nodes list` shows `update=provision` once both are in place. Pass
`--no-provision-helper` to skip the helper.

Failed onboarding records a reason such as `ssh_setup_failed`,
`pairing_failed`, `bootstrap_failed` or `verify_online_failed`.
`onboard cancel <op-id>` stops a pending operation and may leave a partial
install. Check the current node and generation before trying again. Pairing
can succeed before the final connectivity check fails. In that case,
restore connectivity for the active enrollment first.

### Mac mini onboarding

Onboarding a headless Mac mini uses the same `onboard start` flow, but
macOS imposes manual pre-steps the control plane cannot perform remotely,
and an **evidence-tier dependency** (below) that must be satisfied first.

**Evidence-tier dependency.** The Darwin setup gate is open and Bridge now
uses setup's structured terminal result: only an explicit
`unsupported_platform` category maps to onboarding exit `3`. A missing tool,
privilege policy, network, or checksum failure remains a normal setup failure
(exit `1`) with its remediation preserved. macOS remains build-verified until
the real-hardware ladder is recorded; do not use `--skip-setup` as a substitute
for qualification. See the canonical [platform support matrix](../../../../docs/reference/platform-support.md).

**Manual pre-steps on the Mac mini (operator, one-time):**

1. **Enable Remote Login (SSH).** System Settings → General → Sharing →
   Remote Login → on, for the admin user. This is the SSH target
   `onboard start --host … --user …` connects to.
2. **For headless operation**, use the machine-wide `com.vrooli.bridge.vrooli-bridge-agent` LaunchDaemon under `/Library/LaunchDaemons`. A GUI LaunchAgent starts only after login. Leave automatic login off. For interactive access, use [Mac desktop activation](#macos-desktop-activation).

**Docker is not an onboarding pre-step.** Nothing in pairing or coming
ONLINE needs Docker — it matters only later, when a dispatched job runs a
container workload. Docker is a `vrooli setup` requirement (the `docker`
requirement), so setup — not onboarding — owns provider reconciliation. On
macOS the ladder first adopts a healthy local or remote Docker Engine-compatible
provider (for example OrbStack, Rancher Desktop, or Docker Desktop), and
otherwise provisions/verifies headless Colima. These are optional provider
choices, not a macOS contract. A GUI session is required only when the selected
provider requires one; it is never needed to bring the node ONLINE.

**Then onboard from the control-plane host:**

```bash
vrooli-bridge auth login --email "you@example.com"
vrooli-bridge onboard start --host mini-01.local --user admin --name mac-mini-01 --revision "<already-pushed-sha>"
vrooli-bridge onboard watch "<op-id>"
```

Verify success: the op reaches SUCCEEDED, `nodes list` shows the node
ONLINE, and on the mini `launchctl print gui/$(id -u)/com.vrooli.bridge.vrooli-bridge-agent`
shows the agent running. Local agent recovery on the mini uses
`vrooli-bridge-agent service status|install|uninstall`; routine fleet
operations go through the control plane.

See the canonical [platform support matrix](../../../../docs/reference/platform-support.md)
for the current evidence tier. Do not assume `vrooli setup` succeeds on a mini
until the target hardware has completed the recorded qualification ladder.

## Protected cleanup and enrollment-based recovery

Bridge-managed cleanup is the supported path for removing Vrooli-owned state
from a remote node. The operator terminal procedure is emergency-only: use it
only when the node is both unreachable and unmanageable, and never target the
current control-plane host.

### Protect a node during onboarding or repair

Break-glass protection can be established remotely through the Bridge agent.
The operator supplies the passphrase as JSON on stdin; the CLI seals it locally
to the node's published key and sends only the opaque envelope through Bridge.
The passphrase is not accepted from an environment variable, argv, or a file.

```bash
read -r -s -p 'Break-glass passphrase: ' BRIDGE_BREAK_GLASS_PASSPHRASE
printf '\n'
jq -n --arg passphrase "$BRIDGE_BREAK_GLASS_PASSPHRASE" '{passphrase:$passphrase}' | vrooli-bridge cleanup provision-break-glass --machine "<machine-id>" --node "<node-id>" --target "<target-hostname>" --scope "vrooli:uninstall"
unset BRIDGE_BREAK_GLASS_PASSPHRASE
```

Prefer a secret-manager pipe over a shell variable for automation. Never place
the passphrase in a persistent file, argv, or exported environment variable;
unset the temporary shell variable immediately. Matching
protection requests are idempotent. A request with a different target,
operator, scope, or operation identity is refused rather than replacing
existing material. The command prints a capability report covering agent
presence, runtime, provisioning, SSH management and approval, cleanup
planning, cleanup application, and target-bound break-glass. The next command
shown by the report is `vrooli-bridge cleanup get <operation-id>`.

### Protected cleanup lifecycle

The cleanup flow is deliberately staged:

1. `vrooli-bridge cleanup start` collects a read-only inventory and freezes a
   plan.
2. `vrooli-bridge cleanup get <operation-id>` displays the exact `Remove`,
   `Keep`, and `Cannot attribute` sections and the plan hash.
3. `vrooli-bridge cleanup confirm <operation-id>` requires the exact target,
   plan hash, and sealed operator authorization.
4. `vrooli-bridge cleanup get <operation-id>` returns the durable receipt.
5. `vrooli-bridge cleanup verify <operation-id>` performs the post-apply
   verification.

An apply resumes the same frozen plan and hash; it does not rediscover or
expand the removal set. The privileged node helper accepts named typed
operations only. It is not an interactive shell and does not receive a raw
removal command. If the paired agent is unavailable, Bridge may use verified
and policy-approved SSH management as the transport for that same typed
helper. Without either path it returns a typed blocked result naming the
missing capability and performs no cleanup.

Break-glass envelopes use the VCS1 X25519/AES-GCM format and are bound to the
machine, node, target, scope, plan hash, operation, and operator. Locally
minted operator sessions have a maximum lifetime of 15 minutes; revocation is
therefore bounded by that lifetime. Enrollment requires the authenticator,
but an enrolled local session can be verified and renewed without contacting
it on every request. Capability verification tolerates at most two minutes of
clock skew at either endpoint; outside that window it refuses with a named
clock-skew reason. Operators must correct node time before retrying.

No destructive action may target the current host. Before a live operation,
confirm the machine id, node id, target, and pre-removal inventory in the
durable operation record.

## Retire an exact rental enrollment

At private deployment review, have the Bridge owner record the machine ID,
current node ID and positive enrollment generation together. Keep this
record with the approved rental. `vrooli-bridge machines get <machine-id>`
shows the current node and generation when both agree with the machine.
An ambiguous or legacy lineage needs owner review.

When retiring the rental, stop customer routing first. Compare the private
record against the current enrollment. With explicit owner approval,
submit the recorded values through the existing Bridge operation.

```sh
vrooli-bridge machines revoke-node <machine-id> \
  --expected-node <recorded-node-id> \
  --expected-generation <recorded-positive-generation>
```

The Machines panel also shows the node and generation beside its action.
A changed node, changed generation or duplicate current lineage blocks
the scoped write. The durable update checks the same identity again
inside SQLite. After a lost reply or credential cleanup failure, retry
only the same reviewed tuple. Confirm the returned machine, node and
generation and verify the node is revoked and offline. A stale review
requires fresh investigation. Never substitute the replacement node
or fall back to the machine-only form.

Bridge revokes local identity, credential, interactive access and
presence. A credential or channel error can follow a durable revocation.
SSH cleanup, guest shutdown and the provider's final absence check
remain separate. Continue the provider deadline even if Bridge is down.

## Machine identity repair and merge

Machine enrollment is idempotent for active locator evidence. Re-running an
enrollment against the same host converges on the existing Machine UUID and
creates a new immutable `EnrollmentAttempt`; it does not create a replacement
Machine. Resolution order is explicit Machine ID, current Node ID, SSH
host-key fingerprint, then normalized hostname. A conflicting match is
reported for operator action rather than guessed.

To repair a host in place, reuse the durable identity and let Bridge drive the
normal SSH/key/bootstrap flow:

```bash
vrooli-bridge machines repair "<machine-id>"
vrooli-bridge onboard watch "<onboarding-op-id>"
vrooli-bridge machines get "<machine-id>"
```

Repair is safe to retry. Each invocation creates a distinct attempt linked to
the same Machine; terminal attempts are never reopened or overwritten.

When historical duplicates exist, choose the surviving target explicitly and
merge the source. The source is archived, locators and Node lineage are folded
into the target, attempts remain attached to the target, and one audit record is
written:

```bash
vrooli-bridge machines merge <duplicate-machine-id> <surviving-machine-id>
vrooli-bridge machines get <surviving-machine-id>
```

The startup migration reconciles legacy rows before installing the global
partial unique index on current `node_id`; the newest lineage wins and each
superseded row gets a migration audit event. Do not add a manual duplicate
Machine to bypass this invariant.

## Common Incidents

| Symptom | Checks | Fix | Escalation |
|---|---|---|---|
| Control plane does not start | `make status`, `make logs` | `make restart`, then inspect lifecycle logs | Record recurring failures in [`../internal/PROBLEMS.md`](../internal/PROBLEMS.md). |
| Node shows offline / dial-out channel dropped | Node presence in `nodes list`; on the node, agent service status (`systemctl`/`launchctl`/Service mgr) and its logs; control-plane reachability (LAN direct, or tunnel-manager URL off-LAN) | Restart the agent service on the node; confirm outbound path to the control plane; if off-LAN, verify tunnel-manager tunnel is up | If a node repeatedly drops, suspect tunnel or network; check tunnel-manager and `../internal/PROBLEMS.md`. |
| Provision fails (sync to revision R) | Provisioning audit entry, node toolchain/disk headroom, `vrooli setup` output captured back at the control plane | Re-run provisioning (idempotent); the tier auto-rolls the node back to its prior revision on setup failure | If setup fails repeatedly on one OS, capture logs and escalate; review `../internal/SECURITY.md` for the privileged tier's expectations. |
| Job stuck / not completing | Job status in the control plane; the durable run is server-owned and re-attachable by id — block once with the wait verb, do **not** poll | Re-attach by run id; if genuinely wedged, request cancellation and inspect node-side run logs. `CANCEL_REQUESTED`/`UNCERTAIN` remain active until a node `EXIT` confirms termination. | Mirror test-genie discipline: one job per node at a time; a thrashing node points to scheduling/health issues. |
| Version drift across fleet | Per-node Vrooli revision in `nodes list`; protocol-compatibility flags | Pin the fleet to target revision R and re-provision drifted nodes; nodes on an incompatible agent are flagged "needs update" and excluded from incompatible work | If drift recurs, evaluate self-healing re-provisioning (OT-P2-004, not yet implemented). |
| Job rejected by node | Node's transport and `<namespace>:<effect>` catalog grants vs the dispatched `{scenario, verb}` | Expected behavior — Bridge runs only manifest-derived typed verbs; grant the named missing catalog scope deliberately if the verb should be permitted | Never work around the allowlist with raw shell; see `../internal/SECURITY.md`. |

## Backup / Restore

The control-plane store is SQLite via `api-core/storage` and is the
durable record of the fleet: nodes, pairings, capability snapshots, jobs,
dispatch/provisioning audit, and version history. Losing it loses fleet
identity and the audit trail, so it is the primary backup target.

| Data | Backup Procedure | Restore Procedure | Status |
|---|---|---|---|
| Control-plane SQLite store | Stop the control plane (or quiesce writes) and copy the scenario's SQLite file; retain per a configurable policy | Restore the file to the scenario's data directory and restart the control plane | Procedure defined; automated backup wiring not yet implemented. |
| Job logs / result artifacts | Streamed back from nodes and retained per a configurable retention policy | Re-fetch from retained run records where present | Retention policy not yet implemented. |
| Build artifacts | Not stored by bridge — moved through device-sync-hub; back up there | Re-distribute via device-sync-hub | N/A to bridge's own store. |

Bridge does not keep large binaries in its own store; non-git artifacts
move through device-sync-hub's transport, so their durability is owned
there, not here.

## Maintenance Tasks

## Remote desktop operations

Use **Device Control → Connect → Desktop display → Choose a computer**
or the **Desktop** tab for a linked computer in Web Console. Opening a card
checks readiness. Select viewing or controlling separately. **Stop sharing**
stops the companion for all viewers.

| Observation | Next step |
|---|---|
| Mac reports `no_aqua_session` | Choose **Sign in to Mac** on the verified desktop link or unlock the main display locally. Check readiness again. |
| Screen recording or input access required | Review the named app in macOS Privacy & Security. Recheck after granting the requested permission. |
| Windows user session missing | Use the approved interactive, unelevated account. |
| Wayland asks for a screen | Select the display and remember the choice where the compositor permits it. |
| No response | Check node presence, then the typed companion probe and the [platform guide](../../../device-control/ops/desktop-companion/README.md). |

| Task | Frequency | Command / Procedure |
|---|---|---|
| Validate tests | before handoff | `make test` |
| Inspect control-plane logs | as needed | `make logs` |
| Pin / roll fleet revision | per release or on drift | Set target revision R and provision the fleet (or one node) toward it (planned `vrooli-bridge` provisioning verb) |
| Onboard a new node | when adding a machine to the fleet | `vrooli-bridge onboard start --host … --user …` then `onboard watch <op-id>` (see [Onboarding A Node](#onboarding-a-node-one-shot)) |
| Revoke a node | when a machine leaves the trust boundary | `vrooli-bridge nodes revoke <node>` — atomic kill of job + provisioning rights |
| Prune audit / run history | per retention policy | Trim old dispatch/provisioning audit and run records beyond the retention window (policy + tooling not yet implemented) |
| Rotate node pairing | on suspected compromise | Revoke and re-onboard the node (a fresh pairing code is issued server-side) |
| Regenerate endpoints | after API endpoint changes | `make endpoints` |
| Regenerate UI strings | after i18n changes | `cd ui && pnpm strings:gen` |

## Escalation

Record known operational issues in
[`../internal/PROBLEMS.md`](../internal/PROBLEMS.md). Append meaningful
completed work to [`../internal/PROGRESS.md`](../internal/PROGRESS.md).
Anything touching remote execution, the typed-verb allowlist, the two
trust tiers, or mutual auth is security-sensitive — escalate via
[`../internal/SECURITY.md`](../internal/SECURITY.md) and do not work
around the allowlist with raw shell.

## Cross-References

- [`DEPLOYMENT.md`](DEPLOYMENT.md) — deployment tiers, packaging, release checklist, rollback
- [`../../bootstrap/README.md`](../../bootstrap/README.md) — node bootstrap script contract (used by onboarding and manual first touch)
- [`../concepts/FLOWS.md`](../concepts/FLOWS.md#one-shot-node-onboarding) — the durable onboarding state machine
- [`OBSERVABILITY.md`](OBSERVABILITY.md) — fleet health, logs, metrics, and signals
- [`../concepts/INTEGRATIONS.md`](../concepts/INTEGRATIONS.md) — composed scenarios and dependencies
- [`../internal/SECURITY.md`](../internal/SECURITY.md) — trust tiers, allowlist, mutual auth, audit
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — common fixes
- [`../reference/configuration.md`](../reference/configuration.md) — runtime configuration
- [`../../PRD.md`](../../PRD.md) — scope and operational targets
