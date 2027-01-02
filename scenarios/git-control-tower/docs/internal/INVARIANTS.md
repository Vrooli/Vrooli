# System Invariants

## Last Updated
2026-12-08

## Critical Invariants

| Invariant | Domain Concept | Enforcement | Test Coverage |
|-----------|----------------|-------------|---------------|
| A baseline names exactly one immutable Test Genie run. | Baseline V2 identity | `BaselineManifest.Validate`, storage migration, removed create/edit/selective APIs | `internal/baseline/service_test.go`, handler and CLI tests |
| GCT never routes on Test Genie phase keys. | Descriptor-driven evidence | Lossless `PhaseDiff`/`RunInfo` forwarding and production-code phase-registry guard | `handlers/evidence/phase_agnostic_guard_test.go` |
| Artifact access is path-free and run-scoped. | Typed evidence | Test Genie opaque IDs plus GCT same-origin proxy; no provider path in proto/UI contracts | Evidence handler and artifact renderer tests |
| UNKNOWN, degraded, missing, or not-comparable evidence cannot become PASS. | Honest comparison | Baseline result aggregation and durable operation status/exit codes | Baseline service/handler/CLI tests |
| A started collection diff remains interpretable after collection cleanup. | Durable parent ownership | The operation stores its creation-time collection snapshot; status/reconciliation falls back to it, and collection deletion does not erase operation records. | `internal/baseline/collection_service_test.go` snapshot-after-delete regression |

## Important Invariants

- The review UI exposes exactly Overview, Baselines, Metrics, Screenshots,
  Workflows, Tests, AI Changes, and Agent. Persisted legacy tab values migrate
  to a retained destination; Rules and Code Quality are not routable tabs.
- Screenshots and Workflows select stable artifact kinds across every producer
  phase. Producer phase is preserved as provenance only.
- Visual differences remain advisory unless an owning provider emits a separate
  failing finding.

## Replay/Idempotency Invariants
[Operations that must be safe to retry]

- **One in-progress test-genie run per scenario.** At most one in-progress run
  exists per scenario at a time. Different scenarios run concurrently; the same
  scenario does not. This is a **correctness** requirement, not just efficiency:
  every run brings the target up via `targetruntime.EnsureRunning`, which shares
  one live instance (ports, DB, fixtures) with no mutual exclusion, and one run's
  cleanup can tear the scenario down under another. Enforced centrally in
  test-genie `runManager.Start` (atomic scan+decide+insert under one lock).
- **Run admission key** (coalescing identity): `(scenario, preset, captureProfile,
  sorted phases, sorted skip, scenarioPath, logicalRepoRoot, logicalScenarioRelPath)`.
  The baseline *name* is deliberately NOT part of it, so many diffs of one
  scenario (different `--name`) coalesce onto one comprehensive run and each
  caches its own comparison.
- **Coalesce vs reject.** An identical in-flight request (same key) **coalesces**
  onto the running run (`coalesced=true`) — idempotent, no second suite. A
  divergent request (different key) while a run is in flight is **rejected** with
  `FailedPrecondition` carrying the in-flight run id + preset, never coalesced and
  never stacked. Snapshots and diffs share the comprehensive+baseline key, so they
  coalesce with each other; only a genuinely different shape (e.g. `execute
  --preset quick`) rejects.
- **retireGrace exclusion.** A just-finished (terminal) run lingers in the
  registry for `retireGrace` (60s) so late status/follow calls read the live
  snapshot. Admission ignores these terminal lingerers — they never block or
  coalesce a fresh start.
