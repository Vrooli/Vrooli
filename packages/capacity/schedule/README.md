# Deferred-work queue

`packages/capacity/schedule` is the host's queue for heavy work. A job is
submitted once and starts by itself when the host has room: in a quiet spell by
default, at a chosen time, or as soon as it fits.

The queue never decides whether a job may start. It asks the capacity model's
start rule, `capacity.Broker.Start` (packages/capacity), which answers *run* or
*hold* with a kind and a reason:

| hold        | meaning                                                                |
|-------------|------------------------------------------------------------------------|
| `notDue`    | before the job's NotBefore                                             |
| `downtime`  | planned downtime is on; nothing starts                                 |
| `busyAhead` | the usage forecast (or quiet hours, with no history) says the run would collide with other work |
| `noRoom`    | the demand does not fit now (a reclaim may make room later)            |

A hold is recorded on the job (`Hold`, `LastReason`), uses no attempt, and is
asked again on the next tick.

`Store.Reschedule` moves waiting work without replacing its identity or run
history. Selection and broker admission happen outside the lease transaction.
The scheduler checks each selected job’s generation before applying a grant
or a hold. If any job changed, the whole decision is discarded and the
broker lease is released. The next tick evaluates the eligible jobs again.

The SQLite `leases` column is a generation counter. Taking a lease, changing
the earliest start and starting a repeating job's next round all advance it. Only
`Attempts` measures charged attempts. Runners should use the claim returned
by the current lease to heartbeat or finish work.

```
Submit ──> Store (SQLite: jobs, runs, model dwell)
              │
         Scheduler.Tick: reap expired leases ─ ready(kinds) ─ budget/share gates
              │          ─ measured run time ─ group ─ rank
              ▼
         Admission.Start ──> Broker.Start(Deferred, admit)   run | hold(kind, reason)
              ▼
         Executor (CommandExecutor, or an in-process executor)
              ▼
         Complete | Defer (TryLater gives the attempt back) | failed attempt
```

## A job

- `Demand` (`capacity.Demand`: RAM, CPU, VRAM, GPU) and `Estimate.Seconds`, the
  expected run time. Every job names at least one pool; an unknown size is not
  zero, and the start rule needs it to ask whether the hours ahead are quiet.
- `Start`: `quiet` waits for a quiet spell, `at` for a time, and `now` for
  neither. None skips the check for room.
- An optional `LimitSeconds`: the run is asked to stop, then stopped.
  `Store.SetLimit` moves it, also while the job runs.
- `AskedByKind`: work an agent asked for starts only while the `agent_tasks`
  lever is `on`.
- `NotBefore`, an optional `Deadline` (near it the forecast no longer holds the
  job back), `NoReclaim`, `Tier` (batch by default).
- `SelfAdmits`: the work takes its own claims. The queue asks
  `Broker.Start(..., admit=false)` and holds no claims for it.
- An optional `Command` (argv, dir, explicit env), run by `CommandExecutor`
  (kind `command`). Command jobs run one per batch, and batches run side by side
  (`SchedulerConfig.Parallel`) when the broker admits both. A large job that
  does not fit holds back smaller ones only as far as the capacity model allows.
- Batching by kind, owner, model affinity and batch key; `ModelDwell` prefers a
  model that is still loaded.

`Series` names jobs that are the same work. Once completed runs exist for a
kind, owner and series, the longest of the last `MeasuredRuns` (5) actual run
times replaces the estimate both in the start question and in the seconds
budget. The longest, not the mean, because a run that is longer than asked for
overlaps work the forecast did not plan for. A job with no series is measured
by its own estimate only: one owner's jobs need not resemble each other.

The ID is the idempotency key, and it is remembered for good: submitting it again
returns the first record, also after the job finished. `DropDetails` removes the
command, environment and checkpoint of jobs that finished `DetailsKept` (90 days)
ago, never the ID or its outcome. `Store.SubmitNext` runs known work again on purpose.

