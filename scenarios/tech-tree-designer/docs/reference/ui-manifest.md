# UI locations

## Shared contract

The [common manifest guide](../../../template-manager/docs/reference/ui-manifest.md) describes the shell. Atlas boots through `ui/src/main.tsx` and uses one browser history. Views use the query parameter `world` and a hash with percent-encoded segments for view, target, system, panel and focus. Keep a proxy mount intact.

## Scenario details

| Location relative to the served UI | Purpose |
|---|---|
| `?world=learning#plan` | Compass map with illustrative market inputs |
| `?world=learning#connect/seat-handoff/agent-manager` | Compare a capability with its candidate provider |
| `?world=learning#systems/turn-queue` | Proposed release and dependency inspection |
| `?world=learning#systems//web-console` | Actual inventory item |
| `?world=learning#routes` | Path comparison |
| `?world=atlas#knowledge/atlas-purpose` | The reasoning behind Atlas |
| `?world=repository#plan` | Copied source ontology |
| `?world=scale#plan` | Read-only generated workload |

Legacy `/graph` opens observed inventory. `/ontology` opens the repository world. `/planning` opens planned contracts. `/settings` retains language, accessibility, source inspection and storage controls. The Settings source tools have their own storage. A captured world is independent. Direct links follow a world's current head unless a specific operation pins a revision. Use History for a stable comparison.

Use the [experience index](../../experience/index.json) for task-level expectations and the [interaction contract](../../DESIGN.md) for behavior.
