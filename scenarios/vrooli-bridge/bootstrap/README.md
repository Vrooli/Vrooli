# vrooli-bridge node bootstrap

The node bootstrap takes a fresh machine from a raw OS to a **paired, ONLINE,
auto-starting** fleet agent in one idempotent run. The orchestration state
machine lives in the cross-platform Go command:

```text
vrooli node join [--control-plane-url URL] [options]
```

The first join requires `--control-plane-url`; non-secret join intent is saved at
`$STATE_DIR/join-config.json`. A bare `vrooli node join` later reuses that intent
to converge or repair the node, while explicit flags/env values still win and
`--ignore-config` resets the saved intent for a fresh join.

`bootstrap.sh`, `bridge-node.sh`, and `install/install.sh` are POSIX `sh`
scripts (they require no Bash); `bootstrap.ps1`, `bridge-node.ps1`, and
`install/install.ps1` are their native Windows equivalents.
`bootstrap.sh` and `bootstrap.ps1` are **thin launchers**: they use an explicit
`--vrooli-bin` when supplied, otherwise the signed release CLI at
`~/.vrooli/bin/vrooli` (or `$VROOLI_INSTALL_DIR/vrooli`). When that CLI is
missing they install only the CLI from the authenticated signed release
(`install/install.sh --cli-only` or `install/install.ps1 -CliOnly`), then `exec`
`vrooli node join` with the untouched original arguments. They never clone,
build a bootstrap CLI, or install a toolchain. Linux, macOS, and Windows
therefore share one state machine, marker grammar, install record, and
exit-code contract. `bridge-node.sh` and `bridge-node.ps1` run the full installer
and call `vrooli node join` directly.

The one-shot working-tree path cross-builds the node bundle from the exact live
tree it ships (including uncommitted and untracked non-ignored files), and pinned
onboarding cross-builds it from a clean temporary worktree at the resolved target
commit, transferring `.fp` sidecars in both modes. The bundle carries the Vrooli
CLI, Bridge CLI, node agent, emergency watchdog, and autoheal loop plus the
loop's freshness manifest so required host safeguards do not invoke Go on a
low-resource node. Linux and Windows prebuilt bundles materialize the CLI,
freshness sidecar, watchdog, autoheal loop, and loop manifest at the canonical
`~/.vrooli/bin` before setup, even when transferred from a temporary Bridge
artifact directory, so services and the watchdog loop resolve the same CLI.
Linux and Windows nodes can therefore reach ONLINE without a preinstalled Go
toolchain or a release artifact/GitHub clone. When the target commit is unavailable locally,
pinned onboarding falls back to a node-side source build for profiles that
install Go; low-resource profiles require the prebuilt bundle and fail with an
actionable artifact error instead.
Darwin receives the same bootstrap bundle, then deliberately uses the target's
Go/Apple SDK to rebuild the host-native Vrooli CLI and Device Control companion;
that native rebuild is required for Keychain and ScreenCaptureKit/CoreGraphics
support. One run:

1. **detect-os** — identify platform (`linux`/`darwin`/`windows`). On Windows
   it also requires an elevated Administrator token and fails before any
   mutation with the `bridge-node.ps1` self-elevation remediation; Windows host
   package installs refresh persisted machine/user PATH into the setup process
   so newly installed tools resolve without opening a new shell.
2. **control-plane** — probe `<control-plane-url>/health` (bounded HTTP GET)
   before any local mutation. A wrong URL or blocked firewall fails early with
   the exact endpoint and remediation instead of after setup.
3. **prebuilt-artifacts** — verify the three main prebuilt executables and their
   shared source fingerprint; a minimal profile also requires the sibling
   watchdog, autoheal loop, and loop freshness manifest.
4. **prereqs** — skipped for a pre-synced tree with a complete prebuilt bundle;
   the pinned/manual path ensures its clone prerequisites.
5. **clone** — verify the pre-synced live tree, or clone/converge a pinned
   revision in the pinned/manual path.
