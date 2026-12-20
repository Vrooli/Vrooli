# Offline usage delivery review

A pending event records missing acknowledgment. The authority may already have accepted it. Attempt counts measure retries and say nothing about units, balances or money transferred.

## Preserve evidence

1. Keep the original scenario database isolated. Use a consistent, closed SQLite snapshot from the owning backup operation. Preserve associated journals with the original. Never discard sidecars to force a read.
2. From the repository root, run the status command against a **consolidated offline copy**. Never use immutable mode on a running writer.
3. Store only the aggregate JSON with the incident. Do not export payloads, errors, operation keys, identities, access tokens or signed leases.

```sh
GOWORK=off go run ./packages/monetization-go/cmd/outbox-status --snapshot "$OFFLINE_SQLITE_COPY"
```

The command requires a regular local file without SQLite sidecars. It opens read-only and immutable with query-only mode, verifies the shared table, reads counters and timestamp comparisons, and has no dispatch code. An error means inspection could not establish state. A missing outbox cannot count as zero pending.

| Observation | Response |
| --- | --- |
| Pending or unknown status, missing or inconsistent acknowledgment | Hold the source. Do not import it into another application or start its drainer. |
| Misordered text deadlines | Upgrade the writer and drainer together. Earlier SQLite comparisons could interpret a future retry as immediately due or delay delivery by hours. |
| Unparsed timestamps | Review clock formatting in a synthetic reproduction before recovery. The SQLite date function does not understand every historical Go timestamp. |
| No pending rows | Preserve the receipt history. Confirm the owner has no separate delivery path before declaring the cutover complete. |

## Decide disposition with the accounting owner

Keep the source operation key, original authority, verified subject, app, meter, units and any reservation binding unchanged. A new product name, bundle or account cannot inherit an unresolved event by renaming it. Do not replay, issue a refund, alter a delivery flag, manufacture a receipt, or delete an event as a diagnostic.

Use a separately authorized, owner-supported reconciliation operation only if it can prove the exact terms and original idempotency identity. A current monthly total or the last operation on a summary row cannot prove an earlier event was absent. A generic successful HTTP response from a different route cannot acknowledge the event. Direct LPBS count reporting requires the original verified global meter authority. Never remove app or business scope to make it pass.

- A matching authoritative receipt permits the owner to reconcile that exact acknowledgment without a second increment.
- A conflicting receipt, missing historical evidence or unavailable original authority requires an explicit operator disposition. Retain the snapshot in isolation.
- A verified absence still requires an authorized recovery operation and the original authority's durable idempotency record before sending. No manual SQL repair is part of this procedure.

If no supported operation can meet the conditions, leave the events held. This command cannot settle or annotate them.

## Verify a software fix

```sh
GOWORK=off go test -race -p 1 ./packages/monetization-go ./packages/monetization-go/cmd/outbox-status -run 'Test(SQLStore|Outbox|SQLiteOutbox|AggregateOutbox|LPBSUsage)' -count=1
```

New SQLite retry timestamps use UTC. Existing offset timestamps are compared by instant with an exact deadline check before dispatch. A failed call schedules from completion, with exponential backoff up to five minutes. A late error cannot change a delivered record. Retry scheduling protects the sender from excessive attempts. LPBS uses [per-operation receipts](../../../scenarios/landing-page-business-suite/docs/concepts/FLOWS.md#direct-global-counts-and-retries) for eligible global counts. Those receipts protect against a lost acknowledgment and competing workers.

Each repeated enqueue must match the immutable event, including the original timestamp. The delivery client refuses redirects, pending HTTP responses and unacknowledged 200 responses. If a caller disconnects in flight, the worker has up to three seconds to store that call's outcome. It stops before starting another delivery. An unverified app-scoped event stays pending with its original scope.
