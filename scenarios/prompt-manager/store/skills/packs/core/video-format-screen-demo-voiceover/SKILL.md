---
name: "video-format-screen-demo-voiceover"
description: "Produce a narrated screen-demo or how-to video from one real task, with answer-first hook, planned zoom proof and clean voice/caption timing."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "product-launch"]
  icon: "monitor-play"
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
## Practice focus: Screen Demo Voiceover (video-format-screen-demo-voiceover)

Produce a narrated screen-demo or how-to video from one real task, with answer-first hook, planned zoom proof and clean voice/caption timing. Read the source record at `templates/video/formats/screen-demo-voiceover.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A viewer who already cares learns the exact task and result without a feature tour.

### Format contract

| Field | Value |
|---|---|
| Category | `product-launch` |
| Promise | A viewer who already cares learns the exact task and result without a feature tour. |
| Runtime | 45-270 (default 120) s |
| Aspect | 16:9, 9:16 |
| Channels | youtube, landing-page, help-center, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `3` s using **answer-first**: Open on the first step already in progress or the finished answer; no greeting, no 'today we are going to talk about'.

- **hook** (0-5 s): State the outcome in the voice and show its first step at once.
- **staged-task** (5-60 s): One scenario from empty/real state to a visible result; new state every 2-3 s.
- **zoom-proof** (60-90 s): Punch in 150-250% on the decisive field or result.
- **close** (90-120 s): Show the finished artifact and the next action; no summary of every menu.

### Craft decisions

- **Picture:** Full-frame real UI or a clean macOS window near 90% width; 150-250% zoom crops on the decisive field; system cursor; optional presenter bubble <= 24% frame height; never split 50/50 with unreadable UI.
- **Type:** UI text only unless a callout names the decisive change; callouts 2-4 words, placed beside not over the subject; reading speed <= 20 chars/s for captions.
- **Motion:** Pace comes from cursor and state changes; cut on action; smooth zoom pushes with ease both ends; no random sweep transitions.
- **Sound:** One clear voice at 2.2-2.5 words/s, music almost absent or very low (-30 LUFS relative) under explanation; silence can mark the proof moment.

Design aesthetics to pair or vary: `japanese-swiss`, `surfaces-materials-finishes-fluted-reeded-glass`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- No tooltip or menu is held for more than 4 s without a zoom or change.
- Captions match spoken words and stay within safe zones; sidecar text retained.

### Production loop

1. Write the task and the observable result; define what is deliberately out of scope.
2. Record at sufficient source resolution with a dressed real state; keep reject takes.
3. Build the edit around state changes and zooms; time narration after picture lock or to marked cues.
4. Check phone-width readability, caption alignment and the decisive result.

### Disclosure and rights

Disclose synthetic voice or generated b-roll at birth and apply platform AI-content labelling where required.

### Failure modes

- Menu-order feature tour
- 50/50 split with shrunken UI
- Unreadable UI with 'pause the video'
- Greeting opener

### Where the evidence lives

- library/marketing-creative/lists/01-video-style-vocabulary.md#screen-demo-voiceover
- library/video-production-craft/lists/03-safe-zones-and-legibility.md

Technology routes to consider: `browser-automation-studio`, `device-studio`, `hyperframes`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/screen-demo-voiceover.json -->
