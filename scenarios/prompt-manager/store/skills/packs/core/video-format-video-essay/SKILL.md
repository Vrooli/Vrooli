---
name: "video-format-video-essay"
description: "Produce a thesis-driven long-form video essay with real, attributed evidence, a fair counterargument and a conclusion the evidence supports."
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
## Practice focus: Long-Form Video Essay (video-format-video-essay)

Produce a thesis-driven long-form video essay with real, attributed evidence, a fair counterargument and a conclusion the evidence supports. Read the source record at `templates/video/formats/video-essay.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer leaves with a sharper argument than they arrived with, and knows what evidence it rests on.

### Format contract

| Field | Value |
|---|---|
| Category | `longform-education` |
| Promise | The viewer leaves with a sharper argument than they arrived with, and knows what evidence it rests on. |
| Runtime | 480-1800 (default 900) s |
| Aspect | 16:9 |
| Channels | youtube |
| Evidence grade | `directional` |

### Hook and structure

Open in `10` s using **contrarian**: State the surprising claim plainly, then promise the evidence, without a greeting or a channel intro.

- **claim** (0-40 s): The counterintuitive thesis in two sentences; name the subject.
- **why-you-believe-it** (40-240 s): Charitably state the common view and the evidence people use for it.
- **the-evidence** (240-540 s): Bring the primary evidence: clips, documents, data, screenshots, with sources on screen.
- **the-complication** (540-780 s): The strongest counterargument and what it changes; do not strawman.
- **what-it-means** (780-900 s): The revised claim, what would change it, and why it matters; no summary slide.

### Craft decisions

- **Picture:** A mix of real archive footage, animated maps/graphics, on-screen text and a talking head; the texture changes with the evidence; every third-party clip is attributed on screen.
- **Type:** Editorial type for claims and citations; source lower-thirds for evidence; captions always on.
- **Motion:** Motivated motion: maps that draw, text that underlines the point, cuts that land on evidence; no decorative transitions.
- **Sound:** Original score under a clear voice; duck under archive audio; one motif for the thesis.

Design aesthetics to pair or vary: `neo-swiss`, `surfaces-materials-finishes-halftone`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; the first seconds name the subject, artefact or question.
- Every factual claim traces to a cited source or a captured artefact, or is explicitly marked as a gap or an intuition.
- No page chrome: no section labels, slide numbers, headers, footers, counters or progress bars ever appear in frame.
- One idea per beat; every beat resolves before the next begins.
- Type is legible at phone width and stays inside platform masks; captions are timed to the mix.

### Production loop

1. Write the thesis and the honest counterargument first; list the evidence each part needs.
2. Source and clear the evidence: archive, documents, data, screenshots, with provenance and rights notes.
3. Draft the script and the on-screen citation plan; keep one idea per beat.
4. Build the picture: talking head, archive, maps, graphics, with attributed sources on screen.
5. Review with a cold viewer for whether the argument lands; register the master with a source pack.

### Disclosure and rights

Attribute every third-party clip and each contested claim on screen; distinguish fact, inference and opinion.

### Failure modes

- A rant with no counterargument or evidence
- Unattributed third-party clips
- On-screen text repeated verbatim in the narration
- Stock b-roll standing in for missing evidence
- A conclusion the evidence does not support

### Where the evidence lives

- templates/video/channels/big-think.json
- templates/video/capabilities/sourcing.json
- docs/research/video/corpora/video-story-and-formats/lists/04-story-structure.md

Technology routes to consider: `clip-harvest`, `ffmpeg`, `html-film`, `ai-avatar`, `prose-studio`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/video-essay.json -->
