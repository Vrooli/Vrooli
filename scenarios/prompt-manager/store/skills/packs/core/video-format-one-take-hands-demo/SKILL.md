---
name: "video-format-one-take-hands-demo"
description: "The viewer believes the product really works after watching one continuous take."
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
## Practice focus: One-Take Hands Demo (video-format-one-take-hands-demo)

The viewer believes the product really works after watching one continuous take. Read the source record at `templates/video/formats/one-take-hands-demo.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer believes the product really works after watching one continuous take.

### Format contract

| Field | Value |
|---|---|
| Category | `product-launch` |
| Promise | The viewer believes the product really works after watching one continuous take. |
| Runtime | 30-240 (default 90) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `1` s using **product-in-frame-first**: Put the product and a real hand in frame on the first beat; no title card or intro pan.

- **establish** (0-8 s): Product and surface are already in frame; one hand enters and begins the real task.
- **use** (8-72 s): Continuous unedited use from start to result; one camera, no cuts, no overlay graphics.
- **close** (72-90 s): Hands leave or the result remains; optional end card after the take, not over it.

### Craft decisions

- **Picture:** Overhead or fixed 30-45 degree locked camera on a neutral real surface; soft even light; the product screen or mechanism faces camera; no cuts or overlay text inside the take.
- **Type:** No type inside the take; optional end card in one clean family at 4-6% frame height.
- **Motion:** No editorial cuts or speed ramps; the pace is the hand and the product; keep the full take for trust.
- **Sound:** Real foley only or one quiet bed; no voiceover describing what is already visible; no whoosh transitions.

Design aesthetics to pair or vary: `soft-focus-screened`, `surfaces-materials-finishes-paper`, `japanese-swiss`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- The take is genuinely one continuous shot; do not hide cuts with wipes or masks.
- The product works unedited; reject a demo that needs post-production to look functional.
- Hands are visible and the object is in focus at phone width.
- No overlay captions or highlight boxes inside the take.
- Keep lighting and surface consistent for the full take.
- End with the real result or pristine product, not a feature list.

### Production loop

1. Confirm the product works unedited and choose one continuous task.
2. Lock the camera, light the surface, and place product and hands in frame.
3. Record a full clean take with real foley and no stopping.
4. Review at phone width and confirm the result is visible; do not cut the take.
5. Export the take plus optional end card separately.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Hidden cuts disguised as a one-take
- Product that only works with post tricks
- Overlay labels covering the screen
- Shaky uncontrolled camera

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#one-take-hands-demo

Technology routes to consider: `device-studio`, `browser-automation-studio`, `ffmpeg`, `audio-tools`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/one-take-hands-demo.json -->
