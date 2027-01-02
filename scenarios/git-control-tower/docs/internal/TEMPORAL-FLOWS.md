# Temporal Flows & Async Patterns

## Last Updated
2026-12-09

## Async Flows Identified

| Flow | Entry Point | Async Operations | Completion Signal |
|------|-------------|------------------|-------------------|
| Baseline snapshot | `baseline snapshot` / `SnapshotForBaseline` | One comprehensive Test Genie run, terminal snapshot hydration, exactly-once pin, V2 manifest commit | Ready capture intent plus V2 manifest with `migration.pin_reconciled_at` |
| Baseline diff | `baseline diff` / `StartDiff` | Current Test Genie run and descriptor-aware comparison | Ready diff intent plus durable comparison cache |
| V1 migration | Baseline read/list | Validate one-run identity, rewrite V2 atomically, reconcile owner-scoped pin | V2 manifest whose reconciliation checkpoint is durable |

## Race Conditions

- Concurrent migration/list/delete serializes through baseline storage locks.
  Pin reconciliation is owner-idempotent; only the successful pin is followed
  by `pin_reconciled_at`.
- A failed unpin during deletion leaves the manifest present so retry cannot
  orphan an untracked pin.
- Snapshot or diff caller cancellation cannot publish a false terminal result;
  detached work owns its own context and commits only after terminal Test Genie
  truth is available. Snapshot finalizers await outside `captureMu`, then use
  the mutex only for the terminal pin-and-save commit; an unrelated terminal
  capture or collection member can make progress while another remains pending.

## Timing Assumptions

- Snapshot/diff detached tails have a 30m attachment ceiling. Expiry leaves the
  durable intent pending; it is not an execution verdict.
- The baseline CLI transport ceiling is 30m and the API write timeout is 31m,
  preventing the server from cutting off the client first.
- Test Genie owns queue and execution truth. A later status/resume attachment
  gets a fresh transport budget rather than subtracting prior queue residence.

## Checkpoint Flows

- **Snapshot:** `StartCapture` persists a pending intent before the handler
  dispatches its detached finalizer. Terminal Test Genie truth → one pin + V2
  manifest + ready intent. Resume through `snapshot status --run R [--wait]` or
  startup reattachment. Caller cancellation/deadline leaves the intent pending.
- **Collection capture:** every member has its own durable snapshot intent and
  asynchronous finalizer. `show` is a pure standing read; `show --wait` calls
  the explicit producer-owned attachment RPC. Member
  readiness means immutable evidence persisted, not a passing suite verdict.
- **Diff:** `StartDiff` persists the base/current run identities before detached
  comparison. Terminal comparison cache + ready intent is the commit boundary.
  Resume through `diff status --run R` or the explicit `diff wait --run R`; an absent cache is recomputed
  from durable Test Genie runs. Caller cancellation/deadline stays non-terminal.
- **Collection diff:** `StartCollectionDiff` atomically records the selected
  members and an immutable collection snapshot before returning child handles.
  `diff status` is a pure aggregate/child standing read; `diff wait` is the
  sole parent attachment. If collection
  cleanup happened later, the operation snapshot remains the authoritative
  comparison identity; it does not silently bind to a same-named replacement.
- **CLI wait:** one blocking read. EOF, cancellation, or transport deadline
  permits exactly one inspect read by the same durable run ID; ordinary errors
  are returned and mutations are never replayed.

## Concurrency Concerns

Baseline manifest replacement is atomic. In-process locks prevent duplicate
capture/migration/delete mutations for one identity, while Test Genie's
owner-scoped pins provide the cross-retry idempotency key. Multi-scenario waits
use bounded concurrency and one `diff wait-all` attachment rather than polling.

## Worktree staging, suggestions, and commit queue

This flow has three related but independently owned lifecycles:

| Lifecycle | Durable owner | Identity | Important distinction |
|---|---|---|---|
| Ordered file selection | `reviewjobs.Store` worktree queue | repository + entry ID + selection ID + snapshot digest + revision | Queue entry state is independent from suggestion execution state. |
| Suggestion start claim | `reviewjobs.Store` start-claim table and `lifecycleflow/startclaim` owner | entry ID + request key + 30-second lease | Same-key retries resume and renew; a different key conflicts until expiry, then takes over. The key fences cleanup and atomic consumption when a job attaches. |
| Stage dispatch intent | `reviewjobs.Store` stage-dispatch intent table and `lifecycleflow/stagedispatch` owner | entry ID + snapshot digest + monotonically increasing fence + 30-second lease | Authorization creates an intent before dispatch; expired dispatch recovers and takes over with a new fence; only the current fence may settle or record a retryable failure. |
| AI suggestion | `reviewjobs.Store` job row and provider execution receipt | repository + idempotency/request key + job ID + provider execution ID when known | A selection may be staged while its AI job is queued or running; failures preserve unknown receipts as unknown. |
| Human commit | repository mutation service, coordinated by the UI queue owner | exact queue head ID + snapshot digest + human mutation intent | `commit_pending` reserves only the head; an uncertain response keeps the reservation until reconciled. |

