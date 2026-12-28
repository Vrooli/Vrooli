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

Both modes require **owner approval** of the pairing request. The joining
machine prints a request id and three confirmation words; approve only when
the words match the Pairing requests panel or the owner CLI output.

## Find the control-plane URL

On the control plane (the machine running Bridge):

```bash
vrooli-bridge auth login --email you@example.com
vrooli-bridge readiness status
```

Use the displayed endpoint as `<control-plane-url>` below
(for example `http://swarminator:18767`). The joining machine must be able to
reach that URL; nodes open **no inbound ports** of their own.

To print a ready-to-paste command with the current endpoint and install base:

```bash
vrooli-bridge readiness join-command --os unix --name my-node
vrooli-bridge readiness join-command --os windows --name my-windows-node
```

## Join from the machine

### Linux or macOS

On the new machine, run:

```bash
curl -fsSL https://raw.githubusercontent.com/Vrooli/Vrooli/main/install/bridge-node.sh \
  | sh -s -- --control-plane-url http://swarminator:18767 --node-name my-node
```

This downloads the signed rolling `edge` release from `main`, installs the
Vrooli CLI, matching source tree, Bridge CLI, node agent, and safeguard
binaries, sets the machine up to run apps (the `production` profile), requests
pairing, installs the native service, and waits for ONLINE proof. The toolchains
that needs are installed on the way. With `--profile minimal` the machine is only
connected: no resources, scenarios, generated packages, scenario CLI builds,
onboarding UI or managed-service resource artifacts, and no Go, Node, pnpm, buf,
or Docker toolchain.

Requirements on the new machine: a POSIX `sh`, `curl`, and network access to
the control plane. On Linux, installing host tools may ask for `sudo`; set
`VROOLI_NONINTERACTIVE=1` only when passwordless sudo is already provisioned.
Override the profile or release with `--profile development` or
`VROOLI_VERSION=latest`.

### Windows (native PowerShell, no WSL)

From a normal PowerShell window, run:

```powershell
$env:VROOLI_INSTALL_SCRIPT_URL = 'https://raw.githubusercontent.com/Vrooli/Vrooli/main/install/install.ps1'
irm https://raw.githubusercontent.com/Vrooli/Vrooli/main/install/bridge-node.ps1 -OutFile "$env:TEMP\vrooli-bridge-node.ps1"
& "$env:TEMP\vrooli-bridge-node.ps1" -ControlPlaneUrl 'http://swarminator:18767' -NodeName 'my-windows-node'
```

Windows 10/11 with PowerShell is required. The setup installs missing
host tools through a supported package manager (winget ships with App Installer;
choco/scoop are also recognized), so on images without one either install a
package manager or preinstall `git`, `curl`, and `jq`. Windows may show one UAC
prompt; the wrapper self-elevates and preserves the same user's profile, state
directory, and PATH. It installs a passwordless
**Task Scheduler S4U** task that runs as the signed-in user, reconnects without
an interactive login, and writes a bounded agent log in the node state
directory. No WSL2 and no inbound firewall rule are required on the node.

### Approve the pairing request

The join command stays attached and prints a request id, key fingerprint, three
confirmation words, and the exact approval command. In Bridge:

1. Open **Add a machine → Pairing requests** on the Fleet dashboard, or run
   `vrooli-bridge pair list`.
2. Compare the three words with the joining machine.
3. Approve (or copy the exact owner CLI command shown in the panel):

```bash
vrooli-bridge pair approve <request-id> \
  --confirm <word1> --confirm <word2> --confirm <word3>
```

If this computer was here before and lost its key, `vrooli-bridge pair list --json`
names the node it looks like. Add `--same-computer-as <node-id>` only when you know it is the same one.
Without it the computer joins as a new node
([why](../concepts/DOMAINS.md#machine-identity-and-joining-again)).

For a new computer, this approval gives the first computer full control by
default. An upgrade or restart keeps existing permissions. To give it less, join with
`vrooli node join --limit look-only` (or `operate`), or limit it later:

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
- New nodes, including `minimal` installations, default to full control unless a
  narrower level was selected. Older nodes keep their existing permissions.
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
