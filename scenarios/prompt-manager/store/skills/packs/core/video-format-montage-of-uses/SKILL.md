---
name: "video-format-montage-of-uses"
description: "The viewer recognizes their own day inside the vignettes and wants the next one."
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
## Practice focus: Montage of Uses (video-format-montage-of-uses)

The viewer recognizes their own day inside the vignettes and wants the next one. Read the source record at `templates/video/formats/montage-of-uses.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer recognizes their own day inside the vignettes and wants the next one.

### Format contract

| Field | Value |
|---|---|
| Category | `product-launch` |
| Promise | The viewer recognizes their own day inside the vignettes and wants the next one. |
| Runtime | 15-60 (default 30) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **cold-open-vignette-run**: Open on the fastest, most concrete vignette already in motion; no title card before the first use.

- **hook** (0-4 s): First use vignette lands the habit or tension.
- **vignettes** (4-22 s): A run of 1.2-2.5 s vignettes, each one use or one consequence, cut on the track.
- **turn** (22-26 s): A single claim card names what the run means.
- **close** (26-30 s): End card with the name and one destination.

### Craft decisions

- **Picture:** Frameless diegetic shots and real hands/screens; every vignette has one dominant object and one action; use a consistent grade or graphic device to bind the run.
- **Type:** Almost no type; one 2-5 word claim card and a 4-6 word end card; use one accent word, not a caption on every shot.
- **Motion:** Music is the editor; cuts land on beats, state changes or lyric lines; 4-8 cuts per 10 s; no slow pan between vignettes.
- **Sound:** Music-led; foley supports the visible action (tap, whoosh, spray, click); no narration unless the script is written as one continuous voice line.

Design aesthetics to pair or vary: `reference-seeds-patrick-nagel`, `american-dynamism`, `surfaces-materials-finishes-halftone`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- Each vignette shows the product doing something; reject filler b-roll with no product truth.
- The claim card names the throughline of the vignettes rather than a list of features.
- No repeated identical framing for consecutive vignettes; vary scale and angle.
- Keep the product visible inside the vignettes, not only in the last logo card.
- Every cut lands with the music or an action; never cut on a dead beat.
- No fake person or borrowed creator footage without rights and disclosure.

### Production loop

1. Write the one habit or claim and list 6-12 concrete vignettes that prove it.
2. Pick the music section first; map each vignette to a beat or phrase.
3. Capture or stage each vignette at source pixels with the product visible.
4. Cut to the track, keep one graphic device binding the run, and check the mute pass.
5. Export the exact cut with music rights and provenance.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Feature list with stock b-roll
- Vignettes with no product truth
- Cutting arbitrarily rather than to the track
- Same framing held across the whole run

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#montage-of-uses

Technology routes to consider: `browser-automation-studio`, `device-studio`, `remotion`, `ffmpeg`, `audio-tools`, `image-tools`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/montage-of-uses.json -->
