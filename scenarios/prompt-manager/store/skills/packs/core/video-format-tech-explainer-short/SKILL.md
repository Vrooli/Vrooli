---
name: "video-format-tech-explainer-short"
description: "Produce a dense, funny short that gives a real mental model of one technology and names the trade-off, with runnable code."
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
## Practice focus: Fast Tech Explainer (Short) (video-format-tech-explainer-short)

Produce a dense, funny short that gives a real mental model of one technology and names the trade-off, with runnable code. Read the source record at `templates/video/formats/tech-explainer-short.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer gets a working mental model of the technology in a few minutes and remembers the trade-off.

### Format contract

| Field | Value |
|---|---|
| Category | `longform-education` |
| Promise | The viewer gets a working mental model of the technology in a few minutes and remembers the trade-off. |
| Runtime | 180-600 (default 300) s |
| Aspect | 16:9, 9:16 |
| Channels | youtube, youtube-shorts, tiktok |
| Evidence grade | `directional` |

### Hook and structure

Open in `3` s using **magician-stun-gun**: Open on the most surprising consequence and name the technology in the same breath.

- **hook** (0-6 s): The surprising consequence; no intro, no channel name.
- **the-thing** (6-60 s): What it is in one plain sentence, then one concrete comparison.
- **three-moves** (60-180 s): Three things that matter, each shown not told; keep one idea per item.
- **gotcha** (180-240 s): The catch or trade-off nobody mentions.
- **verdict** (240-300 s): One-line verdict and, if useful, the one command or next step.

### Craft decisions

- **Picture:** Screen-native: code, terminals, UI and fast motion graphics with a strong type system; high information density but one idea per beat; dark editor look.
- **Type:** Monospace plus a bold grotesque; code highlighted and legible; captions on and punchy.
- **Motion:** Hard cuts on syllables, whip-pans, zooms to the exact line of code; motion is punctuation, not decoration.
- **Sound:** No music or a driving bed; keyboard and terminal SFX; the voice is fast and clear.

Design aesthetics to pair or vary: `screen-internet-the-2024-26-ai-default-look`, `tech-spec`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; the first seconds name the subject, artefact or question.
- Every factual claim traces to a cited source or a captured artefact, or is explicitly marked as a gap or an intuition.
- No page chrome: no section labels, slide numbers, headers, footers, counters or progress bars ever appear in frame.
- One idea per beat; every beat resolves before the next begins.
- Type is legible at phone width and stays inside platform masks; captions are timed to the mix.

### Production loop

1. Boil the idea to three things that matter and one gotcha.
2. Write the script at the pace of the edit; every line earns its seconds.
3. Build the screen-native graphics and code highlights; verify the code actually runs.
4. Cut to syllables and check muted comprehension.
5. Register the master; link the working code or command in the description.

### Disclosure and rights

Show and link real, runnable code; disclose when a demo is simulated.

### Failure modes

- Explaining nothing but vibes and jump cuts
- Code shown that does not compile or a command that does not run
- Information density with no model to hang it on
- Filler intro or outro
- Copyrighted meme clips used as the substance

### Where the evidence lives

- templates/video/channels/fireship.json
- docs/research/video/corpora/video-story-and-formats/lists/02-viral-formats-by-lane.md

Technology routes to consider: `html-film`, `ffmpeg`, `clip-harvest`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/tech-explainer-short.json -->
