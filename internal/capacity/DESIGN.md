# Capacity broker — design (`internal/capacity`)

The host has finite GPU memory, RAM, CPU and disk. The broker records who holds
what, decides who may start, and measures what was really used. This note maps
the code to the model and states the correctness boundaries specific to this
implementation. The rules themselves are stated and proved in
[the capacity model](../../tools/capacity-model/README.md) and are not restated
here. The operator's and adopter's reference is
[Host capacity](../../docs/configuration/host/capacity.md).

## One model

`tools/capacity-model/Capacity.lean` defines pools, demands, leases, occupied
capacity, admission, sizing from evidence, the forecast and the start rule for
deferred work. `packages/capacity/kernel` is the same rules in Go and replays
every vector the model prints. Nothing else in the repository decides
admission.

`projection.go` is the one place the ledger and a host snapshot are read as the
model: `sensePool` (a pool as sensed), `leaseOf` (a claim as a lease),
`FreeCapacity` (the one headroom function). A claim the ledger lists in an
active status is a live lease whatever its heartbeat deadline says: the ledger
owns expiry. `decide.go` words the kernel's answer for one pool.

## Where it sits

```
resource manifests ─> lifecycle admission ──┐
resource CLIs ──────> companion ────────────┼─> internal/capacity ─> capacity.db
scenarios, tools ───> packages/capacity ────┤        ▲
vrooli capacity ... ────────────────────────┘        │ each supervisor tick
              maintenance.ReconcileCapacity: sweep, record footprints, converge,
              usage record, idle-unload, upshift, adoption, terminal GC
```

Resource and scenario modules use `packages/capacity`; they never import this
package. The runtime supervisor runs the maintenance pass
(`internal/maintenance/capacity_sweep.go`) on its tick and is the always-on
owner. Admission, `capacity list` and `capacity reconcile` also sweep
(`MaybeSweep`, `SweepIfDue`), at most once per `sweep_interval`, and record no
footprints.
System Monitor and the steward read the ledger; the broker depends on neither.

## Admission

There is one pipeline, in two shapes:

- **Operations** (`admit.go`, `AdmitWork`): a unit of work names a tier and a
  demand over several pools. Every part is granted or none is. `planWork`
  sizes the parts and writes the requests; `decideParts` decides them.
  `ProbeWork` runs the same two steps and stops: it records no claim, counts
  no admission, takes no lock and asks no owner to step down. The public entry
  points are `packages/capacity.Broker.Admit` and `Broker.Probe`;
  `vrooli capacity run -- cmd` wraps a command.
- **Residents** (`admission.go`, `AdmitResource`): a resource's claim comes
  from its manifest's `acceleration.claim` block, sized by `sizing.go`, and
  carries a ladder of rungs to step down through. Ordinary advisory starts record a claim.
  Managed private GPU workers always require strict admission. `--no-reclaim` requires a fresh
  grant of the manifest's full preferred amount before the driver runs
  (`NoReclaimRefusal`); it is an input to that admission, not a stored claim
  property.

Both sense the host and sweep the ledger before deciding, both decide through
`DecideUnderPressure` (`source.go`), and both record through the same store.
Every denial carries the model's reason in `Verdict.Refusal`: unsized,
unsensed, pressured or insufficient. For RAM, a pool under pressure grants
nothing: the reading is memory PSI against its setpoint, with swap occupancy as
the fallback when PSI cannot be read.

Reclaim steps an idle claim down its ladder (`escalation.go`, `actuator.go`).
`Actuate` runs the target's declared `DegradeProfile.Apply` verb with
`{label}` replaced by the chosen rung, through the `ApplyExecutor` seam
(`CmdExecutor` runs `resource-<owner> <verb> <argv>`). A failed callback leaves
the claim unchanged. A claim with no lower rung keeps everything
(`reclaimFloor`) and is only reported; nothing stops an owner. `AdmitReclaim`
plans only the exact claims named in `Verdict.ReclaimTargets` and turns the
grant into a denial unless the callbacks freed at least `ReclaimBytes`.
Reclaim runs only when the `enforce` lever is `on`; `advisory` records and
reports the same plan, and `off` skips resource admission.

Admission uses the budget from `kernel.Headroom`. It preserves the deficit
when a pool is over capacity. A callback must cover the deficit and the new
demand. Operations then sense and decide again with reclaim disabled.
The broker writes a step only against the originally planned generation.
A callback that returns to a different worker cannot debit its grant. A
successful restart from a zero-memory step may instead have completed an
independent full GPU admission. The actuator verifies that replacement
read-only and credits no released bytes.