6. **setup** — run `vrooli setup` directly with `VROOLI_SOURCE_ROOT` set to the
   shipped tree. The matching sidecar keeps it fresh before setup installs its
   selected tools. The sentinel is keyed by profile, target, and exact source
   identity (working-tree digest, release source digest, pinned commit, or
   prebuilt fingerprint). A content-addressed release source tree is never
   mutated with git metadata; only working-tree ships with a requested revision
   or base branch receive a git base. On an interactive Linux terminal without
   passwordless sudo, the join opts into one native sudo prompt so a fresh
   machine can install its bootstrap tools; unattended transports keep the safe
   non-interactive default. Setup output streams live to stderr and onboarding
   is always disabled (`--onboarding none`).
7. **toolchain** — verifies Go after setup when a source build is required; the
   Darwin path needs Go on the target because native desktop code must compile
   against the Apple SDK, and a pinned/manual node without a transferred
   prebuilt bundle also builds the agent and Bridge CLI from source. The
   complete prebuilt path on Linux/Windows skips this requirement; the
   pinned/manual path retains off-PATH recovery.
8. **proto-refresh / native-vrooli / native-companion** — on Darwin, refresh the
   selected protobuf Go contract view and build the host-native CGO-enabled
   Vrooli CLI from the exact shipped tree. Development/production profiles also
   build `~/.vrooli/bin/device-control-companion` locally with `CGO_ENABLED=1`
   and verify Mach-O ScreenCaptureKit/CoreGraphics linkage; the `minimal`
   connected-node profile skips that desktop companion build.
9. **setup-finalize** — on Darwin, apply the remaining setup with the native CLI
   (resources/scenarios default to `none` unless explicitly selected, and
   `--onboarding none` prevents a handoff).
10. **build-agent / stable-agent / build-cli** — report received prebuilt
    binaries and skip compilation, or build them from source in the manual
    fallback; Unix installs the stable agent launcher under `~/.local/bin`.
11. **node-key** — load-or-generate the node's Ed25519 keypair; print its public
    key.
12. **pair-redeem** — pair with the control plane and **pin its key**
    (`control_plane.pub`, `0600`) before any code is burned. With a
    `BRIDGE_PAIRING_CODE` it redeems that single-use code; without one the agent
    starts the no-code request/approve flow, prints the request id, key
    fingerprint, three confirmation words, and the exact owner approval command,
    then waits for approval and persists the node identity. The agent verifies
    every server push against the pinned key (`SECURITY.md` boundary 2).
13. **pin-verify** — assert the pinned key and recorded node id are present.
14. **provisioner-install** — optionally install the privileged provisioning
    helper as a separate OS principal.
15. **service-install** — install + start the platform-native background service
    (systemd `--user` unit on Linux; launchd on macOS; passwordless Task
    Scheduler S4U task on Windows). On Windows the agent writes a bounded
    `agent.stdout.log` in the state directory because Task Scheduler does not
    capture stdout/stderr.
16. **autostart** — enable headless auto-start (`loginctl enable-linger` on
    Linux; launchd `KeepAlive` on macOS; Task Scheduler boot trigger on Windows).
    SSH-only macOS sessions select a machine-wide LaunchDaemon and need no GUI
    login; a GUI-domain LaunchAgent retains macOS's auto-login prerequisite.
17. **install-record** — merge bootstrap-owned artifacts into the durable
    uninstall inventory using the shared `cliinstall` ledger.
18. **verify-online** — wait (bounded) for the agent to publish a fresh
    `connected` node-status record. The agent owns this cross-platform status
    contract; a running service or stale status file is never treated as ONLINE.
19. **project-binaries / restart-stale / prune-artifacts** — post-online
    maintenance: build project binaries when a native runtime CLI exists and the
    setup profile is not `minimal`, optionally restart stale scenarios within an
    explicit budget, and remove earlier onboarding artifact directories while
    forgetting their record prefixes. The `minimal` connected-node profile does
    not compile control-plane binaries or the macOS desktop companion.

Every step checks current state before acting, so a re-run after a partial
failure converges and a re-run of a fully-onboarded node changes nothing.
For forks, set `VROOLI_GITHUB_REPOSITORY` (owner/repo) to derive the default raw
installer URL and release repository instead of the canonical Vrooli/Vrooli
default; `VROOLI_INSTALL_SCRIPT_URL` overrides the installer URL directly.

