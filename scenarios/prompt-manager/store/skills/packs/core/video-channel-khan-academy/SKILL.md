---
name: "video-channel-khan-academy"
description: "Reference channel decomposition: Khan Academy. Teach one skill step by step, slowly enough that a learner can follow and then try it alone."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "channel", "educational"]
  icon: "youtube"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py channels show khan-academy", "python3 tools/media-production/video_registry.py channels list", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Reference channel: Khan Academy (`khan-academy`)

Teach one skill step by step, slowly enough that a learner can follow and then try it alone.

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/khan-academy.json`
- Kind: `educational`
- Reference: https://www.youtube.com/@khanacademy
- Audience: Students and self-learners who want to be able to do the thing, not just hear about it.
- Typical runtime: 300-1200 s

**Use when:** Teach one skill step by step, slowly enough that a learner can follow and then try it alone.

### How the channel works (decomposed)

- **Topic selection:** Work backwards from a curriculum skill (a procedure, a worked problem type) that a learner must be able to perform; choose the clearest example.
- **Narrative:** State the goal, work one example step by step with pauses, name the rule the steps shared, do a second example with the viewer predicting the next step, then pose a sibling problem.
- **Audio and voice:** Calm instructional voice, slow and clear; quiet room-tone bed; no music competing with the explanation; deliberate pauses.
- **Visual grammar:** A whiteboard/tablet surface with one step per beat, colour-coded by meaning, generous negative space, the working written live; no page chrome.
- **Pacing:** Slow and pedagogical; a beat per step; pauses after each step; pace set by comprehension, not retention editing.
- **Packaging (titles / thumbnails / series):** Plain skill-named titles; thumbnails are a readable board or problem; content is organised as courses and units.

### Signature devices to remix

- One step on screen at a time with a pause
- A worked example followed by a 'your turn' sibling problem
- One colour per quantity
- The rule stated only after the steps

### Do not copy

- Going too fast with no pauses
- Showing the whole working before explaining a step
- Dense paragraphs on screen
- Copying a specific lesson verbatim

### Routes in our own library that carry the mechanism

- Formats: `video-format-guided-lesson`, `video-format-math-visual-essay`
- Code-drawn styles: `manim-math`, `hand-drawn-doodle`
- Capabilities: `research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `styles`, `review`, `delivery`, `sourcing`
- Technology adapters: `html-film`, `ffmpeg`, `audio-tools`, `prose-studio`

### Sources

- https://www.youtube.com/@khanacademy
- templates/video/formats/guided-lesson.json

Thin generated skill: edit the channel record in `templates/video/channels/` or add a new one, then run `python3 tools/media-production/video_registry.py validate` and `sync-skills`. Do not edit generated SKILL.md by hand.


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

<!-- generated from templates/video/channels/khan-academy.json -->
