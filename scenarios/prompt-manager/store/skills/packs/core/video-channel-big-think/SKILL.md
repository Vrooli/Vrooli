---
name: "video-channel-big-think"
description: "Reference channel decomposition: Big Think. Put a serious expert's argument in front of the viewer and let them make the case, with evidence and nuance."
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
    commands: ["python3 tools/media-production/video_registry.py channels show big-think", "python3 tools/media-production/video_registry.py channels list", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Reference channel: Big Think (`big-think`)

Put a serious expert's argument in front of the viewer and let them make the case, with evidence and nuance.

This is a **decomposition of a real reference channel**, not a template to copy. Extract the mechanism — how topics are chosen, how the story is told, how it sounds, how it is drawn, how it is paced, how it is packaged — and remix it with other references and our own intent. Never copy a channel's exact script, voice, likeness, characters, logos, thumbnails or protected assets, and never post into their niche as a clone.

- Record: `templates/video/channels/big-think.json`
- Kind: `educational`
- Reference: https://www.youtube.com/@bigthink
- Audience: Intellectually curious adults who want a considered argument, not a hot take.
- Typical runtime: 300-1500 s

**Use when:** Put a serious expert's argument in front of the viewer and let them make the case, with evidence and nuance.

### How the channel works (decomposed)

- **Topic selection:** Recruit a credible expert with a real thesis; topics are big questions (mind, society, science) with an argument the expert can defend.
- **Narrative:** A clear thesis, the expert's reasoning, the evidence, and the strongest counterpoint; the argument is the story.
- **Audio and voice:** Interview-quality audio, a restrained score, expert's voice leading; archive is ducked.
- **Visual grammar:** A talking-head interview plus archive, maps and simple graphics; editorial titles for the thesis; a clean, sober look.
- **Pacing:** Measured; cuts on argument beats; graphics support the claim; not fast-cut.
- **Packaging (titles / thumbnails / series):** Thesis-led titles; thumbnails show the expert and a single idea; published as short argument clips and long interviews.

### Signature devices to remix

- Expert thesis stated plainly at the top
- On-screen citation of the evidence
- The counterargument stated fairly
- Editorial lower-thirds for claims

### Do not copy

- A rant with no expert or evidence
- Clip-mining a person out of context
- Copying an expert's likeness/clip without licence
- Missing the counterargument

### Routes in our own library that carry the mechanism

- Formats: `video-format-video-essay`
- Code-drawn styles: `swiss-motion`
- Capabilities: `research`, `prose`, `capture`, `broll`, `voice`, `music`, `edit`, `approaches`, `styles`, `review`, `delivery`, `sourcing`
- Technology adapters: `clip-harvest`, `ffmpeg`, `html-film`, `ai-avatar`

### Sources

- https://www.youtube.com/@bigthink
- templates/video/formats/video-essay.json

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

<!-- generated from templates/video/channels/big-think.json -->
