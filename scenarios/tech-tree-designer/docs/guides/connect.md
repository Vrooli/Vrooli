# Connect plans to systems

A capability describes what should happen. A system has a repository identity, dependencies and implementation evidence. Connect keeps the two records separate, so you can explore a pairing, reject it or compare alternative plans without editing software.

## Follow an operation

1. Open **Connect** in the learning world and choose **Seat handoff**. Its proposed providers each own one part of a shared operation. Select **Web Console** to inspect the relay.
2. Expand **Why this pair?** to see the manifest, cited evidence, shared terms and direct dependencies on nearby providers. **Inspect app** opens the same system used by the Systems view. **Imports** follows the observations behind it.
3. Choose **Trace handoff** for the operation sequence or **Test a field change** to examine a change to the handoff. An import can identify shared types. An HTTP exchange or an IPC call may leave no import edge. Check the behavior at each boundary.
4. Use **Change plan** to select a different responsibility, or **Match apps** to search by behavior, repository slug or display name. Resource providers are available in the same picker. **Matrix view** compares the active and mapped plans against the inventory. Choose a cell to inspect that pair.
5. Save the URL to return to that world, plan and provider. For example, `?world=learning#connect/seat-handoff/web-console` opens the current revision. Use a revisioned snapshot for reproducible evidence.

## Read the evidence

Run `tech-tree-designer graph systems --json` to retrieve the inventory behind the UI. The Connect RPC is `GraphService.ListSystems`. It reads the repository contract and Scenario Dependency Analyzer. Listing the inventory does not start individual apps.

| Field | Meaning |
| --- | --- |
| `id` | Repository slug for a scenario or `resource:<slug>` for a resource. Display names can collide. |
| `manifest`, `declared` | Source path and enabled declarations. Each declared edge carries a manifest pointer and its required or optional status. |
| `imports`, `scanned` | Directed import observations and participation in the analyzer snapshot. Inspect warnings for failed or partial reads. |
| `edges` | Typed declarations and imports, retained separately even when both point to the same system. |
| `missing` | A referenced endpoint lacks a matching, readable manifest. It remains visible for investigation and is excluded from suggested providers. |
| `observedAt`, `computedAt` | When Atlas read the inventory and when the analyzer computed the graph. A missing or incomplete scan cannot establish that an app has no consumers. |
| `revision` | Fingerprint of the projected evidence. The inventory and each system have separate fingerprints. Timestamps and browser-specific Portal URLs are excluded. |

If the analyzer is unavailable, Atlas still returns the declarations and a warning. Refresh the inventory after recovery. A warning about the five-minute freshness window means the source clock or snapshot needs checking. Atlas excludes invalid scenario identifiers such as hidden worktrees, environment variables and lifecycle commands. CLI JSON uses snake case for fields such as `computed_at`.

## Interpret suggestions

Atlas compares the plan name, aliases, description and expected outcome with repository names and descriptions. A manual query replaces the plan text. It gives rare terms greater weight, includes related concepts at 0.86 base weight and compares the resulting vectors by cosine similarity. An approximate concept marked **≈** only counts as a separate signal when the underlying exact term did not already match.

A suggestion needs an authored pairing, an exact name, two signals with cosine at least 0.27, or three signals with cosine at least 0.19. A citation adds 0.12 to rank and a nearby dependency adds 0.025, up to 0.05. An exact name and an authored link each add one point. The rank orders comparisons. It does not establish authority or coverage. A weak lead remains inspectable through **Refine search**.

## Propose a provider change

**Plan a change** records a reason, the selected providers and their source versions. Saving creates a draft decision in the active world. The ledger retains the previous choices and supports JSON export. Undo in this ledger removes the latest draft or comparison.

| Choice | Effect when reviewed and applied |
| --- | --- |
| Reuse | Assign one existing provider. |
| Compose or Merge | Assign the chosen set of at least two providers. The reason should explain the division of responsibilities or the proposed consolidation. |
| Replace | Remove the named owners from this target and assign distinct successors, or record an unresolved gap. Other owners remain. |
| Prune, Archive or Keep separate | Remove only the selected mappings for this target. Retirement still requires an exit plan for consumers. |
| Build new | Clear provider links on this target and keep the responsibility in the plan. |

**Review providers** sends the proposed link changes and decision to the review queue together. A changed source requires a revised proposal. Only accepted links count as assignments. A mapping decision cannot retire, deploy or change a service. Check impact, contracts and release evidence separately.

## Compare worlds

**Across worlds** compares active entries by text, shared identity and accepted providers. Choose the other world and an entry on either side. **Record decision** pins both entry IDs, the two world revisions and a reason in the source world. A comparison is directional. Several peer entries can be recorded for one source. Changes after the recording revision mark the comparison for review. Sharing an implementation is a planning claim, and the other world's assignments stay intact.