## Leases, holders and activity

A claim has three independent facts:

- **Liveness**: `heartbeat_deadline_at`. Operations renew at a third of
  `OperationLeaseTTL`. A resident start is kept alive by
  `WithResourceAdmission`, which renews at a third of the claim's TTL and hands
  residency to the resource's companion when the start completes; after that
  the sweep renews a resident while its processes are observed on the GPU. A
  resident expires only on a fresh, complete proof of absence (`sweep.go`).
  A verified stop releases the owner's claims
  (`ReleaseResourceAdmissionAfterStop`); a restart or a failed start does not.
- **Holder** (`holder.go`): the process that holds the lease, as PID namespace,
  PID and start token. GPU processes in the holder's process tree are
  attributed to its claims. The public broker records the calling process; a
  shell-out owner passes `--holder-pid`.
- **Activity**: reported by the owner of the work, never inferred from age or
  utilisation. Idle dwell starts at the last active instant (`IdleSince`,
  `LastActiveAt`); repeated idle reports and heartbeats do not restart it.

A claim's tier, `protected`, `yield_when_idle` and `idle_grace` are the model
lease's `Tier`, `Pinned`, `Yields` and `Grace` (`leaseOf`); the `idle_yield_floor`
lever is the model's yield floor. The model owns which idle claims give way.

Three passes move residents without a request. `RunUpshift` steps an idle,
degraded claim back up when free headroom clears `upshift_headroom`.
`RunIdleUnload` steps a claim idle past its `idle_unload_ttl` (or
`default_idle_unload_ttl`) down to its floor. Both actuate only under
`enforce=on` and respect `degrade_debounce`. `AdoptObservedResidents` creates
the claim for an observed GPU consumer whose manifest declares a claim block
and which holds none.

### Fenced resident demand

`ResidentBudget` verifies a single GPU work budget whose declared alternatives
require no device memory. Older controllers sometimes sized a CPU or unloaded
step from an observed GPU footprint. Only an exact two-step grant matching the
owner declaration and stored floor qualifies for that compatibility path.
The floor still binds every reduction. A degraded record cannot authorize GPU
work.

The private edge serializes the last completion with the next first request.
`SetResidentDemand` returns `PendingIdle` when the worker is eligible to return
memory and its current measurement is incomplete. The grant stays intact and
the next renewal checks the same placement and activity again. A successful
measurement, a protected grant or an already binding floor ends the retry.

Only a drained, unprotected, yielding owner with a current
complete measurement can use `kernel.IdleTarget`. The original budget remains
in `preferred_bytes`. `kernel.BurstDelta` is the amount an incoming request
must buy back under the same lock that serializes job admission. No work is
forwarded until the activity, amount, change time and generation commit
together. A full grant needs only the generation-checked activity write.
Ordinary activity reports leave the amount alone. A strict managed restart
of the same single-budget profile revalidates only the missing amount. It
keeps the original claim in the decision. A zero increment still fails when
the pool is already over budget.

This proof boundary depends on exclusive routing, live process identity,
accurate sensing and an unchanged grant from observation to commit. The
[edge](../../packages/capacity/activityedge/README.md) owns process and bridge
verification. The [model](../../tools/capacity-model/README.md) covers the
arithmetic. SQLite tests cover the race between an idle worker resuming and
a new job requesting the same bytes.

## Measurement and sizing

The sweep attributes each GPU process to at most one active claim on its GPU
(`reconcile.go`), by exact normalized identity or by holder ancestry, and
records the claim's observed bytes with `RecordObserved`, which does not bump
the generation. `observed_peak_bytes` decays by `observed_peak_halflife` and is
telemetry only. Admission joins the exact process sample for its own GPU
snapshot to the claim ID and generation under the admission lock. The
ten-second sensing budget includes the probe and lock queue. An aged sample is
retried, then refused. An unidentified process can prevent a complete owner
measurement without invalidating independently assigned bytes. Only the latter
overlap a grant. A later sweep cannot supply attribution for an older snapshot.
Read-only projections use the same assignment. Stale and future telemetry earns
no overlap. Driver-reserved bytes are separate from observed use.

A declared zero-byte CPU or unloaded placement is a postcondition. Positive
GPU measurements show placement drift and remain in observed consumption.
They cannot turn a CPU rung into a VRAM reservation.

