---
name: "video-format-changelog-roundup"
description: "A viewer can scan the whole release in one pass and name each shipped change."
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
## Practice focus: Changelog Roundup (video-format-changelog-roundup)

A viewer can scan the whole release in one pass and name each shipped change. Read the source record at `templates/video/formats/changelog-roundup.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A viewer can scan the whole release in one pass and name each shipped change.

### Format contract

| Field | Value |
|---|---|
| Category | `product-launch` |
| Promise | A viewer can scan the whole release in one pass and name each shipped change. |
| Runtime | 45-180 (default 75) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **agenda-then-sections**: Open on the title and a 3-6 item agenda already moving; never a talking-head intro before the list.

- **title** (0-6 s): Title plus agenda of the shipped releases, each named in 1-3 words.
- **sections** (6-60 s): One section per feature: section word for about 1 s, setup for 2 s, real UI state for 5-8 s.
- **close** (60-75 s): Sign-off card with the release name, URL and one action.

### Craft decisions

- **Picture:** Real UI cropped to the working area with crisp cursor cues; each section gets its own ground colour or paper texture; section cards are the only big type.
- **Type:** Bold grotesk or wide mono section words at 10-12% frame height; one consistent section-card scale; labels stay >=2.6% of short side.
- **Motion:** Hard section cuts or a single wipe between releases; within a section, zoom on the field or menu that changed; no uniform fade on every card.
- **Sound:** Music-led with soft UI ticks and a distinct accent hit per section; optional short host voice; keep a quiet bed under narration.

Design aesthetics to pair or vary: `screen-internet-bento-grid-2023`, `neo-swiss`, `visible-grid`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- One section card per shipped feature; reject a section with no visible UI change.
- No fake or mock UI for a feature that exists; capture the real release build.
- Title and agenda appear within 6 seconds; each section word is readable at phone width.
- Do not hold one editor screenshot for the whole film; each section shows the changed state.
- Keep the section count honest: a long feature list belongs in docs, not the video.
- End on the release name and one destination, not a feature dump.

### Production loop

1. List the shipped features and collect a real capture for each.
2. Order sections by audience impact; write only one section word and one setup line per feature.
3. Record or stage each UI state; reject loading, empty or placeholder frames.
4. Cut sections to the music or host pace; check each section word at phone width.
5. Export with captured build, claims and exact section list in the manifest.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Keynote talk with no scannable agenda
- Fake UI or feature not in the build
- One section per menu item
- Ending on a feature list

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#changelog-roundup

Technology routes to consider: `browser-automation-studio`, `device-studio`, `hyperframes`, `remotion`, `ffmpeg`, `audio-tools`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/changelog-roundup.json -->