- **Clean-tree run reuse.** A diff reuses a completed `comprehensive`+`baseline`
  run only when the working tree is clean, its sha matches exactly, and it
  finished within `GCT_DIFF_RUN_REUSE_TTL` (default 15m). A dirty tree always
  runs fresh (uncommitted edits aren't captured by sha).
- **DiffResult cache commit boundary.** The cached `DiffResult` (keyed
  `(repoID, scenario, branch, name, runID)`) is written only on a successful
  `FinalizeDiff` (atomic tmp+rename). If the finalize tail is lost (crash),
  `GetDiffResult` recomputes once on demand from the durable runs — the runs
  themselves never depend on the cache.
- **Attachment failure is non-terminal.** `context.Canceled` and
  `context.DeadlineExceeded` from a snapshot/diff wait leave the intent pending.
  They never publish a failed snapshot or ready/not-comparable diff. The CLI may
  perform one non-blocking recovery read by the same run ID after unexpected EOF;
  it never retries `StartCapture`/`StartDiff` from that path.
- **Collection-diff identity is immutable.** A collection diff operation
  snapshots the selected collection's baseline membership at creation. Its
  status/reconciliation path uses that snapshot if the mutable collection was
  later deleted; old operations without a snapshot fail explicitly and require
  recapture rather than comparing against a replacement collection by name.
- **Operation standing is the only lifecycle decision surface.** Test Genie
  owns child execution standing; GCT owns the persisted aggregate standing and
  projects child standings unchanged. `preparing` with no active phase is
  waitable, and a terminal child awaiting fan-in is `finalizing`, never a
  generic pending/blocked state.
- **Status never waits; collection-diff status reconciles terminal evidence.**
  `GetCollectionDiffStatus` performs only non-blocking reads of Test Genie's
  durable run record and projects a terminal child through its persisted diff
  intent. It never waits for active execution. A missing child intent becomes a
  terminal infrastructure failure rather than a permanent pending member.
  `WaitCollectionCapture` and `WaitCollectionDiff` remain the only blocking
  attachment operations. A timeout detaches with `directive=wait` and leaves
  durable execution untouched.
- **Reconciliation has a server-owned liveness backstop.** Every 30 seconds
  the GCT server enumerates nonterminal collection-diff operations for every
  registered repository and performs the same non-blocking durable-child
  projection. Completion therefore does not depend on event delivery or a
  detached client returning to issue status.
- **Pre-run dispatch is leased and bounded.** The complete selected child graph
  persists before Test Genie is contacted. A pending child without a run ID is
  in dispatch, carries an attempt count and lease, and is retried by status
  reconciliation after the lease expires. Three failed dispatch attempts become
  a terminal infrastructure failure with the recorded cause; they never remain
  indistinguishable from queued Test Genie work.
- **A run-backed child is never parent-queued.** Once a child run ID is
  committed, its durable lifecycle is `awaiting_child` (then `reconciling` and
  a terminal projection). Test Genie may report its own admission queue, but
  GCT exposes that attached child as executing; an operation cannot regress to
  a fresh parent-side `queued` handoff.
- **Baseline wait is outside the commit mutex.** `FinalizeCapture` can await
  any durable Test Genie run concurrently. Only the terminal recheck, pin, and
  manifest/intent write hold `captureMu`, so one stalled capture cannot block
  an unrelated terminal capture. Duplicate finalizers still converge on one
  owner-scoped pin and one manifest.
- **Legacy retention reconciliation is checkpoint-after-effect.** A migratable
  V1 manifest is atomically rewritten to a V2 run anchor, then the service asks
  Test Genie for the idempotent `gct:baseline:<name>` pin, and only after success
  persists `migration.pin_reconciled_at`. A failure or crash before the
  checkpoint retries the same owner. Delete uses the inverse safe ordering:
  successful idempotent unpin precedes manifest removal, so a failed transport
  cannot orphan a pin without the recovery identity needed to retry.

## Enforcement Mechanisms
[How each invariant is protected]

- One-run-per-scenario + coalesce/reject/retireGrace: test-genie
  `internal/runmanager/manager.go` (`Start`, `admissionKey`), tested in
  `manager_test.go` (concurrent-identical, divergent-reject, retireGrace,
  TOCTOU race under `-race`).
- Run reuse + diff cache + recompute: `internal/baseline/service.go`
  (`resolveCurrentRun`, `FinalizeDiff`, `GetDiffResult`) + `storage.go`
  (`SaveDiffResult`/`LoadDiffResult`), tested in `service_test.go`.
- Attachment detachment + one-read EOF recovery: `service.go::FinalizeCapture`/
  `FinalizeDiff` and `cli/domains/baseline/register.go::durableReadWithEOFRecovery`,
  tested under `-race` in their adjacent test files.
- Legacy migration pin/unpin ordering: `internal/baseline/service.go`
  (`reconcileMigrationPin`, `Delete`) plus the persisted `MigrationInfo`
  checkpoint, tested by the legacy migration, failure/retry, concurrent-read,
  copied-real-data rehearsal, and delete-retry tests in `service_test.go`.

## Verified Source Mirror Invariants

These rules govern `OT-P1-012`; the durable state graph and recovery boundary
are in `TEMPORAL-FLOWS.md`.

| Invariant | Enforcement | Evidence |
|---|---|---|
| An export target is a typed scenario or resource, and its artifact/approval identity binds the source, complete dependency closure, recipe, policy, and artifact digests. | scenario-to-repository delegates closure to Scenario Dependency Analyzer; GCT validates the source identity tuple and approval digest. | scenario-to-repository closure/archive tests; `source_mirror_connect_test.go` identity-drift tests. |
| Unresolved dependency closure is a hard blocker; explicit runtime requirements remain visible. A human acknowledgement cannot make an incomplete closure safe to copy. | source-ramp refuses unresolved closure during assembly; GCT rejects confirmation and apply even if a legacy client sets `acknowledge_unresolved`. | `source/archive.go`; `source_mirror_connect_test.go` bypass regressions; `SourceMirrorAction.test.tsx`. |
| Preview never writes the destination. Only a verified plan plus a single-use human intent bound to the exact destination, path plan, and source evidence can start application. | `PrepareMirror`, `ConfirmMirror`, policy intent consume, and `ApplyMirror`; agents are rejected. | `TestSourceMirrorConnectWritesOnlyAfterBoundHumanConfirmation`. |
| Application never replaces divergent destination content or follows symlinks; success requires exact content/mode read-back for every planned path. | `sourceexport.BuildDestinationPlan`, `ApplyDestinationPlan`, secure no-replace create, and `ReconcileDestinationPlan`. | `api/internal/sourceexport` plan/apply/reconcile tests; temporary-directory mirror integration fixture. |
| An interrupted write is recoverable only from the persisted exact plan: no write returns to `prepared`, full read-back becomes `applied`, and partial/drifted/unknown remains `unknown` until explicit human review. | SQLite CAS graph in `source_mirror_store.go`; read-only reconciliation in `GetMirrorOperation`; retry merges known applied paths. | `source_mirror_store_test.go`, `source_mirror_connect_test.go`, and `sourceexport/reconcile_test.go`. |

## Worktree Commit Queue Invariants

These rules govern `OT-P1-002`; the transition diagram and temporal boundaries
are in `TEMPORAL-FLOWS.md`.

| Invariant | Enforcement | Evidence |
|---|---|---|
| A queued selection is immutable: exact repository, source, paths, captured bytes, selection ID, and digest are persisted before it can be staged or suggested. A changed capture requires a new digest/revision. | `internal/stagedmessages/worktree_selection_capture.go`; SQLite queue CAS and ownership validation. | `internal/stagedmessages/service_test.go`; `internal/reviewjobs/worktree_queue_test.go`. |
| Queue staging/recovery, commit reservation, and staged-tail handoff have explicit event graphs that match the production transition guard. | Level 5 contracts under `internal/reviewjobs/{worktreeflow,commitflow,unstageflow}/flow`; generated transitions implement `WorktreeQueueState.CanTransitionTo`. | `make temporal-models`; `TestWorktreeQueueGeneratedFlowsMatchProductionTransitionGuard`; generated flow replay tests. |
| Review-job dispatch, provider admission, and receipt settlement are explicit lifecycle flows with complete source/target replay, including the known no-start cancellation from `awaiting_provider`. | Contracts under `internal/reviewjobs/lifecycleflow/{dispatch,provider,outcomes}/flow`; generated transition delegates `Job.Transition`. | `make temporal-models`; `TestJobLifecycleTransitionMatrix`; generated lifecycle replay tests. |
| A tail suggestion start claim and durable job remain independent from reservation and retirement of the current commit head; only the head occupies the commit slot. | Product contract at `internal/reviewjobs/concurrencyflow/flow/flow.json`; typed owner observations are projected from SQLite queue, claim, and job rows. | `make temporal-models`; `TestQueueConcurrencyFormalReplay`; `TestQueueConcurrencyProductObservationReplay` (SQLite only, no Git/provider). |
| A direct Quick request enters `admitting` without a collection prerequisite; only a live `collecting` phase accepts evidence completion or cancellation. Stale callbacks preserve the newer phase. | TypeScript Flow Verifier contract at `ui/src/features/commit-message/draft-session/flow/flow.json`; generated transition owner is used by DraftSession updates. | `make temporal-models`; TypeScript formal replay and the Quick composer regression. |
| A commit attempt settles once to `committed`, `failed`, or `unknown`; exact terminal replays are idempotent and conflicting outcomes preserve the durable receipt. | Level 5 contract at `internal/commitattempt/flow/flow.json`; generated guard owns SQLite settlement while intent identity and running-state CAS remain in the store. | `make temporal-models`; commit-attempt formal replay and SQLite settlement tests. |
| Suggestion start claims the exact selection before context retrieval. A second request cannot extend, replace, remove, or retire it during that gap; the same request key resumes, expired claims clear at queue mutation boundaries, and job attachment consumes the claim atomically. | `ClaimWorktreeSelectionStart`, `worktreeSelectionStartClaimActiveTx`, and `CreateWorktreeJobAndReplaceQueueEntry`; 30-second claim lease. | `TestQueuedSelectionCannotBeExtendedDuringSuggestionStart`; `TestWorktreeQueueStartClaimExcludesOtherStartsAndRecoversExpiredClaim`; `TestWorktreeQueueExtensionRecoversExpiredStartClaim`; `TestWorktreeQueueStartClaimFencesReplacementAndRemoval`. |
| One active path has one queue owner per repository. Overlap is refused transactionally; revision conflicts do not silently overwrite another tab's change. | `ensureWorktreePathsAvailable`, expected revision/head checks, UI rebase only for known CAS conflicts. | `TestWorktreeQueueRejectsPathOwnershipConflictsTransactionally`; `stageConfirmation.test.ts`; queue-hook conflict/rebase cases. |
| The current commit head is first and exact. Only it may become `commit_pending`; it is bound to its snapshot digest and paths. Complete disjoint tails may also be staged, but they do not widen that commit. | `UpdateWorktreeQueueEntry`; `inspectQueueCommitReadiness`; private candidate index and precommit path binding in `App.tsx`. | `reviewjobs/worktree_queue_test.go`; UI `useWorktreeSuggestionQueue.test.tsx` multi-tail/head-readiness case; precommit owner tests. |
| Git index mutations are serialized per repository. Browser queue edits share a Web Lock with UI stage and unstage writes; suggestion admission remains independent per immutable selection and can proceed while an index write or another selection's inference is pending. | Browser repository mutation Web Lock; backend `RepoLock`; separate `StartQueuedSelection` request key and job link. | UI `useWorktreeSuggestionQueue.test.tsx` operator-path and concurrent-start cases; `stageQueue.test.ts` lock serialization; staged-message provider admission tests. |
| Starting AI work is an explicit operator action. A queue capture must be confirmed before its job starts; an ambiguous capture leaves the files saved for review and does not launch a second request. | `handleQueueSuggestionStageAndStartQuick`; `StartQueuedSelection` idempotency and exact digest validation. | UI queue-hook handoff regression and staged-message service idempotency tests. |
| Main-composer Quick enters the explicit `admitting` session state, then freezes the current staged manifest and admits its durable job without waiting for reusable-message, proposal, or Agent Manager context collection. Evidence review is a separate explicit flow. | `DraftSession.phase`; empty `collection_id` on Quick admission invokes `Snapshotter.Capture` before persisting the job; immutable `DraftInput` and request-key idempotency bind the admission to the captured digest. | `TestDirectQuickStartFreezesAndAdmitsWithoutCollectingRelatedEvidence`; composer one-click Quick regression. |
| Initial Deep suggestions include available immutable representative patches in the workflow input, including when the full file inventory exceeds the prompt bound. The scoped shell CLI is supplemental and cannot be a prerequisite for a useful draft. | `packageStagedMessageInput` selects captured complete patches for direct Deep; result validation binds each detail back to the durable snapshot. | `TestDirectDeepWorkflowInputHasNoSyntheticParentCoverage`; `TestDirectDeepLargeSelectionKeepsCapturedPatchesWhenInventoryExceedsPrompt`; `TestDirectDeepResultDecodesFromJobBoundEvidence`. |
| A failed read of a named immutable Git object cannot be recorded as a successful patch omission. The evidence page must fail retryably without advancing or crediting that file; a successful retry records a receipt bound to the same job, execution, snapshot and complete patch IDs. | `GitSnapshotter.EvidenceFile`; `ReadEvidence`; `RecordAdvisoryEvidence`. | `TestTransientImmutableBlobReadFailureDoesNotBecomeSuccessfulOmission`; `TestEvidencePageOmissionDoesNotIssueWholePatchCoverage`. |
| Every new suggestion investigation advances the browser session generation, so a commit that captured an earlier generation cannot retire newer collected evidence. | `useMessageSuggestions.collect`; `retireCommittedMessageSession` generation compare. | `keeps a newer collection when an earlier commit finishes`. |
| A lost commit response cannot advance the queue. `commit_pending` remains durable until the mutation owner or operator confirms success/failure; successful retirement atomically records the next stage-dispatch intent. | `markQueuedCommitPending`, `restoreQueuedCommitAfterFailure`, `RetireWorktreeQueueHead`. | `reviewjobs/worktree_queue_test.go` marker lifecycle and commit retirement tests; UI remount recovery tests. |
| No automated test in this workflow may run a real Git command or mutate a repository. | `api/internal/safetyadmission`, `make safety-admission`, fake command/snapshot/index seams. | `docs/internal/SAFETY-ADMISSION-REPORT.md`; focused queue tests use fake API/provider/index adapters. |

## Other Durable Operation Lifecycles

These contracts cover adjacent persisted state machines and use the same
generated-transition/replay rule. They are not prerequisites for the main
stage → suggest → commit flow.

| Invariant | Enforcement | Evidence |
|---|---|---|
| Proposals transition only from `open` to `committed`, `withdrawn`, or `superseded`; terminal proposals cannot reopen. | `internal/proposals/lifecycleflow/flow/flow.json` drives `transitionState`. | `make temporal-models`; `go test ./internal/proposals/...`. |
| A source-mirror apply can recover to `prepared` only when read-back proves no write; partial or uncertain outcomes remain `unknown`, and `applied` is terminal. | `internal/source-mirror/flow/flow.json` drives the SQLite store transition guard. | `make temporal-models`; SQLite source-mirror store tests and generated replay. |
| Push-recovery artifact state is persisted only through `preparing → prepared|failed`; damaged, unverified, and stale are observation results and cannot rewrite the retained record. | `internal/pushsafety/flow/flow.json` drives the preparation state owner. | `make temporal-models`; `go test ./internal/pushsafety/...` uses fake commands and pure lifecycle replay. |
| A collection-diff child moves from dispatch to an attached run, then reconciliation, and only then a terminal outcome; the aggregate remains active until every child settles. | `internal/baseline/collectiondiff/flow/flow.json`; baseline's pure child, aggregate, and standing projection functions remain the production owners. | `make temporal-models`; `TestCollectionDiffLifecyclePureOwnerReplay`; `TestCollectionDiffAggregatePureOwnerReplay` (no Test Genie/Git adapter). |
| Baseline capture settlement is fenced by identity generation and exact run ID; a retained deleted tombstone can reopen only through a later generation. | `internal/baseline/lifecycleflow/flow/flow.json` drives `TransitionLifecycle`; `Storage.UpdateLifecycle` serializes the transition with the identity record. | `make temporal-models`; baseline lifecycle formal replay and generation/tombstone owner tests. |
| A baseline identity captures within a monotonic generation, resumes an identical run in place, settles only for that generation and run, and retains deletion as a tombstone until a new capture advances the generation. | `internal/baseline/lifecycleflow/flow/flow.json` drives `TransitionLifecycle`; lifecycle writes are serialized with the durable record, and snapshot intents carry generation plus previous-run identity through restart/retry. | `make temporal-models`; `TestBaselineIdentityLifecyclePureOwnerReplay`; `TestSnapshotIntentRestoresLifecycleFence`; generated lifecycle replay (pure owner, no Git/Test Genie adapter). |
| Snapshot and diff intents settle once from pending; exact terminal replay is idempotent and conflicting outcomes cannot reopen or replace a terminal receipt. | `internal/baseline/{snapshotintent,diffintent}/flow/flow.json`; `SaveSnapshotIntent` and `SaveDiffIntent` validate transitions under their existing record locks. | `make temporal-models`; production-owner formal replays and storage terminal-rewrite regressions (no Git/Test Genie adapter). |
| Collection capture members keep deferred work pending and settle to ready/failed, with skipped/stale terminal outcomes retained for coverage compatibility. | `internal/baseline/collectionmember/flow/flow.json`; `Storage.UpdateCollectionMember` validates every status write through the generated transition owner. | `make temporal-models`; production-owner formal replay and terminal-rewrite storage regression (no Git/Test Genie adapter). |

## Performance Measurement Invariants

| Invariant | Enforcement | Evidence |
|---|---|---|
| Cache telemetry is bounded, path-free, and names its process lifetime; restart resets are observable rather than presented as durable history. | `RepoService.GetRepoStatusCacheMetrics`; rolling sample window in `api/repo_cache_metrics.go`. | `repo_cache_metrics_test.go`; typed API and CLI projection tests. |
| Percentiles use nearest-rank samples and are withheld below the declared thresholds: p95 below 20 samples and p99 below 100. Unknown samples and sample-window capping remain explicit. | `boundedMillis.distribution`; `MillisecondDistribution` typed response. | `TestBoundedMillisWithholdsQuantilesUntilSampleThreshold`; cap/unknown regression. |
| Status and paged-snapshot cache measurements do not imply all caches are instrumented or prove user-perceived speedup. | `GetRepoStatusCacheMetrics` scope and `TEMPORAL-FLOWS.md` limitations. | Git config-cache sensor remains open; live latency and throughput evidence remain separate. |
