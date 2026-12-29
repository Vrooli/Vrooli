# Add a Machine — Vrooli Bridge

This guide adds a new machine to the fleet as a paired, ONLINE, auto-starting
Vrooli Bridge node. You can start from the control plane (SSH onboarding) or
from the new machine itself (the default for personal machines, Windows, and
any host you do not want to expose SSH on). Both paths converge the same
`vrooli node join` engine, pairing protocol, native service, and ONLINE status
check.

## Choose how to connect

| Mode | Best for | What you need | Where you start |
|---|---|---|---|
| **Join from the machine** (recommended) | Personal laptops/desktops, Windows without WSL, machines on the same LAN | A terminal on the new machine with outbound access to Bridge port `18767` | The new machine |
| **Onboard over SSH** | Servers and remote machines you already reach over SSH | Reachable SSH login and a one-time password or key | The control plane |

For a first inventory check, use **Join from the machine**. The owner compares
the request and words on both computers and decides what access to grant.
SSH onboarding uses an owner-authorized setup and a pairing code. It has
different provisioning and permission defaults.

## Find the control-plane URL

On the control plane (the machine running Bridge):

```bash
vrooli-bridge auth login --email you@example.com
vrooli-bridge readiness status
```

Use the displayed endpoint as `<control-plane-url>` below
(for example `http://swarminator:18767`). The joining machine must be able to
reach that URL; nodes open **no inbound ports** of their own.

## Join from the machine

### Prepare a minimal, look-only connection

For a signed Windows release with a managed runtime, follow
[first inventory on a managed Windows worker](../operations/MANAGED-WINDOWS.md).
That procedure reviews disk costs and selects a specific installed CLI
before joining. The source-backed setup below has different requirements
and costs.

Use a clean published release that supports this workflow. Verify its signed
manifest, target, source revision and the two bootstrap scripts from the trusted
release source. Use the exact fixed tag. A rolling channel or a branch cannot
identify which build the other computer will run.

On an installed Vrooli release, open **Computers → Add a computer** in
Cepheus. Choose the system and **Review setup**. Check the release, the
download source and the Bridge address. An HTTP address sends traffic
unencrypted. Use it only on a trusted network.

From a development checkout, first obtain the independently verified release
tag. Store it in the shell variable `APPROVED_TAG` for the command below.
The CLI validates the tag and checks the rendered setup against the chosen
controller and installer. This step does not establish publication or qualify
the release.

```bash
vrooli-bridge readiness join-command --os windows --name win-trial \
  --profile minimal --limit look-only --release-version "$APPROVED_TAG"
```

Use `--os unix` for Linux or macOS. Review the result on the controller and
run the matching command on the joining machine. Do not run a command whose
release, addresses, setup profile or local access limit differ.

The minimal installation puts the Vrooli tools and matching source files on
disk, requests pairing and sets up automatic startup once approved. It skips
apps, resources and development toolchains. The local limit restricts allowed
operations on this machine. A rejected request leaves the installation on disk.

### Linux or macOS

Run the generated Unix line in a POSIX shell with `curl` and outbound access
to Bridge. On Linux, installing missing host tools may require `sudo`.

### Windows (native PowerShell, no WSL)

Run the generated line in a fresh PowerShell window as the intended Windows
user. Check the elevation prompt. Stop if it asks to change user accounts,
execution policy blocks the script or security software objects. After
approval the native agent runs under that user's Task Scheduler S4U task.
The task does not provide an interactive desktop session. Windows acceptance
requires the [native qualification checks](../operations/WINDOWS-QUALIFICATION.md).

### Approve the pairing request

The join command stays attached and prints the request ID, key fingerprint
and three confirmation words. Choose **Look only** in Cepheus, or use Bridge.

1. Open **Add a machine → Pairing requests** on the Fleet dashboard, or run
   `vrooli-bridge pair list`.
2. Compare the request ID and all three words with the joining machine.
   Check the key fingerprint in the owner CLI. Reject any mismatch.
3. Choose **Vrooli and Bridge information** or copy the corresponding owner
   CLI command from the panel.

```bash
vrooli-bridge pair approve <request-id> --preset inventory \
  --confirm <word1> --confirm <word2> --confirm <word3>
```

