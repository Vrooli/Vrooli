# Capacity model

What Vrooli means by host capacity, stated once and proved:

- `Capacity.lean` is the model. It describes intent, not an implementation. It imports the shared plan kernel (`tools/plan-kernel/Kernel.lean`) for the basis scale.
- `Vectors.lean` evaluates the model on a grid of cases and prints one JSON document.
- `vectors.json` records those examples. The Go kernel (`packages/capacity/kernel`) replays every row. The general proofs apply to Lean, and these examples check conformance in Go.
- `check.py` runs both through `tools/lean-runner`.

```sh
python3 tools/capacity-model/check.py           # prove every theorem, audit axioms, compare vectors.json
python3 tools/capacity-model/check.py --write   # rewrite vectors.json after a model change
go test ./packages/capacity/kernel/             # replay the vectors against the Go kernel
```

## The model

| Part | Definition | Go |
|---|---|---|
| Pool | One exhaustible quantity: `ram`, `cpu`, `vram` of one GPU, `disk` of one filesystem. Amounts are in the pool's unit. | `kernel.Pool` |
| Demand | What one unit of work needs, over every pool it touches. | `kernel.Demand` |
| Lease | A heartbeat promise over a grant. It holds capacity until its deadline. A lapsed lease holds nothing and is never revived. | `kernel.Lease` |
| Occupied | Live commitments plus the unattributed part of the observation, `held + max(0, observed − attributed)`. Each owner contributes at most its grant to attribution. | `kernel.Occupied` |
| Balance | The unused amount or the deficit after charging occupancy and reserve. Absent and unsensed pools have no known balance. | `kernel.Headroom`, `kernel.Free` |
| Reclaim budget | Returns pay down the deficit before making room. The minimum return is `deficit + max(0, demand − free)`. | `Balance.AvailableAfter`, `Balance.RequiredReclaim` |
| Pressure | A pool the host is already stalling for (memory reclaim, swap). Whatever it shows as free is not usable, so nothing more is granted from it. | `PoolState.Pressured` |
| Request | Rungs, preferred first; a tier; whether it may reclaim. | `kernel.Request` |
| Reclaim | Only a lease whose owner reported idle for its full grace, that is not pinned, and that gives way to the requester's tier. It steps down to its floor. | `kernel.Reclaimable` |
| Verdict | `grant` (a rung, and the leases to reclaim first), `queue`, or `deny` with a reason. | `kernel.Decide` |
| Sized | A reservation derived from evidence: a settled measurement sets it, an unsettled one can only raise the declared amount, no evidence is no size; a measurement that may not cover the whole lease is never settled. | `kernel.Sized` |
| Resident transition | A fenced idle owner may lend out part of its grant. Waking requires admission for any increase with the current grant still charged. | `kernel.IdleTarget`, `kernel.BurstDelta` |
| Forecast | Highest firm use seen in each hour of the week, where an hour's firm use is its peak for a held pool (memory, disk) and its mean for a compressible one (CPU). Firm use leaves out what gives way to deferred work: deferred work itself, and leases idle past their grace. An hour with no history has no forecast. | `kernel.Profile`, `Pool.Compressible` |
| Start | Deferred work starts when it is due, the host is not in planned downtime, the hours ahead are quiet (or its deadline is near), and admission grants it. | `kernel.Start` |

## Reading a decision

Every named pool must satisfy `reserve + occupied + demand ≤ total + returned`, even for a zero demand. A pool with 29 occupied and 22 usable has a deficit of 7. If two idle owners can return 11 between them, only 4 are available. A grant of 4 requires all 11 to be returned. A busy owner's potential return counts only in the queue prediction. Actual returns depend on the owners completing their transitions before work starts.

A resident may reduce its commitment to the smaller of its grant and its attributed use with headroom. This assumes a current measurement and an owner that blocks its next wake until the increase is admitted. A missing measurement keeps the grant. Zero requires independent evidence of zero residency. Check `BurstDelta(current, target)` with `NoReclaim` and the live lease still in the ledger. Apply the result to that same lease and snapshot. The proofs assume this protocol and do not establish sensor accuracy or owner compliance.

