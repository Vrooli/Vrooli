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
dispatched for staging and become the next commit head, not which advisory job
may compute.

The authoritative state/event edges live in the Level 5 contracts for
[queue staging](../api/internal/reviewjobs/worktreeflow/flow/flow.json),
[commit reservation](../api/internal/reviewjobs/commitflow/flow/flow.json), and
[already-staged handoff](../api/internal/reviewjobs/unstageflow/flow/flow.json).
The production `CanTransitionTo` guard delegates to their generated transition
tables; `make temporal-models` checks the models and replay artifacts.
The bounded product contract
[queue admission and commit concurrency](../api/internal/reviewjobs/concurrencyflow/flow/flow.json)
checks that a tail's suggestion admission and durable job can advance while the
current head reserves and retires. A SQLite-only owner replay compares every
declared state value and effect count with the persisted queue and job rows.

Transitions are compare-and-swap operations against queue revision and expected
head identity. That check serializes mutations for a repository while allowing
the target selection to be a disjoint tail entry when recording its staging
state. Only the current head may enter `commit_pending`. Attaching or retrying
an advisory job must preserve a selection's `staged` state; job admission does
not undo the Git index operation. A transition must validate the immutable
digest, path manifest, and relevant Git index/worktree state immediately before
acting. `commit_pending`
is a short-lived reservation, never a claim that a commit occurred. A queue
head can be retired as committed only after Git reports the resulting commit
hash and tree and the tree equals the frozen candidate index tree. This
postcondition catches hook or external-writer changes between candidate capture
and the commit result. Any ambiguous identity read or tree mismatch remains
outcome-unknown and blocks duplicate commit attempts until reconciled.

An unspecified or future queue-state value is not an alias for `queued`. The UI
must preserve it as unavailable, refuse stage/suggestion/commit actions for
that entry, and leave it untouched during index reconciliation. Recovery is an
explicit reconnect or removal; the client must not invent a transition for a
state it does not understand.

When the operator queues work-ahead while the main composer owns a staged
suggestion, GCT first captures that exact staged selection as the durable queue
head. The capture preserves the index and uses the main composer for its
message; it does not start a duplicate suggestion job. The head is prepended
before saved tails in one queue transaction. Only after that head is visible
may the dispatcher stage disjoint tails. This lets staging and tail suggestions
overlap the current review while the private commit candidate remains bound to
the active head. A queue with an unresolved `commit_pending` entry cannot be
reordered. The active head is retired only after the exact commit is confirmed;
then the next staged tail becomes the next commit candidate.

While a staged suggestion owns the current selection, new stage requests remain
guarded through queued, dispatching, running, awaiting-input, cancelling, and
provider-waiting job states, as well as while a completed suggestion is ready.
An unrecognized job state also preserves the selection until its lifecycle is
understood. The operator can queue a disjoint group without invalidating the
saved suggestion. Known failed, cancelled, and stale jobs are no longer holds.

When a completed suggestion detects files staged after its immutable selection,
the **Queue extras** action first anchors the suggestion's exact paths as the
durable head, then captures and unstages only the extra paths. After the unstage
and queue finalization are confirmed, the dispatcher resumes tail staging.
This preserves the suggestion's commit boundary while letting the operator
continue reviewing other files. A failed unstage leaves the follow-up entry in
`awaiting_unstage` for explicit recovery; it does not dispatch that entry.

When a reserved queue head is committed, its private candidate contains exactly
the frozen head path manifest. Additional shared-index paths are admitted only
when they belong to complete, disjoint, immutable later queue selections and
still match their captured bytes. Those paths remain staged after the head
commit. Unowned, partial, overlapping, or drifted paths are rejected. A manual
commit with no overlapping queued selection uses its exact staged path set.

