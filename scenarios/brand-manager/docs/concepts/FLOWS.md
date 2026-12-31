# Brand Manager workflows

Track when an action changes a draft, freezes an approval or writes to an app.

## Flow Inventory

| Action | Starts from | Durable result |
|---|---|---|
| Open library | Managed records and scenario manifests | Read-only discovery |
| Create or edit | Blank identity, upload, website or discovered app | Saved brand document |
| Explore | Brief and optional reference | Candidate assets and provenance |
| Approve | Current identity and artwork | New numbered snapshot |
| Deliver | Approved version and selected app | Finished files, service metadata and lock |
| Check and repair | Current app files | Findings, then selected changes on explicit apply |

## Flow Details

The UI serializes saves and tracks the last saved copy of each document. Changes to settings go through a separate request. Opening a discovered app leaves the workspace unchanged. The first edit starts persistence. A failed save can leave some earlier documents committed, so preserve the open editor and inspect the saved records before retrying.

Approval increments the version by one. The API records a pending operation, creates the snapshot exclusively, publishes the working document, updates the Connect index and clears the pending record. A restart can finish the same operation. A conflicting snapshot stops recovery.

Preview delivery before applying it. Compare the files in the receipt with the selected target. Delivery and workspace linkage use separate calls. If a connection drops, preserve unsaved drafts. Use [Review link in Places](BRAND-ASSET-PIPELINE.md#recovering-an-interrupted-assignment) to reconcile a verified release without repeating the installation.

## State Machines

A discovered item can show a found icon, no brand or a name alone. A managed draft can move into review and approval. The UI may label a brand live while an app still uses an earlier version. Compare the installed version and hashes to the approved revision. Restoring old artwork creates a working copy. The next approval receives a new number.

## Maturity Ladder

The live contract is exercised by persistence, delivery, catalog and provider tests. The saved icon audit checks classification against operator evidence. A browser journey adds evidence for visibility, input and reload behavior.

## Production Shape

The API serializes workspace writes within a process. The browser and CLI compare document revisions independently of approval numbers. If another editor has saved a change, keep a copy of local work and merge it into a fresh read. Older clients omitting revision headers still replace same-version drafts unconditionally. Canceling a browser request does not establish that the server rolled back a write.

## Deferred / Unmodeled Flows

There is no cross-scenario transaction covering a batch delivery. Inspect each target independently after a partial failure. No machine-checked formal model covers coordinated browser and filesystem updates.

## Cross-References

[Data](DATA.md) · [API](../reference/api-endpoints.md) · [Error handling](../internal/ERROR-HANDLING.md) · [Testing](../internal/TESTING.md)
