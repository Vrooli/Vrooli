# Git Control Tower test safety admission

Audit date: 2026-12-10

## Decision

The API and CLI unit suites are admitted only after `make safety-admission`
passes. The gate audits Go API, CLI, and UI test sources for undeclared process
launches, real Git routes, and production adapters; its only Git executable
allowlist covers audited temporary fake-Git fixtures and a command-builder
test that does not execute Git. Real-repository benchmarks and the broad
scenario-wide Test Genie plan remain unadmitted. No real-Git test or benchmark
was run for this audit. The detailed gate report is
[`SAFETY-ADMISSION-REPORT.md`](SAFETY-ADMISSION-REPORT.md).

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
| Proposal lifecycle and Git adapter | Domain lifecycle cases use `proposals.MemoryGit`. Production proposal capture/apply previously invoked `exec.CommandContext` directly, preventing safe adapter-level checks. | Added `proposalCommandRunner` for output, combined output, bounded streaming, and interactive ref transactions. Focused tests inject `recordingProposalCommandRunner` to verify path-aware filter arguments and canonical batch framing, executable/symlink modes, portable hook copying/refusal, bounded index-lock retry, and successful plus lost-ack publication outcomes. These tests execute no Git command. They validate GCT's command protocol and state decisions; Git's actual filter drivers, hook runtime, and ref-transaction behavior remain outside safe evidence. |
| Browser status proof | The opt-in browser consumer now uses a synthetic `FakeGitRunner` status snapshot and injected worktree inspector; it no longer builds or reads a Git repository. Repository status fails closed if the inspector is not injected. | Synthetic status mutation and direct Connect-handler seam tests passed. The opt-in browser journey itself has not been run. |
| `api/push_recovery_http_test.go` | HTTP recovery previously embedded `ExecGitRunner`, coupling request-bound intent and artifact-integrity coverage to live Git bundle creation. | Replaced with `FakeGitRunner` plus isolated `DiskStore` artifacts. The fixture retains real storage routing, Connect authorization, single-use intents, digest verification, status transitions, and tamper detection without repository operations. The exact recovery HTTP test passed using the fake runner. |
| `api/diff_service_test.go`, `api/proposal_connect_test.go` | Test paths had production runner references for an invalid-repository guard and an already-expired deadline. | Converted to `FakeGitRunner`; focused tests pass without invoking Git. |
| `api/mutation_authorization_test.go` | Its opt-in benchmark accepted a live checkout and measured status commands against it. | Replaced with `BenchmarkMutationStatusSnapshotSynthetic` using `FakeGitRunner`; 100 iterations measured 15,436 ns/op for presentation status and 1,621 ns/op for authorization snapshot. This synthetic workload has no comparable baseline. |
| API benchmarks | The former scale and real-worktree benchmark files were removed. `api/repo_status_synthetic_benchmark_test.go` builds in-memory protobuf status responses and exercises page projection and continuation caching. | Admitted: benchmark code has no Git runner, filesystem fixture, or subprocess path. It measures pagination/cache cost only, not Git status discovery. |
| Production Git adapters in test sources | The gate rejects references to `ExecGitRunner`, releasedesk `ExecReader`, and the browser worktree Git adapter, as well as direct `exec.Command("git", ...)` and known live fixture helpers. | Admitted only through the gated unit route; `make safety-admission` was rerun after the current adapter changes and passed. |

The AST-backed gate parses Go tests in `api` and `cli` plus UI test sources. It
rejects undeclared process launch sites, Git implementation imports, and live
adapters; Go process calls need an exact file/function/executable allowlist.
GCT declares this gate as `unit.admission` in `.vrooli/testing.json`. Test
Genie's unit-phase runner executes that bounded argv command before calling
Unit Health, so direct `test-genie execute ... --phases unit` and
`vrooli scenario test ... --phases unit` requests use the same gate as
`make test-unit`. A failed gate is a categorized unit-phase failure and does
not call Unit Health. Fake-backed Test Genie runner tests cover ordering,
failure, cancellation, and timeout behavior. Direct run
`20261208-035437-c501db79` executed `[UNIT ADMISSION] Running ["make"
"safety-admission"]` before Unit Health and passed at L2 Complete with 72
LOW_COVERAGE warnings. No real Git operations ran. The full external Test Genie
path and non-unit phases remain unverified; `make test` remains unadmitted
because it expands into the default 29-phase suite. The earlier run
`20261208-000229-08ddff10` was aborted after scope expansion and is not test
evidence.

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
subprocess calls, and Git fixture helpers. In addition, scoped Test Genie unit
run `20261208-035437-c501db79` passed after the direct-entry admission gate;
its saved log proves the gate ran before Unit Health. This does not certify
non-unit phases or full scenario behavior. The earlier broad run was aborted
before its unit phase and is not admitted evidence.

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

The source-mirror confirmation proto retains the legacy
`acknowledge_unresolved` field for wire compatibility, but it cannot waive
unresolved dependency closure. GCT rejects confirmation and application when
the source owner reports unresolved closure obligations; explicit runtime
requirements remain visible. The approval digest binds both evidence sets, and
confirmation/apply re-read them before issuing or consuming the intent. Focused
Go and UI mirror tests plus the pure-filesystem `internal/sourceexport` suite
pass; no Git operation was invoked.

## Remaining audit

Complete the transitive audit of non-unit Test Genie setup, lifecycle, and
delegated commands before admitting the broad scenario-wide plan.

The business-health wizard is the owner path for the PRD and requirements
update. Its CLI refresh initially failed because the install lock under
`~/.vrooli/state/locks` is outside the workspace write boundary. After a
narrow filesystem escalation, the owner wizard preview was reviewed and
applied; generated contract files were not hand-edited. The apply reported a
stale business-evidence snapshot. Because the broad test suite remains
inadmissible, that warning remains degraded and was not replaced with a newer
claim.
