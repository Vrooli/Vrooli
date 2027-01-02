# Product responsibilities

## Domain Inventory

| Domain | Responsibility | Primary Archetype | Source Paths |
|---|---|---|---|
| Workspace | Owner access, revisions and project recovery | mutation | api/internal/workspace, api/workspace.go |
| Settings | Validate profile preferences and project grants | validation | api/internal/settings, api/settings.go |
| Capture | Inspect response, browser views and sharing image | service | api/internal/capture, api/capture.go |
| Strategy | Interpret evidence and test proposed rules | classification | api/internal/strategy |
| Execution | Reserve private work and record its outcome | orchestration | api/internal/execution |
| Planning | Validate dependencies and hand off revisions | orchestration | api/internal/planning |
| Results | Attribute observations to a property and day | reporting | api/internal/results |
| Release | Reconcile declared routes with observed deployment | validation | api/internal/release, api/validation.go |
| Due work | Preserve the service-only projection | query | api/internal/duework |
| Demand | Compare sourced opportunities and retain earlier forecasts | scoring | api/internal/demand |

## Domain Details

Capture records what the source and browser showed. Strategy decides whether that evidence still applies to the goal. Execution prepares a private candidate and records its check. Release consumes separate deployment evidence. Results measures the later response of the audience.

## Shared Concepts

A project revision identifies a changed goal, address or lifecycle. A record revision identifies one updated document. A review binds selected tasks and effects. A receipt identifies what an operation actually returned.

## Deferred Domains

Subscription entitlement, settlement, hosted team sharing and automatic publisher submissions lack qualified operating contracts. Keep these disabled unless the relevant owner can enforce them.

## Non-Domains

Now, More and the project switcher are views onto shared project data. They do not maintain separate copies of the plan.

## Cross-References

[Architecture](ARCHITECTURE.md) · [Flows](FLOWS.md) · [Data](DATA.md) · [Seams](../internal/SEAMS.md)
