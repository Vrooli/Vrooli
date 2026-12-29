# First inventory on a managed Windows worker

This is an attended qualification procedure. Windows needs its own release,
service, network, pairing, restart and cleanup evidence. Keep the controller
and desktop open to the people comparing the request. Stop if a release,
account, address, task, prompt or permission differs from the review.

For access to an existing library, open the authenticated remote view of the
selected computer. The data stays there. Opening the view creates no worker,
invitation or new permission. The remaining steps apply only if the owner
wants to pair a Windows computer for inventory.

## Prepare both ends

1. Use a disposable, approved Windows x64 test computer, the intended Windows
   account, a Linux owner with an existing operator session and a cleanup
   owner. Record the current task, installation, node and firewall state.
   For a first trial require a clean target. A returning node can retain
   earlier rights. Check a safe way to stop and remove the exact new task
   before registering one. Require a release that supports the reviewed
   `node disconnect` command below. If cleanup is unavailable, pause
   before joining.
2. Verify the Linux Bridge version, CLI and Cepheus against the release plan.
   The controller must support the matching pairing challenge, inventory
   profile, revocation and preview. Check `vrooli-bridge readiness status --json`
   and its advertised address. Use a verified route between these computers.
   HTTP provides no transport encryption. Never send owner credentials to the
   worker or use a login page as a Bridge endpoint.
3. Independently verify the fixed Windows release, publisher, trusted
   `install.ps1`, required signatures, revision and expected manifest digest.
   The managed release includes the Windows CLI, matching agent and public
   contracts. A source-based bootstrap or a private lab build cannot stand in
   for this release. If the installer lacks `-Runtime`, stop.
4. Test from Windows to the exact controller. No inbound Windows port is
   needed. If blocked, first check routing and the
   [readiness procedure](RUNBOOK.md). Only in an attended window with the
   cleanup owner may an operator consider a single exact source and port.
   Inspect and preview first. Keep proof of ownership of any rule created
   for the trial. Verify it independently from Windows and restore the
   prior state on every exit.

## Review the release before installation

