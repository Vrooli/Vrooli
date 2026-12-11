# Git Control Tower operating model

This document is the behavioral contract for repository change work. It makes
the intended ordering, authority, concurrency, and completion semantics
explicit. Implementations and tests must conform to these invariants; when
they disagree, repair the contract first. This is a living model, not evidence
that every behavior is currently implemented or verified.

The operator outcome is safe, low-wait repository work with durable evidence
and no lost or silently broadened selection (R1, R2, R9 in
[`RULES.md`](../../../docs/agent-system/RULES.md)). Human authority remains the
only path to repository mutation. Advisory work may run concurrently because
it consumes immutable inputs; mutations remain serialized at the repository
boundary.

## Terms and ownership

- **Repository**: configured identity and canonical worktree location.
- **Selection**: immutable repository ID, worktree identity, normalized paths,
  exact file/index versions, capture source, and digest.
- **Queue entry**: durable ordered selection with its own lifecycle and
  optimistic queue revision. A path has at most one active queue owner.
- **Advisory job**: idempotent computation over a frozen selection. It may
  suggest text or evidence; it never writes to Git.
- **Commit attempt**: human-authorized mutation using a message and exact
  selection; successful Git completion is distinct from queue retirement.
- **External collaboration**: provider-neutral PR/release/review evidence and
  editable drafts. Provider authentication and publication belong elsewhere.

SQLite owns durable queue/job intent and outcomes. Git owns worktree/index and
commit truth. The provider owns external collaboration truth. A timeout or
lost response is uncertainty, never proof of failure or success. Reconcile by
durable operation identity and authoritative owner before retrying.

## State machines

### Selection queue

The durable queue is ordered per repository. Enqueue captures immutable bytes
and reserves path ownership atomically. Capturing the next selection must not
wait for inference on the head. Suggestions can execute concurrently for
independent frozen selections; queue order controls which selection may be
staged for the next commit, not which advisory job may compute.

```mermaid
stateDiagram-v2
  [*] --> awaiting_unstage: capture current staged selection
  [*] --> queued: capture already-unstaged selection
  awaiting_unstage --> queued: exact unstage confirmed
  awaiting_unstage --> failed: unstage failed with known outcome
  awaiting_unstage --> stale: captured versions changed
  queued --> staged: exact versions staged
  queued --> failed: advisory failed (selection retained)
  queued --> stale: exact versions no longer available
  queued --> awaiting_unstage: selection source changes to staged capture
  queued --> commit_pending: exact versions already staged and head reserved
  queued --> removed: explicit operator removal
  staged --> commit_pending: head reserved after exact index check
  staged --> queued: explicitly unstaged
  staged --> failed: advisory failed (selection retained)
  staged --> stale: index no longer matches
  staged --> removed: explicit operator removal
  failed --> queued: explicit retry, same immutable input
  failed --> removed: explicit operator removal
  stale --> queued: operator recaptures current versions
  stale --> removed: explicit operator removal
  commit_pending --> committed: commit verified to contain exact selection
  commit_pending --> staged: commit refused before mutation
  commit_pending --> queued: reservation released before mutation
  commit_pending --> stale: commit completed but exact selection absent
  awaiting_unstage --> removed: explicit operator removal
  committed --> [*]
  removed --> [*]
```

Transitions are compare-and-swap operations against queue revision and expected
head identity. A transition must validate the immutable digest, path manifest,
and relevant Git index/worktree state immediately before acting. `commit_pending`
is a short-lived reservation, never a claim that a commit occurred. A queue
head can be retired as committed only after Git reports the resulting commit
hash and tree and the tree equals the frozen candidate index tree. This
postcondition catches hook or external-writer changes between candidate capture
and the commit result. Any ambiguous identity read or tree mismatch remains
outcome-unknown and blocks duplicate commit attempts until reconciled.

When a reserved queue head is committed, its private candidate contains exactly
the frozen head path manifest. Additional shared-index paths are admitted only
when they belong to complete, disjoint, immutable later queue selections and
still match their captured bytes. Those paths remain staged after the head
commit. Unowned, partial, overlapping, or drifted paths are rejected. A manual
commit with no overlapping queued selection uses its exact staged path set.

