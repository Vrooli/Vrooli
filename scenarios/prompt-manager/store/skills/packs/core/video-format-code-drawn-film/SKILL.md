---
name: "video-format-code-drawn-film"
description: "Direct and render a short code-drawn film in a named visual style with fixed invariants, deterministic motion, original sound and a passed layout/film audit."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "code-drawn"]
  icon: "palette"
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
## Practice focus: Code-Drawn Style Film (video-format-code-drawn-film)

Direct and render a short code-drawn film in a named visual style with fixed invariants, deterministic motion, original sound and a passed layout/film audit. Read the source record at `templates/video/formats/code-drawn-film.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A viewer recognizes a designed, specific visual world from the first frames and can follow a clear idea or feeling without wondering what tool made it.

### Format contract

| Field | Value |
|---|---|
| Category | `code-drawn` |
| Promise | A viewer recognizes a designed, specific visual world from the first frames and can follow a clear idea or feeling without wondering what tool made it. |
| Runtime | 6-90 (default 14) s |
| Aspect | 9:16, 16:9, 1:1 |
| Channels | tiktok, reels, youtube-shorts, x, website |
| Evidence grade | `ship` |

### Hook and structure

Open in `1.5` s using **style-world-first-image**: Open inside the style's world with a strong silhouette, material cue or giant type already in motion; never open on a blank frame, logo card or generic gradient.

- **style-hook** (0-3 s): Show the world's signature material and one clear subject by 1.5 s; state or imply the film's one idea.
- **turn** (3-7 s): One visible change of state, camera reveal or story turn; deliver the style's native move and the first payoff.
- **native-move** (7-11 s): The medium-native move at the emotional or explanatory peak; keep the subject large and readable, land sound and motion together.
- **echo-close** (11-14 s): Return to the opening image or idea changed; hold the final title/payoff long enough to read and end cleanly.

### Craft decisions

- **Picture:** Pick one style record from templates/video/styles/catalog.json and keep its invariants fixed: palette, type behaviour, material texture, motion grammar, camera behaviour and sound palette. Direct the story fresh for the brief; never copy a reference film's characters, shots or logos. Fill the frame with one deliberate subject per shot, layered depth and purposeful negative space.
- **Type:** Use the chosen style's type rules. Titles and on-screen statements are large enough for a phone (about 2.6% of the short side minimum), placed in quiet areas, and never collide with the subject or rely on tiny labels to carry meaning.
- **Motion:** Everything is driven deterministically by window.__renderAt(t): explicit easing, no CSS transitions/timers/random state in frames. Each shot resolves on a hold; vary pace and include one native move. Use renderer-family techniques from the style record.
- **Sound:** Build an original score/SFX bed fitted to the style's sound palette plus voice only if it earns the space; keep stems separate, mix to -14 LUFS with -1.5 dBTP ceiling and include real silences and accents on state changes.

Design aesthetics to pair or vary: `japanese-swiss`, `surfaces-materials-finishes-thermal-gradient`, `reference-seeds-y2k-sony-ads`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- A single paused frame should identify the style before reading any title; preserve the style invariants recorded in its style record.
- One deliberate hero subject per shot, large enough to read on a phone; no tiny centered mockup and no default fade slideshow.
- Every shot resolves; use at least three distinct motion/entry devices or state changes over the film and one medium-native move at the peak.
- All DOM text passes the layout audit: no off-canvas/clipped/overlap, minimum readable size, no fake page-chrome decoration.
- Motion is deterministic from time alone with a fixed seed; no CSS transitions, wall-clock timers or frame-dependent randomness.
- Recreate the story fresh for the brief: never copy a reference's characters, designs, shots, music, logos or protected assets.
- Keep audio on every film over 6 s, mix to the short-form loudness target, preserve stems and check muted/phone review.
- Record the style id, code source hash, exact render receipt, voice/audio provenance and export hashes; no unverified claims.

### Production loop

1. Pick a style record that fits the brief and write a treatment with three candidate structures and one choice before opening any example code.
2. Create or adapt a deterministic composition in templates/video/code-film/ using the style's renderer family and palette/type invariants; keep one editable source folder.
3. Render storyboard frames and audit text layout; inspect delivered frames at phone size and fix the worst visible defect before the full render.
4. Generate original sound stems in the style's sound palette, assemble the film folder with swappable stems, run film/audio/text floors and register the exact master in Video Studio for operator review.

### Disclosure and rights

Disclose any AI-generated imagery, voice or music where required; record all third-party source references and keep only original or rights-cleared assets in the final film. Never claim a measured result or endorsement that is not in the evidence.

### Failure modes

- Style cosplay that copies a reference film's characters or shots instead of its grammar
- Flat vector shapes with no material, texture or lighting
- Default slow fades and centered captions with no motion idea
- Text colliding with the subject or falling outside phone safe zones
- Sloppy procedural stand-in for a style that needed image generation
- Using Math.random or wall-clock time so frames are not reproducible

### Where the evidence lives

- docs/research/video/code-drawn-film-styles-2026-12-16.md
- templates/video/styles/catalog.json
- templates/video/code-film/README.md
- docs/research/video/external-skills-2026-12-16.md

Technology routes to consider: `html-film`, `ffmpeg`, `audio-tools`, `prose-studio`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/code-drawn-film.json -->
