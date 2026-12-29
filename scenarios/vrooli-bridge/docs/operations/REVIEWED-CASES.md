# Follow one reviewed Windows job from Linux

Use this path after [Windows pairing](WINDOWS-QUALIFICATION.md). The Linux controller coordinates one explicitly reviewed attempt. The Windows worker checks the signed assignment on the existing outbound channel. A dedicated service can submit, follow and stop that attempt and retrieve a redacted receipt.

A person using a computer's authenticated library view can skip all of this. Opening that view leaves data on the selected computer. It creates no worker, invitation or new permission. When a remote browser loses its connection it can display a previous answer. Changes stay unavailable until a fresh response confirms access to the same computer. A local installation can still answer without internet.

For one attended inventory using an existing Linux owner session, follow the
[managed Windows procedure](MANAGED-WINDOWS.md). This page covers a separate
service caller and the approval it requires.

## Review the exact job

On the authorized review side, get the current registry entry through `github.com/vrooli/api-core/nodereach`. Compare the selected computer, its enrollment, the effective scopes and the local limit with the expected device. Stop on any missing or changed identity. Give the reviewer the original job and its fixed deadline.

The following Go excerpt assumes a configured owner client, the intended node ID and a fixed UTC deadline. It uses the shared `nodereach/jobcase` package. Computing the identifier conveys no authority.

```go
node, err := owner.GetNode(ctx, selectedID, 10*time.Second)
if err != nil {
    return err
}
job := jobcase.Job{
    NodeID: node.GetId(), OS: node.GetOs(), Arch: node.GetArch(),
    EnrollmentKeyDigest: node.GetEnrollmentKeyDigest(),
    EnrollmentGeneration: node.GetEnrollmentGeneration(),
    RequestID: "trial-17-inventory-attempt-1",
    Scenario: "vrooli", Verb: jobcase.Inventory,
    Args: []string{"--json"}, TimeoutSeconds: 120,
}
scope, err := job.Scope("trial-service", until)
if err != nil {
    return err
}
```

Use a unique request ID per approved attempt. Keep the job, verified service subject, deadline and scope together. The scope binds the command, argument order, timeout, Windows architecture (`amd64` or `arm64`), node, enrolled key and generation. A node outside a managed machine lineage can have generation zero. Its key digest remains mandatory. Reissue a review made before this binding or after key replacement.

Set the deadline within seven days, leaving time for startup, the full 1–900 second command budget, reporting and retrieval. Review each effect separately.

| Approved job | Target requirements |
| --- | --- |
| `vrooli host inventory --json` | `vrooli:read` and `vrooli-bridge:read`, a working command catalog and at least look-only access |
| `scenario-to-desktop validate-artifact` | Separate approval for `scenario-to-desktop:write` and `vrooli-bridge:write`, at least operate access, an installed validator and a previously placed and trusted Windows executable |
| `scenario-to-desktop lifecycle qualify-windows` | Separate approval for `scenario-to-desktop:write` and `vrooli-bridge:write`, native Windows amd64, explicit operate limit, local disposable-lab marker, immutable guest case/digest/evidence/subject and installed read-only lifecycle owner; see [Read-Only Lifecycle Qualification](LIFECYCLE-QUALIFICATION.md) |

Use the narrowest local limit for each job. The managed Windows connection reports `managed_profile=inventory` and retains a fixed look-only ceiling. It accepts only the inventory command above, without output files or injected credentials. That applies even to an owner's queued work. Desktop access, service management, transfers and delegated access changes are unavailable on this connection. Changing local settings or setting a desktop environment variable cannot turn it into a validator.

For the second job use `Scenario: "scenario-to-desktop"` and `Verb: jobcase.Validate`. Supply exactly `--artifact` with a local path such as `C:/Vrooli Test/desktop.exe`, `--artifact-digest` with `sha256:` followed by 64 lowercase hexadecimal digits, `--scenario`, `--journey` and optionally `--profile normal`. The validator supports only that profile. The worker supplies the output destination. The grant excludes file transfer to the node, injected credentials, deployment overrides, device leases and arbitrary commands. Minimal inventory setup provides no desktop validator.

Use an ordinary drive path with forward slashes, for example `C:/Vrooli Test/Résumé 杏.exe`. Use the exact reviewed spelling. Device names, streams, relative paths and segments ending in a dot or space are ineligible. Place the nonempty file (maximum 8 GiB) in a trusted directory before review. The Windows validator rejects a linked candidate, reads the expected size and holds the file against writes and renames through launch. Keep the containing directories and application dependencies protected separately. A digest match on the executable alone cannot authenticate those files.