## Usage

```sh
# First onboarding without a pre-shared code. The command prints a request id,
# three confirmation words, and the exact owner approval command, then waits.
./bootstrap.sh \
  --control-plane-url https://cp.example.com \
  --node-name web-01 \
  --revision <git-sha>

# Owner approval on the control plane (or use the Bridge Pairing requests panel):
vrooli-bridge pair approve <request-id> \
  --confirm <word> --confirm <word> --confirm <word>

# Optional code-based path — the code is read ONLY from the environment.
BRIDGE_PAIRING_CODE="$(vrooli-bridge pair issue --name web-01 --json | jq -r .code)" \
  ./bootstrap.sh \
    --control-plane-url https://cp.example.com \
    --node-name web-01 \
    --revision <git-sha>

# Re-run to converge / repair — no code needed once paired.
./bootstrap.sh --control-plane-url https://cp.example.com --node-name web-01 --revision <git-sha>
```

Release-installed machines can run one command with no Go toolchain and no
explicit binary paths. `bridge-node.sh` defaults to the signed rolling `edge`
release built from the latest `main` commit (`VROOLI_VERSION=latest` or a tag
selects a published release instead), runs the installer, then invokes the
installed `vrooli node join` engine directly:

```sh
curl -fsSL https://raw.githubusercontent.com/Vrooli/Vrooli/main/install/bridge-node.sh \
  | sh -s -- --control-plane-url http://swarminator:18767 --node-name my-linux-node
```

Native Windows has the matching `bridge-node.ps1` entrypoint (it self-elevates
once through UAC, runs the signed installer, then invokes `vrooli.exe node
join`):

```powershell
irm https://raw.githubusercontent.com/Vrooli/Vrooli/main/install/bridge-node.ps1 -OutFile "$env:TEMP\vrooli-bridge-node.ps1"
& "$env:TEMP\vrooli-bridge-node.ps1" -ControlPlaneUrl http://swarminator:18767 -NodeName my-windows-node
```

Both entrypoints pass the selected setup profile to the installer as well as to
`node join`. With the default `minimal` profile the signed installer skips
managed-service resource artifacts, so a `minimal` node downloads and
stages only the CLI, matching source tree, node bundle, and host-safeguard
support binaries. Set `BRIDGE_SETUP_PROFILE` (or `--profile`) to
`development`/`production`, or pass `--no-resources` (also accepted by the
`bridge-node` wrappers) to `install.sh`/`install.ps1` or
`vrooli node install-release`, to change that footprint later.

If the control plane's host firewall blocks the new machine from reaching port
18767, the join cannot submit its pairing request. On the control plane, allow
the machine's IP through the setup-managed broker (or use the Bridge "Add a
machine" firewall controls, which prefill a pending request's reported
candidate), then re-run the join command:

```sh
vrooli-bridge readiness firewall-preview --candidate-ip <machine-ip>
vrooli-bridge readiness firewall-allow --candidate-ip <machine-ip> --confirm true
# remove the scoped rule later:
vrooli-bridge readiness firewall-revoke --candidate-ip <machine-ip> --confirm true
```

The agent reports its route-selected local endpoint in the pairing request; an
explicit `BRIDGE_NODE_ENDPOINT` (or agent `--node-endpoint`) overrides it when
the inferred address is not the one the control plane should admit.

The Windows path is used both by the Bridge SSH onboarding transport after a
native platform probe (via the `bootstrap.ps1` shim) and by the machine-side
`bridge-node.ps1` entrypoint (directly). It reads a pairing code from stdin into
the environment only when supplied, otherwise it uses the agent's no-code
request/approve flow, verifies transferred or release-installed `.exe`/`.fp`
bundles, and installs the agent as a passwordless Task Scheduler S4U task
running as the configured user. The remote account must be permitted to
register and start the task; `--service-user` remains the task principal. A
complete release bundle needs no Git or Go. The launcher never builds the
bootstrap CLI; a pinned/manual node that receives no prebuilt bundle still uses
`vrooli setup` to install its selected source-build toolchain before the engine
builds the agent and Bridge CLI from the target revision.

