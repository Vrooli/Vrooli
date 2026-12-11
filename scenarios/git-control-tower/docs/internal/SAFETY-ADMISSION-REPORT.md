# Pre-baseline safety admission report

Status: **static API and CLI Go test gate passed; broad Test Genie admission remains blocked pending execution-path audit**
Measured: 2026-12-07
Schema: `gct.safety-admission.v1`

## Decision

Do not run the scenario-wide Test Genie suite yet. A temporary directory is
still a real Git repository, and a disposable repository does not make Git
mutations safe. Validation must use immutable records, recording fakes, and
filesystem-only fixtures.

`api/internal/safetyadmission` provides a pure command classifier. The static
gate parses Go test sources in both `api` and `cli` and rejects direct
`os/exec` Git launches (including aliased imports and absolute Git executable
paths), known live-Git helpers, `safetyCommands` adapter constructions,
references to production `ExecGitRunner`, and `GitSnapshotter` or
`GitContinuations` constructions without an injected reader. The scenario `make test` target runs this gate before requesting the
Test Genie run. Direct invocation of `vrooli scenario test git-control-tower`
bypasses the Makefile prerequisite and is not admitted while this report is
blocked.

The exact gate command now passes across both trees. The releasedesk harness's two findings were
removed by replacing its shell-backed temporary repository with a synthetic
in-memory refs/commits/trees/index model and filesystem-only worktree bytes.
The complete `go test ./internal/releasedesk -count=1` suite passed against
that model. It retains movement, branch rewrite, unrelated-history, pinned
patch, and release-file index assertions without creating `.git` metadata or
launching Git. The gate also rejects references to releasedesk `ExecReader`
and the worktree adapter, closing indirect-adapter gaps found in the audit.

| Source | Finding | Disposition |
|---|---|---|
| `api/internal/releasedesk/harness_test.go` | Former direct `exec.Command("git", ...)` fixture and `ExecReader` reference | Resolved with the synthetic repository model; the releasedesk package suite and static gate passed. |
| `api/diff_service_test.go`, `api/proposal_connect_test.go` | Production runner references in an invalid-repository guard and an already-expired deadline test | Converted to `FakeGitRunner`; focused checks pass. |
| `api/mutation_authorization_test.go` | The opt-in benchmark previously accepted a live repository path | Replaced with a synthetic fake-backed benchmark; 100 iterations measured 15,436 ns/op for presentation status and 1,621 ns/op for authorization snapshot, with no comparable baseline. |

The test gate is intentionally conservative and does not prove that every
possible delegated subprocess is harmless; dynamic command construction,
wrappers, and non-Go setup sources need separate review. Agent Manager
bootstrap and any external Test Genie caller path still need separate review.
No baseline or comprehensive scenario suite was run.

## Safe evidence

The complete `api/internal/stagedmessages` Go package suite passed with
`GOCACHE=/tmp/gct-gocache` and `GOTMPDIR=/tmp`. Its test tree has no direct Git
subprocess helper; snapshot, continuation, selected-path queue, and committed
readback cases use injected command records and temporary filesystem bytes.
The synthetic status-pagination benchmark remains in-memory. Focused UI,
commit-attempt, candidate-security, and other safe checks are recorded in
`SAFETY-ADMISSION.md`; they do not substitute for the blocked API or
scenario-wide suite.

The `api/push_recovery_http_test.go` fixture no longer embeds
`ExecGitRunner`: it uses `FakeGitRunner` and filesystem-backed `DiskStore`
artifacts for digest, stale-state, and tamper handling. Its exact HTTP recovery
test passed. Push-safety tests were also converted to fake Git and recording
commands; focused fake-backed tests passed. The browser status fixture now uses
an in-memory status runner and injected worktree inspector; its synthetic
snapshot/mutation and direct Connect-handler seam tests passed. The release
desk Connect tests were converted to immutable Git records, a fake repository
runner, and in-process Connect transport; both authorization/write-boundary
tests passed. `TestRepositoryReadSurface` also passed against the fake index,
fake refs, and injected worktree inspector using in-process Connect transport.
Branch enrichment now receives that inspector as an explicit dependency; repo
status returns unavailable if it is missing instead of constructing a Git
adapter behind the test seam.
The proposal candidate tests now use `proposals.MemoryGit`; focused cases for
frozen capture, unrelated work, staged-state preservation, content drift, and
base movement passed. The former live-Git adapter cases for hooks, filters,
filesystem modes/symlinks, and lost acknowledgments were retired and are
tracked as uncovered until a recording command boundary is available. The
source gate passes after the releasedesk conversion. Proposal adapter
coverage and the external/delegated Test Genie execution path remain open.

`api/internal/pushsafety` passed its full package suite using injected
`Commands` and temporary artifact bytes. The API fake-push test now asserts the
explicit inspected object ID reaches the remote while the simulated source
head remains unchanged. No real repository is initialized.

## Evidence standing

No pre-change baseline is claimed. The current worktree contains concurrent
changes outside this scenario. Preserve unavailable historical evidence as
degraded. The static gate is green; admit the scenario suite only after the
remaining proposal boundary and delegated execution path are reviewed.
