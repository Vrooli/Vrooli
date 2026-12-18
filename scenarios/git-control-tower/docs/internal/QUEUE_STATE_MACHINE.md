# Worktree suggestion queue state machine

This document records the persisted queue contract implemented by GCT. Queue
entry state is owned by the server; browser state is a projection. Suggestion
execution is an independent lifecycle and must not be inferred from queue
state.

## Persisted entry states

| State | Meaning |
| --- | --- |
| `queued` | Immutable selection is saved and has not completed staging. |
| `staged` | Exact selection is present in the index and can be reviewed as the commit head. |
| `failed` | An operation failed; the saved selection remains available for recovery. |
| `stale` | Saved versions no longer match the relevant worktree/index state. |
| `commit_pending` | The queue head is reserved for one commit attempt. |
| `committed` | Terminal: exact selection was committed. |
| `removed` | Terminal: selection was explicitly removed. |
| `awaiting_unstage` | A captured index-to-worktree selection is waiting for its exact unstage handoff. |

The authoritative state/event contracts are
[`queue stage and recovery`](../../api/internal/reviewjobs/worktreeflow/flow/flow.json),
[`commit reservation`](../../api/internal/reviewjobs/commitflow/flow/flow.json),
and [`already-staged handoff`](../../api/internal/reviewjobs/unstageflow/flow/flow.json).
Generated transitions drive `WorktreeQueueState.CanTransitionTo`; focused
production-projection tests compare its complete state-pair graph with the
formal contracts. `make temporal-models` checks the contracts, Quint models,
invariants, generated artifacts, and replay adapters. The models prove the
per-entry lifecycle graph; they do not claim transaction, path-ownership, or
cross-entry concurrency correctness. Those owner effects remain covered by
SQLite/fake-adapter tests and need a separate bounded product model.

`stale` is reserved for an authoritative immutable-selection mismatch, either
from finalization's typed mismatch receipt or a successful owner response that
reports the saved selection is inapplicable. A transport, timeout, storage, or
other read failure is `failed` and remains recoverable; it is not evidence that
the selected bytes changed. The UI must not infer staleness from arbitrary
error text.

## Independent lifecycles

Each queued selection has two separate state tracks:

1. **Selection/staging:** capture an immutable path set and digest, validate it,
   stage it through the repository's serialized staging dispatcher, then keep
   it as a queue row until commit or removal.
2. **Suggestion:** not started, starting, attached to a durable job, and then
   running or terminal. A suggestion can start before staging finishes. Its
   completion does not stage files or commit them.

The durable queue row, explicit Quick authorization receipt, start claim,
idempotency key, job record, and owner execution handle together recover
admission after an ambiguous response. Queue-only never creates provider work.
Queue + Quick requires a verified human identity and binds authorization to the
immutable selection. The server progression loop starts and settles this work
without a browser. A retry with the same repository/selection/digest key
reconnects to its existing logical job; changing the selection requires a new
Quick authorization. A known no-start failure may be retried against the saved
input. An unknown start outcome remains blocked until the owner receipt is
reconciled, because starting another paid run could duplicate work.

Manual staging uses a preview-bound single-use human intent. The typed queue
admission can explicitly authorize background staging of a captured worktree
selection. This requires a verified human and is separate from Quick
suggestion authorization. The server stage worker rechecks the grant under
the repository mutation lock, applies the captured bytes under Git's index
lock, then settles the granted row. Queue + Quick requests both grants for
the new immutable worktree group. Its queue projection tells the browser to
observe its staging status. Queue-only and legacy entries retain the existing
manual staging path. Queue and extend mutation receipts
complete the operator flow immediately; the queue projection refreshes
asynchronously and is fenced to the active repository.

The store can persist a separate stage grant in the capture transaction. The
grant is valid only for the queued row, its repository, and its current
snapshot digest. A grant prevents extension of that capture. A replay may
have a different capture timestamp and still return the original receipt.
Any change to the subject, content, or stage grant conflicts. Disk reopen
and replay are exercised by `TestStageGrantIsBoundToAdmissionAndExactCapture`.

Queue + Quick retries a lost transport acknowledgement once with the same
selection ID. The server checks the original operator, paths, source, and
grants before returning the saved receipt. This lookup works after staging
and does not recapture changed worktree files. If the retry is inconclusive,
the browser asks the operator to check the queue before submitting again.

Stage publication batches distinct captured blobs into one object write and
checks every returned object ID before publishing the private index. One
index read on each side of the private write verifies both the selected and
the unrelated entries. Queue admission saves content and generates patches
once, then rechecks only the selected identities. The
75-file fake-Git worker test reopens the queue database, changes the worktree
files, drives the server sweep without any client calls, and checks the exact
published index and settled digest.

The compact queue projects the attached job's persisted draft state beside
the stage state. Draft observations can change at the same queue revision.
The UI keeps the latest job observation and verifies applicability when the
operator opens a saved draft for review. A staged follow-up can show its
saved draft while another group owns the composer. Only the current staged
queue head can hand a verified draft to that composer. A comparison becomes
invalid when the repository, head entry, capture digest, or draft job changes.

## Work-ahead and commit boundary

While the head is `staged` or `commit_pending`, GCT may stage a later disjoint
selection. The shared Git index remains the commit boundary: the head may be
committed only when every staged path belongs to the head or to a complete,
validated later queue selection. Arbitrary staged paths, partial selections,
overlaps, stale rows, and mismatched snapshots block commit.

The browser uses the Web Locks API to coordinate staging across tabs. If Web
Locks are unavailable, its in-tab mutex only coordinates that tab; backend
snapshot checks remain authoritative. Suggestion start requests are submitted
independently. Agent Manager defaults `MaxStartingConcurrency` to 1 and permits
a higher value through its levers. That setting serializes only its runner
startup window; it is separate from GCT's provider-admission overlap and does
not by itself prove inference is serialized. Raising it requires
runner-specific burst qualification.

## Acceptance evidence and open gaps

The fake-backed UI suite covers interleavings where a later selection is
captured/staged while suggestion admission is pending. Backend tests prove
independent GCT selections can overlap at provider start. These checks establish
modeled behavior, not live operator wait reduction.

Read-only live evidence on 2026-12-09 06:08 UTC showed a 75-file `staged` head
and a 19-file tail marked `stale` about one second after creation, with the
reason that saved versions no longer match the Git index. The current read
reported 588 suggestion jobs, 587 terminal, 58 failed, only two capture-to-stage
and two capture-to-job samples (4,425 ms p50 for the latter), and 306 unknown
runner starts. This aggregate cannot identify today's 75-file root cause. An
offline fake-Git fixture now exercises 75+19 exact path persistence and stale
classification after one tail file changes; it does not claim to reproduce the
live root cause. No live Git operation was run.

Required live acceptance remains:

- Capture two disjoint selections, stage the second while the first suggestion
  is still pending, and confirm both durable rows retain their exact snapshot
  identities.
- Confirm independent suggestions reach owner/provider admission without
  waiting for the first suggestion's terminal result, while respecting
  Agent Manager's runner startup limits.
- Commit the first head with the later selection staged; confirm only the
  first selection is committed and the second becomes the next valid head.
- Force a selection/index mismatch and confirm the queue reports the exact
  stale reason and offers a recovery that preserves the staged bytes.
- Confirm a browser-absent Queue + Quick admission resumes from persisted
  authorization and creates one logical job across same-key retries.
- Measure queue wait, owner admission, provider start, model completion, retry
  lineage, tokens, charge, and outcome quality separately over enough real
  observations to compare against a baseline.

Until those live checks pass, work-ahead is a source-level capability, not a
verified operator speedup.
