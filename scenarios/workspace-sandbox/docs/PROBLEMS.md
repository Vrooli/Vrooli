# Problems & Deferred Ideas

This document tracks known issues, open questions, and ideas deferred for future consideration.

## Open Issues

### Workspace alias shadowing — repaired and adopted (2026-09-27)

The bwrap builder mounted private `/tmp` after workspace aliases. With
`MirrorProjectRoot=true`, this hid project or merged aliases below `/tmp`.
Masks could also hide the project alias; root `/` was incorrectly excluded
from the ancestor comparison. Failing regressions reproduced both cases.
Private `/tmp` now precedes workspace binds, and masks preserve every alias.
Full driver/exec and driver tests pass with `-trimpath`. The opt-in
`TestLiveWorkspaceAliasesUnderTemporaryDirectory` also passes against actual
bubblewrap (`go test ./internal/driver/exec -run '^TestLiveWorkspaceAliasesUnderTemporaryDirectory$' -count=1 -args -live-bwrap-aliases`).

Adoption initially waited for the 45 active sandbox records to be distinguished
from running processes. The provider reported complete, empty process inventory
and the host had no bwrap child. Normal lifecycle restart then adopted API build
`sha256:886d0cf2db08ce0a2822aaffb147b80eac2fe6826e10ccd34999bacaac437491`.
The retained Agent Manager sandbox remained active. Post-restart disposable
live-API checks proved workspace/merged aliases, overlay writes, read-only
lower-layer denial, network denial and no running child afterward. Both probe
sandboxes were deleted without promotion. Optional project-root mirroring was
tested by the real-bwrap integration test, not enabled on the live service.

Unit receipt `20260927-031429-f85404c2` remains failed. Its API failures came
from four compiler-source-path-dependent fixtures and request-duration logging
using the system clock instead of its injected clock. After repair, the full
API suite passes with `-count=1 -trimpath -covermode=atomic`, including Darwin
and Windows cross-builds. Separate test-policy/architecture findings remain;
the green API run does not replace the failed owner receipt. The cross-scenario
integration checkpoint retains the evidence index.

### Behavior config seam — deferred follow-ups (2026-05-21)

- **Wire-level override.** Today the rejection-message template comes
  from the API-side scenario config (`<scenarioDir>/.vrooli/config.json`
  `behavior.protected.gitDenyMessageTemplate`). The per-sandbox
  `types.ProtectedConfig` (sent by agent-manager) does not carry a
  template override. Add a `GitDenyMessageTemplate` wire field once a
  real use case for per-sandbox messaging appears.
- **Operator override plumbing.** The behavior loader supports custom
  templates via `.vrooli/config.json`, but the runtime
  `VROOLI_*_CONFIG_OVERRIDE_<key>=<json>` env-var override pattern
  hinted at in the plan (§6) is intentionally deferred — only add the
  loader path until an operator asks.
