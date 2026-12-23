# Runner Transcript Recovery

`agent-manager` now keeps a per-run durable transcript so a runner can outlive an `agent-manager` restart without losing already-emitted work.

## State layout

Each in-flight run gets a state directory under:

`<agent-manager data dir>/runs/<run-id>/`

Files:

- `meta.json`: run id, runner type, pid/pgid, runner identity, owner epoch, working directory, started time, session id
- `transcript.ndjson`: verbatim runner stdout
- `stderr.log`: stderr side-channel for diagnostics
- `cursor.json`: last drained byte offset and last persisted event sequence

The SQLite `runs` row mirrors the critical recovery fields:

- `runner_pid`
- `runner_pgid`
- `transcript_path`
- `transcript_cursor`
- `transcript_last_seq`
- existing `session_id`

## Execution flow

When a run starts, `agent-manager` allocates the state directory before the runner process is started. Runner stdout is redirected to `transcript.ndjson`, and a transcript consumer tails that file and feeds the normal event store / websocket broadcast path. As lines are consumed, the consumer advances the byte cursor and persists the first discovered runner session id immediately.

Live consumption retains one parsed record and its completed persistence stages
while retrying typed temporary database failures. Backoff is cancellable and
capped at two seconds; retry diagnostics use the process log rather than the
unavailable event sink. Successful stages, accounting and tool-limit effects
are not repeated. The returned cursor advances only after the record's evidence
and checkpoint commit. A cancelled live tail passes its pending record to the
same owner's final drain without reparsing it. Missing or changed pending source,
permanent storage errors and superseded lifecycle ownership remain failures.

Recovery observers also retain observation through temporary run-row read
failures. A fresh heartbeat alone does not establish event-publication freshness;
compare the committed transcript cursor and new persisted events when diagnosing
observation gaps.

The state root is a startup prerequisite. It must be an absolute writable path
outside process-ephemeral locations such as `/tmp`, `literal:/var/tmp`, `/run`, and
`/dev/shm`; startup performs a synced write probe before admitting work. The
root is durable across an Agent Manager process restart. Host reboot or storage
loss is outside this guarantee and requires provider/session evidence or a
fresh qualified recovery.

Each launch binds the state to the run lifecycle epoch and a stable runner
identity. Recovery opens existing metadata rather than replacing it, so the
identity, owner epoch, process binding, session, and cursor remain evidence for
the replacement owner. Lifecycle-version compare-and-swap writes prevent a
stale owner from advancing or finalizing a run after reattachment.

This means the durable record belongs to `agent-manager`, not to an in-memory stdout pipe.

## Workspace-provider loss before continuation

A sandboxed continuation first reads the saved workspace identity with the
read-only workspace-sandbox `Get` operation. If that provider read is
unavailable, Agent Manager refuses before dispatch, does not append the new user
message, and leaves the prior run, session, sandbox binding and transcript
unchanged. When the provider returns, the caller may retry the exact same
continuation and idempotency key; the request is accepted once and the durable
receipt completes.

This retry guarantee is limited to the read-only lookup and local run-state-root
resolution before any sandbox resume/start/create. A failure after a mutating
sandbox operation or runner dispatch may have effects; keep its receipt pending
for owner reconciliation instead of replaying the request. The current regression
uses the production orchestration service, SQLite repositories and a fake
provider. It does not establish live workspace-sandbox outage behavior.

## Restart recovery

On startup, the reconciler runs `RecoverInFlightRuns` before the normal loop starts.

For each `running` run it:

1. Reopens the transcript from `transcript_cursor`
2. Replays any missing events into the database through the same runner parser used during live execution
3. Checks for the tagged executor, including the recorded PID for legacy continuation tags
4. If alive, starts a polling tailer so new transcript bytes continue flowing into the event stream
5. After confirmed exit, checks the remaining bytes again if the first read ended without a terminal signal. This catches a final line written during process discovery. Recovery finalizes from a terminal signal when available. Without a terminal signal it preserves the run as `needs_review` with typed `interruption/crash` state and the handoff `runner exited before terminal event`.

If process discovery fails, recovery can still persist nonterminal progress.
It leaves the terminal line available for retry, preserves the lifecycle
and keeps recorded process identities even on previously finalized runs.
A reattached tailer retries on its next poll. Startup failures remain
available to the stale sweep or explicit recovery.

A managed run can crash before persisting its transcript path. When process
discovery confirms the tagged executor is absent, recovery preserves the run as
`needs_review` with `interruption/crash`, its known session and checkpoint
evidence, and a handoff that identifies the missing transcript. A live executor,
failed process discovery, or a recorded path that cannot be read leaves
recovery unresolved for owner diagnosis. The stale sweep also requires a
successful full-row reload before making a recovery decision.

