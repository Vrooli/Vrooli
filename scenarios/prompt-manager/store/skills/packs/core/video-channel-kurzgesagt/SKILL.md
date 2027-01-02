---
name: "video-channel-kurzgesagt"
description: "Reference channel decomposition: Kurzgesagt – In a Nutshell. Make a big, often dark scientific idea feel human, hopeful and beautiful through drawn worlds and birds."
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
    commands: ["python3 tools/media-production/video_registry.py channels show kurzgesagt", "python3 tools/media-production/video_registry.py channels list", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Reference channel: Kurzgesagt – In a Nutshell (`kurzgesagt`)

Make a big, often dark scientific idea feel human, hopeful and beautiful through drawn worlds and birds.

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/kurzgesagt.json`
- Kind: `educational`
- Reference: https://www.youtube.com/@kurzgesagt
- Audience: A broad curious audience who want a cinematic, optimistic take on science and existential questions.
- Typical runtime: 300-900 s

**Use when:** Make a big, often dark scientific idea feel human, hopeful and beautiful through drawn worlds and birds.

### How the channel works (decomposed)

- **Topic selection:** Pick existential or scale-based science ideas (space, biology, the future) that excite the team; from an endless list, chosen for wonder rather than news pegs.
- **Narrative:** Open on a startling consequence, explain the ordinary mechanism first, zoom out to scale, take one bittersweet turn, then end on honest hope. The metaphor is drawn and extended across each beat.
- **Audio and voice:** Warm, friendly narration over original cinematic felt/pad music composed to the finished picture; the narration is recorded after illustration, before animation; sound design is subtle.
- **Visual grammar:** Layered flat-vector scenes in deep saturated colour on a dark ground; simple characters (their birds) with clear gaze; depth from parallax; a huge amount of hand-animated detail.
- **Pacing:** Deliberate and cinematic (5-12 min); scenes hold long enough to wonder; motion is hand-paced, not ad-paced.
- **Packaging (titles / thumbnails / series):** Emotional, plain-language titles; thumbnails are a single dramatic drawn scene, often with a bird; strong visual brand via one palette and character set.

### Signature devices to remix

- Multi-plane parallax stage with foreground/midground/background
- One drawn metaphor extended, not a bullet list
- A bittersweet tonal sting at the turn
- Original music written to the locked picture

### Do not copy

- Copying their bird mascot, palette, music or exact illustrations
- Cloning their scripts or episode topics
- Presenting uncited numbers as settled science
- Using 3D/photoreal textures that break the flat world

### Routes in our own library that carry the mechanism

- Formats: `video-format-science-animation-explainer`
- Code-drawn styles: `flat-vector-explainer`
- Capabilities: `research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `styles`, `review`, `delivery`, `sourcing`
- Technology adapters: `html-film`, `ffmpeg`, `image-tools`, `blender`

### Sources

- https://www.youtube.com/@kurzgesagt
- templates/video/formats/science-animation-explainer.json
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

<!-- generated from templates/video/channels/kurzgesagt.json -->
