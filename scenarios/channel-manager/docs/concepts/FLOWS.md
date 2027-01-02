# From an idea to an observed result

Use the last confirmed state to decide what can safely happen next.

## Flow Inventory

| Starting point | Next evidence | Recovery |
| --- | --- | --- |
| Blank workspace | Successful save of campaign and destination | A read failure calls for retry. Initialize only after a successful empty read. |
| Edited draft | Reviewed account, copy, compatible media and future time | Repair the failing field or reselect released media. |
| Scheduled reminder | Operator handoff and destination evidence | Check the public account before retrying an uncertain handoff. |
| Imported post | Original caption, identity and public reference | Preserve authorship and avoid counting a second copy of the same post. |
| Question | Reply text with separate destination evidence | Retain the draft until confirmed. A suggested reply is private. |
| Recorded visit | Outcome linked to that visit | Reuse the same reference when retrying. Investigate conflicting reports. |

## Flow Details

The workspace writer orders edits. When a save fails, later edits remain local. Preserve a copy before reloading. A stale revision requires a fresh read and reconciliation. A timeout may have occurred after commit.

For Content Desk work, inspect lane eligibility first. Treat unknown eligibility as blocked. Admit the approved revision under a stable request key. After completion, deliver the outcome and each metric with its original identifier. Retry a failed delivery to Content Desk independently of the public action. Acknowledgement is terminal even if an older request later times out. To verify an existing manual report, match the post ID, URL, first-comment status and first-comment evidence. Contradictory provider data leaves the original source unchanged.

## State Machines

The formal [action lifecycle](../../api/internal/channelmanager/flow/flow.json) governs the service queue. A browser dispatch has its own execution evidence. Completion requires a separate record. A failed first comment can leave a partial outcome. A distribution flag pauses account work and records the observations. A terminal quarantine cannot be resumed.

The campaign’s post states use separate [transition checks](../../api/handlers/channelmanager/campaign.go). Review a changed draft again. Keep uncertain attempts visible for reconciliation and leave published evidence intact. Workspace status cannot certify a provider event.

## Maturity Ladder

See [temporal flows](../internal/TEMPORAL-FLOWS.md) for the formal model’s scope. Workspace edits, service adapters and result receipts rely on behavioral tests. They are outside the checked queue model.

## Production Shape

For each authorized external effect retain the acting identity, reviewed revision, request identity, observed time, destination reference and outcome source. Diagnose stale data using the [provider projection runbook](../operations/RUNBOOK.md#pp9-release-lifecycle-projection).

## Deferred / Unmodeled Flows

Exactly-once delivery across platform failures, provider amendment and cancellation, independent verification of imported sales and paid execution require additional qualification.

## Cross-References

[Architecture](ARCHITECTURE.md) · [Stored records](DATA.md) · [Acceptance checks](../internal/TESTING.md)
