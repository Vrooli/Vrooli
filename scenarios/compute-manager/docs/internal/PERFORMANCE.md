# Performance: Compute Manager

Being slow costs money here in one place: the end of a rental. Everything else only has to
feel quick.

## Budgets

The code holds to these times. They are constants or
[settings](../reference/configuration.md#compute-manager-settings), not measurements.

| What | Time | Where |
|---|---|---|
| Looking at every open rental | Every minute, and at once after a change | `COMPUTE_MANAGER_EXPIRY_INTERVAL` |
| An end that takes longer than that | 3 minutes are counted into "at most" | `endMargin` in `api/internal/rental/engine.go` |
| Trying a failed end again | Every minute | `retryEvery` there |
| The watcher ends a rental | 1 minute after its end | `Grace` in `api/internal/watch/keeper/keeper.go` |
| A server whose answer was lost | Looked for during 15 minutes | `lostAfter` in the engine |
| Comparing an account with our rentals | Every 15 minutes | `COMPUTE_MANAGER_RECONCILE_INTERVAL` |
| Another app that doesn't answer | 5 to 30 seconds, then "not known" | `api/internal/integration` |
| A review | Counts for 10 minutes | `reviewLife` in the engine |

A page never waits for the slowest source. The list shows what is known and names what
could not be read.

## Current Measurements

None on a real provider: nothing has been rented yet (OT-P2-006). Record the first real
rental here: how long it took to start, and how late the provider confirmed its end.

`make rehearsal` runs the real programs on one computer. Its times say nothing about a
provider.

## Known Constraints

- **Starting takes minutes, and that is the provider's time.** Reviews show it and count it into the price.
- **A provider may round up to a whole hour.** Then a minute saved is worth nothing, and an hour not begun is worth all of it. The price already counts whole hours there.
- **Providers limit how often they may be asked.** Comparing more often finds a stranger sooner and uses up those calls.
- **SQLite has one writer.** No transaction stays open during a call to a provider or another app.
- **Bills come hours to days late.** Nothing waits for them.

## Regression Procedure

1. `make test`, and for a change to renting or ending `make rehearsal`.
2. When something is slow, look at the request times in `make logs`: each line ends with one.
3. A rental that ended late is a fault, not slowness. Follow [the runbook](../operations/RUNBOOK.md#respond-to-a-rental-that-is-still-on-after-its-end).

## Cross-References

- [FLOWS.md](../concepts/FLOWS.md): why the order matters more than speed
- [OBSERVABILITY.md](../operations/OBSERVABILITY.md): what shows that it is late
- [TESTING.md](TESTING.md)
