---
name: "video-approaches"
description: "Choose or author the creative approach, format and direction independently of design style; generate seeded materially distinct full-story directions and keep the catalog open, extensible and non-prescriptive."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "capability", "approaches", "video-production", "video-research"]
  icon: "clapperboard"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "brand-manager"]
    commands: ["python3 tools/media-production/video_registry.py validate", "python3 tools/media-production/video_registry.py pick --help", "python3 tools/media-production/launch_director.py scenario-style --help", "python3 tools/media-production/launch_director.py directions --help", "python3 tools/media-production/launch_director.py new-approach --help"]
  origin:
    kind: "authored"
---
## Video capability: Formats, Creative Approaches and Direction

Choose or author the creative approach, format and direction independently of design style; generate seeded materially distinct full-story directions and keep the catalog open, extensible and non-prescriptive.

**Concern:** choose and author video approaches, formats and directions — The film gets the strongest fitting creative idea from an open catalog or a new authored approach, with a full-length story and independent design style, not a reskin or mandated formula.

Record: `templates/video/capabilities/approaches.json`. This skill is one small capability in the video production chain. It is not a method mandate: choose the route/source that fits the destination, verify availability and qualification, and substitute another trusted route when the listed one is not the best fit. If a route recurs, add it to the record; a reusable new tool also gets an adapter record under `templates/video/adapters/`.