### Options

| Flag | Env | Default | Meaning |
|------|-----|---------|---------|
| `--control-plane-url` | `BRIDGE_CONTROL_PLANE_URL` | *(required)* | Control-plane base URL. |
| *(none — env only)* | `BRIDGE_PAIRING_CODE` | *(optional)* | Single-use pairing code. **Env only, never a flag** (see Security). Without it the node uses the owner-approved no-code request flow. |
| `--node-name` | `BRIDGE_NODE_NAME` | hostname | Fleet label. |
| `--repo-url` | `BRIDGE_REPO_URL` | `https://github.com/Vrooli/Vrooli.git` | Source to clone. |
| `--revision` | `BRIDGE_REVISION` | repo default branch | Git commit/branch/tag to pin. |
| `--checkout-dir` | `BRIDGE_CHECKOUT_DIR` | `$HOME/Vrooli` | Node checkout location. |
| `--source-dir` | `BRIDGE_SOURCE_DIR` | *(none — pinned)* | Verify a **pre-synced working tree** here instead of cloning (working-tree source mode). |
| `--source-digest` | `BRIDGE_SOURCE_DIGEST` | *(none)* | Content digest of the pre-synced tree; keys the setup sentinel so a re-shipped tree re-runs setup. |
| `--state-dir` | `BRIDGE_AGENT_STATE_DIR` | Unix: `$XDG_STATE_HOME/vrooli-bridge-agent` (fallback `~/.local/state/...`); Windows: `%LOCALAPPDATA%\Vrooli\Bridge\agent` | Credential/pin/state dir; shared with the agent foreground default. |
| `--work-dir` | `BRIDGE_WORK_DIR` | checkout dir | Dir the agent runs jobs in. |
| `--service-user` | `BRIDGE_SERVICE_USER` | current user | OS principal the service runs as. |
| `--provision-service-user` | `BRIDGE_PROVISION_SERVICE_USER` | unset | Separate OS principal for the privileged provisioning helper. When set, the bootstrap requires non-interactive elevation and installs a machine-wide `vrooli-bridge-provisioner` unit. |
| `--provision-socket` | `BRIDGE_PROVISION_SOCKET` | Linux: `/run/vrooli-bridge/provision.sock`; macOS: `$XDG_STATE_HOME/vrooli-bridge-agent/provision.sock`; Windows: named pipe derived from the supplied absolute value | Local IPC endpoint shared by the runner and provisioner. Linux and macOS authorize the runner with peer credentials; Windows uses a named-pipe ACL bound to `--provision-client-user`. |
| `--capabilities` | `BRIDGE_CAPABILITIES` | *(none)* | Comma-separated verb namespaces to self-report. When supplied by Bridge onboarding, it also opts the agent into typed control frames; the registry's approved execution scopes remain the authorization source. |
| `--verify-timeout` | `BRIDGE_VERIFY_TIMEOUT` | `120` | Dial-out verification budget (seconds). |
| `--ignore-config` | *(none — flag)* | off | Ignore saved join intent for this run and replace it with the new explicit choices. |
| `--setup-profile` (alias `--profile`) | `BRIDGE_SETUP_PROFILE` | *(node default)* | Canonical node setup profile: `development`, `production`, or `minimal` (aliases `presence`, `bridge-node`, `managed-connection` map to `minimal`). Naming a profile for a run does not inherit stale saved environment/resource/scenario selectors from an earlier posture. |
| `--setup-environment` | `BRIDGE_SETUP_ENVIRONMENT` | *(node default)* | Node-side `vrooli setup --environment`: `development` \| `production` \| `minimal`. |
| `--setup-resources` | `BRIDGE_SETUP_RESOURCES` | *(node default)* | Node-side `vrooli setup --resources`: `enabled` \| `none` \| `<comma-list>`. |
| `--setup-scenarios` | `BRIDGE_SETUP_SCENARIOS` | *(node default)* | Node-side `vrooli setup --scenarios`: `none` \| `all` \| `<comma-list>`. |
| `--include-optional` | *(none — flag)* | off | Also apply optional (non-required) host safeguards. |
| *(none — env only)* | `BRIDGE_SETUP_FINALIZE_TIMEOUT` | `1800` | Seconds the Darwin native `vrooli setup` (`setup-finalize`) may run before it is stopped and the step fails with its last output line. |
| *(none — env only)* | `BRIDGE_SETUP_HEARTBEAT_SECONDS` | `60` | Interval of the `setup-finalize` step-start heartbeat, which carries the latest setup output line to Bridge. |

