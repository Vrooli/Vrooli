# Signals for operators

Distinguish the health of the application from account performance and campaign outcomes.

## Signals

| Inspect | Use it to answer | Limit |
| --- | --- | --- |
| API and UI health | Did the processes answer? | A successful probe cannot confirm connected service access. |
| Workspace save result and revision | Did the server accept this version? | Other tabs may have newer work. |
| Activity → Operator tools | Which managed identity needs action? | A logged dispatch alone does not establish completion. |
| Provider snapshot | Which release facts are on file? | Provider freshness is unknown. |
| Results | Which receipts fall in the selected period? | A count covers recorded evidence only. |

## Logs

Use `make logs` for runtime failures. Record the operation, observed time, HTTP status and an opaque reference when escalating. Keep customer text, auth material and private URLs out of shared diagnostics.

## Metrics

Investigate unresolved saves, refused approvals, overdue work, unacknowledged deliveries and repeated receipt conflicts. Compare the action timeline with source evidence. Evaluate reach against its baseline separately from service reliability.

## Alerts / Health

The lifecycle checks API and UI health. Notification Hub owns delivery. A saved category preference cannot verify that a particular event reached a device. See [service boundaries](../concepts/INTEGRATIONS.md).

## Telemetry Gaps

No production service-level objective or end-to-end delivery monitor has been established. Check the owner before treating missing observations as evidence of inactivity.

## Cross-References

[Incident response](RUNBOOK.md) · [Performance](../internal/PERFORMANCE.md)
