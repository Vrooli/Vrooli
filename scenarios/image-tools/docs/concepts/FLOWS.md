# Follow one picture

## Choosing the right recovery action

Use the identity of the missing item to choose the recovery action. An original belongs to the library, a set of decisions to a revision, a single attempt to the queue and a delivered file to its recipient.

## Flow Inventory

| Operation | Persist before proceeding | Recovery observation |
|---|---|---|
| Bring in | Library, source and scan progress | The first assets can open during a long scan. Resuming preserves their IDs. |
| Revise | Picture, base revision and authored steps | A concurrent writer gets a conflict and can open the latest version. |
| Run | Revision, dependencies and queued attempt | Restartable work continues from a saved boundary. Completed children keep their result references. |
| Send out | Chosen revision, intended use and permission decision | A refusal explains the restriction. An allowed export returns a file with its own dimensions. |
| Move | Complete archive on independent storage | An empty installation can recover the originals and reopen an edit. |

## Flow Details

1. **Bring in** reads the selected bytes or links a configured source. Dates, albums and locations attach to an asset.
2. **Photos** pages through a date or search index. A tile opens the viewer with a return address.
3. **Edit** opens a revision. Try a suggestion, change its parameters or add an area. The strip and board present one dependency graph.
4. **Run** resolves the maker and inputs, checks policy and records the result. A result whose inputs changed remains visible for review.
5. **Send out** checks the chosen version, audience, format and metadata. A successful response carries a decision ID.
6. **Move** transfers a full archive to an empty library. Verify the original bytes, versions and group membership.

## State Machines

A [job](../../api/internal/jobs/types.go) starts queued. During admission it waits for capacity. It becomes running when execution begins. Success, failure and cancellation are terminal states. A cancellation request can leave a job canceling while its resources are released. Wait for confirmation before reporting a completed stop.

A [picture](../../api/internal/steps/types.go) keeps several revisions. The server calculates whether the chosen result still matches each step. After an upstream change, leave unrelated branches alone. Resolve an affected result before exporting. An older attempt finishing late cannot authorize a newer revision.

## Production Shape

Register handlers before starting the scheduler. Reconstruct the queue once. [Queued work and completed receipts](../../api/internal/jobs/submission.go) share the same owner, priority and activity reporting. Shutdown seals submission and waits for outstanding writers before the database closes. A replacement starts with a fresh manager.

After a terminal write succeeds, the scheduler releases its entry and captured inputs. Late readers get the stored outcome through the owner's partition. A late subscriber receives one final event. When persistence fails the manager keeps the failure visible to the waiter. See the [shutdown](../../api/internal/jobs/shutdown_test.go) and [ownership](../../api/internal/jobs/ownership_test.go) checks.

The UI can close during a run. On return, resolve the stored picture or job ID against the current owner. Never use a request timeout as evidence that the job failed.

## Maturity Ladder

Start with dependency vectors. Then interrupt a mixed run and inspect each child's history. Exercise the same behavior through the served editor. On the target host, inspect a restored original and a real download before claiming recovery or delivery.

## Deferred / Unmodeled Flows

A backup outside the installation's control can outlive a deletion. A real device and an authorized shop are still needed to verify an offline purchase, move and refund. Record the observed limits in [qualification](../internal/MATURATION-PLAN.md).

## Cross-References

See [the library](../reference/library.md), [steps](../reference/steps.md) and [permissions](../reference/permissions.md).
