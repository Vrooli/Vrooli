# Operating Device Control

Opening the local address takes you straight to Devices. For a first check, open an isolated browser and choose **Take control**. Use the [quickstart](../QUICKSTART.md) to test a button, collect a report and read the result without a personal account or payment.

## Start, stop and status

The person using Studio does not need a shell. These commands are for someone maintaining a Vrooli installation from the checkout.

```sh
vrooli scenario status device-control
vrooli scenario logs device-control
```

If stopped, run `vrooli scenario start device-control` followed by `vrooli scenario wait device-control` once. For a named instance, pass its instance name to both commands. Read the wait result and startup logs together. The wait covers service health. Verify the actual surface as well.

Before a planned change, inspect Live, Runs and Schedules. Check the maintenance inventory for leases, captures, running programs, browser work, outstanding verification and managed helpers. Preserve the selected variant and its storage. An unknown worker needs an owner check. Let active work finish or arrange an explicit handoff. Do not force a process exit to clear a warning.

For an approved refresh, follow the [deployment checklist](DEPLOYMENT.md). For a shutdown after work has drained, use `vrooli scenario stop device-control`.

## Common incidents

| Observation | First check | Recovery |
| --- | --- | --- |
| The local address asks for sign-in | Confirm the current UI port and same-site navigation. Identify any extra reverse proxy. | Open the assigned address directly. A fresh local tab must reach Devices. Preserve the protections on the remote tunnel. |
| An ordinary agent cannot browse | Check the run identity, Device Control endpoint, isolated browser readiness and the exact requested target. | Use a fresh managed workspace. A personal target needs a separate share. Never paste a personal token into a run. |
| A phone reconnects to a blank view | Inspect the current surface, active controller and stream state. | Reopen the retained surface, wait for a new frame and explicitly take control. A lost viewer does not justify creating another workspace. |
| A private tab stopped responding | Check extension connection, selected tab and share expiry. | Ask the person to share the intended tab again. Resume the earlier task only once the target matches. |
| A desktop shows no image | Check the unlocked login and current sharing dialog on the source computer. | Follow [desktop setup](../guides/portal-desktop-owner.md). Reconfirm the display locally. Never send the person's password to an agent. |
| A device has controls but no screen | Check its detected capture methods. A TV may only offer remote commands. | Use available controls. Restore the named host prerequisite when an expected capability is missing. |
| A click timed out | Inspect the latest visible state and action receipt. | Check for the intended effect before submitting anything again. Leave an uncertain purchase, send or deletion to the operator. |
| A video will not play | Check the run owner, variant, evidence root, media file and matching provenance. | Compare with the private backup. Never attach another session's receipt or remove a mismatching checksum. |
| A check shows a failure | Read the execution state and the website verdict separately. | Fix the site for a completed failing check. Investigate the worker for missing evidence. Reuse the same key only for the same request. |

## Backup and restore

Use the [recovery procedure](RECOVERY.md) with the [data inventory](../concepts/DATA.md). Restore to isolated storage first. Check SQLite integrity, relationships, referenced files, private evidence, external project coverage and age policy. Keep scheduled delivery, device input and commerce stopped during rehearsal. Reconcile uncertain effects with the remote owner before resuming.

## Maintenance

- Review [observability](OBSERVABILITY.md) for drift in readiness, input latency, unavailable runs and storage.
- After a provider change, exercise discovery, first frame or observation, one verified action, a rejected competing actor and clean release. Use disposable data.
- Rehearse recovery after changing the database, capture tree, encryption, backup plan or migration. Keep the last verified recovery point until the new one passes.

## Escalation

Record the time, release, instance, surface class, failing step, outcome and sanitized receipt ID. Retain originals privately. Remove addresses, clipboard contents, session credentials, pixels and payment material from shared diagnostics. Follow [incident response](../internal/SECURITY.md) for scope violations or disclosure. Check [open qualification work](../internal/PROBLEMS.md) for known limits.
