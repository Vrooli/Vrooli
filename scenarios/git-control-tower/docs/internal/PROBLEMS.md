# Problems: git-control-tower

Known issues, tech debt, and deferred work for the git-control-tower scenario.

## Source mirror destination placement

The confirmed workspace-slice mirror now lets the operator choose a common
destination folder. The path prefix applies uniformly to the complete verified
closure, and the exact prefixed paths remain bound to the durable plan and
human approval. This is workspace placement only; creating a standalone Go or
JavaScript project for another ecosystem still requires an owner-defined
profile, transformation rules, and clean-build verification. The 13:41 agent
launch failures are separately traced to the old Workspace Sandbox socket
outage; socket health and receipt projection fixes are deployed, but do not
establish full-selection draft quality or queue throughput.

## Queue runtime recheck (2026-12-09 03:02 UTC)

The running GCT API reports healthy on build identity
`sha256:b429133cdc116b79b30041f84f2fa4b44e9d82f71848907744e8665163ab743c`;
the live UI serves the same hashed workspace and styles assets as `ui/dist`,
including the Queue + Quick affordance, work-ahead guidance, queue status,
and bulk suggestion controls. The API process is running the current
`api/git-control-tower-api` artifact.

Read-only SQLite inspection shows one repository queue at revision 32 with no
active entries. Its nine rows are all removed tombstones; the latest queue-row
update is Nov 26. The live staged-message metrics report 585 jobs, 58 failures,
307 unknown execution-start receipts, only two queue-to-attached-job samples,
and 275 unknown provider-start intervals. No queue-to-stage samples are
reported. All five complete provider-start timing samples belong to Dec 8;
five of that day's seven jobs have complete measurements, while earlier
attempts predate the timing receipt and must remain unknown. This does not
reveal which UI transition the operator attempted;
there is no persisted second-selection journey to diagnose. The deployment is
current, but queue use and end-to-end throughput remain unverified and the
operator's failure report remains the acceptance result. No queue mutation,
agent start, stage, commit, or Git command ran.

## Validation constraint incident (2026-12-08)

Two workspace inspections in this work accidentally invoked read-only
`git status --short` despite the active validation constraint that prohibited
all Git commands: one earlier continuation and one during the current
continuation. Neither invocation mutated the repository or executed a stage,
suggestion, or commit. Git commands were stopped after detection; all
subsequent inspection used filesystem tools. Both invocations are disclosed
as exceptions to earlier no-Git claims.

## Work ladder (2026-12-08)

- Scope: queue pipelining within OT-P1-002. W0 matches the current objective:
  `PRD.md` requires independent immutable follow-up selections, parallel Quick
  or Deep suggestion admission, tail staging while the active suggestion or
  private-index checks run, serialized Git index writes, and exact head-only
  commits. The broader operator objective and maturity plan impose human-only
  mutation and fake-only automated validation.
- W1 obligations: Business Health's native `ContractService.ValidateScenario`
  owner endpoint returned `PASSED` on 2026-12-08. W2's supported
  `vrooli scenario requirements validate git-control-tower --json` route also
  returned `PASSED`, with `prd_contract`, `requirements_registry`, and
  `intent_linkage` at L3/clean. Both reports retain the advisory
  `business_evidence_stale` warning because
  `coverage/requirements-sync/latest.json` predates the latest suite run.
- Implementation evidence retained for the reported defect: the queue hook
  tests and `internal/reviewjobs` and `internal/stagedmessages` packages pass;
  the latest composer suite passes 101 tests, with UI type-check and scoped
  ESLint clean. No live queue operation ran. The accidental read-only Git
  status command is recorded above. These checks prove modeled queue
  transitions and the corrected head-selection shortcut; they do not prove
  real provider capacity, cross-tab behavior, measured wait reduction, or the
  user's end-to-end workflow.
- Highest unverified rung: W3 runtime behavior. Read-only GETs now show the host
  earlier showed UI bundle `workspace-Bi9ZW7XT.js` and API build identity
  `sha256:c2514c0dfb32d335704a4f062a8fab7b4111d0a5972a7582e195f934fc47caad`.
  The supported restart recorded below supersedes those identities. Browser
  control is unavailable here, so visual acceptance, provider overlap, and
  measured throughput remain unknown. Automated validation must not stage or
  commit real repository files.
- Recheck after the 75-file Agent Manager failure: W0 still agrees with the
  current operator outcome. `PRD.md` explicitly requires parallel independent
  Quick/Deep suggestions, disjoint tail staging during analysis/checks,
  serialized index writes and exact-head commits (OT-P1-002), measured latency
  and unknown-preserving receipts (OT-P1-011), and confirmed ecosystem-fitting
  source mirroring (OT-P1-012). There is no scenario `DECISIONS.md`; prior
  accepted clarifications remain in the work record and this session did not
  introduce a conflicting product decision.
- W1 registry descriptions remain aligned with those PRD targets. Fresh
  `business-health validate scenario git-control-tower` and
  `vrooli scenario requirements validate git-control-tower` runs on
  2026-12-09 pass with the advisory `business_evidence_stale` warning. The
  latter is a structural/traceability gate and does not erase the explicit
  `failing` manual queue-throughput validation attached to GCT-OT-P1-002.
- W3 is still the first user-visible failure. The exact 75-file launch outage
  was a Workspace Sandbox pre-start socket failure; the managed-state socket
  fix and Agent Manager receipt recovery are now running on healthy builds
  `sha256:b429133cdc116b79b30041f84f2fa4b44e9d82f71848907744e8665163ab743c`
  (GCT) and
  `sha256:0de3fc5b7dc068637ecf5a0085aeb61b07555cc4d3136f45957c00515c1e75b8`
  (Agent Manager). This is not post-fix draft success evidence. The live UI
  serves the rebuilt selection-mode and Queue + Quick assets. No new queue or
  agent operation was started, so user-reported throughput remains failing.
- The visible desktop selection path is now also connected in one fake-backed
  interaction test through the actual `FileList` checkboxes, queue snapshot
  capture, Quick admission, and background stage dispatch. Together with the
  FileList suite, 68 targeted UI tests, TypeScript, and scoped ESLint pass.
  This closes a source-level test gap but remains simulated; it does not
  replace the still-failing manual runtime acceptance.
- Agent Manager's source default is `MaxStartingConcurrency=1`. Its dispatcher
  deliberately serializes the Codex startup window because concurrent starts
  previously raced shared Codex SQLite/rollout state. Current codec-pipe runs
  receive run-scoped `CODEX_HOME`, but the source still keeps the global
  startup cap at one; the effective runtime override was not read. This is a
  possible delay before child processes begin, not a proven cause of the
  operator's serial staging experience. Dispatcher enqueue returns immediately
  after admission, so this cap does not itself serialize GCT's workflow-start
  RPCs. Do not raise it without runner-specific burst qualification. The GCT
  fake provider test proves concurrent calls to Agent Manager admission only,
  not concurrent child-run startup or lower operator wait.

### Workflow admission no longer reconciles declarations per request (2026-12-09)

Source tracing found that every new GCT workflow start synchronously reconciled
the entire GCT declaration set before using the requested workflow. That pass
classified seven workflow sources, resolved their Prompt Manager references,
parsed and validated them, and activated the atomic batch. This repeated
whole-catalog and network work made each suggestion start depend on Prompt
Manager availability, even when Agent Manager already had an immutable active
revision.

`StartWorkflowExecution` now uses the active pinned revision directly. Only
when a GCT message workflow is absent from a fresh catalog does the first start
reconcile that declaration and retry the active lookup; Agent Manager startup
and the explicit declaration-reconciliation operation remain the normal source
and prompt freshness owners. A fake-backed regression sets `PROJECT_ROOT` to a
nonexistent path and confirms an already-active GCT workflow starts without
source access. This does not establish queue throughput or child startup
latency, and the fresh-catalog fallback still needs fixture coverage.

## Queue workflow still forces serial operator work (2026-12-08, 7:35pm)

- Operator report: “I still am not able to speed anything up because the whole
  process is flawed. I can only do one stage -> ai suggest -> commit at a time
  because the whole state machine and infra that's meant to allow me to do more
  safely in parallel is not functional.” This is direct W3 acceptance evidence
  that the queue objective is not met.
- Source paths exist for serial tail staging, concurrent independent suggestion
  admission, and head-only commit. Existing fake-backed tests cover those
  isolated contracts. They do not demonstrate that an operator can overlap the
  three lifecycles in the running app, nor that provider admission and queue
  recovery work under real timing and reconnects. The report therefore
  supersedes any inference that those source-level paths or tests establish
  working throughput.
- Keep the implementation objective at the operator workflow level: queue
  multiple independent groups, stage the next group while another group's
  suggestion is running, admit independent suggestions without waiting for
  prior provider responses, and commit reviewed groups in queue order while
  retaining exact path ownership. Find the first transition that blocks the
  operator's second group before changing behavior. No live queue, stage,
  suggestion, commit, or real Git operation was run to reproduce this report.
- Read-only runtime follow-up (2026-12-08 11:10 UTC): scenario status reports
  healthy API/UI on build identity `sha256:af2a5e56d939ca3fe21ae634d615d43ec1a13c15863c9fd3d4dd860dbc2abdf5`.
  The served UI bundle contains Queue + start Quick and Start all Quick; the
  typed metrics response still has 580 jobs, 579 terminal, 54 failed, one
  awaiting provider, and two queue-to-job timing samples. The active repository
  queue is empty and provider readiness reports open. This confirms current
  controls are deployed and provider admission is presently open, but there is
  no live queue activity to reproduce and these aggregate readings do not
  establish parallel execution or operator wait reduction. The API response
  also predates the new receipt-coverage fields in source. No queue mutation,
  stage, suggestion, commit, or Git command ran.
- Follow-up timestamp comparison: the running API command points to
  `api/git-control-tower-api`, built at 05:10:38 EDT. The active backend source
  changed later: `worktree_selection_lifecycle.go` at 06:13:54, `service.go` at
  06:21:51, and `metrics.go` at 06:24:27 EDT. Therefore the healthy runtime
  identity does not establish that these later queue lifecycle changes are
  deployed; the API binary is stale relative to the queue source. This is a
  concrete deployment mismatch that can explain why the live workflow still
  behaves serially, but it does not prove it is the only defect. A current
  candidate was built and fake-backed queue tests pass. Restart approval is
  still pending after the lifecycle restart was blocked by automatic review;
  no live queue action or Git command was used.
- Read-only log comparison during the current continuation: the running GCT API
  log contains queue-list reads but no `QueueWorktreeSelection` or
  `StartQueuedSelection` requests, so it still has no failed second-group
  transition to inspect. Older Agent Manager traces show GCT workflow runs
  enqueued with queue depth 1 and started within 0–34 ms; the global startup
  cap of one is a known serialization point, but those traces do not support it
  as the cause of this report. These observations strengthen the stale-runtime
  mismatch while leaving end-to-end W3 acceptance open.
- Current source audit: GCT `StartQueuedSelection` claims and advances each
  immutable job independently; it has no global provider-start mutex. Its
  blocking-owner regression verifies two distinct starts enter provider
  admission concurrently, but this is a fake-provider contract only. Agent
  Manager documents `MaxStartingConcurrency=1` for run startup while allowing
  already-running runs to proceed in parallel. Therefore startup admission is
  a possible wait component, not evidence that complete suggestion jobs must
  serialize. The shared browser-control tool is unavailable in this session,
  so the rendered operator path could not be inspected. No live queue action,
  stage, suggestion, commit, or Git command ran.
- Current continuation read-only check: loopback GETs to GCT health ports
  18710 and 21400 returned connection refused from this workspace. This does
  not establish whether the operator's host runtime is running. The supported
  Program Runtime CLI read routes also could not initialize because the
  environment denied its install lock under `~/.vrooli/state/locks`; repository
  source and retained evidence were used as the documented fallback. No
  restart or queue action was attempted.
- Recheck on the current runtime: `vrooli scenario status git-control-tower
  --json` reports healthy API/UI on build identity
  `sha256:938d67e2d45f51724f2fbd8ad6b93625c878499a82e46c89b19055db6843864a`.
  Read-only Connect calls return an empty queue at revision 32 and current
  aggregate metrics of 582 jobs, 581 terminal, 56 failed, and one awaiting
  provider. In the current API log, the only worktree-queue RPC observed since
  the latest runtime start is a queue read; there is no selection capture or
  queued suggestion start to diagnose. This confirms a healthy deployed build
  and idle queue, not operator path acceptance. Desktop/browser control is not
  offered by this session, so the rendered flow remains unobserved. No queue
  mutation, stage, suggestion, commit, or Git operation ran.
- Cross-layer source trace: GCT `stagedMessageAgent.Start` synchronously calls
  Agent Manager `StartWorkflowExecution`, then projects the returned workflow
  execution. Agent Manager creates the durable workflow and drives it inline;
  its workflow child launcher creates a run and calls `Dispatcher.Enqueue`,
  which returns after queuing rather than waiting for the Codex process to
  start. Thus `MaxStartingConcurrency=1` caps concurrent child-process startup,
  not GCT workflow-start RPC admission. Effective live config and first-process
  latency remain unknown; do not raise the cap without runner-specific burst
  qualification. A second request-path cost was found and removed: per-start
  whole-catalog GCT declaration reconciliation, including seven Prompt Manager
  reads, now belongs to Agent Manager startup or explicit reconciliation. No
  live start request or Git operation was made.
- Lock-scope audit narrows the GCT serialization boundary: `StageFiles` and
  `UnstageFiles` take the per-repository `repoLock` only around the actual
  index mutation; queue capture and `StartQueuedSelection` do not take that
  lock. Queue row edits take it only for their brief CAS/update. Therefore
  this lock should serialize index writes, not a complete stage → provider
  suggestion → commit cycle. Agent Manager's default single startup slot can
  delay overlapping workflow starts, but source permits already-running runs
  to overlap and no current per-start timing or effective runtime setting is
  available. Neither boundary alone explains the operator's observed
  whole-cycle serialization. The next useful evidence is a timestamped
  operator journey correlating capture, stage-lock acquisition/release,
  suggestion request/admission, Agent Manager queue depth/start, and commit
  readiness for two disjoint selections. No live queue action or Git command
  ran during this audit.
- Recheck after the API/UI rebuild (2026-12-08 16:57 UTC): process 437342
  still maps the old API inode built at 09:58 EDT (`/proc/437342/exe` resolves
  to the replaced executable marked `(deleted)`). The current queue
  store/state-machine source changed at 11:36 EDT; the process started at 10:32
  EDT. The supported build produced a new API executable and UI bundle at
  11:53 EDT, but did not update the live process. Focused fake-backed queue
  `reviewjobs` and `stagedmessages` package suites and the UI queue hook suite
  (27 tests) pass, and the static safety admission gate passes. These checks
  used fake-backed and in-memory fixtures; no live queue transition, stage,
  suggestion, commit, or Git operation ran. A scenario restart is required to
  expose the current API source to operator acceptance and is awaiting
  confirmation after a prior automatic review blocked the lifecycle action.
  This deployment mismatch explains why the latest API changes were not live;
  it does not prove that restart alone resolves the end-to-end workflow failure.
- Current continuation deployment probe (2026-12-08 17:45 UTC) strengthens that
  finding: the API health response reports injected build identity
  `sha256:938d67e2d45f51724f2fbd8ad6b93625c878499a82e46c89b19055db6843864a`,
  while `/proc/437342/exe` hashes to
  `7c8dfa1c73d6e95da88a2c1de3b8eb4563857d1d45ec650ee6b1be2848559a97`;
  the on-disk API hashes to `82cb57bbaf3736ebc1cf67a9a6a5fe194b6365860fb47b35c102208442eba22e`,
  and the latest out-of-tree source build hashes to
  `ba08581fd906835c5baf16b173826bba2f8329a1d3b9207df942350e4dd080b1`.
  The latest candidate contains the registered
  `SourceMirrorService/ListMirrorOperations` route, but the running process
  does not; its read-only Connect request returned HTTP 404. The API reports
  healthy and build identity `938d…`, so that identity is not proof of the
  executable's feature set. A read-only queue query still reports revision 32
  with no entries. Business Health's W1 recheck was not admitted because host
  memory PSI exceeded its 20% setpoint (25.30%); this is unavailable evidence,
  not a failed contract result. No queue mutation, stage, suggestion, commit,
  or Git command ran. Queue throughput remains open.
- Follow-up pre-restart and served-asset check (2026-12-08 17:53 UTC):
  `vrooli scenario deploy-report git-control-tower --json` reports source
  changes and API artifact state `running: replaced`; the lifecycle's current
  source fingerprint is `sha256:865c9585a1aa4c9828ae3e6e45bc0f861f0aa6e8d4632185590df0c0210d482f`.
  An out-of-tree candidate built with that exact embedded identity has SHA-256
  `0533726115a49b0ad4d7766b86daec6c365ef3e08ab9b4210d5d7119c9373768` and
  contains `SourceMirrorService/ListMirrorOperations`. The UI server returns
  `workspace-CSVyysqp.js`, byte-identical to local `ui/dist` (SHA-256
  `585e6ed41897677773a0630a0783355d430c8e263ab12336a7294457f48467f1`). The
  current-source out-of-tree UI build instead emits `workspace-Bn5o7tXF.js`
  (SHA-256 `307019877b218fdb9eb2e320cc9fa43cd17bfa752e9702f9029e74f224279945`)
  and a source-distribution chunk containing the operation-history and “Plan
  another copy” code absent from the served bundle. The served UI does contain
  the selected-file `Queue + Quick` markers, and the running API binary contains
  the base queue RPC names; this does not explain the serial-work report.
  Queue is still empty at revision 32, so no live two-selection trace exists.
  This confirms current-source deployment gaps for the mirror UX but leaves
  queue throughput root cause and acceptance open. No Git, stage, suggestion,
  commit, or queue mutation ran.

## Latest queue follow-up (2026-12-08)

- A race audit found that stage index mutation can complete before its queue
  state receipt is persisted. If work-ahead capture observes the first entry
  still `queued` while its paths already appear staged, it previously tried to
  prepend those same paths as a synthetic commit head. Queue path ownership
  rejects the duplicate, so the second group could fail to enqueue in this
  timing window. Work-ahead now excludes staged paths already owned by durable
  queue entries when preserving unrelated staged work. A held-lock regression
  proves the second selection appends without duplicating the head. A second
  held-lock regression preserves only unrelated staged files as the active
  head when the queue already owns part of the index. The queue utility and
  hook suites pass (44 tests), targeted lint/type-check pass, and
  the UI production build passes. These are fake-backed checks; live operator
  acceptance remains open.
- Corrected a contradiction in `docs/concepts/COMMITTING-MODEL.md` and
  `docs/concepts/ARCHITECTURE.md`: disjoint tails may be staged while the head
  is reviewed, while the private commit candidate remains head-only. The queue
  requirement and implementation intent are now described consistently.
- `pnpm test` ran the full UI suite because the package script did not scope
  Vitest to the requested files. All 92 files and 892 tests passed, including
  two-tail drain, concurrent suggestion admission, and desktop/mobile queue
  confirmation cases. These tests use mocks and do not exercise Git.
- The current supported scenario status reports healthy API/UI build
  `sha256:aacc5fbc0d095e0d7c474e94cd47630afed33dd7ee91862c8a83ed62e098c0c7`.
  The on-disk API executable timestamp is later than the queue lifecycle source,
  so the earlier stale-binary finding does not explain this runtime.
- Agent Manager reads and browser control are unavailable from this workspace,
  and the active queue is empty. No live queue transition, provider overlap,
  stage, suggestion, commit, or Git operation was observed. The operator's
  report remains the controlling acceptance evidence; source tests and healthy
  runtime status do not close W3.

## Generated binding drift blocked the current API build (2026-12-08)

- A fresh GCT safety-admission compile found that `repo_status_connect.go`
  referenced `SharedLoadRequests` and `RepoStatusPageCacheMetrics`, while the
  generated Go bindings still exposed the older `CoalescedRequests` response.
  The source schema already declared the current fields. The first owner
  verification reported 11 generated differences across GCT and
  system-monitor.
- Regeneration through the proto owner with
  `make -C packages/proto gen-code SCENARIO=git-control-tower` updated the GCT
  bindings. The subsequent full `make -C packages/proto verify-committed-gen`
  passed. `make safety-admission`, a clean-cache API build, and the fake-backed
  `reviewjobs`/`stagedmessages` tests then passed. The focused UI queue suites
  passed 54 tests. Temporary generation stores were removed.
- The fresh candidate is `/tmp/gct-api-queue-current-20261208` (SHA-256
  `7c78c8b80204a6065813da9998a25d19cc56debbf07113485403a21b47f33e8a`). The
  supported scenario `make build` then placed the same API binary at
  `api/git-control-tower-api` and rebuilt UI bundle `workspace-do6BklQ5.js`.
  The serving process still reports its original build identity and start time;
  no restart, live queue action, or Git command ran. This closes the source
  compile blocker only; the operator's serial workflow report and live
  acceptance remain open.

## Repository status-cache measurement (2026-12-08)

- Added process-local RepoStatusCache counters for requests, fresh hits, misses,
  requests sharing a singleflight load, loads, errors, and invalidated loads.
  Fresh-hit age and load duration use a 1,000-sample rolling window, preserve
  unknown/capped coverage, expose p50 when sampled, p95 at 20 samples, and p99
  at 100. The typed `RepoService.GetRepoStatusCacheMetrics` response is
  path-free and reports the API process start time; `repo cache-metrics`
  exposes the same sensor to operators.
- Validation: focused API tests pass under the race detector, CLI repo-domain
  tests pass, TypeScript type-check passes, scoped Buf lint passes, and
  `make safety-admission` passes. The current API candidate is
  `/tmp/gct-api-cache-metrics-candidate` (SHA-256
  `4c2e5c4020cdf262bfd65fdde6cc74ac8a837b7d0c3762cee73bfd49a6f42261`). No
  Git command or live repository operation ran.
- The paged-snapshot cache now has corresponding bounded counters and snapshot
  age observations. Remaining scope: Git config cache instrumentation is not
  included; counters reset on API restart; no production latency or operator
  speedup is claimed. The running API remains older than the current source,
  so it does not serve these sensors or the later queue lifecycle changes yet.

### Current cache runtime sample (2026-12-09)

The later GCT API process started at 23:07 UTC on build identity
`sha256:51cc8bb21393ca3fe21ae634d615d43ec1a13c15863c9fd3d4dd860dbc2abdf5`,
and its read-only cache endpoint now serves these sensors. At 01:24 UTC it had
6 status requests, 2 fresh hits, 4 loads, and 1 load error; measured load time
was p50 5.0 s and max 9.7 s across four samples. The page-snapshot cache held
about 42.9 MB, reused its snapshot twice, and served 346/346 continuation
requests from cache. This confirms the instrumentation is live and the page
continuation path is effective for this session. The uncached status-load
latency is a candidate for stage-level measurement, but four samples do not
identify which command or phase dominates and are insufficient to justify a
semantic change to Git status enumeration. No repository-status request or Git
operation was issued for this observation.

## Terminal job duration metrics

- OT-P1-011 asked for terminal job duration p50/p95/p99, but the durable
  metrics API only exposed a sample count and total milliseconds. The API now
  reports a bounded distribution over the 1,000 most recently completed jobs,
  with unknown and capped counts. p95 and p99 use the same minimum sample
  thresholds as queue timings; negative/corrupt duration records remain
  unknown instead of being coerced to zero. The CLI preserves withheld
  percentiles as `unavailable`.
- Evidence: staged-message metrics tests, API projection tests, CLI report
  test, and `make safety-admission` pass. The protobuf owner generator and
  `verify-committed-gen` pass. Go's implicit VCS stamping is disabled in the
  proto Makefile, and all Go cache/temp output was redirected to `/tmp`; no
  real Git operation ran.

## Live staged-message telemetry is stale and materially sparse (2026-12-08)

- The read-only `git-control-tower message metrics --json` response observed
  580 jobs (579 terminal), 54 failures (9.3%), 34 failures with no stored
  error code, one job awaiting provider, and only two queue-to-attached-job
  timing samples. At that time the response omitted terminal-duration
  quantiles and the running API reported build identity
  `sha256:c2514c0dfb32d335704a4f062a8fab7b4111d0a5972a7582e195f934fc47caad`.
- Current `reviewjobs` and `stagedmessages` packages pass uncached, the safety
  admission gate passes, and a current API candidate is built at
  `/tmp/gct-current-api-candidate` without VCS metadata. No restart or Git
  operation ran. A restart would expose the missing sensors, but would not
  retroactively classify legacy failures or make the two queue timings
  representative. Retain those records as unknown until their evidence is
  inspected; do not infer classes from aggregate counts.
- These aggregate metrics do not isolate stage wait, provider admission, model
  execution, or operator delay. They cannot establish throughput improvement.
- Added durable retry lineage (`retry_of_job_id`, `retry_lineage_known`) for
  ordinary message retries and queued-selection retries. Metrics distinguish
  actual retry jobs from same-key idempotent duplicate requests, calculate the
  fraction of retry-eligible failed/paused jobs that were retried, and retain
  legacy lineage as unknown. Token/cost totals count only known receipts; start
  receipt and ambiguous-owner coverage are explicit. Full `reviewjobs` and
  `stagedmessages` package tests pass. Scoped GCT proto lint passes, and the
  proto-health compatibility analysis reported no breaks; that analysis used
  the real Git merge base and is inadmissible under this task's validation
  constraint. Repository-wide proto lint is blocked by existing diagnostics
  in unrelated schemas. The live API still serves an earlier build, so these
  new metrics have not been observed against its durable database. Cache
  hit/freshness metrics and stage/provider/operator latency decomposition are
  still absent.
- Validation boundary incident: I invoked `proto-health impact scenario
  git-control-tower`; its output confirms it compared against the Git merge
  base, so that check performed a read-only real-repository Git operation and
  violated this task's no-real-Git constraint. It did not write repository
  state. Do not use that check as admissible validation evidence for this goal;
  future checks must stay on fake fixtures, scoped Buf lint, and owner
  generation that does not inspect the real repository.

- Follow-up: the supported `make restart` rebuilt API and UI and reported a
  healthy start. Read-only API and UI health now share build identity
  `sha256:af2a5e56d939ca3fe21ae634d615d43ec1a13c15863c9fd3d4dd860dbc2abdf5`.
  The refreshed metrics include all 579 terminal durations (p50 28,922 ms,
  p95 248,387 ms, p99 601,341 ms), while queue-to-attached-job timing remains
  at two samples and the 34 historical unclassified failures remain unknown.
  The served UI bundle `workspace-D9OPkYyv.js` contains the Quick/Deep bulk
  controls. No queue, stage, commit, or Git operation was run. A live operator
  journey and measured throughput are still required to close the queue report.

- The source `message metrics` CLI report previously omitted active queue age,
  capture-to-first-stage, and capture-to-suggestion-job timings even though the
  API supplied them. The human-readable report now prints samples, unknown and
  capped counts, and available quantiles. Its focused fake-data test passes.
  A `/tmp` CLI candidate and, afterward, the refreshed installed CLI read the
  live API and confirmed 0 first-stage samples, 2 suggestion-job samples, and
  0 active selections. No queue mutation or Git operation was performed.

## Queue still needs live operator acceptance (2026-12-08)

- The operator reports that work remains limited to one stage → AI suggestion
  → commit cycle at a time, so queueing has not increased throughput. The
  source-level path now covers multiple disjoint tails being captured while a
  prior tail stage is in flight, serial tail staging, head-only commit
  readiness, and concurrent Quick suggestion starts while the head job remains
  active. The regression also caught and fixed an auto-append path that could
  create a new group without showing the confirmation once staging had locked
  the previous group.
- Fake-backed queue hook suite (20 tests), UI type-check, and scoped ESLint pass.
  No live queue operation or Git action was used. These checks do not establish
  that the operator can reproduce this flow in the running app or that provider
  admission/capacity improves throughput. Keep this report open until that
  exact live sequence is observed safely.
- Further source audit found a concrete main-composer defect: its “Start next”
  shortcut selected the first startable queue row without excluding the active
  staged `HEAD_TO_INDEX` commit head. The follow-up queue correctly excludes
  that head, but the composer shortcut could start work for the current commit
  again instead of its tail. The shortcut now skips the active head, and the
  composer exposes explicit “Start all Quick/Deep” actions so parallel starts
  are available without leaving the commit flow. Focused composer tests,
  TypeScript, and scoped ESLint pass. This repairs a UI selection defect; it
  does not establish live runtime acceptance or provider throughput.
- During an attempted production build to `/tmp`, the `pnpm build -- --outDir …`
  invocation passed an extra separator and Vite wrote to its default
  `ui/dist`. The prior bundle was not saved separately. Read-only GETs confirm
  the runtime now serves `workspace-Bi9ZW7XT.js`, and that bundle contains the
  new queue controls. The API remains on its existing healthy build identity
  `sha256:c2514c0dfb32d335704a4f062a8fab7b4111d0a5972a7582e195f934fc47caad`;
  no restart occurred. No queue/stage/commit action ran. This was an unintended
  live UI update while the prior explicit apply request was still unanswered.
  The queue fix is in the live frontend now, but no browser journey, API/provider
  concurrency, or operator throughput evidence exists. The currently served
  bundle is preserved at `/tmp/gct-ui-queue-served-backup`; a corrected direct
  Vite build to `/tmp/gct-ui-verified-out` reproduced the same bundle without
  writing to `ui/dist`. Future isolated builds must call Vite directly with
  `--outDir /tmp/...`.

## Post-commit queue handoff recovery (2026-12-08)

- Follow-up on the 7:35pm operator report: the supported restart initially
  could not be attempted safely because `/health` called `ResolveID`, which
  invokes Git. The health handler now reads the active repository record
  directly and checks its `.git` metadata through the filesystem only,
  including linked-worktree pointer files. Focused fake-backed tests prove the
  handler does not call `RevParse` or `ResolveRepoRoot`; the API/UI build and
  `make safety-admission` pass with implicit Go VCS stamping disabled.
- `make restart` initially failed before replacing either process because
  the Vrooli CLI could not create
  `~/.vrooli/state/locks/cli-install-scenario-git-control-tower.lock`
  in the read-only runtime state directory. A later supported restart completed
  after the CLI was installed; it reported a healthy start and matching build
  identity. Sandbox CLI status and instance inspection report process references
  absent, but host-visible systemd status shows the runtime supervisor active,
  and host-visible GETs to API and UI `/health` return healthy with that same
  build identity; API uptime exceeded ten minutes. The sandbox's process view is
  therefore incomplete, and its stopped verdict is not evidence that the host
  runtime exited. These health-only reads did not invoke Git. No queue operation
  or real Git operation was run.

- The queue had a crash window after a committed head was durably retired but
  before the UI dispatched staging for the next queued head. On remount, the
  first row was merely `queued`; existing recovery intentionally waited for a
  staged/commit-pending head, so the work-ahead pipeline could stop silently.
- The queue now persists `stage_dispatch_entry_id` atomically with committed
  head retirement. The UI resumes only when that ID still matches the first
  queued entry. Confirmed stage, stale, and removal transitions clear the
  marker; failed staging stays explicit and retryable. This avoids inferring a
  post-commit handoff from an unstaged former head. The additive SQLite
  migration defaults legacy repositories to no pending dispatch.
- Evidence: store restart and migration regressions pass; the UI remount test
  proves the exact marked selection is resumed. Focused queue UI tests (50),
  full `reviewjobs` and `stagedmessages` packages, API build, UI type-check and
  lint, `make safety-admission`, production UI build, and full proto generated
  artifact verification pass. Tests used fake stage/provider seams and SQLite;
  no Git operation was run.
- Limits: current live runtime has not been restarted, so live browser behavior
  is unconfirmed. The initial UI bundle remains about 1.45 MB before gzip, and
  provider capacity, cross-tab coordination, and production latency remain
  unmeasured.

- Follow-up state audit found that a persisted post-commit stage-dispatch
  intent remained set after its target entered the explicit failed state. The
  store now clears that marker on failed, stale, or staged outcomes, keeping
  recovery intent aligned with the row that needs operator action. A focused
  SQLite regression covers the failed transition. The UI still requires a
  live restart and browser journey before the operator can confirm the
  work-ahead flow is fixed in the running scenario.

## Durable source-mirror lifecycle alignment (2026-12-08)

- The mirror store previously used compare-and-swap but accepted arbitrary
  `from -> to` state changes. Its contract diagram also described plan and
  drift outcomes as durable operation states, although the API only persists
  `prepared`, `applying`, `unknown`, and `applied`.
- The store now validates the durable graph centrally, requires every new
  operation to start prepared, allows an interrupted no-write apply to return
  to prepared only after read-back, and prevents an applied operation from
  reopening. The model distinguishes durable states from refused or stale
  plan outcomes.
- Evidence: focused store graph/recovery tests and the fake API test proving
  human confirmation before writes pass. No Git operation was run. The broader
  Business Health receipt remains stale and full scenario integration evidence
  remains open.

## Source mirror now fails closed on unresolved dependency closure (2026-12-08)

- The destination UI/API previously allowed a human to acknowledge unresolved
  source obligations and apply an otherwise verified file plan. That contradicted
  OT-P1-012's complete-closure requirement and source-ramp's fail-closed
  assembly contract.
- GCT now refuses both confirmation and application while unresolved closure
  obligations remain, including on durable recovery operations and requests
  carrying the legacy acknowledgement field. The plan remains inspectable, but
  the operator must resolve closure and produce a new verified export. External
  runtime requirements remain explicit.
- Fake-backed API/UI tests, the pure-filesystem source-export suite, TypeScript,
  scoped ESLint, and `make safety-admission` pass. No Git command or external
  destination write ran.
- A later documentation audit found two normative descriptions still claimed
  operators could acknowledge unresolved closure: the committing model and
  source-distribution integration guide. The implementation and OT-P1-012
  already reject that path. Both documents now state that unresolved closure
  blocks confirmation/application and that the legacy acknowledgement field
  cannot waive it. Historical progress entries remain historical records.

## Go validation implicit VCS inspection (2026-12-08)

- Go's default `-buildvcs=auto` stamped the first rebuilt API artifact with
  `vcs=git`, a revision, and `vcs.modified=true`. This metadata collection may
  inspect Git state even though the build command contains no Git invocation.
  It did not perform a repository mutation, but it violated the intended
  no-real-Git validation boundary.
- GCT's Makefile now exports `GOFLAGS` with `-buildvcs=false`, covering its
  build, safety gate, and Test Genie unit command. The current API artifact was
  rebuilt through this setting; `go version -m` confirms it contains no VCS
  metadata. The safety admission gate, full `reviewjobs` package, and focused
  fake-backed mirror lifecycle tests pass with VCS stamping disabled.
- Direct Go commands outside the GCT Makefile must still set
  `GOFLAGS=-buildvcs=false`. The scenario restart remains unverified because
  its readiness health check invokes read-only `git rev-parse` against the
  active repository.
- Earlier Go builds/tests in this work preceded the flag. Their test code was
  admitted by the static gate and used fake Git seams, but Go's own
  `-buildvcs=auto` may have inspected repository state while building those
  binaries. Treat prior "no Git" notes as no test-invoked or mutating Git
  operations, not proof that the Go toolchain made no read-only VCS query.

## Work-ahead queue verification update (2026-12-08)

- Re-read the operator brief and revalidated the current source path after the
  7:35pm report. The hook tests confirm that while a staged head's suggestion
  remains pending, independent tails drain through serialized stage writes and
  tail suggestions can be admitted concurrently. This is mocked/source evidence;
  it does not prove the running scenario serves the current build or that a live
  browser journey now feels correct.
- Safe evidence: a fresh rerun passed 43 focused UI tests across the queue hook,
  queue state, and queue group controls; `make safety-admission` also passed.
  Earlier focused evidence covers the broader 49-test UI set, full `reviewjobs`
  and `stagedmessages` Go packages, UI type-check, scoped ESLint, production UI
  build, and selector check. No Git executable or real repository operation
  was used.
- A fresh `make test-unit` attempt stopped before Test Genie execution because
  its CLI refresh could not create
  `~/.vrooli/state/locks/cli-install-scenario-test-genie.lock`
  in the read-only runtime state directory. The configured admission gate was
  run separately and passed; the Test Genie unit phase remains unverified.
- The Business Health validation attempt failed before validation because CLI
  refresh could not create its install lock at
  `~/.vrooli/state/locks/cli-install-scenario-business-health.lock`
  under the read-only runtime state directory.
  The current requirement descriptions were inspected against `OT-P1-002`, but
  the owner gate remains unverified; do not treat manual text comparison as a
  passing W1 result.
- Production build analysis found roughly 1.45 MB of eager JavaScript before
  gzip (`styles` 954.6 KB plus `workspace` 496.8 KB; about 397 KB gzip) and a
  Mermaid import split warning. The Markdown preview remains lazy, but first
  load is still a performance debt.