- **Per-mode allowlist.** Today the `behavior.protected.gitAllowlist`
  applies whenever the sandbox carries a non-empty
  `ProtectedConfig.GitAllowlist`. If protected mode grows tiers ("read-
  only", "minimal-write", "full"), the config schema would gain a
  per-mode block. Defer until a second mode lands.



### Linux-Only Implementation
- **Issue**: Primary driver (overlayfs + bwrap) only works on Linux
- **Impact**: macOS and Windows users cannot use the sandbox
- **Mitigation**: Define clear driver interface; document fallback strategy
- **Future**: Consider fuse-based overlay for macOS, VFS filter for Windows

### Root/Privilege Requirements
- **Issue**: Standard overlayfs requires root; fuse-overlayfs is slower
- **Impact**: Unprivileged users face performance penalty
- **Mitigation**: Document both modes; auto-detect and use best available
- **Future**: Investigate user namespace + overlayfs combinations

### Mount Cleanup Reliability
- **Issue**: Crashed processes may leave mounts orphaned
- **Impact**: Disk space leaks; stale mounts blocking new sandboxes
- **Mitigation**: Periodic GC; idempotent cleanup; startup mount scan
- **Future**: systemd unit files for mount tracking; watchdog process

### Build Artifact Growth
- **Issue**: Build caches, node_modules, etc. grow sandbox size rapidly
- **Impact**: Storage efficiency degrades; GC becomes critical
- **Mitigation**: Document footgun; recommend .gitignore-aware exclusions
- **Future**: Smart exclude patterns; size alerts; auto-cleanup triggers

### Background Process Persistence
- **Issue**: Agents may spawn background processes that outlive sandbox stop
- **Impact**: Zombie processes; resource leaks; unexpected behavior
- **Mitigation**: Process group tracking; explicit cleanup on stop
- **Future**: cgroup-based tracking; forceful cleanup option

## Known Limitations

### Not a Security Boundary
- workspace-sandbox prevents accidental changes, not malicious ones
- A determined adversary can escape the sandbox
- Not suitable for running truly untrusted code

### Single-Server Design
- Current design assumes all sandboxes on one server
- Distributed scenarios would need additional coordination
- Metadata in SQLite supports future distributed index

### Git Operations Blocked by Convention
- safe-git wrapper provides guidance, not enforcement
- Agent could bypass by using git binary directly
- Adequate for cooperation, not adversarial use

## Deferred Ideas

### P3+ Features (Future Consideration)

#### Distributed Sandbox Coordination
- Multiple Vrooli servers sharing sandbox state
- Requires distributed locking; adds complexity
- Wait for demand before implementing

#### Template Sandboxes
- Pre-warm sandboxes from common base states
- Faster creation for repeated scenarios
- Storage vs speed tradeoff

#### Snapshot/Restore
- Save sandbox state for later continuation
- Useful for long-running experiments
- Adds storage complexity

#### Real-time Collaboration
- Multiple agents in same sandbox with conflict detection
- Requires operational transforms or similar
- Very complex; defer until clear use case

#### IDE Integration
- VS Code extension for sandbox management
- Direct diff viewer integration
- Nice-to-have after core stabilizes

### Assumptions Requiring Future Validation

1. **Filesystem consistency during diff**: Assumes no writes occur while generating diff.
   If an agent writes to the sandbox while diff is being generated, results may be inconsistent.
   Future: Add optional file locking or copy-then-diff approach.

2. **Mount persistence between calls**: ✓ ADDRESSED - Added `IsMounted()` and `VerifyMountIntegrity()` methods to driver.
   Now operations can verify mount state before proceeding and provide clear errors.

3. **External command availability**: Assumes `diff`, `git`, and `patch` are in PATH.
   On minimal containers these may not be present.
   Future: Check command availability at startup, report in health check.

4. **UpperDir/LowerDir persistence**: ✓ ADDRESSED - Added existence checks in diff generation.
   Clear error messages indicate when directories are missing.

### Idempotency & Concurrency (Recently Addressed)

The following issues were addressed in the 2025-12-16 Idempotency & Temporal Flow session:

1. **Create operation idempotency**: ✓ ADDRESSED - Added idempotency key support.
   Callers can provide an idempotency key; retries with same key return the existing sandbox.

2. **State transition idempotency**: ✓ ADDRESSED - All state transitions are now idempotent.
   Stop/Delete/Approve/Reject return success when already in target state.

3. **Concurrent modification detection**: ✓ ADDRESSED - Added optimistic locking with version field.
   Updates check version; ConcurrentModificationError on conflict.

4. **Reserved path overlap race condition**: ✓ ADDRESSED - TxRepository uses FOR UPDATE to lock during overlap check.
   Prevents two sandboxes from being created with overlapping reserved paths simultaneously.

### Technical Debt to Address

1. **Driver abstraction completeness**: ✓ PARTIALLY ADDRESSED - Added IsMounted/VerifyMountIntegrity methods
2. **Error message quality**: ✓ ADDRESSED - All errors now have hints
3. **Test coverage for edge cases**: Empty sandboxes, binary files, symlinks
4. **Performance benchmarks**: Automated tracking of creation latency
5. **Assumption documentation**: ✓ PARTIALLY ADDRESSED - Key assumptions documented in code comments
6. **Property-based testing**: Path normalization should use property-based tests to catch edge cases
7. **Idempotency key cleanup**: Consider adding TTL/expiration for old idempotency keys
8. **Retry metrics**: Track idempotency key hits to monitor replay behavior

### Test Infrastructure Issues (Discovered 2025-12-17)

1. **Binary file bash syntax check**: test-genie unit phase runs `bash -n` on Go binary files (`cli/workspace-sandbox`), causing false failures. Exit code 126 indicates binary cannot be executed as shell script.
   - **Impact**: Unit phase fails despite all Go/Node tests passing
   - **Mitigation**: Test-genie should detect ELF binaries and skip bash syntax checking
   - **Status**: Upstream test-genie issue

2. **BATS test discovery**: test-genie integration phase reports "no .bats suites found" even though BATS files exist in `bas/cases/*/api/*.bats` and run successfully when executed directly.
   - **Impact**: E2E validation not reflected in test coverage
   - **Mitigation**: Check test-genie BATS discovery path configuration
   - **Status**: Configuration/discovery issue to investigate

3. **Requirement validation ref path resolution**: Business phase reports "validation references non-existent file" for valid test references like `api/internal/handlers/handlers_test.go::TestHealthHandler` even though file and test function exist.
   - **Impact**: Completeness score shows 0% even with passing tests
   - **Mitigation**: Verify path resolution base directory in test-genie
   - **Status**: Path resolution issue to investigate

4. **Golangci-lint warnings**: 22 lint issues detected (errcheck, staticcheck, gosimple). Pre-existing issues not blocking functionality but affecting lint phase score.
   - **Impact**: Lint phase reports issues
   - **Mitigation**: Address unchecked errors, deprecated function usage
   - **Status**: Low priority cleanup

## Questions for Product/User Feedback

1. Should sandbox creation require explicit confirmation, or default to auto-create?
2. How long should default TTL be? Hours? Days?
3. Is per-sandbox size limit critical, or total storage limit sufficient?
4. Should rejected sandboxes be auto-deleted or preserved for debugging?
5. What level of git operation blocking is acceptable?

---

*Last updated: 2025-12-17 by Claude Opus 4.5 (Security Fixes + Test Infrastructure Investigation)*
*Next review: After test-genie path resolution issues are resolved*

## Resolved Incidents

### R-002: Private lifecycle socket survives temporary-directory cleanup
**Symptom**: Workspace Sandbox continued serving while its listener remained
bound to a pathname under `/tmp` that had been removed. Agent starts then
failed with `private_lifecycle_control_unavailable` even though the process
still held the socket inode.
**Root cause**: The long-lived API used a temporary directory for its private
host lifecycle socket. System cleanup removed the path without stopping the
listener. The socket directory now lives under managed runtime state and is
created with mode `0700`; `api/lifecycle_control_directory_test.go` verifies
its location and permissions.
**Detection**: `/health` now treats the lifecycle socket path, socket type,
socket permissions, and private parent directory as a critical dependency.
Focused `TestCheckLifecycleControlSocket` covers absent and non-socket paths,
valid private sockets, unsafe socket permissions, and an unsafe parent. The
fix is now deployed and verified after safe process turnover. Restart operation
`startop-c527f20438eaefac6fa1ef2a1cd52e1c` succeeded with build identity
`sha256:b9cae9756d146299d003e904fd16b316d5abd2744bfc2d0381640b099029108d`.
The live `/health` response reports the critical `lifecycle_control_socket`
dependency connected, and `ss` confirms the bound socket exists at
`~/.vrooli/state/workspace-sandbox/control-1762436695/control.sock` (PID
187790), outside `/tmp`.

### R-001: SSE exit-event race (2026-04-28)
**Symptom**: Fast-failing processes (e.g. bwrap chdir failures, exit in ~10ms) closed the SSE log stream before `spawnExitReaper` called `RecordExit`. `StreamProcessLogs`'s best-effort `GetExitInfo` lookup returned nil, so no `event: exit` frame was ever sent. Agent-manager's SandboxLauncher treated the missing frame as a clean success.
**Fix**: `process.Tracker.WaitForExit` blocks on a per-process `exitCh` channel that `RecordExit` closes; `StreamProcessLogs` awaits it with a 5s bounded timeout before emitting `event: exit` (or `event: error` if the timeout fires). See `scenarios/workspace-sandbox/docs/SEAMS.md` (Process Tracker seam).

## Work ladder

- Rung: W3 localized implementation defect.
- Evidence: `api/internal/config/retention_store.go` promises that a failed retention policy write leaves the accepted runtime configuration intact. `FileRetentionStore.Set` published the candidate to its cache before `persistLocked` returned. A focused regression showed a failed write left the reconciler-visible `Get` value at the rejected policy.
- Repair: persist the candidate under the store lock, then publish it to cache only after a successful write. The focused failed-write, acceptance, atomic-write and concurrent-read checks pass.
- Measured: 2026-11-05. Workspace Sandbox Test Genie `unit` run `20261105-063010-e322333a` failed on unrelated `UNIT_POLICY_PROJECTION_DRIFT` in the unchanged UI workspace; Scenario QA bug `knw-1793860309257191953` owns that issue. The config repair and proof are retained in debt research run `cohort-six-topic-recommission-20261105-retention-lifecycle-03`.

- Rung: W3 localized partial-update defect.
- Evidence: `api/internal/handlers/config_retention.go` read, merged, then wrote a whole policy through separate store calls. The deterministic two-request HTTP regression returned two successful PUTs while the final value lost the requested size update.
- Repair: the handler passes optional fields to the store; file and memory stores merge under their write lock, validate, and publish only after persistence succeeds. Focused HTTP and file-reload checks pass.
- Measured: 2026-11-05. Workspace Sandbox Test Genie `unit` run `20261105-065746-c9cc0b68` failed on the same unrelated UI `UNIT_POLICY_PROJECTION_DRIFT` finding. Proof is retained in debt research run `cohort-six-topic-recommission-20261105-retention-partial-update-04`.

- Rung: W3 localized CLI/API route and query defect.
- Evidence: `cli/domains/process/register.go::runRun` posted to `/sandboxes/{id}/start-process`, but the API handler and `docs/EXECUTION_MODES.md` specify `POST /sandboxes/{id}/processes`; F3 retained a 404 for the old route. The API also requires `stream=stdout|stderr` for process log reads while CLI pull/follow requests omitted it; a live read returned 400.
- Repair: background start now uses `/processes`. Process logs default to stdout, accept `--stream=stderr`, and forward the selected stream for pull and follow requests. Fake-API regressions cover both seams and isolate agent-session API routing.
- Measured: 2026-11-09. Focused CLI regressions and `GOWORK=off go test -count=1 ./...` pass in `scenarios/workspace-sandbox/cli`. The installed CLI background-process smoke starts a short task-owned process, reads stdout/stderr with exit code 0, sees zero running processes, and stops/preserves the sandbox; receipt is in the Freelance delivery-kit run's `evidence/f3-cli-background-process-smoke-20261109.json`. Full concurrent n8n isolation remains open.
