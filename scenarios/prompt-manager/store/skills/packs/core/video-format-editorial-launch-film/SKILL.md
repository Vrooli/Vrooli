---
name: "video-format-editorial-launch-film"
description: "Make an evidence-led editorial launch film: real product artifacts in a calm designed world, one continuous rule, visible state change and restrained motion."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "product-launch"]
  icon: "newspaper"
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
## Practice focus: Editorial Launch Film (video-format-editorial-launch-film)

Make an evidence-led editorial launch film: real product artifacts in a calm designed world, one continuous rule, visible state change and restrained motion. Read the source record at `templates/video/formats/editorial-launch-film.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A considered, readable launch film that earns trust through restraint, real artifacts and visible state change rather than spectacle.

### Format contract

| Field | Value |
|---|---|
| Category | `product-launch` |
| Promise | A considered, readable launch film that earns trust through restraint, real artifacts and visible state change rather than spectacle. |
| Runtime | 20-60 (default 30) s |
| Aspect | 16:9, 4:5, 9:16, 1:1 |
| Channels | landing-page, youtube, linkedin, product-hunt, sales-call |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **artifact-on-desk**: Open on one real product artifact already readable, with a single restrained statement that names the subject; no logo slate or page chrome.

- **artifact-hook** (0-5 s): One real captured artifact on the editorial ground plus one short claim or question.
- **proof-one** (5-13 s): The artifact changes state; annotate only the changed state with one continuous rule.
- **proof-two** (13-21 s): A second real artifact/crop advances the same promise in the same editorial grammar.
- **close** (21-26 s): Quiet resolution to the product still in use or a small mark and one destination; no footer bar.

### Craft decisions

- **Picture:** Real product artifacts framed on a paper or brand-light ground with generous margins and contact shadows; one continuous rule/connector carries continuity across beats; no reconstructed interface and no dark-void card.
- **Type:** Brand display or deliberate editorial sans with clear hierarchy; marginalia aligned to artifact grid; body/marginalia >=4% frame height; no tracked-caps kickers or page chrome.
- **Motion:** Contemplative, finite motion: slow push or held frame, annotation line draws, one artifact state reveal per beat; deterministic grain fixed to screen; cuts land after proof resolves.
- **Sound:** Organic texture: felt piano or mallets, room tone, soft paper/UI cues; calm narration with silence around the decisive proof.

Design aesthetics to pair or vary: `surfaces-materials-finishes-paper`, `neo-swiss`, `japanese-swiss`, `magazine-cover`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- Frame 0 shows a real artifact or readable claim; never black or a bare logo.
- Artifacts are real captures or current fixture captures with provenance; never rebuild the product UI by hand.
- No page chrome: no corner labels, tracked-caps kickers, counters, progress bars or footer bars.
- One hero per frame; two equal proof panels only for a fair comparison and never as a slide.
- Reading holds match the copy; slow does not mean static—annotations or artifact state keep the frame alive.
- End on the product in use or a quiet mark; no web-footer end card.

### Production loop

1. Call launch_director.py scenario-style to extract the scenario's canonical design tokens; resolve conflicts before picking a palette.
2. Select the editorial-evidence approach and record the direction card plus three materially different alternatives.
3. Capture or reuse real product artifacts and write the one-claim script with approved sources.
4. Build the composition with artifact-scale proof, one continuous rule and deterministic motion; run composition audit before rendering.
5. Review frames from the delivered MP4 at phone size and muted; repair layout/readability defects before review.

### Disclosure and rights

If any footage, voice, imagery or representative artifact is AI-generated or fixture-based, disclose it at birth and apply the destination platform label.

### Failure modes

- Scrapbook collage of unrelated screenshots
- Tiny artifact on an empty paper field
- Decorative stamps and pseudo-editorial labels
- Slow pace with no artifact state change
- Rebuilding the product interface in HTML

### Where the evidence lives

- docs/research/video/external-skills-2026-12-16.md
- templates/video/launch/approaches.json
- templates/video/craft/pipeline/style-dimensions.json
- AbubakrChan/product-launch-motion#creative-direction

Technology routes to consider: `html-film`, `hyperframes`, `remotion`, `browser-automation-studio`, `ffmpeg`, `prose-studio`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/editorial-launch-film.json -->
