# Deferred-work queue

`packages/capacity/schedule` is the host's queue for heavy work that does not
need to run now. A job is submitted once and starts by itself when the host has
room, off-hours by default, adapting to how the host is actually used.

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
the earliest start, and reusing a terminal job ID all advance it. Only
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
- `NotBefore`, an optional `Deadline` (near it the forecast no longer holds the
  job back), `NoReclaim`, `Tier` (batch by default).
- `SelfAdmits`: the work takes its own claims. The queue asks
  `Broker.Start(..., admit=false)` and holds no claims for it.
- An optional `Command` (argv, dir, explicit env), run by `CommandExecutor`
  (kind `command`). Command jobs run one per batch.
- Batching by kind, owner, model affinity and batch key; `ModelDwell` prefers a
  model that is still loaded.

`Series` names jobs that are the same work. Once completed runs exist for a
kind, owner and series, the longest of the last `MeasuredRuns` (5) actual run
times replaces the estimate both in the start question and in the seconds
budget. The longest, not the mean, because a run that is longer than asked for
overlaps work the forecast did not plan for. A job with no series is measured
by its own estimate only: one owner's jobs need not resemble each other.

The ID is the idempotency key: submitting an ID that is waiting or running
returns `ErrJobExists` with its state; a finished job's ID may be submitted
again and replaces it (its runs stay on record).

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
  attempt, any other status is a failed attempt.

A command stopped by its runner is left leased; when the lease expires the job
is leased again with its attempt counted.

## Runners

One database (`DefaultPath`: `~/.vrooli/state/capacity-schedule.db`) serves
every runner; each runner names the `Kinds` it runs.

- The runtime supervisor runs `kind=command` jobs (internal/app/capacity
  `RunDeferredQueue`); `vrooli capacity queue run [--once]` runs the same loop
  in the foreground. Operators use `vrooli capacity defer`, `queue` and `run`;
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

## Schema

`SchemaVersion` is 2. An older database whose tables are all empty is rebuilt;
one that holds rows is refused rather than guessed at. A newer version is
refused.
