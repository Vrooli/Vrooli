---
name: "video-format-desk-science-explainer"
description: "Produce a presenter-led desk explainer where real objects or a worked calculation carry the idea, captured patiently and mixed naturally."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "longform-education"]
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
## Practice focus: Desk / Hands-On Science Explainer (video-format-desk-science-explainer)

Produce a presenter-led desk explainer where real objects or a worked calculation carry the idea, captured patiently and mixed naturally. Read the source record at `templates/video/formats/desk-science-explainer.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer trusts the idea because a real person manipulated real things to show it, and can follow the working.

### Format contract

| Field | Value |
|---|---|
| Category | `longform-education` |
| Promise | The viewer trusts the idea because a real person manipulated real things to show it, and can follow the working. |
| Runtime | 480-1200 (default 720) s |
| Aspect | 16:9 |
| Channels | youtube |
| Evidence grade | `directional` |

### Hook and structure

Open in `10` s using **teacher**: Start mid-task with the presenter's hands on a concrete object or calculation and say what is interesting about it.

- **object-on-the-desk** (0-30 s): Show the object or the first line of the calculation; name the thing, not the topic.
- **first-attempt** (30-180 s): Try the obvious method and let it get somewhere or fail visibly.
- **complication** (180-420 s): A counterexample, a bigger object or a harder case that forces a better idea.
- **the-real-idea** (420-660 s): Build the actual idea on the board or with the objects; one step at a time, hand-paced.
- **aside-and-close** (660-720 s): An aside or a related curiosity, then a plain close; no summary card.

### Craft decisions

- **Picture:** Real objects on a real desk captured close: cards, counters, chalkboard maths and handwriting; hands and material visible; warm shallow depth of field; one accent.
- **Type:** Handwritten or chalk board maths; an occasional lower-third name card only; no paragraph text.
- **Motion:** Real-time handling, cut-in over-the-shoulder close-ups, occasional top-down; motion is the hand's, not the edit's.
- **Sound:** Room tone, paper and material sounds, a soft bed; the voice is the mix; minimal SFX.

Design aesthetics to pair or vary: `surfaces-materials-finishes-paper`, `mood-print-looks-botanical-general`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; the first seconds name the subject, artefact or question.
- Every factual claim traces to a cited source or a captured artefact, or is explicitly marked as a gap or an intuition.
- No page chrome: no section labels, slide numbers, headers, footers, counters or progress bars ever appear in frame.
- One idea per beat; every beat resolves before the next begins.
- Type is legible at phone width and stays inside platform masks; captions are timed to the mix.
- The core demonstration is a real object or a handwritten/chalk calculation, not computer animation.

### Production loop

1. Choose one idea that needs an object or a worked calculation to make sense.
2. Rehearse the demonstration; keep the camera on the hands and the material, and caption the board maths.
3. Shoot the main camera plus macro top-down cut-ins; keep the asides and the honest confusion.
4. Mix naturally: room tone and material sounds with a soft bed; the voice leads.
5. Register the exact master with source notes; no animation stand-in for a real object.

### Disclosure and rights

Disclose any staged or re-shot demonstration; keep the material factual.

### Failure modes

- Replacing real objects with flat animation
- Processing the voice until the room disappears
- Ad-style pacing that removes the thinking
- Chalk or board maths too small to read
- Editing out every mistake and aside so the thinking looks artificial

### Where the evidence lives

- templates/video/channels/numberphile.json
- templates/video/channels/computerphile.json
- templates/video/styles/catalog.json

Technology routes to consider: `ffmpeg`, `video-studio`, `device-studio`, `audio-tools`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/desk-science-explainer.json -->