- GCT was not restarted. Confirming the user's live workflow requires an
  approved runtime restart after this source/build review. Until then, report
  only source-level queue evidence; live behavior, cross-tab recovery, provider
  capacity, measured latency improvement, and restart recovery remain open.

- Runtime comparison now identifies a likely stale API deployment: scenario
  status reports the API process started at `2026-12-08T05:48:13Z`, and the
  scenario API executable was last built at `2026-12-08 05:47:58Z`; the current
  queue store source was modified at `2026-12-08 07:14:50Z` and the current
  mirror store at `07:22:31Z`. The current UI bundle was also rebuilt at
  `07:10:46Z` (all timestamps UTC). The scenario status says healthy, but the
  UI port refuses connections from this workspace, so served build identity
  and actual browser behavior cannot be inspected here. A current API build
  to `/tmp` passes.
  The available evidence strongly indicates the running API predates the
  latest source; live queue behavior remains unverified because this workspace
  cannot reach the UI port and the supported restart readiness check invokes
  Git against the active repository.
- The supported `make build` target has now rebuilt the current API executable
  and UI bundle successfully after redirecting Go's cache/temp paths to
  `/tmp`. The UI build still reports a large initial payload (about 1.45 MB
  raw / 397 KB gzip for the main workspace and styles) and a Mermaid
  dynamic/static import warning. A lifecycle restart is not safe under the
  current no-real-Git validation constraint: the registered `/health` handler
  calls `git rev-parse --is-inside-work-tree` for the active repository.
  Therefore the running process remains old and live queue behavior is still
  unverified.

## Work ladder — queue admission and source export integrity (2026-12-07)

- The operator reported that the queue still forced one stage → suggestion →
  commit cycle at a time. The prior fix addressed provider admission and
  suggestion concurrency but missed a separate wait: automatic staging held the
  per-repository browser lock through the stage request, and queue capture waited
  on that same lock. The operator re-reported the failure at 7:35pm. Queue
  capture now tries the lock without waiting; when staging owns it, a disjoint
  selection is appended as a new immutable group, never by extending the active
  stage manifest. Server transactions continue to enforce path ownership, and
  the dispatcher drains appended groups after each confirmed index write.
  Fake-backed queue-hook tests cover append behavior on lock contention. The
  earlier queue-dispatch regressions still cover suggestion-time work-ahead; a
  live UI journey, cross-tab recovery, and measured reduction in operator wait
  remain unverified. A blocking fake provider proves distinct queued selections
  can enter provider admission concurrently with separate durable jobs. The
  commit boundary stays isolated through a path-scoped private index and exact
  reconciliation. Provider capacity and process-restart behavior still need
  evidence.

- Queue performance was previously visible only through total advisory-job
  duration. The metrics endpoint now records active queue age and durable
  queue-insertion-to-first-stage receipts across repositories. p95/p99 are withheld
  below declared sample counts; legacy timestamps remain unknown, and the
  queue-to-stage sample cap is explicit. The stage timer starts when the
  immutable selection is durably inserted, after capture. This enables measurement of queue
  behavior but does not prove reduced user wait or production improvement.

- The current user instruction authorizes a full design review and calls out
  overlapping queued work plus selected-source distribution to another repo.
  The PRD's
  `OT-P1-002` requires immutable follow-up selections and concurrent suggestion
  work; it does not define overlapping index writes. The operator clarified
  "mirror" as a one-way export of a selected scenario plus its dependency
  closure, then chose to apply it to a selected destination repository after
  explicit confirmation. The monorepo remains canonical. Source-ramp and SDA
  own closure, policy, artifact, and verification; GCT owns target mutation
  authority and exact destination read-back. This is source materialization,
  not history sync or publication. The existing source owner supports scenario
  targets, not generic resources; do not widen without a closure-owner contract.
- Independent localized W3 repairs against established commit/queue behavior:
  queued commits now require the staged path set to equal the frozen selection
  on both UI and API admission; a failed-precommit override remains bound to
  the repository it was reviewed against and receives a fresh exact intent.
  Commit audit failures now retain stable categories and safe summaries rather
  than persisting raw Git/hook diagnostics; a failed durable attempt write is
  explicitly classified as pre-mutation. Commit success now also requires the
  resulting Git tree to match the frozen candidate tree; a mismatch or unreadable
  result remains outcome-unknown. Reusing an intent ID with changed identity is
  categorized as conflict, not storage failure.
- Evidence: `pnpm exec vitest run
  src/features/commit-message/stageQueue.test.ts
  src/features/commit-message/commitRecovery.test.ts
  src/components/CommitPanel.test.tsx` passed (40 tests); `pnpm exec eslint`
  passed for the touched UI files; the stagedmessages exact-set Go test passed;
  targeted commit-attempt, fake-Git, audit-classification, tree-binding,
  amend-message-binding, and commit-identity parser Go tests passed (16 focused tests); the full
  `internal/reviewjobs` package passed with no Git subprocess in its test tree;
  `git diff --check` passed. These scoped checks used pure fixtures and did not
  invoke real Git. They do not certify W0-W2 or full scenario maturity.
- Source-ramp repair: assembly now rejects source bytes changed since closure
  capture and reserved-manifest path collisions; archive verification hashes
  each file against the manifest and requires an exact file set. Its focused
  `internal/source` tests passed using a temporary module file because Go 1.26
  requested module updates; canonical `go.mod` and `go.sum` were left untouched.
  Temporary module files were removed. The tests use temporary directories and
  the closure package contains no Git subprocess.
- Source artifact API: added `DownloadVerifiedExport`, requiring a persisted
  passing verification receipt and exact archive digest, revalidating a bounded
  byte snapshot, and streaming ordered chunks with a terminal digest. The
  `VerifyExport` path is now source-owned and rejects a caller override. Handler
  and archive package tests passed with temporary module/cache files and no Git
  subprocess. GCT now consumes the stream through its typed reader and checks
  offsets, bounds, terminal framing, and digest. GCT now verifies the exact
  archive manifest, privately extracts it, and creates a read-only target plan.
  GCT exposes a typed durable plan/confirm/apply API using policygate human
  intents and repository locking. Interrupted operations reconcile from target
  read-back; exact partial applications require a fresh confirmation to resume.
- The UI now exposes the mirror flow from verified distribution details: choose
  a configured destination repository and optional prefix, inspect the exact
  target identity and file plan, then confirm before writes. It blocks
  unverified artifacts and target conflicts, surfaces unresolved obligations,
  and restores a saved durable operation handle for status/recovery after a
  reload. Focused mocked tests, TypeScript, scoped ESLint, and the production
  build passed; the build retains an existing large-chunk warning.
- The mirror's durable operation status and destination receipt belong to GCT;
  source-ramp remains authoritative for the source artifact and its
  verification. The business-health owner workflow preview was applied; next,
  keep the target registry aligned with implementation and continue
  source-backed verification of mirror and queue boundaries. The
  business-health wizard initially failed because its CLI refresh lock under
  `~/.vrooli/state/locks` is outside the workspace write boundary. After
  requesting the narrow escalation, its owner workflow preview was reviewed
  and applied; generated `PRD.md` and requirements now preserve the queued
  selection behavior, safe validation rule, measurement scope, and confirmed
  scenario-mirror flow. The apply response retains a `business_evidence_stale`
  warning (the evidence snapshot predates the latest suite run); unsafe broad
  suites remain blocked, so this evidence is not represented as current or
  passing. The Plan Manager execution was recovered by invoking its installed
  binary directly; it is active in phase 1, "Admit safe work and reconcile
  the product contract."
  Its validation scope is scenario-local. The focused generated-protobuf
  check is owner-verified separately; shared-package baseline coverage for
  docs and packages remains unavailable through the phase's captured scenario
  oracle. The phase is not complete because broad test admission remains open;
  the owner PRD update is complete. The linked-worktree integration test, two
  real-index probes, and temporary-Git precommit hook test were removed. The
  candidate-security containment fixture now uses a recording Git runner and
  filesystem-only metadata. Status-pagination tests now use synthetic
  responses instead of temporary repositories. The staged-message immutable
  blob regression now uses in-memory blobs; patch rendering is pure Go and its
  focused tests pass. The Git-backed benchmark files were replaced by a
  synthetic page/cache benchmark. Remaining real-Git fixtures still block broad
  suite admission. See
  `docs/internal/SAFETY-ADMISSION.md` for the
  source-audited inventory and exact reason no broad suite was run.
  The staged-message snapshot, continuation, and queue-service checks now use
  an injected read-only Git command reader and filesystem-only content
  fixtures. The shared `fixtureGit` helper was removed, and the complete
  `internal/stagedmessages` Go package suite passes against those fakes. API
  integration fixtures and indirect runner paths elsewhere in the API remain
  unadmitted, so this does not certify the broader API suite. The
  API admission gate now parses test syntax, rejects direct Git launches and
  production-runner references, and runs as a prerequisite to the scenario
  `make test` target. At this earlier checkpoint the gate failed closed on
  the release desk, staged-message Connect, browser status, push-safety,
  proposal, and recovery fixtures listed in
  `docs/internal/SAFETY-ADMISSION-REPORT.md`; no scenario suite was started
  then. The later releasedesk conversion made the static gate green. The
  proposal adapter now uses an injectable command runner and recording fakes
  drive full candidate preparation and successful publication, plus capture
  framing, filter path selection, file modes/symlinks, hook portability, lock
  retry, and publication success/lost-ack outcomes. The fake suite performs no
  Git operations; actual Git filter/hook/ref behavior and delegated Test Genie
  execution remain unverified. The
  live-checkout mutation benchmark is now synthetic:
  100 iterations measured 15,436 ns/op for presentation status and 1,621 ns/op
  for authorization snapshot, without a comparable baseline. The
  operator could not see the paired mockup; written interaction requirements
  remain the design authority until a visible review artifact is available.
  The GCT concept mockups are at `docs/mockups/source-mirror-workbench.html` and
  `docs/mockups/source-mirror-workbench.svg`.

### W2 evidence traceability (2026-12-07)

- W0 is coherent: the operator's objective is represented by the PRD targets
  for safe human authority, durable advisory jobs, queue concurrency,
  measurement, and confirmed scenario mirroring; PR/release connections remain
  explicitly future scope. `swarm-manager goals list` returned no goals naming
  this scenario, and no local `DECISIONS.md` exists.
- W1 `business-health validate scenario git-control-tower --json` and W2
  `vrooli scenario requirements validate git-control-tower --json` returned
  `PASSED`; the PRD, registry, and intent linkage are L3. The report lists 59
  requirements, 8 complete, and 0 unproven claims.
- Traceability W2 is at L2 (evidence-linked), not live-traced/findings-clean.
  `test-genie execute git-control-tower business --json` run
  `20261207-235334-1b42b09e` passed the business phase but emitted one
  `business_evidence_stale` warning: the requirements snapshot is from
  `2026-12-01T23:13:37Z`, before the latest recorded suite run at
  `2026-12-07T23:53:34Z`. The validator reports its internal evidence level as
  L3/clean alongside that warning; the traceability ladder requires a recent
  full-run snapshot for L3 and zero business findings for L4, so neither is
  claimed here.
- Do not refresh requirement status by editing snapshots or running a broad
  suite until the delegated Test Genie setup/execution path is audited and
  admitted under the no-real-Git constraint. The original Make-only preflight
  was bypassable through direct Test Genie calls. GCT now declares the static
  check as `unit.admission`, and Test Genie runs it before delegating its unit
  phase to Unit Health. Fake-backed runner tests cover this ordering; the
  direct owner-run remains unverified. The API runner still executes host
  commands with workspace filesystem and network access, so the full
  transitive/delegated audit remains open.
  On 2026-12-08, `make test` passed the static gate but expanded to Test Genie's
  default 29-phase suite. Run `20261208-000229-08ddff10` was aborted after
  58.6 seconds; unit and business phases did not start. This is not test or
  requirements evidence. The attempt demonstrates that the Make target is not
  equivalent to the configured API/CLI/UI unit roles. No unit test or real-Git
  test phase ran for this review.
- Next: close the transitive/delegated test-path audit, execute the full
  admitted unit suite through an explicitly scoped owner path, then rerun requirements report,
  `lint-prd`, and the Test Genie business phase. Until then preserve the stale
  snapshot as degraded evidence.

## Work ladder — durable commit-attempt telemetry (2026-12-07)

- The canonical scenario schema now owns `git_commit_attempts`; store startup
  migrates the four telemetry columns on legacy installations instead of
  creating a competing inline schema. Attempts retain stable failure code and
  stage, a bounded safe summary, and `mutation_ms`. The measured interval
  covers Git mutation and result read-back, not precommit or UI wait. Raw Git
  diagnostics and commit-message text are not stored in the attempt receipt.
- The repository-scoped attempt API returns this telemetry. Queue recovery UI
  can present the safe category and summary after an unresolved response, with
  the measured duration when available. A running row after process crash still
  has no automatic reconciliation against Git history; operators must continue
  to inspect history before retry. Production commits now use a private index:
  the repository lock is released for candidate security/precommit work and
  reacquired for HEAD and queue revalidation through mutation. A complete,
  disjoint later queue selection may remain staged during that work. The
  isolated-index and revalidation helpers have pure/fake-backed coverage, but
  production command behavior and lock release/reacquisition are not yet
  exercised through an admitted end-to-end API fixture. Crash reconciliation
  remains open.
- Evidence: focused Go commit-attempt/service/connect tests passed using fake
  Git runners and in-memory SQLite, including legacy-column migration,
  unknown-outcome persistence, repository scoping, and API telemetry readback.
  The commit-recovery UI tests passed (7 tests), TypeScript and scoped ESLint
  passed, and `make verify-committed-gen` passed. No real Git operation or broad
  scenario test suite was run.

## Corrected — workflow admission key binding and settlement sweep fairness (2026-11-12)

- Rung: localized W3 owner identity and queue fairness repairs. On first
  admission, the workflow owner response could identify a valid execution for
  the right owner/workflow but carry a different idempotency key than the one
  sent for the durable staged-message request. The adapter now rejects absent
  executions and mismatched keys before projecting a handle.
- A separate bounded-sweep issue remained after filtering undispatched rows:
  always selecting the newest 20 dispatched jobs could revisit the same
  nonterminal executions and never reach an older completed execution. Sweeps
  now rotate over stable execution-job IDs, keeping owner reads bounded while
  advancing on subsequent passes.
- Regressions first reproduced both cases with fake workflow/provider owners.
  Focused Go tests passed for matching and mismatched admission keys, legacy
  caller-proof behavior, unclaimed-row starvation, rotating settlement, and
  terminal result durability. No Git/index operation or scenario lifecycle was
  used.
- The sweep cursor is process-local and resets after restart; periodic passes
  continue from the beginning after restart. Terminal job retention remains an
  open storage policy question and was not changed without a defined recovery
  window.

## Open — terminal review-job retention policy

- Read-only storage audit found that `gct_review_jobs` has no terminal-row
  retention bound. Collection pruning does not delete collections referenced by
  staged-message jobs, and those durable jobs can retain bounded but large
  immutable inputs and evidence receipts indefinitely.
- This can cause unbounded database growth across repeated drafts. No deletion
  or compaction policy was introduced because the supported idempotency and
  recovery window, and which terminal records must remain inspectable, are not
  defined. Any future cleanup must preserve active/cancellable jobs and the
  agreed recovery window.

## Corrected — background settlement starvation and stale commit confirmation (2026-11-12)

- `Settle` previously applied its 20-row limit before skipping jobs with no
  execution handle or pending cancellation. Those unclaimable rows could
  permanently keep older dispatched completions outside every pass. The store
  now filters to dispatched, non-cancelling jobs before applying the bound. A
  mock regression reproduced starvation and now verifies terminal result
  durability.
- A pending commit preview could survive a repository switch. Confirmation
  then requested an intent for the old preview through the newly selected repo
  mutation. The dialog now disables approval when repositories differ, and the
  confirm handler re-fetches the preview before issuing an intent. Repository,
  operation, revision, or subject changes retire the stale preview and require
  a fresh review.
- Targeted fake-provider Go tests and mocked preview/dialog tests passed. No
  real commit or Git index mutation was used.

## Corrected — cross-tab queue snapshot loss (2026-11-12)

- Rung: localized W3 persistence repair under OT-P1-002. The queue remains a
  per-repository ordered snapshot, but writes now read and modify the latest
  snapshot while holding a same-origin Web Lock, so simultaneous appends/removes
  cannot overwrite a stale copy in browsers that support Web Locks.
- The active tab listens for `storage` events and refreshes its per-repository
  queue view when another tab changes the queue. Per-path ownership is resolved
  inside the lock from the latest stored queue.
- Fake lock regression interleaves two tab appends, then a remove and another
  append, and verifies both surviving groups and order. Repository isolation
  remains covered by the existing storage test.
- Limitation: browsers without `navigator.locks` use synchronous best-effort
  localStorage updates, which cannot guarantee cross-tab serialization. Queue
  writes are also serialized; this change does not claim a cross-tab lease for
  two tabs dispatching the same queued stage operation at once.

## Corrected — deep receipt capacity and exact staged subject (2026-11-12)

- Rung: localized W3 corrections under OT-P1-002. The fixed manifest bound is
  4096 files, so durable evidence receipt capacity must support that workload.
- Reproduced a valid format-4 read failing on page 257 because the shared job
  store capped all evidence receipts at 256. Raised the finite receipt ceiling
  to 8192, enough for one receipt per manifest file plus bounded overhead; the
  257 distinct-target regression verifies receipts and eligibility persist.
- The staging guard compared only for extra paths. With a cached applicable
  suggestion for `[a,b]` and current staged `[a]`, it still claimed the ready
  suggestion described the exact index. It now requires set equality and lets
  stale-subject recovery own both additions and removals.
- Simplified stage-batcher callback arguments into a named callback object so
  success, error, and settlement handlers cannot be confused by positional
  order.
- Validation: targeted fake snapshot/provider Go regression and focused UI
  message-session, stage-batcher, and queue tests passed. No Git operations,
  index writes, lifecycle actions, or broad tests were run.
- Cross-tab snapshot overwrite was fixed in the follow-up checkpoint above for
  browsers with Web Locks. Unsupported browsers and simultaneous cross-tab
  stage dispatch remain documented limitations.

## Corrected — direct deep result delivery and queued-stage retry (2026-11-12)

- Rung: localized W3 reliability corrections under OT-P1-002. The existing
  contract requires direct deep suggestions and retained follow-up selections.
- Backend review found that format-4 direct deep jobs were admitted and
  packaged without a parent, while result decoding still required continuation
  metadata. The decoder now accepts parentless output only for explicit direct
  deep jobs, verifies the evidence job binding, rejects fabricated parent
  metadata, and derives coverage from actual execution evidence. Continuations
  still require their successful parent and inherited coverage.
- UI review found failed queued-stage mutations only released the in-flight
  guard; they did not set the queue failure ID, leaving the persisted selection
  without its retry action. The stage batcher now routes mutation errors to the
  owning selection, which remains queued and exposes retry. The existing global
  mutation error remains the only toast.
- Mock validation: direct deep packaging/decoding and deep evidence regressions
  passed in the API package; 91 focused UI tests passed across four files;
  TypeScript and scoped ESLint passed. The production build was not rerun for
  this narrow callback change. No Git operations or lifecycle actions were run.
- Additional rounds found three adjacent failure boundaries. Switching
  repositories disposed a pending batcher and dropped its callback, leaving a
  stale dispatch lock; disposal now reports interruption and settles active and
  not-yet-started callbacks exactly once, so the still-persisted selection is
  retryable. A regression exposed and fixed missing settlement of callbacks
  queued behind an active request. Result projection now requires the durable
  result's idempotency key to match the owner execution. Random ID generation
  now returns a contextual error instead of panicking on entropy-source failure.
- Final mock validation: 98 focused UI tests passed across five files; fake
  owner idempotency/result projection, direct deep decoding, staged-message
  admission and injected entropy failure selectors passed. TypeScript, scoped
  ESLint, gofmt, JSON parsing, and production build passed. Build retains stale
  Browserslist and large-bundle warnings. No real Git operations, index writes,
  scenario lifecycle, or Test Genie run were performed.

## Corrected — history continuation overwrites an existing message (2026-10-22)

Operator: “It should only set the message if not already set, so that I can use
the ai suggest and also set a trailer, and the order doesn't matter.”

- Rung: localized W3 correction. The history callback called setCommitMessage
  with the entire continuation message. Both desktop and mobile use that callback.
  Recall found related staged-message work, with run reranking/source-ledger
  degraded; the observed setter directly establishes this cause.
- App now uses a functional update through mergeContinuationMessage. Empty or
  whitespace-only editors still prefill the historical continuation message.
  Existing editor text keeps priority; only the continuation references merge.
  Existing trailer parsing is reused by the history and AI merge paths, retaining
  custom/folded current trailers and deduplicating identical key/value references.
- Focused regressions cover existing AI title/body, empty editor, description
  without title, repeated/distinct references, and actual composer adoption with
  history first and AI first. Existing desktop/mobile history callback tests pass.
  Independent review caught parse/serialize stripping Markdown indentation.
  Corrected by appending only new references to original text and inserting into
  an existing trailer block before its terminal whitespace. No-op selection
  returns original text verbatim; added CRLF/indentation/whitespace regression.
  Final independent review found no remaining material issue.
  All 97 final focused tests, lint and type-check pass:
  `/tmp/gct-continue-final-focused.log`, `/tmp/gct-continue-{lint,types}.log`.
- Canonical make restart rebuilt and activated index-DNrFcF_O.js; API reports
  healthy/readiness=true. `/tmp/gct-continue-final-restart.log` and served HTML retain
  activation evidence. No staging command was issued. The final index comparison
  observes concurrent nutrition-planner changes; GCT index entries are unchanged.
  No model call or real commit was used for validation.
- Test Genie unit `20261023-005016-e58fe347` retains the existing global UI
  coverage failure: lines/statements 64.82%, functions 61.42%, branches 70.32%
  versus 85%. Its bounded diagnostic summary reports 651 tests passed; no full
  unit-green claim. This suite predates the final formatting-preservation fix;
  the final focused checks include it. Findings payload `/tmp/gct-continue-unit-findings.json`,
  925240 bytes, sha256
  `d9e807c26c25e216af6932dd0c4693a3013b1a83754bd388012992c79b83eac1`.

## Corrected — committed suggestion retained for the next staged selection (2026-10-22)

Operator feedback: “I accepted its proposal and committed with that. But then the
next staged suggestion still showed it there.” Screenshot: IMG_1836.jpeg.

- Rung: localized W3 session lifecycle defect under DESIGN.md's staged-message
  acceptance/commit contract. No maturity or unrelated contract gate claimed.
- Recall found related staged-message work; no evidence this repeats the prior
  budget/auth failures. Search run reranking and source-ledger recall degraded.
- H1 confirmed: UI commit success clears the editor but never retires the
  indefinitely cached suggestion session or browser job handle. The next Suggest
  reopens it; its staged-drift warning is correct. H2 (server returning an old
  result to a fresh collection) rejected for this path: hasWork bypasses Collect.
- Desired behavior: acceptance remains editable; confirmed UI success plus hash
  retires the completed session. Refusal, transport uncertainty, missing hash and
  ordinary staged drift preserve it. Active/unknown execution handles remain for
  cancellation/reconnect; server job history is not deleted or rewritten.
- Shared session ownership extracted from useMessageSuggestions into
  messageSession.ts. useCommit captures repository/session generation at dispatch,
  and retires only that generation. Both ordinary and skip-precommit commit paths
  already use this hook. New collection/reset generations guard late evidence,
  verification, adoption and persistence writes; retiring closes the drawer.
- RED: accepted owner result -> confirmed commit still displays suggestion
  standing, `/tmp/gct-1836-red.log`. Final focused regression covers navigation,
  fresh-client reload, failed/uncertain commits, unmounted composer, other repo,
  deferred collection/verification, newer collection and active/unknown handles.
- Independent review identified a pending-mutation repository-switch race and
  a default repository key normalization error. Fixed by capturing the original
  raw repository ID alongside the session, using it for cache invalidation and
  only normalizing at the feature session boundary. Added a deferred switch test
  and undefined/null/empty-ID table. Independent final review found no further
  material issue or justified additional refactor. The shared extraction removes
  duplicate session/storage ownership without a new persistence format.
- Final focused 122 tests pass across five affected files; lint, type-check,
  build and proto freshness pass. Evidence:
  `/tmp/gct-1836-final-focused.log`, `/tmp/gct-1836-{lint,types,build,proto-freshness}.log`.
- Scoped Test Genie unit `20261023-002435-524db039` remains failed at the existing
  global coverage threshold: lines/statements 64.79%, functions 61.37%, branches
  70.17% versus 85%. Owner evidence reports 68 test files / 641 tests passed;
  that summary alone is not a complete execution receipt. Findings payload
  `/tmp/gct-1836-unit-findings.json` is 925240 bytes, sha256
  `6b797a142d305a30ec7b6d9499f2cfee37d7dffdb1ce0a8bce289b5d7e7802ce`.
  The focused final checks include the last normalization correction; the shared
  checkout suite is not claimed to certify an isolated exact source snapshot.
- Activated with canonical make restart; API healthy/readiness true and UI
  serves index-CxE6pYqi.js. `/tmp/gct-1836-restart.log` and served HTML retain
  activation evidence. Index before/after comparison is unchanged. No real
  commit, model execution, staging or historical job mutation used for testing.
- Limits: this browser's successful UI commit lifecycle; external commits and
  cross-tab synchronization are not added. No new browser/BAS certification
  claimed for this state-only fix; regression uses the real composer and mutation
  hook with mocked owner responses.

## Corrected — completed investigation rejected without a visible cause (2026-10-22)

Operator reports repeated manual verification after IMG_1835.jpeg shows "No
completed suggestion" and the previous limited draft without a visible reason.
This is a scoped W3 correction under DESIGN.md's completed-child acceptance
target. Earlier isolated owner and mocked browser tests did not prove the whole
budget-settlement and message-acceptance path.

- Recall reused the previous identity correction; search-hub returned related
  staged-message skills/docs, with run reranking and source-ledger degraded.
- H1: the previous authorization failure recurred. Rejected by 15 real evidence
  receipts: complete 285-file inventory and 10 additional complete patches.
- H2: the workflow rejected an otherwise completed child. Confirmed: job
  `message-136f0b281360289d0b281031e9ed10c1`, execution
  `03731f67-87aa-4f77-be8d-c0b06011dce6`, child
  `2b6fbc48-d6f2-4e67-beaf-56611778c87f`. Child completed in ~73s;
  workflow reports budget_exhausted(tokens), 523731 > 262144.
- H3: failure diagnostics were lost. Confirmed: AM terminal reason contains
  code and budget_name but no message; GCT copied only message. Drawer puts
  diagnostics below the lengthy previous draft and uses generic failure copy.
- Secondary acceptance defect: completed output cites numeric file IDs as
  source_ids despite empty selected contexts. Strict decoding must continue to
  reject unsupported references; fix the generating contract, not the validator.
- Evidence: `/tmp/gct-third-failure-{execution,runs,trace,run,events}.json`.
  Backend, presentation and independent validation lanes own reproduction,
  fixes and cross-owner acceptance. Preserve staging, existing jobs and authority.
- Canonical accounting confirms 523731 = 94163 non-cache + 429568 cache-read
  tokens, versus 86988 context tokens; accounting is correct. Quick observed
  usage was 26563. The fixed declarations are quick 2.0.1 / 262144 tokens and
  deep 1.1.1 / 2000000 tokens. Existing $1/$2, time, call and child caps stay.
  No claim that every possible 4096-file investigation fits this finite budget.
- Independent predeployment catalog validation rejected an initially proposed
  4 Mi token ceiling with the unchanged $2 cap (`charge_budget_ratio`). Corrected
  to 2M within the existing charge ceiling. The new behavioral regression now
  resolves the real skill and calls the actual catalog validator before using
  a test-owned revision, so the engine helper cannot conceal this boundary.
- Budget regression failed on real completion behavior before the fix, then
  accepted observed usage and bounded followups while preserving genuine token
  exhaustion and complete typed end output. Terminal projection regression
  failed on the empty message and now preserves owner messages or typed budget
  meaning, including missing reason. Logs: `/tmp/gct-1835-budget-behavior-red.log`,
  `/tmp/gct-1835-reason-{red,green}.log`, and
  `/tmp/gct-1835-independent-final-owner-contracts.log`.
- Both generating skills and result schemas explicitly separate selected
  `contexts[].id` from stable integer file IDs and require empty source_ids when
  no context was selected. Strict normalization is unchanged. Added a permanent
  sanitized 285-file regression retaining the actual 26 prior / 10 newly read /
  29 claimed ID sets. Invalid source references, missing inventory and invented
  inspection fail; valid source-free whole synthesis passes with 29/285 detailed
  inspection. Exact retained replay found no further acceptance defect. Logs:
  `/tmp/gct-1835-retained-replay.log`,
  `/tmp/gct-1835-independent-final-replay-reason.log`.
- Cleanup deliberately removed a proposed redundant source-ID projection and
  feature flag. Existing contexts remain the single allowlist; retained input
  and lost-ack retry byte shape stay unchanged. Semantic JSON assertions replace
  string-format fallback logic. Two independent source reviews found no further
  justified production refactor. Prompt instructions are not model guarantees.
- UI has 81 focused passing tests and full lint/types/build. Served bundle is
  `index-B0CsW0IY.js`. Failure cause and technical detail now precede long prior
  drafts, with truthful failed/cancelled copy and an explicit legacy no-reason
  fallback. Mobile first fixture exposed its own missing successful-parent
  snapshot; restored the real owner response shape and enabled native fail-fast
  node settings, preserving all earlier checks. Corrected selected run
  `37b33751-22d1-40d4-bd67-ad40e860166f`, BAS
  `42824e2c-1c72-4cd0-b92b-b81f7c24a37f`, passed all 110 steps. SQL/file lease
  cleared with empty installation/heartbeat/cleanup errors and all four routing
  counters zero. Actual pixels reviewed. Browser transport remains fully mocked.
- Full affected GCT API/domain/policy checks passed; final full AM
  workflowruntime/catalog packages passed. Proto verifier passed. Scoped Test
  Genie unit `20261022-225532-8bbd164b` retains the existing UI test:coverage
  failure, 64.7% versus 85%; no full unit-green claim. Receipts:
  `/tmp/gct-1835-{gct-full,final-owner-packages,proto-freshness,unit-owner}.log`.
- Live model validation cannot be launched from this session: canonical own
  identity renewal reports identity_refresh_unavailable, its retained attached
  root is needs_review with expired owner proof, and identity-binding returns
  lease_unavailable. No credentials borrowed or stripped. Separate defect filed
  as `knw-1792709401363861686`; no authority-model change belongs in this fix.
- GCT canonical restart activated the API/UI, but independent readback correctly
  found old AM revisions and stale prompts. Supported explicit reconciliation
  returned 401 verified agent caller required. After a bounded owner read showed
  zero pending/starting/running children, canonical AM restart was chosen to run
  its existing startup declaration reconciliation. Final independent readback
  at 23:02:07 UTC confirms quick 2.0.1 / 262144 and deep 1.1.1 / 2000000,
  unchanged $1/$2 caps, exact source hashes and prompt_stale=false. Both APIs
  report healthy/readiness=true and UI serves B0CsW0IY. Receipt:
  `/tmp/gct-1835-final-live-activation-receipt.json`. AM also reports a startup
  workflow_accounting context deadline timeout while remaining ready; this is
  separate from successful declaration activation and must not be hidden behind
  the lifecycle's optional-resource warning. The same observable signature is
  already recorded in `docs/internal/delivery-reliability-research/follow-through/evidence/continuation-admission/am-workflow-accounting-timeout-20261020/README.md`;
  that is not proof of identical cause or completed recovery. Staged fingerprint
  is unchanged.
  No fresh live model output was obtained; that validation gap remains explicit.

## Resolved correction — missing workflow identity and misleading selection heading (2026-10-22)

Operator feedback (verbatim): 'It says "For all 285 staged files" at the top,
but then gives conflicting info later' (IMG_1832.jpeg).

- Screenshot explicitly reports evidence denied because it requires the owning
  verified workflow child. No new evidence; prior draft retained as LIMITED.
  This is a second real execution boundary failure, not merely count wording.
- H1: signed child identity lacks workflow_execution_id despite the run being
  workflow-owned. Trace latest retained execution, identity issuance metadata,
  request projection and exact evidence denial before changing security.
- H2: CLI transport omits or substitutes the correct verified child token.
  Compare retained invocation/environment ownership without printing secrets.
- H3: 'For all N staged files' is an unconditional selection label mistaken for
  verified draft scope. Reproduce LIMITED/blocked state and make selection
  heading neutral; preserve distinct whole/limited result standing.
- Expected: the actual owning child can read only its immutable inventory and
  selected patches. Unsigned/foreign/insufficient identities remain denied.
  No policy widening, fake execution coordinates, or borrowed credentials.
- H1 confirmed: latest job `message-dd3a5652f20602ebb1da2ee813d343dc`,
  execution `1e4ea155-75dd-476a-85d2-3890fa102dc5`, child
  `53c57a31-7ea0-4035-8681-6c9b81d152f6`, attempt
  `da4539e9-5528-42b5-9ecf-53ca2cd7f441`. The inventory command failed at
  21:35:09 UTC with the screenshot's exact child-identity denial; zero receipts.
  Saved child environment has the correct workflow coordinates. H2 rejected:
  verified read capability reached the handler, and issuer/REST/CLI metadata
  retain the coordinates. The shared provenance layer alone expected snake_case
  while canonical AM issuance uses workflowExecutionId/workflowNodeId.
- Validation gap: positive GCT fixtures fabricated the expected snake_case
  verified-claims map, while separate AM tests asserted camelCase issuance.
  Neither exercised their join. The new regression starts a real workflow,
  captures its issued runner credential, crosses owner verification HTTP and
  CLIUtilVerifier, then checks downstream verified provenance and read capability.
- Related trust repair is necessary at that same boundary: public VROOLI_
  environment labels previously entered signed workflow metadata without a
  durable membership check. Verification must reject unproven workflow ownership
  while preserving valid base authority. A private, persisted admission binding
  covers the first tool call before launch acknowledgement; historical genuine
  children use the retained attempt's exact run identity. No new persistence
  owner or authority policy is introduced.
- UI header is neutral and LIMITED reason prominent; 79 focused cases,
  lint/types/build pass. Browser desktop passed; first updated mobile fixture
  reached the correct limited state but retained an obsolete footer expectation
  from its earlier failed-job variant. Corrected to adopt the explicit previous
  draft button; mobile rerun `211c0d7e-2ac1-45f2-9ce5-a055b2eabb88`
  passed (BAS execution `097a3cfd-28f2-40b5-ac5c-c088922973b3`). This was a
  fixture expectation, not product failure. Both SQL/file test leases clear
  cleanly. Actual mobile pixels show the neutral heading, 26/285 detailed
  inspection, clear limited reason and reachable footer together.
- Identity correction passes real issuance→SQLite persistence→owner HTTP
  verification→CLIUtilVerifier→provenance under race. A genuine workflow child
  is admitted before launcher acknowledgement; missing/wrong private receipt,
  task, key, attempt and execution are denied. Historical foreign signed labels
  retain base read authority without workflow ownership. Acknowledged historical
  children and the actual continuation mint path remain accepted. Baseline and
  legacy grant verification use the same membership projection.
- Broad AM orchestration/domain run initially exposed two fixture assumptions:
  delegation asserted unbound labels in verified ownership, and a maintenance
  fence fixture used now-reserved workflow environment input. Updated fixtures
  preserve raw child-versus-parent label isolation, verified-proof requirements,
  Force rejection, scope/expiry/revocation, and the closed maintenance fence.
  Final full owner run passes (91.151s/.012s). No production workaround or
  weakened fence was introduced.
- Late pre-handle review found a second adapter mismatch: ordinary AM Get
  intentionally omits Input, but GCT used it to bind the immutable job before
  saving the execution handle. GCT now uses the existing explicit payload RPC,
  which supports running executions and the same narrow child read route.
  Corrected fake metadata responses reproduce this defect before the fix.
  Actual handler/routing tests and exact owner/key/input/digest binding checks
  pass. No additional API, scope, profile or persistence owner was added.
- Full final GCT API/domain checks pass; shared provenance/authn/identity and
  independent configured GCT authentication tests pass. Exact receipts:
  `/tmp/gct-workflow-identity-{race,full-owner-final,gct-final}.log`,
  `/tmp/gct-child-independent-realjoin.log`,
  `/tmp/gct-child-independent-prehandle-payload.log`, and
  `/tmp/gct-child-independent-actual-payload-handler.log`.
- Scoped Test Genie: GCT `20261022-214907-8c8ca6c7` dependencies passed; unit
  retains the same existing UI coverage failure (64.7% versus 85%). AM
  `20261022-214936-93c71af8` dependencies passed. No full-scenario green claim.
