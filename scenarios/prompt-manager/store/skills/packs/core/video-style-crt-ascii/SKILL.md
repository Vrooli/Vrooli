---
name: "video-style-crt-ascii"
description: "Code-drawn film style: CRT ASCII Terminal. Phosphor-green or amber monochrome terminal on a curved CRT: scanlines, slight bloom, blinking block cursor, monospaced ASCII diagrams and typed logs."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "style", "code-drawn", "screen-terminal"]
  icon: "palette"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "video-studio"]
    commands: ["python3 tools/media-production/video_registry.py styles show crt-ascii", "python3 tools/media-production/video_registry.py pick --format code-drawn-film --style crt-ascii", "python3 tools/media-production/html_film.py render --audit", "python3 tools/media-production/film.py check"]
  origin:
    kind: "authored"
---
## Film style: CRT ASCII Terminal (`crt-ascii`)

Phosphor-green or amber monochrome terminal on a curved CRT: scanlines, slight bloom, blinking block cursor, monospaced ASCII diagrams and typed logs.

Record: `templates/video/styles/catalog.json` (style `crt-ascii`). A style is a **fixed visual grammar** — palette, type, motion, camera and sound invariants — not a story. Keep the invariants and direct the topic yourself: write a fresh treatment, choose characters/settings/shots that serve this brief, and never bend the story toward a demo. The style is a launchpad for craft, never a ceiling on ambition.

**Use when:** Feels like peering into a small machine that is thinking out loud.

### Category

`screen-terminal` — Screens, Interfaces and Terminals

### Fixed invariants

- Strict monochrome phosphor palette (green or amber) on near-black, with one dim secondary shade.
- CRT physicality: scanlines, subtle barrel shine, soft phosphor bloom, vignette and occasional one-frame glitch.
- Everything is monospaced terminal text or ASCII art; no modern smooth colour UI.
- Typing and cursor movement follow a readable cadence with intentional holds and silences.

### Craft grammar

- **Palette:** crt black `#040b08`, phosphor green `#7dff9c`, dim scan `#1d5b33`, amber alternate `#ffc466`
- **Typography:** Monospaced terminal face throughout, large enough to read on a phone; bright foreground on near-black with generous line spacing.
- **Motion:** Character-by-character typing, line feeds, scrolling logs, ASCII progress bars filling, cursor heartbeat and rare horizontal tear glitches.
- **Camera:** Locked-off CRT frame with slow micro-push and occasional channel-change jitter; the screen is the stage.
- **Sound palette:** Mechanical key clicks, terminal beeps, low fan hum, soft CRT whine and one warm synth swell on reveal.
- **Native moves:** An ASCII progress bar completes and collapses into the next scene's ASCII artwork; The terminal types a command that redraws the whole frame into a new ASCII illustration

### Code-drawn production route

Monospaced DOM text for typed logs plus a Canvas or SVG ASCII glyph grid for illustrations; overlay CSS scanline gradient, vignette and text-shadow bloom; deterministic substring typing from window.__renderAt(t).

- Status: `active`
- Needs image generation: `false`
- Demo / proof note: Proof film Every Frame Is a Decision (16:9, 12s) rendered from templates/video/code-film/examples/crt-ascii/index.html; see work code-crt-render-log in Video Studio (review pending).
- Renderer family: `terminal-ascii`

### Pitfalls

- Tiny terminal text that is unreadable on mobile
- Fake green filter over a normal UI
- Constant random glitching that hides the message
- Using fixed-width ASCII art that breaks layout at other aspect ratios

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

<!-- generated from templates/video/styles/catalog.json style crt-ascii -->
