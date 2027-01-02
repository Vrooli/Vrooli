# Capacity broker

`packages/capacity` is the public adapter for scenario and resource Go modules
that cannot import the repository's `internal/capacity` package. It opens the
shared SQLite ledger, collects host capacity through an injectable source, and
uses the repository-owned `Decide` policy for RAM, CPU, and VRAM claims.

The broker serializes admission across processes that open the same SQLite
ledger, using a per-ledger OS lock before SQLite schema initialization and
around stale-claim cleanup plus the read-decide-write admission sequence.
Separate ledger paths use separate locks. The lock identity canonicalizes an
existing ledger or its existing parent directory when the ledger is new.
It provides renewable operation leases and stale-claim cleanup, with explicit
grant/degrade/queue/deny verdicts. It deliberately does not implement a second
policy, and nothing stops an owner: a lease gives capacity back only by
stepping down its own ladder. The public broker, strict no-reclaim control-plane CLI,
resource lifecycle, and operation reservation paths use the same canonical
ledger lock. No path holds it across reclaim callbacks.
Direct ledger writers that bypass admission remain outside that guarantee.
Sensing, locking and ledger errors are returned as errors; a non-grant verdict
without an error means an evaluated capacity refusal that a scheduler may retry.

`Broker.Probe` asks the same question as `Admit` without acting on the answer.
It plans and sizes the work and decides every part with the same code, then
stops: it records no claim, counts no admission in the usage record, asks no
owner to step down, and holds no lock. For the same work on the same host the
two give the same answer, except that a probe cannot see what another
admission takes between the calls, so it is for planning around work that is
not yours to start. Its `Verdict` is a grant when every part fits; a positive
`ReclaimBytes` then says the work fits only once idle claims step down, and
`Enforce` ("on", "advisory" or "off") says whether `Admit` would do that
(`Verdict.Reclaims`) or only report it. A refusal carries `Refusal`
("unsized", "unsensed", "pressured" or "insufficient") beside its `Reason`.
`HostBroker` offers `Probe` and `ActiveClaims` too. A model that is already
loaded is part of what the host senses, so a caller that serves it should check
the claim its owner already holds (`ActiveClaims`) before probing for it again.

Operation leases and disk leases expire after `OperationLeaseTTL` (15 minutes)
unless renewed through `RenewableLease.Heartbeat` (or the disk lease's
`Heartbeat`); `RecommendedLeaseHeartbeatInterval` is a third of it. Use these
instead of a private TTL. Renewal is conditional on the captured claim
generation and cannot recreate an expired, released, or superseded claim.

Every claim the broker creates records the calling process as its holder.
Callers pass nothing. If that process dies without releasing, the ledger
expires the claim at the next sweep instead of waiting for the TTL. GPU
processes that the holder runs, directly or through children, are attributed
to its VRAM claims, so those claims are sampled. Hold the lease in the process
that does the work, or in its parent.

For production RAM admission, `NewBroker` reads fresh Linux memory PSI and
uses the `substrate/SB20` threshold resolved by `internal/setpoint`. PSI at or
above that bar denies RAM admission (refusal `pressured`). A known below-bar
sample switches off the swap-occupancy reading; the RAM fit and ledger checks
still run. If PSI is unknown, swap occupancy at or above
`swap_pressure_threshold` is the conservative fallback. An active setpoint that
cannot be resolved denies as `unsensed`. Injected
`NewBrokerWithSource` brokers do not read the real host pressure sensor; tests
can provide an explicit pressure reading.

All resource capacity adapters use the shared `companion` verb dispatcher for
label validation and the `capacity degrade --to <label>` / `capacity upshift
--to <label>` contract. The resource tier has one domain-specific degrade
implementation, Ollama's VRAM-aware planner; Whisper, Reranker, Kokoro, Kyutai
STT, and speaker verification delegate their step dispatch to the shared
companion verbs.

