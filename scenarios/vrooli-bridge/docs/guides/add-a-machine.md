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
| **Use Cepheus on both computers** (recommended) | People already using Cepheus, personal laptops/desktops, Windows without WSL | Cepheus on both computers, the same fixed signed release, and network reach to Bridge | The controller's Cepheus |
| **Connect without Cepheus** (advanced) | A new machine without Cepheus, or a terminal workflow | A terminal on the new machine with outbound access to Bridge port `18767` | The new machine |
| **Onboard over SSH** | Servers and remote machines you already reach over SSH | Reachable SSH login and a one-time password or key | The control plane |

For a first inventory check, use the Cepheus invitation path when it is
installed on both computers. The owner compares the request and three words on
both computers and grants inventory access only. The setup-command route uses
the same join engine and pairing protocol. SSH onboarding uses an owner-authorized
setup and a pairing code; it has different provisioning and permission defaults.

## Windows invitations and desktop sharing

In Onboarding, select **Windows**, then **Review setup**. Copy the invitation
details through a channel you trust. The issuing computer needs a verified
release that matches the receiving installation. A source checkout alone
cannot identify a signed release. Keep the controller identity, target,
release and scope together. Compare the three words on both computers.

For a direct private IP on port 18767, a compatible controller advertises its
private HTTPS listener. The typed invitation uses HTTPS and the receiving
agent checks the issuer against the supplied controller key. The first
unauthenticated HTTP request fetches only the public issuer certificate.
The agent does not add a system certificate or fall back to plain HTTP for a
failed TLS connection. The older command can still name an HTTP endpoint.
Review its address separately. The JSON report from
`vrooli-bridge readiness join-command --os windows --json` exposes the typed
address as `private_invitation_url` when available.

Open Device Control on the controller. A linked computer can show **Online**
and **Needs setup** together. Online confirms the Bridge channel. To offer a
screen, enable Desktop availability on the paired computer, start the
verified companion in the signed-in Windows account and check the local
sharing choice. A visible roster checks again while Windows is waiting.
A ready card still leaves opening a screen to the operator. A refusal keeps
the screen private. A foreground agent must remain open until you have
configured and verified a supported login service.

## Find the control-plane URL

On the control plane (the machine running Bridge):

```bash
vrooli-bridge auth login --email you@example.com
vrooli-bridge readiness status
```

Use the displayed endpoint as `<control-plane-url>` below
(for example `http://swarminator:18767`). The joining machine must be able to
reach that URL; nodes open **no inbound ports** of their own.

## Connect with Cepheus

Use this path when both computers have Cepheus. The controller is the computer
that already runs Vrooli Bridge. The two computers can use different operating
systems.

1. On the controller, open Cepheus → **Computers** → **Add a computer**.
2. Choose the new computer’s operating system and select **Review setup**.
   Check the controller identity, address, Vrooli release, download source,
   access and components. HTTP is unencrypted. Use it only on a trusted network.
3. Select **Copy invitation details**. Carry these details to the new computer.
   Cepheus accepts invitation details only and never executes pasted commands.
4. On the new computer, open Cepheus → **Computers** → **Join another computer**.
   If the heading already says **Start on the other computer**, you are there.
   Paste the details into **Invitation details** and select **Review invitation**.
   Compare the identity and setup with the controller before selecting **Ask to join**.
5. Compare all three words on both computers. Reject the request if any word
   differs. When they match, approve **Vrooli and Bridge information only**
   (`vrooli:read` and `vrooli-bridge:read`). This shares device inventory.
   Viewing the screen, controlling input and running work require separate decisions.

### Signed-release requirements

- An invitation identifies a specific signed release, such as `v1.2.3`, and its
  matching HTTPS download source.
- The joining computer needs the named release. Cepheus can guide installation
  when a matching managed bundle is available. See [first inventory on a managed Windows worker](../operations/MANAGED-WINDOWS.md).
- Choose the operating system of the joining computer. The minimal, look-only
  setup includes `vrooli-cli`, `vrooli-bridge-cli` and `vrooli-bridge-agent`.
  The controller’s public key identifies the controller. Keep all private keys
  on their own computers.

### If the first connection is blocked

1. A timeout can have several causes. Compare the invitation’s **Connects to**
   address with Bridge readiness. On a local network the new computer needs
   access to Bridge on TCP port `18767`. A browser sign-in page at that address
   cannot receive a Bridge request.