Capability configuration is data-driven and seeded where useful: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>` produces a production plan, and `--set approaches=<route>` overrides a route with a recorded choice.

**Use when:** Before locking the story/format or when comparing flagship directions. When a catalog approach/format can be adapted, combined or replaced by a better idea. When scenario visual identity or seeded design dimensions need to be chosen separately from the approach.

### Inputs and outputs

- **Inputs:** brief/audience/offer/channel/runtime/category, approved evidence/proof possibilities, scenario for design-token extraction (optional), seed and pinned preference/exclusions, catalog of formats/approaches/style dimensions
- **Outputs:** chosen format and/or approach record, scenario design-style extraction/conflict report, seeded direction cards with dials, signature move, full-runtime story beats and roles, rationale/comparison and chosen direction attached at format stage, new format/approach records when the catalog is insufficient

### Choose a route

- **`format-registry` — Format registry (job + contract)** (`owner`: tools/media-production/video_registry.py)
  - Use when: To name the film's job/deliverable, category, hook/beat structure, aspect/channel, quality rules and paired ideas.
  - Strengths: 35 validated format records across product-launch/social-ads/explainer/story/game-world/direct-response; Seeded style card (design aesthetics + hooks + story device + kit + palette + type + motion + sound) with deterministic style_key; Generated format skills and easy `new-format` extension
  - Limits: Format records are starting contracts, not exhaustive mandates; adapt to the brief and author a new record for a recurring new job; A format is not an approach/design style and does not choose your renderer; Do not copy a reference's surface instead of its mechanism
  - Commands/examples: `python3 tools/media-production/video_registry.py list --category product-launch` | `python3 tools/media-production/video_registry.py pick --category product-launch --seed <seed> --json` | `python3 tools/media-production/video_registry.py show <format-id>` | `python3 tools/media-production/video_registry.py new-format <id> --name <name> --category <category> --generate-skill`
  - Read/source: `templates/video/formats/`, `templates/video/categories.json`, `templates/video/adapters/`

- **`launch-approach-registry` — Open launch-approach catalog** (`owner`: tools/media-production/launch_director.py)
  - Use when: For comparing launch/explainer storytelling approaches or generating seeded anchor/contrast/bold direction cards.
  - Strengths: 7 catalogued approaches (UI choreography, kinetic type manifesto, editorial evidence, cinematic product hero, task demo voiceover, sizzle montage, founder manifesto) plus directory extensions; Open per-record JSON files; `new-approach` scaffolds a new approach without code changes; Seeded directions enforce distinct approach families and >=4 differing dials, separate from scenario design style
  - Limits: Catalog is starting points, not a closed taxonomy or a rule that every film must pick one of these 7; Adapt/combine approaches or author a new one; seeded roles don't prove quality; Direction studies/excerpts can test look only; flagship candidate directions must convey the full story/runtime
  - Commands/examples: `python3 tools/media-production/launch_director.py list --json` | `python3 tools/media-production/launch_director.py pick --scenario <scenario> --seed <seed> --runtime <seconds> --json` | `python3 tools/media-production/launch_director.py directions --scenario <scenario> --count 3 --seed <seed> --runtime <seconds> --out directions.json` | `python3 tools/media-production/launch_director.py new-approach <id> --name <name> --format <format> --thesis <sentence>`
  - Read/source: `templates/video/launch/approaches.json`, `templates/video/launch/approaches/`

- **`design-style-extraction` — Scenario design style extraction** (`owner`: tools/media-production/launch_director.py scenario-style)
  - Use when: Default design style before inventing a palette: read the scenario's canonical visual identity programmatically.
  - Strengths: Canonical precedence: scenario `ui/src/design-tokens.css` `--color-*`/`--font-*` contract -> `.vrooli/styling.json` -> seeded aesthetics fallback; Registers source path/standard/completeness and reports conflicts instead of silently overriding canonical tokens with stale Brand Manager data
  - Limits: Partial/unstandardised scenarios are reported honestly; seeded fallback still works; Extracted colors/fonts don't replace approved claims or asset rights; Style is an axis independent of approach; do not collapse them into one look
  - Commands/examples: `python3 tools/media-production/launch_director.py scenario-style web-console --json` | `python3 tools/media-production/launch_director.py scenario-style <scenario> --check-brand --json`
  - Read/source: `scenarios/web-console/ui/src/design-tokens.css`

- **`author-new-approach` — Author and register a new approach** (`owner`: authoring agent + templates/video)
  - Use when: When no catalogued approach fits or a hybrid/original direction is clearly stronger.
  - Strengths: Keeps the setup ambitious and current as agent capability grows instead of locked into old formulas; Data record + generated skill makes the new approach reusable by later films
  - Limits: The record needs a thesis, promise, signature move, starting dials, shot grammar/methods, failure modes and sources; it still meets honest-evidence/craft/review gates; Don't create a new record for a one-off typo; revise the existing record instead
  - Commands/examples: `python3 tools/media-production/launch_director.py new-approach <id> --name <name> --format <format> --thesis <sentence>` | `python3 tools/media-production/video_registry.py validate` | `python3 tools/media-production/video_registry.py sync-skills`
  - Read/source: `templates/video/capabilities/README.md`, `templates/video/capabilities/approaches.json`

**Selection:** mode `all`; these routes are complementary tools/sources, not a single mandatory choice. Pick the ones the shot/brief needs (and substitute any qualified route).

### Working methods (strong defaults, not laws)

- **Design style and approach are independent axes:** Extract/choose design style first (scenario canonical tokens default, then styling json, then seeded aesthetics). Choose the approach separately from the catalog or author one. Brand colors can repeat across approaches; tone/layout/ground/motion/type role/story device must still differ materially. Never offer three recolors of one approach as flagship directions.
- **Directions must convey the whole story:** Treat approach structure beats as a starting rhythm to scale to the film's target runtime (`--runtime`), not fixed seconds. Every flagship direction candidate must cover the complete runtime/story (hook -> proof/turn -> result/close) through a complete script/storyboard/animatic or film before selection. Short look studies are useful for visual comparison but cannot substitute for a full story candidate.
- **Seeded generation for reproducible variety:** Use `seed` to select approaches/style dimensions/directions deterministically and reproduce cards. Anchor/contrast/bold roles encourage range; validate distinct kinds/dials. A different seed must not change approved claims or invent proof. Override a seeded choice only with a recorded reason.
- **Freeze and attach the chosen direction:** The chosen direction record carries approach, format, design-style source/palette/type, dials, signature move, runtime story beats, required assets and quality rules. Attach it as `artifact.launch_direction` at Video Studio's format stage; script/previs/assets/edit/master/review gates still apply. Offer/audience/approved claims stay fixed across directions.
- **Open catalog, not lock-in:** Adding a format is one JSON file under formats/ + validate + sync. Adding an approach is one JSON record in templates/video/launch/approaches.json or approaches/<id>.json via `new-approach` + validate + sync. Adding a tool/route is one adapter/capability route record. If an agent uses a trusted unlisted tool/approach successfully, record it so future agents benefit instead of forcing today's catalog.
- **Creative judgment over surface copying:** Use approach records as constraints/prompts, not recipes to obey blindly. Study references for mechanism, not surface/likeness. If a recurring bad output traces to a stale rule/data field, fix/replace the record (R8) rather than adding more prescriptive prose. Preserve only measurable gates and honest-claim constraints as hard limits.

### Quality signals

- Chosen direction record validates (`ok:true`) and names approach, format, design style source, dials, signature move and target runtime/full story beats.
- Flagship comparison has materially distinct approaches/directions, not recolors; one is deliberately bold.
- Design style defaults to scenario canonical tokens with provenance/conflicts recorded; seeded fallback is explicit.
- Approach/format/tool extension path is data-only and validated; no private engine code needed.
- The chosen direction is attached at the format stage and subsequent script/previs/production stages actually follow it.

### Failure modes

- Three directions that are only palette/typeface changes of one layout.
- A 10-second direction study treated as the candidate film for a 30-60s flagship.
- Approach treated as equal to palette or format.
- Treating the 7-approach catalog as a closed taxonomy or a requirement.
- Hard-coding fixed beat seconds/formulas that no longer fit the target runtime.
- Ignoring scenario design identity or letting stale Brand Manager tokens override canonical design tokens.
- Requiring HyperFrames/the house renderer before choosing the story.
- Adding prescriptive prose to fix taste instead of updating data/routes/tools and reviewing evidence.

### Extend this capability

Add or edit a route/capability JSON record under templates/video/capabilities/, keep the source and limits honest, then run `python3 tools/media-production/video_registry.py validate` and `python3 tools/media-production/video_registry.py sync-skills`. A new tool also needs an adapter record under templates/video/adapters/ when it is a reusable technology.

- Data paths: `templates/video/capabilities/approaches.json`
- Validate: `python3 tools/media-production/video_registry.py validate && python3 tools/media-production/video_registry.py sync-skills`

### Related skills

`video-production`, `video-research`, `video-prose`, `video-story`, `video-capture`, `video-edit`

### Sources

- templates/video/launch/approaches.json
- tools/media-production/launch_director.py
- tools/media-production/video_registry.py
- templates/video/formats/
- docs/research/video/external-skills-2026-12-16.md
- scenarios/prompt-manager/store/skills/packs/core/launch-video/DESIGN.md


### Guidance postures (skills are launchpads, not ceilings)

The production should record one posture (`strict`, `adaptive`, default, or `open`) and its guidance block. Hard invariants apply in every posture:
- Every input (footage, music, voice, imagery, fonts) has recorded rights and provenance; never use unlicensed third-party material.
- Every delivered version is an exact immutable file with hash and receipts; operator ratings bind to that version only.
- Technical floors (format, loudness, safe zones, typography, captions, export) remain blocking in every posture.
- Claims must be supported by the brief or supplied evidence; AI-generated material is disclosed as the destination requires.
- No demo, sample, draft, mock, status or placeholder labels appear in audience-facing frames; provenance stays in the manifest.
- Operator review authority and publish decisions are never replaced by agent or self scores.

- **strict** — Strict recipe: Follow the selected skills, format, approach and tool recipes closely, working around friction without changing the route.
- **adaptive** — Adaptive: Use the skills, style card and defaults as the starting route, then adapt or replace a step when evidence shows something materially better.
- **open** — Open / surpass: Treat skills, formats and style cards as reference material and a launchpad; compose the strongest result you can and record the departures and craft decisions.

What this skill owns:
- The destination, audience promise, hard invariants, failure modes and evidence pointers.
- A strong starting route with honest limits and extension instructions, not a closed checklist.
What the agent/production owns:
- The concrete directing choices for this brief: structure, visual grammar, references, cuts, sound and rhythm.
- Replacing or extending a route when evidence shows a materially better path, and recording every departure and stronger alternative.

Record every departure from selected guidance in `guidance.deviations` (`note`, `why`, `owner`) with the stronger alternative and why. `video_capabilities.py plan` and `video-studio quality prompt` resolve the same posture directive.

<!-- generated from templates/video/capabilities/approaches.json -->