When a `production` join requests no scenarios, no resources and no optional
safeguards, both the plan and setup pass `--resources none`. This keeps a new
machine from installing every enabled engine before it receives its selection.
Darwin nodes receiving prebuilt bootstrap artifacts also finalize omitted
resource and scenario selections as `none`. Explicit selections remain
authoritative.

For a working-tree update, include the generated files and their owner locks
alongside any changed schemas. During setup the
[Proto generator](../../../packages/proto/README.md) verifies the shipped
files and checks the active snapshot against the new inputs. This lets a
returning computer adopt a complete source update without development-only
compiler plugins.

Finalization runs with `--onboarding none` and stdin from `/dev/null` (unless the
credential passphrase is piped on purpose), so nothing in it can open the
operator onboarding handoff or wait on the SSH session. It is bounded by
`BRIDGE_SETUP_FINALIZE_TIMEOUT` and heartbeats while it runs: a step that stops
making progress fails with its last output line instead of holding the
onboarding silent. The usual causes are a package compiled from source (on
2026-09-15 an Intel Mac spent over an hour building Rust for a Homebrew formula
with no bottle) and a macOS permission dialog on the node's screen; the
heartbeat's last output line tells them apart.

### Setup profile and privileges

The **setup** step treats project-level `vrooli setup` as the **sole
machine-provisioning authority** on the node.

- **Account.** On Linux and macOS the joining account runs setup and owns the
  checkout, generated packages and installed tools. Running the whole CLI under
  sudo can put the first generated snapshot in the administrator's home, where
  the joining account cannot use it. Homebrew also requires an ordinary user.
- **Privileges.** Individual system operations can use sudo. For unattended
  joins, a successful `sudo -n` probe enables `--sudo-mode ask`. The Linux
  setup helper uses `sudo -n` in this case so it cannot block on a password
  prompt. See `--provision-sudo` for the optional first-touch grant. Without
  sudo, setup names skipped root-required requirements in the step detail.
  The CLI and UI display the warning. An interactive join can use native
  sudo prompts for setup, prerequisites and linger. Set
  `VROOLI_NONINTERACTIVE=1` to force unattended operation in a terminal.
- **Profile.** The setup-profile flags above are threaded into the `vrooli
  setup` invocation for every path (the engine invokes the CLI directly as argv,
  never through a shell). The Bridge boundary validates the onboarding preset
  and resolves it through the shared `packages/setup-contract` registry to one
  canonical profile before `vrooli node join` forwards it to `vrooli setup`.
  The Bridge UI defaults to the `presence` preset (`minimal` profile); an
  explicit empty profile leaves setup's own default posture untouched.
- **Later commands.** Setup records the resolved host environment for this
  account and checkout. An explicit `--setup-environment` takes precedence over
  the profile's default. A fresh login uses the recorded environment for
  scenario startup unless the caller sets `VROOLI_ENVIRONMENT`. Older
  installations without that record continue to use `development` until
  setup runs again.
- **Sentinel.** The setup sentinel is keyed on the **profile** and the exact
  **source identity** — working-tree content digest, release source digest,
  pinned commit, or prebuilt bundle fingerprint — plus target OS/architecture.
  Changing any profile value or upgrading to a new source/commit re-runs setup;
  an identical source + profile re-run stays a no-op.

### Source mode — pinned vs working-tree

The **clone** step acquires the source in either mode:

- **Pinned revision (default).** The node clones/fetches `--revision` from the
  clone remote. The revision must be **pushed** — the control-plane preflight
  hard-fails an unpushed commit, because a node can only ever fetch pushed
  history. An existing Git checkout is fetched and converged in place; Git
  worktrees are supported even when `.git` is a file. A populated directory
  without Git metadata is never overwritten: choose `--source-dir` for an
  intentional working-tree ship or provide an explicitly empty alternate
  `--checkout-dir`. This is the fleet-safe path and the only one fleet rolls
  use.