An authorized issuer must separately approve a service profile with that subject, the registered Bridge dispatch resource and **only** the resulting `vrooli-bridge:case:v1:…` scope. Bridge verifies the signed service actor, the single dispatch audience (default `scenario-authenticator:vrooli-bridge-dispatch`) and token expiry. At dispatch the token must cover the entire approved window. The authenticator's unattended list excludes case scopes. Keep issuance and credential custody with the authenticator. A generic dispatch grant carries no case access.

## Operate on the returned run ID

Use a dedicated `nodereach.Client` with a `TokenProvider` for the approved service profile. Keep credentials out of the job, application logs and receipts.

1. Save the reviewed inputs before `client.Dispatch(ctx, nodereach.CaseRequest(job))`. Save the returned `RunID`. After an ambiguous reply, retry the identical submission once while authority and budget permit. A replay returns the same run ID. A new attempt requires its own review.
2. Use `client.Wait(ctx, runID, timeout)` for a single blocking wait. It returns the state and a timeout flag. The client allows two extra seconds for the response within the caller's deadline. Reattach with `client.Get(ctx, runID, timeout)`. The service receives status and timing. Event history, streams, lists, arguments, reasons and raw references stay with the owner.
3. Use `client.Abort(ctx, runID, timeout)` to request a stop. Wait for the terminal result. `CANCEL_REQUESTED` and `UNCERTAIN` leave termination unresolved. Bridge keeps the slot through ambiguous cancellation. A missing worker process or a fresh connection alone cannot confirm a stop.
4. Call `client.CaseEvidence(ctx, runID, timeout)` before expiry. Check `receipt.Check(job, "trial-service", scope, runID)` against the saved review. Check status and exit code separately. A failed validator launch can have a valid failed receipt. Retain the receipt with its source digest. An absent or rejected receipt leaves evidence incomplete.

A shorter token can be used for later reads within the approved window. It cannot extend that window. Bridge rechecks admission after waiting. Revocation, changed enrollment, lost required permissions or expiry closes service access. The owner retains the investigation path.

## Follow a disconnection or restart

Bridge needs a slot and exactly one compatible connection with a fresh heartbeat advertising `reviewed_job=1`. The controller reserves the attempt before sending a dedicated signed frame. Older workers cannot interpret it as an ordinary command. The worker verifies its local key, machine, command, budget, catalog, output and local limit. It records an exclusive reservation under the pairing's state directory before acknowledging delivery. It waits for the controller's accepted start before execution.

The worker enforces the command timeout and the absolute deadline locally. A disconnect can delay confirmation. A pending exit record contains the run ID, scope identifier, sequence, timestamp and exit code. Reconnect can deliver that record without repeating the command. If Bridge committed an exit but the response was lost, only the identical timestamped exit receives a repeat confirmation. A refusal, unknown run or conflicting report leaves the local record for inspection without repeated delivery on every heartbeat. A worker crash without an exit record leaves termination unconfirmed. An authenticated late exit for the same enrollment can close the owner's run after expiry. It cannot restore service access.

An ordinary owner job can wait offline. Before sending it, Bridge rechecks current rights, enrollment, deployment, version and output contract. A changed assignment requires a new decision. Waiting ends no later than seven days after enqueueing. Revocation detaches waiting work and requests a stop for running work.

## Interpret the receipt

`GetRunArtifact` exposes only `evidence-receipt.json` to the service. Both kinds of evidence require an ordered history from the running event to the matching exit. Inventory requires a successful exit and JSON output of at most 1 MiB matching the expected OS and architecture. Desktop evidence requires one declared run-bound upload and the three expected validator documents. The archive and its expanded contents are each capped at 256 KiB, with a 64 KiB limit per document. The receipt identifies the source by SHA-256 and excludes output, paths, commands and raw files.

The validator checks the executable digest and attempts a launch. Its journey label cannot establish that anyone saw setup, finished onboarding or ran in the intended interactive session. Those claims require separate native evidence. Pause on an unexpected prompt, lost trust or a locked session.

For read-only attended lifecycle qualification on an approved disposable worker see
[Read-Only Lifecycle Qualification](LIFECYCLE-QUALIFICATION.md).

For an isolated controller exercise see `api/handlers/dispatch/case_integration_test.go` and `api/handlers/dispatch/lifecycle_integration_test.go`. It uses disposable SQLite, a local test issuer and a simulated node. It never contacts a paired computer.
