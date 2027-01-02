# Brand Manager architecture

Use this map to trace a library item from discovery through approval, delivery and validation.

## Scenario Shape

The Manual runs in a browser. A Go API owns the managed workspace, repository inspection and writes. The CLI and other scenarios share the API. Test Genie calls a dedicated validation service in the same process.

## System Boundaries

Brand Manager owns the working identity, editable artwork, experiments and approvals. A target app owns its deployed files. Image Tools supplies image operations. UI Health checks presentation and layout. Brand Manager answers identity questions using the files the app actually serves.

## Contracts And Data Flow

1. The browser requests the workspace and repository catalog concurrently. It joins them by linked app names and lists unlinked brands independently.
2. Editing a discovered identity creates a managed record. A numbered snapshot freezes the approved identity.
3. Delivery stages final files and records the applied version and file hashes. Checks read the target again, so approving a new draft alone cannot repair an app.
4. The catalog and Test Genie use the same five questions. Release settings decide which findings block a test.

## Shared Infrastructure

`api/main.go` opens the namespace selected by API Core storage, initializes SQLite schemas, registers HTTP routes and mounts the Connect server. Repository Contract resolves scenario paths and supplies brand lock verification. `ui/src/main.ts` loads the Image Tools layer engine and a private [editor module](UI-ARCHITECTURE.md) assembled from `ui/src/features/`. Relative URLs preserve the mounted path behind the UI proxy.

## Extension Rules

Add checks to the catalog before changing their display or validation mapping. Keep draft changes inside the workspace. Add a target through delivery and test its files, lock entries and readback together. Keep display finishes out of the flat artwork sent to apps.

## Architecture Maturity

The migration rehearsal covers the original library and studies. Tests exercise interrupted approvals, version drift and failed staging. A library archive and a full operational backup have different coverage. See the [runbook](../operations/RUNBOOK.md).

## Intentional Deviations

The editor uses full JSON documents and binary image routes. Existing typed Connect clients still use service-specific messages backed by the managed SQLite index. The endpoint manifest covers a subset of the routes.

## Documentation Architecture

Concepts describe ownership and lifecycle. Internal documents record implementation constraints, evidence and unresolved issues. The [API reference](../reference/api-endpoints.md) covers the transport details.

## Cross-References

[Domains](DOMAINS.md) · [Flows](FLOWS.md) · [Data](DATA.md) · [Integrations](INTEGRATIONS.md) · [Seams](../internal/SEAMS.md) · [Testing](../internal/TESTING.md)
