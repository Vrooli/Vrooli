# Guidance postures and ambitious agent prompting

Book Studio records **how much a build was allowed to depart from the shared skills and style cards**. This keeps the benefits of reusable guidance without turning the skill catalog into a ceiling on quality.

## Why this exists

The operator raised the same risk for video generation (OpenCode session `ses_d84219c6cffeqHesfdhWpDgVfK`, operator message at 2026-12-15/16): agents were following instructions too literally while tools and models improved, locking in old limitations. The operator asked for agents to "be creative and ambitious and produce the best output possible, and use our tooling/skills to help them if applicable and trusted skills/tools are present and it chooses to go that route", while fixing infrastructure friction along the way. Book Studio applies that principle through explicit guidance postures rather than hoping agents infer when to ignore a skill.

## The four postures

Postures are data in `scenarios/book-studio/config/quality.json`:

| Posture | What it means | Use when |
|---|---|---|
| `strict` | Follow the selected book type, styles and recipes closely; work around friction, record deviations. | Lower-powered agents, reproducibility checks, or a route already proven on the brief. |
| `adaptive` (default) | Treat skills/styles as a strong starting route, not a ceiling; replace steps when evidence shows something better and record each departure. | Default for capable agents. |
| `open` | Treat skills, templates and style cards as reference material and raw material; design the strongest book possible and record departures, references and craft decisions. | Ambitious directions, exceptional craft goals, or when the default route is visibly capping quality. |
| `unrecorded` | Historical edition captured before guidance posture was recorded; provenance is partial. | Backfilled history only; rebuild with an explicit posture when a defensible recipe is needed. |

Hard invariants apply in **every** posture: art rights and provenance, no generated lettering in art, truth/accuracy, print/export floors, exact-edition evidence and operator review authority. See `invariants` in `config/quality.json`.

## Resolve the prompt before building

The prompt template, selected skills, invariants, recorded deviations and open review evidence come from one owner:

```bash
cd scenarios/book-studio
book-studio quality prompt --posture open --template picture-book \
  --ambition "Make the most memorable read-aloud picture book in this category"
# or offline / in workers:
PYTHONPATH=api/src python3 -m book_studio.quality prompt --posture open --template picture-book
# include an exact edition's check + recorded guidance:
book-studio quality prompt --edition <edition-id>
```

Put the resolved posture and skills in the proof or interactive build config (including optional `ambition`). Builders persist that block as the edition's `guidance.json`, so `book-studio quality sync` rebuilds the same recorded snapshot instead of losing the posture to `unrecorded`. For earlier editions built from an exact engine config, snapshot sync also recovers guidance only when template/book/version and (for template proofs) the retained `source.json` hash match the stored build config; otherwise provenance stays `unrecorded`. Departures belong in `guidance.deviations` with the stronger alternative and why.

## Research notes — what strong skill authoring looks like

Retrieved 2026-12-16 (web-search):

- **Anthropic, Skill authoring best practices** (`https://platform.claude.com/docs/en/agents-and-tools/agent-skills/best-practices`): the description is the only metadata visible for selection; keep instructions concise and use progressive disclosure; move bulky detail to references instead of loading it on every invocation; build evaluations/run iterations instead of assuming one pass works.
- **Anthropic, The Complete Guide to Building Skills for Claude** (`https://resources.anthropic.com/hubfs/The-Complete-Guide-to-Building-Skill-for-Claude.pdf`): start from 2–3 concrete use cases with triggers and expected output; a skill is a knowledge/practice layer over tools, not a substitute for tools or a dump of prose.
- **Anthropic authoring patterns** (`https://generativeprogrammer.com/p/skill-authoring-patterns-from-anthropics`): activation metadata and explicit exclusion clauses sharpen selection; context budget/progressive disclosure keep `SKILL.md` as a table of contents (roughly under 500 lines); instruction calibration and executable helpers beat accumulating vague rules.
- **mgechev, skills-best-practices** (`https://github.com/mgechev/skills-best-practices`): trigger-optimized third-person descriptions with negative triggers; flat one-level references; deterministic scripts for fragile/repetitive operations; validate discovery and behavior with fresh LLM runs and evals; delete instructions the agent already handles reliably.
- **Long-horizon prompting** (`https://github.com/muratcankoylan/Agent-Skills-for-Context-Engineering/blob/main/skills/long-horizon-prompting/SKILL.md`): state destination and a precise success predicate, enumerate what does **not** count, put non-negotiable constraints in the harness/checks, and let the worker choose the route. Over-prescription produces answer-shaped near misses and formulaic artifacts.

## What Book Studio does with those findings

1. **Destination over method.** Skills own judgment and failure modes; type data, style cards and checks own numbers. Prompts state the destination (a book that holds up next to the best real books in its category) and the hard gates, not a hand-synced script.
2. **Explicit posture instead of silent rebellion.** `strict`, `adaptive` and `open` make the allowed autonomy a recorded build input. Departures stay visible in the production snapshot and `quality compare`.
3. **Progressive disclosure.** `SKILL.md` stays short; generated references under `references/` carry type/style detail; packages and CLI queries carry numbers. Agents query `packages/book-interiors`, `packages/asset-generation` and `book-studio quality config` rather than copying facts into prompts.
4. **Failure signals become checks.** A repeated defect moves from skill prose into a data rule, automated check, calibration pair or review propagation flag.
5. **Review evidence feeds the next prompt.** `quality prompt` includes existing own/shared findings and investigation flags so a rebuild resolves the cause instead of accidentally repeating it.
6. **One data edit + generator run.** Add a type, style or check as data, regenerate catalogs/references, and the prompt resolver and renderer see it without hand-synced copies.

## Related

- `config/quality.json` — postures, invariants, propagation/auto-flag policy (including `flag_decisions: ["revise", "reject"]` so quality-tied revision feedback flags related editions even below blocker/high), trust policy and facet inference. The concept view's collapsed production record (**How it was made**) renders these recorded facts per edition (including `set` vs `random` default sources and the resolved prompt) so agents acting on feedback can inspect the exact recipe without guessing. Open-posture proof configs and `guidance.json` keep the recorded posture honest when an edition is rebuilt.
- The Review section (`/review`) lists one row per book concept, for concepts that are awaiting review or have open feedback or flags, most urgent first, each with a **Review requested** state when the featured edition's deliverable record asks for operator review. The concept view opens on the featured version; older versions are in its version strip, so the queue is visible without exposing old history first.
- `skills/book-studio-book-design/SKILL.md`, `skills/book-studio-cover-design/SKILL.md`, `skills/book-studio-illustration-design/SKILL.md` — judgment and workflow.
- `docs/guides/book-type-system.md` — type/style/check data owners and generators.
- `docs/concepts/ARCHITECTURE.md` — snapshot, quality ledger and review surface ownership.