`Store.Cancel` ends a job in any state, and its runner stops the work within
seconds. `Store.Withdraw` ends it only while it waits, so work can move to
another computer without running twice.

## Policy

`Mode` is `off` (nothing runs), `passive` (only interactive-tier jobs) or `on`.
Rolling-hour budgets (`MaxSecondsPerHour`, `MaxJobsPerHour`,
`MaxModelLoadsPerHour`) and `MaxSharePerOwner` bound background work; when the
host has room is the start rule's question, not the policy's.

## Commands

`CommandExecutor` runs a command job:

- in its own process group (Unix) or Job Object (Windows); when the runner's
  context ends the tree is signalled, then killed after `KillGrace`;
- with the runner's environment, the job's env, and `VROOLI_CAPACITY_DEFERRED=1`,
  `VROOLI_DEFERRED_JOB_ID`, `VROOLI_DEFERRED_ATTEMPT`;
- appending stdout and stderr to `<runtime home>/logs/deferred/<job-id>.log`
  (`DefaultLogDir`);
- exit 0 completes, exit 75 (`ExitTryLater`) waits again without using an
  attempt, any other status is a failed attempt;
- a failure is typed: `out_of_memory` from the unit's own kernel record on Linux,
  `out_of_gpu_memory` from known CUDA and Metal messages, `time_limit`,
  `lease_lost` or `command_failed`. What cannot be told stays untyped;
- the most memory, graphics memory and CPU a run used is recorded with it where
  the host can measure them.

A command stopped by its runner is left leased; when the lease expires the job
is leased again with its attempt counted.

## Runners

One database (`DefaultPath`: `~/.vrooli/state/capacity-schedule.db`) serves
every runner; each runner names the `Kinds` it runs.

- The runtime supervisor runs `kind=command` jobs (internal/app/capacity
  `RunDeferredQueue`); `vrooli capacity queue-run [--once]` runs the same loop
  in the foreground. Operators use `vrooli capacity defer`, `queue` and `run`,
  and System Monitor offers the queue to a person's other computers;
  see docs/configuration/host/capacity.md.
- Agent Manager runs its run annotations in process
  (scenarios/agent-manager/api/internal/annotationscheduler).

```go
store, _ := schedule.NewStore(ctx, schedule.Config{})
broker, _ := capacity.NewBroker(ctx, "")
admission, _ := schedule.NewBrokerAdmission(broker, schedule.DefaultOwnerPrefix)
scheduler, _ := schedule.New(schedule.SchedulerConfig{
    Store: store, Policy: schedule.Policy{Mode: schedule.ModeOn},
    Admission: admission, Executor: executor, Kinds: []string{"embed"},
})
go scheduler.Run(ctx) // or scheduler.Tick(ctx) for one pass
```

## Upgrades and rollback

Every runner uses the same SQLite v2 queue. The [schema](schema_history/v2.sql)
defines both a new queue and the columns checked on open. Writers add only
the [known extensions](schema.go) absent from earlier v2 queues. Older
writers name their columns, so nullable additions and additions with safe
defaults preserve their inserts. A missing original column, changed type or
default, extra required column, trigger, foreign key or new uniqueness
constraint stops the open before any column is added. Only an empty v1 queue
can be rebuilt. Unknown versions and unstamped databases with existing tables
need inspection.

`vrooli version --state-format` lists `capacity-schedule`. Its descriptor covers
the DDL, command JSON, timestamp and job ID encodings, and stored vocabulary.
The queue is external to root restore even though its file lives under the
runtime home. Replaying a snapshot could rerun completed work or erase a
submission that arrived after capture. Both normal and forced rollback leave
the queue at its latest committed state.

`OpenTasks` checks the queue in a read-only transaction without adding columns
or creating a missing database. Install and go-back check for running jobs
and jobs due through the next hour, including the exact cutoff. Unknown
states and malformed waiting times make the check inconclusive. The check
does not reserve the queue, so avoid submitting work during the switch.
