# Recovery controller

Storage Manager has two separate cleanup paths:

- Retention runs on its schedule and keeps declared owner budgets true.
- Recovery responds to pressure and restores a free-space target.

Recovery is server-owned. `storage-manager cleanup run` returns a run id as
soon as the controller accepts the request. Use `storage-manager cleanup wait`
once to wait for the terminal result; do not start a second run while the
first run holds the host lock.

## Read the last measurements

Use `storage-manager storage status --json` to read the latest saved census.
Check its observation time, coverage and confidence. Reading status does
not start another filesystem walk.

A closed accounting identity can include a device residual. Check
`scan_coverage.complete`, pruned directories, unreadable paths and
`STORAGE_DEVICE_RESIDUAL` before claiming complete coverage. Overlap
warnings summarize each declaration pair with a file count, bytes and
one example. Only the winning entry receives the bytes. Summing warnings
double-counts files that matched three or more declarations.

Use `storage-manager storage budget-status --json` to inspect owner budgets.
The completed cycle and current progress are separate. While a cycle is
running, the completed entries describe the previous observation. Check
`incomplete` and errors before interpreting a zero. Sort by `duration_ms`
to find expensive walks.

On Linux, compare logical `used_bytes` with `single_link_allocated_bytes`
where reported. The latter measures blocks in single-link regular files.
Sparse files and shared stores can make the two numbers differ substantially.
Neither predicts recoverable space. Parent and child entries may overlap.
Use the owner's retention rules and compare available filesystem bytes
before and after a run, including concurrent growth.

## Control loop

```mermaid
sequenceDiagram
    participant S as Pressure sender
    participant C as Recovery controller
    participant L as recovery.lock
    participant P as Rung provider
    participant D as Recovery ledger
    participant E as vrooli-events

    S->>C: report band, rate, trigger
    C-->>S: run_id
    C->>L: acquire host lock
    loop until target or boundary
        C->>P: select one bounded batch
        P-->>C: candidates
        C->>P: re-stat and delete batch
        P-->>C: receipt
        C->>D: record action and free-space change
    end
    C->>D: record terminal run
    C->>E: publish recovery.completed
    C->>L: release lock
```

The controller reads free space before every batch and stops when the target
is met, the current rung has no budget, the operator line is reached, or an
error prevents safe continuation. It does not run a complete census before
the first deletion. Census snapshots remain an attribution and reporting
surface.

The default target is 20% free space. Local measurements exclude privileged filesystem reserves, matching df. A caller can specify another target. A floor breach bypasses normal pressure
debounce and cooldown. Batch limits, provider safety tiers, containment,
protected patterns, and re-stat checks remain active for every trigger,
including `manual`.

Under pressure the standard 72-hour profile uses the declared six-hour floor for direct directories named `go-build` followed by digits within `go-work-dirs`. Two interrupted Image Tools scale tests (`TestImageToolsBrowser` and `TestLibraryFolderRecovery` with Go temp suffixes) qualify at the same floor only when a complete walk finds the synthetic frame, catalog database and exclusively expected fixture paths. Apply repeats the walk and checks activity again. Model downloads, unknown contents and other temporary entries keep their normal age. The newest descendant and active process checks still apply.

Scheduled retention locks each built-in pruning pass across selection and removal. Entries with an owner reclaim operation keep the lock across measurement, request and readback. Pure alarm measurements run without the deletion lock and can stop during lifecycle maintenance. An interrupted measurement reports incomplete and cannot authorize reclaim.

## Rungs and authority

R0 admits providers with the `safe` tier. R1 admits providers with the
`regenerable` tier and a valid regenerability proof. R2 admits an owner entry
only when its declaration is regenerable and has a byte or age budget. The
operator line separates these autonomous rungs from conditional providers.
R3 requires a host-local standing approval and the privilege broker.

An approval names a provider and subject constraints. It never grants access
to arbitrary paths, Docker volumes, or commands. See
[`RECOVERY-LADDER.md`](RECOVERY-LADDER.md) and
[`../reference/standing-approvals.md`](../reference/standing-approvals.md).

## Inspecting a run

For a local manual run, omit both pressure measurements. The server reads
the filesystem directly. Reconstructing capacity from a rounded percentage
can shift the target by tens of GiB. The example below applies authorized
providers. Add `--dry-run` for a preview. Omit that flag entirely to apply.

```bash
storage-manager cleanup run --trigger manual --partition / --target-percent 20 --json
storage-manager cleanup wait --run-id <run-id> --json
storage-manager cleanup history --limit 20 --json
storage-manager storage writers --top 10 --json
storage-manager storage infra-health --json
```

Recovery rows store integer byte counts, files removed, duration, free space
before and after, authority, and the terminal stop reason. Consumers must use
these typed fields instead of parsing audit messages.
