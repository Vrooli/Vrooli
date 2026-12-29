---
name: "video-format-character-animation-explainer"
description: "The viewer can retell the mechanism through the characters' action, not through bullet points."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "explainer"]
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
## Practice focus: Character Animation Explainer (video-format-character-animation-explainer)

The viewer can retell the mechanism through the characters' action, not through bullet points. Read the source record at `templates/video/formats/character-animation-explainer.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer can retell the mechanism through the characters' action, not through bullet points.

### Format contract

| Field | Value |
|---|---|
| Category | `explainer` |
| Promise | The viewer can retell the mechanism through the characters' action, not through bullet points. |
| Runtime | 30-120 (default 70) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | youtube, landing-page, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **character-encounters-mechanism**: Open on a character meeting the problem or object in action; no narrator intro over a static slide.

- **problem** (0-10 s): A character tries something and hits the real mechanism or constraint.
- **explain** (10-45 s): The character tests or changes one variable; the world shows the consequence visually.
- **proof** (45-60 s): The mechanism resolves or compares two states on the same character/world.
- **close** (60-70 s): One-line takeaway and name; no credit crawl.

### Craft decisions

- **Picture:** A consistent illustrated or 3D world with one character per role and a visible causal mechanism; no white-background PowerPoint, no random stock icons.
- **Type:** One characterful display face plus one text face; labels 2.6%+ of short side; <=5 words per callout; demystify with labels attached to the mechanism.
- **Motion:** Anticipation and consequence drive each state change; objects move with weight; 3-5 state changes per 10 s; no linear slides.
- **Sound:** One narrator at 2.3-2.6 words/s or clear character voices; sound effects mark state changes; music low under voice.

Design aesthetics to pair or vary: `reference-seeds-googie-signs`, `botanical`, `surfaces-materials-finishes-halftone`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- Every explanation beat is shown as a causal change in the world, not as on-screen bullet text.
- The character and world stay consistent across shots; no identity drift.
- Callout text is <=5 words and sits beside the object, not over a face.
- One mechanism per film; reject feature-list scripts.
- Captions stay inside platform safe zones and sounding-out passes muted.
- Disclose synthetic voice/imagery where used.

### Production loop

1. Write the one mechanism and a character action that demonstrates it.
2. Design the character, world and causal prop with consistent scale/colour.
3. Storyboard cause-effect beats with the exact on-screen labels.
4. Animate state changes, record narration, and test comprehension muted and sound-only.
5. Export with script, captions and provenance.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- White-background slide deck with an icon
- Talking-head narration over static diagrams
- Feature list with no causal mechanism
- Inconsistent character design between shots

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#character-animation-explainer

Technology routes to consider: `blender`, `asset-3d`, `remotion`, `hyperframes`, `audio-tools`, `image-tools`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/character-animation-explainer.json -->