- **Working-tree (owner development/validation only).** The control plane ships
  its **local working tree** (tracked + modified + untracked-non-ignored files)
  to the node over the established SSH channel, then passes `--source-dir` (where
  the tree landed) and `--source-digest` (its content digest). The **clone** step
  verifies that pre-synced tree instead of cloning, and records **dirty
  provenance** — the base commit plus the digest, rendered as `"<base>+dirty"`.
  It then cross-builds only the detected node target from that same local root,
  transfers the binaries/sidecars, and passes their paths to bootstrap. Use it
  when uncommitted work must onboard without a commit or push, or when the node
  must start without Go.

A working-tree node is pinned to no fetchable commit, so fleet rolls **exclude**
it with a `needs-reprovision` disposition; re-onboard it in pinned mode (or
provision it to a pushed revision) to make it rollable again. The setup sentinel
folds in `--source-digest`, so re-shipping changed work re-runs node-side setup
while an identical tree stays a no-op.

### Prerequisites & toolchains

With a pre-synced working tree and complete prebuilt bundle, bootstrap needs no
clone or build tools: **prereqs** and the build-toolchain guard skip. The
transferred Vrooli CLI runs setup, which owns every selected host requirement
(the `minimal` profile installs only lightweight tools such as git; it does
not require Go or pnpm). Required host safeguards detect the sibling prebuilt
watchdog and autoheal loop and publish them without compiling; if those support
artifacts are missing the minimal profile fails early instead of silently
requiring Go. Signed release installation requires the complete node-bundle
asset set (CLI, Bridge CLI, agent, watchdog, autoheal loop, and loop freshness
manifest) and rejects a partial manifest before installing artifacts. Docker
remains a lazy demand of enabled container-backed resources.

The launcher never installs clone/build toolchains or builds a bootstrap CLI.
For a pinned/manual node without a prebuilt bundle, the engine's **prereqs**
step installs only `git`/`curl` (and on Windows installs Git through the
detected supported package manager) and its **toolchain** guard retains off-PATH
`go` recovery before source builds (Go is the only tool the agent and Bridge
CLI builds consume). Bootstrap deliberately does not create a second tool
installer.

- **Linux.** Missing `git`/`curl` are installed via non-interactive `apt-get`
  (package name == command name), gated on passwordless sudo like every other
  privileged action — a headless run degrades loudly rather than hanging on a
  password prompt.
- **Windows.** With no prebuilt bundle, the elevated node bootstrap installs
  `git` through `winget` (`Git.Git`), `choco`, or `scoop` and refreshes the
  persisted PATH for the running process. Without a package manager it fails
  with the exact `winget install --id Git.Git` remediation; the machine-side
  `bridge-node.ps1` release join still needs no Git.
- **macOS manual fallback.** macOS always ships `curl`, and `git` arrives with
  the **Xcode Command Line Tools**. When the pinned/manual clone path lacks git,
  bootstrap directs the operator to **`xcode-select --install`**. In the
  prebuilt working-tree path no clone tool is needed; `vrooli setup` remains the
  owner and bootstraps Homebrew when absent before installing git/Go.

