---
name: "video-format-product-as-character"
description: "The viewer remembers what the product would say or do, not just what it contains."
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
## Practice focus: Product as Character (video-format-product-as-character)

The viewer remembers what the product would say or do, not just what it contains. Read the source record at `templates/video/formats/product-as-character.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer remembers what the product would say or do, not just what it contains.

### Format contract

| Field | Value |
|---|---|
| Category | `story` |
| Promise | The viewer remembers what the product would say or do, not just what it contains. |
| Runtime | 10-40 (default 20) s |
| Aspect | 9:16, 1:1, 16:9 |
| Channels | landing-page, youtube, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **character-wants-something**: Open on the product/character wanting or reacting to something in the first second; no feature intro.

- **want** (0-5 s): The product character reveals one desire, flaw or opinion in a concrete line.
- **complication** (5-13 s): A small conflict or temptation escalates; the product's personality shows through action.
- **resolution** (13-18 s): The character chooses or changes state; product utility lands as the payoff.
- **close** (18-20 s): Name/URL in character; stop.

### Craft decisions

- **Picture:** The product or its UI is staged as a protagonist with a consistent face/voice/screen persona; simple original set or platform surface; no generic AI mascot style.
- **Type:** One character voice in type: 2-5 word lines; one display face; UI text enlarged when it speaks.
- **Motion:** Character animation follows anticipation, action, reaction; holds on reactions; 4-8 beats per 10 s; keep voice and mouth/screen state in sync.
- **Sound:** Character voice is primary with clean foley and one musical sting; no narration explaining the joke.

Design aesthetics to pair or vary: `screen-internet-claymorphism`, `neighbouring-looks-space-age-synthwave-y2k`, `stamp`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- The character has one consistent voice, face and motivation across the film.
- The product utility still lands as a real payoff; not only a mascot joke.
- Do not imitate a protected character, celebrity or existing mascot.
- Disclose synthetic voice/performance where used.
- Lines are <=5 words on screen and paced for reading.
- Reject generic AI mascot gloss; use deliberate original shapes and colours.

### Production loop

1. Define the character's one want, voice and original visual identity.
2. Write a 3-4 beat scene where the product's utility creates the resolution.
3. Build/animate the character with consistent rig and expression states.
4. Record synthetic or performed voice, sync reactions, and check muted read.
5. Export with voice/model disclosure and provenance.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Feature list in a character costume
- Borrowed or protected mascot
- Inconsistent voice/face between shots
- Generic AI mascot gloss

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#product-as-character

Technology routes to consider: `threejs`, `blender`, `asset-3d`, `remotion`, `hyperframes`, `audio-tools`, `image-tools`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/product-as-character.json -->
