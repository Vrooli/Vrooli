---
name: "video-format-archive-documentary"
description: "Produce an archive/public-domain documentary that shows the primary evidence in order, states the gaps, and attributes every asset."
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
## Practice focus: Archive / Public-Domain Documentary (video-format-archive-documentary)

Produce an archive/public-domain documentary that shows the primary evidence in order, states the gaps, and attributes every asset. Read the source record at `templates/video/formats/archive-documentary.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer trusts the film because the primary evidence is shown and its limits are stated.

### Format contract

| Field | Value |
|---|---|
| Category | `longform-education` |
| Promise | The viewer trusts the film because the primary evidence is shown and its limits are stated. |
| Runtime | 600-1500 (default 900) s |
| Aspect | 16:9 |
| Channels | youtube |
| Evidence grade | `directional` |

### Hook and structure

Open in `12` s using **investigator**: Open on the decisive archive moment itself, then ask the question the film answers.

- **the-moment** (0-30 s): Show the archive moment or still; name what it is and why it matters.
- **best-evidence** (30-240 s): Walk the strongest evidence in order; caption each source and its date.
- **expert-context** (240-540 s): Host or interview plus animation to explain the mechanism the footage cannot show.
- **what-we-dont-know** (540-780 s): State the gaps and the contested parts honestly.
- **stakes** (780-900 s): Why it matters now; end on the open question, not a summary slide.

### Craft decisions

- **Picture:** Archive footage and stills as the spine, with clean animated diagrams and a host presence; every archive asset carries an on-screen source and date; colour treated consistently.
- **Type:** Documentary lower-thirds for sources and dates; clear sans for data; captions always on.
- **Motion:** Motivated moves on stills (slow push), diagrams that draw the mechanism, hard cuts on evidence; archive at native speed.
- **Sound:** Original score under a measured host; archive audio preserved and ducked; ambience matched across clips.

Design aesthetics to pair or vary: `space-age`, `reference-seeds-nasa-graphics-standards-manual`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; the first seconds name the subject, artefact or question.
- Every factual claim traces to a cited source or a captured artefact, or is explicitly marked as a gap or an intuition.
- No page chrome: no section labels, slide numbers, headers, footers, counters or progress bars ever appear in frame.
- One idea per beat; every beat resolves before the next begins.
- Type is legible at phone width and stays inside platform masks; captions are timed to the mix.

### Production loop

1. Assemble the evidence pack first: archive clips, stills, documents, with rights and dates.
2. Check rights per asset; prefer public-domain/agency material and record terms.
3. Script around the strongest evidence, stating gaps explicitly.
4. Build the film: archive spine, animated diagrams, host and score.
5. Register the master with a full provenance inventory (source, date, licence).

### Disclosure and rights

Attribute every archive asset with source and date; mark dramatised reconstructions and speculative claims on screen.

### Failure modes

- Unattributed or unlicensed archive footage
- Filling the gaps with unrelated stock
- Presenting speculation as established fact
- Treating 'public on the web' as 'cleared'
- A wall of archival clips with no explanation

### Where the evidence lives

- templates/video/channels/pbs-space-time.json
- templates/video/channels/everyday-astronaut.json
- templates/video/capabilities/sourcing.json

Technology routes to consider: `clip-harvest`, `ffmpeg`, `html-film`, `audio-tools`, `video-studio`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/archive-documentary.json -->
