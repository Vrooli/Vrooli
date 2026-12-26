# Windows Node Qualification — Vrooli Bridge

This checklist records the real Windows host acceptance run required before
promoting the Windows presence-node path from cross-build/CI evidence to
supported. Automated CI already parses the PowerShell scripts, runs
Windows-tagged node-bootstrap tests and agent-service tests, and executes the
installer/`bridge-node.ps1` fixture tests; this document covers what only a
real Windows machine can prove.

Scope: a **presence-only Bridge node** joining a Linux control plane (the
default `minimal` profile). Native Windows development/control-plane support,
dispatch/provisioning, desktop capture, ConPTY, and managed-service resources
have separate qualification gates.

## Target

- Windows 10 or 11, **amd64** for the first acceptance pass.
- Normal PowerShell (not WSL) with an Administrator account that can approve
  one UAC prompt.
- Outbound TCP access from the node to the control plane's Bridge port
  (`18767` by default). No inbound node ports are required.
- A published rolling `edge` release (or explicit `VROOLI_VERSION` tag)
  published from the exact merge commit containing `vrooli_windows_amd64.exe`,
  the Bridge CLI, node agent, support binaries, `vrooli-source.tar.gz`, signed
  `release-info.json`, and signed `SHA256SUMS`/signature. If the release
  workflow is still running, wait for the `edge` release to advance and rerun.

## Record the clean baseline

Run from an Administrator PowerShell before installing anything and save the
output in the qualification receipt:

```powershell
$PSVersionTable
Get-ComputerInfo | Select-Object WindowsProductName, WindowsVersion, OsBuildNumber, OsArchitecture
[System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture
```

Confirm no prior `~/.vrooli` node state or `vrooli-bridge-agent` scheduled task
exists on the clean target.

## 1. Install and join from the machine

From a normal PowerShell window, run the copyable command from the
[Add a Machine guide](../guides/add-a-machine.md), for example:

```powershell
$env:VROOLI_INSTALL_SCRIPT_URL = 'https://raw.githubusercontent.com/Vrooli/Vrooli/main/install/install.ps1'
irm https://raw.githubusercontent.com/Vrooli/Vrooli/main/install/bridge-node.ps1 -OutFile "$env:TEMP\vrooli-bridge-node.ps1"
& "$env:TEMP\vrooli-bridge-node.ps1" -ControlPlaneUrl 'http://swarminator:18767' -Profile 'minimal' -NodeName 'win-qual-01'
```

Record:

- UAC prompts observed (expected: one self-elevation prompt; note any extra
  prompt from setup, winget, or the agent);
- the printed pairing request id, key fingerprint, three confirmation words,
  and exact approval command (the words/request id are non-secret);
- any SmartScreen/Defender/execution-policy prompt (release-manifest signing
  is not Authenticode signing);
- whether `%USERPROFILE%\.vrooli\bin\vrooli.exe`,
  `%USERPROFILE%\.vrooli\source-root`, and
  `%USERPROFILE%\.vrooli\release-receipt.json` exist.

Pass criteria:

- the command completes without Go, Node, pnpm, buf, Docker, or WSL;
- `vrooli setup --profile minimal` completes with no generated-package,
  scenario-CLI, resource, or onboarding UI work;
- user PATH includes `%USERPROFILE%\.vrooli\bin` after install;
- `release-receipt.json` records the expected edge version, channel, revision,
  and source digest, and `vrooli.exe node status` shows the matching
  `Installed release` identity.

## 2. Approve pairing and verify ONLINE

On the control plane:

```bash
vrooli-bridge pair list
vrooli-bridge pair approve <request-id> --preset read-only \
  --confirm <word1> --confirm <word2> --confirm <word3>
vrooli-bridge nodes list
vrooli-bridge nodes get <node-id>
```

On the Windows node (new PowerShell):

```powershell
& "$env:USERPROFILE\.vrooli\bin\vrooli.exe" node plan
& "$env:USERPROFILE\.vrooli\bin\vrooli.exe" node status --check
& "$env:USERPROFILE\.vrooli\bin\vrooli.exe" node status --json
```

Record the node id, control-plane URL, setup profile, status checks, and the
fresh connected timestamp. Pass criteria:

- the words shown on the node match the control plane before approval;
- the node becomes ONLINE in Bridge and `node status --check` exits `0` with a
  fresh connected `node-status.json`;
- `node status --json` reports `release.version`, `release.revision`, and
  `release.channel` matching the published `edge` provenance;
- `node_id` and `control_plane.pub` exist in the node state directory;
- no inbound listener is opened by the agent (only outbound to the control
  plane).

## 3. Task Scheduler S4U service and auto-start

Inspect the registered task and run context:

```powershell
Get-ScheduledTask -TaskName 'vrooli-bridge-agent' | Format-List TaskName, State, Principal
(Get-ScheduledTask -TaskName 'vrooli-bridge-agent').Principal | Format-List UserId, LogonType, RunLevel
Get-ScheduledTaskInfo -TaskName 'vrooli-bridge-agent'
```

Use the actual task name reported by `vrooli-bridge-agent service status --json`
if it differs. Pass criteria:

- the task runs as the signed-in **user**, `LogonType` is `S4U`,
  `RunLevel` is least privilege (not LocalSystem, no stored password);
- the agent log in the state directory is bounded and contains connection
  evidence without secrets;
- after a reboot, with no manual service start, the task is running and the
  agent reconnects (fresh connected status) when the user session/network is
  available. Record whether a GUI login was required.

## 4. Re-run / upgrade convergence

Re-run the same `bridge-node.ps1` command (or bare `vrooli.exe node join`)
without changing the release and again with a different release/revision.
Pass criteria:

- an identical re-run preserves pairing (same node id), skips setup/service
  restart where unchanged, and returns ONLINE;
- a changed release/agent binary reruns setup, removes/reinstalls the Windows
  task once, clears stale status, and reaches a fresh connected status;
- no second node identity is created.

## 5. Repair and removal

```powershell
& "$env:USERPROFILE\.vrooli\bin\vrooli.exe" node status --check
& "$env:USERPROFILE\.vrooli\bin\vrooli.exe" uninstall --plan --scope agent --confirm-target "$env:COMPUTERNAME"
```

After reviewing the plan, apply it with the break-glass credential via stdin
(never argv) and verify the scheduled task, recorded agent binaries, and state
directory are handled as the plan states while unrelated user data remains.
Record the plan id, removed entries, and any retained paths.

## 6. Conditional: Windows SSH onboarding

Windows `vrooli node join` requires an elevated Administrator token before any
mutation. Test control-plane SSH onboarding only from a Windows SSH session that
provides an elevated token (or record the expected fail-closed refusal and its
exact remediation message):

```bash
vrooli-bridge onboard start --host <windows-host> --user <admin> --prompt-password --preset presence
vrooli-bridge onboard watch <operation-id>
```

Pass criteria for an elevated session: platform detection selects
`bootstrap.ps1`, the admission probe uses native PowerShell/curl.exe, the
pairing code rides stdin only, setup and Task Scheduler install complete, and
the node reaches ONLINE. If the session is filtered/non-elevated, record that
the operation fails cleanly with elevation guidance and that
`bridge-node.ps1` is the supported Windows path.

## Qualification receipt

Store the evidence with the release/commit under test (controlled operator
artifact, not a secret):

- date, operator, Windows edition/build/architecture, PowerShell version;
- `edge` commit or release tag/version, control-plane version, endpoint;
- commands run, exit codes, UAC/SmartScreen prompts observed;
- node id, pairing request id, status check/JSON (redact nothing secret; these
  contain none), scheduled task principal/state, log excerpts;
- reboot result, identical re-run result, upgrade/restart result, uninstall
  result, and any failed or skipped item with its exact diagnostic.

After a passing receipt, update `docs/reference/platform-support.md`,
`scenarios/vrooli-bridge/docs/internal/PROBLEMS.md`, and the Windows rows in
the Bridge deployment/runbook docs. Until then, keep the Windows claim at
build-verified/CI-qualified only.

## Cross-references

- [Add a Machine guide](../guides/add-a-machine.md) — operator commands and
  approval flow.
- [Operator Runbook](RUNBOOK.md) — fleet operations and recovery.
- [Platform support matrix](../../../../docs/reference/platform-support.md) —
  evidence tiers and limits.