### Persisted selection state machine

Level 5 contracts in `api/internal/reviewjobs/{worktreeflow,commitflow,unstageflow}/flow/flow.json` are the canonical queue, commit-reservation, and staged-handoff state/event graphs. Their generated transitions drive `WorktreeQueueState.CanTransitionTo`, and a focused production-projection test checks every source/target pair. The start-claim and stage-dispatch intent owners live in `lifecycleflow/startclaim` and `lifecycleflow/stagedispatch`; their transitions guard production claim, recovery, consume, retry, and settlement mutations. The product contract in `api/internal/reviewjobs/concurrencyflow/flow/flow.json` models a later suggestion admission, atomic durable-job attachment, stage-dispatch recovery, current-head reservation, and head retirement together. Its SQLite owner observation replays every modeled tuple and effect, including claim lease takeovers and stage-intent fences while the head commits. `make temporal-models` checks all contracts, Quint models, generated artifacts, and replay adapters. `committed` and `removed` are internal terminal states; they are not returned by the active queue list. The queue row remains `queued` while a stage intent records dispatch; successful staging is recorded only after the index operation and exact selection check are confirmed.

The browser `DraftSession` phase graph is specified in
`ui/src/features/commit-message/draft-session/flow/flow.json`; its TypeScript
replay calls the same transition function used by session updates. Quick has a
direct `idle → admitting` edge, while collection completion is accepted only
from `collecting`. Durable Git commit attempts use the Level 5 contract at
`api/internal/commitattempt/flow/flow.json`, covering committed, failed, and
uncertain outcomes with exact terminal replay and illegal-settlement checks.
Proposal state is checked by the generated owner at
`api/internal/proposals/lifecycleflow/flow/flow.json`; proposals may close only
from `open` to committed, withdrawn, or superseded. Source-mirror operations
use `api/internal/source-mirror/flow/flow.json` for prepared/applying/recovery
and terminal applied behavior. Push-recovery artifacts use
`api/internal/pushsafety/flow/flow.json` for the persisted preparation lifecycle;
`damaged`, `unverified`, and `stale` remain read-time status projections. The
baseline collection-diff child lifecycles use
`api/internal/baseline/collectiondiff/flow/flow.json`; the owner tests also
check aggregate and standing projections over multiple children. The temporal
target runs these generated replays with SQLite and fake adapters. Baseline
identity capture, retry, settlement, and deletion are specified separately in
`api/internal/baseline/lifecycleflow/flow/flow.json`; the retained generation
is the fence that prevents stale captures from reopening a deleted or newer
identity. `make temporal-models` checks each contract in its own verifier
request so the verifier's per-operation deadline cannot cancel a long batch;
the target does not invoke Git or provider operations.

Baseline operation intents and collection capture members also have explicit
durable graphs. `api/internal/baseline/snapshotintent/flow/flow.json` and
`diffintent/flow/flow.json` own the GCT `pending → ready|failed` handoff; exact
terminal replays are allowed, conflicting outcomes and reopen attempts are
rejected. `collectionmember/flow/flow.json` owns captured member coverage and
keeps deferral in `pending`; Test Genie remains the execution and verdict owner.
The storage writers invoke these generated transition owners while holding the
existing per-record lock. `make temporal-models` replays each production owner
and checks terminal-rewrite regressions without Git or Test Genie adapters.

Queue mutations use a
revision and expected-head compare-and-swap. A tail cannot enter
`commit_pending`; only the current head can. The browser uses one per-repository
Web Lock to serialize queue edits with index writes. When the lock is busy,
admission appends an immutable group instead of changing the in-flight stage
manifest.

Every UI index mutation that can change a queued selection shares that
repository lock, including ordinary staging, unstage, and staging after
explicit confirmation. Queue-owned stage dispatch already holds the lock, so
it uses the direct stage mutation writer instead of entering the ordinary
batching runner and trying to acquire the same lock a second time. The server's
per-repository Git lock remains the final serialization boundary for
index-affecting commands.

Suggestion start has a separate durable admission fence because bounded context
lookup can take time. The start request claims the entry and exact digest before
lookup; a concurrent extension is refused instead of changing the payload under
that request. A replay with the same request key resumes the claim. A different
request can reclaim an abandoned claim after 30 seconds. A queue extension
also clears an expired claim before changing the capture; otherwise a crashed
start would freeze the selection indefinitely. Replacement, removal, and
retirement are fenced by the same active claim so another tab cannot invalidate
an in-flight start or leave an orphan claim. Successful job attachment deletes
the claim in the same transaction that replaces the queue entry's job link.

