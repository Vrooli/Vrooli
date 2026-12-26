# Error handling

Money Ledger follows an honesty rule: unavailable is a value, not an empty successful result. A failed adapter returns a receipt with `status=failed`, a named reason, and its last successful timestamp. It never emits a zero-valued event and never silently advances a sync window.

Every returned financial figure is qualified by its basis and the inputs that produced it. A partial position remains partial in proto, CLI JSON, and the operator console. An empty ledger says position is undefined; it does not display zero runway.

Input and lifecycle errors identify the violated rule. A direct `IngestEvent` commits the posting, audit, linked acceptance receipt and adapter success together. Repeating the adapter and external ID with the same writer and source facts returns the initial posting and receipt. The retry has `duplicate=true`. The original receipt still describes its first write. The source ID and observation timestamp may change on the incoming retry. The occurrence timestamp, accounting fields and credit-lot provenance must match.

A historical posting or batch import may have no individual receipt. Its first direct acknowledgment records one skipped duplicate, preserving the old accounting entry and batch history. Conflicting source facts or a different writer cause an invalid-argument conflict. Failed attempts have their own diagnostic receipts with no accepted posting link.

The [direct acceptance contract](../../../../packages/proto/contracts/moneyledger/receipt.go) checks the returned writer, event identity, source fields and individual receipt counts. A correction uses a reversing entry. After a transport failure, retry the same stable event and verify the returned evidence.
