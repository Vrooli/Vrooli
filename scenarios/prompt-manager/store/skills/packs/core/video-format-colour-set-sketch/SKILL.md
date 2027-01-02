---
name: "video-format-colour-set-sketch"
description: "The viewer follows a quick character-driven sketch and remembers the product's role as the punchline."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "story"]
  icon: "video"
  status: "active"
  revision: 1
  createdAt: "2026-12-16"
  updatedAt: "2026-12-16"
  requires:
    scenarios: ["prompt-manager"]
    commands: ["prompt-manager skill read", "python3 tools/media-production/video_registry.py"]
  origin:
    kind: "authored"
---
## Practice focus: Colour-Set Sketch (video-format-colour-set-sketch)

The viewer follows a quick character-driven sketch and remembers the product's role as the punchline. Read the source record at `templates/video/formats/colour-set-sketch.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer follows a quick character-driven sketch and remembers the product's role as the punchline.

### Format contract

| Field | Value |
|---|---|
| Category | `story` |
| Promise | The viewer follows a quick character-driven sketch and remembers the product's role as the punchline. |
| Runtime | 15-45 (default 25) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **persona-problem-punchline**: Open on the character and their flat-colour problem already in action; no logo or character intro card.

- **setup** (0-6 s): One persona and one exaggerated everyday problem in a saturated paper set.
- **escalation** (6-16 s): The problem escalates through one or two visual gags; product absent or hinted.
- **turn** (16-22 s): The UI/plot turn solves it; the interface is the visual punchline.
- **close** (22-25 s): One-word or short logo lock-up on the set colour.

### Craft decisions

- **Picture:** Seamless saturated paper grounds, flat cut-out characters with clear silhouettes, one accent prop; UI appears as a real screen element inside the set, not a floating mockup.
- **Type:** One rounded or grotesk family; 1-4 word cards; UI text enlarged; no realistic texture or drop shadows.
- **Motion:** Stop-motion or cut-out pop timing: snap entrances, squash/stretch on characters, hold the punchline 0.5-1 s; 5-8 shots per 10 s.
- **Sound:** Playful rhythmic bed with bright foley pops and UI clicks; character voice optional; keep the mix bright but not harsh.

Design aesthetics to pair or vary: `reference-seeds-mexico-68-optical-art`, `supergraphics`, `stamp`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- The character and set use one consistent flat-colour system; reject mixed realism.
- The UI is the plot turn, not a decorative sticker.
- One gag per beat; hold the punchline long enough to read.
- No stock mascot or borrowed character; original silhouettes.
- Cards are <=4 words and readable at phone width.
- No dark void or glow; paper sets stay saturated and grounded.

### Production loop

1. Write one persona problem and one UI punchline in 3-4 beats.
2. Design flat-colour paper set, character silhouettes and one accent prop.
3. Animate cut-out states with snap timing and hold the punchline.
4. Record bright foley and optional voice; review muted comprehension.
5. Export with original character/set provenance and disclosure.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Mixed flat and photoreal styles
- UI floating as a sticker with no plot role
- Borrowed mascot
- Fast gag with no held punchline

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#colour-set-sketch

Technology routes to consider: `remotion`, `hyperframes`, `blender`, `image-tools`, `audio-tools`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


### How to use this guidance (skills are launchpads, not ceilings)

These skills, formats, style records and seeded defaults are strong launchpads, never a ceiling on quality. The production records one guidance posture (see `templates/video/guidance/postures.json` and `templates/video/guidance/README.md`); `strict`, `adaptive` and `open` all keep the hard invariants below.

- **strict** — Strict recipe: Follow the selected skills, format, approach and tool recipes closely, working around friction without changing the route.
- **adaptive** — Adaptive: Use the skills, style card and defaults as the starting route, then adapt or replace a step when evidence shows something materially better.
- **open** — Open / surpass: Treat skills, formats and style cards as reference material and a launchpad; compose the strongest result you can and record the departures and craft decisions.

Hard invariants that never switch off:
- Every input (footage, music, voice, imagery, fonts) has recorded rights and provenance; never use unlicensed third-party material.
- Every delivered version is an exact immutable file with hash and receipts; operator ratings bind to that version only.
- Technical floors (format, loudness, safe zones, typography, captions, export) remain blocking in every posture.
- Claims must be supported by the brief or supplied evidence; AI-generated material is disclosed as the destination requires.
- No demo, sample, draft, mock, status or placeholder labels appear in audience-facing frames; provenance stays in the manifest.
- Operator review authority and publish decisions are never replaced by agent or self scores.

What this skill owns:
- The destination, audience promise, hard invariants, failure modes and evidence pointers.
- A strong starting route with honest limits and extension instructions, not a closed checklist.
What the agent/production owns:
- The concrete directing choices for this brief: structure, visual grammar, references, cuts, sound and rhythm.
- Replacing or extending a route when evidence shows a materially better path, and recording every departure and stronger alternative.

Record every departure from selected guidance in `guidance.deviations` (`note`, `why`, `owner`) with the stronger alternative you chose and why. The exact version's production snapshot pins posture, skills, directive and departures for review.

<!-- generated from templates/video/formats/colour-set-sketch.json -->