When the head is staged, queueing another independent selection immediately
dispatches that selection for staging. After each successful, durable stage
confirmation, the dispatcher selects the next queued disjoint group and repeats
until no eligible group remains. It does not wait for the head's provider
admission or advisory work. The tail must have a complete frozen snapshot and
disjoint path ownership. The current commit still uses only the head manifest;
complete tails may remain staged in the shared index while that commit is
reviewed. The private commit candidate excludes those tails, which become
eligible heads in queue order after earlier commits are confirmed. Each tail's
suggestion can be started or reviewed independently from its queue card. Git
index writes remain serialized per repository. This is a functional queue
behavior, not a latency or provider-concurrency claim. Regressions cover
staged-state preservation when starting/retrying a job, automatic draining of
multiple tail groups while a suggestion is pending, and rebase of suggestion
admission over unrelated queue revisions. Queue capture tries the repository
browser lock without waiting. If a stage dispatch owns it, GCT appends a distinct
immutable selection and does not extend the selection whose stage manifest is
in flight. Server-side queue transactions still enforce path ownership. The
active dispatcher releases the lock after each confirmed stage and drains the
appended group. This keeps index writes serialized while allowing the operator
to save work during a slow stage. Same-key request replay reconnects to the
existing job; changed target ownership and tail commit reservation are
rejected. Fake-backed hook coverage proves append-only capture when the lock is
unavailable; live cross-tab and measured user-wait evidence remain open.

With an empty queue, the combined **Queue + Quick** action first confirms the
immutable selection, then starts serialized stage dispatch before it awaits
Quick job admission. A queue-only action still leaves AI work unstarted. This
keeps the first index write independent of Agent Manager admission latency.

Commit retirement and first staging of the next head are separate effects, so
the queue row alone cannot prove that the second effect ran before a browser or
process restart. The queue store commits a `stage_dispatch_entry_id` with head
retirement when the next active entry is queued. On hydration, the UI resumes
staging only when that marker still names the exact first queued entry. The
marker is cleared transactionally after that entry is staged, fails, becomes
stale, or is removed. A failed stage remains visible for explicit retry; an
unstaged former head without this marker is never inferred to be a post-commit
handoff.

The source currently defines persisted states and transition edges in
`api/internal/reviewjobs/worktree_queue.go`; service admission and snapshot
checks live in `api/internal/stagedmessages/worktree_queue.go`. The graph above
is the intended contract. Any mismatch is a defect to resolve, not a reason to
silently weaken the model.

### Isolated-index commit protocol

Staging, queue capture, and candidate capture use the same repository-relative
path validation. Stage and unstage pass names literally to Git and retain the
selected index even when retrying a deletion beneath a symbolic link.

The production commit path snapshots the selected stage-0 entries under the
repository mutation lock, builds a private index from the captured HEAD plus
the exact selected paths, and runs candidate security, precommit, tree capture,
and commit against that private index. The configured hook receives the same
`GIT_INDEX_FILE`. A queued commit preview reads the selected index entries in
one manifest query and binds the queue entry ID, snapshot digest, and file list
into the authorization subject. Its review shows those selected paths.
GCT releases the repository lock during candidate checks so
later queue selections can be staged. Immediately before mutation it reacquires
the lock, verifies HEAD is unchanged, and checks that the reserved queue entry,
snapshot digest, and selected paths still match the original admission. The
server also rechecks the shared index. A new reservation with identical file
bytes requires a fresh review. Complete disjoint tail selections can still
become staged during checks. The lock remains held through Git mutation and
shared-index reconciliation.

After Git reports a commit whose tree equals the checked candidate tree, GCT
holds Git's index lock while comparing the selected entries and applying
their reconciliation in a private copy. It publishes that copy through the
lock file, preserving unrelated staged tail paths. If a selected shared-index entry
drifted or reconciliation fails, the attempt is recorded as outcome-unknown and
must not be retried as a new commit. Private index snapshots preserve the source
index bytes for full snapshots; path-scoped indexes are rebuilt from HEAD and
selected stage entries, including deletion entries.

Once the server confirms and durably settles the commit, it retires the exact
queue head and records the next staging dispatch in the same queue transaction.
The commit attempt stores the queue binding before mutation. On restart,
the server revisits committed attempts whose queue binding is still pending.
It acknowledges the binding after queue retirement, so an interruption before
acknowledgment can safely replay the completion. Running and outcome-unknown
attempts remain reserved for recovery. The browser resumes staging from the
dispatch marker.

The commit-attempt lifecycle contract at
[commitattempt/flow/flow.json](../api/internal/commitattempt/flow/flow.json)
defines `running → committed|failed|unknown`, rejects other settlements, and
keeps exact terminal replays idempotent. `SQLiteCommitAttemptStore.Settle`
delegates outcome transitions to the generated guard; SQLite tests cover the
persisted terminal receipt and conflicting replay without invoking Git.

