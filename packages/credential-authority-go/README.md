# credential-authority-go

This governed Go package is the runtime boundary for scenario consumers. Its package manifest remains the machine-readable adoption and lifecycle record.

## Versioned activation and compatibility

New active credentials use a two-key versioned representation: the value is first written to an immutable `active-value/<address>:<version>` item; a validated reference written to `version/<address>` is the single-key commit point. A crash before the pointer write leaves an unreachable value, while a crash after it leaves a complete resolvable credential/version pair. Candidate activation compares the expected active version under the shared credential-store artifact lock, writes the value before switching the pointer, and retains the previous value for recovery. `Put` follows the same representation.

Legacy raw values and plain 32-character version sidecars remain readable until the next versioned activation. They are not modified while a candidate is staged. The retired inline v1 marker could collide with an arbitrary legacy secret. Runtime resolution therefore refuses marked unversioned data rather than guessing. `PutCandidate` can replace it safely: an exact source snapshot, including any old sidecar, is kept only inside the protected credential store, and activation rechecks it under the store lock before switching the version pointer. No secret-derived digest is placed in the candidate reference, logs, or receipts. This replacement path does not recover an ambiguous old value. For an existing item, `MigrateAmbiguousLegacyActive` requires an explicit choice to preserve the bytes as a raw value or decode them as a v1 record. Its receipt is metadata only, and the source item remains for rollback until explicit deletion.

The lock coordinates processes using the same invoking user's Vrooli home and authority store. It is not a distributed lock for a future remote credential backend; that backend must provide its own atomic compare-and-swap contract.