For managed OpenCode research, the guarded process-start update records the
running lifecycle version in `runs.engine_goal_lifecycle`. A successful
terminal transcript can return control to the engine only when the recovery
writer wins finalization for that generation and the latest goal event still
binds the active objective to the same codec session. Recovery reads prior
verdicts to preserve the turn budget. Continuation admission checks the
settled generation again, along with the live switch and original deadline.

Legacy rows have no engine generation. A manual continuation, a different
session, a stopped goal or missing activation evidence leaves the recovered
process result available without automatic dispatch.

Startup also checks completed engine invocations with an active goal and
a matching lifecycle. The driver records the completed lifecycle in each
managed verdict and writes its repetition metric in the same SQLite
transaction. Recovery uses that evidence at three interruption points.

- Before a decision is saved, evaluate the report using the previous budget.
- After a continue decision, reuse it and the existing turn idempotency key.
  Recheck current limits and avoid repeating a possible compaction. A pending
  continuation receipt requires reconciliation before another dispatch.
- After a terminal decision, publish the missing goal stop without dispatching.

A later startup excludes a published stop. The integration test
`TestEngineDecisionProcessRestart` suspends a child process at each boundary
and checks the next owner's decisions against its file-backed database.

During API shutdown, the reconciler closes admission for recovery observers,
cancels the reconciliation loop and both kinds of reattached transcript
observers, and waits for their callbacks before SQLite closes. Cancellation here
ends observation without signalling a runner or a web-console session.

The stale-run reconciler path uses the same drain step before deciding what to
report. A positively identified detached runner is never killed merely because
its heartbeat is older than `MaxRecoveryAge`; that threshold is diagnostic so a
control-plane restart or long provider call cannot become data loss. Explicit
cancellation and destructive maintenance retain termination authority.

## Recovery-first restart procedure

For an operator-authorized ordinary Agent Manager restart:

1. Record the original run IDs, status, session/runner identity and available
   transcript/checkpoint evidence.