- Source is frozen after independent review and cleanup. Canonical AM and GCT
  restarts completed; both health endpoints report healthy. UI serves
  `index-CiM8-mRS.js`; deep workflow 1.1.0 remains active with matching source
  hash and current resolved prompt. AM's optional-resource degraded summary is
  pre-existing and separate from these healthy API/readiness checks.
- Final staging fingerprint is unchanged. Existing jobs and prior drafts remain
  intact. No new paid/live model invocation was made. Validation establishes
  real issuance, verified ownership and payload-access boundaries through joined
  and actual-handler tests; it does not claim new model semantic output.

## Resolved correction — whole-selection synthesis versus inspection (2026-10-22)

Operator feedback (verbatim): "I'm confused. I pressed the button to investigate the remaining changes and it looks like it just made an investigation that is the same number of files so like it shows the previous suggestion and then a new one and like I can see the mirror Rita showing like you know previous suggestions for the same you know staged files but it didn't actually like investigate the rest. It looks like an investigated either the same amount or you know like the same number of files but that doesn't make any sense.  And it says like 26 out of like however like 200 or something Files I'm red so it definitely looks like an agent didn't you figure out what's going on with the whole thing like I wanted to but also I don't want to necessarily be required to read all the files. We should be smart about how it's prompted like for example you know we could just give it you know the commands to see what files or stage or whatever but we can tell it to try to be smart about it and like you know like not you look at the whole thing if it's like over a certain size you know like if it you know, just look at the important files or you know things like that or like files a lot of changes or whatever you know that that could be like a strategy there I don't I don't think we need to be too prescriptive here but like like if it had to read all the changes every time you know that would be a lot of tokens. I'm gonna take a lot of time so I definitely want to be able to create. You know the suggestion for the whole thing which it still seems to be bugged about it even though I've been pushing you like a few times to get this working but at the same time, I still wanna emphasize that it you know has to be smart about this."

- Scope: bounded W3 correction under existing staged-message target; DESIGN.md
  whole-selection synthesis correction is authoritative for this feedback.
- Prior art: related implementation is present; search-hub returned advisory docs,
  deep skill and programs. Run reranking/source-ledger retrieval degraded.
- H1: the recent deep run's evidence tool failed or never obtained new evidence.
  Test retained job/execution/tool events rather than mocked results.
- H2: complete-patch inspection is incorrectly required for whole-selection
  message scope. Test prompt, result normalization and drawer semantics.
- H3: deep input hides full inventory and only offers sequential patch traversal.
  Test compact input and targeted access on large immutable fixtures.
- H1 confirmed from retained job `message-06cd680d8eb96b2a5c863fc39b0a12af`,
  execution `01cf8825-9fe2-4f86-9544-5aad6ab249b3`, child run
  `199a2e27-549a-4d21-a6a6-fe6b3ae82c9b`: the exact evidence CLI failed
  `permission_denied: verified staged-evidence read capability required`.
  Zero receipts, no new patches, prior title/body and 26 IDs repeated. Saved
  owner/profile scope ceilings included GCT read before the run; no scope
  expansion is required. Retained evidence: `/tmp/gct-reported-deep-*`.
- Root cause: PersonalLocalProvider rejected verified agent provenance with
  FailureInvalid. Shared authn intentionally projects agent authority only when
  human providers abstain with FailureMissing. The earlier transport fixture
  supplied a synthetic human provider that abstained and missed this deployed
  chain. Actual buildAuthenticationConfig plus typed evidence transport now
  reproduces the exact failure before the fix (`/tmp/gct-whole-auth-red.log`).
  The provider now abstains for verified agents; OS-human authority is never
  supplied to an agent. Invalid credentials, missing capability, unsigned
  workflow coordinates and foreign executions remain rejected.
- H2/H3 confirmed in source: whole-patch inspection was required for full
  message coverage, while deep input omitted the full inventory and forced
  sequential whole-patch retrieval. These are product and evidence-access
  defects independent of the live authentication failure.
- Implementation and activation complete. The configured-provider regression
  passes under race (`/tmp/gct-whole-auth-final.log`); invalid browser proof
  cannot be bypassed by a valid child. UI has 76 focused passing cases and
  full lint/typecheck/build; served bundle is `index-C1lfIoRa.js`.
- Canonical lifecycle restarts activated the matching deep workflow 1.1.0,
  active source hash matches the declaration and prompt_stale=false. AM's
  asynchronous scenario sweep completed without failed declarations; its
  pre-existing optional resource degraded standing remains separate.
- Selected Workflow Health run `8c4e7ac0-b3bd-4e08-a05e-7d8977b2d5f6`
  passed 2/2 served-browser fixtures, including whole-selection message scope
  with 34/285 detailed inspection, a mocked eight-file read count, no partial-message
  warning and explicit adoption. Desktop and mobile cancellation/failure/prior
  fallback remain covered. SQL/file lease cleared cleanly with all four routing
  counters zero (transport fully mocked). Actual desktop result pixels reviewed.
- Scoped Test Genie run `20261022-212147-ebd6b8c5`: dependencies passed; unit
  still fails its existing UI test:coverage threshold (64.7% versus 85%).
  This is not a green full-scenario unit gate. Evidence:
  `/tmp/gct-whole-testgenie-wait.json`, `/tmp/gct-whole-unit-owner.log`.
- Constrained 390×450 served-browser execution
  `b106b258-0c72-44ac-883f-9a0b308c8ba9` completed all 82 entries. Actual
  780×900 pixels confirm the footer action remains reachable while content
  scrolls; no native physical-keyboard claim. Its separate paired lease cleared
  with zero routed writes/primary bypasses and no heartbeat errors. The first
  attempt stopped before BAS admission because CLI rebuild was denied by the
  host memory PSI gate; after the canonical CLI refresh completed, this run
  passed. Evidence: `/tmp/gct-whole-keyboard-{execution,isolation,timeline}.json`.
- Final independent acceptance found no remaining scoped source or layout
  issue. Staged identity stayed unchanged. No new paid/model execution was
  launched. The original live failure was traced, while corrected authorization
  and provider contracts are proved in regression tests; semantic message
  quality is not certified by transport receipts or mocked browser results.

- Backend format 4 separates typed whole-selection/limited message scope from
  detailed inspection coverage. Whole scope requires complete immutable
  inventory delivery to the exact owning execution; it never requires all
  patches. Legacy formats 0/2/3 and retained same-key retries keep their meaning.
- The existing evidence RPC/CLI supports metadata-only inventory and targeted
  stable-ID patches. Inventory omits blob IDs and patches, performs no blob
  reads, and permits up to 256 entries within the requested byte bound. Absent
  or zero edit counts mean unmeasured. Patch requests remain at most 64 IDs,
  permit important inherited-ID rereads and retry only unreturned target IDs.
- Regression first: the prior format-3 continuation failed selective synthesis.
  Passing 285/4,096-file fixtures now use 2/18 inventory pages, maximum
  16,307/16,346 bytes, and exactly two targeted patch reads. Whole-message scope
  coexists with truthful 28-file inspection (26 inherited). Missing inventory,
  invented patch inspection and invalid targets are rejected. No-progress
  limited explanations preserve previous text; bounded target retries and
  persisted format-3 admission retries pass.
- Full API/domain/store tests pass (11.032s/6.744s/0.017s), final focused cases
  and full CLI tests pass, and CLI primitive evidence was owner-regenerated.
  Proto verifier passes artifact
  `bc6a6825b471a3bf6d2cc2cddaa12100adc155ac4da4f7fbecb0fa6109fbf8b6`.
  Receipts: `/tmp/gct-synthesis-final-focused.log`,
  `/tmp/gct-synthesis-final-api-domain.log`, `/tmp/gct-synthesis-final-cli.log`,
  `/tmp/gct-synthesis-final-proto-verifier.log`.
- Separate post-green functional and maintainability reviews corrected unknown
  edit counts, target completion semantics, neutral inspection facts appearing
  as uncertainty, and exact supported-format validation. Independent frozen
  backend review found no remaining material finding. Receipts prove delivery,
  not model understanding or message quality. No paid execution or lifecycle
  mutation was performed by this lane; root owns deployment/browser acceptance.

## Prior correction — partial result continuation and action icons (2026-10-22)

Operator feedback (verbatim): "Thanks this is definitely better. So from what I
saw, it said there wasn’t any evidence gathered so I pressed the thing to spawn
the agent and it looked like the agent was going for a little bit and then it
gave me this partial result. But there’s no course of action for getting a full
result. I can either just accept the partial result or discarded. I guess I don’t
see why it doesn’t let me spawn an agent to get the full result. Am I missing
something? Also, it looks like the primary buttons and all the text buttons and
stuff. They probably should have icons with them to just make it easier at a
glance to you understand what they do."

- Scoped W3 correction under GCT-OT-P1-002; target is the partial drafting
  follow-up in DESIGN.md. IMG_1831.png shows an agent draft covering only
  26/285 staged files with a single Use partial suggestion primary action.
- Prior art: reuse this session's bounded large-selection implementation and
  drawer acceptance. Search-hub found the staged-message workflow/skill and
  advisory operations; agent-run retrieval remains degraded, not proof of no
  prior runs. Preserve staging, existing drafts and durable jobs.
- H1: the UI hides continuation for successful agent results. Reproduce with
  a succeeded partial job; reject if a visible action starts expanded work.
- H2: representative input and compact output enforce a permanent partial
  ceiling. Inspect evidence packaging, skill decision table and schema; reject
  if all staged patches can be reached and fully covered in the current run.
- H3: no related source is being mistaken for no staged evidence. Compare
  collection copy with snapshot details; staged diffs remain primary evidence.
- H1/H2 confirmed in source and failing regressions: successful agent output
  hides the completion action; quick packaging and workflow output cap complete
  coverage at 64 file IDs. The initial 26/285 draft is not evidence that all
  remaining changes were investigated. A second identical Start reuses the
  original sampled admission rather than providing deeper evidence.
- Design choice: explicit parent-linked deep workflow and typed paged immutable
  evidence reads through the existing advisory owner. No new multi-run job
  orchestrator, unbounded prompt, coverage inflation or paid validation run.
- Independent hook review found empty-collection continuation reloads could
  lose frozen retry intent, and an unknown child status could allow a new run.
  Both require regressions before acceptance; retain original parent and exact
  continuation key while admission remains uncertain.
- CLI integration: parent-only `message start --continue-from` requires an
  explicit new key and snapshot; contradictory collection/context/note overrides
  are rejected before transport. `message evidence` returns one bounded typed
  page without following its cursor or launching work. Six focused HTTP tests
  and the complete CLI module pass. Primitive evidence regenerated through its
  existing owning test, never edited by hand.
- CLI review A checked explicit launch authority, frozen parent/digest/key,
  invalid argument rejection and typed caller transport. Review B checked
  bounded cursor/byte parsing, complete-page versus complete-patch semantics,
  JSON receipts and absence of automatic follow-up requests. No remaining
  material finding; the domain's stale expected command count was updated for
  the new evidence operation after the broader CLI suite exposed it.

- Backend continuation inherits the original note/context and full immutable
  subject. A new format-3 workflow pages recorded old/new Git objects through
  the existing Advisory owner. Its prior job remains independently usable.
  Whole-patch receipts are bounded checks in the same job row, atomically added
  without changing the lifecycle revision or invalidating Start's handle CAS.
- Agent reads require `git-control-tower:read` and the exact owning verified
  workflow. Before the execution handle is saved, AM's retained execution must
  match the owner, deep workflow key, original idempotency key, job and input
  digest. Human inspection creates no agent coverage receipts. Deep result
  coverage accepts only inherited verified IDs or whole patches supplied to
  that exact execution; binary, oversized, unissued or truncated content remains
  uncovered. Existing format-0/2 inputs and quick workflow remain unchanged.
- Fake-runner integration supplied 259/4,070 new whole patches for 285/4,096-file
  subjects before Start returned; same-key retries start one execution and old
  note/context/draft survive. Real scratch-Git regression changes staging after
  pinning old/new OIDs, returns the original patch and preserves the index.
  Binary, oversized-page and mode/rename metadata cases are covered.
- Full GCT API/domain/store tests passed (11.959s/5.711s/0.021s), plus independent
  evidence authorization transport under `-race`. Actual AM catalog/profile
  parsers and narrow-child read gate passed. Its real structured-value validator
  accepted the 4,096-ID maximum ASCII-field output at 38,933 bytes. Receipts:
  `/tmp/gct-deep-final-api-domain-store.log`,
  `/tmp/gct-deep-am-owner-validation.log`, and
  `/tmp/gct-partial-evidence-auth-test.log`.
- Post-green review tightened exact source-set comparison, original-note
  inheritance, final page-completion byte accounting, typed denial codes and
  exact lifecycle response handles. The deep contract skill now starts with
  16 KiB pages and requires smaller same-cursor retries after tool truncation.
  A server receipt proves CLI delivery, not model visibility or understanding.
  Ninety-six calls and token/time/cost bounds may still leave changes partial.
- The deep profile retains protected empty workspace writes and no autoapply;
  its only declared API scope is GCT read. Native localhost networking remains
  advisory where the existing runner lacks loopback enforcement. Live policy
  inspection found the configured AM Cloudflare owner has AM write but no GCT
  read in its delegated scope ceiling; canonical identity issuance would strip
  the new child read scope. Activation must resolve that owner-policy boundary;
  no ambient token substitution, grant widening or live paid run was performed
  by this lane.
- Root deployment correction: the existing exact Cloudflare operator binding
  scoped to `resources=["agent-manager"]` now also contains
  `git-control-tower:read` (16→17 capabilities). All subjects, resources, other
  scopes and other bindings remain unchanged; no write capability or audience
  was added. This necessary feature deployment is covered by the operator's
  authorization for GCT/AM changes. A private 0600 preimage backup was retained,
  and the candidate and installed policy passed `authn.FromEnvironment` and
  canonical scope resolution before lifecycle reload. Human-only consent
  issuance remains untouched. Post-restart serving-process configuration confirms
  its sole selected Cloudflare owner can delegate the evidence read.
- Final UI acceptance: 72 focused cases, full UI lint/typecheck/build pass.
  Bundle `index-CcsuLl4Z.js` is served. Workflow Health selected run
  `3af65b3f-2d7a-49c0-aa96-1989929ecfea` passed both cases: desktop 81 entries,
  mobile 92 entries, every entry successful. These prove adjacent partial-use
  and investigation actions, distinct parent-linked admission keys, full result
  adoption, cancellation/failure fallback, and safe previous-draft adoption.
  Actual partial/footer, cancelled/previous and desktop full-result captures
  were inspected. Executions: `93c24821-e2b3-4d6d-8e77-ef6b3d973e31` and
  `1e33b865-9111-4f2d-aa11-a2cc693fc7bf`. SQL/file isolation installed,
  heartbeated and cleared without error; all four counters zero because all
  POSTs are fail-closed mocked. No real drafting request reached either owner.
- The first browser attempt failed because repeated mock registrations are
  intentionally idempotent, retaining the earlier failed response. Distinct
  equivalent patterns fixed fixture setup without weakening assertions or
  changing product behavior. Whole-catalog workflow schema/observer-label debt
  remains separate from the passing selected execution.
- Scoped Test Genie `20261022-202944-dac1a5cb`: dependencies passed; unit failed
  on the existing UI coverage command (64.7% against 85%). Focused feature,
  API/domain/store, CLI and race checks pass; the full scenario gate is not
  represented as green. No threshold was weakened.
- Canonical AM and GCT restarts completed. The active deep workflow is 1.0.0,
  source hash `d36833a8efbed025e98080fc9b736670a45c9d934a77187e3a666d717c30ad6d`,
  matching the authored declaration. AM's startup owner scan performed activation;
  a direct declarations CLI attempt correctly rejected this session's expired
  identity. No borrowed credential, private signer or owner-session substitution
  was used. No live paid model execution or physical-phone qualification is claimed.
- First constrained-height Chromium run `207089c5-2e6e-4710-942c-8cd392c96d39`
  proved both footer actions fit at 390×450, but one asynchronous fixture wait
  missed the brief Stopping state after cancellation had already completed;
  91/92 entries passed. The fixture now holds nonterminal responses until the
  acknowledged Stopping check, then releases the terminal response. Assertions
  were retained, the registry regenerated, and no product code changed.
- Live post-restart reads also confirm the declared deep profile's source hash,
  sole GCT read scope, protected/noapply settings and resolved 16 KiB-page prompt
  match the authored assets. Runtime policy inspection verifies the reloaded
  exact owner binding's delegated read capability; it does not stand in for a
  paid live child-run or physical-phone execution.
- Corrected constrained-height run
  `5b5fdb0a-b8f3-44e0-ad0c-218ac411eb86` completed all 93 entries successfully
  at 390×450. Captures are 780×900 at scale 2; both primary and investigation
  buttons remain reachable while content scrolls. The fresh paired lease
  installed, heartbeated and cleared successfully with all counters zero.
  This also executes the final mobile fixture's acknowledgement-controlled
  cancellation sequence. Source UI/production bundle is unchanged from the
  passing desktop/390×844 runs; no physical keyboard claim is made.
- Closing independent review after browser acceptance found no remaining
  material UI/adoption/identity/coverage issue. Source formatting and scoped
  whitespace checks pass. The real raw staged-index identity is unchanged across
  all browser checks and lifecycle activation. All browser model responses are
  fixtures; no paid drafting execution or repository mutation was used.

## Delivered — drawer clarity and drafting admission (2026-10-22); physical iOS acceptance remains unverified

Operator feedback (verbatim): "The new drawer doesn’t look that great I feel like
it could look a lot more professional and polished right now it’s a bit messy.
Also I pressed the button to spawn an agent and it looks like I didn’t do anything
or if it did do something there is no indication of that from the UI. So seems
like you know just needs more polishing and testing and cleanup and stuff."

- Evidence: IMG_1829.png shows the 285-file subject, repeated explanatory blocks,
  531 ungrouped omission records, and a failed terminal job with
  `start message workflow: unauthenticated: 401 Unauthorized`. The image proves
  admission failed, not that a drafting agent ran. Prior work explicitly did not
  exercise live admission; this is a newly observed boundary failure.
- Scoped W3 correction under GCT-OT-P1-002, target in DESIGN.md. Work shape:
  bounded convergence task. Preserve real staging, message drafts, owner jobs and
  request keys; do not broaden grants or bypass authentication.
- H1: outbound GCT service credentials are stale or fail renewal. Test: trace the
  actual owner client and runtime identity standing, then an expired-credential
  fixture through the canonical refresh path. Reject if valid identity reaches AM.
- H2: browser operator authority is dropped or confused with service identity.
  Test: capture safe actor/grant metadata at GCT→AM boundaries and owner denial;
  compare an authorized browser launch with fixture propagation. Reject if owner
  receives and accepts the expected actor/covered grant.
- H3: launch progress is below evidence content or absent while Start awaits.
  Test: hold Start unresolved in a component/browser fixture and require immediate
  visible admission status, then queued/running/failure/cancel recovery. A green
  request alone does not prove visible feedback.
- Related prior art: large-selection checkpoint below; search-hub recall found
  staged-message docs and skills. Agent-run and memory corpora were degraded by
  open reranker circuits, so search did not establish complete historical absence.
- Root coordinates integration/docs/lifecycle; backend lane owns authentication;
  UI lane owns composition; independent interaction lane owns hook regressions
  and post-green review. Final acceptance requires desktop/mobile captures and
  explicit asynchronous states, followed by cleanup and two fresh review passes.
- Confirmed trace: GCT Start returned a durable job at 15:11:37 EDT while the
  corresponding AM StartWorkflowExecution returned 401 immediately. A context
  search at 15:11:28 also returned 401. No AM execution was admitted. Runtime
  log paths had been deleted; registry-owned process output descriptors retained
  the relevant logs. Normal logs CLI and scenario-triage both reported unavailable
  logs, not an absent or disconnected scenario.
- H2 confirmed as a configuration defect: personal-local configuration replaced
  shared configuration (dropping OwnerBindings) and omitted GCT's managed
  Cloudflare provider. Explicit browser credentials could be replaced by a local
  OS principal, which has no portable proof to forward. Tunnel Manager's typed
  authentication binding read confirms GCT and AM use the same team/audience;
  audience expansion is unnecessary. Signed-credential regression fixtures
  reproduce and cover the boundary; the actual phone credential was not inspected.
- Direct local OS identity is intentionally not a cross-service bearer. Do not
  reuse Bridge-only OS1 enrollment/session keys. Portable signed browser proof
  remains required at AM. A future direct-local delegation service belongs in
  the control plane with short-lived, target-bound issuance, not a private GCT
  key or an ambient loopback-human bypass.
- UI review finding: point-in-time Get NotFound after an ambiguous Start is not
  proof the original admission cannot complete. Preserve its key and frozen
  intent; reconnect or retry that same request instead of allowing a new key.
  This is part of the launch-state correction, not an extra workflow.
- Live negative reproduction: the old served GetAuthorityStatus returned HTTP
  200, authenticated personal_local, even with an explicit invalid Cloudflare
  assertion. `/tmp/gct-drawer-invalid-proof-before.json` records this read-only
  probe. After activation the same probe must reject the credential rather than
  silently substituting OS identity.
- Authentication repair tests now exercise configured GCT middleware, actual
  Advisory Collect/Start, durable store and typed AM HTTP transport. The test AM
  independently checks signed human identity and its required capability. Valid
  proof reaches an execution handle; expired/wrong-audience proof and missing
  destination capability are rejected. Agent proof is never upgraded to human.
  Proofless local starts receive a precise sign-in precondition before contacting
  AM; no new private signer, enrollment-key reuse or ambient server token.
- Recovery cleanup uses one frozen admission request (collection, digest,
  selected IDs, note, key), persisted before Start. Nine focused hook cases
  pass, including late admission after 404, immutable retries, reload recovery
  and cancellation races.
- Post-green review caught and closed two more races. An old Wait cannot revive
  a cancelled job or clear acknowledged cancellation. A lost owner acknowledgement
  followed by a new authentication denial retains the original nonterminal job.
  Every handle-less dispatch now takes an exact CAS claim receipt; a concurrent
  retry invalidates an older refusal's response update. No new schema, lock
  registry or replacement execution API was introduced. Domain/store suites and
  focused race regressions pass, including deterministic first-refusal/retry
  interleaving. First definitive refusal remains terminal when uncontested.
- UI final feature checks: 55 focused cases pass; lint/typecheck/build pass.
  Final copy-only regression rerun passes all 41 composer cases. Build is
  `index-jHprPPCD.js`. Mockup and two source review passes are retained in
  `docs/mockups/commit-drawer.html`. Browser fit remains an acceptance check,
  not a claim from the mockup alone.
- Live owner-policy read: one configured AM Cloudflare owner binding exists and
  authorizes agent-manager:write. Same team/audience and owner policy are verified
  without exposing subjects or credentials. The phone's exact credential channel
  remains unobserved. Generic native-password GCT sign-in is not proven to be an
  AM audience; no AM audience policy was widened.
- Scoped Test Genie unit receipt `20261022-193842-886b986d` remains failed on
  the UI coverage command: 64.6% against the existing 85% threshold. Focused
  feature checks and backend/race regressions pass; the scenario gate is not
  represented as green and no coverage threshold was weakened.
- Canonical lifecycle activation completed healthy. The served entry is
  `index-jHprPPCD.js`. The invalid-proof live probe now reports an unauthenticated
  Cloudflare error instead of authenticated personal-local fallback. The passive
  authority-status endpoint intentionally returns HTTP 200 for this observation.
  Signed HTTP integration fixtures prove positive forwarding and destination
  capability checks; no paid live agent or physical-phone positive start was used.
- Served-browser acceptance: Workflow Health run
  `aa51503e-ccf9-4dc8-917d-2f8fd0278cf5` executed both selected drawer cases,
  passed 2/2, with all 56 timeline entries successful in each case. Desktop
  1440×900 and mobile 390×844 cover immediate starting, queued, running,
  immediate cancellation, stopping, cancelled, and a second failed launch.
  Actual running/prelaunch/failure screenshots were visually inspected. BAS
  executions are `16817bf6-1647-4fe2-840d-d62a7607782f` and
  `b9d5c84d-2060-4062-bd68-4be97d270fbd`. All POSTs are intercepted behind a
  fail-closed catchall; no real drafting, stage or commit request is sent.
  Routed database/file lease installed, heartbeated and cleared without errors;
  all four owner routing/write counters are zero, as expected for these mocks.
- Earlier browser attempts exposed assertion timing mistakes: BAS assertion
  timeout waits for the element, not its eventual text. Explicit heading waits
  now precede asynchronous assertions; immediate-feedback checks still follow
  clicks directly. One earlier run was interrupted by an unrelated lifecycle
  restart and is not counted as acceptance; its stale runtime lease was cleared
  through the shared owner. The final run completed without that interruption.
- Whole-catalog Workflow Health remains failed on existing legacy schema and
  observer-label findings, plus `/health` bootstrap route declaration findings.
  Selected execution success above is separate from whole-catalog certification.
  These Chromium fixtures do not qualify physical iOS keyboard behavior.
- Constrained-height acceptance: reused the original mobile flow with an
  ExecutionParameters fingerprint override of 390×450. BAS
  `cb5f6199-7962-45d9-8363-fcedd814e2ff` completed all 56 entries successfully;
  780×900 captures at device scale 2 confirm the override took effect. Inspected
  prelaunch and failure captures: content scrolls while the primary footer stays
  reachable. A fresh shared-owner paired lease was confirmed before execution,
  heartbeated and cleared successfully with zero routing/write counters. Only
  its own temporary database directory was removed after confirmed clearance.
  This proves constrained Chromium geometry, not a physical keyboard interaction.
- Closing hygiene: scoped whitespace check passes and the raw staged-index hash
  is unchanged across browser acceptance. No real commit, staging, paid model
  execution, grant expansion or Agent Manager production change was required.

## Delivered — large staged selections (2026-10-22)

- Rung: scoped W3 under GCT-OT-P1-002. Operator screenshot IMG_1818.png shows
  `[failed_precondition] staged selection exceeds 256 files; narrow selection`.
  The operator frequently stages more and authorized 8–16 times the capacity
  with intelligent bounded agent evidence. Target: 4,096 complete staged files.
- Spec: DESIGN.md large-selection correction. Backend owns full manifests,
  representative capture, retained matching and persistence; adapter owns
  compact prompt/output and job compatibility; UI owns whole-selection
  disclosure and bounded lists. Parent owns integration and validation.
- Initial bottlenecks: maxFiles256, durable draft192KiB, collection2MiB,
  workflow coverage arrays256 and repeated full-path output. Capture performs
  per-file Git calls for all entries. Actual AM structured input is capped at
  64KiB, so merely widening the advertised prompt budget would still fail.
- Decision: full subject stays in existing GCT durable storage, bounded compact
  AM input stays below the existing owner ceiling; private provider reads can
  receive the already-loaded canonical input for strict result expansion.
- Preserve real staging, commit history, proposals and existing jobs. Tests
  use scratch repositories and fake owners; no model launch is needed.
- Implemented: 4,096 full identities; 64 scope-balanced detail candidates;
  fair raw reads and 96 KiB of complete patches. Canonical collection/draft
  storage has independent 16 MiB bounds. The workflow receives at most 48 KiB
  context/56 KiB envelope and returns compact stable IDs. Unspecified files
  remain uncovered. Older jobs retain their subject and owner key.
- Review cleanup: whole-patch-first packing avoids clipping every medium patch;
  large lexical edge files cannot exclude all useful detail. Removed the obsolete
  runtime 192 KiB cap, made collection excerpt clipping UTF-8 safe, and changed
  coverage copy to count fully described files rather than implying known hunk
  counts for omitted details. Long UI lists use expandable previews.
- Deterministic evidence: actual 4,096-file scratch Git snapshot, 4,097 rejection,
  omitted-tail drift, exact retained identities without blob reads, long-path
  collection/admission/result expansion, legacy retry and strict coverage pass.
  Typed Connect exercised collect/start/get/wait with 64 covered/4,032 uncovered.
  Snapshot capture used 199 Git processes rather than work proportional to all
  4,096 file contents. Domain race suite passed. Final UI checks: 34 focused
  tests, lint and typecheck pass. Adapter tests and real AM structured-value
  validation preserve its existing 64 KiB ceiling.
- Scoped Test Genie unit receipt `20261022-171506-eaa2f9e2`: failed UI coverage
  command; UI coverage remains 64.6% against the existing 85% threshold. The
  scenario gate is not green. Shared generated owner preflight was fresh
  (`b1eeee66291d79e13690be22d7a15b79e1a194938b628781f359a70531bd9197`).
- Real-selection acceptance: the previously rejected 285-file staged index now
  collects successfully in 3.938 seconds with 39 complete patch details. Raw
  index identity was identical before and after collection. No drafting agent
  was started. Served UI is `index-D8GhTTJm.js`; canonical GCT restart completed
  healthy. AM startup's noncritical declaration sweep activated the new workflow
  at 17:21:51 UTC. Final read-only owner GET confirms version 2.0.0, revision
  `a76f1f14-63d8-4084-9796-f41449416a02`, and source hash
  `85b2334b11336b508068c4f1569861da5dfc838fa5b413ca196a7573f788483c`
  matching the declaration. The pinned prompt contains the new compact-ID
  contract and conservative coverage rules; its content hash is
  `sha256:c975af0840607d0e6fdb6c3e57d35646fa99e1a1e4ea327dcf8db08fecb6d92c`.
  Numeric skill provenance remains revision 1 and is not a file revision counter.
  Live Check confirms the collected snapshot still applies. Paid live drafting
  was not exercised; fake-owner and real owner schema checks cover that boundary.
- Work-record append was attempted with `vrooli-memory journal note --kind
  work-record`; the owner returned `unavailable: unexpected EOF`. Outcome is
  unknown, so the immutable append was not repeated. This checkpoint retains
  the trigger, approach, evidence and outcome independently of that outage.

## iOS focused editor displacement repair (2026-10-22)

- Follow-up `IMG_1817.png` at 12:35 EDT falsified the first repair's
  end-to-end conclusion. Native observations confirm build `index-DPblYM-6.js`
  loaded and scale now stays 1, but document focus scrolling still moves the
  app upward. Observation `0cbdd54cffe21b1b77fbb3250b7b8d4a` reports
  inner/visual height 449, scroll/offset 344, shell top -344 and bottom 105.
  A second sample (`e77e1e13925605ddedbe59c1483d8ac4`) has the keyboard
  established and still leaves the shell at -213..236. This rejects stale
  client code and remaining zoom as explanations for this follow-up.
  Owner response and bounded diagnosis:
  `/tmp/gct-ios-observations-20261022-followup.json` and
  `/tmp/gct-ios-diagnosis-20261022-1235.md`.
- The first fix's editing exemption was wrong for this internally scrolling
  app: native document focus panning must be recovered while unzoomed, even
  during editing. Its tests asserted positive shell height and no forced
  scroll without asserting shell position or focused-field visibility. The
  displaced native shell satisfied those weak checks. A new served-browser
  replay models the measured WebKit displacement using actual document scroll
  and reproduces shell -344..105 on the first repair build. Position, nav,
  keyboard establishment and subsequent document-only scroll checks fail:
  `/tmp/gct-ios-recurrence/before.json`. This is a synthetic WebKit geometry
  model in Chromium, not a post-repair physical iPhone observation.
- Follow-up correction observes actual window scroll as well as shared viewport
  changes, coalesces recovery per animation frame, and restores the document
  origin at scale 1 even while editing. Visual offset alone is not sufficient
  to issue a scroll reset; current native scale protects zoom before shared
  state publication. CommitPanel explicitly marks its scroll owner, allowing
  focused controls to be revealed with bounded inner `scrollTop` changes after
  page recovery and keyboard resize. This avoids scrolling ancestor pages or
  moving an already visible field. A separate post-green review simplified the
  reveal branches without adding another abstraction or viewport owner.
- Scoped owner run `uh-20261022-164256-9a363c9e201cda44232cee2a7f484018`
  executed all 578 UI tests across 67 files and typecheck successfully with
  zero blocking findings. After the readability cleanup, all 61 focused tests
  (15 viewport, 26 composer, 20 CommitPanel), lint with zero warnings and
  typecheck passed again: `/tmp/gct-ios2-{focused,lint,types}-final.log`.
  Aggregate status is degraded because the Code Facts database was locked
  (`SQLITE_BUSY`); this is not a passing scenario-wide certification. Raw
  response: `/tmp/gct-ios-recurrence/unit-workspace.json`.
- The related UI Health detection gap (a keyboard-visible shell at -213..236
  produced no finding) was filed separately through report-bug as
  `knw-1792687347225213154`; no analyzer implementation changed here.
- Closing follow-up production build `index-DJtw-_Wh.js` passed
  (`/tmp/gct-ios2-build-final.log`). The served-browser replay now restores
  scroll 344 to 0, shell 0..449, nav 398..449 and trailer 323..389 within
  its owned scroller 171..397. Title, description and trailer focus changes
  each keep the entire field visible and document at zero. A later
  document-only scroll of 213 is recovered, pinch pan of 120 is preserved,
  and keyboard dismissal restores the 852px canvas. All assertions pass;
  `/tmp/gct-ios-recurrence/after.json`, `after.png` and `replay.py` retain
  the evidence, including synthetic/native limitations and blocked server
  mutation requests. Both before/after screenshots were inspected. Physical
  iPhone confirmation of this second repair remains pending.
- Trigger: native recording `ScreenRecording_10-22-2026_09-09-18_1.mp4`
  shows the app disappear when References and trailers receives focus. This is
  scoped W3: editing must retain a visible application above the keyboard.
- Prior-art lookup found related viewport/overlay work, including swarm record
  `rec-d89e886c90d70b1c`; that record concerns overlay variable ownership and does
  not establish the cause of this full-shell symptom. Shared RCL stays unchanged.
- Competing hypotheses were input zoom plus forced pan recovery, a zero-height
  keyboard canvas, and an overlay-only fault. Native observation
  `b22c8546f82a9b8966331b8b542883d3` at 2026-10-22T13:09:22Z on build
  `index-D426SCUO.js` reports scale 1.33333337, viewport offset top 443.75/left
  31.25 and document scroll 444/31. Shell/body top -444, height 408, bottom -36
  establish displacement above the visible viewport, rather than zero height.
  No dialog was open. The 4/3 scale also matches the trailer's 12px font zooming
  to 16px; title/description were 14px. Owner response retained at
  `/tmp/gct-ios-observations-20261022.json`.
- Separate Chromium viewport replay confirmed the GCT hook forced `scrollTo(0,0)`
  during focused, zoomed viewport panning. Focused tests reproduced that override
  and the same conflict during scale-one keyboard reveal before the repair.
- Repair: commit text fields, optional agent note/select and related author
  inputs use at least 16px, including landscape phones and tablets. A scoped
  compact override requires width at least 768px, hover and a fine pointer.
  GCT recovers page overscroll only while unzoomed and no editable field has
  focus. Browser focus/pinch panning remains browser-owned. Normal established
  keyboard height, installed frame restoration and idle overscroll recovery
  remain covered; no guessed minimum-height or disabled user zoom was added.
- Focused receipt: 53 passing tests across 3 files (7 viewport, 26 composer,
  20 CommitPanel), `/tmp/gct-ios-focused-final.log`. The two earlier regression
  failures are retained in `/tmp/gct-ios-viewport-red.log` and
  `/tmp/gct-ios-focused-pan-red.log`. Lint, typecheck and production build pass
  (`/tmp/gct-ios-{lint,types,build}.log`, build `index-DPblYM-6.js`).
- Closing browser replay uses the served build: portrait 393px, touch landscape
  852px and touch tablet 820px compute all three editor fields at 16px; 1280px
  fine-pointer desktop retains 14/14/12px. Each focused zoom trace now records
  zero forced scroll resets, compared with one before repair. The portrait
  integration trace establishes keyboard height 449px and dismissal restoration
  to 852px. Replay inputs are synthetic visual-viewport events, not native OS
  keyboard pixels; potentially mutating server requests are blocked in the
  isolated contexts. Initial wider replay assertions incorrectly assumed the
  mobile-only shell existed at desktop breakpoints; the harness now measures the
  actual application root and waits for initial navigation requests to settle.
  Receipts: `/tmp/gct-keyboard-video/*-replay.json` and `replay.py`.
- Scoped Unit Health UI execution
  `uh-20261022-131928-d6cea519933ca885bc1b53063ccc34c0` passed all 570 tests
  across 67 files plus typecheck, with zero blocking findings. This used the
  documented `--workspace ui --execution --fast-test-only` iteration path;
  coverage and scenario-wide certification were not rerun or represented as
  passing. Independent final CSS/viewport review found no remaining issue.
- BAS production mobile capture `065a4b3f-9c92-4bd4-a93f-c228abc1d033` reached
  explicit editor readiness; screenshot inspected. It proves served layout,
  while replay/tests prove the repaired code paths. A fresh physical iPhone
  interaction on the repaired build remains unverified; the native observations
  cited above establish the original failure, not a post-fix device verdict.

