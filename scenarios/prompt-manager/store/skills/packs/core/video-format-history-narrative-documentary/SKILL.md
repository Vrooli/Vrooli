---
name: "video-format-history-narrative-documentary"
description: "Produce an animated history narrative with a real cast of motives, a live animated map and a turn, kept factually honest and cited."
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
## Practice focus: Animated History Narrative (video-format-history-narrative-documentary)

Produce an animated history narrative with a real cast of motives, a live animated map and a turn, kept factually honest and cited. Read the source record at `templates/video/formats/history-narrative-documentary.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer can retell the event and why it happened, and laughs at least twice without losing the facts.

### Format contract

| Field | Value |
|---|---|
| Category | `longform-education` |
| Promise | The viewer can retell the event and why it happened, and laughs at least twice without losing the facts. |
| Runtime | 480-1500 (default 780) s |
| Aspect | 16:9, 9:16 |
| Channels | youtube, youtube-shorts |
| Evidence grade | `directional` |

### Hook and structure

Open in `10` s using **investigator**: Open on the strangest concrete detail of the event and promise the story that explains it, without a topic announcement.

- **strange-detail** (0-40 s): One odd true detail that raises the question the film answers.
- **set-the-board** (40-200 s): Map and period in one clear move; who and where, no jargon.
- **actors-and-motives** (200-420 s): Give each actor a want and a reason; animate the decision, not the dates.
- **the-turn** (420-620 s): The decision or accident that changed the outcome; the comedy lives on the irony.
- **aftermath** (620-780 s): Consequence and one dry joke; no moralising slide.

### Craft decisions

- **Picture:** Simplified animated map-and-character staging; flat shapes with period colour; the map is a live actor that moves with the armies; comedy in timing, not in clutter.
- **Type:** Period-flavoured display type for place and year; readable labels on the map; captions optional.
- **Motion:** Map push-ins, army/token moves, character pops and holds on the irony; hard cuts between chapters.
- **Sound:** An original period-inflected score under a dry narrator; SFX on map moves; no copyrighted music.

Design aesthetics to pair or vary: `historic-movements-googie-mid-century-kitsch-1940-1960`, `mood-print-looks-old-masters-renaissance-branding`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; the first seconds name the subject, artefact or question.
- Every factual claim traces to a cited source or a captured artefact, or is explicitly marked as a gap or an intuition.
- No page chrome: no section labels, slide numbers, headers, footers, counters or progress bars ever appear in frame.
- One idea per beat; every beat resolves before the next begins.
- Type is legible at phone width and stays inside platform masks; captions are timed to the mix.

### Production loop

1. Research the event to real sources; write the story as motives and a turn, not a timeline.
2. Draw the board and the cast; keep one consistent map grammar and period palette.
3. Record the dry narration; time the comedy to the map moves.
4. Render and audit; check every fact against the source map and keep contested points flagged.
5. Register the exact master with a cited source list.

### Disclosure and rights

Flag contested interpretations and cite sources; comedy may exaggerate tone, never facts.

### Failure modes

- A date-by-date timeline with no motive or turn
- Comedy that mangles the facts
- Inconsistent map grammar between chapters
- Uncited contested interpretation presented as settled
- A moralising summary slide

### Where the evidence lives

- templates/video/channels/oversimplified.json
- docs/research/video/corpora/video-story-and-formats/lists/02-viral-formats-by-lane.md

Technology routes to consider: `html-film`, `ffmpeg`, `image-tools`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/history-narrative-documentary.json -->
