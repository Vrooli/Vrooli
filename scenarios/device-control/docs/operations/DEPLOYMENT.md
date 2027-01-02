# Deploying Device Control

## Supported tiers

Choose the environment that can reach the intended surface. An empty inventory is valid. A locally managed browser can work without any personal devices.

| Installation | Scope | Qualification boundary |
| --- | --- | --- |
| Local Vrooli | Studio, managed Chromium, shared tabs, device providers, workbench and local verification | Discover each provider on that host. A healthy API cannot establish that the host has a display, an Android SDK or a paired TV. |
| Bundled Linux desktop | Private runtime, embedded UI and managed browser | Qualify the exact image on a fresh profile with networking disabled. Prove sandboxing, recording, replay, restart and cleanup. |
| Remote desktop companion | One selected login and display with the local owner's permission | Native permission, screen selection, lock, release and reconnect require host evidence. A Darwin build alone provides no such evidence. |
| Dedicated verification worker | Bounded verification jobs on isolated infrastructure | Keep public sale closed until the [hosted order gates](../../verification/RELEASE.md#before-enabling-hosted-orders) pass. The worker must never grant access to an operator's Studio. |

Use a protected tunnel for personal remote access. Keep the open local operator service off the public network. An external customer receives only the scoped service and evidence they requested.

## Runtime requirements

Use the toolchain and component declarations in [service.json](../../.vrooli/service.json). The lifecycle selects ports, process identities and the variant. The Go API owns the routed SQLite database. The UI serves the built application and forwards requests. The Node driver needs its pinned browser for local web interaction. The desktop helper can wait for [local enrollment](../guides/portal-desktop-owner.md).

For a fresh checkout, follow [Quickstart](../QUICKSTART.md). For an existing installation, preserve the current release and use the [runbook](RUNBOOK.md) to drain work first.

## Packaging

- [Capture the running variant](../../bundle/README.md#retain-a-running-variant) and verify its release ID. Capture records the bytes a candidate used. It does not select or publish the candidate.
- [Stage portable browser assets](../../bundle/README.md#transfer-interactive-desktop-browser-assets) through the packaging owner. Keep browser, Node and driver versions together. Exercise the [Linux image offline](../../bundle/README.md#check-a-linux-appimage-offline).
- [Package and qualify the client](../../verification/RELEASE.md#run-the-candidate) against the intended worker. Use a disposable buyer, a test payment rail and a fixture site. Keep credentials out of the archive.
- For a native companion, verify the approved machine, user context, artifact digest, display, input access and screen recording permission. On macOS the companion belongs in the approved user's LaunchAgent context. Confirm a local lock actually interrupts control.

## Release checklist

1. Record the serving instance, last usable release, active work and expected schema. Take a [recoverable backup](RECOVERY.md). Include external files that the Library only references.
2. Build the candidate in a separate variant. Rehearse the upgrade and reopen a copy of the existing state there. Check integrity and content counts. Keep real device grants, schedules and billing disabled in the rehearsal.
3. Verify a fresh local tab opens Devices, an ordinary agent can use a new isolated browser, and cross-site requests and expired grants are refused. Inspect input, reconnect and replay on disposable data. Check a negative result too.
4. After the local owner is ready, run `vrooli scenario setup device-control`. On a changed source or compiler fingerprint, preserve the serving deployment. Inspect the changed inputs and rebuild from the coherent source tree.
5. Recheck maintenance readiness. Run `vrooli scenario restart device-control` followed by `vrooli scenario wait device-control` once. Review that result before any further operation.
6. Recheck the actual URLs, controller state and a fresh interactive fixture. Retain the release, qualify the exact bytes and record any differences from staging. Track [startup and recovery](RECOVERY.md#prove-the-retained-runtime-can-start) separately from the capture receipt. A local rollout does not open commercial admission.

## Rollback

Stop new work and preserve the failed candidate, its diagnostics and the most recent data. Identify changes since the backup, including remote effects and pending deliveries. Confirm the last verified executable can read the current schema on a private copy. If backward compatibility is uncertain, keep the instance out of service until the [restore check](RECOVERY.md) and reconciliation pass. Restore the matched runtime, database and referenced media together. Verify reachability and a disposable control cycle before resuming work. Never replay purchases, clicks, scheduled tasks or consent from a backup automatically.
