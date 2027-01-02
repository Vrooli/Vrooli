---
name: "video-channel-numberphile"
description: "Reference channel decomposition: Numberphile. Let a real mathematician play with real objects on a desk until a number does something astonishing."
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
    commands: ["python3 tools/media-production/video_registry.py channels show numberphile", "python3 tools/media-production/video_registry.py channels list", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Reference channel: Numberphile (`numberphile`)

Let a real mathematician play with real objects on a desk until a number does something astonishing.

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/numberphile.json`
- Kind: `educational`
- Reference: https://www.youtube.com/@numberphile
- Audience: People who enjoy pure maths and the pleasure of a curious fact, watched for the presenter and the object.
- Typical runtime: 480-1200 s

**Use when:** Let a real mathematician play with real objects on a desk until a number does something astonishing.

### How the channel works (decomposed)

- **Topic selection:** Start from a single surprising number, object or paradox (brown paper cards, a large prime, a strange base); the guest's own curiosity picks the topic.
- **Narrative:** No formal arc: the presenter and guest pursue one fact in real time, following interest and tangents. The 'story' is the genuine process of figuring it out.
- **Audio and voice:** Unprocessed, room-real audio: the presenter's and guest's voices with card/paper sounds and room tone, a very light bed; the voice is the mix.
- **Visual grammar:** Real objects and handwriting on brown paper, shot close with shallow depth of field; hands always visible; no computer animation for the core idea.
- **Pacing:** Unhurried and conversational (10-20 min); cut-in close-ups on the object; the edit follows the conversation, not a preset rhythm.
- **Packaging (titles / thumbnails / series):** Curiosity-led titles naming the number or fact; thumbnails show an object or board; the channel is a long-running interview series with stable framing.

### Signature devices to remix

- Macro top-down cut-in on the manipulated object
- Genuine confusion/tangent left in the edit
- Handwritten working captured live
- Guest-led exploration rather than a scripted lesson

### Do not copy

- Replacing the real object with flat animation
- Over-processing the voice until the room vanishes
- Scripting away the genuine exploration
- Copying a specific video's puzzle or guest

### Routes in our own library that carry the mechanism

- Formats: `video-format-desk-science-explainer`
- Code-drawn styles: `desk-object-demo`
- Capabilities: `research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `styles`, `review`, `delivery`, `sourcing`
- Technology adapters: `ffmpeg`, `device-studio`, `audio-tools`, `video-studio`

### Sources

- https://www.youtube.com/@numberphile
- templates/video/formats/desk-science-explainer.json
- templates/video/styles/catalog.json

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

<!-- generated from templates/video/channels/numberphile.json -->