## Delivered — staged commit messages (2026-10-21)

- Authority: operator approved the evidence-first composer and full implementation,
  validation, orchestration through sub-agents and a dedicated post-validation
  refactoring/debt pass. Related GCT/Agent Manager/shared contract changes are
  authorized. No real repository stage/commit/push is part of this delivery.
- Shape: bounded delivery; target and acceptance live in
  `../../DESIGN.md#staged-commit-messages--approved-2026-10-21`.
- Rung: scoped W3 under OT-P1-002 and existing advisory/human-authority targets;
  existing planned requirement will be reconciled with concrete passing evidence.
- Initial evidence: deterministic draft formatter has no generation; proposal
  capture retains bytes; ordinary composer is a single multiline text field;
  conventional validator incorrectly applies a single-line pattern to all text;
  staged full-content display may read worktree bytes; AM time-window message/tool
  search and durable generic workflows exist. Research and approved mockups are
  in the conversation and the local artifact directory referenced by DESIGN.
- Preflight: `cd packages/proto && make verify-committed-gen` passed before edits.
- Work lanes: GCT domain/typed transport/persistence; AM context/execution owner
  and adapters; UI composer/feature state. Orchestrator owns integration,
  validation receipts, independent review/refactoring and final checkpoint.
- Status: scoped feature implemented, activated and reviewed. Functional proofs,
  final browser checks and the dedicated subsequent cleanup pass are complete.
  Broader scenario certification remains failed on the coverage and existing
  contract issues recorded below. Earlier checkpoint counts are historical.
- Integration decisions: shared immutable input budget, complete index manifest
  with explicit patch omissions; lost admission acknowledgments reconcile through
  the original request key; cancellation races retain authoritative standing;
  trusted registered repository roots reach the generic AM workflow boundary.
  Existing native-command/outer-model-network separation preserves configured
  model access while protected execution cannot publish repository changes.
- Generated consumer refresh: canonical proto owner generation completed; stale
  UI file dependency refreshed through SDA `deps install` (approved, installed),
  after which UI typecheck passed. Dependency validation passed in advisory mode
  with existing scenario-wide warnings; no new external dependency was added.
- UI lane functional and separate cleanup checkpoint (2026-10-21): feature-owned
  `ui/src/features/commit-message/` now owns title/description/raw unknown-trailer
  editing, typed deterministic collection, retained-source defaults, optional
  explicit agent start, durable job/request-key reconnect, owner Wait/cancellation,
  elapsed/last-known standing, staged applicability checks and edit comparison.
  Applying only fills the editor. Existing human commit authorization is retained.
  Both actual CommitPanel mounts share this composer; `primary=commit` now reaches
  the mobile Commit tab. Late applicability responses cannot modify another repo's
  editor. Immediate unchanged Wait replies are paced; transient observer failures
  stop until explicit reconnect. Speculative/session sources remain unchecked;
  only first-suggestion verified retained sources are selected by default, at most 20,
  and operators can clear them. No attribution trailers are inferred.
- UI cleanup removed the old all-approved-message button/App/hook wiring, restored
  canonical scaffold/generated coverage exclusions and declared 85% thresholds
  without relaxing policy, and moved unique sidebar-slot allocation into existing
  `AppSelection.ts`. Commit-primary now keeps Changes/History/Diff rather than
  duplicating History; five primary-panel layout regressions preserve default order.
  Canonical selectors use `commitMessage.*`, generated via selector:manifest.
- UI focused receipts: 66 passing tests/5 files (26 composer journeys, 5 message
  serialization, 20 CommitPanel, 6 AppPanels, 9 AppSelection); full output at
  `/tmp/gct-message-ui-final-tests.log`. Final lint/typecheck, selector owner
  generation/check and production build passed after retained-source defaults
  and layout cleanup. The build retains the existing large-chunk warning.
  Conventional title-only validation plus multiline/body/trailer/invalid-title
  Go regressions passed; only the title is validated as conventional syntax.
  Parent owns integrated suites/live observers and final receipts; no live agent,
  real staging, commits, pushes or proposal writes were exercised by this lane.
- Final applicability review reproduced a delayed accepted Check crossing a
  complete stage/unstage cycle. Acceptance now binds repository, staged digest,
  status/index generation and newer rejected standing through editor adoption;
  one bounded fresh check permits worktree-only refreshes. Both regressions were
  observed failing before the fix. Final full UI execution passed all 566 tests
  across 67 files; the coverage gate remains failed against the restored 85%
  thresholds (lines/statements 64.46%, branches 68.02%, functions 60.35%). This is
  a scenario-wide coverage limitation, not a passing certification; no baseline
  attribution of the entire deficit was established. New commit-message files
  measured 94.61% lines/statements, 85.39% branches, 76.78% functions. The first
  full run retained one new regression failure (565 passed), corrected before
  the final run. Full receipt: `/tmp/gct-message-ui-full-coverage-final.log`.
  Final lint (zero warnings), typecheck and production build passed, with logs
  `/tmp/gct-message-ui-{lint,types,build}-final.log`; existing bundle-size and
  Browserslist-age build warnings remain. No coverage threshold was reduced.
- Browser gates: added desktop/mobile composer observer cases and regenerated
  `bas/registry.json` through `test-genie registry build`. Initial selected run
  `8f9108b9-9d2c-4f78-841f-a4d9b2915680` executed both cases and failed composer
  visibility assertions before the final UI build/lifecycle refresh (capture
  still shows the Changes panel).
  Retain this failure, then rerun after deployment. Broader catalog reports
  existing legacy schema/observer-safety defects outside these two cases.
- Browser follow-up: selected run `28b12b1a-8f82-43b0-b3af-1f5d37cdfbe3`
  executed and passed both new observer cases after the UI build (BAS mobile
  `5bf1d070-26c8-4e42-b8a0-7a93b4b8eb16`, desktop
  `c68390de-47d6-4329-85c3-84d5c6d5d015`). Orchestrator inspected the actual
  screenshots. Aggregate workflow verdict still fails on legacy catalog defects;
  the selected browser execution count is 2 passed, 0 failed. Desktop capture
  exposed an existing duplicate History stack selection when Commit is primary;
  that related layout helper is being corrected and revalidated.
- Cleanup checkpoint: UI focused suite grew to 53 passing tests; lint,
  type-check and build passed. Removed obsolete approved-message App wiring;
  restored canonical coverage exclusions/85% thresholds. Independent static
  `unit-health validate scenario git-control-tower --workspace ui` now passes
  with zero findings. Backend removed recursive reconciliation/projection paths,
  made cancellation monotonic against persisted state, bounded Git subprocess
  output while streaming, and limited unreferenced collection retention. AM
  full workflowcatalog/workflowruntime/orchestration package tests passed.
- Final proto owner `make verify-committed-gen` passed after schema generation.
  AM API source is stable; canonical lifecycle restart is in progress. CLI parity,
  final scoped suites, remaining independent review fixes and final receipts are
  still required before completion.
- Checkpoint rule: append concrete decisions, files, proofs, failures and remaining
  work here before compaction or handoff. Preserve prior delivery entries.

### Final staged-message delivery checkpoint — 2026-10-22 UTC

- Delivered: exact-index collection and conservative retained-edit matching;
  bounded path/text/file-mtime event retrieval; independently disclosed context
  relevance and source limitations; separate title/description/trailer editor;
  full/partial/no-message suggestions; explicit protected drafting; durable
  request-key admission and reconnect; confirmed cancellation; strict structured
  result validation; stale-selection and concurrent-editor adoption guards;
  typed browser/AM contracts and CLI collect/check/start/status/wait/cancel.
- Independent review fixed two result-size limits (20 KiB decoder and implicit
  16 KiB workflow terminal binding), preserved independently verified credential
  channels, and reproduced/fixed a completed staging cycle crossing an awaited
  applicability check. Review found no remaining blocker in the feature scope.
- Dedicated post-validation cleanup removed obsolete approved-message plumbing,
  recursive backend reconcile/projection paths and an unused duplicate test
  companion. It centralized cancellation in monotonic SQL, bounded streaming
  Git output and collection retention, restored declared UI coverage policy,
  and fixed duplicate sidebar History allocation when Commit is primary.
- Passing evidence: 566 UI tests/67 files, 66 focused UI tests/5 files, UI lint,
  typecheck, selector checks and production build; 60 race-enabled backend
  domain/store/proposal tests plus 8 race-enabled typed transport/adapter tests;
  all 12 CLI packages and generated primitive evidence; full AM workflowcatalog,
  workflowruntime and orchestration packages; full policygate; actual resolved
  workflow declaration; canonical proto generated-artifact verifier.
- Test Genie AM `20261022-032302-b40db304`: unit and contracts both PASS,
  152 observations. GCT `20261022-033856-aba7b7e1`: structure/API PASS;
  unit/proto/contracts FAIL. Follow-up GCT `20261022-034528-27f18d37` confirms
  only UI test:coverage execution and the existing duplicate CLI binding remain
  blocking in unit/contracts after cleanup; the duplicate helper error is gone.
  All 566 UI assertions pass, but aggregate coverage is below the unchanged 85%
  gate (64.46% lines/statements, 68.02% branches, 60.35% functions).
- Existing contract findings were verified in HEAD
  `150768340d31687e4c982091b83a167ad38ecdfb`: repo reuses
  `proposals.ProposalTrailer`, and repo/diff plus proposal/diff truthfully share
  `RepoService.GetRepoDiff`. No nonexistent proposal RPC or false binding was
  invented. Shared-type failure reported through the report-bug skill as
  `knw-1792640659199380661`. Broader legacy BAS catalog failures remain; neither
  selected browser passing nor generated-artifact freshness is full certification.
- Final browser run `f263360d-9b16-4e82-9557-bd8fef239adc`: 2 executed,
  2 passed, 0 failed. BAS mobile `c6d1c90f-1a70-4854-978b-655bce0752d0`
  and desktop `e39530ee-9f38-4ede-9520-d5b29e83db3a` screenshots were inspected.
  Desktop additionally asserts the retained Diff panel after the layout fix.
  These are browser observations, not physical-device or paid-model evidence.
- AM and GCT were restarted through canonical lifecycle and returned healthy
  durable start verdicts. Supported owner GETs verified active workflow revision
  `5b613828-3c8b-45e0-8baf-2e92a83dba07`, digest
  `sha256:57b70fa2415c2d51f72d900072afb5df5973db0a3f26c025ed25e8be439425e3`,
  and final profile `7beaa052-7716-4366-8139-09ee13f9e426` with source/applied
  hashes matching the files. Final workflow uses explicit 256 KiB terminal
  output, trusted registered-root binding, protected empty write policy, no
  autoapply, no API scopes and separated model/command network settings.
- Limits: no live paid/native runner qualification. This session's expired
  agent credential cannot refresh; live workflow validation/start is denied.
  No credentials, identities or grants were substituted. Context retrieval is
  policy-filtered but global; recorded/unknown repository scope and import
  freshness remain visible retrieval-quality limitations. No source match is
  an authorship claim. No real repository staging, commit, push or proposal
  mutation was performed.
- Requirement GCT-OT-P1-002 now records concrete passing validation references.
  Its formal status remains in_progress and the PRD box remains unchecked:
  business-health requires a run-coupled requirements-sync snapshot to earn
  complete status. A broad sync would rewrite unrelated requirements; that
  certification migration is outside this bounded feature delivery. Feature
  implementation and the scoped validation results above are delivered.
- Final work record: `8bf4d742-413f-442a-835b-fb5fc59eb264` (trigger, approach,
  evidence and outcome). Final scoped whitespace checks passed.

## Delivered — proposal review (2026-10-08); broader scenario gates remain open

Current status: delivered and feature acceptance verified. Final API/UI/CLI checks,
proto owner verification, lifecycle rebuild, and desktop/mobile observer evidence
are recorded in the final checkpoint below. Wider scenario certification remains
failed on separately reported policy/catalog/experience debt. No real proposal or
operator Git history/index was mutated; no Plan Manager was used.

The foundation list below is historical; latest receipts and corrections appear
in the appended delivery checkpoints.

- Authority: operator approved the findings/recommendations, full implementation,
  cleanup and validation; explicitly prohibited Plan Manager.
- Shape: bounded delivery; canonical context/decisions/sequence/acceptance and
  harness handoff live in `../../DESIGN.md#proposal-review-delivery-specification--approved-2026-10-08`.
- Rung: W3 scoped implementation/UX under existing diff-first/human-authority
  targets; baseline evidence is source/test inspection and desktop/mobile BAS
  executions b526cb81-7e34-4422-ab64-3a0fb2515627 and
  3fc1bd3b-fd44-4ffe-a21b-505a4ccca19b. No approval or withdrawal was exercised.
- Completed foundation: immutable revision/content tables and transactional
  retention; bounded canonical capture (8 MiB/file, 64 MiB/package) into scenario
  storage using temporary Git objects; captured diff RPC reusing diff parsing;
  explicit Combine RPC with exact revisions and atomic source closure; Close
  reason/replacement/revision support; no automatic content folding; source
  manifests include source revisions/evidence; prior-work acknowledgment and
  branch/content/mode checks; candidate prepare/verify/publish seam and short
  SQLite publication lease; isolated candidate implementation. Product UI/CLI
  and history integration have NOT been updated yet. No real proposal mutated.
- Canonical schema extensions: GetProposalDiff, CombineProposals, captured
  standing, revision reads, source revision/evidence, close revision/replacement,
  prior-work acknowledgment. Generated only through proto owner. Vrooli-Run max
  raised to 400 for explicit source unions; overflow errors instead of truncation.
- Removed: dead automatic fold implementation. Replaced obsolete fold tests
  with explicit union/conflict/stale-source/retention/acknowledgment/edit-during-
  checks regressions. Existing submission now preserves older operator review.
- Validation so far: pre-change `make verify-committed-gen` passed; scoped owner
  generation published artifact e0297678ffff507050b615dcb696e5dc30db76f91046d4841dd70fef8656ad6f
  (closure common/git-control-tower/test-genie). All proposals/trailers domain
  tests passed (`go test ./internal/proposals ./internal/trailers -v`). Five
  focused API transport/digest tests passed with in-memory repository fixtures
  (`go test . -run 'Test(Proposal|ApplyProposal|CommitWriteTimeout)' -v`).
- Next safety cleanup: finish lock-time source-index validation in candidate
  publication; remove now-dead markCommitted retry path; truthful restore error
  handling; environment/check portability and canonical schema ownership;
  production candidate/capture/diff regressions (safe seams, never real Git writes).
- Next product work: UI API acknowledgment context `;prior-work=acknowledged`,
  captured-diff mapping/hooks, feature-owned full workspace/inbox with URL state,
  close/remove/refresh comparisons/evidence, explicit combine/replacement,
  mobile composition/mockups; CLI parity; full-message history/trailer Continue;
  owner resolution integration; lifecycle rebuild/observer QA and scoped Test Genie.
- Key files: api/internal/proposals/{model,store,service,review,apply,digest,memory_git}.go;
  api/proposal_{capture,candidate,review_connect,connect,git}.go;
  packages/proto/schemas/git-control-tower/v1/proposals/proposals.proto. UI still
  uses old ProposalsSection/ProposalDetail and must be replaced/extracted, not
  left as a competing review surface. App has desktop/mobile mount duplication.
- Validation remaining: proto reverify after final schemas; UI/CLI regressions;
  scoped Test Genie structure/unit/lint/integration/appropriate UI gate; desktop
  and mobile live BAS observer assertions/captures; final scoped review and work
  record. Never claim full acceptance from these partial passes.
- Checkpoints: append decisions and receipts here as slices land; this entry is
  the continuation source after compaction. No separate session audit document.

## Current owner obligations — triaged 2026-11-21

The former generic scenario issue block was rechecked against the current
manifest, owner docs, and Test Genie source. The dispositions below separate
closed stale statements from current work.

### Resolved or superseded

- **Template maturity statement.** The 2025 scaffold note and claim that most
  operational targets were unimplemented no longer describe this scenario.
  Current service status is healthy, `template_drifted=false`, and the service
  exposes the deployed API/UI/CLI and current feature declarations. The
  historical scaffold milestones remain in [PROGRESS](PROGRESS.md).
- **Status probe `-no-record` failure.** Not current:
  `vrooli scenario status git-control-tower --json` returned a healthy runtime
  and `rg` found no current source caller for this obsolete flag. This only
  resolves that status-command symptom; it is not a Test Genie certification.
- **React stability lint/type baseline.** The former configuration and indexing
  findings are recorded as resolved in this file and are not current open work.
  The dated 2026-02 receipt remains historical evidence; later feature receipts
  record their own focused checks.

### Retained owner work

- **GCT UI type-check is blocked by shared RCL collection contracts — 2026-11-23.**
  `pnpm type-check` reports an implicit `open` type in the GCT `SwipeActions`
  usage plus `items` resolving to `never` in `FileList`, `MobileFileSearch`,
  and `ViewModeSelector`. The installed `Tabs/1` and `SwipeActions` declaration
  routes those props through RCL's `ContractedComponent`; the shared RCL tree
  currently has uncommitted public-contract tooling and generated declaration
  changes. GCT's production Vite build succeeds, but it does not replace type
  checking. Owner: React Component Library for contract inference; GCT should
  rerun type-check after that owner repairs the source declaration. Do not add
  casts or local duplicate component wrappers to conceal this boundary.
- **Mutation safety is an invariant, not a new defect.** Keep path and authority
  checks at the owner boundary; see [AUTHORITY-MATRIX](AUTHORITY-MATRIX.md),
  [HUMAN-CONTROL-CONTRACT](HUMAN-CONTROL-CONTRACT.md), and
  [api-endpoints](../reference/api-endpoints.md).
  Owner: Git Control Tower. Next: maintain these contracts as mutation APIs
  evolve; no broad policy change is authorized here.
- **Repository-size performance budget — measured; bounded pages landed, scale obligation remains open.**
  The 4,096-file staged-selection and 285-file real-index receipts are not
  status/diff evidence. Historical status-assembler and real-worktree
  measurements used a Git-backed harness that has now been retired to meet the
  no-Git test boundary. The current benchmark is synthetic and measures page
  projection/cache cost only. On Linux/amd64, Ryzen 9 7950X,
  Go 1.26.0 and Git 2.43.0, ten one-operation samples at 4,096 tracked / 1,024
  modified / 1,024 untracked files measured 88.77 ms median, 99.68 ms p95 and
  312,833–312,834 JSON bytes; one-file diff measured 2.24 ms median, 2.52 ms
  p95 and 931–932 bytes. The read-only worktree sample (7,886 changed entries,
  about 2.59 MB JSON) measured 4.50 s median / 13.19 s p95 before and 3.44 s /
  3.62 s in pool mode. The first run overlapped Test Genie; a later serial
  diagnostic on a changed tree measured 10.14 s on its cold first sample and
  3.42–3.94 s warm, so cache and shared-host effects prevent a causal A/B claim.
  `GetRepoStatus` now has `page_size`/opaque `page_token` and `RepoStatusPage`
  metadata. Each response is capped at 256 KiB across Connect protobuf and JSON
  encodings; dense pages shrink below requested count. Totals remain global and
  exact and category entry order is preserved. The first page materializes one
  complete response in a 64 MiB / 128-entry LRU. Each continuation binds an
  HMAC cursor to repo, snapshot and offset and verifies fresh porcelain-v2,
  index digest, changed-path content digests, author configuration and worktree
  identity before projecting from that response. A semantic change invalidates
  the snapshot and returns FailedPrecondition; capacity eviction requires a
  restart. There is no wall-clock TTL. A no-page-size legacy request succeeds
  only when the whole result fits; otherwise ResourceExhausted explains how to paginate. Browser
  fetch aggregates all pages before exposing status and retries a changed
  snapshot twice; CLI status follows and validates the full continuation.
  Owner tests cover 4,096 dense entries, byte bounds, no duplicate/missing
  category paths, and mutation between pages. With the preferred 512-entry
  page size, the 4,096-file page-encoding benchmark returned 4 pages / 238,800
  serialized bytes aggregate in 396.49–430.69 ms including fresh Git status assembly
  on each page (three runs). A prepared-status serialization/client-aggregation
  run returned 8 pages / 240,366 B in 36.76 ms at page size 256; this is not
  end-to-end latency. Existing full-response baseline remains 312,833–312,834 B.
  A controlled paired 10-sample `-benchtime=1x -count=10` run traversed the
  same 4,096-file / 1,024-modified / 1,024-untracked fixture, alternating the
  prior fresh-status-per-page path and the materialized-snapshot path. Both
  returned 4 pages; full status assemblies fell from 4 to 1. Traversal latency
  was 418.7 ms p50 / 427.4 ms p95 versus 262.45 / 274.5 ms. Aggregate page
  response bytes were 251,016 versus 251,597 (signed cursor metadata adds 581
  bytes); largest individual pages were 68,927 and 69,121 B, below 262,144 B.
  This synthetic paired result includes fresh identity checks, excludes
  Connect transport, and does not validate a real-worktree speedup. Current
  owner tests cover tracked content changed within one status category, index,
  untracked additions, exact all-category traversal, forged/replayed cursors,
  capacity expiry/invalidation, concurrent first pages and bounded bytes. The
  UI aggregation suite passes 16/16 and CLI page-follow test passes. Focused
  owner tests pass, including matrix capacity/invalidation, exact traversal,
  cursor replay, concurrency, changed-snapshot rejection and response limits.
  Chrome/generated-API consumer proof passed as described below. Test Genie
  structure run `20261121-125547-b54f4449` passed L3. The focused unit phase
  `20261121-134031-83740cf9` ended failed/L0: UI type-check and three broad API
  test commands failed, plus existing architecture/coverage findings; this is
  not a focused status regression result. A concurrently active
  broad unit run `20261121-125406-9fb4b98c` failed on missing UI `ui/card`,
  Vite 5/6 type conflicts, broad API findings and coverage debt; no status page
  regression failure was reported. A reusable paired size matrix now exercises
  the same composition at 4,096, 16,384 and 32,768 tracked files (25% modified
  plus an equal number of untracked paths), alternating baseline/cached order
  and comparing exact category membership, totals, snapshot identity,
  duplicate-free traversal, page count and <=262,144-byte responses on every
  sample. With 10 / 5 / 3 one-operation samples respectively, pages and
  assemblies were 4/4, 16/16, and 32/32 for fresh-per-page status versus 4/1,
  16/1, and 32/1 for the snapshot path. Fresh/cached traversal p50/p95 was
  450.15/508.8 ms vs 293.0/400.0 ms at 4,096; 9,531/9,826 ms vs 2,663/2,789
  ms at 16,384; and 55,543/56,483 ms vs 7,927/8,174 ms at 32,768. Aggregate
  bytes were 245,896/246,505 B, 983,952/987,012 B, and 1,968,008/1,974,289 B;
  largest pages were 67,391/67,594 B, 67,393/67,597 B, and 67,394/67,596 B.
  Snapshot resident bytes were 818,434 B, 3,269,894 B, and 6,538,498 B, all
  within the 64 MiB / 128-entry cache. These disposable fixtures show lower
  repeated traversal cost, not a production SLA or causal real-worktree gain.
  A browser-backed proving ground runs the actual `fetchRepoStatus` aggregator
  in Chrome against the generated RepoService Connect handler over same-origin
  HTTP. On a disposable 4,096 tracked / 1,024 modified / 1,024 untracked repo,
  the harness changes the repo after the first response, verifies restart and
  complete exact 2,049-entry membership in the visible complete state, then
  changes each refresh attempt and observes the visible exhausted-retry error.
  It observed 5 initial requests, 4 failed continuations, and 9 successful
  pages with no response over the cap. This exercises a local generated API
  and browser, not a shared production service. The prior matrix command is
  retired with its Git-backed harness. Run the current synthetic page
  projection/cache benchmark with
  `GOWORK=off go -C scenarios/git-control-tower/api test . -run '^$' -bench '^BenchmarkRepoStatusPagingSynthetic' -benchtime=1x`; run the browser proof with
  `GOWORK=off GCT_STATUS_BROWSER_E2E=1 go -C scenarios/git-control-tower/api test . -run '^TestRepoStatusBrowserConsumerTraversesRetriesAndShowsError$' -count=1`.
  Receipts are `evidence/pt2-gct-status-matrix-{4096,16384,32768}.log` and
  `evidence/pt2-gct-status-matrix-browser.log`.
  A read-only sample of the shared GCT checkout at HEAD `a75277a48e0eee9cdd7ee8add417314c6c139152` reported 6,155 tracked category entries (149 staged, 6,006 unstaged, with 5 paths in both), 2,215 untracked paths, 8,370 total category entries / 8,365 porcelain records, and 2,754,571 full-status JSON bytes in 4.246 s. Porcelain SHA-256 was unchanged across that one sample (`626727a5…`); Git refreshed index stat-cache data, changing the index file hash, so this is not an unchanged-index paired benchmark. The paged attempt correctly failed closed because at least one changed symlink resolves outside the repository; the guard was not weakened. Exact counts/fingerprints without paths, failure log and limitations are in the linked run archive.
  A disposable fixture now matches the observed 75,908 tracked-file repository scale and changed-category composition, including 5 staged/unstaged overlaps, 2,215 untracked paths, and 7,710,595 regular-file bytes. Five alternating paired traversals returned 17 pages and exact category membership each time. Full assemblies fell 17→1; traversal p50/p95 fell from 40,794/44,398 ms to 4,696/5,150 ms. Aggregate bytes were 960,393/963,465 B; maximum page 67,388/67,580 B; snapshot residency 3,481,515 B. These are historical fixture results, not live GCT latency; their harness is retired with the Git-backed benchmark files.
  The live target is therefore not accepted as safely comparable: its dirty shared state is concurrent, `git status` refreshes index stat data, and its external changed symlink is rejected by continuation guards. Preserve this limitation instead of attributing synthetic results to the live repo.
  The prior controlled 4,096 command is retired with the Git-backed harness;
  only synthetic page projection/cache costs remain reproducible without Git.
  The measured scale and local browser-consumer evidence now exist. The source
  pointer remains open pending a comparable large actual-worktree sample and
  clean focused Test Genie terminal receipt; PT2's three-window showcase and
  PT5 ratchet evidence are separate acceptance requirements. Owner: Git Control Tower. Full contract,
  commands, methodology, and limitations: [MATURITY-SCOPE-ASSESSMENT](MATURITY-SCOPE-ASSESSMENT.md).
- **BAS-dependent phases are conditional.** Smoke/performance paths can require
  Browser Automation Studio and must remain skipped with an honest runnability
  reason while BAS is unavailable. This is an environment contract, not license
  to report those phases as passed. Owner: Test Genie plus Git Control Tower;
  next step: retain this dependency in the phase descriptor and certify on a
  BAS-ready window.
- **Typed transport migration remains incomplete.** The live inventory now
  records num[sot]:15 REST registrations (5 GET / 10 non-GET) and num[sot]:18 GCT Connect services / num[sot]:155 RPCs, plus the
  external ui-health VisualHealth mount. ReviewService owns typed summary and
  job-status reads; ScenarioService owns scenario list, envelope and isolation reads;
  SourceDistributionService owns source-ramp list and detail projections;
  TidinessService owns tidiness-manager projections; AgentReadService owns
  Agent Manager profile/run/event/diff projections, with exact GCT scenario-tag
  and Agent Manager task-scope checks for run binding.
  Duplicate REST registrations/UI calls are gone for those domains.
  The owner references in [api-endpoints](../reference/api-endpoints.md) and
  [DESIGN](../../DESIGN.md) describe the current generated Connect boundary and
  documented exceptions. Owner: Git Control Tower. Next: continue endpoint-level
  migration only where route/caller evidence shows an eligible owner path; retain
  documented operational and external-owner exceptions. This is progress, not
  completion of the transport migration.

The terminal review-job retention policy remains the single unresolved
operator-owned decision at the top of this file. Preserve all terminal records
until the recovery/idempotency horizon and inspectability requirement are
settled. This triage made no retention or terminal-data changes.

## Engagement overwrite (resolved 2026-09-02)

`baseline start` wrote the engagement manifest unconditionally, so a second
session starting an engagement for the same scenario and slug silently took
over the first session's restore point. The control plane's
`recovery.WriteEngagement` now refuses to overwrite a live (unexpired)
engagement and names the holder (scenario, slug, mode, created and touched
times); `baseline start --replace` and `vrooli recovery write --replace` are
the explicit override. Guard: `TestEngagementStartRefusesLiveEngagement`
(`internal/app/recovery`).

2026-10-07 (O15): that guard ran at the manifest write, after `start` had
already re-captured the restore point. A worker's `baseline start --name
bas-goal` put the working tree under live and then failed with "engagement is
live". `baseline start` now reads the floor before it captures anything. It
refuses an open engagement of the same name (expired ones too) and any second
engagement for the scenario. `--replace` takes over the same name and keeps the
restore point and anchor. Guards: `TestStartRefusesOpenEngagementBeforeCapture`,
`TestStartRefusesSecondEngagementUnderAnotherName` and
`TestStartReplaceTakesOverWithoutRecapturing`. A small window remains between
the check and the capture; `vrooli recovery capture` itself does not refuse an
open engagement.

## Worktree Domain Follow-ups (2026-05-16)

The worktree domain shipped Tiers 1 + 2 against the WorktreeService /
RepoService Connect-RPC surface. Deferred from this work and tracked
here:

- **UI worktree feature surface.** The `WorktreeSidebar`, `WorktreeRow`,
  `CreateWorktreeModal` components and the status-header worktree badge
  are not yet implemented. CLI is the agent-facing surface for now. When
  the UI lands, it MUST consume the generated Connect-Web client at
  `packages/proto/gen/typescript/git-control-tower/v1/worktree/` — no
  hand-written interfaces.
- **Branch UI tooltip for claimed worktrees.** `BranchSelector.tsx`
  should disable the switch action and show a tooltip when
  `checked_out_in_worktree` is non-empty. The typed BranchService shape already
  carries the field.
- **Resolved 2026-11-21 — audit events for worktree mutations.** The Connect
  handlers emit `WorktreeCreated`, `WorktreeRemoved`, `WorktreeLocked`,
  `WorktreeUnlocked`, `WorktreeMoved`, and `WorktreePruned` through GCT's
  asynchronous audit logger after successful operations and validated dry-runs
  (`dry_run=true`). Invalid dry-runs emit no success event. Coverage is in
  `api/handlers/worktree/connect_handler_test.go` and
  `api/worktree_audit_test.go`; `GOWORK=off go test ./...` passes in `api`.
  Test Genie unit `20261121-142344-2c854b7a` remains failed on shared missing
  `ui/card` imports and UI coverage collection, unrelated to this API slice.
- **gen-endpoints / EndpointDescriptor parity for new domain.** The
  worktree and repo Connect services are mounted directly in
  `connect_wiring.go` without `Module.Endpoints` / `EndpointDescriptor`
  metadata. Once a second domain adopts the template's module pattern,
  port both domains to `module.Module` + `validateTransport`.
- **Remaining incremental-migration candidates.** Per
  `feedback_incremental_template_migration`, retrofit one domain at a
  time. Branch is now on BranchService; review and audit callers are typed.
  The remaining routes are listed with owner/authority notes under the REST
  exception and compatibility sections in `docs/reference/api-endpoints.md`.
  Migrate only after confirming a typed owner contract, otherwise record a
  route-specific RESTException; the overall pointer remains open.
- **Tier 3 worktree features (research candidate).** Agent-session ↔
  worktree mapping; worktree-aware commit composer; cross-worktree
  conflict pre-flight; worktree health overview (stale detection);
  "create worktree from this branch" one-click flow aligned with
  Claude Code's `isolation: "worktree"` integration.

## Agent-Access Policy Gate — Deferred Work

The agent-access policy gate landed in 2026-05-21 (see ARCHITECTURE.md
"Policy Gate"). The following items were scoped out of the initial
landing and are tracked here:

- **Per-command policy granularity.** Today the policy is coarse: one
  `agentAccess` value applies to every mutating Connect method.
  Per-procedure overrides (e.g. allow `LockWorktree` for agents but
  deny `RemoveWorktree`) would let operators tune the gate without
  flipping the global lever. Defer until at least one operator asks.

- **REST-backed domain coverage.** The Connect-RPC interceptor now covers
  WorktreeService's context-intent mutations and the handler-managed
  RepoService commit plus BranchService mutations. Repository writes and
  review/audit operations use their typed owner services. The remaining REST
  registrations are operational health, webhook ingress, external visual
  capture/media, opaque artifact streaming, and Agent Manager compatibility
  operations; see the endpoint reference for their individual owner and
  authority boundaries. Keep the scenario-level migration pointer open until
  every remaining registration and caller has a verified typed migration or
  an explicit RESTException disposition.

- **2026-11-21 transport follow-up — review/audit CLI residue resolved.** The
  API registers neither `/api/v1/review/summary`, `/api/v1/review/run/{jobId}`,
  nor `/audit`; those owner contracts are ReviewService and AuditService. The
  CLI still had four callers on the retired review/audit REST paths. Summary,
  job polling/status, and audit listing now call the generated owner clients;
  HTTP-backed CLI regressions verify request values, usable owner totals and
  completion status. Current router inventory is 15 routes (5 GET, 8 POST, 2 DELETE). This resolves the CLI
  residue only: repository mutation REST exceptions and foreign-owner/binary
  compatibility routes still require per-endpoint disposition, so the overall
  transport migration and canonical source pointer remain open.

- **2026-11-21 transport follow-up — visual-capture read group resolved.** Four
  metadata/path GET routes now use the generated `VisualCaptureService` and its
  repository-scoped read methods. The four corresponding UI callers use the
  generated client. The remaining GCT/BAS routes are trigger and deletion
  mutations plus screenshot/video byte delivery. The current trigger and delete
  handlers use `RepoRead`, directly call BAS/storage, and do not invoke typed
  mutation intents or GCT audit; retain them until authority/audit semantics are
  specified. Screenshot/video stay REST until an owner streaming contract exists. Owner tests
  cover scoped list/detail/stats/path behavior and traversal rejection. The
  overall transport pointer remains open; see [API reference](../reference/api-endpoints.md)
  and run evidence in `steward-free-problems-20261121`.
- **2026-11-21 transport follow-up — residual route/caller inventory.** The
  router has 15 REST registrations (5 GET / 8 POST / 2 DELETE) and 18 GCT
  services / 155 RPCs. A fresh caller map found no safe independent GCT-owned
  group to migrate: health remains an unauthenticated probe (zero runtime UI callers; lifecycle
  probes are external); webhook ingress has no GCT UI/CLI caller; visual capture
  has three mutation-hook callers, two screenshot-URL consumers and no video-URL
  caller; Test Genie artifacts have three UI consumers and preserve Range
  streaming; six Agent Manager routes map to six UI calls. No GCT CLI caller
  uses these routes; the CLI UX-capture commands target BAS directly.
  Agent Manager's five run operations have upstream Connect RPCs, but the GCT
  browser facade has no GCT request-bound mutation-intent contract; attachment
  upload remains multipart. The relevant GCT Agent Manager API/UI files have
  concurrent uncommitted edits, so they were left untouched. Review evidence:
  `steward-free-problems-20261121/checkpoints/2026-11-21-pt2-gct-residual-rest.md`.
  No route, service, RPC, or PROBLEMS item closed; the one transport pointer
  stays open pending a safe eligible contract and callers.

- **Global `--i-was-explicitly-authorized` CLI flag.** Today the
  override is wired via the `VROOLI_GCT_AUTHORIZED` env var that the
  callerheader interceptor reads. A first-class global flag would
  produce friendlier ergonomics (`git-control-tower repo commit
  --i-was-explicitly-authorized`); plumb it through `cliapp`'s flag
  layer in a follow-up.

- **PROBLEMS.md entry for unverified opencode signal.** Per
  `packages/cli-core/docs/reference/agent-detection-signals.md` the
  opencode `OPENCODE_PID` signal is confirmed via static analysis but
  not yet observationally confirmed inside a real opencode-launched
  shell. Re-verify once agent-manager grows an opencode runner that
  actually spawns opencode (today the runner shells to claude
  internally).

- **Detection for additional runtimes.** Cursor (background agent),
  Antigravity CLI — same verification methodology as codex/opencode/
  grok; deferred until a confirmed self-set tool-shell signal exists for
  each. (Grok CLI graduated 2026-06-28 via its `GROK_AGENT=1` sentinel;
  Antigravity CLI — Google's `agy`, replacing Gemini CLI — graduated
  2026-06-29 via `ANTIGRAVITY_AGENT=1`, binary-confirmed with live `/proc`
  confirmation pending. Cursor remains deferred until a harness exists.)
  Until then, the gate falls through to `CallerKindUnknown` (treated as
  human) for those sessions, recoverable via `VROOLI_CALLER=agent`.

## Deferred Ideas

- Multi-repo support (path switching, isolation, multi-tenant auth).
- Real-time UI updates (fsnotify + WebSocket channel) once baseline endpoints
  exist.
- **Bulk backfill of `// DOC:` cross-references** across the API/CLI codebase.
  The 2026-05-03 docs audit reported 230 exported symbols missing DOC anchors.
  Out of scope for the current docs-health remediation; high-signal anchors
  added at three sites (api/server.go, cli/domains/domains.go, ui/src/App.tsx)
  as exemplars. Decide later whether to invest in full backfill vs. accept
  partial coverage as the long-term equilibrium.