If this computer was here before and lost its key, `vrooli-bridge pair list --json`
names the node it looks like. Add `--same-computer-as <node-id>` only when you know it is the same one.
Without it the computer joins as a new node
([why](../concepts/DOMAINS.md#machine-identity-and-joining-again)).

For a new computer, `inventory` grants precisely `vrooli:read` and
`vrooli-bridge:read`. This includes all governed reads in those namespaces.
It excludes other apps, writes and destructive actions. The `read-only`
preset is broader and allows reads across apps. The CLI requires an explicit
preset or scopes. A legacy request with no scope choice starts at inventory
on a new controller.

Check both the controller's recorded grants and `vrooli node limit` on the
joining machine. Rejoining preserves existing grants and can add explicitly
approved ones. A lower local limit can hide a broader controller grant until
the local limit is lifted.

| Who limits | Where | Who lifts it |
|---|---|---|
| You, from the first computer | The computer's page, or `vrooli-bridge nodes update <id> --scopes '*:read'` | You, in the same place (`--scopes '*'`) |
| A person at the joined computer | The Trust page there, or `vrooli node limit look-only` | Only a person there (`vrooli node limit full-control`) |

The request id is not a credential; approval still requires the words derived
from the joining machine's key. Once approved, the agent pins the
control-plane key, persists its node identity, finishes service setup, and
reports ONLINE when a fresh connected heartbeat is observed.

### If the machine cannot reach Bridge

If the join exits before submitting a request, check routing and the
control-plane firewall first. On a Linux control plane running UFW, allow only
the joining machine's IP to Bridge port `18767`:

```bash
vrooli-bridge readiness status
vrooli-bridge readiness firewall-preview --candidate-ip <joining-machine-ip>
vrooli-bridge readiness firewall-allow --candidate-ip <joining-machine-ip> --confirm true
```

The same controls are available under **Add a machine → Firewall admission**.
When a request is pending, the panel prefills the reported candidate IP. The
privilege broker accepts only one unicast host to TCP `18767`; it never opens
a shell or stores a sudo password. Re-run the join command after the rule is
verified.

## Onboard over SSH

From the control plane, for a machine you can reach over SSH:

```bash
vrooli-bridge onboard start \
  --host mini-01.local \
  --user admin \
  --prompt-password
vrooli-bridge onboard watch <operation-id>
```

Bridge runs one durable operation: SSH first-touch, candidate admission probe,
prebuilt bundle transfer, single-use pairing, node join, and ONLINE
verification. A new computer is set up to run apps (`production`), so that the
first computer can do everything with it. `--preset presence` only connects a
small one. `--source working-tree` sends your current source (including
uncommitted changes, without private files kept beside it) instead of a pushed
revision, and only what differs from what the computer has. Retry a failed
operation with `onboard start --machine-id <machine-id>`; every step is
idempotent.

Windows-specific SSH requirement: `vrooli node join` on Windows requires an
elevated Administrator token before any local mutation. `bridge-node.ps1`
supplies that through its interactive UAC self-elevation; SSH onboarding runs
`bootstrap.ps1` non-interactively, so the Windows SSH logon itself must provide
an elevated token (for example, a session for an account/host configured that
way). If the SSH session is filtered/non-elevated, use **Join from the machine**
instead and run `bridge-node.ps1` from PowerShell.

For a machine with an already-issued single-use code (advanced/manual path),
pass the code through the environment, never argv:

```bash
BRIDGE_PAIRING_CODE='<code>' \
  vrooli-bridge onboard start --host mini-01.local --user admin --prompt-password
```

## Verify, repair, and upgrade

On the node:

```bash
# Preview the resolved platform, profile, pairing mode, steps, and warnings.
vrooli node plan

# Local health verdict: pairing, fresh ONLINE status, service, autostart,
# setup sentinel, runtime artifacts, and last join outcome.
vrooli node status --check

# JSON for automation or support capture.
vrooli node status --json
```

Re-running the same join command (or bare `vrooli node join` after the first
join) converges or repairs the node from saved non-secret intent
(`join-config.json`): it preserves pairing, reruns setup only when the source
identity or profile changes, and restarts/reinstalls the service only when the
installed binaries changed. `vrooli node plan --json` is the machine-readable
plan; `bootstrap-report.json` in the node state directory records each join
step and the last failure for `vrooli node status`.

## Remove or transfer a node

Inspect the exact removal plan on the node before applying it:

```bash
vrooli uninstall --plan --scope agent --confirm-target "$(hostname)"
```

Apply the frozen plan with the required break-glass credential (through stdin,
not argv) using the plan id returned above:

```bash
vrooli uninstall --apply <plan-id> --confirm-target "$(hostname)" \
  --break-glass-token-stdin < token
```

Revoke a node from the fleet immediately with
`vrooli-bridge nodes revoke <node-id>`. Revocation stops its authority
immediately; local removal is a separate bounded step.

## Platform status and limits

- **Linux**: supported control-plane and node path.
- **macOS**: build-verified; real-Mac qualification and macOS-specific
  persistence/credential evidence remain tracked in the platform support
  matrix and Bridge `docs/internal/PROBLEMS.md`.
- **Windows**: native PowerShell install, signed node bundle, no-code pairing,
  and Task Scheduler S4U service are implemented and cross-built. Real
  Windows-host clean-install, reboot, upgrade, and removal qualification is
  still required before claiming full support; WSL2 remains the fallback for
  the full development stack.
- The installation profile alone sets no access limit. New word-based
  approvals start at inventory. Existing grants and separately pre-authorized
  code or SSH enrollments retain their own rules.
- Managed-service resource artifacts, the privileged provisioning helper, and
  Windows privileged-helper IPC remain keyed to their own qualification gates;
  none are required for a node to come ONLINE.

## Troubleshooting

- **`--control-plane-url` is unreachable**: confirm the URL with
  `vrooli-bridge readiness status`, and that the new machine can reach TCP
  `18767` (not ICMP only). Use a DHCP reservation or managed DNS instead of
  relying on `.local` mDNS across subnets.
- **Pairing words do not match**: reject the request and re-run the join.
  Never approve mismatched words.
- **Windows says administrator rights are required**: approve the UAC prompt,
  or run the downloaded `bridge-node.ps1` from an Administrator PowerShell.
- **Service is running but `node status --check` fails**: `node status` never
  treats a running service as ONLINE; inspect the reported check, the agent log
  at the path shown in the failure, and the last `bootstrap-report.json`
  outcome. Re-run `vrooli node join` to converge.

## Cross-references

- [Node bootstrap reference](../../bootstrap/README.md) — complete flag,
  marker, and exit-code contract.
- [Operator Runbook](../operations/RUNBOOK.md) — fleet operations, firewall
  admission, and recovery procedures.
- [Windows node qualification](../operations/WINDOWS-QUALIFICATION.md) —
  real-host acceptance checklist and evidence receipt.
- [Platform support matrix](../../../../docs/reference/platform-support.md) —
  evidence tiers per OS and capability.
- [Bridge README](../../README.md) — scenario overview and documentation map.