2. If both computers share a trusted local network, compare the new computer’s
   suggested private IPv4 address with the one on the controller. In Bridge,
   open **Add a machine** → **Join from the machine** → **Connection review**.
   Choose **The new computer can't connect** if necessary, enter the address
   and select **Check access**. Review the exact rule and its duration before
   allowing access. A persistent rule follows the address if it is reassigned.
3. On the new computer select **Try again** to review the same invitation.
   This does not submit another request. Check the details, choose **Ask to
   join** and compare the new words. If the invitation has expired, request
   a new one before installing anything.

## Connect without Cepheus (setup command)

This advanced route runs a setup command on the new machine and is useful when
Cepheus is not set up there or you prefer the terminal workflow.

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

On an installed Vrooli release, open Bridge **Add a machine** → **Join from
the machine**. Open **Connect without Cepheus** at the end of the panel, then
choose the operating system, optional node name, setup profile and
control-plane URL, and copy the command.
An HTTP control-plane URL sends traffic unencrypted; use it only on a trusted
network. The Cepheus **Add a computer** screen can also generate this command
under **Read the full command**.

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

A self-hosted or working-tree controller serves its own verified release and
can name it with `--release-base` (or `VROOLI_RELEASE_BASE_URL`). The joining
machine then fetches the signed media from the controller instead of a foreign
GitHub release. The address must be HTTPS without credentials.

```bash
vrooli-bridge readiness join-command --os windows --name win-trial \
  --profile minimal --limit look-only --release-version "$APPROVED_TAG" \
  --release-base "https://$CONTROLLER/releases/$APPROVED_TAG"
```

A controller can also serve a release it built itself. Stage one flat directory
containing the release media (the signed `SHA256SUMS`/`SHA256SUMS.sig`, the
node-bundle assets, the source archive and the bootstrap scripts) and point
Bridge at it:

```bash
export VROOLI_MANAGED_RELEASE_FILES=/absolute/path/to/bridge-release
```

Bridge then serves those bytes on its public edge at
`<endpoint>/public/bridge/release/<version>` and derives the join command's
release base automatically (the version comes from the stage's
`release-info.json`). Authenticity still comes from the signature the installer
verifies; the controller only chooses the origin. A release served by the
controller itself may ride the controller's own HTTP address on a trusted LAN;
any other cleartext origin is refused.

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

### If the join cannot reach the controller

Pairing requests refuse redirects and never forward credentials to another origin.
The agent reports fixed typed failure codes, not raw network errors or addresses:

- `login`: the address served a browser sign-in page or HTML page instead of Bridge.
- `unreachable`: the controller could not be reached in time or had no route.
- `refused`: the address refused the connection.
- `untrusted`: TLS could not be trusted or the route redirected elsewhere.
- `mismatch`: the controller identity did not match the invitation.
- `unavailable`: an older or unclassified failure. Review the invitation and try again.

Use the exact connection details from **Add a machine** on the controller, check
that both computers are on the same network and use the same release, and review
the same valid invitation again. A browser sign-in page is not an agent endpoint.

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

First compare the invitation with the address on the controller. A timeout
alone cannot tell you whether a firewall blocked the connection. If both
computers are on the same trusted local network, follow these steps.

1. On the joining computer, note the private IPv4 address shown after the
   connection attempt. It can change when you switch networks.
2. On the controller, open **Add a machine → Join from the machine**. Open
   connection help, enter the address and select **Check access**. Compare
   the whole address, including the last number. A pending request can
   supply a suggestion. A previous failed SSH setup can belong to a different
   computer.
3. If the host firewall needs a rule, the owner can review access to Bridge
   on TCP port `18767` for that single address. The rule persists until
   removed. Another device may later receive that address. Recheck it when
   networks change and use **Remove access** for rules you no longer need.
4. Retry the invitation on the joining computer. Compare the verification
   words before approving the pairing. Inventory, screen viewing, input and
   jobs each have their own permissions.

The Linux controller uses its local privilege broker for UFW. The owner can
also review the same address from the terminal. Replace the placeholder
with the address shown by the joining computer.

```bash
vrooli-bridge readiness status
vrooli-bridge readiness firewall-inspect --candidate-origin machine --candidate-ip <joining-machine-ip>
vrooli-bridge readiness firewall-preview --candidate-origin machine --candidate-ip <joining-machine-ip>
```

The owner can use `firewall-allow` with the same address and origin plus
`--confirm true` after checking the preview. For a previous SSH admission,
omit the origin to keep the exact recorded address check.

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
