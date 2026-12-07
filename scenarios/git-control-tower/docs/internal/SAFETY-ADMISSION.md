# Git Control Tower test safety admission

Audit date: 2026-12-07

## Decision

The full Git Control Tower API suite and its real-repository benchmarks are not
admitted for agent execution. Source inspection found tests that launch the
installed `git` executable, including operations against the current checkout.
No real-Git test or benchmark was run for this audit. Focused checks are admitted
only after their exact test call graph is verified to use recording fakes,
in-memory stores, or filesystem-only fixtures.

## Findings

| Surface | Observed effect | Admission |
| --- | --- | --- |
| `api/candidate_security_gate_test.go` | The prior opt-in live integration test resolved the current repository root, then called `git worktree add --detach` and `git worktree remove --force`; it also invoked `cat-file`, `config`, `rev-parse`, `diff`, `add`, and `commit`. | Removed during this audit without running it. The file retains fake-runner security and commit-gate coverage. |
| `api/git_runner_index_test.go` | The prior opt-in probe read the selected host repository index; a second test initialized a temporary repository and staged content with real Git. | Both probes removed without running them. Pure byte/index parser tests remain. |
| `api/precommit_candidate_test.go` | The prior `TestCandidateReceiptQualifiesRealTemporaryGitCommit` initialized a temporary repository, installed and invoked a shell hook, staged files, and committed. | Removed without running it. Durable receipt behavior remains covered by fake Git and recording command-runner tests. |
| `api/candidate_security_fixture_test.go` | The prior test initialized repositories and a linked worktree to check lease and common-directory containment. | Converted to filesystem-only metadata directories and a fake `GitRunner`; the exact test passed without Git subprocesses. |
| `api/repo_status_paging_test.go` | The prior page-cache tests created real repositories even though the cache consumes immutable status responses. | Converted to synthetic status responses; exact pagination, cursor, eviction, capacity, and concurrency tests passed without a repository. Browser fixture helpers now live in the still-blocked browser test file. |
| `api/internal/stagedmessages/continuation_test.go` | The immutable-blob evidence test previously initialized a repository, wrote objects, and changed the index. | Converted to in-memory blob objects and passed with the pure-Go patch renderer; no Git command or index exists in this test. |
| `api/internal/stagedmessages/continuation_candidates_test.go` | The related-series history test previously created and committed a temporary Git history. | Converted to an injected `GitCommandReader` with captured `git log` output; continuation ranking and trailer assertions run without Git. |
| `api/internal/stagedmessages` test package | Its shared `fixtureGit` helper previously initialized repositories and performed add/commit/reset operations for snapshot, continuation, and queue-service tests. | Removed after converting those cases to injected read-only command records and explicit filesystem bytes. A source scan found no Git subprocess helper or un-injected command reader in package tests; the complete package suite passed. |
| `api/staged_message_connect_test.go` | Two typed Connect tests previously initialized a temporary Git repository, wrote objects, and changed the index to verify 4,096-entry transport, omitted-tail drift, and immutable staged content. | Converted to a mutable in-memory `GitCommandReader` and an in-process Connect client. Both exact tests pass without Git or a listening socket. |
| API integration fixtures | The releasedesk internal harness previously launched Git and held a production `ExecReader`. | Replaced it with a synthetic in-memory Git reader for refs, commits, trees, blobs, and index state plus filesystem-only worktree bytes. `go test ./internal/releasedesk -count=1` and the exact API safety gate passed; the fixture creates no `.git` directory. Remaining API integration tests still require the full external/delegated execution-path audit before broad admission. |
| Proposal lifecycle fixture | The former `api/proposal_candidate_test.go` suite initialized repositories, installed hooks, and exercised the production adapter. | Replaced with `proposals.MemoryGit` tests for frozen capture, unrelated work preservation, staged-state preservation, content drift, and base movement. Focused tests passed. Adapter-specific hook rewriting, canonical clean filters, file modes/symlinks, and lost command acknowledgments remain uncovered until the proposal Git command boundary is injectable. |
| Browser status proof | The opt-in browser consumer now uses a synthetic `FakeGitRunner` status snapshot and injected worktree inspector; it no longer builds or reads a Git repository. Repository status fails closed if the inspector is not injected. | Synthetic status mutation and direct Connect-handler seam tests passed. The opt-in browser journey itself has not been run. |
| `api/push_recovery_http_test.go` | HTTP recovery previously embedded `ExecGitRunner`, coupling request-bound intent and artifact-integrity coverage to live Git bundle creation. | Replaced with `FakeGitRunner` plus isolated `DiskStore` artifacts. The fixture retains real storage routing, Connect authorization, single-use intents, digest verification, status transitions, and tamper detection without repository operations. The exact recovery HTTP test passed using the fake runner. |
| `api/diff_service_test.go`, `api/proposal_connect_test.go` | Test paths had production runner references for an invalid-repository guard and an already-expired deadline. | Converted to `FakeGitRunner`; focused tests pass without invoking Git. |
| `api/mutation_authorization_test.go` | Its opt-in benchmark accepted a live checkout and measured status commands against it. | Replaced with `BenchmarkMutationStatusSnapshotSynthetic` using `FakeGitRunner`; 100 iterations measured 15,436 ns/op for presentation status and 1,621 ns/op for authorization snapshot. This synthetic workload has no comparable baseline. |
| API benchmarks | The former scale and real-worktree benchmark files were removed. `api/repo_status_synthetic_benchmark_test.go` builds in-memory protobuf status responses and exercises page projection and continuation caching. | Admitted: benchmark code has no Git runner, filesystem fixture, or subprocess path. It measures pagination/cache cost only, not Git status discovery. |
| Production Git adapters in test sources | The gate rejects references to `ExecGitRunner`, releasedesk `ExecReader`, and the browser worktree Git adapter, as well as direct `exec.Command("git", ...)` and known live fixture helpers. | Not admitted by package-wide test commands until each remaining call site is replaced by an injected fake. |