- **FileList row virtualization** — the 2026-05-03 perf audit added a
  `<Profiler id="FileList">` boundary; if comparison-run data shows
  per-commit cost exceeds ~5 ms or row counts grow into the hundreds,
  virtualize via `@tanstack/react-virtual` (already a dep).

## Work ladder

- Rung: W3
- Evidence: the canonical PRD wizard now covers the active maturity capabilities
  while preserving every legacy OT identifier; `business-health validate scenario
  git-control-tower` and `vrooli scenario requirements validate git-control-tower`
  both pass at L3 for contract, registry, linkage, and evidence traceability.
  The W3 scenario-owned run `20260906-182152-dfca5497` is admitted and remains
  terminated with `failed` after reaching architecture; the receipt identified
  an unwired routed database/file-root seam plus inherited health/fixture findings.
- Blocker: no contract or obligation defect remains; a replacement W3 receipt is
  required after the routed isolation repair and targeted regression validation.
- Measured: 2026-09-06

## Identity and desktop entitlement work ladder (2026-09-07)

- Rung: W3
- Evidence: the identity/authentication plan requires a documented
  `personal_local` default, explicit four-mode desktop support, resource-specific
  audiences, and browser credentials that are not readable by JavaScript. The
  current GCT manifest declares `shared_provider` as its default and only
  advertises two modes; several relying parties still fall back to
  `scenario-authenticator:default`; and the UI writes the privileged access
  token with `document.cookie`.
- Blocker: implementation contract drift in scenario-owned authentication
  wiring. This is repairable in the worktree; it is not an authority blocker.
- Measured: 2026-09-07

## Work ladder — outgoing history safety (2026-09-07)

- Rung: W3, scoped implementation under OT-P0-006, OT-P0-011, and OT-P0-014.
- Evidence: the reported GitHub rejection names a 440820652-byte Vault executable introduced in the oldest of four outgoing commits. The push path had no historical blob-size preflight. User authorized detection, isolated preparation, and safe seam-based validation before touching this real history.
- Repair: typed outgoing-history inspection and isolated recovery preparation, exact preview intent binding, durable artifact status, and UI explanations. Application to the active checkout and automated LFS migration remain explicitly unavailable; they require a separate coordinated workspace-checkpoint contract.
- Measured: focused adapter tests restore an original bundle independently, repair four outgoing commits (including a later deletion and empty checkpoint), and preserve source refs, index bytes, staged/unstaged changes, and untracked files. Fault injection covers preparation commands and storage failures. Full W0–W2 readiness was not asserted.
- Tooling finding: `vrooli package refresh proto git-control-tower --no-restart` failed parsing template Go replace placeholders. Reported as `knw-1788817702005618488`; generated UI dependencies were refreshed through the scoped SDA install gateway.

### Validation outcome for outgoing-history safety

- Focused checks: 26 UI tests passed; TypeScript and scoped ESLint passed. API, pushsafety, policy gate, transport, and complete CLI package tests passed. Race-enabled safety tests and the API-core strict file-routing tests passed.
- Test Genie `20260907-215822-eb6c07ef`: structure and proto passed; unit failed. The new CLI command inventory expectation was corrected. The subsequent unit run `20260907-220346-80421731` still failed on existing UI test-policy drift and UI execution failures.
- Full UI execution: 430 passed, 9 failed across FileList (8) and DiffViewer (1). These files were not edited by this work; observed causes require separate investigation. Scenario QA entries: `knw-1788818622060875232` (UI failures), `knw-1788818622384056243` (policy drift).
- Production service was not restarted. No live branch rewrite, index change, checkout, stash, cleanup, or push was performed. Shared-worktree evidence does not certify an immutable full-scenario revision.

### Recovery hardening follow-up (2026-09-07)

- Rung: W3, scoped repair of reviewed reattachment and verification gaps.
- Changes: repository-bound latest-operation discovery independent of HEAD;
  exact operation-ID lookup; SHA-256 evidence and rechecks; independent candidate
  bundle restore and reference verification; explicit damaged/unverified/stale
  status; read-only current-remote reinspection; UI consent and status boundaries.
- Safety: production application, rollback and publication were not added or
  invoked. Actual four-commit HEAD remained `baaa1c5dd9e231c963b65d728c02b017c7ac4d69`.
  Preparation tests use temporary repositories and leased temporary artifacts.
- Measured: focused recovery/domain/HTTP tests with race detection; complete CLI
  package tests; 18 UI/API tests; TypeScript and scoped ESLint. Real-browser
  capture `b46a1da9-b9d1-4c47-8cd3-0387c0f1aa39` completed consent, preparation,
  reopening and stale-operation discovery through the production dialog.
  The outer fixture verified refs, index bytes, staged/unstaged changes,
  ignored/untracked content, local deletion and symlink preservation afterward.
- Browser limits: authentication and remote inspection are controlled seams;
  actual GitHub authentication and production identity-provider wiring are not
  certified. Earlier browser fixture build/routing errors were corrected before
  the passing capture. An adhoc BAS wait returned no receipt within 120 seconds;
  the bounded page-capture path supplied the final evidence instead.
- Scenario validation: run `20260907-223410-9c9111b0` passed structure and failed
  unit on `UNIT_POLICY_PROJECTION_DRIFT` and UI `TEST_EXECUTION_FAILURE`.
  Full W0-W2 or full-scenario readiness is not asserted.
- External tooling: BAS schema filter binding mismatch reported as
  `knw-1788820628241203086`. No unrelated scenario changes were made.

- Final validation update: unit run `20260907-224249-a2cf28a9` remains failed.
  It reports the prior UI policy/execution issues, a missing UI role observation,
  and `TEST_DEPENDENCY_MISSING`. The final whole-app TypeScript check reports
  `TS2307` in `ui/src/main.tsx:1` for `@vrooli/iframe-bridge/react`; that file
  changed concurrently at 18:37:58 EDT and was not edited by this work.
  This supersedes the earlier whole-app typecheck pass. Reported as
  `knw-1788821073948240062`. Final 18 focused UI/API tests and race-enabled
  recovery/HTTP tests pass.
- Runtime boundary: this task did not restart production. The live service was
  restarted by another workflow during the task (start record 22:17:43 UTC).
  Final read-only discovery still returned `invalid recovery identity`, so the
  final hardening is not certified as deployed. No real recovery was prepared.

## Work ladder — proactive push-safety UX (2026-09-07)

- Rung: W3, scoped implementation of the user-approved indicators. Existing
  staging/commit and history components had no file-size warnings; Push opened
  the only inspection surface. No W0–W2 readiness claim is made.
- Change: shared read-only reports across desktop/mobile; staged-object checks;
  row and commit warnings; history introduction/inheritance badges; accessible
  recovery review from blocked push controls; explicit unknown/stale snapshots.
- Safety: source history/index and recovery artifacts are not changed by these
  indicators. Local commits retain existing human authorization. Recovery
  preparation is still separate, and application/rollback remain unavailable.
- Tooling limitation: normal scoped protogen failed on an unrelated missing
  template-validation-react-vite schema. Direct scoped buf generation succeeded.
  QA record: knw-1788822252046014472. No unrelated schema was repaired.
- Validation: 51 focused UI tests passed, whole-app TypeScript and scoped ESLint
  passed, and focused backend/domain/recovery tests passed with the race detector.
  A real temporary unborn index retained its exact bytes while the checker used
  a small staged pointer instead of the oversized working copy.
- Test Genie `20260907-230417-99ce55f5`: structure passed; unit remains failed
  with test-policy drift and UI test-execution failures. This does not establish
  full scenario readiness. The new indicator suite uses the canonical renderer;
  broader existing policy and execution failures remain separately recorded.
- Deployment: no live service restart, publication, or real recovery operation
  was performed. These indicators require the updated API and UI together.

## Work ladder — history recovery access and compact tabs (2026-09-07)

- Rung: W3. History mode replaces the normal sync navbar and lacked recovery
  access. Commit Files lacked outgoing-violation attribution.
- Change: desktop and compact history headers open the existing read-only
  recovery dialog; Commit Files displays path/size warnings and identifies
  blockers outside the selected commit's changed-file list. Report paths and
  commit IDs are separate sets, so badges deliberately describe outgoing-history
  association rather than inventing exact path/blob identity in a selected tree.
- Compact styling diagnosis: Tabs@1.3.0 registers baseStyles and tab rules with
  the same stylesheet key; StyleSheet retains the first and drops the latter.
  A focused FileList test reproduces the collision warning. Live browser capture
  e38fd341-90ac-4430-aec4-6c782d68d6d1 reproduces unstyled, unspaced labels.
- Repair: consumer-scoped compact CSS restores spacing, sizing, selection color,
  horizontal overflow and focus. Compact/underline options remain unchanged.
  Remove the bridge after a governed Tabs release repairs stylesheet registration.
- Library boundary: `components draft-begin Tabs` refused a released 1.2.2 hash
  mismatch. No library release or integrity records were edited. QA record
  knw-1788823052680370776 retains the collision and draft failure.
- Validation: 20 focused UI tests pass, including desktop/compact recovery
  actions, path attribution, later deletions, missing reports, and compact tab
  keyboard selection. TypeScript and scoped ESLint pass. Requested Test Genie
  structure run was not admitted (caller preview capacity saturated); no run ID
  was issued. Prior scoped structure evidence remains historical, not a new pass.
- Deployment: no live service restart, Git mutation, or recovery preparation.
- Browser verification: isolated production-source fixture capture
  686a6a2f-a7e0-49d9-b970-5ad9acaaef78 reached its assertion selector after
  checking nonzero compact padding, minimum height, and distinct selected text
  color. Screenshot confirms restored compact spacing and selection. The live
  screenshot above is a before-state capture, not evidence of deployment.
- Upstream resolution: Tabs 1.3.1 is now published and installed through SDA.
  The temporary compact CSS bridge has been removed. Published-package browser
  capture aeecc4c3-f17c-4aeb-90b6-2d78542db791 and the consumer compact-tabs
  regression pass without it. The library migration script now preserves
  released sources and refuses to merge multiple injection identities blindly.
  Retained release-source recovery evidence is recorded in the RCL problems log.

### Recovery dialog presentation — 2026-09-07

Scoped W3 repair: user reported the recovery dialog lacked the visual hierarchy of commit authorization. Matched its shell, typography, snapshot cards, disclosure styling, approval card and action footer; preserved recovery consent and backend behavior. Twenty focused UI tests, TypeScript, ESLint and production build passed. BAS observer execution `333ed873-e0d1-4bf9-a72a-cd00ba5213a6` confirmed the live blocked dialog, with screenshot inspected. The requested Test Genie unit admission was rejected as resource_exhausted (shared caller preview capacity); no suite verdict is claimed. UI assets were updated while retaining previous assets; no recovery preparation or Git mutation was performed.

## Work ladder — quiet file-size checks (2026-09-08)

- Rung: W3, localized UI behavior. User requested silent successful checks and fewer repeated file-size messages after recovery.
- Evidence: PushSafetyNotice and StagedSafetyNotice rendered for every report, history rows announced passing and inherited checks, and both file panels repeated summaries.
- Change: successful/loading/stale checks are silent; sync or the replacement history navbar owns the outgoing warning/error summary. Staging keeps a concise commit warning and affected-row badges. History marks introducing commits and affected paths; duplicate file-panel summaries and commit-panel push notices are removed. Full details remain in the review dialog. Backend push checks and recovery behavior are unchanged.
- Validation: 28 focused indicator/dialog/sync tests passed, including clean desktop/mobile history, warning-only files, stale and failed reads, and retained review actions. Whole-app TypeScript, scoped ESLint, production build, and scoped diff whitespace check passed.
- Scoped Test Genie unit run 20260908-070753-8263d554 failed with UNIT_POLICY_PROJECTION_DRIFT and TEST_EXECUTION_FAILURE plus architecture findings. Similar policy/execution limitations are recorded above; this run does not certify the full scenario and failure attribution was not established. Existing QA records knw-1788818622060875232 and knw-1788818622384056243 track the earlier UI execution/policy findings.
- Delivery: production UI assets rebuilt. No service restart, history rewrite, index operation, or push was performed.

## Work ladder — mutation latency (2026-09-08)

- Rung: W3, scoped performance and async UX repair. User reported slow staging, committing, and pushing.
- Confirmed: authorization repeatedly requested full UI status enrichment. Read-only benchmark on the live checkout measured 3.191 seconds for full status versus 0.379 seconds for the lean fresh snapshot. This component timing does not measure complete actions.
- Repair: fresh lightweight authorization/target reads; per-repository serialized writes with concurrent optimistic projections and isolated rollback; one status reconciliation after queue drain; all pending paths tracked; early commit feedback and prompt history refresh; redundant pre-push fetch removed; safety scans paused during writes.
- Evidence: 77 focused UI tests, targeted race-enabled backend tests, TypeScript and scoped lint passed. Test Genie unit run 20260908-072311-87086d30 failed broader UI policy/execution and architecture checks. No full-scenario certification claimed.
- Tooling: shared Go cache references failed to resolve during initial compilation. Isolated GOCACHE allowed tests to pass; QA report knw-1788852252831737666 records the observation without assigning a cause.
- Safety: mutation tests use fakes or temporary repositories. The live benchmark only reads repository state. No stage, commit, recovery, or push was executed against the user's checkout.
- Delivery: lifecycle restart startop-482edfbe966d1ecb6c764f45cb688e0f completed healthy at 2026-09-08T07:27:15Z after setup/build. Updated API and UI are running.

## Work ladder — responsive mutation dialogs (2026-09-08)

- Rung: W3, localized UI behavior under the existing mutation-authorization and push-safety obligations.
- Evidence: the commit authorization surface was mounted only in the desktop App branch, while push recovery used a hand-rolled fixed overlay. On narrow screens, commit state could be pending without a rendered dialog; push overlay presentation was not owned by the shared portal-backed dialog primitive.
- Repair: extracted `CommitAuthorizationDialog`, mounted it in both desktop and mobile App branches, and migrated commit authorization plus push safety review to `react-component-library:ResponsiveDialog`.
- Validation: 27 focused UI tests passed; TypeScript, scoped ESLint, production build, and diff whitespace checks passed. Test Genie unit run `20260908-151507-53396297` remains failed on existing `UNIT_POLICY_PROJECTION_DRIFT` and `TEST_EXECUTION_FAILURE`; no full-scenario pass is claimed.
- Delivery: no Git mutation, recovery preparation, push, or production restart was performed.

## Work ladder — batched stage clicks (2026-09-08)

- Rung: W3, localized staging interaction and mutation-throughput repair under OT-P0-004 and OT-P0-014.
- Evidence: each row action called `stageFiles` independently. React Query serialized those calls per repository, but each queued click still repeated authorization and a Git index write. The existing endpoint already accepts multiple paths, so the UI was leaving a batching seam unused.
- Hypotheses: the dominant cause was per-click request creation; a status-refresh loop was less likely because status reads are disabled while workspace mutations are pending; row rendering was not the owning path because the action handler created one mutation per click.
- Repair: the first stage action remains immediate. Additional stage actions received while it is active are deduplicated and sent as one follow-up path batch. Queued paths keep per-row pending indicators, and the batch is scoped to the active repository.
- Validation: focused stage-batcher and core mutation tests pass (7 tests total), TypeScript passes, changed-file ESLint passes, and `git diff --check` passes. Test Genie unit run `20260908-155346-1ec82ebf` failed on existing `UNIT_POLICY_PROJECTION_DRIFT`, `TEST_EXECUTION_FAILURE`, and architecture findings; it does not certify or invalidate this focused repair.
- Delivery: no service restart, repository staging, commit, recovery preparation, or push was performed.

### Proposal delivery checkpoint — full workspace/history slice

- Full proposal workspace is mounted once in App with deep-linked proposal/file/
  revision state; desktop file/diff/inspector panes and mobile overview/files/diff.
  Inbox groups work and explicitly combines frozen selected revisions. Old inline
  detail mount/live working diff fallback removed. Close optional reason/replacement,
  exclusion, prior-work acknowledgment, retained revision reads and reported source
  evidence are present. Immutable diff reuses RepoService.GetRepoDiff and existing
  diff decoder/renderer; separate proposal diff RPC retired to reduce duplication.
- Added explicit captured-to-current comparison (read only) and confirmation before
  adopting current contents; comparison cannot be approved. Snapshot unavailable
  legacy revisions are honest and require explicit adoption. No real proposals changed.
- History now reads full Git messages and NUL-delimited paths, exposes body/trailers/
  continuation message, and selected history links back to proposals. Shared Continue
  parser retains effort/plan/backlog/work links, adds predecessor hash, excludes old
  proposal/run/epoch/author attestations. P/pN remains usable. Owner read adapters for
  effort/epoch/run/plan/backlog use typed Connect, truthful missing/private states and
  bounded response budgets. No Plan Manager used to manage this engagement.
- Domain schema moved from inline SQL to embedded proposals/schema.sql via api-core
  SchemaProvider/EnsureSchemas. Retired dead automatic fold domain/CLI behavior.
- Production temporary-repository regressions caught manual HEAD.lock conflicting
  with Git's own reflog lock. Publication now uses prepared Git ref transaction plus
  index lease and checks destination after transaction lock acquisition. Successful
  exact staged+unstaged publication, hook tree/message rewrite refusal, binary/
  deletion/mode/symlink retention and full-message/literal newline path history tests
  PASS. Domain/transport/CLI focused tests pass; proposal UI tests updated for new
  expected UX (one save-blocker ordering fix pending rerun).
- Governed dependency owner installed approved genproto/googleapis/api annotations
  dependency required by typed Agent Manager client. Scenario setup succeeded after
  correcting compile issues and refreshed copied UI proto dependency; UI type-check
  passed before final comparison schema. Final schema generation pending completion.
- Remaining: validate final proto/consumer refresh; finish provenance/continuation UI
  tests; workspace/mobile/inbox/conflict regression tests; request-scoped owner auth/
  resolver evidence tests; candidate lock/race/filter/unborn/base-move regressions;
  lint cleanup and bounded list/revision controls; actual BAS desktop/mobile captures
  against mockups; scoped Test Genie phases and owner waits; final docs/work journal.
- Existing whole-UI lint also flags unrelated SourceDistributionPanel typing,
  SettingsModal unused test argument, api-core dead SSE imports and AIProvenanceTab
  memo warning. Fix narrow debt where safe; preserve concurrent dirty work.

### Proposal delivery checkpoint — final correctness and validation

- Actual retained revision list replaces inferred legacy history; exact destination
  name/path displayed, immutable history ignores but preserves current message drafts.
  Async approval preparation cannot reuse a changed review/acknowledgment/draft.
  Diff load failure blocks approval. Closing replacement previews omitted paths.
- Added anchor effective mode, raw-byte drift verification even with canonical-equal
  filtered blobs, and index-only/no-contribution exclusions without touching staging.
  Named destination branches required; restore work has bounded original context.
  Verified proposal commits record precommit receipts; receipt errors remain visible.
- CLI retained diff and exact-revision explicit combination/close paths delivered;
  published-but-failed approval displays recovery commit identity and notes.
- Owner auth forwarding is read-only, response bounded to 800 ms, duplicate reads
  deduplicated. Regression coverage includes owner revision/epoch/missing/privacy states.
- Removed obsolete nested queue, duplicate diff RPC/decoder/SSE parser/union helper,
  inline schema SQL, automatic folding and old post-publication retry. Narrow existing
  UI lint issues and virtualized FileList test fixtures repaired, not relaxed.
- Owner artifact 6eda94b04237575c4c9d7403697e6bcec53bb957dd25d032eed92a9069498a6e;
  final make verify-committed-gen PASSED. Governed lifecycle setup refreshed consumer.
- Full API go test ./... PASSED. Full UI 60 files/493 tests PASSED; additional two
  final review guard/replacement regressions PASSED. UI type check and lint PASSED.
  Proposal CLI + worktree manifest contract tests PASSED; full CLI has three unrelated
  trusted-base/baseline fixture failures reported as knw-1791478030261644073.
- First scoped Test Genie run 20261008-162550-e81e998d: structure/api passed;
  unit/quality/workflow/experience failed. API restore note/UI virtualization failures
  fixed; stale chunk recovery fixed with manual reload preserving drafts. Remaining
  policy projection/architecture/playbook/experience binding debt requires final rerun
  and honest report. No real proposals closed/refreshed/approved, and no operator
  repository staging/commit/push performed. No Plan Manager engagement operations.

### Proposal delivery checkpoint — observer proof and publication recovery

- Final live BAS desktop journey 7a89cd95-328f-4c75-bd75-5e168d0c76b7 and mobile
  4dd6f9f1-67d1-4788-aecb-8691da14d32a completed: deep link, files/diff/mobile
  transitions, close form with explicit code/index preservation, and inbox return.
  Neither confirms closure or applies a commit. Legacy capture-needed view inspected.
- Browser-local captured review fixtures 89878c3f-770d-46aa-a7ce-07883a4e3bac desktop
  and c5f9ee0d-fef7-4446-aba1-166a9043d3e4 mobile completed and captures inspected.
  Fixture heading identifies simulated data; mutation RPCs are blocked. These prove
  rendering/layout only, not production API publication or a human approval.
- Maintained proposal-review/inbox-observer uses owner-registered selectors and V2
  actions. Workflow owner requires snake-case execution_mode=observer; its classifier
  treats all clicks as mutating, so maintained observer uses assertions/navigation
  only. Live back/close-tab journeys remain separate bounded observer receipts.
- Production adapter check regression verifies portable configured precommit against
  private candidate, mapped environment root, exact proposed file and base contents
  for unrelated unfinished files; passing timestamp/stdout retained. PASSED.
- Lost Git ref acknowledgment regression forces publication then suppresses commit
  acknowledgment. Publisher now resolves the destination under a bounded detached
  recovery context before deciding whether index restore is safe. Verified publication
  is recorded; uncertain publication names the candidate and requires recovery review.
  Regression PASSED with temporary Git/SQLite only.
- Final wider run 20261008-172905-8e73d8d5: structure/api PASSED, unit/quality/
  workflow/experience FAILED. Full API/UI execution passed; CLI trusted-base tests,
  policy projection/companion/coverage debt remain. Quality includes existing branch/
  repo interactive boundary, missing Makefile targets and global TS assertion debt.
  Six API playbooks use retired BAS schema; workspace experience bindings/claims and
  mobile chrome measurement fail. One new observer metadata/classifier issue found
  in that run was repaired and rechecked through workflow owner/standalone BAS.
- Original virtualized FileList fixture bug report knw-1791478030259573196 is now
  repaired by this delivery (20/20 pass); published entry remains immutable. The
  trusted-base fixture report remains knw-1791478030261644073. Additional catalog/
  experience observations filed separately; receipt IDs will be added below.

### Final delivery record — 2026-10-08

- Feature acceptance: complete across retained capture/revision/diff, explicit
  combination/closure/exclusion, risk acknowledgment, isolated candidate publication,
  full proposal workspace/mobile navigation/drafts, full-message history/Continue
  and typed owner-backed provenance. Scope limits remain as stated in DESIGN.md.
- Final checks: all API packages PASS (`go test ./...`); all UI 60 test files/496
  tests PASS; UI type check/lint/production build PASS; proposal CLI plus worktree
  manifest tests PASS; proposals/trailers domain tests PASS; governed proto verifier
  PASS with artifact 6eda94b04237575c4c9d7403697e6bcec53bb957dd25d032eed92a9069498a6e.
  Production adapter regressions explicitly cover configured private checks,
  hook tree/message/whitespace rewrites, lost acknowledgment, effective Git mode,
  raw-byte drift with equal filtered blobs, anchor chmod and index-only exclusions.
- Final unit/api/workflow run 20261008-174336-5b7a06fa: API PASS; unit/workflow FAIL.
  Unit's execution failure is CLI trusted-base fixture debt; no API or UI execution
  failure. The new proposal observer has zero findings in the native workflow
  report; broader catalog has 29 findings. Wider six-phase run
  20261008-172905-8e73d8d5 remains the quality/experience/structure receipt.
  These are failed scenario runs, not a production-readiness certificate.
- Maintained read-only observer efc0ddc6-6d77-443b-a801-174e55ca817e PASS; static
  workflow owner recheck has no proposal-review findings. API playbook schema debt
  filed as knw-1791481217193596235; workspace experience reconciliation debt as
  knw-1791481220743111198 through report-bug. Existing CLI trusted-base observation
  remains knw-1791478030261644073; FileList fixture observation was repaired here.
- Final lifecycle setup/restart completed healthy at 13:48 EDT, API 18710/UI 21400.
  Live read-only observer captures and simulated captured-diff evidence are named
  above; mobile concept mockup inspected. Inbox load/completed and legacy capture
  standing inspected. Explicit source revision selection survives review and
  proposal file arrows move focus with selection.
- Ordinary/operator repository commits, staging, push, history rewrite, real
  proposal mutation and human production approval were not performed. The operator
  can enter ?proposal=inbox; the existing open legacy review requires Adopt current
  contents before it becomes approvable. Whole-file risk is explicit, not isolated
  hunk attribution. Large real-repository approval latency and human actuation
  remain unmeasured; safe temporary-repository publication is the behavioral proof.
- Validation logs currently at /tmp/gct-{api-final-full,ui-final-full,cli-final-focused,
  type-final,lint-final,ui-final-build,proto-final-verifier}.log; durable scenario run
  findings/artifacts and BAS execution IDs are the long-lived receipt owners.

- Immutable work journal receipt: 16a0ff35-bc84-42a3-b315-b47558e5bfff.
- Final message verification reads the raw commit object and removes only Git’s
  structural final LF. Additional hook whitespace is a mismatch and refuses before
  publication; the named whitespace regression and full API suite pass.
- Production build succeeds with the existing large-chunk warning (main bundle
  about 1.4 MB before gzip); broad bundle splitting remains separate performance debt.


## Completed follow-up — proposal guidance and saved-version approval

- Authority: operator requests intuitive terminology/help, clickable blocked-action
  explanations with next steps, and approval despite later file changes.
- Rung: scoped W3 behavior extension under the approved exact-reviewed-content target;
  DESIGN.md follow-up supersedes blanket drift refusal only in intent-bound snapshot mode.
- Recall: search-hub found existing GCT documentation; run/memory providers degraded.
  Skills reused: experiential-ui-design, scenario-work-ladder and their prior-loaded guidance.
- Design: retained blobs staged via a new Git seam; no writes to working files. Different
  staged versions require human review/unstaging, not silent replacement. Existing strict
  mode remains for clients that do not opt into saved-version approval. Dialog/help composition
  remains feature-owned; no dependency additions or Plan Manager work.
- Complete: contextual help, blocked-button guidance with specific next steps, and
  explicit saved-version versus latest-files review choices. Shared blocker composition
  keeps explanations/actions aligned and removes duplicated message-save logic.
- Validation: full API passes; 504 UI tests pass; focused CLI proposal/worktree tests pass;
  lint/type-check/build/selector check/proto owner verifier pass. Desktop/mobile BAS
  help/update-cancel passes against real data; browser-local captured/later-edit fixtures
  pass with mutation RPCs blocked. Exact commit behavior is proved only in temp repos.
- Broader run 20261008-182338-da144e10: API passes; unit/workflow/quality retain existing
  policy/schema/quality failures. The earlier concurrent-setup run admitted no phases.
  Feature results are separate from scenario certification. Detailed evidence and BAS
  execution IDs live in DESIGN.md. No real proposal mutation or Plan Manager use.

- Follow-up work journal receipt: `3b8a385d-a446-4ba6-ab77-009c5c97b27c`. Final lifecycle restart healthy at 2026-10-08 14:31 EDT (API 18710 / UI 21400).

### Mobile bottom edge investigation — 2026-10-15

**REOPENED by physical screenshots at 11:45 EDT.** The operator's 1179×2556
screenshots (393×852 CSS pixels at 3×) contradict the previous fix claim.
The 49-step Chromium run below remains historical emulation evidence only.
Its invented 390×903 screen shape did not reproduce the phone and MUST NOT be
used to qualify the installed app. Root cause remains under investigation.

The normal header is 60px high (44px controls plus 16px vertical padding),
independently of the status inset. The photographed navigation begins around
743 CSS px, leaving about 109px to the physical bottom; this exceeds the
51px row plus the assumed 34px inset. Actual client inset and viewport readings
are needed to distinguish oversized env() from excluded native space.

Follow-up acceptance: collect automatic, bounded layout observations from the
actual installed client, including build identity, screen/layout/visual/fixed
geometry, raw/effective insets, nav/header dimensions and open overlay owner.
UI Health owns retention and readback; GCT supplies a same-origin facade.
Geometry observations explicitly do not contain OS pixels. A fabricated
standalone flag or an html2canvas rendering is not physical-device evidence.

Scoped W3 repair plus W2 evidence repair; no full scenario-readiness claim.
Prior-art search found the existing mobile regression oracle and percentage
height shell in docs/concepts/ARCHITECTURE.md. Source-ledger recall timed out;
other search providers returned related work. Existing GCT viewport/CSS edits
and ui-health measured-height rule were already dirty at investigation start.

Hypotheses and falsifiers:
1. Divergent inset owners: GCT publishes unused --gct-safe-bottom while BottomNav
   reads raw env() and library overlays resolve screen-bottom independently.
   Test geometry with nonzero insets and a viewport ending before the screen;
   disprove if all owners reserve the same effective inset in both states.
2. Canvas ownership: custom mobile dialogs bypass library drawer canvas rules.
   Test page background through menu -> Settings -> close and compare an actual
   FullPageDrawer; disprove if custom dialogs and library drawers paint equally.
3. Evidence never exercises the phone shape: mobile dimensions alone produce
   zero env() insets. Initial BAS capture a2ed1402-8212-45ba-940a-f27ab6a775c4
   confirms a zero-height status strip. Driver source includes emulation but
   running BAS dates to Oct 6; lifecycle reports a failed replacement UI build.
   Test governed replacement and observed env() values before accepting proof.

Initial screenshots: /tmp/gct-safe-area-before/a2ed1402-8212-45ba-940a-f27ab6a775c4.
These are zero-inset Chromium evidence, not the operator's physical phone state.

#### Findings, repair and qualification

Operator clarified: **"Installed Rigel app from Home Screen"**. The native
home-indicator strip can be outside the app's reported viewport. Screenshots
of the web document cannot show or certify that physical OS region.

Confirmed causes:
- GCT wrote unused --gct-safe-bottom while BottomNav used env() directly.
  In the simulated installed 390x844 viewport on a 390x903 screen, the shared
  detector correctly resolves the effective inset to zero. BottomNav 1.5.4
  now consumes that same library contract, rather than reserving another 34px.
- The custom menu, Settings and mobile dialogs bypassed the library's page
  canvas rule. Reused BottomSheet/FullPageDrawer for the menu, Settings, metrics,
  history filters, upstream information, discard/delete/stage confirmations,
  baseline creation and scenario picker. Removed private gesture/portal/scroll
  lock code and obsolete local safe-area classes. History/blame headers also
  reserved a second top inset inside TopSafeArea; removed that duplicate.
- BAS accepted its CDP inset override but discarded it across navigation when
  its owner detached. Retained one page-owned CDP session and reapplied the
  profile after completed navigation. Production-session initialization needed
  the override after setup as well. A simple browser-only test was insufficient;
  the production-session integration and an actual BAS execution caught that.
- BAS expands `${...}` in workflow expressions. The old mobile regression used
  JavaScript template literals for selectors and RGB conversion; interpolation
  corrupted those expressions (observed metaRGB was `rgb(, , )`). Replaced those
  literals with concatenation and retained every existing assertion.
- UI Health assumed one color for all four edges and used CSS inset counts as
  screenshot pixel counts. It now accepts a semantic bottom-owner color, scales
  sampling to the screenshot, retains raw versus effective inset measurements,
  and reports zero-inset mobile captures as `visual_safe_area_not_exercised`.

Qualification:
- BAS shadow execution **6f99457c-6cf7-4992-ab0e-381db5e66475**: **49 steps PASS**,
  covering Changes/Diff return, measured 59/34px insets, all five nav controls'
  bounds/descendants/hit tests, exactly one inset, menu and Settings canvas
  changes/restoration, and simulated installed app zero-inset navigation/footer.
- Screenshots, DOM and traces are retained by BAS under that execution. Use
  `browser-automation-studio --instance shadow executions screenshots <id> --json`
  and `executions timeline <id> --json`. Named screenshot nodes and observed
  profile values are retained in experience/fixtures/mobile-regression-oracle.json.
- UI Health live analyzer passed all **six** selected real screenshot states.
  Negative control with expected bottom red FAILED with
  `visual_safe_area_color_mismatch`, measured bottom **#020617**. Both requests
  used the same captured screenshot/DOM bytes; only the expectation changed.
- GCT focused UI: **63 tests PASS**, type-check/lint PASS. BAS context/navigation
  regressions: **47 tests PASS**, including real Chromium and production session
  creation. UI Health visual/runtime packages: **65 tests PASS**. RCL BottomNav
  unit/a11y tests: **4 PASS**, plus owned component contract report
  **ctr_16d50785fb2d68a6 PASS** for release **1.5.4**. Strict RCL package build
  selected verified artifact 5c062f2abe3a65a8e276cec4e840c766b8a6f06bae1208e243d48420f48bb90e.
  Proto owner verifier completed with exit 0; no generated files hand-edited.
- GCT and UI Health were rebuilt/restarted through lifecycle and are healthy.
  BAS shadow was rebuilt/restarted and is healthy. Live BAS intentionally still
  runs the existing bas-goal frozen serving tree; no engagement was promoted,
  abandoned or force-bypassed. Early live restarts therefore tested the frozen
  source, not this repair. The exact qualified target is BAS **shadow**.
- Scoped Test Genie **20261015-151502-3513bec9 FAIL** across unit/ui-health/
  workflow/experience. Relevant debt includes CLI trusted-base fixtures, unit
  policy/companion/coverage findings, UI governance debt, old API workflow JSON
  with unknown `requirements`, observer action classification, and unresolved
  experience bindings. This is not a full scenario certification. Earlier docs
  already record those debt families; no check was weakened to turn them green.
- The unrelated one-asset RCL gate fault on missing collection-page manifest is
  filed as **knw-1792077958624332549** through report-bug. The supported component
  contract runner passed. The attempted UI Health shadow start rejected the
  documented --variant-dependencies flag; this did not affect live analyzer proof.

Review passes:
1. Found secondary top-inset duplication and the scenario-picker canvas path;
   removed duplicate padding and migrated the picker to the shared drawer.
   Scoped keyboard reveal to its owned scroller. Added selection/search coverage.
2. Reviewed the resulting boundary for clipping, double padding, busy-operation
   dismissal, canvas restoration, provenance, and unnecessary code: no additional
   material findings. Confirmations retain guards during mutations.
3. Rechecked code/evidence after focused tests, six-state pixel analysis and the
   negative control: no additional material findings. Physical installed-iPhone
   confirmation remains unverified, as explicitly recorded above.

Reusable case remains the maintained BAS fixture. An Action creation preview
for workflow-health start-selected was structurally valid but unvalidated at its
owner's permission/governance boundary; no unvalidated Action was published.

- Work record: **cac62d1b-66b3-431d-a9d7-5eeab774f5a0**. Documented variant
  flag rejection filed as **knw-1792078526646646813**. Final review removed a
  peripheral, unqualified media-lightbox canvas override; the requested drawer
  paths use the shared library's tested paint ownership.


#### Physical client follow-up — 2026-10-15 12:06 EDT

Automatic UI Health intake received real installed-client observations after the
operator reopened Rigel. Observation **9f5d79f0da36073c97f4f9427936726d**:
393×852 screen, innerHeight/visualViewport/100dvh **793**, measured 100lvh **852**,
59px top inset, 34px raw bottom inset, effective bottom **0**, shell bottom **793**,
nav **742–793**, track **745–793**. Build `index-NsiwAUXo.js`. Thus the earlier
zero-inset workaround worked as written and still left 59px of drawable canvas
unused. The photographed nav height was 51px plus that 59px band, not duplicate
34px padding. The tentative partial-overlap hypothesis above was falsified;
no partial-gap arithmetic was shipped. Full CSS canvas measurement is the owner.

The named Commit/Push surfaces already adopted **ResponsiveDialog**. That
library presentation lacked the canvas rule in FullPageDrawer/BottomSheet;
Settings-only coverage missed it. Both consumers also overrode the panel color
with `!bg-slate-900`, which would disagree with a library-owned canvas. Removed
those overrides and repaired ResponsiveDialog's mobile canvas ownership.

