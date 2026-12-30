# diagnostics - Startup Failure Evidence

This package owns bounded, local startup failure evidence for the desktop runtime. Evidence identifies what failed without retaining raw errors, environment values, secrets, or filesystem paths.

## Consequences

| Artifact | Location | Purpose |
|----------|----------|---------|
| Latest failure | `<app-data>/runtime/startup-failure.json` | Durable JSON record for support and the desktop manager |
| Runtime log | `<app-data>/runtime/runtime.log` | Append-only failure lines that survive closed shell pipes |
| Service status | `/readyz` -> `details.<service>.failure` | Same record while the runtime is reachable |
| Telemetry | existing `service_*` / `runtime_start_failed` events | Bounded `stage`, `reason`, `operation`, and `exit_code` fields |

## Failure Record

```json
{
  "version": 1,
  "service_id": "api",
  "stage": "process_start",
  "operation": "start_process",
  "reason": "access_denied",
  "observed_at": "2026-12-30T10:02:03Z"
}
```

- `stage`: `prepare`, `process_start`, `process_exit`, `readiness_check`, `dependency_check`, `runtime_start`
- `reason`: `missing_path`, `access_denied`, `storage_full`, `port_in_use`, `timeout`, `start_failed`, `exited`, `unhealthy`, `dependency_blocked`, `invalid_configuration`, `canceled`, `unknown`
- `exit_code`: present only when the process exit code is known
- `operation`: static owner step such as `resolve_binary`, `prepare_service`, `open_log`, `start_process`, `wait_process`, `readiness`, `wait_dependencies`, `start_runtime`

`Message` and runtime log descriptions are derived from these fields. They never include the original error text or local paths. Inspect the service log through the existing `/logs/tail?serviceId=<id>` endpoint for raw child output.

## Manager Integration

The desktop manager does not need a new lifecycle channel:

1. If the runtime is reachable, read `/readyz` and show or copy `details.<service>.failure` for the failed service.
2. If the runtime process exited, read `<app-data>/runtime/startup-failure.json`, falling back to the latest line in `<app-data>/runtime/runtime.log`.
3. Keep the existing exit-code mapping (`85` storage, `86` access, other nonzero service) and existing `START_*` presentation. Failures are classified by stage and reason inside the record, not by changing launch behavior or UAC.

Do not upload the evidence automatically. It contains no secrets, raw environment, or personal path data.
