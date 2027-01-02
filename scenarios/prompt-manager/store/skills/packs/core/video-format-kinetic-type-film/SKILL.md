---
name: "video-format-kinetic-type-film"
description: "Create a kinetic-type manifesto film where typography carries the argument, cards enter with varied motion and real product proofs punctuate the claims."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "product-launch"]
  icon: "type"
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
## Practice focus: Kinetic Type Manifesto (video-format-kinetic-type-film)

Create a kinetic-type manifesto film where typography carries the argument, cards enter with varied motion and real product proofs punctuate the claims. Read the source record at `templates/video/formats/kinetic-type-film.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A muted viewer understands the thesis and remembers the key phrase.

### Format contract

| Field | Value |
|---|---|
| Category | `product-launch` |
| Promise | A muted viewer understands the thesis and remembers the key phrase. |
| Runtime | 20-90 (default 45) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, x, linkedin, youtube |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **claim-about-the-viewer**: First card is a claim about the world/viewer in <= 8 words, not the product name.

- **claim** (0-7 s): One assertion on a bold ground; 1-4 words per card, 1.2-2 s holds.
- **promise** (7-20 s): Brand + promise + one number as proof.
- **demo-proof** (20-36 s): Cropped real product proofs inserted between cards.
- **close** (36-45 s): Wordmark + one-line action; hold 2-3 s.

### Craft decisions

- **Picture:** One colour or material ground per act; type is the hero; real product cropped tight as texture/proof, not a full screenshot; one accent word/phrase per card; no floating glass cards on a dark void.
- **Type:** One geometric grotesk or editorial pairing; sentence case; card text 6-9% frame height, numerals up to 3x; one family voices the film; tight but readable tracking; card enters word-by-word or weight-wave.
- **Motion:** Cards enter with blur/weight/word-rise or split-flap; 0.3 s per word + 0.2 s per word reading hold; no uniform fade on every card; at least 3 different entrance kinds in a >30 s film.
- **Sound:** Rhythmic electronic/percussive bed; type ticks sync to cards; optional sparse voice; avoid wall-to-wall whooshes.

Design aesthetics to pair or vary: `japanese-swiss`, `surfaces-materials-finishes-thermal-gradient`, `reference-seeds-y2k-sony-ads`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- Every card is readable at phone width and held long enough to read once.
- No card states a number or claim that is not backed by the film or approved evidence.

### Production loop

1. Write the thesis in 8-12 cards of 1-4 words plus one numeric proof and close.
2. Choose ground/material and one type family; record style card.
3. Build card timing and entrance variety; insert tight real product crops.
4. Check muted comprehension, card reading time and phone-width fit.

### Disclosure and rights

Disclose AI-generated imagery; use shipped marks/fonts with licence provenance.

### Failure modes

- Everything fades the same way
- Centred dark void with glow
- Too much text per card
- Claims with no real proof

### Where the evidence lives

- library/marketing-creative/lists/01-video-style-vocabulary.md#kinetic-type-manifesto
- library/marketing-creative/lists/03-launch-hooks-and-scripts.md

Technology routes to consider: `hyperframes`, `remotion`, `ffmpeg`, `image-tools`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/kinetic-type-film.json -->