The source currently defines persisted states and transition edges in
`api/internal/reviewjobs/worktree_queue.go`; service admission and snapshot
checks live in `api/internal/stagedmessages/worktree_queue.go`. The graph above
is the intended contract. Any mismatch is a defect to resolve, not a reason to
silently weaken the model.

### Isolated-index commit protocol

The production commit path snapshots the selected stage-0 entries under the
repository mutation lock, builds a private index from the captured HEAD plus
the exact selected paths, and runs candidate security, precommit, tree capture,
and commit against that private index. The configured hook receives the same
`GIT_INDEX_FILE`. GCT releases the repository lock during candidate checks so
later queue selections can be staged. Immediately before mutation it reacquires
the lock, verifies HEAD is unchanged, and reruns queue admission against the
shared index. The lock remains held through Git mutation and shared-index
reconciliation.

After Git reports a commit whose tree equals the checked candidate tree, GCT
compares the selected shared-index entries with the original snapshot. It then
reconciles only those selected paths to the committed private-index entries;
unrelated staged tail paths are preserved. If a selected shared-index entry
drifted or reconciliation fails, the attempt is recorded as outcome-unknown and
must not be retried as a new commit. Private index snapshots preserve the source
index bytes for full snapshots; path-scoped indexes are rebuilt from HEAD and
selected stage entries, including deletion entries.

This path has pure index-format and fake-backed mutation-fence tests, plus
source-audited safety admission. It has not been exercised through an admitted
production-command integration fixture. Remaining work includes automated
crash reconciliation after commit success but before attempt/queue settlement,
explicit queue conflict recovery, and characterization of amend, linked
worktrees, split-index repositories, hooks, and external Git writers. Until
those cases are covered, the current model is implemented with explicit
recovery debt, not certified as gap-free.

### Advisory job

```mermaid
stateDiagram-v2
  [*] --> queued
  queued --> dispatching
  dispatching --> running
  dispatching --> queued: confirmed not dispatched, retryable
  dispatching --> unknown: dispatch outcome ambiguous
  running --> succeeded
  running --> failed
  running --> cancelling
  cancelling --> cancelled
  cancelling --> succeeded: completion won race
  cancelling --> failed
  unknown --> running: owner confirms execution
  unknown --> queued: owner confirms no execution
  unknown --> failed: reconciliation deadline with explicit reason
  succeeded --> [*]
  failed --> [*]
  cancelled --> [*]
```

Every job is keyed by operation + repository + immutable selection digest +
request key. Retries reuse that identity. Results cite the input digest,
evidence versions, model/provider and prompt/policy versions, token and latency
measurements where available, and explicit missing-input/error categories.
Regeneration never overwrites operator-edited text.

### Commit attempt

```mermaid
stateDiagram-v2
  [*] --> draft
  draft --> refused: invalid request or no candidate
  draft --> authorized: fresh human intent consumed
  authorized --> refused: repo, identity, queue, or policy changed
  authorized --> checking: exact candidate captured
  checking --> refused: candidate scan or precommit did not pass
  checking --> ready: all required checks passed or explicit one-shot override
  ready --> commit_running: durable attempt recorded
  commit_running --> committed: Git hash and tree verified; attempt settled
  commit_running --> outcome_unknown: command error or lost identity
  commit_running --> outcome_unknown: tree mismatch
  commit_running --> outcome_unknown: durable settlement failed
  outcome_unknown --> committed: later authoritative reconciliation proves exact tree
  outcome_unknown --> refused: operator resolves as no commit
  outcome_unknown --> conflict: history cannot distinguish or tree differs
  refused --> [*]
  committed --> [*]
  conflict --> [*]
```

Authorization binds principal, repository, exact selected paths and versions,
message digest, intent expiry, and one-time nonce. Preconditions include current
repository identity, clean conflict state, exact index contents, queue-head
reservation when applicable, and all configured hooks. Candidate security and
precommit receipts bind to the exact index tree; a changed tree after either
check is refused before Git mutation. The commit attempt is recorded before Git
mutation. Success requires the returned commit tree to equal the frozen
candidate tree and the durable attempt row to settle as committed.
A check failure is categorized and retained; a skipped, timed-out, or unknown
check is never recorded as passing. `outcome_unknown` blocks retries until
authoritative reconciliation, and no queue head is retired from transport
success alone.

