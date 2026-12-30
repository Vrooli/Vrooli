# winreason59 — runtime startup failure evidence

## Outcome
Added bounded, durable, local startup-failure evidence owned by the Go runtime. Failures now distinguish service preparation, process start, process exit, readiness check, dependency check, and runtime startup, with actionable reasons including missing path, access denied, storage full, port in use, timeout, and exit. No raw error text, environment, secrets, or local paths are stored or returned in this evidence. Existing exit codes, lifecycle events, `START_*` mapping, UAC, and launch behavior are unchanged.

## Artifacts / contract
- `<app-data>/runtime/startup-failure.json` (version 1): `service_id`, `stage`, `operation`, `reason`, optional `exit_code`, `observed_at`.
- `<app-data>/runtime/runtime.log`: append-only sanitized line, written even when inherited shell pipes are closed.
- `/readyz` -> `details.<service>.failure`: same record while runtime is reachable.
- Existing telemetry events (`service_start_failed`, `service_blocked`, `service_not_ready`, `service_exit`) plus `runtime_start_failed` carry safe classification fields instead of raw errors.
- Service logs remain the raw-output owner through existing `/logs/tail?serviceId=<id>`.

## Changed files
- `scenarios/scenario-to-desktop/runtime/diagnostics/failure.go` (new)
- `scenarios/scenario-to-desktop/runtime/diagnostics/failure_test.go` (new)
- `scenarios/scenario-to-desktop/runtime/diagnostics/README.md` (new)
- `scenarios/scenario-to-desktop/runtime/startup_evidence.go` (new)
- `scenarios/scenario-to-desktop/runtime/startup_evidence_test.go` (new)
- `scenarios/scenario-to-desktop/runtime/health/checker.go`
- `scenarios/scenario-to-desktop/runtime/health/README.md`
- `scenarios/scenario-to-desktop/runtime/service_launcher.go`
- `scenarios/scenario-to-desktop/runtime/supervisor.go`
- `scenarios/scenario-to-desktop/runtime/cmd/runtime/main.go`
- `scenarios/scenario-to-desktop/runtime/telemetry/recorder.go`

## Verification
From `scenarios/scenario-to-desktop/runtime`:
- `go test ./diagnostics ./health . ./cmd/runtime ./api`
- `GOOS=windows GOARCH=amd64 go build ./diagnostics ./health . ./cmd/runtime`
- `go vet ./diagnostics . ./health ./cmd/runtime`

## Manager integration
No TS change required. Keep existing UI behavior/exit-code mapping. For support, if runtime is alive read `details.<service>.failure`; if runtime exited read `runtime/startup-failure.json` or tail `runtime/runtime.log`. Optional later step: expose/copy the evidence record in the existing desktop diagnostic panel.

## Known gaps
- No live Windows Sandbox run performed (constraint); Windows cross-build passed.
- Evidence file keeps the latest failure; telemetry retains event history.
- Raw service stderr/stdout is still only in existing service logs, not copied into evidence.
- `ui-bundle` listener failures retain generic prepare stage unless separately classified.