### Suggestion job lifecycle

Suggestion execution is a separate `reviewjobs.State` machine. Terminal failure
does not erase the queue selection. Retry creates a new job/request identity
against the same immutable selection when the saved failure is retryable; a
non-retryable failure requires a different mode or changed selection.

```mermaid
stateDiagram-v2
    [*] --> queued
    queued --> dispatching
    queued --> running
    queued --> failed
    queued --> cancelled
    queued --> cancelling
    queued --> interrupted
    dispatching --> queued
    dispatching --> running
    dispatching --> awaiting_input
    dispatching --> awaiting_provider
    dispatching --> succeeded
    dispatching --> failed
    dispatching --> cancelling
    dispatching --> cancelled
    dispatching --> stale
    dispatching --> interrupted
    running --> awaiting_input
    running --> queued
    running --> awaiting_provider
    running --> partial
    running --> succeeded
    running --> failed
    running --> cancelling
    running --> cancelled
    running --> stale
    running --> interrupted
    awaiting_input --> running
    awaiting_input --> queued
    awaiting_input --> succeeded
    awaiting_input --> failed
    awaiting_input --> cancelling
    awaiting_input --> cancelled
    awaiting_input --> stale
    awaiting_input --> interrupted
    awaiting_provider --> cancelled
    partial --> running
    partial --> queued
    partial --> succeeded
    partial --> failed
    partial --> cancelling
    partial --> cancelled
    partial --> interrupted
    cancelling --> failed
    cancelling --> cancelled
    cancelling --> stale
    succeeded --> [*]
    failed --> [*]
    cancelled --> [*]
    interrupted --> [*]
    stale --> [*]
```

`reviewjobs/lifecycle.go` is the canonical transition owner. Provider
unavailability and provider readiness are not interchangeable: a known
maintenance refusal is `awaiting_provider` with definitive zero-work receipts;
an uncertain dispatch remains attached to its original request and cannot
silently become a second job.

### Suggestion and stage interleaving

```mermaid
sequenceDiagram
    actor Operator
    participant UI as GCT queue UI
    participant Store as Durable queue/job store
    participant Index as Serialized index writer
    participant Agent as Agent Manager
    Operator->>UI: Queue next group (optionally start Quick)
    UI->>Store: Capture exact paths, bytes, digest, selection ID
    Store-->>UI: Confirmed queued entry
    par Optional explicit AI request
        UI->>Store: Start job with selection ID + digest + request key
        Store->>Agent: Admit immutable suggestion request
        Agent-->>Store: Durable job/execution receipt
    and Background staging
        UI->>Index: Stage next disjoint selection under repository lock
        Index-->>UI: Confirmed staged paths
        UI->>Store: CAS queued -> staged
    end
    Note over UI,Store: More independent tails may be staged while suggestions run.
```

The operator's **Queue + start Quick** action is an explicit paid-work
authorization: it first confirms the immutable queue capture, then starts Quick
for that exact returned selection. Queue-only does not start AI. On a failed or
ambiguous queue save, GCT does not start a job. Deep work and bulk starts remain
explicit queue actions. Provider capacity may limit real parallel execution;
client-side concurrent admission and fake-provider overlap tests do not prove
that capacity.

The active commit remains the queue head and owns an exact file set. GCT may
stage disjoint tails into the shared index, but readiness checks require every
staged path to belong to the head or a complete, known tail. The candidate index
and precommit checks remain bound to the head paths; unrelated or partial staged
paths block the commit. The operator still reviews and confirms the commit.

### Commit and recovery sequence

1. A complete staged head is validated against the queue snapshot digest and
   current index. `commit_pending` is persisted with expected head and revision
   before the repository mutation is invoked.
2. On a confirmed successful commit, GCT retires that exact head as
   `committed`. In the same SQLite transaction it records the next queued entry
   as a durable stage-dispatch intent when one exists.
3. The UI starts that exact next entry after commit and resumes the intent after
   remount. The stage writer remains serialized; it does not broaden the old
   commit target.
4. A confirmed failed commit restores `staged` only if the captured head still
   matches the index; otherwise it restores `queued` or marks the entry stale.
   A lost commit response leaves `commit_pending`; the operator must resolve
   whether the commit happened before the queue advances.

### Timing evidence and remaining limits

