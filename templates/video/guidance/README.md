# Video guidance contract

`postures.json` is the authored source for how agents should treat skills, formats and capability plans during video production. It carries the three operating postures (`strict`, `adaptive`, `open`), the hard invariants that never switch off, and the launchpad contract that tells an agent what the skill owns versus what the agent must direct itself.

- **Strict recipe** — execute the selected route closely and work around friction; still aim for an exceptional film. Use for lower-powered agents or reproducible replays.
- **Adaptive (default)** — start from the selected route, then replace or combine steps when evidence shows something materially better. Record each departure.
- **Open / surpass** — treat skills and style cards as reference material and raw material, then design the strongest film possible for the brief while keeping the hard invariants. Use when a default route is visibly capping quality.

Video Studio mirrors these definitions in `scenarios/video-studio/config/quality.json` for production snapshots, review prompts and the exact-version quality ledger. `tools/media-production/video_registry.py validate` fails if the two drift.

The generated Prompt Manager skills include this contract so an agent reading a format, capability or style skill sees the same rules as the planner and the review workbench. Record deviations in the production's `guidance.deviations` array using the minimum fields `note`, `why` and optional `owner`. The production snapshot pins posture, skills, directive and deviations per exact version so a review can tell what was instructed versus what was actually decided.

## Skill authoring contract (ultra-cracked skills)

Research note: `docs/research/video/skill-authoring-2026-12-16.md`.

1. **Thin router, deep references.** Keep `SKILL.md` focused on destination, invariants, failure modes and where to load deeper material; split long detail into one-level-deep references or data/CLI queries.
2. **Description is routing.** Say when the skill applies and what it is for; do not hide triggers in prose.
3. **Degree of freedom matches fragility.** Hard floors, render commands, hashes and acceptance gates are specific; creative choices remain high-freedom heuristics.
4. **Numeric laws and a never-ship list beat adjectives.** Replace "premium" with type scale, timing, safe-zone, capture or loudness constraints.
5. **Computed gates plus human judgment.** Render, measure, inspect the delivered frames/playback, and record evidence; a green check is necessary, not sufficient, and an agent never self-scores operator acceptance.
6. **Keep a taste/verdict ledger.** Operator findings, rejections and stronger alternatives live in Video Studio's exact-version quality ledger and snapshots so later runs hillclimb instead of repeating mistakes.
7. **Prototype the hardest moment first, then low-fi complete, then polish.** Never re-encode in place over the only master.
8. **Evaluation before prose.** Start from failing cases and planted defects; add minimal guidance; iterate.
9. **Evidence or unverified.** Every claim of checking cites the file, timestamp and measurement.
10. **Launchpad contract.** The generated skills now state what the skill owns versus what the agent owns; the agent records departures (`note`, `why`, optional `owner`) and stronger alternatives.
