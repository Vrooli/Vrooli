# Test safety admission status

Measured: 2026-12-10

Schema: `gct.safety-admission.v1`

## Current status

The fake-Git safety gate passes. API and CLI unit work is admitted only after
`make safety-admission`; broad scenario-wide Test Genie runs and non-unit phases
remain unadmitted pending their transitive command and lifecycle audit. The
gate does not authorize real-Git tests or benchmarks.

The current API module passed `go test -p 1 -parallel 1 ./...`. A default
parallel run hit deadline failures in queue/database tests; the affected tests
passed in targeted runs and in the serialized full suite. The current UI
`pnpm run type-check` and focused ESLint check pass. The gate was rerun after
the latest runner changes and passed. No real Git operation ran.

## Admission boundary

`api/internal/safetyadmission` classifies commands without launching them. The
static gate scans Go API and CLI tests plus UI test sources. It rejects
undeclared process launches, Git subprocess routes, live fixture helpers, and
production adapter references. The only process exceptions are exact,
reviewed fake-Git tests whose executables are created under `t.TempDir`, plus a
command-builder test that inspects a nonexistent binary without executing it.

GCT declares the gate as `unit.admission` in `.vrooli/testing.json`. Test
Genie's unit-phase runner executes it before Unit Health; fake-backed runner
tests cover ordering, failure, cancellation, and timeout. Direct run
`20261208-035437-c501db79` records the gate passing before Unit Health and the
unit phase passing at L2 Complete with 72 `LOW_COVERAGE` warnings. This does
not admit the broad default 29-phase plan or prove its external lifecycle.

## Evidence and limits

- Detailed source findings and safe fixture decisions: [SAFETY-ADMISSION.md](SAFETY-ADMISSION.md).
- Focused fake-Git adapter checks: `TestApplyCapturedWorktreeToIndexWithFakeGit`,
  `TestStageWorkerReopensAndApplies75FileGrantWithFakeGit`, and the two
  `git_runner_core_test.go` command/index tests.
- Full API evidence: `go test -p 1 -parallel 1 ./...`; the serialized run avoids
  observed test deadline contention. No pre-change baseline is claimed.
- Gate command: `make safety-admission` from the scenario root.

The gate is static and conservative; it does not prove the safety of every
dynamic command path, wrapper, external setup source, or non-unit Test Genie
phase. Preserve unavailable historical evidence as degraded. Real Git filter,
hook, and ref-transaction behavior remains outside the admitted test evidence.