2. Run `vrooli scenario restart agent-manager` (or the scenario's `make restart`).
   The control plane stages a stale replacement before stopping the serving
   instance. It preserves detached API executors and does not require Agent
   Manager to close admission or drain itself. No force flag or maintenance
   credential is needed for this ordinary restart path. Dependencies are checked
   while the old owner serves. An unavailable optional resource is reported as
   degraded instead of delaying the restart for a resource start or model pull.
3. Wait for health and startup recovery readiness.
4. Read the same run IDs and recovery events. Verify preserved session/runner
   identity, transcript progress and normal continuation. Readiness alone is
   not proof of useful recovery.
5. If a runner disappeared without terminal evidence, resolve the resulting
   `needs_review` interruption through the owner. Do not start a duplicate turn
   before reviewing effects and terminal evidence.

This preserves detached executors, not arbitrary same-process-group helpers.
It does not promise survival of host reboot or durable storage loss. Normal
stop, destructive maintenance, explicit run cancellation and standalone setup
have separate contracts; do not apply the ordinary restart exception to them.
See [maintenance and readiness](internal/PROBLEMS.md) for the retained boundaries.

## Interactive runs

Interactive runs (`ExecutionMode == interactive`, see
[interactive-runner-design.md](interactive-runner-design.md)) reuse the same
durable-transcript machinery — a cursor over the agent-owned on-disk transcript,
drained through the codec transcript parser — but their **liveness signal is the
web-console session, not a local pid**. The CLI runs inside a web-console tmux
session, so there is no `runner_pid` for the reconciler to scan.

On startup `RecoverInFlightRuns` / `handleStaleRun` route interactive runs to
`recoverInteractiveRun`, which:

1. drains the transcript from the persisted cursor (the identical drain step);
2. if a **failure terminal** was already written, finalizes the run Failed;
3. otherwise calls `SessionsService.GetSession` on the stored
   `web_console_session_id`:
   - **gone** → finalize (Complete if a success terminal was already seen,
     otherwise preserve `needs_review` with typed `interruption/crash` state);
   - **alive** → reattach the tailer from the cursor (no duplicate events) and
     let its turn-boundary idle-debounce drive true completion.

`handleStaleRun` returns early for interactive runs, so the pgid / MaxRecoveryAge
kill path never fires against a session-hosted CLI. A session that vanishes
mid-tail is caught by a background `GetSession` watcher that cancels the tail.
When the reconciler has no web-console client wired, interactive recovery is a
logged idempotent no-op — it never falsely completes or fails a run. Interactive
transcript bindings are retained in the durable run directory, so a rotated
Codex rollout is followed from the persisted session binding when the provider
exposes the replacement path. If the provider does not expose that path, the
run remains explicitly recoverable rather than silently restarting the turn.

## Manual recovery

Operators can run:

```bash
agent-manager run recover <run-id>
```

That uses the same drain-and-finalize path as startup recovery and is idempotent.

For an identified historical tool-event gap behind an already committed cursor,
the same owner supports an explicit evidence-only request:

```bash
agent-manager run recover <run-id> --transcript-from-byte <start> --transcript-through-byte <end> --transcript-sha256 <sha256> --json
```

This mode accepts at most 1 MiB and 128 self-contained Codex
`command_execution` records from the run's retained managed stdout, at complete
record boundaries behind the committed cursor. Both offsets and the exact byte
hash are required. Context-dependent message/partial-tool records and other
providers are refused before append. The receipt identifies inserted event IDs,
replayed facts and the selected source digest. Existing occurrence IDs preserve
stored evidence on repeat calls. Missing source timestamps are explicitly counted:
the inserted event records publication time, while original occurrence time stays
unknown. This mode never rewinds metadata, changes execution/lifecycle/cursors,
or reruns accounting, tool-budget or other execution hooks. It does not replace
live observer reattachment. Ordinary recovery without these options is unchanged.

## Imported session corpus

`agent-manager run import-session-corpus` adopts a bounded research corpus
from the runner session stores declared by the relevant resource manifests. It
does not expose a host path to callers and defaults to Codex and Claude Code.

```bash
agent-manager run import-session-corpus --per-month 1 --limit 24 --json
agent-manager usage reindex --tag-prefix agent-manager-imported --limit 100 --full --json
agent-manager measures select-cohort --window this_week --json
agent-manager measures cohort-report --filter-json '{"tag_prefix":"agent-manager-imported"}' --limit 100 --json
```

Selection is reproducible: within each runner/month it takes pathname-sorted
sessions, then round-robins runners with each runner's months ascending. Every
imported row records `import_source_harness`, `import_source_session_id`, and
`imported_at`; the first two form a unique identity, so repeating the command
reports `alreadyImported` instead of duplicating evidence. The response reports
selected, imported, already-imported, replayed, unreplayable, failed, and every
skip reason. A metadata-only transcript has no retained event timestamp and is
explicitly reported as `unreplayable`, never silently treated as a projection.

## Claude native fallback

For older Claude runs created before `transcript.ndjson` existed, manual recovery can fall back to the runner-native transcript under `~/.claude/projects/.../<session-id>.jsonl` when the run still has a stored `session_id`.

There is no equivalent historical fallback for Codex or OpenCode.

## Retention

The reconciler deletes run state directories for terminal runs older than 7 days.

## Workspace mapping across continuation

Each new run persists its resolved `projectRoot` and `scopePath` in its
immutable run configuration. If terminal retention has deleted that run's
sandbox, continuation creates a replacement from the pinned mapping, even when
the task has since been edited to point at another project. A new run uses the
task's current mapping. A legacy run without a saved binding cannot safely
recreate a deleted sandbox; continuation refuses before effects and asks the
operator to start a new run instead of guessing which checkout owned its
native session. The provider create retry uses one stable idempotency key for
that deleted-sandbox incarnation.

## Continuity evidence

The disposable RCL continuity canary used two active workflow executions while
Agent Manager was restarted through the lifecycle command. The positive RCL
workflow was `2218b0f2-eb7d-4750-8456-24ec2fecd9b6` (Agent Manager execution
`21e1a82c-136b-4b8c-9192-bab0b440a16c`) and the unrelated workflow was
`9bf4ffba-323b-4faf-8c52-ebe0dd3e67ab` (execution
`4fb6582d-e6b9-4457-ba2f-c9489a626172`). Both executions were rehydrated under
new run records without unknown inventory; the positive workflow was refreshed
through `RefreshWorkflow` and reported `WORKFLOW_STATUS_SUCCEEDED` with a null
error. The recovery run itself may report `needs_review` when the disposable
fixture cannot execute its local build obligations; that is an explicit
execution limitation, not permission to claim provider-side work completed.

This evidence proves restart, ownership rehydration, and durable workflow
projection for the fixture. It does not prove survival across host reboot,
provider-side rollback, or a missing durable database. Those cases remain
subject to the limitations above and require explicit reconciliation.

A subsequent tracked-mode rerun (`be99514f-d770-4c15-a9f4-2e2da0ca624c`, Agent
Manager execution `4e87e28d-a223-4db3-9a45-a77a1044338d`, runner
`5abd56a7-55dc-450d-8c6f-a35bf1673a16`) reached terminal accounting with
`accounting_complete=true`, but its sandbox inspection reported `Files: 0` and
only `.vrooli-shadowed-view-do-not-use` in the merged workspace. The assistant
therefore reported blocked validation because the physical fixture root and
shared `packages/` dependency tree were unavailable. This is recorded as
scenario-qa bug `knw-1789463027738566031`; it is provider evidence, not a
successful fixture build receipt. Until that bug is resolved, RCL canary
readiness remains conditional on the workspace-sandbox provider.

The disposable fixture now has lifecycle-owned API and UI processes, complete
health responses including the runtime build identity, and starts successfully
through `vrooli scenario setup/start --path`. Test Genie subsequently collected
receipt `20260915-093346-bb1b7947` with all 26 requested phases executed (11
passed, 14 failed, 1 skipped). The receipt is useful boundary evidence, but it
is not a green readiness receipt: the failures are fixture contract debt (for
example missing CLI manifest and template-era UI/proto obligations), not proof
that Agent Manager continuity failed. The sandbox canary still cannot use this
host receipt as proof that edits inside a path-illusion workspace were tested;
that requires a sandbox-aware Test Genie execution boundary.

RCL now also projects the assistant's typed `outcome` into its durable status:
`completed` is required for `succeeded`; `blocked`, `needs_review`, and
`failed` become failed projections with the typed outcome in `error`. Earlier
canary records that show `WORKFLOW_STATUS_SUCCEEDED` with a blocked summary
were created before this projection guard and must not be used as success
receipts.

After the fixture gained lifecycle-owned health surfaces, a new canary
(`71974206-ec22-4470-84b3-668e8a2ef3cb`, Agent Manager execution
`218ff30c-656f-471d-911e-8e50fb9613dd`) returned `outcome=completed`, with
RCL obligations and before/after checks passing. Its `manualReview=true`
policy intentionally skipped sandbox finalization and exposed a separate
read-after-disconnect gap: the RCL row stayed active until the service was
restarted and its recovery-aware `Get` reconciled the terminal Agent Manager
execution. The row then persisted `WORKFLOW_STATUS_SUCCEEDED`. This proves
the durable projection can converge after a disconnected waiter; it does not
turn the red generic Test Genie fixture receipt into a release-readiness pass.

## Planned host maintenance

The managed live Agent Manager instance serves the existing
`common.v1.LifecycleMaintenanceService` over the control plane's root-peer
Unix transport. Its standings identify the registered runtime instance. The
ordinary scenario lifecycle transport and the root-peer transport share the
admission gate and inventory but have distinct operation authority.

- `Prepare(operation_id, reason)` commits the closed revision and operation
  receipt together. Retry with the same reason and ID. Use `Drain` with the
  returned prepared revision and token for a durable checkpoint. The
  checkpoint requires settled admissions, complete physical observation, and
  zero remaining owned work and executors. A present or unknown executor blocks
  the checkpoint.
- `Status(operation_id)` discovers the exact receipt after a lost response or
  replacement process. A partial prepare can report a closed fence with unknown
  inventory. `NotFound` means this transport has no receipt for that ID.
- `Resume(operation_id, fence_token, prepared_revision)` releases the exact
  gate or returns its prior release receipt. It can abort partial preparation.
  An earlier release retry cannot open a newer fence. The coordinator owns the
  original boot ID and decision. The operation tuple is proof of matching state.

Startup automatically re-enqueues an admitted pending in-place codec-pipe
attempt only from its saved launch input, exact current task, and pinned
workspace. It also requires no prior task attachments, runner state, provider
binding, or phase checkpoint, and asks the control plane to prove the executor
absent while the dispatcher reservation is held. Legacy queued attempts without
launch evidence and attempts with ambiguous effects require owner review.
Startup reattaches or reconciles evidence for already-running executors through
the normal recovery path. Resting review rows require explicit recovery.

## Native Codex initial prompt failure

A successful goal installation can start a provider turn while two consecutive
thread reads still say idle. If a new native session fails on initial delivery,
inspect its run report and Web Console delivery events first. Reproduce it from
the repository root without asking the operator to launch another run.

```bash
python3 scenarios/agent-manager/api/internal/orchestration/interactive/testdata/native-handoff/check.py --count 12
```

This test uses the installed Codex app-server in a temporary home, an isolated
environment, a loopback model endpoint and an in-process Connect bridge.
It exercises the real Agent Manager sender and Web Console managed owner
through turn acceptance. It does not test model completion or delegated
authority. Use `--codex PATH` to select the installed executable.

Before a live recovery, verify the original run failed and inspect the task
for replacement runs and possible side effects. If the operator authorized
recovery and the source authority remains current, use the server's recovery
operation. It retains the source lifecycle claim and replay key.

```bash
agent-manager run resume-from-failed RUN_ID --json
```

An agent needs management authority for the source run and creation authority
for the replacement. Request both in one review when missing. Inspect the
returned run and its transcript. Never infer that a failed delivery response
proves no task effects, or replay a payment based on a launch error.
