# Work entry point

Choose the construct from the outcome using [Which construct to use](../../docs/agent-system/RULES.md#which-construct-to-use): a research topic is the default for ambitious or multi-hour work, an owner brief for one bounded repair. Finite delivery teams are retired; research replaced them. Their manual and the dated migration cohort table are kept in the Design to implementation programme (`~/.vrooli/research/topics/design-to-implementation/background/FINITE-DELIVERY-MANUAL.md`), which also holds the historical redesign cases (programme README (`~/.vrooli/research/topics/design-to-implementation/README.md`)).

## Where state lives (R4)

| Work | Authoritative state |
|---|---|
| Research topic or owner brief | The topic's home under the research home (`~/.vrooli/research/README.md`); decisions and inbox per [levels, decisions and inbox](../../scenarios/research-desk/skills/research-coordination/references/operator-attention.md) |
| Ordered implementation or plan family | Plan Manager's managed store and returned artifact directory |
| Adaptive mandate | The mandate owner; see [SCENARIO_DEVELOPMENT.md](../../docs/agent-system/SCENARIO_DEVELOPMENT.md) |
| Domain-owned experiment | The owning scenario's managed store; no second register here |

Research does not require a delivery team or a new scheduler; see the [research storage decision](../../docs/internal/research-experimentation/STORAGE.md).

## This directory

`.vrooli/work/<name>/` holds the working files of one effort inside the checkout. Each folder is the home of its effort: mission or charter, current state, feedback and evidence are files in it. `delivery/` holds the homes of former delivery teams until their owner retires them, and nothing there is a live commission.

## Current commissioned research

- **shared MCP management**: the active catalog, cross-harness capability matrix, SEO GSC setup, implementation evidence and open gates are recorded in [`MCP management`](mcp-management/README.md). Native platform spawning, Codex/OpenCode strict selection, live provider authorization and package lifecycle still have open gates.
- **managed-browser-platform MB5**: cold Search Hub discovery for `browser-agent-access` and accurate CLI/MCP/Program Runtime prerequisites are recorded in [`MB5 run evidence`](../../.vrooli/research/topics/managed-browser-platform/runs/steward-lever-agent-browser-20261121/MB5/README.md). Source/fake-owner verification only; project-scope authority and MB7 live admission remain open. Existing BAS trace compilation now returns a deterministic, redacted V2 draft in memory; no project write is authorized. Latest repository-wide source scan found no additional compatible production caller; Notification Hub local HTML remains behind its authority item, and census/runtime zero remain unproven.

## Archived work folders (2026-12-15)

The operator-approved bookkeeping review (`~/.vrooli/research/reviews/bookkeeping-20261215/REVIEW.md`) archived 23 completed or superseded work folders from this tree to `~/.vrooli/archive/work/*.tar.zst` (about 4.66 GB uncompressed). Each source folder now holds only an `ARCHIVED.md` restore pointer. Active/reference folders kept here: `research-model-maturation`, `design-capability-maturation`, `capacity-model`, `authorization-model`, `mcp-management`, `seo-mcp-setup`, `research-desk`, `research-model-migration`, and the tiny nested `.vrooli` copy. Nothing was deleted; restore any folder with the command in its `ARCHIVED.md`.