Companion safety contract: only a successful, well-formed ledger list can
establish no claim exists. Unknown/error/ambiguous lists skip all mutations and
are not cached as empty. Runner and request-edge Reporter share exact resource
owner, VRAM, GPU and active-status selection; duplicate matching rows are refused.
A successful claim/resize/heartbeat response supplies the validated current
identity/generation for an immediate activity report. Release never reports
activity; mutation errors or malformed responses skip subsequent activity.
A list snapshot and mutations can still race external writers: CAS rejection
remains fail-open and retries on a later real observation; no identity guessing
or compatibility payload fallback is allowed.

The selector validates the existing owner-kind enum (resource/scenario/op) and
resource-kind enum (vram/ram/cpu). Unknown enum values are malformed evidence,
not legitimate foreign rows; they cannot authorize a new claim. Known foreign
rows remain valid and are ignored by exact resource/VRAM/device selection.

`Broker.Admit` reserves a `Work`'s whole `Demand` under its interactive,
service or batch tier, or none of it. `AcquireScoped` also owns the connection
and heartbeat lifecycle, and `Run` wraps a function in one scope.
A `Scope` cancels work on renewal loss, but retains its claims until the caller
has reaped the worker and explicitly calls `Release`; cleanup is independent of
request cancellation and failed releases may be retried.

Disk-producing scenarios use `DiskJobAdmitter.ReserveDiskJob` to atomically
reserve each canonical filesystem peak for the full durable job lifetime. Leave
`DiskJobRequest.FloorBytes` unset: the ledger holds every ordinary job to the
host's `disk_floor` policy lever (`DiskJobFloorBytes` is its default), and a
metadata-class job to the metadata floor. An owner that shows or plans headroom
reads the current floor with `Broker.DiskFloor` instead of keeping a copy. The
owner can read `GetDiskJob` and `ListDiskJobs` receipts scoped to its owner ID.
After a crash, `ReconcileDiskJob` accepts explicit process-stop and cleanup
evidence, then the shared store independently checks that the recorded process
identity is gone before releasing the reservation. This receipt path does not
grant admission; new work still requires `ReserveDiskJob`.

When an active operation is recoverable after its producer exits, owners may
use `DiskJobReattacher.ReattachDiskJob` with the exact owner, stable job ID and
lease ID. The capacity store independently verifies that the previous PID and
start identity are gone, rotates the private capability to the current process,
and preserves the active reservation and path evidence. This does not release
or re-admit the job; the owner must reconcile its operation state before it
continues or completes the same lease.

An expired reservation cannot be reattached as active capacity. An owner that
has verified its scratch ownership can use `ReattachDiskJobForCleanup` after
the previous producer has exited; a lapsed receipt stays lapsed and the handle
can only attest cleanup through completion. New writes require new admission.

Terminal `actualDeltaBytes` reports the filesystem available-byte decrease
since reservation and may include unrelated host activity. Receipts label this
as `filesystem_available_bytes_decrease`; use the owner-supplied monotonic path
samples for job-attributed evidence, and report both measurements separately.

`DiskJobPath.DockerRootDir` binds a pre-provision reservation to the Docker
daemon's authoritative storage root, before a volume or container exists.
Callers can type-assert the optional `DiskDockerPathSampler` interface to use
`SampleDockerPath` with the same selector when they have a repeatable byte-count
method for that root. Prefer exact Docker mount and upperdir selectors for
per-path samples once those paths exist. Ordinary `DiskJobLease` implementers
do not need Docker-specific methods.

`UseGate{Root: collectionRoot}` protects model artifacts independently of RAM
accounting. Readers call `Acquire(id)` and installers/removers call
`AcquireExclusive(id)`. All processes must use the same collection root and ID.
The lock files are never unlinked by artifact removal, and the operating system
releases a crashed process's ownership. Warm workers hold both artifact-reader
and memory ownership through residency; per-operation CPU/GPU claims end after
worker execution/reap. Music Tools and Image Tools share the scope lifecycle.