`capacity_footprints` keeps the measured high-water mark of each resource
configuration: resource, rung, footprint-scaling tunables key and GPU. The
maintenance pass is its one writer (`Sizer.Resolver`), and terminal-claim GC
does not touch it. A sample becomes a footprint only after the claim has held
its amount for `degrade_debounce`, measured from `amount_changed_at`, which
heartbeats and activity reports do not move; right after a rung change the
process is still unloading or loading. A seed and a measurement never mix in
`RecordFootprint`: the first measurement replaces a seed row outright, and a
seed never changes a measured row. Older binaries wrote claim amounts as
seeds, so a row whose peak equals its rung's declared amount is ignored by
sizing and marked `seed-equal` by `footprint list`.

`sizing.go` derives each rung of a resident's ladder with `kernel.Sized`:
declared is the manifest amount, peak is the footprint of exactly that
configuration, and the evidence is settled at `sizing_settle_samples` samples.
Admission, adoption, the companion's claim path, fit, the claim view and
reconciliation all read that one ladder. A configuration that cannot be
identified keeps the declared amounts and says why. A claim without a profile
is rung `preferred` or `floor`; an amount the declared ladder lacks is
`dynamic`. An owner that names its own rung (Ollama's model reservations) is
sized by `SizeOwnerRung`.

Live residents converge (`converge.go`): `ConvergeResidents` runs after each
sweep, and re-admission applies the same `convergeTo` rule. A claim grows to
its sized amount at once and shrinks only once its owner has been idle past its
grace. Growth needs no admission, because the use is already attributed and
occupied. A convergence keeps `amount_changed_at`, since the claim stays at its
rung. Ordinary resource companions report
presence and activity. An owner with variable model residency may request
a measured correction under its synchronization lock. The broker verifies
same-device process identity and generation and permits idle reductions only
for dynamic grants with complete readings and no pending reservation.
When a model server retains other workers after a named placement departs,
the locked model inventory must exclude every matching profile label. The
broker can then return the remaining usage to dynamic accounting when the
owner is idle and the named placement has held its budget for at least
the grace interval. The clock starts at admission or the last size change,
so work on other models cannot renew a departed placement. This also
applies to a degraded placement. The correction
preserves the claim identity and cannot authorize a future load.

Operation RAM is measured through the holder (`operation_memory.go`). Each
sweep reads the resident memory of the holder's descendants on Linux. A direct
child, with everything under it, belongs to the most recent live RAM claim of
that holder created at or before the child started; the holder itself and older
children belong to nothing, so attribution may undercount and never
overcounts. Measured use becomes the footprint of the owner family at rung
`operation`. That evidence is only a lower bound, because the work may run in a
daemon, a transient unit or a resource server, so `MeasuresCompletely` keeps it
from ever settling: it raises the caller's amount and never lowers it. Other
platforms measure nothing, and CPU claims are never measured.

## The usage record

Every maintenance pass folds one reading of each pool into its hour (`usage.go`,
table `capacity_usage`): occupied and firm use as peak and mean, and the peak
held. Firm use leaves out what deferred work holds and what claims idle past
their grace would give back. An hour's firm use is its peak for memory and its
mean for CPU. Admission answers are counted per hour by owner family, tier and
answer (`capacity_admissions`). `vrooli capacity usage` shows them.

## Consumers

`consumers.go` answers who is using the machine, with or without a claim. The
host already places every scenario service, resource component and agent
session in its own unit, and the kernel accounts memory, CPU time and tasks per
unit, so the view reads that accounting (`HostScopes`, through `platform-go`)
and walks no process table. `Consumers` joins two readings with the active
ledger: memory is split into what cannot be dropped and file cache, CPU is the
rate between the readings, and a claim sits on the unit its holder runs in (a
resident claim with no recorded holder, on its resource's scope). Nothing is
recorded and no unit is judged: use without a claim is already counted as
occupied, and task and memory ceilings belong to the containment safeguard.

## Deferred work

`deferred.go` (`StartDeferred`) applies the model's start rule, where a job asked
for now skips only the forecast; `Forecast`
reads the usage record as the highest firm use for the hours of the week a run
touches, and leaves a pool out when any of those hours has no history, where
the `quiet_hours` lever decides. The queue is `packages/capacity/schedule`, run
by the runtime supervisor.

## Disk

Disk jobs (`disk_job.go`) reserve a peak on every filesystem a job writes, for
the life of the job, against the `disk_floor` lever (default
`DiskJobFloorBytes`). Owners name no floor; a request's floor can only raise
it. Metadata-class jobs use a fixed 8 GiB floor and a 64 MiB peak bound. Disk
admission keeps its own arithmetic and is not read through the kernel. The
`capacity_disk_reservations` table remains in the schema and nothing reads or
writes it.

## Levers

Every threshold is a row in `capacity_policy`, read and set through
`vrooli capacity policy`. `enforce` says what a host does with verdicts;
`DefaultPolicy` is `advisory`, and this host runs `on`.

## Correctness boundaries

### What the admission lock covers

The admission lock (`capacity.db.admission.lock`, `LockAdmission`) serializes
decisions that spend shared capacity: every operation admission, a strict
`--no-reclaim` or claim-reusing resource admission, adoption, and disk reserve
and extend. It covers the ledger read, the decision and the write. Sensing runs
before it; `SenseThenLock` senses again if the reading aged past
`MaxAdmissionSensingAge` while queued. The lock is never held across reclaim
callbacks: `AdmitWork` drops it, asks the owners, then decides again under the
lock from free capacity alone. Disk heartbeat and completion take only the
SQLite writer transaction. Terminal-claim GC deletes in bounded chunks
(`gcTerminalChunkRows`, `gcTerminalBudget`).

### Dead-owner and lapsed-lease release

`ExpireStaleClaims` expires a claim whose holder process is gone, a zombie or
has a different start token. Only a holder recorded in this process's PID
namespace is probed; an unreadable probe is "not gone"; a claim with an
unresolved residency transition is left to that transition. Disk leases lapse
on their heartbeat deadline whatever the process is doing:
`settleLapsedDiskLeasesTx` closes them as `reconciled` with cleanup unverified,
inside admission, the expiry pass and the disk verbs. A lapsed lease is never
revived (`ErrDiskLeaseLapsed`); its live owner may still complete it.

### Absence observation freshness

A GPU process probe proves absence only when both probes report `ok` and the
`gpu_processes` provenance time is nonzero, not later than the evaluation
clock, at most `DefaultHeartbeatTTL` old, and not before the claim's creation,
update, heartbeat or last active time (`gpuProcessAbsenceProblem`). Anything
else defers resident expiry and zero sampling. Operation lease expiry is
independent of absence.

### Atomic absence proof

Resident expiry and zero sampling need an `AbsenceProof` carrying the captured
generation and probe time. `ExpireStaleClaims` and `RecordObserved` check it
against the current row inside their write transaction (`validFor`), each
candidate with a fresh clock. A row that appeared after the probe has no proof
and cannot expire. Conflicting canonical owner identities are refused before
any ledger lookup, in matching and in adoption.

### Reclaim cohort preservation

`EnforceReclaim` plans only the claims `Decide` named, so actuation never
substitutes another owner or GPU. `PlanEscalation` actions carry the planned
generation, and the actuator re-checks that the claim is still live, idle and
unprotected at that generation before each callback.

### Canonical native GPU wire identity

A VRAM claim with no GPU index is GPU 0. The claim view
(`internal/app/capacity/service_viewclaim.go`) writes it as `gpu_index: 0`;
RAM and CPU claims carry no GPU.

### Opened ledger identity and operation heartbeat write authority

`NewSQLiteStore` fixes the ledger's absolute, symlink-resolved path before
opening it (`:memory:` stays special), and the admission lock uses the same
identity (`AdmissionLockPath`). Heartbeat, resident expiry and zero sampling
first take SQLite write authority with a no-row UPDATE
(`acquireClaimWriteAuthority`) and only then read the clock, so a write queued
behind another writer never decides on a stale time.

### Storage and test isolation

The ledger is `<runtime-home>/state/capacity.db`: SQLite, one connection, WAL,
`withRetryableTx`, its own `SchemaVersion`. Under `go test`,
`ResolveConfiguredDBPath` refuses to open the default ledger unless `DBPath` or
`HomeDir` is set.

## Known gaps

- Activity that arrives while an owner's degrade callback is running is not
  atomic with the unload.
- RAM and CPU use is not attributed to claims without a holder; those claims
  count in full while held.
- Operation RAM can be lowered from evidence only when its work is contained
  in a scope with a memory peak, as `platform.ContainedCommand` (`packages/platform-go`) creates;
  `vrooli capacity run` and deferred commands are where that would attach.
- Disk admission is not read through the kernel.
- A GPU is named by index in the ledger; the model names it by UUID.