In the manual fallback, the **toolchain** step is the guard that makes the
"setup owns the toolchains" split safe. After setup runs it confirms `go`
actually resolves before source-build steps rely on them, and it closes a
real headless-onboarding gap: a
**non-interactive SSH shell does not source the login profile**, so a toolchain
`setup` just installed can be present on disk yet invisible on `PATH` for the
same bootstrap process. The guard therefore probes the fixed locations setup
installs into — `$HOME/.vrooli/bin` (no-sudo standalone tools),
`$HOME/.local/bin` (setup's symlink target for go-installed binaries), plus the
conventional system toolchain directories (`toolchainDirs` in
`internal/nodebootstrap` is the authoritative, ordered list) — and:

- **found off-PATH** → prepends that directory to `PATH` (exported for the rest
  of the run so the build steps see it) and notes the recovery in the step
  detail;
- **found nowhere** → fails with an actionable detail naming the missing tool(s)
  **and** pointing at the `vrooli setup` requirements that should have delivered
  them (run `vrooli setup status` on the node to see why — often a group skipped
  for privilege), instead of letting a build die with a confusing
  `go: command not found`.

### Pre-satisfied-prerequisite shortcuts

For nodes where parts of the environment are already provisioned (or for the
phase-5 orchestrator, which may stage the checkout itself):

| Flag | Effect |
|------|--------|
| `--skip-prereqs` | Assume `git`/`curl` (the clone prerequisites) are already installed. |
| `--skip-setup` | Skip `vrooli setup`. Pairing, online, and auto-start still work, but the node **cannot run jobs** until setup is run later. |
| `--force-setup` | Run `vrooli setup` even if its per-revision sentinel exists. |
| `--vrooli-bin PATH` | Use a transferred prebuilt Vrooli CLI for setup; `PATH.fp` is required. |
| `--agent-bin PATH` | Use a prebuilt node-agent instead of building one. |
| `--bridge-cli PATH` | Use a prebuilt `vrooli-bridge` CLI instead of building one. |

## Preview the plan

```sh
vrooli node plan --control-plane-url https://cp.example.com --setup-profile minimal
vrooli node plan --json --control-plane-url https://cp.example.com --setup-profile minimal
```

`vrooli node plan` accepts the same flags, environment defaults, and saved join
intent as `vrooli node join`. It reports the resolved platform, canonical setup
profile and low-resource posture, source mode (release bundle, working tree,
pinned checkout, or clone), pairing mode, native service manager, the ordered
bootstrap steps with static skip reasons, prerequisites, expected artifacts, and
warnings. It runs no commands, writes no files, and never exposes the pairing
code. `--json` is the schema-versioned (`v1`) machine-readable form.

## Inspect local node state

```sh
vrooli node status
vrooli node status --check
vrooli node status --json
```

This combines `node-status.json`, `node_id`, `control_plane.pub`, saved join
intent, the last `bootstrap-report.json` join outcome, the shared install ledger,
the native service manager, setup sentinels, and canonical runtime/safeguard
artifacts. It prints a health verdict, per-check details, and exact next commands
(`--check` exits non-zero when unhealthy). It never treats a running service as
ONLINE and never contacts the control plane: online evidence remains the
agent-owned fresh connected record. The non-secret bootstrap report is written
atomically after each join step, so an interrupted or failed run leaves the
exact failed step and detail queryable without re-reading console markers.

## Security — the pairing code never touches argv

The pairing code is a single-use fleet-join secret. It is read **only** from
`$BRIDGE_PAIRING_CODE`, never a command-line flag, so it cannot leak to other
local users via `ps`. The script never echoes it. The `vrooli-bridge pair
redeem` command likewise reads `$BRIDGE_PAIRING_CODE` (with `--code` kept as an
explicit interactive override), so the code stays out of the redeem process's
argv too.

## Idempotency & recovery

- **clone** converges an existing checkout instead of failing.
- **setup** is skipped only when the sentinel for the same source identity and
  setup profile exists.
- **pair-redeem** is skipped once `control_plane.pub` + `node_id` are present —
  a second code is never spent. Because the key is pinned *before* the code is
  burned, a redeem that cannot reach the server leaves **nothing** spent.
- **join-config** persists only non-secret relationship/posture choices
  (`control-plane-url`, node name, setup profile/selectors,
  capabilities, service user, work dir, verify timeout). Pairing codes,
  credential passphrases, and source identity (revision, checkout dir, source
  dir/digest) are never written, so a bare re-run converges the currently
  installed release/tree rather than pinning an old ship.
- **service-install** is skipped only when the service is installed, running,
  its unit definition byte-matches what would be rendered now, **and** the
  installed agent/CLI binaries match the service artifact identity recorded
  after the last install. An upgraded release or rebuilt binary therefore
  restarts the agent once; a converged re-run does **not** restart it. Before
  restarting, the stale `node-status.json` is removed so `verify-online` must
  see a fresh connected record from the restarted agent. On Windows an existing
  task is removed before reinstall so the new binary/config is registered and
  started cleanly.
- **autostart** is skipped when linger is already enabled.
- A rejected/expired/already-used code exits **4** with guidance to reissue,
  never a half-installed wedge.

## macOS

macOS onboarding has one required host prerequisite the script cannot perform
for you, plus a conditional GUI-session prerequisite:

1. **Remote Login (SSH)** enabled (System Settings → General → Sharing).
2. **Auto-login** is needed only when the service is installed as a
   launchd `LaunchAgent` in a GUI domain. An SSH-only/headless onboarding run
   installs a machine-wide `LaunchDaemon`, whose `KeepAlive` policy is
   independent of GUI login.

Docker is **not** an onboarding pre-step: nothing in pairing or coming ONLINE
needs it. It is a `vrooli setup` requirement pulled in only for container
workloads, and on macOS its daemon (Docker Desktop) runs per GUI session — so a
headless mini needs Docker Desktop running in the auto-logged-in session before
such workloads dispatch, not to onboard.

**Darwin platform contract:** if setup reports `unsupported_platform`, the
engine fails fast at the **setup** step with exit **3** and never half-installs.
Platform support is detected dynamically from setup's structured result.

## Machine contract (for the phase-5 orchestrator)

**STDOUT carries progress markers only**; all human/diagnostic logging goes to
**STDERR**. STDOUT is therefore a clean stream the orchestrator can parse and
persist step-by-step.

### Marker grammar

One marker per line:

```
VBOOTSTRAP v=1 event=<event> [step=<step-id>] [detail="<single-line text>"]
```

- `event` ∈ `run-start | run-ok | run-fail | step-start | step-ok | step-skip | step-fail`.
- Fields are space-separated `key=value`. `detail` is always **last**,
  double-quoted, and newline-free.
- A run emits exactly one `run-start` first and exactly one `run-ok` **or**
  `run-fail` last.
- Each step emits `step-start` then exactly one of `step-ok | step-skip |
  step-fail`.
- Stable `step` ids, in order: `detect-os`, `prebuilt-artifacts`, `prereqs`,
  `clone`, `setup`, `toolchain`, `proto-refresh`, `native-vrooli`,
  `native-companion`, `setup-finalize`, `build-agent`, `stable-agent`,
  `build-cli`, `node-key`, `pair-redeem`, `pin-verify`,
  `provisioner-install`, `service-install`, `autostart`, `install-record`,
  `verify-online`, `project-binaries`, `restart-stale`, `prune-artifacts`.
  Platform-irrelevant steps emit `step-skip`.

Parse rule: consume lines beginning with `VBOOTSTRAP `; ignore everything else
on stdout (there is nothing else). The node id appears in the `detail` of
`pair-redeem`/`pin-verify`/`run-ok` and can be captured from there if needed.

### Exit codes

| Code | Meaning |
|------|---------|
| `0` | Success — node paired, online, auto-start enabled. |
| `2` | Usage/config error (missing `--control-plane-url` on first join or invalid saved config). |
| `3` | Unsupported OS/architecture, or a platform that `vrooli setup` reports unsupported. |
| `4` | Pairing failed (code invalid/expired/already used) — reissue and re-run. Nothing was spent. |
| `1` | Any other failure. |

## Tests

The Go engine tests in `internal/nodebootstrap` stub every external command
(`git`, `vrooli setup`, the agent, Bridge CLI, `loginctl`, `journalctl`) and run
the full state machine twice to assert the first run does the work and the
second converges to skipped steps:

```sh
go test ./internal/nodebootstrap -count=1
```

`bootstrap_test.sh` is the launcher contract suite: it proves the POSIX
launcher delegates to `vrooli node join`, preserves arguments/environment/exit
codes, emits one marker envelope on early acquisition failures, and installs the
signed CLI (`--cli-only`) before delegating when no release CLI exists:

```sh
./bootstrap_test.sh      # exit 0 = all assertions passed
```

The machine-side wrapper has its own contract test proving installer-before-join
ordering and `=`-form flag handling:

```sh
bash install/bridge_node_test.sh
```

`shellcheck bootstrap.sh bootstrap_test.sh` must be clean.
