---
name: "video-format-showreel"
description: "The viewer sees range, taste and craft in one pass and wants the next project or product."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "product-launch"]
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
## Practice focus: Showreel (video-format-showreel)

The viewer sees range, taste and craft in one pass and wants the next project or product. Read the source record at `templates/video/formats/showreel.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer sees range, taste and craft in one pass and wants the next project or product.

### Format contract

| Field | Value |
|---|---|
| Category | `product-launch` |
| Promise | The viewer sees range, taste and craft in one pass and wants the next project or product. |
| Runtime | 20-90 (default 45) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `1` s using **best-work-first**: Open on the strongest output already moving, not a studio logo or title card.

- **open** (0-5 s): Strongest work or output in motion, with only a small title or none.
- **run** (5-35 s): A run of 6-12 pieces grouped by rhythm or capability, each held long enough to read.
- **close** (35-45 s): Name, one-line positioning and one contact action.

### Craft decisions

- **Picture:** Full-bleed outputs with varied scale and format; a small persistent label system may name the medium; no fake project thumbnails or stock work.
- **Type:** Minimal: one label family and a 3-5 word close; let the work carry the frame.
- **Motion:** Cuts land on the beat; transitions match a shape or motion in the work; 5-8 cuts per 10 s; do not use the same transition every time.
- **Sound:** Music-led with beat-matched cuts and sound bites from the works; no voiceover tour.

Design aesthetics to pair or vary: `neo-swiss`, `supergraphics`, `surfaces-materials-finishes-halftone`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- Every shown piece is real, rights-cleared work; never substitute stock or generated work without disclosure.
- Open on the strongest output, never a logo card.
- Hold each piece long enough to read its idea; do not flash frames for speed.
- Group by a legible rhythm or capability, not an arbitrary dump.
- End on the name and one contact action in <=5 words.
- Disclose AI-generated pieces where used.

### Production loop

1. Inventory real, cleared outputs and pick the strongest opener.
2. Group pieces by rhythm or capability and map cuts to the track.
3. Export each clip at a consistent master resolution and check readability.
4. Cut, balance volume, and ensure every piece is attributed or cleared.
5. Export with source list and rights in the manifest.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Logo-first opener
- Stock or uncredited work
- Dumping every project with no rhythm
- Flash cuts that hide unreadable work

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#showreel

Technology routes to consider: `remotion`, `ffmpeg`, `hyperframes`, `asset-3d`, `browser-automation-studio`, `audio-tools`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/showreel.json -->
