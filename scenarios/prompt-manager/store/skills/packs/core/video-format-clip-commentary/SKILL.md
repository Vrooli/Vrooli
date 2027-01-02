---
name: "video-format-clip-commentary"
description: "Produce a clip-commentary film that shows the exact attributed source and adds fair analysis, context and a verdict."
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
## Practice focus: Clip Commentary / News Reaction (video-format-clip-commentary)

Produce a clip-commentary film that shows the exact attributed source and adds fair analysis, context and a verdict. Read the source record at `templates/video/formats/clip-commentary.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer sees the exact thing being discussed and comes away with a sharper read than the clip alone.

### Format contract

| Field | Value |
|---|---|
| Category | `longform-education` |
| Promise | The viewer sees the exact thing being discussed and comes away with a sharper read than the clip alone. |
| Runtime | 360-900 (default 540) s |
| Aspect | 16:9, 9:16 |
| Channels | youtube, youtube-shorts |
| Evidence grade | `directional` |

### Hook and structure

Open in `6` s using **contrarian**: Show the clip's key moment immediately and state the question or claim it raises.

- **the-clip-claim** (0-20 s): Show the decisive 5-10 s of the source and say what is at stake.
- **our-read** (20-120 s): Our analysis of what was actually said; separate fact from spin.
- **context** (120-300 s): The missing context that changes how the clip reads; bring receipts.
- **counterpoint** (300-480 s): The strongest case against our read, fairly stated.
- **verdict** (480-540 s): A clear verdict and what would change it; no pile-on.

### Craft decisions

- **Picture:** Short attributed clips and a specific post or screenshot as the spine, with animated callouts and on-screen citations; our own commentary carries the analysis.
- **Type:** Callout type for quotes and claims; source label always visible on third-party footage; captions on.
- **Motion:** Punch-ins to the exact quoted moment, callouts that underline the claim, hard cuts; the clip itself is never re-timed deceptively.
- **Sound:** Our voice leads; source audio ducked but audible on the quoted moment; one motif for the verdict.

Design aesthetics to pair or vary: `neo-swiss`, `tech-spec`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; the first seconds name the subject, artefact or question.
- Every factual claim traces to a cited source or a captured artefact, or is explicitly marked as a gap or an intuition.
- No page chrome: no section labels, slide numbers, headers, footers, counters or progress bars ever appear in frame.
- One idea per beat; every beat resolves before the next begins.
- Type is legible at phone width and stays inside platform masks; captions are timed to the mix.

### Production loop

1. Capture the exact source moment or post with a timestamp and licence note.
2. Write the analysis and the counterargument before editing.
3. Edit the shortest clips that make the point, with on-screen attribution and our commentary.
4. Check the read is fair and the clips are not misleadingly trimmed.
5. Register the master with the source pack; the operator confirms rights before publishing.

### Disclosure and rights

Attribute every clip and post on screen; keep commentary and critique present so the use is transformative; never present commentary as the source's own words.

### Failure modes

- Re-uploading a whole third-party video
- Misleading trims that change the meaning
- A pile-on with no counterargument
- Unattributed clips
- Using a person's likeness for engagement without cause

### Where the evidence lives

- templates/video/channels/fireship.json
- templates/video/capabilities/sourcing.json
- templates/video/adapters/clip-harvest.json

Technology routes to consider: `clip-harvest`, `ffmpeg`, `html-film`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/clip-commentary.json -->
