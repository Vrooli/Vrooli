# Channel Manager architecture

Choose the correct owner for a change. The first question is whether a fact describes a private plan, a platform operation or evidence of a customer outcome.

## Scenario Shape

The React app reads and edits a campaign through the Go API. It also asks the API for results, media, draft previews and account services. The CLI works with the platform identity and release service. The API stores local records in SQLite.

## System Boundaries

| Question | Authoritative source |
| --- | --- |
| What does the operator plan to post? | Campaign workspace, including account, content and schedule. |
| Was an approved Content Desk release admitted? | Release receipt keyed to the approved revision and request. |
| What happened on the platform? | Original post and provider evidence. Local reports and provider receipts retain separate provenance. |
| Where did an order come from? | Recorded destination visit and linked conversion receipt. The checkout service confirms the transaction. |
| May this business pay for an operation? | Business account membership, entitlements and service authorization. |

## Contracts And Data Flow

1. [Root](../../ui/src/v7/Root.jsx) loads the workspace. The writer submits complete snapshots in order so a dependent change cannot overtake its approval.
2. [The workspace handler](../../api/handlers/channelmanager/workspace.go) checks the revision and campaign policy. A conditional database write checks that revision again after any remote lookup.
3. [Results](../../api/internal/channelmanager/results.go) validates evidence against the saved post and keeps receipts separately. Saving workspace JSON cannot create a result receipt.
4. [The account service](../../api/internal/channelmanager/service.go) owns identity and [action cadence](../../api/internal/channelmanager/actions.go). [Publication](../../api/internal/channelmanager/publication.go) validates both sources. [One transaction](../../api/internal/channelmanager/sqlite.go) commits the ledger revision, [release receipt](../../api/internal/channelmanager/receipts.go) and any linked workspace change. The adapter can act only after that transaction commits. A new request reads a fresh snapshot.

## Shared Infrastructure

[Startup](../../api/main.go) initializes routed SQLite storage, validates platform descriptors and browser profile declarations, loads the account ledger and mounts the modules. [The registry](../../api/internal/modules/registry.go) supplies endpoint and schema metadata.

## Extension Rules

Preserve the distinction between user-entered evidence and verified upstream facts. Validate cross-record changes in the API. Add replay, conflict and service-failure cases wherever a successful retry could duplicate an action. Keep raw credentials in their owning service.

## Architecture Maturity

The installation has one shared campaign document. Multiple tabs can conflict. There is no per-business campaign partition. Treat the installation as a private operator workspace.

## Intentional Deviations

The browser edits a revisioned document over JSON. The cross-scenario release contract uses generated Connect clients. Both share storage infrastructure. Both workspace and Content Desk releases use the same account, media reservation and slot checks. A saved draft or a Personal Planner reminder carries no publication authority.

## Documentation Architecture

Use [domains](DOMAINS.md) for ownership, [flows](FLOWS.md) for ordering and [data](DATA.md) for recovery.

## Cross-References

See [integrations](INTEGRATIONS.md), [service boundaries](../internal/SEAMS.md) and [verification](../internal/TESTING.md).
