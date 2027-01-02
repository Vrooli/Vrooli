---
name: "video-format-guided-lesson"
description: "Produce a calm guided lesson that works one example step by step with pauses, states the rule, and hands the viewer a sibling problem."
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
## Practice focus: Guided Lesson (video-format-guided-lesson)

Produce a calm guided lesson that works one example step by step with pauses, states the rule, and hands the viewer a sibling problem. Read the source record at `templates/video/formats/guided-lesson.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer can solve the worked problem's sibling themselves after one watch.

### Format contract

| Field | Value |
|---|---|
| Category | `longform-education` |
| Promise | The viewer can solve the worked problem's sibling themselves after one watch. |
| Runtime | 300-1200 (default 600) s |
| Aspect | 16:9, 9:16 |
| Channels | youtube, youtube-shorts |
| Evidence grade | `directional` |

### Hook and structure

Open in `8` s using **teacher**: Open on the exact problem the lesson will solve and why it is worth being able to do.

- **goal** (0-20 s): State the problem and the skill; no greeting.
- **worked-example** (20-180 s): Work one example out loud, one step on screen at a time, pausing after each.
- **the-rule** (180-300 s): Name the general rule the steps shared, then restate it plainly.
- **practice-together** (300-480 s): A second example with the viewer predicting the next step before it appears.
- **your-turn** (480-600 s): Pose a sibling problem, give the first step only, and stop.

### Craft decisions

- **Picture:** A tablet or whiteboard surface with one step per beat, colour-coded by meaning; the hand writes the working; generous negative space; no page chrome.
- **Type:** Handwritten or clean sans for the working; one colour per quantity; captions longer-lived and readable.
- **Motion:** Step-by-step writes with a visible hand, pauses after each step, highlights that move to the current term.
- **Sound:** Quiet room-tone bed and a calm voice; soft pen sounds; no music fighting the explanation.

Design aesthetics to pair or vary: `surfaces-materials-finishes-paper`, `visible-grid`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; the first seconds name the subject, artefact or question.
- Every factual claim traces to a cited source or a captured artefact, or is explicitly marked as a gap or an intuition.
- No page chrome: no section labels, slide numbers, headers, footers, counters or progress bars ever appear in frame.
- One idea per beat; every beat resolves before the next begins.
- Type is legible at phone width and stays inside platform masks; captions are timed to the mix.

### Production loop

1. Pick one skill and one worked example that exercises it fully.
2. Write the steps as the viewer would see them, one per beat, with a pause after each.
3. Record the calm narration; keep the pace slower than entertainment pacing.
4. Build the whiteboard/tablet picture with one colour per quantity.
5. Check a fresh viewer can predict the next step by the second example; register the master.

### Disclosure and rights

No special disclosure beyond honest maths; cite the source of any external example.

### Failure modes

- Going too fast with no pauses
- Showing the whole working before explaining a step
- More than one colour per quantity, or colour with no meaning
- Dense text on screen instead of written working
- No problem for the viewer to try

### Where the evidence lives

- templates/video/channels/khan-academy.json
- docs/research/video/corpora/video-production-craft/lists/16-explainer-motion-design.md

Technology routes to consider: `html-film`, `ffmpeg`, `audio-tools`, `prose-studio`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/guided-lesson.json -->