After an authorized stage succeeds, the server rechecks complete queue
selections covered by that operation and records whether their saved versions
match the index. Partial selections keep their queue state. The browser reads
the resulting state and can recover older or unconfirmed transitions.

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

The current release desk implements only the advisory drafting portion of
this lifecycle. Its immutable job retains the exact Agent Manager execution
handle. If a status read fails, the job remains active and attached, records
`execution_status_unavailable`, and retries observation of that same handle;
successful observation clears the transient error. It never starts a second
execution to recover a read outage. Provider publication, authorization, and
reconciliation remain a separate future operation. A typed not-found receipt
marks the job stale; authentication or permission failure stays attached and
requests restored access. The draft UI retains the failure beside an older
usable draft, including its stable code and recovery classification.

### Scenario source mirror

The mirror is a source materialization, separate from PR/release drafting and
publication. The operator selects a one-way typed source-target mirror into a
chosen local repository, applied only after exact preview and explicit
confirmation.
Ownership is split at the clean seam: `scenario-to-repository` owns Scenario
Dependency Analyzer closure, publishability policy, deterministic artifact,
and exact verification; GCT owns target repository selection, target conflict
review, human intent, local file application, durable operation state, and
destination read-back. The Vrooli monorepo remains canonical. A mirror is not
Git history transfer, ongoing synchronization, or external publication. It
never fetches, checks out, merges, commits, pushes, tags, or publishes.

The mirror operation binds source repository and typed target (`scenario` or
`resource`), source/closure/recipe/policy/artifact digests, unresolved
obligations, runtime requirements, target repository/worktree identity, the
optional common destination folder, path mapping, exact target preimage,
one-time human intent, and read-back receipt. A selected folder is prepended
to every canonical workspace path; it is the workspace root for consumers
and does not rewrite imports or convert the slice to another ecosystem.
Unresolved dependency-closure obligations block
confirmation and application; the legacy acknowledgement field cannot waive
them. GCT rechecks closure evidence and runtime requirements before issuing or
consuming the intent. Source selection, closure, artifact verification,
destination review, refusal, and drift are owner results or RPC outcomes. The
durable GCT operation state is:

```mermaid
stateDiagram-v2
  [*] --> prepared: verified artifact and destination plan persisted
  prepared --> applying: human intent consumed for exact plan
  applying --> prepared: read-back proves no destination file was written
  applying --> applied: exact destination read-back succeeds
  applying --> unknown: partial write or read-back is ambiguous
  unknown --> applying: revalidated plan and new human intent consumed
  applied --> [*]: durable receipt retained; replay is read-only
```

The store enforces this graph with compare-and-swap. `prepared`, `applying`,
`unknown`, and `applied` are its only durable states. Conflicts and stale plans
are rejected before apply; destination drift is reported by read-back and does
not silently change an applied operation. A changed plan requires a new
operation.

`ListMirrorOperations` exposes human-authorized history by source distribution
and optional destination repository. It returns bounded, compact summaries;
opening an operation fetches its exact durable plan by ID. Browser storage may
remember a recently viewed operation, but it is not the source of history or
recovery.

No file write may begin until the human intent is consumed against the exact
target revision and diff. Plan identity includes the immutable source tuple,
review obligations/runtime requirements, and destination preimage; any change
invalidates it. Existing unrelated or modified files are preserved and shown
as conflicts. An uncertain or partial
apply is reconciled by operation ID and content read-back before retry; identical
replay is idempotent. Updating an earlier mirror must first compare its recorded
manifest with current target bytes and require review of every changed or
removed path. Scenario and resource closures are provided by the Scenario
Dependency Analyzer through source-ramp's typed source-target contract. No
source-ramp `archive_path` is opened directly by GCT; artifact bytes cross an
explicit bounded owner API.

## Concurrency and responsiveness

1. Capture and persist the next selection before starting slow inference.
2. Freeze each selection; later filesystem edits cannot change a queued job's
   input. Detect edits as stale and ask for recapture.
3. Run independent advisory work concurrently under bounded per-repository
   and global limits. A slow provider must not block capture, reads, or work on
   another selection.
