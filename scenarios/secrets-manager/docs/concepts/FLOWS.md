# Vault flows

## Flow Inventory

| Flow | Trigger | Outcome |
|---|---|---|
| Ask | A worker names the places needed for a job | A durable request with a deadline |
| Answer | The owner approves or denies a specific digest | A recorded decision and, on approval, scoped grants |
| Use | A worker presents a grant at its destination | A bounded operation with an audit record |
| Everyone out | The owner ends access | Revoked grants and closed sessions, including while locked |
| Restore | The owner activates recovered state | Previously issued capabilities become invalid |

## Flow Details

A grant is optional at submission. When supplied it bounds what the worker can ask for. Reuse an idempotency key only for an identical request. A replacement must identify the original request. The owner sees the complete scope and chooses the duration. In strict mode bind proof to the request ID, digest and chosen duration. A decision checks the current records before committing the grants.

## State Machines

A pending job can be approved, denied or expire. A waiter timing out only ends the wait. Read the original ID again. The granting transaction publishes its result after all places succeed. Broker sessions have their own expiry, revocation and use limits. A single-use grant cannot be spent twice.

## Maturity Ladder

A local test proves a state transition. A signed request through an isolated broker proves the client and service agree. Delivery to a phone, use of an installed browser and recovery on a different host each require their own evidence.

## Production Shape

The HTTP and Connect clients submit through the same job path. A notice can direct a person to the queue. It grants no authority to decide. If delivery fails, the request stays available in the queue.

## Deferred / Unmodeled Flows

A remote account can request a second factor or reject an update. Do not retire a working password until a fresh sign-in confirms its replacement.

## Cross-References

[Job walkthrough](../operations/JOBS.md), [Data](DATA.md) and [Integrations](INTEGRATIONS.md).