The durable metrics expose active queue age, queue capture to first confirmed
stage, queue capture to attached suggestion job, and terminal suggestion-job
duration. They also measure the interval from GCT's durable provider-start
marker to the Agent Manager `Start` call returning. This is owner-admission
round-trip latency, not model execution latency. Legacy attempts without timing
receipts are unknown; calls with a start marker but no return receipt are
pending. Unknown and capped observations remain explicit; p95 and p99 are
withheld below their sample thresholds. No current metric proves provider
overlap or user wait reduction. The live queue has no verified
operator-throughput baseline yet.

The source-level operator-path regression composes the production stage modal,
queue hook, and queue list with fake APIs. It covers queue + Quick on a tail,
serialized staging of multiple tails while the active head suggestion remains
pending, and head-only commit readiness. These are safe behavioral proofs, not
live Git or provider executions.

`RepoService.GetRepoStatusCacheMetrics` reports process-local counters for the
repository status cache and bounded distributions for fresh-hit age and load
duration. The response is path-free, reports its process start time, and
withholds p95 below 20 samples and p99 below 100. Its rolling window retains at
most 1,000 samples; unknown and capped coverage is explicit. The paged-snapshot
cache sensor reports snapshot creation/reuse, continuation and file-snapshot
hits, failures, age, invalidation, evictions, and current bounded residency.
These sensors do not yet cover Git config-cache hits, and they reset when the
API process restarts. They measure cache behavior, not user-perceived latency.

## Verified source mirror

The source owner (Scenario Dependency Analyzer through scenario-to-repository)
resolves a typed scenario/resource target, complete first-party closure, export
recipe, exclusions, and explicit external runtime requirements. GCT consumes a
verified immutable artifact and owns only destination planning, human
confirmation, one-way file creation, read-back, and recovery.

### Layout selection contract

The source recipe now binds `vrooli_workspace_slice_v1` into its canonical
recipe digest and archive manifest. It preserves Vrooli repository paths and
GCT plans those paths at the repository root or beneath one optional common
destination folder. The folder is prepended uniformly so workspace imports
remain valid relative to that folder. The review surface shows the profile
and every resulting path before confirmation. This profile does not convert
the slice into a standalone language project.

Another ecosystem requires a versioned, target-supported profile owned by
scenario-to-repository, with transformation rules for the selected target and
SDA-owned closure and a clean-build gate against the destination toolchain.
Only profiles proven for that typed target should be offered; unsupported
target/profile pairs and unresolved transformations fail closed. GCT applies
the already-transformed immutable manifest under the existing confirmation
and read-back state machine. External runtime requirements remain explicit.

The explicit workspace-slice profile and root-layout rule are implemented.
OT-P1-012 remains open for independently buildable target ecosystems and
end-to-end destination acceptance. Existing mirror tests prove destination
write safety, not buildability of every scenario/resource export.

### Durable mirror operation state machine

The persisted graph is enforced by `source_mirror_store.go`. `conflict`, stale
source, refused authorization, and unavailable reads are RPC outcomes; they do
not create extra durable states. Unresolved dependency-closure obligations are
always blockers. The legacy `acknowledge_unresolved` wire field cannot waive
them.

```mermaid
stateDiagram-v2
    [*] --> prepared: verified source + destination plan persisted
    prepared --> applying: exact human intent consumed; source and target rechecked
    applying --> prepared: recovery proves no planned file was created
    applying --> unknown: partial write, drift, or read-back unavailable
    applying --> applied: all planned paths match manifest on read-back
    unknown --> applying: operator reviews recovery and confirms again
    applied --> [*]
```

### Confirmation and recovery sequence

1. Prepare downloads the bounded archive to a private temporary root, verifies
   the archive digest and every manifest file, and computes a destination plan
   bound to repository identity, prefix, paths, content digests, modes, and
   sizes. It performs no destination writes.
2. Confirm is human-only. It refuses unresolved closure obligations and any
   destination conflict, re-reads source identity/closure/recipe/policy and
   destination identity, then issues a single-use intent bound to the plan and
   review evidence.
3. Apply revalidates that binding, acquires the destination repository lock,
   consumes the exact intent, atomically claims `applying`, and creates only
   missing files without replacement. Identical files are idempotent; changed
   files, symlink paths, and conflicts are not overwritten.
4. A complete manifest read-back records `applied` with a manifest digest,
   applied paths, and timestamp. On interrupted apply, `GetMirrorOperation`
   reconciles the persisted plan without writing: untouched becomes `prepared`,
   a complete match becomes `applied`, and partial/drifted/unavailable state
   remains `unknown` for explicit operator review and a new confirmation.

The operator's requested outcome is a selectable typed scenario/resource with
its complete relevant code and dependency closure rendered in a destination
layout that fits the target ecosystem. The current contract explicitly keeps
runtime requirements visible and never synchronizes source history. The paired
mockup is not approval evidence because the operator could not view it; written
requirements and the live workflow remain authoritative.