The shared viewport now retains raw layout/visual measurements and exposes a
measured drawable frame only when standalone, top-level, black-translucent,
full-width geometry is corroborated by 100lvh matching the screen and the
status-height deficit. GCT sizes all roots and the shell to that same frame.
The common overlay hook fills it for every presentation; keyboard avoidance
still uses the established keyboard viewport. Library bottom clearance is again
reserved once inside the full frame. Web Console's projection also consumes
the optional frame, preserving fallback behavior for older host snapshots.

Published through draft ownership: useViewportEnvironment **1.1.1**,
useOverlaySurface **1.4.5**, ResponsiveDialog **1.3.2**. Intermediate overlay
release 1.4.4 failed portable declaration emission; it was superseded and
retired through VersionLifecycleService after owner eligibility preflight.
No released source was edited. Strict package build selected verified artifact
**0972fc40be09a85dd9d0bcf7af30c1923f5fbd2a9521b584b55a63f60c67fed7**.

The actual-device reports eliminate manual screenshots for layout diagnosis.
Native screenshot automation is a separate capability: device-control inventory
exposed no iPhone screen transport; scenario-to-ios target probing returned a
bridge inventory authentication failure. That failure does not establish that
no trusted macOS/iPhone route exists. OS pixels remain explicitly unverified
until a device transport supplies them; browser screenshots cannot substitute.


Final phone confirmation: **"Looks great! The top navbar could still use some
 tightening up perhaps, but everything else looks great"**. Automatic actual
client report **2162035af13965de10fdba14daf83e80** (16:20:54Z,
`index--YIPbwyE.js`) now measures innerHeight/dvh **852**, shell/nav bottom **852**,
nav top **767**, one **34px** bottom inset, and all five control hit tests **true**.
Push report **1bae2b98771fe2b47b56528308582bad** measures panel bottom **852** and
panel/body both **rgb(23,32,51)**; nav hit tests are correctly obstructed by the
modal. On close the canvas restores to **rgb(2,6,23)** and nav hits pass again.
The remaining top toolbar is **45px**, below a single measured **59px** status
inset. Tightened its horizontal gutters/gaps while preserving 44px controls.

BAS shadow replay **a89d764a-f725-4e3f-8436-2dbf9c2bb84a** completed all **50**
steps using a 393×852 browser and the actual phone's shortened-report shape.
The earlier failed follow-up replay d2af7167 used the fixture's old 390×844
settings despite requested parameters; corrected the fixture-owned settings.
This remains Chromium evidence, not native OS pixels.

Validation: focused GCT UI **25 PASS** (and final changed-client subset **19
PASS**), type-check/lint PASS; shared frame/overlay/canvas focused **6 PASS**;
Web Console viewport projection **7 PASS**. UI Health visual/runtime/schema/
observation packages and all CLI packages PASS. Negative regression proves
`chrome.requireNativeScreen` rejects emulation. Client intake now retains
receiver-computed findings for unused canvas, unreachable nav controls,
oversized declared headers and overlay/canvas style disagreement.

Broad checks remain separate: GCT Test Genie **20261015-161500-da4eda78 FAIL**
(unit/ui-health/workflow debt); UI Health unit **20261015-161810-262b4407 FAIL**
(parser lookup under unrelated home Git repository plus existing UI provider
policy). Corrected parser tooling fallback after the suite exposed that host
fixture path. RCL story contract **ctr_67148ab6eb5d2f3d FAIL** at BAS screenshot
capture across variants; source/closure/story-contract stages passed. This
report is not represented as passing browser qualification. The actual GCT
Push drawer rendering is independently confirmed by its phone report and the
operator. No full scenario certification is claimed.


Final coherence review resolved an invalid dependency pin in the RCL preview: ResponsiveDialog
1.3.2's immutable lock observed overlay 1.4.4, which had been superseded/retired.
A fresh draft retained that old pin until the governed catalog lock generator
ran. Published **ResponsiveDialog 1.3.3** with overlay **1.4.5**, retired the
unusable intermediate 1.3.2 through the owner, and confirmed preview HTTP **200**.
The selected strict runtime artifact is now
**e4c8ae2954411c68a917e98da5270bf5f571d3ced99c66ebf8f0524838dd2f8f**.
The retired releases were never hand-edited. Final owner browser contract
**ctr_bc3043135ddb973c FAIL** still reports screenshot-capture failures for
several stories and readiness timeouts for others. Source/closure/contract
stages pass. An independent full-viewport capture of the published 1.3.3
sheet, **49d20eb9-5db7-45b8-984b-5304a8706e45**, visibly renders the dialog
without console errors. That capture does not replace the authoritative
contract. Cause remains unestablished; filed through report-bug as
**knw-1792082382843370162**. Browser-contract qualification remains open.

Parser regression coverage now passes every selected shell-ownership case and
the validation handlers. The remaining PWA/default-kit fixture failures are
filed as **knw-1792081948919897572**. Web Console's approved local dependency was
refreshed through Scenario Dependency Analyzer without manifest changes; its
frameHeight freshness errors are gone. Remaining machine/desktop test-fixture
type errors are filed as **knw-1792081948624493753** through report-bug. The seven viewport
projection tests pass; no Web Console runtime restart was required.

Work record: **bcaf815a-11a4-4af9-8dd7-61fd0ccc5227**. Final scoped diff
whitespace check passed. Runtime healthy after the coherent library rebuild.


## Large-change workspace responsiveness — 2026-10-15

- Authority: operator requests investigation, Git-noise cleanup, significant UI
  performance improvement and related UI code-quality repair. Shape: bounded
  convergence task; no Plan Manager or separate Swarm goal required.
- Rung: W3 scoped implementation. Prior art:
  `../perf/2026-09-07-ux-audit.md` measured flat-list virtualization benefits;
  current grouped mode still uses eager FileSection maps. Search-hub recall
  found related work; source-ledger recall timed out and agent/swarm ranking
  was degraded, so recall completeness is unknown.
- Baseline: `git status --porcelain=v1 -uall` reports about 10,804 paths;
  7,204 untracked Secrets Manager desktop paths (7,049 copied resources),
  1,851 untracked delivery-operations paths and 424 external-delivery paths.
  These counts include legitimate source and design documents.
- Expected design: one shared measured virtual list for flat and grouped
  Changes, including bands, group headers, category headers and file rows.
  Preserve both staged and unstaged appearances of partially staged files,
  collapse persistence, filters, all file/group actions, mobile selection and
  reveal/scroll behavior. Keep scrolling state below the FileList model.
  Remove the unreachable legacy flat JSX and duplicate category rendering.
- Hypotheses: (1) expanded grouped DOM grows with total changed files; test with
  real virtualizer and a 10,000-file fixture. (2) group classification drops
  partially staged paths because a single Map category overwrites the first;
  test both action routes. (3) repeated parent/query and push-safety context
  updates amplify work; inspect consumers and measure the governed journey.
- Git hygiene: ignore only reproducible desktop bundle copies and generated
  delivery media/evidence, retaining source, design/operations Markdown and
  scripts. Preserve files in place so live consumers and references keep working.
- Validation: focused regression tests, UI type/lint checks, scoped Test Genie
  unit/lint/performance phases and before/after performance-health capture.
  Record failures and unavailable evidence without treating them as passes.
- Harness handoff: Work until this verified end state is true: the design above
  holds under large-change regressions and the governed performance journey is
  measured or explicitly unavailable. Boundary: git-control-tower UI/docs/BAS,
  existing desktop/docs ignore rules. Extend with a recorded reason for related
  owner fixes. Keep going through friction; step back when progress stalls.
  Blocked means a decision, credential, or approval you lack. Checkpoint here on
  interruption; report changed, verified, remaining and unverified. Before
  handoff, run two fresh reviews for correctness, edge cases, maintainability
  and visual behavior; resolve material findings and retain evidence here.

### Scope extension: grouping polling cost

The grouped-list RPC calls full `GetRepoStatus` every five seconds although it
only consumes changed paths. This repeats binary inspection, diff line counts,
untracked content reads and author resolution on the UI polling path. Extend the
repair boundary to `api/repo_diff_connect.go` and its focused grouping regression:
reuse the existing fresh porcelain-only snapshot and preserve group semantics.
This is the same scenario/behavior and does not change the mutation boundary.


### Implementation and review checkpoint

- Shared virtualization now covers grouped headers/bands and all expanded
  category/file rows. Removed the eager FileSection implementation, its orphan
  props, and unreachable legacy flat JSX (over 500 net lines removed).
- Stable path/category keys preserve measurement identity across inserts and
  collapse. Stable virtualizer callbacks retain its measurement cache on scroll.
  The local list resolves its ancestor on first mount before the ancestor ref
  attaches; real-virtualizer tests caught this previously masked layout edge.
- Both categories of partially staged files are preserved. Selection fallback
  works without a caller-supplied key Set. Navigation opens collapsed target
  groups/categories before scrolling and completion; deferred scroll restoration
  cancels both frames on unmount.
- App file-list callbacks now depend on stable mutation functions. FileList is
  memoized. Push-safety context values remain stable during fresh clock ticks;
  staged badges use one shared path index instead of scanning the report per row.
- Scoped backend regression first failed on DiffNumstat/ConfigGet work. Group
  polling now reads fresh porcelain paths, sorts categories as before, deduplicates
  partially staged membership and propagates Git failures. Six focused Go tests
  pass; proto owner `make verify-committed-gen` passed (artifact selected by
  lifecycle: e60d8071bf7dab60f60255031e8c572de80fea23cd851996a8ecc33111fb389d).
- Read-only live benchmark (three iterations, after ignore cleanup): full
  presentation status 871.6 ms mean; fresh path snapshot 459.2 ms mean (47% less
  for this component). This is not an end-to-end action or browser latency claim.
- Initial regression evidence: grouped partially staged rendering lost one copy;
  eager 10,000-file grouped mount exhausted a 4 GiB Vitest worker. After repair,
  actual TanStack range logic (only jsdom geometry supplied) keeps fewer than 60
  mounted file rows at 10,000 changes and fewer than 30 headers at 1,000 groups.
  Distant-row selection, collapse/reopen and selection restoration pass.
- Full UI suite: 64 files / 525 tests pass. Focused navigation/safety tests,
  TypeScript and touched-file ESLint pass. Later stable-callback work receives a
  final focused rerun; broad Test Genie unit/performance run is server-owned as
  `20261015-192354-8a40dcef`. The current CLI has no lint phase; ESLint is direct.
- Review pass 1 found the first-mount ancestor-ref gap, index-based measurement
  cache invalidation and collapsed navigation; all repaired with focused guards.
  Review pass 2 checks action closure freshness, staged/unstaged preservation,
  generated/source ignore boundaries and bounded scroll work. No remaining
  material defect found in those reviewed paths. Final browser/gate receipts follow.


### Final evidence — 2026-10-15

- After deferring settings/review/proposal modules, production entry JavaScript
  is 1,156,444 bytes (315,644 gzip), down 18.8% from 1,424,087 bytes. Settings
  retention regression proves drafts survive close/reopen after first lazy load.
- Final populated grouped trace: BAS
  `9f19f7c8-a620-4406-a3a6-6b1f32a5b98f/fd062d5e-a51c-4d2a-81e3-3ed56c0f7503`.
  FileList 2.5 ms average / 11.3 ms max; App 4.1 / 26.1 ms;
  browser Layout 23.5 ms total / 5.8 ms max; scroll events 1.0 / 1.7 ms.
  No original-versus-final grouped percentage claim: the initial default trace
  captured only the shell before status arrived. The default flow now waits for
  actual rows. Frame-duration/FPS findings remain unreliable and are reported
  to Scenario QA as `knw-1792092650729110423`.
- Populated desktop BAS capture: `a5cf22cd-7bf1-42b6-b099-ebe9ec240791`;
  populated mobile capture: `23d083ef-5325-49f8-8c95-8e164e43dfbe`. Both inspected
  visually; file rows fit their owned scroller, and mobile navigation stays
  pinned. These are Chromium observations, not physical-device qualification.
  A first screenshot attempt coincided with lifecycle restart and failed
  navigation; a later healthy-runtime capture succeeded without a code workaround.
- Final full UI run: 65 files / 526 tests pass. A subsequent filtered-run-dot
  regression plus the affected large-list/lazy-settings tests pass (29 tests).
  Six Go grouping regressions also pass under `-race`; touched-file lint,
  TypeScript and scoped `git diff --check` pass.
- Review follow-up found two further hot-path/edge issues: group action arrays
  were rebuilt when a visible header rerendered, and precomputed run dots could
  include paths excluded by the active filter. Group summaries are now computed
  with the model and respect its filtered paths; a new regression covers the dots.
- Fresh closing review A: checked staged/unstaged actions, all category
  discard/ignore routes, group confirmation closures, filter summaries and
  persisted navigation; no material issue found.
- Fresh closing review B: checked stable measurement callbacks, offscreen
  reachability, mount/restore cleanup, lazy form retention and source-vs-output
  ignore examples; no material issue found. Neither review claims an independent
  acceptance verdict or full scenario certification.
- Git hygiene examples: generated bundle resource/media/render paths are ignored;
  native-host source, Electron source, delivery START-HERE/verifier and authored
  prototype HTML remain visible. No file relocation, shared-index mutation or
  history rewrite was needed. Already tracked generated payloads remain tracked.
- Wider unit run `20261015-192354-8a40dcef` remains failed on existing UI policy
  projection, companion helper and CLI execution debt. CLI finding filed as
  `knw-1792092503178001899`; no CLI changes were made here. The broad unit gate
  is advisory for this repair and is not represented as passing.

- Performance-only rerun `20261015-192848-a0c426f6` remains FAIL on Lighthouse
  0.66 < 0.75 (previous 0.64). No budget or score threshold was weakened.
  Existing initial-load performance debt remains measurable; the grouped-list
  interaction, DOM bounds, bundle reduction and fresh-path read improvements
  are separately evidenced above. No FPS claim is made from the analyzer.
- The runtime is rebuilt/restarted through the lifecycle after final source
  edits. No real staging, discard, commit, push or proposal mutation was used
  for verification; action semantics are covered in disposable/fake fixtures.

- Final unchanged-code UI receipt: all 65 files / 527 tests pass, including the
  filtered-run-dot regression. Lifecycle restart reported healthy at
  2026-10-15 15:31:32 America/New_York; API 18710, UI 21400. The final scoped
  whitespace check passes. Closing reviews were rechecked against this final
  source with no additional material findings.

### Operator follow-up — grouped review drill-in and persistent diff actions (2026-11-03)

- Trigger: operator reported that very large groups such as project-level docs
  are difficult to review, mobile file actions disappear from reach, staging
  exits the detail view, and list refreshes can interrupt scrolling.
- W3 repair: added a separate group-browse affordance, hierarchical folder
  drill-in, scoped folder/group staging, breadcrumbs, an empty filtered state,
  and restoration of the overview scroll position. Deferred virtual-list block
  updates keep non-urgent refresh projection work behind active interaction.
  Mobile stage/unstage leaves the selected diff open; the diff panel now uses a
  bounded flex scroller with its action footer anchored below it and above app
  navigation. Desktop keeps the existing side-by-side panels and gets the same
  group/folder hierarchy.
- Mockup and interaction record: `docs/mockups/change-review-drill-in.html` and
  the Change review drill-in section in `docs/concepts/ARCHITECTURE.md`.
- Regressions cover group/folder navigation, scoped stage path selection,
  filter-empty behavior, overview scroll restoration, and the anchored mobile
  footer. Full UI suite: 69 files / 665 tests pass. `pnpm lint`,
  `pnpm type-check`, `pnpm build`, `pnpm selector:check`, and scoped
  `git diff --check -- scenarios/git-control-tower` pass. The build reports
  existing stale Browserslist data and large-chunk advisories.
- Test Genie `unit` intent was accepted as receipt
  `625c99ed-9026-4265-9c41-81d0025b55c0` in queued state, but the printed wait
  and get commands both returned `not_found`; no owner terminal receipt was
  available. Direct Test Genie CLI initialization also panicked on the unrelated
  hidden descriptor `scenarios/.browser-automation-studio-e7-offline` naming
  `browser-automation-studio`. Local UI results are retained; Test Genie status
  remains unknown and is not claimed as passing. Catalog panic filed with
  Scenario QA as `knw-1793754405769719578`.

### Operator follow-up — staging tracked paths beneath a symlink (2026-11-11)

- Rung: W3. The supplied Git error names a tracked path below
  `.vrooli/work/delivery/browser-automation-studio-delivery`, which is a
  symlink to the design-to-implementation corpus repository. Git rejects
  `git add` on a nested path because it cannot traverse that symbolic link.
- Repair: when this specific error occurs, Git Control Tower retries requested
  paths individually and removes only the selected nested path from the index
  with `git update-index --force-remove`. It does not read the symlink target.
- Validation: Go formatting and scoped `git diff --check` pass. The scenario
  was restarted through the lifecycle and reported healthy. Tests and a real
  staging mutation were not run in this repair turn.

### Operator follow-up — direct deep drafts and queued staging (2026-11-12)

- Rung: W3 under `OT-P1-002`. The operator wants a deep staged-message
  investigation selectable before a quick draft finishes, plus ordered future
  commit selections while the current immutable draft remains active. The
  contract and design now state these outcomes.
- UI queue: guarded stage requests can be queued per repository without changing
  the current index. The queue is visible and editable; after a successful
  commit, only its next selection is staged for review. A direct stage override
  remains available. Browser storage and desktop/mobile dialog behavior have
  focused mocked tests.
- Direct deep API support now starts a format-4 evidence job from the exact
  collection, binds mode and job identity into persisted input, and accepts
  complete-scope claims only with inventory receipts. The Agent Manager
  workflow distinguishes initial deep from continuation, and the skill now
  handles both without assuming a previous draft.
- Evidence: mock-backed API/domain selectors pass (3 staged-message and 3 API
  tests); the focused UI set passes 94 tests; TypeScript, scoped ESLint,
  production Vite build, JSON parsing, Go formatting and scoped whitespace
  checks pass. Proto regeneration and its committed-artifact verifier pass.
  Scenario setup refreshed the generated package. No staging, commit, push or
  real repository index mutation was used.
- The comprehensive Test Genie unit gate was not run because the staged-message
  package also contains Git-fixture tests and the operator required mock-only
  validation. Requirements validation still reports pre-existing unearned
  proposal requirement statuses (`GCT-PROPOSAL-CAPTURE` and
  `GCT-PROPOSAL-WORKSPACE`) and no fresh requirements-sync snapshot. Agent
  Manager declaration planning returned 401 (`verified operator required`),
  so runtime declaration reconciliation was not verified in this session.

### Operator follow-up — server-owned suggestion queue and commit recovery (2026-11-12)

- The earlier follow-up records above describe the initial browser-owned queue
  and are superseded here. The ordered queue now lives in durable scenario
  storage. Job admission and queue insertion/replacement are transactional;
  queue updates use a repository revision, and active file paths have one
  server-enforced owner across browser tabs and other clients.
- The queue has named states for queued, staged, failed, stale and
  commit-pending. Staging state follows the current index in both directions.
  Before committing the staged queue head, the UI reserves it as
  commit-pending; successful commits retire that exact entry, confirmed
  failures restore it, and an interrupted outcome requires an explicit user
  choice before later selections can advance. Retirement retries against fresh
  revisions so an unrelated concurrent append cannot strand the queue.
- Worktree reads are bounded while reading through a checked regular-file
  handle. The snapshot remains tied to the exact selected index-to-worktree
  bytes; changed content is reported stale and cannot be staged under an old
  suggestion.
- Focused UI tests pass for quick/deep queue choice, job status, interrupted
  commit recovery choices and preserving human-authored text. Focused API and
  queue-store tests cover immutable capture, bounded reads, request-key replay,
  duplicate path rejection, state transitions, commit settlement and queue
  ordering. Scenario setup refreshed the local generated proto dependency
  through its owner lifecycle. The final Test Genie unit run
  `20261112-092953-6a7aa11c` passed after the queue-conflict pause and retry
  changes; the unit scorecard still reports two existing
  `MISSING_INJECTABLE_SEAM` warnings and low-coverage advisories.
- No real repository index mutation, commit, push or discard was used for
  verification. Queue tombstones remain durable to preserve request-key replay;
  a finite idempotency-retention horizon is still undefined.


### 2026-11-21 — Test Genie docs and unit batch disposition

- Docs errors from Test Genie run `20261121-132033-6660342d` were corrected in
  canonical GCT docs and CLI manifest. Docs run `20261121-135007-f735c583`
  passes with no blocking errors; the original eight broken command examples
  are valid. Four separate partial-validation warnings remain for global
  `vrooli scenario start/port/restart/stop` because the global argument schemas
  are unavailable; route those to the Vrooli CLI metadata owner.
- GCT API and CLI `GOWORK=off go test ./...` pass after proposal/lifecycle/legacy
  admission fixtures were aligned with current owner contracts and the new typed
  metrics command was added to CLI primitive evidence. The focused tracked-binary
  UI tests pass 6/6.
- Test Genie unit run `20261121-135941-8aa81463` still reports two errors, both
  shared UI boundaries: eight suites cannot collect because the active shared
  `components/ui/card` deletion is unresolved, and type-check also finds the
  React Component Library Vite 6.4.6 / GCT Vite 5.4.21 plugin mismatch. The
  other 70 UI suites pass (560/560 assertions); preserve the deletion and route
  imports to GCT UI ownership and Vite compatibility to the package owner.
  Evidence and hashes are in the PT2 GCT batch checkpoint. No PROBLEMS issue
  bullet or source pointer was closed by this test disposition.
## Work ladder — W2 evidence freshness (2026-12-07)

- W0 comparison: the operator brief is represented in `PRD.md`, including
  immutable queued selections, bounded advisory work, measured latency and
  freshness, host-neutral collaboration, safe validation admission, and a
  dependency-closure scenario mirror that writes to a configured destination
  only after explicit human confirmation. The mirror target remains scenario
  scope until its source owner supplies a resource-closure contract.
- W1 gate: `business-health validate scenario git-control-tower` returned
  `PASSED`; the PRD, registry, and intent-linkage capabilities are clean. The
  response includes one warning: `business_evidence_stale`, because the
  requirements snapshot (2026-12-01 23:13:37 UTC) predates the latest suite run
  (2026-12-02 07:02:33 UTC). The installed CLI first failed its stale refresh
  because its lock is outside the writable boundary. The source-built CLI
  reached the owner API after a narrowly reviewed local-call escalation; no
  Git operation was run.
