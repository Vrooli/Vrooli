---
name: "video-style-halftone-dossier"
description: "Code-drawn film style: Halftone Dossier. Newsprint evidence-file aesthetic with black halftone photography-like shapes, redaction bars, typewriter labels, rubber stamps and torn paper layers."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "style", "code-drawn", "paper-print"]
  icon: "palette"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py styles show halftone-dossier", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style halftone-dossier", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: Halftone Dossier (`halftone-dossier`)

Newsprint evidence-file aesthetic with black halftone photography-like shapes, redaction bars, typewriter labels, rubber stamps and torn paper layers.

Record: `templates/video/styles/catalog.json` (style `halftone-dossier`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** Feels like opening a confidential case file where every clue is pinned to the page.

### Category

`paper-print` — Paper, Print and Illustration

### Fixed invariants

- Off-white newsprint ground with black halftone dots and one warning-red stamp or redaction colour.
- Evidence items are mounted as clipped photos/cards with typewriter labels and case numbers.
- At least one physical file gesture (paper clip, redaction bar, stamp) appears in the composition.
- Typography mixes heavy condensed headlines with typewriter or mono evidence labels.

### Craft grammar

- **Palette:** newsprint `#ece7da`, black ink `#151515`, warm grey `#8b8377`, case red `#c5322b`
- **Typography:** Bold condensed headlines, typewriter mono for file labels and annotations, oversized case numbers; ensure text never becomes unreadably small.
- **Motion:** Evidence cards slide and stamp onto the board, redaction bars wipe across, halftone zoom reveals, case file flips open; snappy editorial pacing.
- **Camera:** Top-down table pans/zooms between pinned cards, with quick snap-ins on key evidence and one pull-back to the whole board.
- **Sound palette:** Paper shuffles, typewriter keys, rubber stamp thuds, camera shutter, low noir pulse.
- **Native moves:** A redaction bar slides away to reveal the key clue and becomes a transition; A card stamps down and its halftone image expands to fill the full frame

### Code-drawn production route

HTML/SVG collage with procedural halftone patterns or CSS radial-gradient dots, clip-path cards, stamp rotation transforms, mono/condensed font stack; animate from window.__renderAt(t).

- Status: `incubating`
- Needs image generation: `false`
- Demo / proof note: Incubating: proposed proof for a case file about a hidden production defect.
- Renderer family: `halftone-dossier`

### Pitfalls

- Illegible tiny evidence labels
- Too many clippings destroying hierarchy
- Using real logos or private documents
- Clean digital drop shadows instead of physical paper staging

### Sources

- docs/research/video/code-drawn-film-styles-2026-12-16.md

Thin generated skill: edit the style record or add a new one with `python3 tools/media-production/video_registry.py new-style <id>`, then run `validate` and `sync-skills`. Do not edit generated SKILL.md by hand. Treat other styles as references for grammar only; never copy a reference film's characters, story, shots, logos or protected assets.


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

<!-- generated from templates/video/styles/catalog.json style halftone-dossier -->