The API and CLI Go test gate is AST-backed and fails closed on unresolved test sources. It checks direct `os/exec` Git launches, including aliased `os/exec` imports and absolute Git executable paths, plus known live-Git helpers and production adapter references. The
scenario `make test` target runs it before Test Genie; direct Test Genie
invocation bypasses that local prerequisite and remains unadmitted. The source
audit does not prove that every delegated lifecycle or external entrypoint is
closed, so the full-suite path remains unverified.

## Safe evidence in this change

The commit-attempt, candidate-security, precommit-receipt, staged-candidate
parser, status-pagination, staged-message snapshot, worktree-capture,
continuation candidate, and immutable-evidence checks use
`FakeGitRunner`, in-memory SQLite, recording command runners, synthetic API
responses, an injected snapshot command reader, or pure parsers. The staged-message
patch renderer uses GCT's line alignment and makes no Git subprocess call. The
staged-message continuation tests and renderer property cases passed with fake
blob reads. Every test in `snapshot_test.go` passed as one exact test group;
the literal-path, index-to-worktree binding, injected-clock, unmerged-index,
large-manifest, raw-content-budget, representative-detail packing, and
staged-index drift cases used injected Git reads and temporary filesystem bytes.
The complete `go test ./internal/stagedmessages -count=1` run passed. The two
staged-message Connect transport cases also passed with an in-process
RoundTripper, covering 4,096 entries, omitted-tail drift, and staged-content
immutability. The focused
run completed with `go test ./internal/stagedmessages -run
'^(TestSnapshot.*|TestWorktree.*|TestGitSnapshotter.*|TestPartialStaging.*|TestOmittedContent.*|TestLargeManifest.*|TestRepresentative.*)$' -count=1`;
the first attempt could not create Go's default work directory under the
read-only home cache, so the passing run used `GOCACHE=/tmp/gct-gocache`
and `GOTMPDIR=/tmp`. A 240-line synthetic patch benchmark measured 235,350 ns/op,
428,564 B/op, and 52 allocations over 100 iterations; this is a current
workload measurement without a comparable baseline. The synthetic mutation
status benchmark also passed for 100 iterations. The commit-recovery UI
checks use mocked API responses. TypeScript, lint,
generated-protobuf verification, and whitespace checks did not invoke Git
repository writers. The synthetic page/cache benchmark passed for 4,096,
16,384, and 32,768 in-memory entries; its source was checked for Git runners,
subprocess calls, and Git fixture helpers. No scenario-wide Test Genie run or
broad Go package test was started.

Source export and mirror checks use filesystem fixtures and an in-memory source
reader. `internal/sourceexport` passed its package suite; the exact source
distribution, archive verification, snapshot cleanup, mirror-store, and approval
binding tests passed. `TestSourceMirrorConnectWritesOnlyAfterBoundHumanConfirmation`
passed with a verified archive fixture and temporary destination: preview and
confirmation left it untouched, agent confirmation was refused, a changed
dependency-closure digest invalidated confirmation, and the confirmed apply
produced an exact read-back receipt. The mirror UI suite passed after its
eligibility rule was aligned with the server's `passed` status. None of these
checks launches Git.

The source-mirror confirmation proto now carries `acknowledge_unresolved`.
Server confirmation requires it when obligations exist, the approval digest
binds unresolved/runtime evidence, and both confirmation and apply re-read that
evidence before issuing or consuming the intent. Scoped proto generation and
`verify-committed-gen` passed. Focused Go and UI mirror tests passed; no Git
operation was invoked.

## Required closure

1. Add an injectable proposal Git command boundary and restore adapter-level
   coverage for hooks, filters, file modes, symlinks, and lost acknowledgments
   with recording fakes.
2. Audit the full transitive suite setup, lifecycle, and delegated-run path.
3. Add a safety gate that rejects prohibited writer calls before running the
   admitted Test Genie suite.
4. Re-run the exact fake-based safety gate and preserve unavailable pre-change
   evidence as degraded rather than passing.

The business-health wizard is the owner path for the PRD and requirements
update. Its CLI refresh initially failed because the install lock under
`~/.vrooli/state/locks` is outside the workspace write boundary. After a
narrow filesystem escalation, the owner wizard preview was reviewed and
applied; generated contract files were not hand-edited. The apply reported a
stale business-evidence snapshot. Because the broad test suite remains
inadmissible, that warning remains degraded and was not replaced with a newer
claim.