4. Serialize mutations to the shared Git index per worktree. Commit candidate
   capture runs under `repoLock`, then the commit uses a private index while
   candidate checks and precommit run without that lock. Before Git mutation,
   GCT reacquires the lock, verifies HEAD and queue admission against current
   staged entries, and holds it through mutation and reconciliation. This
   permits safe next-selection staging during candidate checks. When an
   independent selection is queued behind a staged head, the queue dispatcher
   starts it immediately without waiting for provider admission and continues
   through each confirmed disjoint tail; starting the head suggestion also
retries dispatch after reconnects. After UI remount, a confirmed staged head
with a queued tail resumes the first eligible tail once queue and repository
status have loaded; failed, stale, and unstage-recovery entries still require
an explicit operator action. Tests establish these state transitions with
fakes; production timing, provider overlap, and process-level crash recovery
still require separate evidence.
5. Return a durable handle promptly. UI waits attach to that handle; polling,
   transport disconnect, or caller cancellation does not cancel server-owned
   work unless cancellation is explicitly requested.
6. Cache only by complete immutable input identity plus policy/model version.
   Reuse is visible, freshness is measurable, and invalidation follows changed
   evidence. No hidden time-only cache may serve stale repository facts.
7. Bound queues, evidence size, subprocess time, provider concurrency, retries,
   and retention. Saturation is an explicit state with a recovery action.

## Errors, signals, and performance

Staged-message execution receipts carry stable error codes, stage, retryability,
owner outcome, and safe diagnostic context with their job and selection
identity. Other API failures currently expose Connect status plus a
domain-specific message; they do not share this receipt contract. Credentials
and secret-bearing environment are never recorded. Unknown owner outcomes stay
unknown, not success or generic retry.
Compatibility projections for pre-typed durable rows are limited to exact
known refusal/result receipts. They may restore a stable category or a
receipt-proven zero-work fact for reads and metrics, but they never rewrite the
saved row or infer certainty from a token count, an absent handle, or generic
error prose. An attached legacy failure becomes retryable only after its
existing owner execution is explicitly rechecked.

Measure end-to-end and stage latency separately: capture, queue residence,
dispatch, provider execution, evidence reads, UI wait, precommit, Git mutation,
and reconciliation. Track p50/p95/p99, queue depth/age, cache hit/freshness,
tokens/cost when known, retry and ambiguous-outcome rates, and missing-sensor
coverage. Targets must be declared before optimization; synthetic fixtures do
not establish production improvement. Preserve sparse and unavailable
observations rather than reporting zero (R2, R6, R10).

### Current measurement evidence

The local `vrooli ux report` shows `queue-admission` spans from browser RPC
submission to acknowledgement or rejection. Each RPC attempt has its own
opaque ID. Locally retained events also carry the UUID of the selected group so
an investigator can match them to queue receipts. This span includes transport
and server capture time. For Queue + Quick from Changes, the timeline also
reports elapsed browser time from the action handler to each admission RPC.
A retry's value includes time spent on earlier attempts. The value measures
request dispatch, while feedback paint and later stage or provider work have
their own evidence.

A successful acknowledgement carries the queue handler's monotonic duration.
The same browser attempt records it and can show time inside and outside the
handler. The remainder can include transport, proxy handling, and browser
work. Failed acknowledgements and responses without a timing header have no
handler split. The trace distinguishes an overlapping-file rejection from
an uncertain acknowledgement. An uncertain attempt can coexist with an
accepted server receipt for the same selection. That receipt establishes
the group's standing, while the browser spans preserve each attempt's outcome.
The joined timeline labels admission as server confirmed, browser
acknowledged, uncertain, rejected for overlap, or unobserved. A refusal on
a later attempt leaves an earlier lost acknowledgement uncertain.
Quick save notices and follow-up rows show the same representative filename
and remaining-file count. That label stays stable if the server reorders the
paths or the group advances from queued to staged. Quick starts on the row.
Expand a group to start a deep investigation or inspect its captured paths.
Reviewing a group leaves the index and queue alone. A commit blocker opens
and focuses its exact group. A draft comparison expires if either the
commit head or the operator message changes during review.
After a lost Quick response, the client retries with the same selection ID.
If the retry fails, a repository-bound timeline read can confirm the save
only when the exact selection has both queue and suggestion-authorization
receipts. Without those receipts, the first attempt remains uncertain even
when the retry returns a definite refusal. The browser trace records the
receipt lookup as its own timed step. The admission latency aggregate
continues to measure submission attempts.

