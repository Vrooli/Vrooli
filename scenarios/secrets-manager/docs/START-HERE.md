# Start here

Use [Quickstart](QUICKSTART.md) for a disposable vault, [the job walkthrough](operations/JOBS.md) to test agent access and [the operating runbook](operations/RUNBOOK.md) for recovery.

## Initialization protocol

Read the [product requirements](../PRD.md) and [architecture](concepts/ARCHITECTURE.md). Decide which account owns the data before provisioning anything. The lifecycle-managed service and the dedicated account have different storage. A successful health check proves neither a working unlock nor a usable backup.

## Architecture rules

The API owns the decision and its audit record. Use the shared credential authority for project keys and keep plaintext out of source manifests. Extend [the existing domains](concepts/DOMAINS.md) and their behavioral tests together. The [testing guide](internal/TESTING.md) explains how to obtain a scenario receipt.