Lean uses natural numbers. Go rejects malformed or unrepresentable accounting at admission. A reported shortfall above `MaxInt64` saturates. Admission compares the deficit and remaining room separately, so a saturated shortfall can never create a grant. Independent Go tests cover the signed integer boundaries.

## What is proved

| Theorem | Statement |
|---|---|
| `lapsedNeverRenews`, `releasedNeverRenews` | A lease past its deadline, or released, cannot be renewed. |
| `renewKeepsGrant` | Renewal changes only the deadline. |
| `deadLeaseOccupiesNothing` | A lapsed or released lease occupies nothing. |
| `occupiedCoversRealUse` | If owners stay inside their grants and attribution is honest, real use never exceeds occupied, whichever leases have loaded. |
| `occupiedAtLeastObserved`, `occupiedAtLeastHeld` | Occupied is never below what sensing shows or what live leases hold. So it is never below `max(observed, committed)`, the rule it replaced. |
| `occupiedAtMostSum` | Occupied never exceeds the observation and every grant together. |
| `occupiedIsHeldPlusUnattributed` | Computing occupancy in the Go accumulation order gives exactly the model's result. |
| `fitBudgetIff`, `requiredReclaimExact`, `fitKeepsReserve` | The balance comparison and the minimum return are each equivalent to satisfying the full budget. |
| `grantFits` | The exact rung named by the verdict fits, with no reclaim or with the idle leases that yield. |
| `returnsConserveGrants`, `grantProtectsRetained`, `queueProtectsRetained` | Grants and queue predictions charge all other owners, retained floors, unattributed use and reserve. |
| `grantAmountsBounded` | For a grant, reported room is at most total and required reclaim is at most occupied. |
| `reclaimableIsIdle`, `yieldingRequiresPermission` | Only live, unpinned owners idle for their full grace and eligible under the tier and consent policy can be reclaimed. |
| `noReclaimFitsFree`, `noReclaimNeverQueues` | A request that may not reclaim can only use free capacity. It cannot queue on a future reclaim. |
| `queueNeedsFutureReturn`, `waitRequiresRoom` | Queueing requires a real difference in fit. A fairness hold requires that finishing queued work could make room. |
| `idleTargetBounds`, `reductionRequiresFence`, `idleReturnsOnlyUnseen` | A reduction requires a fenced wake and releases only the unseen portion of a grant. |
| `resizeBound`, `burstGrantKeepsReserve` | At the same observation, no-reclaim admission of the increase protects the full updated ledger and reserve. |
| `unsensedNeverGranted` | A request that needs an unsensed pool is never granted. |
| `pressuredNeverGranted` | A request that needs a pool under pressure is never granted, whatever that pool shows as free. |
| `unsizedNeverGranted` | A request with no size is never granted. |
| `sizedCoversPeak` | A reservation is never below the measured peak. |
| `unsettledNeverShrinks` | An unsettled measurement never lowers the declared amount. |
| `noEvidenceNoSize`, `measuredNeedsPeak` | No evidence gives no size; a size is called measured only when a measurement set it. |
| `slotPeakCovers`, `noHistoryNoForecast` | The forecast for an hour covers every sample in it; an hour with no samples has none. |
| `downtimeHolds` | Nothing starts in planned downtime. |
| `runIsAdmitted` | A deferred start is always an admission grant. |
| `deferredNoReclaimDisplacesNobody` | A deferred job that may not reclaim displaces nobody. |
| `urgentIgnoresForecast` | Near its deadline a job no longer waits for a quiet forecast. |
| `noHistoryUsesQuietHours` | Where history is missing, the configured quiet hours decide. |

## Changing a rule

1. Change `Capacity.lean`. Keep or restate the theorems it touches.
2. Add a case to `Vectors.lean` when a rule gains an input.
3. `python3 tools/capacity-model/check.py --write`.
4. Change `packages/capacity/kernel/kernel.go` until `go test ./packages/capacity/kernel/` passes.

Callers never restate a rule. `internal/capacity/projection.go` is the one place the ledger and the host snapshot are read as these types.
