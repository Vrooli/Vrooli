# Windows Node Qualification — Vrooli Bridge

This checklist records the real Windows host acceptance run required before
promoting the Windows node path from cross-build/CI evidence to
supported. Automated CI already parses the PowerShell scripts, runs
Windows-tagged node-bootstrap tests and agent-service tests, and executes the
installer/`bridge-node.ps1` fixture tests; this document covers what only a
real Windows machine can prove.

Scope: a Bridge node joining a Linux control plane (the
default `minimal` profile). Native Windows development/control-plane support,
dispatch/provisioning, desktop capture, ConPTY, and managed-service resources
have separate qualification gates.

## Choose one installation path

For a signed, source-independent Windows runtime, use the
[managed inventory procedure](MANAGED-WINDOWS.md). It selects the CLI by
its installed path and verifies a look-only worker. Keep the baseline,
pairing, Scheduler, reboot and cleanup evidence below. The source archive,
PATH, setup and source-tree checks apply only to the source-backed
`bridge-node.ps1` installation described here.

## Target

- Windows 10 or 11, **amd64** for the first acceptance pass.
- Normal PowerShell (not WSL) with an Administrator account that can approve
  one UAC prompt.
- Outbound TCP access from the node to the control plane's Bridge port
  (`18767` by default). No inbound node ports are required.
- A verified fixed release from the intended commit containing
  `vrooli_windows_amd64.exe`, the Bridge CLI, node agent, support binaries,
  `vrooli-source.tar.gz`, `release-info.json`, signed `SHA256SUMS` and its
  signature. Verify both entry scripts independently before execution.
  Keep rolling channel checks separate from the fixed release trial.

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

Use the existing authenticated computer view for remote-only use. Confirm
the selected computer and where data stays. Disconnect once to check the
offline limitation. Opening that view must leave no worker, request, new
permission or local pairing. Continue below only for an approved worker.

Generate the command using the verified tag and the
[limited connection procedure](../guides/add-a-machine.md#join-from-the-machine).
Check the intended controller, tagged script origin, `-Version`, `-Profile minimal`
and `-Limit look-only` before running it in a normal PowerShell window.

Record:

- UAC prompts observed (expected: one self-elevation prompt; note any extra
  prompt from setup, winget, or the agent);
- the printed pairing request id, key fingerprint, three confirmation words,
  and owner approval instructions (the words and request ID are non-secret);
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
- `release-receipt.json` records the expected fixed version, channel, revision,
  and source digest, and `vrooli.exe node status` shows the matching
  `Installed release` identity.

## 2. Approve pairing and verify ONLINE

Use a matched controller and worker. Compare the request ID, fingerprint,
three words and displayed UTC deadline. A pending word request lasts 15
minutes. Asking again with the same key and device details cannot extend
it. A new request after expiry has a different ID even when its words
match the previous pair of keys. A separately issued one-use code has its
own deadline.

On a disposable, explicitly authorized target, first let a request expire.
Verify the owner can no longer approve it. Decline the next request.
Neither attempt should create a node ID or pin. Compare the next request
on both screens before authorizing inventory. Stop on unexpected devices,
identities, elevation prompts or a changed controller.

On the control plane:

```bash
vrooli-bridge pair list
vrooli-bridge pair approve <request-id> --preset inventory \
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

- the request ID, key fingerprint and all three words match on both machines
  before approval
- the fresh node has exactly `vrooli:read` and `vrooli-bridge:read` and
  `vrooli node limit` reports `look-only`
- the node becomes ONLINE in Bridge and `node status --check` exits `0` with a
  fresh connected `node-status.json`;
- `node status --json` reports `release.version`, `release.revision`, and
  `release.channel` matching the published release provenance;
- `node_id` and `control_plane.pub` exist in the node state directory;
- no inbound listener is opened by the agent (only outbound to the control
  plane).

The worker checks the controller's signed response to a fresh challenge
before saving the approved node ID. The response binds the original device
details, key, request and deadline. Repeating the same join must retain
one node and the same grants. A returning node can retain earlier, broader
permissions. Inspect both effective scopes and the local limit.

Compare the working process ID and `agent_sha256` in the Windows agent's
`node-status.json` against the release's verified agent file. A missing
digest or a digest belonging only to the staged replacement leaves the
running version unverified. Confirm the public catalog includes the root
and Bridge command manifests, their service documents, the repository
contract and the CLI manifest schema. Test inventory outside a checkout.
Exercise [the reviewed-job lifecycle](REVIEWED-CASES.md) separately. A
minimal node cannot establish interactive desktop behavior.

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

- [Follow one reviewed Windows job](REVIEWED-CASES.md) covers service access,
  cancellation confirmation and the limits of launch evidence.
- [Add a Machine guide](../guides/add-a-machine.md) — operator commands and
  approval flow.
- [Operator Runbook](RUNBOOK.md) — fleet operations and recovery.
- [Platform support matrix](../../../../docs/reference/platform-support.md) —
  evidence tiers and limits.