A synthetic browser run injected 110 ms before dispatch. The joined CLI
timeline retained 110 ms on both the successful and rejected attempts. Only
the successful attempt reported handler time. The events contained no
fixture repository, path, or error text. This exercises correlation and
redaction with fake owner responses.

Inspect the browser and server sources together for one opaque selection UUID.

```sh
vrooli ux timeline --selection "$selection" --repo-id "$repository" --json
```

The browser trace preserves failed retries and unfinished attempts, and omits
automated sessions by default. The server read exposes the original queue entry
acceptance and the current stage and job receipts. For an extended selection,
the original entry acceptance predates the extension. Use browser durations
within a browser attempt and server timestamps within the corresponding server
receipt. The browser and server evidence reads share a deadline and run concurrently.
The server intervals show admission, first confirmed staging, and the
observed provider call. For a successfully settled background stage, an
exact-capture receipt separates time before the successful apply from time
inside it. Earlier retries can contribute to the pre-apply interval.
Browser-staged and older rows can have a confirmed stage without apply timing. Missing and invalid stamps are distinct from zero.
Job-to-terminal-update spans the job's retained lifecycle, which can include
retries and later persistence. A shared selection UUID alone cannot establish
which browser retry caused a server change or synchronize client and server clocks.

Background suggestion admission can overlap two independent requests. After a
full scan page, the next pass begins beyond that page. Unavailable repositories
can be retried after the scan wraps, and their retained authorizations cannot
keep a later selection outside every scan. Queue order governs staging and committing. The stage worker rechecks the
next eligible entry under the repository lock, since grant discovery pages
are ordered by entry ID. Each repository contributes its oldest pending
grant to discovery. A busy repository keeps that grant for a later scan
while the worker checks other repositories.

The existing durable advisory signals are useful but incomplete for end-to-end
optimization:

| Area | Persisted signals found in the current implementation | Remaining evidence gap |
| --- | --- | --- |
| Staged-message jobs and worktree queue | `ErrorCode`, retryability, execution-start certainty, known token/charge values, duplicate retries, stuck dispatch/reconciliation counts, terminal count/total duration, active queue-age distribution, queue-insertion-to-first-stage distribution, and queue-to-attached-job distribution | Queue age, queue-to-stage, and queue-to-attached-job p50 are exposed with one or more samples, p95 with at least 20, and p99 with at least 100. Both timing histories read up to 1,000 newest durable receipts and report truncation and unknown counts. Queue-to-stage starts at durable queue insertion, after source capture. Queue-to-attached-job ends when the current durable suggestion job is created; retries replace that attachment, so this is not first-request latency or provider-start time. Capture, provider, evidence-read, UI-wait, retry-stage, and reconciliation durations are not yet separately aggregated |
| Release Desk | Per-job error code, retryability, known charge/tokens, provider execution milliseconds and total duration | Queue residence and stage-specific duration distributions are not exposed as an aggregate |
| Commit attempts | Intent, repository, base HEAD, candidate tree, message digest, amend flag, outcome state, hash, stable `error_code`, `failure_stage`, safe summary, and `mutation_ms` | `mutation_ms` covers the Git mutation and result read-back after the durable attempt begins; it excludes precommit and UI wait. A process-crash `running` row still has no automatic reconciliation receipt |

