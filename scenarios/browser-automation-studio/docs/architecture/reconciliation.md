# Recording Reconciliation Architecture

Browser Automation Studio has three distinct reconciliation boundaries:

| Boundary | Owner | Contract |
|---|---|---|
| Workflow files and database index | `api/services/workflow/sync.go` | Workflow files are canonical; the database is a query index reconciled from them. |
| Recorded actions to generated workflow | `api/services/live-capture/workflow_generator.go` | `WorkflowGenerator` applies `MergeConsecutiveActions()` while producing workflow nodes. It may coalesce same-target typing and scroll snapshots; the recorded journal remains unchanged. |
| AI reasoning and timeline display | `ui/src/domains/recording/types/timeline-unified.ts` | `mergeTimelineItemsWithAISteps()` correlates AI steps with displayed timeline items; it does not set workflow-generation merge policy. |

The recording UI displays raw actions in journal order and targets edits,
selection, and replay at those retained actions. Only workflow generation
coalesces recorded actions. Its tests cover typing and scroll snapshots,
selectors, focus, page/frame transitions, and timing. The separate AI
correlation helper is for display.

See [recording architecture](recording.md) for journal identity and persistence.