- W2 remains open. The API safety gate admits a scoped `unit` phase only:
  direct process launch sites are checked against an exact allowlist, Git
  implementation imports and live adapters are rejected, and UI test files are
  scanned for process and Git libraries. The gate is now configured at Test
  Genie's unit delegation boundary, so direct unit requests and `make
  test-unit` share the same preflight. The full Test Genie plan and business,
  docs, performance, or runtime phases remain unaudited.
- Safe evidence: focused proposal and queue tests pass; the queue retirement
  regression covers revision-conflict retry, preserving a concurrent tail, and
  advancing to the next independent group. `make test-unit` passed as Test Genie
  run `20261208-002935-d0c38742` (unit only; L2 Complete). Its scorecard reports
  72 LOW_COVERAGE warnings and one informational coverage-floor finding. UI
  coverage measured lines/statements 70.07%, functions 64.76%, branches 73.25%;
  Unit Health raised the committed lines/statements floor to 70% after the pass.
- Queue-hook coverage rose from 0% after adding focused behavioral coverage;
  the retirement regression was added before the final unit run. The remaining
  per-file coverage warnings are real debt. L2 Complete is the Unit Health
  result for the configured gate, not a claim that every file meets the 85%
  policy target.
- Fresh requirements evidence and comprehensive scenario readiness remain
  outstanding. The prior requirements snapshot is stale; the failed full
  Test Genie attempt was aborted before its unit/business phases and is not
  evidence. Do not treat the scoped unit pass as a comprehensive run. Continue
  closing unsafe test paths and refresh requirements/business evidence through
  an admitted workflow before claiming W2 complete.
- Unit Health plan validation `uh-20261208-004527-1ff8e00aab0ce6d83d452fac00b785fe`
  passed surface/workspace discovery with zero findings. Its evidence stages
  remain `executed:not_requested` and `reviewed:not_supplied`, and its
  traceability inventory includes stale registrations; it does not refresh the
  requirements snapshot or close W2.

## Operator follow-up — queue work-ahead is not functional (2026-12-08)

- At 7:35pm the operator reported that the queue still forced a serial
  stage → AI suggestion → commit loop, so it did not reduce waiting or enable
  work on the next selection.
- Cause: a staged head with an associated suggestion job did not dispatch the next
  independent queued selection. The dispatcher returned the head and queue
  creation only advanced after a successful commit. This contradicted the
  commit model's pipelining goal.
- Repair: queue scheduling now selects the next queued/failed tail when the
  head is staged with an associated job, and queueing that new group dispatches its
  staging automatically. The immutable head path manifest still owns the
  current commit; queue ownership and complete-snapshot validation protect the
  staged tail.
- Evidence: regression test `stages a new independent group while the staged
  head owns a suggestion job` passes with a fake stage batcher, as do
  the queue admission tests (4/4). Test Genie unit run
  `20261208-004009-7c7dd4cc` passed, L2 Complete, with 72 LOW_COVERAGE warnings.
  Queue-hook line coverage is 39.36% (up from 30.23% before this regression);
  overall UI coverage is 70.08% lines/statements, 64.80% functions, 73.31%
  branches.
  The source admission gate and TypeScript check pass. No real Git operation
  was run.
- This closes the identified dispatch gap in source and mocked validation.
  It does not establish an end-to-end user experience, provider concurrency,
  production latency improvement, or crash recovery. Continue validating queue
  operation and commit isolation against the complete state-machine contract.
- Follow-up source audit found three durable-state failures behind the same
  serial experience: starting/retrying a suggestion reset an already staged row
  to queued; the queue API rejected staging-state updates for every tail entry;
  and an independent enqueue between a selection read and suggestion admission
  caused a repository-wide revision conflict to fail the start.
- Repairs preserve staged state when attaching/retrying advisory work, allow
  revision/head-checked tail state updates while reserving `commit_pending` for
  the head, and rebase a suggestion start over bounded unrelated queue changes
  only when its immutable selection and prior job owner remain unchanged. The
  regression starts a distinct tail suggestion during head admission; changed
  target ownership still conflicts.
- Evidence: `make safety-admission` passed. The fake-reader service regression
  reproduced the concurrent enqueue conflict before the rebase and passed after
  it with both independent suggestion jobs attached; focused queue-store and
  service tests passed. No real Git operation ran. The current business-health CLI
  attempt could not run because stale-CLI refresh tried to create a lock under
  the read-only runtime state directory. This does not change the prior result,
  but fresh W1/W2 evidence after the latest PRD updates remains open.
- A later lifecycle audit found the stage guard used a narrower job-state list
  than the suggestion UI. `dispatching` and `awaiting_input` were displayed as
  active but did not retain the staged-selection hold; `awaiting_provider` kept
  a retryable saved job but also bypassed the hold. A stage request in these
  states could silently invalidate the current suggestion instead of offering
  the queue path. One shared lifecycle classifier now drives the active UI and
  stage guard; unknown states preserve selection conservatively, and provider-
  waiting/unknown states have accurate dialog copy. Regression coverage failed
  for the known mismatches before repair, then passed at the `requestStage`
  boundary and modal. No Git executable or repository mutation was used.
- Current gates after the registry correction: `vrooli scenario requirements
  validate git-control-tower` and the Test Genie business phase both pass; the
  latter reports one advisory `business_evidence_stale` warning because the
  requirements snapshot predates the latest comprehensive suite. No full suite
  was run because its tests have not been re-audited against the no-real-Git
  constraint.

## Work ladder — queue contract and direct unit runtime (2026-12-08)

- W0 is represented in PRD target `OT-P1-002`: freeze each queued selection,
  stage disjoint tails while suggestion or private-index checks run, serialize
  index writes, and keep commits bound to the head's exact paths.
- W1's current source contract in
  `requirements/10-ai-assisted-commit-messages/module.json` now includes
  independent suggestion jobs and tail staging while the active selection is
  analyzed, consistent with the PRD. Its clause about staging the next unchanged
  selection after a successful commit describes the subsequent head transition;
  it does not require all work-ahead staging to wait for commit. Earlier notes
  claiming that W1 still contradicted the PRD are stale and should not guide
  implementation. A fresh owner validation after the latest source edit remains
  useful, but must not be used to explain the operator's runtime failure.
- W2 evidence remains partial. Focused queue UI tests (135), the GCT safety gate,
  and fake-backed staged-message/reviewjobs packages passed without Git. Direct
  Test Genie run `20261208-032629-485eff70` failed before tests because Unit
  Health ownership readiness timed out after two minutes; it reported zero
  passed and zero failed tests. The timeout overlapped Personal Planner run
  `20261208-032131-f26a4ffc`, whose Unit Health phase lasted 234 seconds and
  released its provider about two seconds after GCT's wait expired. This is
  provider contention at the configured bound; the provider itself was healthy.
  No full GCT scenario suite was run.
- Next: restore Business Health owner identity, reconcile W1, then re-run the
  W1 gate before treating implementation and evidence as current. Separately
  diagnose why healthy Unit Health does not become available to Test Genie.

## Source-target closure audit correction (2026-12-08)

The scenario-only source-mirror limitation recorded in earlier planning is
stale. Scenario Dependency Analyzer's `ResolveTargets` and source-ramp's
`AnalyzeClosure`/`AssembleExport` support typed `scenario` and `resource` roots.
SDA includes scenario-declared dependencies and transitive resource source
trees, rejects unknown/unsafe targets and missing/cyclic dependencies, and
calculates a deterministic closure digest. GCT preserves target kind and ID
through distribution mapping, mirror plans, approval identity, and operation
receipts. PRD, requirement, and integration documentation now reflect this. The
requirement remains planned until its owner validation workflow updates
standing from fresh evidence.

## Follow-up validation and remaining closure (2026-12-08)

The earlier W1 note about `GCT-P1-010` contradicting the PRD is now stale: the
requirement describes staging disjoint tails during suggestions/private-index
checks, serialized index writes, exact-head commit binding, and staging the next
selection after commit. Both `vrooli scenario requirements validate
git-control-tower` and `business-health validate scenario git-control-tower`
pass, with the known `business_evidence_stale` warning. This does not prove the
operator-visible queue pipeline or measured wait reduction; the live workflow,
restart recovery, and provider-capacity observations remain open.

Mirror validation also confirms typed resource distributions work through
source-ramp/SDA and the GCT human-confirmed mirror path. The same owner audit
found that `ResolveTargets` does not currently report first-party shared
package/local-module imports, despite source-ramp naming incomplete local-module
closure as a risk. The GCT mirror target now explicitly requires complete
first-party closure, so this owner-side capability and evidence remain open
before claiming that a copied project contains all relevant dependency code.

## Follow-up correction — supported build-source closure and queue parallelism (2026-12-08)

The local module closure statement above is stale for supported Go and
JavaScript build inputs. SDA now reuses lifecycle shared-source resolution to
include Go module import roots and JavaScript `file:` dependencies, governed
package requirements, and literal config references. Resource roots infer Go
and Node build components. Unresolved or unsupported builds block assembly and
surface obligations. SDA closure, source-ramp handler/domain, lifecycle, and
fake-backed GCT mirror tests passed; module discovery is read-only. Rust,
Python, and other build-source models and clean standalone builds across
representative targets remain open.

The queue now exposes explicit bulk Quick/Deep starts for eligible follow-up
groups, submits them concurrently, and leaves the active commit head with the
composer. Host-visible API/UI health checks confirm the GCT runtime is healthy
and serving the rebuilt identity; sandbox PID status is incomplete. No real
operator journey, provider overlap, or throughput measurement was exercised.
The production queue does expose bulk suggestion actions; source evidence alone
does not explain why the operator still experiences a serial stage → suggestion
→ commit loop. The exact failing transition remains to be identified, and the
operator's report stays open.

A new fake-backed operator-path regression now composes the production stage
modal, queue hook, and queued-group control. It exercises a stage request during
an active suggestion, explicit queue handoff, automatic tail staging, exact
head-only commit targeting with the tail also staged, and bulk Quick admission
for the tail while the head job remains `dispatching`. All 20 queue-hook tests,
`make safety-admission`, UI type-check, and scoped ESLint pass without Git.
Host-visible API and UI health endpoints also serve the rebuilt identity;
the sandbox process view was incomplete. These checks still do not cover the
operator's exact live action sequence, real provider admission/capacity, or
production latency. Do not close the report based on this evidence.

## Queue telemetry and remaining verification debt (2026-12-08)

The metrics API now exposes queue-capture-to-current-attached-job latency with
sample counts, unknown linked jobs, capped standing, and p50/p95/p99 subject to
the existing thresholds. It measures durable job creation, not provider start
or inference; a retry replaces the linked job, so the value is not first-start
latency. The metric derives from existing durable timestamps and adds no schema
migration. Full `reviewjobs` and `stagedmessages` tests plus focused API mapping
tests pass.

`make -C packages/proto verify-committed-gen` still reports five stale
`research-desk` generated artifacts after GCT generation and an owner-scoped
repair of five earlier `system-monitor` artifacts. The GCT contract itself was
published through the proto owner; the global verifier has no scoped mode.
Storage Manager validation also reports 84 existing findings, including direct
filesystem writers/mode proof, captured `*sql.DB` handles, and a missing main
SQLite `storage.entries` declaration. This queue telemetry change adds no
storage schema; those architecture findings need a separate owner-led review.

## Work-ahead discoverability and runtime acceptance (2026-12-08)

While an AI suggestion is active, its primary dialog action now reads
“Hide progress and keep working.” The dialog explains that the suggestion stays
bound to its current file selection and that later files can be queued, staged,
and given their own suggestions while it runs. All 101
`CommitMessageComposer.test.tsx` tests pass; the production UI build succeeds,
and a host-visible read-only bundle request confirms the updated text is being
served. No live queue action was triggered. This helps operators find the
work-ahead path, but does not validate provider overlap, queue transitions in a
browser, or the reported end-to-end workflow. The runtime acceptance issue
remains open.

The active-suggestion staging dialog also had an action hierarchy that favored
the serial path: “Stage” was primary while “Queue next group,” which preserves
the active draft and starts background staging, was secondary on both desktop
and mobile. Queueing is now primary when a suggestion owns the current staged
selection; direct staging remains available as a secondary action. The focused
dialog suite (7 tests), scoped ESLint, and UI type-check pass; the production
bundle is live and contains the new action markers. This is a concrete UX cause
for an easy-to-miss handoff, but the report cannot be closed until the operator
journey, real provider overlap, and throughput are observed.

To remove the remaining handoff click, the active-suggestion modal now offers
an explicit “Queue + start Quick” action. It captures the next immutable group,
refreshes the durable queue, then starts only the matching `INDEX_TO_WORKTREE`
selection with its stored ID and digest. Queue-only remains available for
operators who do not want to start AI work, and a failed or ambiguous save
cannot launch a suggestion. The modal and queue-hook suites pass (30 tests),
scoped ESLint and UI type-check pass, and the running UI serves the rebuilt
bundle. Fakes prove the handoff and serialized staging logic; real provider
overlap, browser behavior, and measured throughput remain unverified.

## Queue report reconfirmed; runtime/source parity unresolved (2026-12-08)

The operator again reports that work still reduces to one stage → AI suggestion
→ commit cycle at a time and does not provide the intended throughput. Source
tracing confirms independent queued suggestions are submitted concurrently by
the UI, each admission creates a durable job for its own immutable selection,
and Agent Manager is configured with multi-run capacity and workflow nudge
workers. Stage writes remain serialized around the shared Git index, and commit
admission remains bound to the exact queue head. These contracts do not prove
that the live flow reaches them.

The current API artifact predates source edits: its on-disk executable was
modified at 05:10 local, the scenario started at 05:11, and queue/metrics source
files were modified after 06:00. The running API response also lacks fields
now present in source. Therefore the queue repairs made after startup are not
active in the current API process. The active repository queue was empty during
read-only inspection, so there was no failing transition to capture.

A current candidate was built without VCS stamping at
`/tmp/gct-api-queue-candidate` (SHA-256
`29b998926430a534297755565508a73d19fd85d48ef13ed67034fa1f7b5dfd1b`); the
existing on-disk API artifact hash is
`7dface5d47490e990d206462f7cbf9dc9a1c040c450a4baddb71b7715439b562`. The UI
candidate is `/tmp/gct-ui-queue-candidate-20261208` with bundle
`workspace-do6BklQ5.js`. Queue store tests, three focused backend admission/
concurrency tests, and 41 queue UI tests pass; no Git process was invoked.
The production UI build completed with existing chunk-size and mixed dynamic
import warnings.

The supported `make restart` first stopped at the sandbox's read-only CLI
install lock. Auto-review rejected the escalated retry because restarting the
shared live scenario could interrupt operator work and no explicit restart
approval had been given. No restart, queue action, or repository mutation was
performed. Runtime parity and the first blocking transition remain
unverified; do not claim queue throughput is repaired until they are
established.

## Latest lock-contention and runtime evidence (2026-12-08)

The queue regression now holds the per-repository Web Lock as another tab,
performs Queue + start Quick, verifies the exact `INDEX_TO_WORKTREE` tail and
its durable suggestion identity, releases the lock, and observes that the
dispatcher finalizes the tail and submits that exact path list to the stage
batcher. The focused UI queue and stage-state suites pass (35 tests). This
closes a missing source-level case; it does not establish real browser behavior
or provider overlap. No test runs a real Git operation.

The manager reports healthy API/UI build identity
`sha256:af2a5e56d939ca3fe21ae634d615d43ec1a13c15863c9fd3d4dd860dbc2abdf5`,
processes started at 05:11 local, and listening port bindings. However, the
queue lifecycle source changed at 06:13 local, the on-disk API executable was
replaced at 07:44, and staged-message metrics source changed at 08:42. The API
process therefore started before the queue lifecycle change and before the
current API executable existed. Direct loopback requests to both declared
ports return connection refused from this workspace, and its process list
cannot see the managed PIDs; the loaded service behavior cannot be independently
queried here. The supported scenario freshness command cannot resolve Go inputs
because cache coordination and work directories are read-only; screenshot
capture fails because `gnome-screenshot` is absent. This is renewed, concrete
runtime/source drift evidence; the currently served UI bundle is not verified.
Follow-up: the operator's brief explicitly prioritized GCT work. `make restart`
first failed on the read-only CLI install lock; the same supported restart was
then run with host access. Its provider fence passed, stale API/UI artifacts
were rebuilt, the previous processes stopped, and the replacement passed its
health and runtime-identity checks. The manager reports expected and served
identity `sha256:2b95f121893eeaca7acd53c33ab083ace1db5e274259241ad4e8568090003b21`
under operation `startop-49b500200c063013ebd932692e797dbd`. Elevated read-only
CLI metrics now succeed: 580 jobs, 579 terminal, 54 failed, 34 unclassified,
and only 2 queue-to-attached-job samples. The served UI bundle
`workspace-CEVg1oFA.js` contains Queue + start Quick and bulk Quick/Deep
controls. Direct loopback and unprivileged CLI calls remain blocked by sandbox
socket policy, but the manager and elevated CLI provide current runtime
evidence. No queue, stage, suggestion, commit, or real Git operation ran.
Current code is deployed; real operator throughput, provider overlap, and a
live multi-tail queue snapshot remain unverified. Do not claim completion from
this restart and synthetic test evidence alone.

Metrics interpretation: `retry_lineage_unknown_jobs=580` is consistent with the
live cohort predating deployment of the `RetryLineageKnown` write path. Current
`reviewjobs.Store.Create` marks advisory jobs as lineage-known; store and
service tests verify ordinary known lineage and parent-bound retry lineage.
No new job was created for this audit, so the live write path remains unobserved.
The 34 `unclassified` failures remain untouched; aggregate counts and a private
DB bypass would not justify assigning categories. Only the typed metrics
surface was read. A focused fake-provider test still proves independent queued
selections can enter provider admission concurrently, which does not establish
real Agent Manager or model overlap.

After that observation, the shared failure projection was deployed and the
read-only metrics were checked again. The prior `completed` (5) and
`structured_result_invalid` (2) buckets now join `invalid_structured_output`
(23 total); `unclassified` fell from 34 to 21 without changing stored jobs.
Those 21 historical failures remain unknown and were not inferred or
backfilled. The focused metrics tests and API build pass; no Git operation or
job mutation ran.
# Queue live-failure investigation (2026-12-08)

**Expected:** OT-P1-002 allows immutable follow-up selections to be staged
serially while the active head is analyzed, with independent Quick/Deep
suggestion admissions concurrent and the commit fenced to the exact head.
**Observed:** the operator reports that work still proceeds one full
stage → suggestion → commit cycle at a time.

Current fake-backed evidence does not reproduce the report: `reviewjobs` and
`stagedmessages` prove distinct selections can reach provider `Start`
concurrently; the UI operator-path suites prove tail staging can drain while a
head job remains active and can issue multiple tail starts before either
response resolves. These checks do not exercise the installed browser, serving
API, Agent Manager capacity, or a live repository workflow.

Deployment age was a plausible cause at the 7:35pm observation, but it is no
longer a sufficient explanation. A later supported restart rebuilt stale
artifacts and verified the manager's expected and served identity matched at
`sha256:2b95f121893eeaca7acd53c33ab083ace1db5e274259241ad4e8568090003b21`.
The operator has since reaffirmed that work still proceeds one stage → AI
suggestion → commit cycle at a time. Runtime/source parity is repaired while
the operator-level queue failure remains open. Do not attribute the report to
stale deployment without new evidence.

The current evidence still does not identify the first blocked transition.
Source tests prove tail staging dispatch and concurrent provider admission only
in fakes; live metrics have just two queue-to-job samples, and the active queue
was empty during the read-only inspection. Available runtime read paths cannot
reproduce a pending multi-tail flow without creating queue work, which would
mutate the user's repository and is prohibited for this investigation. The
operator was asked to identify the exact action or visible state where
work-ahead stops; use that detail to target the next trace or fake-backed
regression. Do not mark throughput repaired from source tests, runtime health,
or the deployed build identity. No Git operation, live queue mutation, stage,
suggestion, or commit was used in this follow-up.

## Suggestion admission can mutate its own pending selection (2026-12-08)

A new hook-level race was reproduced with a deferred mocked admission request:
when a queued suggestion start is awaiting the server, the durable entry still
looks queued and has no job id. A concurrent queue action could extend that
entry using a new snapshot while the in-flight start still carried the old
digest. This could merge the operator's next group into the first group, then
cause admission to reject the now-stale snapshot. Added a synchronous in-flight
start guard so append/extend and auto-append paths treat that entry as immutable
before yielding to the network. The regression failed before the fix and passes
afterward. Focused queue UI suites pass (56 tests), UI type-check and scoped
ESLint pass, and the production UI build succeeds.

The supported GCT restart completed healthy on build
`sha256:b915aabd8383df1df6ed7cef7c18c84d8a3c4d10f5dcafef12af1a12f88a8c8d`.
A read-only Connect queue read still reports revision 32 with no entries. This
confirms the queue was not changed by deployment, but cannot establish that the
operator can advance independent groups in parallel. The user's end-to-end
serial-work report remains the acceptance state; test fakes and a healthy
runtime are not a throughput demonstration. No live queue mutation, stage,
suggestion, commit, or Git command ran.

## Per-tab queue coordination fallback (2026-12-08)

The stage dispatcher previously threw when `navigator.locks` was unavailable,
preventing queue edits and queued staging entirely. It now falls back to a
per-tab mutex with the same blocking and try-acquire semantics. This restores
single-tab work-ahead and independent repository progress without claiming
cross-tab exclusion; the server remains authoritative for durable queue
transactions. A mocked regression covers contention, independent repositories,
and lock reuse after release. The queue UI suites pass (57 tests), with
type-check and scoped ESLint clean. Live browser capability and end-to-end
operator throughput remain unverified.

## Mirror layout and runtime follow-up (2026-12-08)

The GCT destination review now states that the current source distribution is
a Vrooli workspace slice: canonical paths and source bytes are preserved, and
standalone language-project rewriting is not supported. The focused component
suite, UI type-check, scoped ESLint, and production build pass. A supported
restart reported healthy and matched expected/served build identity
`sha256:938d67e2d45f51724f2fbd8ad6b93625c878499a82e46c89b19055db6843864a`,
but a later status read and the required `vrooli scenario wait` both report
`not_running`. No cause is established; do not claim the disclosure is
currently served or restart again until the stop is understood.

## Queue serial-work report reaffirmed (2026-12-08)

The operator again reports that GCT still only supports one stage → AI
suggestion → commit cycle at a time, and that the queue/state-machine path does
not make safe parallel work usable. Treat this as the acceptance result even
though GCT now reports healthy on the latest UI build. Health and source-level
parallelism do not demonstrate operator throughput.

Source inspection found a UX funnel: work-ahead is primarily exposed when a
stage request collides with an active suggestion, through a modal, while bulk
suggestion actions are inside the follow-up list below the commit controls.
The suggestion dialog itself tells operators to hide progress before returning
to the workspace. This makes parallel work conditional on discovering several
separate controls. It is a concrete usability defect, but it is not yet proven
to be the only cause of the reported serial behavior. The durable queue was
empty on the latest read; no live queue operation was run, so the first failing
runtime transition remains unknown.

Next repair must make independent work-ahead a direct, visible operator path,
then validate the complete staged-tail → concurrent suggestions → exact-head
commit journey with fake Git/provider boundaries. Keep human-produced live
throughput acceptance separate; no real Git operation or live queue mutation
was used in this investigation.

## Direct selected-file work-ahead action (2026-12-08)

Added a `Queue + Quick` action to desktop and mobile selected-file toolbars.
It persists the exact worktree selection, uses the existing staged queue head
when present, otherwise anchors the current staged set as the commit head, and
starts a Quick suggestion for the independent tail. The existing dispatcher
continues serialized index writes and queue-state validation.

A new regression exposed a hydration race: if a durable staged queue head
existed before the queue query populated, the new action could mistake its
staged paths for an unqueued composer head and attempt to enqueue them again.
The action now reads the durable queue before choosing the commit boundary; the
regression proves it appends behind a staged first queue group without
duplicating its paths.

Focused queue and FileList tests pass (59), UI type-check, scoped ESLint, and
production build pass. These use fakes and do not run Git or mutate a live
repository. This makes work-ahead directly reachable and closes one real
race, but the operator's end-to-end serial-work report remains the acceptance
state until live throughput is observed.

A combined FileList + queue-hook regression now exercises the operator's
selected-file action rather than testing the two seams separately. It queues
and starts two distinct selections while the first tail's fake stage operation
is held, verifies both jobs are attached to their own immutable selections,
and verifies the second index write starts only after the first settles. The
queue-hook suite (26 tests), FileList suite (34), type-check, and scoped ESLint
pass. This closes the source-level UI-to-queue coverage gap; production provider
overlap and operator-measured wait reduction remain unverified. A later
read-only check confirmed that the served static bundle contains the selected
file control; the durable queue remained empty at revision 32.

## Work-ahead admission ordering (2026-12-08)

Tracing the empty-queue path exposed a real latency dependency. `queueSelection`
persisted the first selected group but did not dispatch it while the queue head
was still `queued`. `queueAndStartQuickForPaths` then awaited the Quick job's
Agent Manager admission before `startQueuedSuggestion` retried stage dispatch.
Consequently, provider admission latency could delay the first index write,
even though the immutable selection was already safe to stage.

After the queue owner confirms capture, the helper now starts the serialized
stage dispatcher before refreshing and starting the Quick job. A deferred API
test holds Quick admission open and verifies that the captured files reach the
fake stage boundary first. The existing two-selection regression continues to
prove independent job attachment and serialized index writes. Combined
FileList/queue tests pass (61), type-check, scoped ESLint, and production build
pass. No real Git operation, live queue mutation, or AI job admission ran.

The serving app is healthy and its current static bundle contains Queue + Quick.
The live durable queue is empty at revision 32, so no evidence yet shows that
two real suggestion jobs overlap or that this ordering reduces operator wait.
End-to-end throughput remains the acceptance test.

## GCT artifact identity was not embedded in its API binary (2026-12-08)

The live deployment probe above exposed a parity blind spot: GCT's health
handler reported `VROOLI_BUILD_IDENTITY`, which is supplied at process launch,
but its Go build declaration did not embed the independently compiled source
identity. A stale executable could therefore report the current launch
identity. GCT now declares `source_identity_symbol`, embeds that identity in
`internal/buildidentity`, and returns it as `artifact_build_identity` from
`/health`, following the established api-core contract.

The focused health test verifies that launch and artifact identities remain
distinct. `make safety-admission` passes, and an out-of-tree build with an
explicit linker fingerprint contains that fingerprint. `vrooli scenario
validate --json` reports no GCT manifest issue, but the global check fails on
two unrelated `unit-health` dependency declarations missing
`startup_policy`. These checks did not restart the live service; its current
binary predates this fix, and the workflow still requires restart plus a
two-selection operator acceptance journey. This closes a diagnostic blind
spot only; it does not close the queue throughput finding.

## Queue contract and downstream concurrency boundary (2026-12-08)

The normative queue paragraph in `DESIGN.md` contradicted the PRD and code: it
said follow-up files must remain unstaged until the current commit succeeds.
The design now says disjoint tails may stage during head review, AI admission is
independent of safe queue capture and index dispatch, and only the shared index
write is serialized. It also distinguishes suggestion lifecycle from selection
staging state and keeps commits bound to exact head paths.

Read-only production evidence does not yet locate the operator's serial
throughput bottleneck. At 16:08 UTC, GCT reported 582 staged-message jobs (581
terminal), 56 failed, and one awaiting-provider job; provider readiness was
open, while the durable worktree queue was empty at revision 32. Metrics had
only two queue-to-attached-job samples (p50 4.425 s) and two provider-start-call
samples (p50 321 ms); 275 provider-start intervals were unknown. No queue-to-
stage percentile was emitted. These are small or incomplete samples and do not
measure UI wait or model inference.

Agent Manager's I2 invariant defaults concurrent run *startup* to one to
protect Codex bootstrap, then allows already-running runs to proceed in
parallel. The effective live setting was not read. This is a downstream queue
worth measuring, but changing the limit without per-run queue-depth and start
timing evidence would weaken an explicit reliability invariant without proving
it removes the reported full-cycle serialization. GCT's fake provider tests
prove concurrent owner admission only; they do not prove real workflow starts
or provider inference overlap.

Next useful evidence is a human-safe or admitted-fixture trace that correlates
one queue selection's capture, stage dispatch, GCT job attachment, Agent
Manager workflow/run queue depth, first execution start and completion. Keep the
Git index untouched until that end-to-end route can be exercised in an
isolated, authorized environment.

## Unsupported queued-to-awaiting-unstage transition (2026-12-08)

The persisted queue graph allowed `queued -> awaiting_unstage`, although
`awaiting_unstage` represents an initial capture that must be explicitly
unstaged before it becomes a normal queue entry. No transition path performs
that handoff after an entry is already queued. A direct update could therefore
leave an entry waiting for an unstage action that was never scheduled. Removed
the edge from the store's canonical graph and both queue state diagrams. A
store-level regression confirms the update conflicts and leaves the row and
revision unchanged. The focused reviewjobs transition tests pass using the
SQLite fixture; no Git operation or live queue mutation ran. The live operator
throughput report remains unresolved.

## Missing owner failure categories remain visible (2026-12-08)

A read-only query of the local GCT database found 57 failed staged-message
jobs; 34 had no persisted `error_code`, and those rows were created in October
and November 2026. Their error text was not used to infer a historical cause.
Source tracing found that an authoritative Agent Manager `failed` receipt with
an empty error code could still be persisted without a category. GCT now stores
`owner_failure_unclassified` for that case, preserving the owner message,
retryability, and unknown work/charge receipts; metrics can distinguish new
owner classification gaps from legacy rows with no code. The regression checks
the persisted job, projection, and aggregate metric. Focused staged-message
tests pass with fakes and SQLite; no Git operation or external job admission
ran. Legacy failures remain honestly unclassified until supported evidence
provides their cause.

## Queue runtime still has no two-selection throughput receipt (2026-12-08, 18:14 UTC)

Read-only Connect calls to the live API succeeded. The durable worktree queue
is still empty at revision 32. Staged-message metrics report 582 jobs (581
terminal), 56 failed, one awaiting provider, and 275 unknown provider-start
intervals; only two queue-to-attached-job and two provider-start intervals are
available. These aggregates cannot prove that independent selections overlap
or identify where the operator's end-to-end wait serializes. The API health
route reports healthy, but that route still returns the lifecycle-injected
identity and does not establish current source parity. No queue mutation, Git
operation, stage, suggestion admission, or commit was performed.

Source review also found the reusable mobile panel path omitted
`onQueueWorkAhead`; the inline active mobile renderer already had the callback
after the latest source correction. The reusable helper now passes it through,
with desktop/mobile renderer tests. This repairs callback loss in that helper,
but the live desktop serialization report remains unresolved. The next
acceptance evidence must correlate two immutable selections across queue
capture, index dispatch, job attachment, Agent Manager run start, and completion.
Added a backend regression that captures two independent selections through the
fake Git boundary, holds the first fake provider `Start`, and requires the
second selection to enter `Start` before releasing the first. The focused
`internal/stagedmessages` test passes. This closes a true API-provider overlap
test gap; it does not prove Agent Manager's downstream workflow startup or live
operator wait reduction.

Further race tracing found that start admission itself had a cross-tab gap:
GCT searched retained context before attaching a durable job, leaving the entry
extendable during that interval. Added a persisted per-entry start claim before
context retrieval. Extension now conflicts while claimed; same-key starts
resume, 30-second expired claims can be reclaimed, and job attachment consumes
the claim atomically. A blocked-search fake regression proves a second group
cannot merge into the first while its start is in flight. The two affected Go
packages pass; no live queue or Git operation ran.

The same lease audit found that extension checked only whether a claim row
existed, not whether its 30-second lease had expired. A crashed start therefore
left the queue entry permanently unextendable unless another suggestion start
reclaimed it. `ExtendCapturedSelection` now clears expired claims transactionally
and still rejects active claims. A regression exercises both outcomes; the
`reviewjobs` and `stagedmessages` package suites pass with fakes and in-memory
SQLite. This does not establish downstream Agent Manager concurrency or live
operator throughput.

The queue mutation audit also found that replacement and removal ignored active
start claims. Another tab could invalidate a selection during context lookup,
wasting that admission and leaving a claim row behind. Replacement, removal,
and head retirement now check the same lease transactionally; expired claims
are cleared and proceed. The queue store regression covers active fences and
expired removal recovery.

## Agent retry repair is built but not live (2026-12-08, 19:18 UTC)

The 13:41 operator failure has a durable receipt proving Workspace Sandbox
rejected process creation with HTTP 503 because its private lifecycle control
socket was unavailable; Agent Manager never launched the provider process.
The source now returns a typed retryable no-start failure and creates the
private socket below managed runtime state. Focused Agent Manager and GCT
receipt tests, the Workspace Sandbox lifecycle-directory test, Go builds, and
the GCT queue UI suite (30 tests) pass. These checks do not establish that the
repair is deployed.

At 19:18 UTC, Agent Manager's physical activity endpoint reported
`complete:true` and 25 executing runs. Workspace Sandbox PID 771981 still runs
the binary matching its old on-disk executable, while `main.go` and
`process_start.go` contain newer source. Its current `/tmp/wsb-4010078498/control.sock`
exists, so the historical reason the socket became unavailable is still
unknown. GCT PID 437342 runs a deleted executable whose hash differs from the
on-disk candidate. Health responses are therefore not sufficient evidence of
feature parity. No restart was attempted while 25 runs were active; the user
workflow remains unverified against the current source.

The W1 CLI recheck was interrupted after its automatic CLI refresh had been
running for over a minute and spawning unrelated runtime/dependency probes.
This continuation relies only on the earlier recorded W1/W2 pass and does not
claim a fresh gate result. No queue mutation, stage, suggestion admission,
commit, or real Git operation was performed.

The same failure was also blocked by the desktop retry predicate: it required
an Agent Manager execution ID, which cannot exist for this known pre-launch
refusal. A retryable failed job can now retry from its saved immutable input
without an execution ID, and the dialog distinguishes a known no-start from an
unknown launch outcome. A regression reproduces the Sandbox error, verifies the
honest no-start/zero-token message, clicks Retry, and confirms a new request is
made from the saved selection without changing operator text. The composer and
queue suites pass 133 tests; UI type-check and targeted ESLint pass. Unknown
launch outcomes without an execution handle remain non-retryable. Live
acceptance remains unverified while Agent Manager reports 25 executing runs.

## Source mirror closure hardening is partial (2026-12-08)

The verified source-target walker previously descended into nested
`node_modules`, included ignored SQLite runtime files, rejected cyclic optional
scenario dependencies even though source-file union is finite, and looked up
host requirement catalogs using underscore IDs as directory names. It now
honors nested `.gitignore` plus baseline runtime exclusions, skips install and
build trees, tolerates scenario back-edges only for typed source-target
resolution (deployment selection still rejects cycles), maps underscore IDs to
kebab-case catalog directories, and skips non-regular runtime entries. A
baseline-floor regression covers the external `.vrooli/research` operator link.
The Scenario Dependency Analyzer closure suite and `internal/baselinefloor`
suite pass.

A real GCT dependency-closure probe now passes the prior nested-install,
SQLite, dependency-cycle, host-catalog-name, external-research-link, and runtime
socket blockers. It still fails at `lstat
scenarios/scenario-auditor/api/rules/ui: no such file or directory`; the path
is absent on disk. The source export therefore remains unverified and must
fail closed until the traversal inconsistency is resolved. No destination
write or Git operation was performed.

Isolation follow-up: selecting `scenario-auditor` alone reproduces the same
failure, now contextualized as an error in that scenario's source tree. Its
`SharedSourceRootsWithBuildEnvironment` resolution and direct `go list
-deps -compiled` both succeed without `api/rules/ui`; the path is absent from
the current directory listing. A syscall trace confirms the walker receives
`ENOENT` for that path during the tree traversal. This narrows the defect away
from compiler dependency resolution but does not yet identify why the tree
walk attempts the absent path; the dangling-link cause is detailed below. The
closure package suite still passes; the real source-target export still fails
closed.

The path was the target of three dangling fixture symlinks in
`scenario-auditor/api/testdata`, each pointing to the removed
`api/rules/ui/testdata` tree. No current source or test references those
fixture names; a repository-wide search found only historical run transcripts.
Those three stale symlinks were removed, preserving the exporter's fail-closed
symlink policy. A focused regression now verifies dangling links fail with
scenario-tree context. Selecting `scenario-auditor` now completes traversal
and inventories 3,019 files, but remains incomplete because six declared
resource dependencies contain Go sources without a `go.mod` build contract.
The full GCT dependency closure is being rechecked against this corrected tree.

The full GCT source-target probe now completes traversal but remains
`complete:false`: it inventories 131,360 files and reports 30 unresolved
obligations. Twenty-eight declared resources contain Go source without a
`go.mod`; `compute-manager`'s Go closure cannot resolve the first-party
`packages/provider-effect-gate` import; and `notification-hub`'s compiler
environment needs the unresolved `VROOLI_CLOUDFLARE_ACCESS_TEAM_DOMAIN`
binding. The traversal no longer fails on the dangling Auditor links, but the
strict mirror gate correctly prevents presenting this repository-wide closure
as verified. This probe does not establish a publishable subset or write to a
destination. Result captured at `/tmp/gct_mirror_closure_probe.out`.

## Current retry and queue deployment state (2026-12-08, 20:05 UTC)

The live failure is not yet root-caused to one socket condition. The Agent
Manager log records the 13:38 launch failure as HTTP 503 with the generic
"private lifecycle control socket is unavailable" body. Workspace Sandbox
uses that same response for missing/invalid sockets, parent permission errors,
and profile bind-path collisions; the old process emitted no diagnostic code.
Current source now returns a non-sensitive `diagnostic_code` for each branch,
while retaining the stable retry classification. Focused lifecycle-control
tests pass.

The `make build` artifacts now contain the current Workspace Sandbox and GCT
source. Candidate API hashes are Workspace Sandbox
`eae3f06970bee4adc1ad4212b11650b9cb8af5105c5519e5a9ec6d7698e98934` and GCT
`676d723d72886244a27fff56c5e28ec64ec295646cc3df7d735f2a816f722d9b`. The
live processes still map older binaries: Workspace Sandbox PID 771981 hashes
to `1a13a0dc4694e4d9aaa892c78c540409b6b160ee6938918a614dad4654038d6a`; GCT
PID 437342 hashes to
`7c8dfa1c73d6e95da88a2c1de3b8eb4563857d1d45ec650ee6b1be2848559a97`. The
GCT UI server now serves the newly built `workspace-3pFNbB27.js` byte-for-byte,
including the retry-from-saved-selection flow, but the GCT API remains on its
older executable.

Agent Manager was healthy at build identity
`sha256:a960921bb131bb12b172cdd653e69cff9a9cc779c95f8d479f0278978c4c8f00`.
At 19:55 UTC its physical activity endpoint completed with 25 executing runs.
At 20:04 UTC a fresh observation returned incomplete physical inventory
(`control-plane executor-scope unavailable: signal: killed: root CLI returned
a non-JSON error`). This is unknown activity, not evidence that the runs
finished. Neither Agent Manager nor its dependent Workspace Sandbox/GCT
services were restarted. A CLI `deploy-report` read also failed before
dispatch because local CLI refresh could not obtain the build lock; no
deployment command ran.

Current source and UI are build-ready, but the retry fix is not verified live
and parallel queue throughput remains unaccepted. No queue transition, stage,
suggestion start, commit, destination write, or real Git operation was run.

## Current service identity and lifecycle-failure diagnostics (2026-12-08, 20:37 UTC)

At 20:37 UTC, read-only process and health checks showed Agent Manager PID
3878467's executable matched its then-current on-disk API binary
(`c26269bf…e9f54`), with healthy readiness and a connected Workspace Sandbox.
That observation predates the diagnostic-propagation source edit above. GCT PID
437342 still maps a deleted executable
(`7c8dfa1c…9a97`) while the current binary is `676d723d…2d9b`. Workspace
Sandbox PID 771981 also maps a deleted executable (`1a13a0dc…8d6a`) while the
current binary is `eae3f069…8934`. Both older processes remain live; no restart
was attempted because a read-only Agent Manager run query returned 44
top-level running runs. The current host is not quiescent.

The current Workspace Sandbox process has a listening private socket at
`/tmp/wsb-1591047053/control.sock`. A different old socket file at
`/tmp/wsb-4010078498/control.sock` is not listening and must not be treated as
the current service socket. This narrows the likely launch failure to a
per-request mount/profile conflict or another old-process condition rather
than proving the current socket is missing. Current Workspace Sandbox source
returns stable diagnostic codes for those branches, but the live process is too
old to return them.

Agent Manager's sandbox adapter now preserves only allowlisted
Workspace-Sandbox `diagnostic_code` values in structured `SandboxError`
details. The adapter suite verifies the typed retryable no-start receipt
retains `socket_missing`, rejects arbitrary diagnostic text, and leaves the
launch unstarted; `go test ./internal/adapters/sandbox -count=1` passes. This
improves the next failure's evidence but does not change the earlier stored
receipt or verify the live GCT retry flow. No run was started, no
queue/stage/commit operation ran, and no real Git command was used.

## Source closure follows resource build contracts (2026-12-08, 20:58 UTC)

The source-target walker now uses a resource's declared Go CLI adapter and
`source_build` contract when its module intentionally lives in the repository
root module. It analyzes the declared CLI entry with the normal compiler
closure resolver instead of treating the absence of a nested `go.mod` as an
unresolved build. A fixture proves that a shared package imported by such a
resource CLI enters the export. Both the focused resource tests and the full
closure package suite pass.

Compiler build environments no longer resolve or receive runtime
authentication bindings. Those credentials do not affect the compiler's Go
package graph and source-closure reads must not require a live auth binding.
Regression coverage verifies both compiler environment paths omit runtime auth
while separate authentication-binding coverage remains passing. The focused
lifecycle tests pass.

The full GCT source-target probe now inventories 131,371 files and reports one
remaining unresolved item: `compute-manager/api` imports
`packages/provider-effect-gate` without a matching module requirement/local
replace. The prior 28 resource warnings and `notification-hub` auth-binding
warning are gone. A read-only Search Hub lookup could not dispatch because its
local CLI refresh hit the shared build lock. Scenario Dependency Analyzer then
refreshed its CLI from current sources, but its documented dry-run failed before
dispatch with `identity_refresh_unavailable` while checking the healthy API at
port 15413. No dependency plan was returned; no `go.mod` or `go.sum` has been
changed. The required owner route remains unavailable until identity renewal
works.

The full `internal/lifecycle` test suite is not clean in this host: with module
downloads disabled, a restart fixture failed during its scenario build; with
the normal Go environment, the fixture built and then failed because unrelated
host PID 3290841 already owned port 15007. The focused compiler-environment and
authentication tests pass. This is not evidence of a source-mirror or compiler
auth regression, and the fixed-port fixture needs isolated runtime validation.
No live service was restarted, no agent run was admitted, and no stage,
suggestion, commit, destination write, or real Git operation was performed.

## Generated build state excluded from source mirroring (2026-12-08, 21:09 UTC)

The source closure now excludes nested `.runtime-artifacts`, `.tmp`, Proto
artifact snapshot, and Proto compatibility staging directories from source
inventory and build-surface discovery. A regression places generated Go and
Node artifacts inside the selected scenario and verifies they do not enter the
closure. The focused regression and full `go test ./closure -count=1` pass.

The full GCT source-target probe now inventories 61,938 files, down from
131,371 before the artifact exclusions; no Proto artifact or runtime snapshot
manifests remain. It is still incomplete for exactly one reason:
`compute-manager/api` imports `packages/provider-effect-gate` without its
required module entry. This 52.9% file-count reduction applies to the proposed
mirror inventory, not to GCT source-code line count.

The latest read-only Agent Manager query reports 36 top-level running runs.
GCT and Workspace Sandbox still map the older executable hashes recorded
above, so queue and live retry acceptance remain deferred. The dependency
analyzer dry-run previously failed before dispatch on
`identity_refresh_unavailable`; no module file changed. No service restart,
run admission, queue mutation, stage, suggestion, commit, destination write,
or real Git operation occurred.

## Repeated agent-start failure blocks staged-message use (operator update, 1:41pm)

The operator reported repeated failures on a 75-file staged selection. The
saved GCT receipt showed `agent_execution_failed`, nonretryable, zero tokens,
and unknown start status, then told the operator to change mode or evidence.
Read-only SQLite inspection found four failed staged-message jobs on Dec 8,
including the reported job at 18:39 UTC (1:39pm Eastern) and another at 20:28
UTC. Each of the four jobs' durable Agent Manager workflow attempts maps to a
child run whose terminal error is the same Workspace Sandbox HTTP 503:
`private lifecycle control socket is unavailable`. The child run event records
`execution_started=false` and `execution_started_known=true`; no agent
execution began. These failures took about 2–6 seconds each. A broader
read-only query found eight child runs with this socket failure signature.

The runtime cause is now identified. The live Workspace Sandbox process
(PID 771981, started Dec 4) still has a listening socket inode, but its bound
pathname under `/tmp/wsb-1591047053/control.sock` and parent directory no longer
exist. `/tmp` cleanup removed the pathname while the long-lived process kept
serving. The source already fixes this by placing the private socket under the
managed runtime state tree; `api/lifecycle_control_directory_test.go` verifies
that contract. The current live Workspace Sandbox executable is still the old
hash `1a13a0dc…8d6a`, while the on-disk binary is `eae3f069…8934`.

GCT source also already recovers this legacy child-run receipt into a
retryable, definitive no-start result. The live GCT process (PID 437342) is
still on hash `7c8dfa1c…9a97`, while the on-disk binary is `676d723d…2d9b`, so
the operator-facing recovery had not reached the running API at this inspection
point. Service turnover was deferred while the active Agent Manager records
were being correlated with Workspace Sandbox and GCT work. The underlying
socket fix and GCT recovery were then source-present but unverified live.

No agent run was retried or started, and no queue mutation, stage, commit,
destination write, service restart, or real Git operation was performed while
collecting this evidence.

At this inspection point, Workspace Sandbox `/health` checked only its
database, so a deleted lifecycle socket could remain invisible to readiness.
The source fix added private socket path/type/mode and parent-directory checks
as a critical health dependency; the focused test passed. The then-current
Agent Manager count led us to defer turnover pending run correlation. That
decision was superseded by the later read-only correlation and safe deployment
recorded below; it is not a current instruction to defer service turnover.

### Runtime recheck (2026-12-08 21:34 UTC)

- The same missing `/tmp/wsb-1591047053/control.sock` pathname is still live:
  `ss` shows PID 771981 listening on the unlinked socket inode while `stat`
  reports no pathname. Workspace Sandbox started Dec 4 and is still running the
  pre-fix executable; the managed-state socket fix and socket-aware health
  check are not deployed.
- GCT `/health` reports healthy and build identity
  `sha256:938d67e2d45f51724f2fbd8ad6b93625c878499a82e46c89b19055db6843864a`,
  but the live executable hash is `7c8dfa1c…9a97` and differs from the current
  on-disk executable hash `676d723d…2d9b`. Byte inspection confirms the live
  executable lacks both legacy socket-failure projection and
  `SourceMirrorService/ListMirrorOperations`; the current on-disk executable
  contains them. The reported build identity is therefore insufficient to
  establish which source behavior the operator is running.
- The served GCT UI bundle is byte-identical to local `ui/dist` (SHA-256
  `9191fe64…7d2`), so the remaining deployment mismatch is specifically
  confirmed in the API process. UI bundle presence alone does not prove the
  queue works end to end.
- The live GCT API process started at 15:32 UTC. Its current queue lifecycle
  source changed later: `worktree_selection_lifecycle.go` at 18:25 UTC and
  `reviewjobs/worktree_queue.go` at 18:38 UTC. The current UI source changed at
  18:30 UTC and its served bundle was built at 20:00 UTC. Thus the UI includes
  later queue work while the API process predates it. This is a concrete
  cross-layer version skew that can explain broken queue behavior; live
  two-selection acceptance is still required to show whether it explains the
  operator's full serial workflow.
- Agent Manager's read-only `/api/v1/runs?status=running` response currently
  reports 44 runs, including this conversation's imported run. No service was
  restarted. The `vrooli scenario deploy-report` CLI again attempted a local
  source refresh and was interrupted; direct health, process, socket, and
  served-asset inspection provided the evidence above.
- Read-only queries of the live GCT SQLite file find no queued/running staged
  message jobs and no active queue entries (only nine removed tombstones).
  Four `release-area-summary` jobs remain marked `running`, but their last
  updates are Dec 2–3; their owner state needs reconciliation before any GCT
  turnover. This separates the reported queue defect from a presently active
  staged-message dispatch while preserving the release workflow safety check.
- Queue throughput is still unproven: source and isolated UI tests model
  independent stage/suggestion groups, but the operator reports serial work
  and the deployed API is stale. No queue mutation, agent retry, stage,
  commit, destination write, or Git operation was performed.

### Deployment and regression verification (2026-12-08 21:57 UTC)

The safe runtime turnover is now complete. Before restarting Workspace
Sandbox, read-only inspection showed all 107 active sandbox rows had empty
process and session lists, and Agent Manager's 44 running rows referenced no
Workspace Sandbox IDs. No agent run was interrupted.

- Workspace Sandbox restart operation
  `startop-c527f20438eaefac6fa1ef2a1cd52e1c` succeeded with build identity
  `sha256:b9cae9756d146299d003e904fd16b316d5abd2744bfc2d0381640b099029108d`.
  Its live `/health` response now reports `lifecycle_control_socket` connected;
  `ss` confirms the listener at
  `~/.vrooli/state/workspace-sandbox/control-1762436695/control.sock`.
- The first GCT restart attempt was correctly blocked before dispatch because
  the root CLI could not obtain the shared CLI-build lock within its 3-minute
  refresh deadline. I did not bypass the source-freshness gate. After the
  competing build completed, the current CLI refreshed and the supported GCT
  restart operation `startop-fa86739a44f249e7acd99fe0c2a5ce4d` succeeded.
- GCT `/health` now reports both `build_identity` and
  `artifact_build_identity` as
  `sha256:88624097470e2fdc992f41a857fc5a2af337e23e3c52b385928d95de822ec688`.
  The live API executable hash equals the on-disk artifact hash
  `f1a14c93817f286c31369eeb9e227d049ccd47d71add61315e6dd3627e833535`; byte
  checks confirm it contains the legacy socket no-start projection,
  `SourceMirrorService/ListMirrorOperations`, and `StartQueuedSelection`.
- Fake-backed regressions pass: Go `internal/reviewjobs` and
  `internal/stagedmessages`; Workspace Sandbox's socket-path and health tests;
  all 30 `useWorktreeSuggestionQueue` tests; and the focused composer test that
  offers retry after a pre-start Sandbox failure without an execution ID.
- GCT SQLite still has no active queue entries and no queued/running
  staged-message jobs. The four Dec 2–3 release-summary rows remain marked
  `running`; their referenced execution IDs were absent from the inspected
  Agent Manager and Program Runtime stores. They remain unresolved release
  reconciliation debt.

These deployments repair the known socket failure and expose the current queue
API source. They do not prove an operator can stage two real groups in parallel
or reduce end-to-end wait; no live suggestion was started and no stage, commit,
queue mutation, destination write, or real Git operation was run. Safe
operator acceptance remains required for those behaviors.

### Repeated agent failure report (2026-12-08, operator update at 13:41)

The operator reports another failed attempt with 75 staged files. The saved
job is `message-84814cdf70fa6b7739642892126a0b9d`, updated at 18:39 UTC with
exactly 75 captured files and workflow ID
`f43cd4d2-7b39-48ff-9338-f85fa922f011`. Read-only correlation found its single
workflow attempt and child run `8eece5eb-64b8-4314-9b99-a20f83c67f06`. That
run failed before process creation with HTTP 503
`private_lifecycle_control_unavailable`; Workspace Sandbox could not reach its
private lifecycle socket. It confirms the specific 13:41 operator failure was
a no-start caused by the stale/unlinked socket. A second failure at 20:28 UTC
has the same workflow and child-run signature.

Both failures predate the safe Workspace Sandbox restart at 21:57 UTC. The
deployed GCT build contains the legacy receipt recovery and its fake-backed
regression passed. The saved 13:41 job row still contains the old generic,
non-retryable projection (`execution_started_known=0`), however. Public
`GetStagedMessageJob` currently projects terminal rows without reconciling
their Agent Manager receipt, so a page refresh alone will not repair that
saved row. This leaves a recovery seam to fix: provide a bounded, explicit
read-only reconciliation for this legacy terminal failure, persist or return
the authoritative no-start classification, and then allow a fresh attempt
from the same saved evidence. Never infer no-start from zero tokens alone.

No retry or additional agent run was started for this diagnosis. No stage,
commit, destination write, or Git operation was performed.

### Legacy start-status recovery implementation (2026-12-08 22:14 UTC)

The staged-message service now lets an explicit `WaitStagedMessageJob` request
reconcile only a terminal `agent_execution_failed` row that has a saved
workflow ID and unknown start status. It reads that exact workflow through the
provider, rejects a mismatched handle, and persists the owner receipt through
the existing CAS path. It never calls `Start`; ordinary GET remains
observational. The dialog now exposes “Recheck whether agent started” for this
case and offers retry only after the returned receipt permits it.

Fake-backed verification passed for the full `internal/stagedmessages` Go
package, the deployed-build legacy socket-receipt projection test, and the
focused UI tests covering confirmed no-start recovery, recheck transport
failure, and continued refusal to retry an unrelated non-retryable failure. No
real Git operation or agent launch occurred.

The supported deployment restart is pending. The root Vrooli CLI freshness
refresh exceeded its three-minute shared build-lock deadline and blocked
`scenario restart git-control-tower` before dispatch. Do not bypass the CLI's
source-freshness check. This change is source- and test-verified but not yet in
the live GCT process; deployment should be retried after the shared CLI build
lock clears.

### Restart safety and CLI contention recheck (2026-12-08 22:28 UTC)

The root CLI freshness path now skips compiler-context scans for the documented
read-only allowlist, including `scenario port`; the previous source had only a
special fast path for `scenario status`, despite comments describing the full
allowlist. The `internal/clifreshness` suite now passes with tests proving that
port lookups do not enter the compiler refresh path and that mutations still
require a fresh executable. This reduces needless lock contention, but it does
not remove the source-freshness gate for a restart.

The current root CLI artifact is rebuilt. Read-only freshness queries report
GCT's API and UI artifacts stale, and Agent Manager's API/UI stale as well.
Agent Manager's complete runtime activity observation reports 20 executing
runs. Read-only SQLite/process correlation found 20 `running/attached` rows;
19 runner PIDs are alive (`codex`/`claude`), one PID is absent, and all 20 rows
lack both session IDs and durable transcript paths. GCT declares
`restart_when_stale` for Agent Manager. Given this incomplete recovery evidence,
no further restart was dispatched. Keep both services running until Agent
Manager's owner has safe continuity evidence or these runs settle. The
legacy-failure recovery and queue throughput remain unverified in the live
process; no agent, stage, commit, or Git operation was run.

### Activity coverage and deployment safety recheck (2026-12-08 22:38 UTC)

The current Agent Manager process is healthy, but `GET /api/v1/runtime/activity`
did not return within 10 seconds. At its 25-second owner bound it returned
unknown coverage with `control-plane executor-scope unavailable: signal: killed:
root CLI returned a non-JSON error`. The documented `vrooli runtime
executor-scope --json` command also entered a stale-CLI source refresh and did
not finish; that locally started read-only command was interrupted after
several minutes. Process observation showed multiple executor-scope helper
processes still present after the bounded API attempts, so no process cleanup
was attempted without owner evidence.

Read-only SQLite aggregation against Agent Manager's live database found 21
`running/attached` rows with runner PIDs and no durable transcript paths, plus
15 `running/imported` transcript rows. The attached runs continue to make an
Agent Manager restart unsafe under the documented recovery contract. GCT and
Agent Manager both report stale artifacts; GCT's dependency policy would
restart stale Agent Manager as part of its normal restart. Therefore the
current source recovery UI and fixes are not deployed, and no GCT or Agent
Manager restart was dispatched. Queue throughput, live recovery behavior, and
the 75-file incident's UI remediation remain unverified. No agent run, queue
mutation, stage, commit, destination write, or Git command was performed.

### Executor-scope CLI freshness recheck (2026-12-08 22:42 UTC)

The root CLI freshness allowlist now includes only `runtime executor-scope`
from the runtime command family. This documented owner observation is
read-only; routing it through source refresh can spawn a re-executed CLI that
outlives Agent Manager's 22-second caller deadline. A regression proves this
command bypasses compiler-context scanning and CLI re-exec. The full
`internal/clifreshness` package passes. At this first check the change had not
yet been demonstrated in the root CLI artifact; see the later runtime proof
below. The active-run and deployment gates remained.

### Executor-scope runtime proof after CLI refresh (2026-12-08 22:46 UTC)

A closed-input read-only invocation of `vrooli runtime executor-scope --json`
now completes in under one second and returns a valid `executor-scope-v1`
report, confirming the CLI source-refresh path has produced an executable that
can dispatch the command. Agent Manager's live `/api/v1/runtime/activity`
endpoint also now responds within one second. It reports 19 physically
observed runs but incomplete total coverage because one attached session lacks
current process/scope proof. Live SQLite still contains 21 running attached
rows and 15 imported transcript rows. These observations improve the previous
telemetry failure, but they do not prove Agent Manager can be restarted or
provide continuity for the 19 active executions.

The supported restart help exposes no dependency-skip option;
`--force-lifecycle` accepts replacement risk and was not used.
`vrooli scenario deploy-report git-control-tower --json` entered a CLI
refresh/re-exec but produced no report after roughly 90 seconds and was
interrupted. This read-only diagnostic path is also slow in the current
environment; no scenario restart or service mutation was attempted. GCT
remains stale, so source recovery UI and queue throughput remain unverified
live.

### Follow-up to repeated 75-file agent failure (2026-12-08 23:03 UTC)

The reported 13:41 failure is tied to a concrete prelaunch cause:
Workspace Sandbox returned `private_lifecycle_control_unavailable` while
opening its private lifecycle socket. Its restart restored socket health, but
the saved GCT job still has the old generic failure projection. Source now has
a bounded explicit receipt recheck and retry gating, but the live GCT process
started at 21:56 UTC with build identity
`sha256:88624097470e2fdc992f41a857fc5a2af337e23e3c52b385928d95de822ec688`,
before those later source changes. The saved job's recovery path is therefore
not verified in the serving process.

A normal GCT restart was not attempted in this follow-up. At 23:02 UTC the
root CLI build lock was held by a `vrooli scenario demand renew` process;
earlier observations in this session showed many demand acquire/renew commands
waiting on the same lock. The holder exited between process inspection and
follow-up, so its blocked call site could not be established. This explains
why a prior supported restart timed out before dispatch, but does not establish
the lock holder's root cause. Do not bypass the local source-freshness gate or
claim the new UI/service code is live based on source tests.

At this time, no GCT restart or retry was attempted.

### Live recovery deployment and one 75-file retry (2026-12-08 23:14 UTC)

The prior root CLI lock holder was traced while alive: a `scenario demand
acquire` process owned `.vrooli/build/vrooli.lock` and had a child `go build`
plus the Go cache proxy. This was a slow source refresh, not a stale lockfile.
The owner and many queued demand acquire/renew calls cleared; the precise
compiler step responsible for the elapsed time remains unknown.

With Agent Manager reporting complete physical-scope coverage for 20 active
runs, GCT's healthy optional `try_start` dependencies were safe to reuse. A
supported GCT restart succeeded in 111 seconds with zero dependency operations
and no forced lifecycle override. GCT now serves API build identity
`sha256:51cc8bb21393f2f5bfad27baf483deadc3da68b37d84bedabe7d06bc359e1fee`;
the served UI bundle contains the explicit “Recheck whether agent started”
action. A subsequent source freshness read reports the UI fresh but the API
stale on `go_invocation`, despite the serving and artifact build identities
matching. This freshness discrepancy is unresolved.

In the live API, the original 75-file job
`message-84814cdf70fa6b7739642892126a0b9d` reconciled to typed
`sandbox_lifecycle_unavailable`, known no-start, and retryable. One retry of
its immutable Deep input created job
`message-adbcece2d4a709f371fa55a99f5c16ae`, workflow
`b51fa5f9-6a0f-4282-be3e-67563c67d7a1`, and run
`53cc07db-1cda-4690-b5a8-33dd9f698055`. Agent Manager confirmed the run was
dispatched and executing; it completed successfully in about three minutes.
The receipt reports 522,469 tokens with complete accounting and a measured
charge of $0 USD, verified against the run's saved subscription/local billing
basis (the protobuf omits the zero-valued amount). The summary is coherent, but
coverage is partial: 25 of 75 files and 98 of 164 edits are covered, with one
material unknown. The run used one turn and reported 70,754 context tokens.
Ten owner evidence tool calls returned about 149 KiB in total. This proves the
prelaunch socket failure was recoverable after Sandbox restart; it does not
prove full-selection detail coverage or an efficient token profile.

Agent Manager reported 22 physical executions while the retry ran, then 20
after completion; the other 20 remained present across the GCT restart. The
retried run resolved to a protected sandbox with manual review on, auto-apply
off, and write/edit denied. No Git mutation, staging, commit, or mirror write
occurred.

Safety exception: the live RetryStagedMessage handler calls `Check`, which
calls `GitSnapshotter.Identity` and reads the current index/worktree via
read-only Git commands before dispatching the saved job. This did not mutate
the repository, but it crosses the strict “no real Git commands during
validation” boundary for this runtime verification. Future validation must
use the fake snapshot seam. The Agent Manager run journal shows ten calls, all
through the bounded `git-control-tower message evidence` command; none invoked
the Git CLI.

Queue acceptance remains open. No second real selection was queued or staged,
no parallel suggestions were admitted, and no wait reduction was measured.
The current UI state machine launches eligible suggestions independently and
serializes stage dispatch, but the user's serial-work report remains contrary
runtime evidence. Fake-only regression checks pass for backend independent
queued starts and UI tail staging, staged-head overlap, and concurrent
suggestion admission (2 Go tests; 3 focused Vitest tests). They prove the
modeled transitions, not the live multi-selection workflow. Token-per-covered-
file efficiency and full charge/usage calibration remain open under OT-P1-011.

### Operator follow-up: repeated serial workflow and agent failure report (2026-12-08)

The operator reports that, as of 19:35, queueing still does not improve throughput: their usable flow remains one stage, AI suggestion, and commit at a time. They also report the agent feature failed every time, with a 75-file run returning `agent_execution_failed`, nonretryable, saved mode/input blocked, agent-start status unknown, and zero tokens.

The captured 75-file failure was caused by Workspace Sandbox's private lifecycle socket being unavailable before launch. The first receipt did not provide a dependable recovery path; the repaired UI/API path allowed an explicit status recheck to recover an authoritative no-start and retry the immutable saved input. A retry subsequently completed, but only covered 25/75 files and 98/164 edits. This is evidence of one recoverable prelaunch incident, not evidence that the agent feature is reliable or that the full selection workflow meets its contract.

### Follow-up: the no-start recovery was still lost in workflow projection (2026-12-09)

Read-only inspection of the latest failed 75-file workflow found the same exact `HTTP 503` private lifecycle socket refusal after Agent Manager's current binary had been built and started. Its child run event contained `execution_started_known=true` and `execution_started=false`, but `StopReasonCrash` made the workflow child state `child_runner_failed`. `workflowFailureSummary` only replaced `child_failed`, so the typed receipt was skipped and GCT received the generic `agent_execution_failed` terminal reason. The user's nonretryable/unknown-start screen therefore remained accurate to GCT's incomplete projection, but not to the durable child receipt.

Agent Manager now permits the narrowly proven legacy socket receipt to replace `child_runner_failed`; other crash failures retain their existing classification. A regression reproduces the live crash stop reason and no-start event. Focused workflow metering and failure-summary tests pass. This source fix has not been deployed or verified through GCT because Agent Manager still reports 20 executing runs; do not restart it until those runs drain. Agent retry reliability and queue throughput remain unresolved.

The queue implementation has independent server-side admission and serialized index mutation, with UI code that dispatches eligible suggestion requests without awaiting each provider response. Fake-backed tests cover those modeled transitions. The operator's report remains contrary live acceptance evidence: there has been no safe, instrumented multi-selection run demonstrating overlapping stage, suggestion, and commit preparation with reduced wall-clock wait. Queue throughput remains unresolved and must not be represented as verified.

### Queue acceptance recheck (2026-12-09 01:58 UTC)

Re-ran the current UI Vitest suite: 92 files and 916 tests pass, including
`useWorktreeSuggestionQueue`, `stageQueue`, `FileList`, and composer coverage.
The queue tests confirm the mocked paths for independently admitted Quick
requests and serialized index writes; they do not execute against an operator
repository or measure elapsed time. `vrooli scenario status git-control-tower
--json` reports a healthy API/UI runtime serving the exact current build
identity `sha256:b429133cdc116b79b30041f84f2fa4b44e9d82f71848907744e8665163ab743c`.
The current API log has no `QueueWorktreeSelection`, `StartQueuedSelection`, or
failure events to inspect, so there is still no live second-selection journey
to correlate. No queue mutation, stage, suggestion, commit, or Git command was
run. The operator's report remains the acceptance result: the usable flow is
still serial, and queue throughput remains unresolved.

Read-only `message metrics --json` at 01:59 UTC adds reliability context from
the active API: 585 durable jobs, 584 terminal, and 58 failures (9.93%); eight
remain `agent_execution_failed`, alongside one `sandbox_lifecycle_unavailable`.
Execution-start certainty is known for 278 jobs and unknown for 307. Provider
start-call timing has five samples and 275 unknowns. Queue-to-attached-job
timing has two samples (p50 4.425 s). These aggregate values do not identify
the operator's latest failure, and coverage is too sparse to support a
reliability or throughput claim. No job was started and no Git operation ran.

### Runtime recheck after Agent Manager receipt recovery (2026-12-09 02:17 UTC)

Read-only scenario status now reports Agent Manager healthy on served build
`sha256:0de3fc5b7dc068637ecf5a0085aeb61b07555cc4d3136f45957c00515c1e75b8`,
and `scenario freshness agent-manager --inputs --json` reports `stale: false`.
GCT is healthy on served build
`sha256:b429133cdc116b79b30041f84f2fa4b44e9d82f71848907744e8665163ab743c`.
This updates the earlier deployment limitation: the source fix is now in the
current Agent Manager runtime. It does not prove a later 75-file request
succeeds; no new agent job was started to test it.

The correlated Workspace Sandbox defect is now independently verified at its
owner: R-002 documents that `/tmp` cleanup removed a still-bound private
lifecycle socket, causing the same `private_lifecycle_control_unavailable`
503. The socket now lives under managed runtime state and is a critical
`/health` dependency. Current read-only health reports
`lifecycle_control_socket.connected=true`, and the active socket exists at
`~/.vrooli/state/workspace-sandbox/control-1762436695/control.sock`. This
confirms current recovery and detects future loss through health; it does not
prove the original process failure cannot recur or that the failed GCT job has
been reprojected.

Read-only Agent Manager activity reports 19 executing runs, so no restart was
attempted. GCT's read-only staged-message metrics remain at 585 jobs, 58
failures, eight `agent_execution_failed`, one `sandbox_lifecycle_unavailable`,
307 unknown start receipts, and only two queue-to-attached-job timing samples
(p50 4.425 s). These are historical aggregates and sparse instrumentation,
not evidence about a post-deployment retry or actual work-ahead speedup.
Source inspection confirms the UI dispatches eligible independent suggestion
requests without waiting for the previous provider response. That boundary is
covered by fake-backed tests only; the operator still reports a serial usable
workflow, so queue acceptance remains failed. No queue mutation, new agent
run, stage, commit, or real Git operation occurred.

The previously observed GCT API `go_invocation` freshness mismatch cleared on a later stable read: `scenario freshness git-control-tower --inputs --json` reported `stale: false` and key `api/go_invocation=3e5402a1f892d163c8b21f351dfbae75249eef8701158a60b5c05af06ef41689`. One earlier direct CLI invocation failed because `.vrooli/build/vrooli` was temporarily absent during replacement; it was present on the next inspection. This suggests a transient root CLI replacement window, but does not identify why it occurred or establish that the build lock behavior is resolved.

### Work-ahead affordance during pending agent admission (2026-12-08 23:37 UTC)

The commit suggestion dialog kept its primary action disabled while the initial Agent Manager admission call was pending. The workspace-close control existed, but there was no explicit action communicating that the saved request would continue if the operator returned to the file list. This made the most uncertain launch phase a practical serial-work trap.

The primary action now says `Hide while agent starts` during admission and `Hide while checking launch` during reconnect. Both close only the dialog; they do not cancel or replace the repository-keyed saved request. The running state retains the existing `Hide progress` action. Added a mocked-API regression that holds start admission open, hides the dialog, then resolves the same job handle and confirms no cancellation was sent. Updated adjacent tests to assert the UI's rendered accessible labels rather than pre-shortening labels or absent icon markup.

Verification: `pnpm exec vitest run src/features/commit-message/CommitMessageComposer.test.tsx` passed all 106 tests; `pnpm type-check` passed. These UI tests use mocked APIs and performed no Git operations. This removes one dialog-level impediment but does not establish live multi-selection overlap, parallel Agent Manager admission capacity, or reduced end-to-end wait. The operator's serial-work report remains open runtime acceptance evidence.

### Current runtime and isolated UI candidate (2026-12-08 23:37 UTC)

Read-only checks show GCT API healthy on launch and artifact identity
`sha256:51cc8bb21393f2f5bfad27baf483deadc3da68b37d84bedabe7d06bc359e1fee`;
the API executable timestamp is 18:07 local. Agent Manager's activity endpoint
reports complete physical scope with 19 executing runs, and Workspace Sandbox
is listening on its lifecycle-control port. No service restart was performed.

The current `ui/dist` assets do not contain the new pending-launch hide copy.
An isolated Vite production build at
`/tmp/gct-ui-candidate-20261208-2337` completed; its workspace bundle contains
both new action labels and has SHA-256
`81d1b4ec7592806a3014bf8ec9e1170ca93fca40c70ed8113aeda20b1d32fff8`. The
build reported the existing mixed dynamic/static import and large-chunk
warnings. The changed files and tests therefore remain source-verified, not
served. Current activity coverage makes an API restart decision a separate
safety check; no queue item was created and no Git operation ran.

The complete mocked queue-hook suite passed 30/30 in this session, in addition
to the commit composer suite (106/106) and UI type-check. These prove the source
model under fake API, stage-batcher and browser-lock boundaries. They do not
show live Agent Manager workflow overlap or operator wait reduction.

### UI-only live update and current operational counters (2026-12-08 23:48 UTC)

The scenario's supported `ui` component runs API Base's static server over
`ui/dist`; it reads the index file on request and streams hashed assets from
disk. The UI was rebuilt with `pnpm run build` after `pnpm selector:check`
passed. Without restarting GCT API or Agent Manager, UI port 21400 now serves
`assets/workspace-DW50xmaK.js`, SHA-256
`81d1b4ec7592806a3014bf8ec9e1170ca93fca40c70ed8113aeda20b1d32fff8`, including
both pending-launch hide actions. The API remains healthy at its prior matching
launch/artifact identity; Agent Manager's activity endpoint still reports
complete scope with 19 executing runs.

A read-only typed metrics call at 23:46 UTC reports 585 staged-message jobs,
584 terminal, 58 failed, one awaiting provider, two queue-to-attached-job
samples, five provider-start samples, 275 unknown provider-start intervals,
306 jobs with unknown token usage, and 311 with unknown charge. There are
three historical `agent_execution_failed` rows whose start status is unknown;
two other typed failures identify lifecycle/provider preconditions. Read-only
SQLite shows the durable worktree queue empty (repository 1, revision 32; nine
removed tombstones). No live multi-selection workflow has been created.

The new UI bundle is live and verified by fetching its index and exact asset.
Queue throughput, downstream run overlap, token/charge completeness, and the
three legacy ambiguous failures remain open. No Git operation, queue mutation,
new agent run, stage, commit, API restart, or Agent Manager restart occurred.

### Live reliability recheck (2026-12-08 23:54 UTC)

Read-only health checks confirm GCT API build/artifact identity
`sha256:51cc8bb21393f2f5bfad27baf483deadc3da68b37d84bedabe7d06bc3591fee`
and Workspace Sandbox's lifecycle socket are healthy. Agent Manager reports
complete physical coverage with 21 executing runs. This confirms the original
socket outage is no longer present, but makes an Agent Manager restart unsafe
under the active-run continuity contract.

The live GCT metrics endpoint reports 585 staged-message jobs, 584 terminal,
58 failures (9.9%), 21 failures with no stored error code, 319 jobs with
unknown execution-start status, 306 with unknown token usage, and 311 with
unknown charges. Only two queue-to-attached-job samples exist (p50 4.425 s);
the response has no active-queue-age or queue-to-first-stage samples. These
figures are durable-history coverage gaps, not evidence that current agent
starts are failing at the same rate. The three historical generic agent
failures remain distinct from the specific repaired socket incident.

A follow-up read-only check at 00:11 UTC found the durable queue empty: its
only nine rows are `removed` tombstones at repository 1, revision 32, with no
stage-dispatch intent. Agent Manager still reports 21 executing runs and the
GCT health identity is unchanged. No operator queue activity occurred during
this observation window, so current live throughput remains unmeasured.

Read-only SQLite inspection found 34 staged-message failures with an empty
stored `error_code`, all dated Oct 22–Nov 13. Existing projection recovers 13
structured-output failures from their saved error prefix. The remaining 21
unclassified receipts comprise 9 Agent Manager 401 start refusals, 3 trusted
browser-session precondition refusals, 5 generic child-run failures, 2 invalid
JSON results, 1 terminal child-usage gap, and 1 empty error. This explains the
metrics count and shows repeated failures across different layers; only the
socket incident has the exact runtime cause and later successful retry
correlated in the incident record. Historical text can guide classification,
but it is not authoritative start-status evidence and must not enable a retry
or prove zero work by itself.

No Agent Manager run was launched or restarted. No queue mutation, stage,
commit, destination write, or real Git operation occurred. The source-level
parallel queue model still lacks live evidence of overlapping work or lower
operator wait, and the missing receipts leave agent reliability difficult to
audit from aggregate metrics.

### Legacy failure receipt recovery (2026-12-09 00:09 UTC)

The staged-message service now projects the exact legacy `child Run failed`
shape as `agent_execution_failed` only when the row has a workflow ID and an
unknown start receipt. This enables the existing explicit Wait action to
recheck that same workflow; it preserves nonretryable status and does not
infer whether the agent started. Ordinary GET remains observational. The
projection also classifies two exact legacy invalid-JSON results as retryable
structured-output failures, one exact terminal usage gap as
`accounting_unknown`, and the 12 exact authentication refusals as retryable
known no-starts with zero usage and charge. It does not infer launch status
from generic errors; one truly empty failure remains unclassified. The dialog
distinguishes authentication required before start from reconnecting to an
existing execution, and typed authorization results take precedence over stale
session launch text.

The full fake-backed `internal/stagedmessages` package passed with
`-buildvcs=false`; it uses injected snapshot readers and performed no real Git
operations. The API binary compiled to `/tmp` with VCS stamping disabled.
Three focused UI tests passed; `pnpm type-check`, selector validation, and an
isolated production UI build passed. The API change is not deployed: Agent
Manager still has 21 executing runs, and no restart was attempted under that
continuity constraint. No agent run, queue mutation, stage, commit, destination
write, or real Git operation occurred. Live parallel queue throughput remains
unverified.

### Repeated 75-file launch failure and metrics payload reads (2026-12-09 00:24 UTC)

The operator reports that agent drafting fails every time. Read-only joins of
GCT jobs, Agent Manager workflow executions, child runs, and run events found
three failed attempts against the same 75-file selection at 14:51, 14:52, and
20:28 UTC on Dec 8. Each child run ended within three seconds and recorded
`HTTP 503: private lifecycle control socket is unavailable`; its durable error
event also proves `execution_started_known=true` and `execution_started=false`.
The old Workspace Sandbox response omitted the structured `reason` field, so
Agent Manager saved these as generic `RUNNER_EXECUTION` / `child_failed` and
GCT persisted `agent_execution_failed`, nonretryable, with unknown start status.
This explains the retry lockout. It does not establish why the socket became
unavailable. Workspace Sandbox was restarted after the failures; its current
health probe reports the socket connected. This is recovery evidence only.

Agent Manager now accepts the exact legacy 503 response at the Workspace
Sandbox start boundary, and its workflow receipt projection recovers that exact
older event only when the child event proves no process started. This makes a
historical workflow recheck able to report the known no-start and permits
retrying the same saved input without guessing. GCT metrics now fetch only
lifecycle columns for staged-message jobs in one query. The former generic
list issued one full row read per job and materialized unrelated input/result
payloads; the database contains about 243 MB of staged-message input and
collection result payloads.

Validation: focused Agent Manager sandbox-launch and workflow-receipt tests
passed; full GCT `internal/reviewjobs` and `internal/stagedmessages` suites
passed with `-buildvcs=false`; both changed APIs built to `/tmp`. No test or
validation command invoked Git. Agent Manager activity showed 20 executing
runs at 00:23 UTC, so its API was not restarted. These source changes are not
deployed or live-rechecked. The socket's recurrence cause, full-selection
draft quality, queue throughput, and successful parallel work-ahead remain
open. No agent run, queue mutation, stage, commit, destination write, or real
Git operation occurred.

### UI stage writes now coordinate with queue edits (2026-12-09)

The queue contract says browser queue edits and index writes share a
per-repository Web Lock. Ordinary file-list staging previously went through
the in-tab batcher without acquiring that lock, and the explicit-confirmation
stage path used the same bypass. Unstage controls also called their mutation
directly, including the queue's `awaiting_unstage` handoff. The server's
RepoLock still serialized Git commands, but it could not coordinate those
writes with browser queue-state changes in other tabs.

The App's stage batcher runner now acquires the repository queue lock for
ordinary stage requests. Queue-owned staging and confirmed stage overrides
use the direct mutation writer while they already own that lock, avoiding a
reentrant lock request through the batcher. Ordinary and queue-handoff unstage
requests now use the same lock. UI regressions verify both work-ahead staging
and confirmed stage overrides invoke their writer while the lock is held. The
complete queue hook suite, TypeScript type-check, and scoped ESLint pass. The
hook tests use mocked APIs and fake Web Locks; no real Git operation ran.
Runtime acceptance remains open, and two-client contention still needs
operator-workflow evidence.

### Recovery projection deployed and continuity checked (2026-12-09 01:52 UTC)

The missing managed-state socket pathname was repaired in the live
Workspace Sandbox build. The remaining Agent Manager projection fix was
activated with the documented ordinary restart procedure: lifecycle operation
`startop-a49ad32d388ade1b99a091af15a82af5` succeeded at 01:44 UTC, and the
served build identity is `sha256:0de3fc5b7dc068637ecf5a0085aeb61b07555cc4d3136f45957c00515c1e75b8`.
Focused crash/no-start workflow metering regressions passed before restart.

Before restart, the bounded run list contained 43 running records (21 attached,
22 imported). Every attached ID remained present afterward. Three imported rows
absent from the post-restart running list were independently read as completed
before the restart; five new records appeared. Physical activity was complete
at 20 before restart and 21 afterward; the later check reported 20. No run was
stopped by the restart.

GCT's explicit legacy receipt recheck was also deployed using the supported
lifecycle: operation `startop-d989c9844e5d72634005dd46b52532fd` succeeded at
01:51 UTC with served build identity
`sha256:b429133cdc116b79b30041f84f2fa4b44e9d82f71848907744e8665163ab743c`.
Its regression `TestStagedMessageAgentRecoversLegacySandboxSocketNoStartFromRunReceipt`
passes using a fake child-run source. Read-only database snapshots before and
after showed the four old release-summary rows unchanged, no active mirror
operation, and no live queue entry. No GCT wait/status request was issued for
the saved job because that projection also checks current applicability through
Git; live reclassification of the historical row therefore remains unverified.
No new agent run, retry, stage, commit, or real Git command was used.

The confirmed root cause remains `/tmp` cleanup unlinking Workspace Sandbox's
socket pathname while its old API process continued serving. The managed-state
socket build is healthy. These deployments repair the launch cause and make
the saved no-start receipt recoverable; they do not prove full 75-file draft
coverage, general agent reliability, or parallel queue throughput.

### Queue work-ahead selection usability (2026-12-09)

Desktop users now have an explicit **Select files** mode with visible accessible
checkboxes to build a second file group before using Queue + Quick. Previously,
the work-ahead guidance did not explain the modifier-key selection needed to
form a multi-file group. The desktop selection regression, FileList tests, and
queue hook tests pass (67 tests); TypeScript, selector validation, and the
production UI build also pass. Generated UI chunks contain both the selection
mode and Queue + Quick controls.

This improves group selection discoverability only. The operator's report that
agent drafting fails on every attempt and that work remains serial is still an
open acceptance failure. No live agent job or queue action was started for this
change, so neither recovery nor throughput improvement is demonstrated.

### Live queue conflict does not refresh its saved state (2026-12-09)

Read-only logs from the operator's 22:34 local queue journey show two
`QueueWorktreeSelection` calls, a successful `FinalizeQueuedSelection`, a
successful queue update, then `StartQueuedSelection` returning HTTP 409 after
1.234 seconds. `StageFiles` later succeeded, followed by three queue update
conflicts. A read-only queue snapshot at 03:40 UTC showed the 75-file commit
head still staged without an attached suggestion job and a 19-file tail marked
stale with the reason that saved versions no longer matched the Git index.
The log has no request IDs, so it does not prove which RPC mutated that exact
tail or why the version mismatch occurred.

The UI previously reported the admission error without reloading the durable
queue. It now reloads the queue after a failed queued suggestion start and,
when the owner reports a stale or stage-failed selection, shows that saved
reason directly. A regression injects the 409 and changed queue receipt;
four focused hook tests, TypeScript, and three fake-provider backend tests pass.
This improves recovery feedback. It does not repair the unexplained live
transition or prove parallel work-ahead. The 03:39 UTC metrics snapshot had 586
jobs, 58 failed, 306 with unknown execution-start receipts, two active queue
age samples (p50 310,941 ms), one queue-to-stage sample (0 ms), and two
queue-to-attached-job samples (p50 4,425 ms). Workspace Sandbox readiness was
open at 03:41 UTC; a separate recent workflow succeeded, but no evidence ties
that run to the 75-file selection. No queue mutation, stage, agent run, commit,
or Git operation was performed during this audit.

### Queued suggestion start hides conflict cause (2026-12-09)

Source review confirmed `StartQueuedSelection` returned the same bare conflict
for an ineligible queue state, a changed snapshot digest, and file-version
drift. The start-claim path also exposed a low-level queue conflict without
explaining that another start or queue transition held ownership. These
different conditions all reached the UI as an opaque 409, making recovery
guesswork and preventing useful incident attribution.

The start path now preserves the conflict classification while returning a
bounded explanation for those cases. A fake-backed existing drift regression
now asserts the actionable reason, and the staged-message queue test group
passes. This improves the next failure's signal; it does not identify which
branch caused the earlier live 75-file failure or fix parallel throughput.
No live queue mutation, stage, agent run, commit, or Git operation was
performed.

### Agent and queue runtime acceptance recheck (2026-12-09 03:59 UTC)

Read-only Agent Manager workflow receipts confirm four recent failed GCT
workflow records (Dec 8 14:51, 14:52, 18:38, and 20:28 UTC) with child runs
whose durable error event records the exact Workspace Sandbox private lifecycle
socket HTTP 503 and `execution_started_known=true,
execution_started=false`. A separate successful workflow exists, but it is not
the same selection. Workspace Sandbox now reports `/health` ready with its
critical lifecycle socket connected, and Agent Manager input freshness reports
the current code served. Agent Manager currently reports 21 executing runs; no
restart or new run was issued. These receipts substantiate the prelaunch failure
and current recovery state, but do not prove a new 75-file run succeeds.

Read-only staged-message metrics at 03:59 UTC report 586 jobs, 58 failures,
7 `agent_execution_failed`, 2 `sandbox_lifecycle_unavailable`, and 306 unknown
execution-start receipts. Queue age has only two samples (p50 25.8 minutes),
queue-to-attached-job has two samples (p50 4.425 seconds), and queue-to-stage
has one sample. This is insufficient evidence of operator wait reduction or
parallel staging/drafting. The startup cap remains at one because the existing
Codex bootstrap contract calls for runner-level burst qualification before it
is raised; active workload makes restarting Agent Manager inappropriate.
Queue parallelism, full-selection output quality, complete lifecycle receipt
coverage, and measured throughput remain open.

The UI now has an additional fake-backed interleaving regression: one queued
selection is staged while suggestion admission remains pending, then the
suggestion attaches after staging. It asserts the queue retains both the
confirmed `STAGED` state and the attached job. All 34
`useWorktreeSuggestionQueue` tests pass. This guards the intended overlap and
the source behavior, but it is still mocked UI evidence; no live concurrent
stage/start journey or reduction in operator wait has been measured.

The same review found that the UI's “retry only a known compare-and-swap”
comment was not enforced: every Connect `Aborted` error was retried, and every
aborted queue extension was treated as an active-start claim and converted into
a new selection. Queue revision/head races now carry a distinct
`queue snapshot changed` marker through the Connect error, and the UI retries
only that marker. An extension falls back to a separate selection only for the
server's explicit “suggestion start is in progress” response. Semantic
conflicts are surfaced after one attempt. Fake-backed tests cover both
classifications; the live 409 cause remains uncorrelated because the historical
logs have no request IDs.

### Corrected 75-file acceptance evidence and deep-mode round-trip (2026-12-09)

A follow-up read-only query corrected the chronology above. One 75-file Quick
workflow succeeded at 2026-12-09 03:33 UTC, after the Agent Manager recovery
activation at 01:44 UTC; it used 26,239 tokens and inspected 18/75 files, with
24/164 matched edits and a partial result. A separate 75-file Deep success at
2026-12-08 23:10 UTC preceded that activation; it used 522,469 tokens over 12
model requests, 10 tool calls, and about 179 seconds, inspected 25/75 files,
and returned 98/164 matched edits with partial patch coverage. Therefore the
recovery has one post-activation successful Quick run, not two, and neither
record establishes full-selection patch inspection or queue speedup. The saved
metrics still show only two queue-age and queue-to-job samples, so throughput
remains unproven.

The Deep workflow's initial input previously omitted the complete immutable
file-metadata inventory already held by GCT, causing a redundant evidence CLI
round trip. Source now embeds that inventory in the version-4 workflow input
when it fits the existing bounded envelope; larger selections retain the
scoped CLI fallback. Result decoding compares every embedded entry against the
canonical snapshot before granting inventory eligibility. This reduces
avoidable tool work while preserving the distinction between whole-selection
message synthesis and detailed patch coverage. Focused fake-only tests pass;
the change is source-only and has not been deployed or measured live.

### No-start failure-path deployment check (2026-12-09)

The 1:41pm report maps to the four Dec 8 socket failures above. The known
failure path is now covered at both owners: Agent Manager preserves the
authoritative no-start receipt when the child run is crash-classified, and GCT
recovers that receipt from legacy workflow/run history. Focused regressions
pass in both scenarios. Current Agent Manager and GCT runtimes are healthy on
builds newer than these fixes; Workspace Sandbox's managed socket path and
socket-aware readiness are also deployed. No new provider run was launched to
probe the fix. Thus the misclassified legacy failure is addressed, while
end-to-end agent reliability remains unverified until a new operator-requested
run succeeds. Queue throughput remains unproven independently.