### Pull request and release operation

PR/release drafting jobs are immutable-input advisory jobs. Human edits are
preserved as a separate draft revision. External actuation uses provider-owned
identity and an operation idempotency key:

```mermaid
stateDiagram-v2
  [*] --> draft
  draft --> review_ready: evidence and required fields complete
  draft --> unavailable: required provider or evidence missing
  review_ready --> authorized: human reviews exact payload and confirms
  authorized --> submitting
  submitting --> published: provider returns stable object identity
  submitting --> unknown: response lost or timeout after dispatch
  unknown --> published: provider lookup proves exact operation
  unknown --> review_ready: provider proves no operation was created
  unknown --> conflict: provider object differs or identity is ambiguous
  published --> updated_draft: explicit new revision
  unavailable --> draft: dependency becomes available; inputs rechecked
  conflict --> [*]
```

The provider, not GCT, is authoritative for publication state. A request timeout
does not authorize a duplicate create. Reconciliation must look up the same
idempotency key and payload digest before retry; unknown or conflicting provider
responses remain explicit. Agent-authored drafts never carry publication
authority.

### Scenario source mirror

The mirror is a source materialization, separate from PR/release drafting and
publication. The operator selected a one-way scenario mirror into a chosen
local repository, applied only after exact preview and explicit confirmation.
Ownership is split at the clean seam: `scenario-to-repository` owns Scenario
Dependency Analyzer closure, publishability policy, deterministic artifact,
and exact verification; GCT owns target repository selection, target conflict
review, human intent, local file application, durable operation state, and
destination read-back. The Vrooli monorepo remains canonical. A mirror is not
Git history transfer, ongoing synchronization, or external publication. It
never fetches, checks out, merges, commits, pushes, tags, or publishes.

The mirror operation binds source repository and scenario, source/closure/
recipe/policy/artifact digests, unresolved obligations, runtime requirements,
target repository/worktree identity, destination prefix, path mapping, exact
target preimage, one-time human intent, and read-back receipt. When obligations
are unresolved, the confirmation RPC requires their explicit acknowledgement;
the server rechecks obligations and runtime requirements before issuing or
consuming the intent. Its state machine is:

```mermaid
stateDiagram-v2
  [*] --> source_selected
  source_selected --> closure_ready: closure resolved
  closure_ready --> artifact_ready: policy passed and deterministic artifact assembled
  artifact_ready --> verified: exact artifact verification passed
  verified --> target_selected: destination repo and prefix selected
  target_selected --> plan_ready: target snapshot and path map captured
  plan_ready --> refused: policy refusal or destination conflict
  plan_ready --> stale: source, artifact, target, or prefix changed
  plan_ready --> authorized: human reviews exact diff and acknowledges obligations when present
  authorized --> applying
  applying --> applied: writes and read-back match exact manifest
  applying --> unknown: response lost or partial outcome cannot be proven
  unknown --> applied: read-back proves exact target state
  unknown --> conflict: read-back finds divergent target state
  applying --> failed: no write occurred and failure is known
  applied --> drifted: destination later differs from receipt
  applied --> plan_ready: explicit refresh creates a new plan
  refused --> [*]
  stale --> [*]
  conflict --> [*]
  failed --> [*]
  drifted --> [*]
```

No file write may begin until the human intent is consumed against the exact
target revision and diff. Plan identity includes the immutable source tuple,
review obligations/runtime requirements, and destination preimage; any change
invalidates it. Existing unrelated or modified files are preserved and shown
as conflicts. An uncertain or partial
apply is reconciled by operation ID and content read-back before retry; identical
replay is idempotent. Updating an earlier mirror must first compare its recorded
manifest with current target bytes and require review of every changed or
removed path. Arbitrary resource targets remain unsupported until their owner
provides a closure contract. No source-ramp `archive_path` is opened directly by
GCT; artifact bytes cross an explicit bounded owner API.

