---
name: "video-channel-3blue1brown"
description: "Reference channel decomposition: 3Blue1Brown. Turn one mathematical idea into a moving picture, so intuition arrives before the formal statement."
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
    commands: ["python3 tools/media-production/video_registry.py channels show 3blue1brown", "python3 tools/media-production/video_registry.py channels list", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Reference channel: 3Blue1Brown (`3blue1brown`)

Turn one mathematical idea into a moving picture, so intuition arrives before the formal statement.

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/3blue1brown.json`
- Kind: `educational`
- Reference: https://www.youtube.com/@3blue1brown
- Audience: Curious adults and students who want to actually understand maths, not memorise it.
- Typical runtime: 240-1500 s

**Use when:** Turn one mathematical idea into a moving picture, so intuition arrives before the formal statement.

### How the channel works (decomposed)

- **Topic selection:** Choose a single idea with a visual that can be animated (linear algebra as transforms, Fourier as circles, calculus as accumulation); prefer a question the audience half-knows rather than a syllabus topic.
- **Narrative:** Build intuition first with the simplest toy example, name the rule only once it has been seen, then generalise and connect back to the opening question. No formal definition is stated before its picture.
- **Audio and voice:** Calm, unhurried narration (Grant Sanderson) with long pauses for thought; a quiet bed; sound is almost absent so the picture and voice carry; silence on the reveal.
- **Visual grammar:** Dark type with luminous thin strokes and real typeset maths; objects transform continuously (a grid morphs under a matrix, a circle unwinds into a wave); no page chrome, no section labels.
- **Pacing:** Long beats of 60-180 s that follow the maths, not an edit rhythm; cuts are rare and happen only when the idea moves to a new object; motion is continuous within a beat.
- **Packaging (titles / thumbnails / series):** Plain question titles; thumbnails are a single clean mathematical image with little or no text; the series (Essence of Linear Algebra/Calculus) is a curriculum, not a playlist.

### Signature devices to remix

- Continuous transform of a grid/plane as a live matrix
- A graph that grows as a parameter is dragged
- A proof idea animated before it is stated
- One colour per mathematical object across the whole film

### Do not copy

- Baking maths as unchangeable images
- Section labels, slide numbers or chapter cards on screen
- Copying a specific video's script, examples or visuals
- Using the 3b1b voice/likeness or the Manim brand as our own identity

### Routes in our own library that carry the mechanism

- Formats: `video-format-math-visual-essay`, `video-format-guided-lesson`
- Code-drawn styles: `manim-math`
- Capabilities: `research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `styles`, `review`, `delivery`, `sourcing`
- Technology adapters: `manim`, `lean-proof`, `ffmpeg`, `html-film`

### Sources

- https://www.youtube.com/@3blue1brown
- templates/video/formats/math-visual-essay.json
- templates/video/styles/catalog.json
- docs/research/video/corpora/video-production-craft/lists/16-explainer-motion-design.md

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

<!-- generated from templates/video/channels/3blue1brown.json -->