Use the [managed connection reference](../../../../docs/deployment/reference/windows-managed-connection.md)
for the required release files, review fields, verified recovery path and
[local disconnect](../../../../docs/deployment/reference/windows-managed-connection.md#disconnect-the-task).

In a clean PowerShell session use the verified local installer and the
approved fixed release tag. The example assumes an independently verified
local release folder, an absolute drive path. Do not mix a folder with a
download address or substitute a verification key.

```powershell
& .\install.ps1 -Runtime -Version $ApprovedTag -RuntimeFiles $ReleaseFolder
```

Expect `installed=false`. Check Windows x64, `minimal`, version, revision,
manifest digest, prior installation, acquired and remaining bytes, peak
space and reserve for each volume. Allow for the preliminary installer
download even when the remaining download is zero. Keep `plan.review_sha256`
with this exact decision. An unknown cost or changed plan needs review.

Only after approval, repeat that selection with the saved review digest.

```powershell
& .\install.ps1 -Runtime -Version $ApprovedTag -RuntimeFiles $ReleaseFolder -ReviewedSHA256 $ReviewedSHA256
```

Require `installed=true` and the same approved identity. Verify the returned
`binary_path` and its agent against the authenticated manifest. Use that
exact path as `$Vrooli`. Managed installation leaves PATH unchanged. It
does not pair the worker or grant inventory access.

## Join and check identity

The same Windows account must own the connection and the scheduled task.
Run the plan first. Stop on unexpected elevation or account change.
Use the intended Bridge endpoint and a distinctive, non-secret node name.

```powershell
& $Vrooli node plan --json --control-plane-url $BridgeEndpoint --node-name $TrialName --profile minimal --limit look-only
```

Require `source.mode=managed-runtime`, the approved manifest, the matching
release, `profile=minimal`, `posture=look-only`, the right account and no
source checkout, developer setup, provisioner, apps or desktop control.
Only after reviewing registration, run the join under the same user with
the required elevation.

```powershell
& $Vrooli node join --control-plane-url $BridgeEndpoint --node-name $TrialName --profile minimal --limit look-only
```

Compare the live request ID, key fingerprint, machine, three words and
expiry on both computers. An expired request needs a new comparison.
For qualification, let one request expire and decline another. Neither
may issue a node ID or pin. Repeat the same reviewed join for the positive
case. In Cepheus choose **Look only** for the matching request. A fresh
controller response must verify before the worker records the ID and pin.

```powershell
& $Vrooli node status --check
& $Vrooli node status --json
& $Vrooli node limit
```

Require a healthy, freshly connected worker, verified active release and
agent digest, same node and account, private state and the exact least
privilege S4U startup task. Check actual task ownership and the active
process. A rendered task definition alone cannot prove registration.
The managed worker only accepts `vrooli host inventory --json`.

## Run one inventory as the existing Linux owner

Use the authenticated Bridge CLI on the controller. Copy the verified
node ID into `NODE`. Confirm the returned key digest and enrollment
generation, Windows x64, current heartbeat, one connected compatible
worker, dispatch readiness, `look-only` and exactly `vrooli:read` and
`vrooli-bridge:read`. Save the prior list of runs. Stop on any discrepancy.

```bash
vrooli-bridge nodes get "$NODE" --json
vrooli-bridge runs list --node "$NODE" --json
vrooli-bridge --dry-run dispatch job "$NODE" --scenario vrooli --verb 'host inventory' --args=--json --timeout 30 --json
vrooli-bridge runs list --node "$NODE" --json
```

Check that the preview identifies the selected node and command, echoes
exactly one `--json` argument, has a true dry-run flag and returns no run ID.
The list must be unchanged. The preview validates the request only. Check
the current node again immediately before the owner authorizes dispatch.

```bash
vrooli-bridge dispatch job "$NODE" --scenario vrooli --verb 'host inventory' --args=--json --timeout 30 --json
```

Record the returned run ID as `RUN`. If the reply was lost, inspect
`runs list --node "$NODE" --json` and the audit trail. Repeating the owner
command can start another run. Wait once and reattach by ID if needed.

```bash
vrooli-bridge runs wait "$RUN" --timeout 35 --json
vrooli-bridge runs get "$RUN" --json
```

Require the same node, run ID and typed arguments, a terminal passed
state, exit zero and inventory with the expected OS and architecture.
Keep inventory private. Retain the result digest and timing in the
qualification record. A queued item may resume after a reconnect.
If ending the trial while work is outstanding, use
`vrooli-bridge runs abort "$RUN" --reason "ending the trial"` and
wait for confirmation. Cancellation requested or uncertain leaves the
outcome open. A disconnected process alone cannot establish termination.

No additional service principal is needed for these owner commands. An
automated caller needs a distinct [reviewed case](REVIEWED-CASES.md).
Neither path enables desktop control or qualifies setup, sign-in, app use
or an interactive Windows session.

## End the trial

After run reconciliation and explicit confirmation of the selected identity,
revoke only the trial node. If access must be cut immediately, revoke first
and retain every unresolved run for investigation.

```bash
vrooli-bridge nodes revoke "$NODE" --json
vrooli-bridge nodes get "$NODE" --json
```

Check the revocation timestamp, released channel and disabled dispatch.
Confirm a disconnected worker on Windows. A reconnect or reuse of that old
approval must fail. Restore and re-inspect any trial-owned network admission.
Record unknowns and identify who will resolve them.

### Remove the local Windows task

Revoking controller access leaves the Windows startup task installed.
In Administrator PowerShell under the same Windows account, use the
verified active CLI to review the local operation.

```powershell
& $Vrooli node disconnect
```

Compare the task, account, node ID, controller, manifest and agent digests,
task definition, current state and intended effect. If a task remains,
retain `plan.review_sha256` with this review. On explicit local approval,
pass that exact digest for this disconnect.

```powershell
& $Vrooli node disconnect --reviewed-sha256 $DisconnectReviewSHA256
```

Require `task_absent=true` before changing the release. Verify the task has
gone and the agent is stopped. If anything changed or cleanup is uncertain,
keep the current release and review again. Local disconnect keeps pairing
state, installed programs and saved work. It leaves the controller's grant
intact if the owner has yet to revoke it. Removing installed programs or
data needs a separate decision.