## Concurrency and responsiveness

1. Capture and persist the next selection before starting slow inference.
2. Freeze each selection; later filesystem edits cannot change a queued job's
   input. Detect edits as stale and ask for recapture.
3. Run independent advisory work concurrently under bounded per-repository
   and global limits. A slow provider must not block capture, reads, or work on
   another selection.
4. Serialize mutations to the shared Git index per worktree. Never release
   this protection during a commit unless the committing index is isolated and
   concurrent index changes can be reconciled without losing operator work.
   The current implementation holds `repoLock` from commit admission through
   precommit and Git commit, so next-selection capture and advisory work can
   overlap but next-selection staging cannot. The requested fully pipelined
   experience requires a separately designed index-isolation protocol; simply
   shortening this lock is unsafe.
5. Return a durable handle promptly. UI waits attach to that handle; polling,
   transport disconnect, or caller cancellation does not cancel server-owned
   work unless cancellation is explicitly requested.
6. Cache only by complete immutable input identity plus policy/model version.
   Reuse is visible, freshness is measurable, and invalidation follows changed
   evidence. No hidden time-only cache may serve stale repository facts.
7. Bound queues, evidence size, subprocess time, provider concurrency, retries,
   and retention. Saturation is an explicit state with a recovery action.

## Errors, signals, and performance

Errors have stable categories: invalid input, authority denied, stale
selection, queue conflict, repository unavailable, Git conflict, hook failed,
hook skipped/unknown, provider unavailable, provider refused, dispatch
ambiguous, cancellation, timeout, storage failure, and internal defect. Each
record carries operation/job/selection identity, stage, retryability, owner,
and safe diagnostic context. Credentials and secret-bearing environment are
never recorded. Unknown errors remain `unknown`, not success or generic retry.

Measure end-to-end and stage latency separately: capture, queue residence,
dispatch, provider execution, evidence reads, UI wait, precommit, Git mutation,
and reconciliation. Track p50/p95/p99, queue depth/age, cache hit/freshness,
tokens/cost when known, retry and ambiguous-outcome rates, and missing-sensor
coverage. Targets must be declared before optimization; synthetic fixtures do
not establish production improvement. Preserve sparse and unavailable
observations rather than reporting zero (R2, R6, R10).

### Current measurement evidence

The existing durable advisory signals are useful but incomplete for end-to-end
optimization:

| Area | Persisted signals found in the current implementation | Remaining evidence gap |
| --- | --- | --- |
| Staged-message jobs | `ErrorCode`, retryability, execution-start certainty, known token/charge values, duplicate retries, stuck dispatch/reconciliation counts, terminal count and total terminal duration | No p50/p95/p99 or separate admission, queue residence, provider, evidence-read, UI-wait, and reconciliation durations in the aggregate |
| Release Desk | Per-job error code, retryability, known charge/tokens, provider execution milliseconds and total duration | Queue residence and stage-specific duration distributions are not exposed as an aggregate |
| Commit attempts | Intent, repository, base HEAD, candidate tree, message digest, amend flag, outcome state, hash, stable `error_code`, `failure_stage`, safe summary, and `mutation_ms` | `mutation_ms` covers the Git mutation and result read-back after the durable attempt begins; it excludes precommit and UI wait. A process-crash `running` row still has no automatic reconciliation receipt |

These are source-level observations, not a measured production baseline. The
commit attempt telemetry identifies broad mutation failures and measures the
Git mutation/read-back interval, but it does not identify where time was spent
within that interval. Performance targets and a representative, privacy-safe observation
corpus remain prerequisites for claiming latency or token-cost improvement.

## Verification contract

All validation for this work uses recording fakes, in-memory stores, and
filesystem-only temporary fixtures. It must not invoke the Git executable or
stage, commit, push, fetch, checkout, merge, tag, publish, or otherwise mutate
a repository or external host. Required
proof includes transition-table coverage, concurrent enqueue/path ownership,
revision races, idempotent retry, stale snapshot rejection, commit ambiguity
reconciliation, per-worktree mutation serialization, cancellation/timeout
truthfulness, and independent performance observations. A green unit test does
not prove production queue latency, provider freshness, or mirror correctness.