These are source-level observations, not a measured production baseline. The
commit attempt telemetry identifies broad mutation failures and measures the
Git mutation/read-back interval, but it does not identify where time was spent
within that interval. Performance targets and a representative, privacy-safe observation
corpus remain prerequisites for claiming latency or token-cost improvement.
The worktree queue's `first_staged_at` is recorded only on its first confirmed
transition to staged and is reset when its captured selection is extended.
Legacy rows retain a null receipt; `updated_at` is never substituted. These
measurements expose queue behavior but do not yet establish production latency
or improvement.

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
| Queue transition graph | `api/internal/reviewjobs/worktree_queue.go` defines eight persisted states and a transition bitmap; `worktree_queue_test.go` asserts the allowed edge set. `ui/src/features/commit-message/stageQueue.ts` selects disjoint tails after a frozen head. | The full `internal/reviewjobs` and `internal/stagedmessages` packages pass, as do all 20 queue-hook tests, UI type-check, scoped ESLint, and safety admission. The mounted operator-path regression covers two tails, serialized stage completion, exact head-only commit readiness, and parallel Quick admission during an active head suggestion. It exposed an auto-append path that skipped confirmation once the prior group owned the stage lock; the hook now requests explicit confirmation in that case. Source inspection confirms App stage actions call this hook. These are fake-backed or source-level checks, not live operator evidence. | Reconcile the queue obligation gate before claiming scenario readiness; exercise cross-tab, reload, interrupted stage, provider saturation and commit/precommit interleavings with admitted fakes; gather human-produced live acceptance separately. Keep measured latency and provider capacity unknown until real sensor evidence exists. |
| Commit uncertainty | `api/commit_service.go` captures the candidate tree before mutation and requires the commit result tree to equal it. `api/git_runner_core.go` reads hash and tree together after commit. `api/commit_attempt_store.go` persists intent, repository, base HEAD, candidate tree, message digest, amend flag, running/committed/unknown state, stable failure category/stage, safe summary, and mutation duration. `RepoService.GetCommitAttempt` exposes repository-scoped status and safe telemetry; the UI shows that feedback after a lost response and retires the queued head only when the durable state is committed. | Candidate tree integrity and telemetry persistence have focused fake-runner evidence. Running/unknown attempts still require explicit operator history review; automatic post-restart HEAD/tree reconciliation is not implemented. | Reconcile unresolved attempts against authoritative Git history and queue settlement before allowing retry. Keep human intent one-shot. |
| Commit serialization and queue pipelining | `createCommitConnect` captures the private candidate under `repoLock`, releases the lock for candidate checks/precommit, then reacquires it to recheck HEAD and queue admission before mutation/reconciliation. Queue UI repeatedly dispatches confirmed disjoint tails for staging; durable updates preserve staged state when a job starts/retries, allow tail staging under queue revision/head CAS, and rebase suggestion starts over unrelated queue changes while preserving target ownership. Only the head may reserve `commit_pending`. | Focused isolated-store, fake-reader, and queue-drain UI regressions pass. A blocking provider fake proves two distinct queued selections can enter provider admission concurrently and remain durably linked to separate jobs. End-to-end execution, measured wait reduction, external Git writers, process restart, and live provider capacity are not established. | Verify the complete UI/API state sequence with recording Git adapters; measure stage, provider, precommit, and user wait separately; retain explicit conflict/recovery behavior for concurrent external changes. |
| Source export / destination repository | The operator selects a typed scenario or resource target and mirrors its owner-verified dependency closure into a chosen local repository after exact preview and explicit confirmation. Source-ramp owns dependency closure, policy, deterministic artifact, and verification; GCT owns target selection, human authorization, local file writes, and read-back. | GCT consumes the bounded verified-export stream, checks framing, digest, archive manifest, and extracted file set, then persists a target-bound plan and human intent. Apply writes only missing files without replacement and verifies exact read-back; interrupted operations reconcile by destination inspection. The durable store now enforces only `prepared -> applying`, `applying -> prepared/unknown/applied`, and `unknown -> applying`; a test verifies every edge and rejects other states. The written contract now distinguishes durable operation states from plan refusals and drift results. Focused fake and temporary-directory tests cover API and filesystem boundaries. Source-ramp/SDA support typed scenario and resource roots, including declared and transitive dependencies. The business-health owner workflow updated the PRD and requirements; apply reported stale business evidence (`business_evidence_stale`). Broad suites remain blocked by real-Git fixtures, so no fresh contract-validation claim is made. | Retain no-Git validation admission and add a fresh business-evidence receipt only after producer-owned safe validation is available. Keep the monorepo canonical and do not mutate Git history. Close shared local-module dependency resolution at its owner before claiming complete standalone mirrors. |
| Measurement | Review job rows persist known/unknown token and charge receipts; staged-message metrics and release job state exist. | Partial measurements, not a complete stage-latency, queue-age, cache-freshness, or user-visible wait model. | Inventory producers and consumers; add missing measurements only where an owner can collect them truthfully and cheaply. |

This register is an audit result, not evidence that the rows are closed.
Source inspection and test names are not execution evidence.