## Current formalization gaps

This contract does not yet claim implementation completeness. Audit each clause
against code and safe evidence, then close discrepancies. In particular,
confirm that the queue graph and service validation agree; concurrent advisory
work is actually bounded and independent; commit outcome ambiguity is
recoverable; error categories and timing signals cover every stage; provider
and AI freshness/cost are measurable; and the scenario-mirror PRD, requirements,
and operator plan/confirm/apply/recovery flow remain aligned. Record each
finding with owning file, failure case, repair, and safe verification evidence.
Delete duplicate or obsolete prose when this becomes the single behavioral
source (R7, R8).

## Source-backed discrepancy register

| Contract area | Current code evidence | Current standing | Required closure |
|---|---|---|---|
| Queue transition graph | `api/internal/reviewjobs/worktree_queue.go` defines eight persisted states and a transition bitmap; `worktree_queue_test.go` asserts the allowed edge set. This session ran the full `internal/reviewjobs` package and a focused exact-path admission test. | The exercised tests use isolated stores and do not launch Git. The complete transition table and UI recovery behavior were not re-audited end to end. | Compare every edge with operator/UI actions, payload invariants, and recovery paths; retain safe fixtures and add missing coverage only after the full test call graph is checked for real Git. |
| Commit uncertainty | `api/commit_service.go` captures the candidate tree before mutation and requires the commit result tree to equal it. `api/git_runner_core.go` reads hash and tree together after commit. `api/commit_attempt_store.go` persists intent, repository, base HEAD, candidate tree, message digest, amend flag, running/committed/unknown state, stable failure category/stage, safe summary, and mutation duration. `RepoService.GetCommitAttempt` exposes repository-scoped status and safe telemetry; the UI shows that feedback after a lost response and retires the queued head only when the durable state is committed. | Candidate tree integrity and telemetry persistence have focused fake-runner evidence. Running/unknown attempts still require explicit operator history review; automatic post-restart HEAD/tree reconciliation is not implemented. | Reconcile unresolved attempts against authoritative Git history and queue settlement before allowing retry. Keep human intent one-shot. |
| Commit serialization and queue pipelining | `createCommitConnect` holds `repoLock` across admission checks, precommit, and Git commit. Staging and queue state transitions use that same lock; selection capture/job admission do not. | Safe against in-process GCT index mutation during commit, but staging the next selection waits for precommit/commit. External Git writers and restart behavior are not covered by this lock. | Design isolated-index commit and post-commit index reconciliation before allowing next staging to overlap. Preserve staged/unstaged versions and conflict explicitly on concurrent external edits. Document writer boundary and test with fake Git runners. |
| Source export / destination repository | The operator selected a one-way scenario mirror into a chosen local repository after exact preview and explicit confirmation. Source-ramp owns dependency closure, policy, deterministic artifact, and verification; GCT owns target selection, human authorization, local file writes, and read-back. | GCT now consumes the bounded verified-export stream, checks framing, digest, archive manifest, and extracted file set, then persists a target-bound plan and human intent. Apply writes only missing files without replacement and verifies exact read-back; interrupted operations reconcile by destination inspection. The UI lists the exact plan and target before confirmation and restores the durable operation handle after reload. Focused fake and temporary-directory tests cover API and filesystem boundaries. Source-ramp supports scenarios, not arbitrary resources. The business-health owner workflow has updated the PRD and requirements; apply reported stale business evidence (`business_evidence_stale`). Broad suites remain blocked by real-Git fixtures, so no fresh contract-validation claim is made. | Retain no-Git validation admission and add a fresh business-evidence receipt only after producer-owned safe validation is available. Keep the monorepo canonical and do not mutate Git history. Resource targets require their own closure contract. |
| Measurement | Review job rows persist known/unknown token and charge receipts; staged-message metrics and release job state exist. | Partial measurements, not a complete stage-latency, queue-age, cache-freshness, or user-visible wait model. | Inventory producers and consumers; add missing measurements only where an owner can collect them truthfully and cheaply. |

This register is an audit result, not evidence that the rows are closed.
Source inspection and test names are not execution evidence.
