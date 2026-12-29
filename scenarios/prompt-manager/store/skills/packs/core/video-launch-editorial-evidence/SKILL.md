---
name: "video-launch-editorial-evidence"
description: "Launch approach skill: Editorial Evidence. A calm, designed document world where real product artifacts are presented like evidence in a considered field report. Use with launch-video and the scenario design-token extractor."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "launch", "approach", "editorial-evidence"]
  icon: "clapperboard"
  status: "active"
  revision: 1
  createdAt: "2026-12-16"
  updatedAt: "2026-12-16"
  requires:
    scenarios: ["prompt-manager", "brand-manager"]
    commands: ["python3 tools/media-production/video_capabilities.py plan", "python3 tools/media-production/launch_director.py scenario-style", "python3 tools/media-production/launch_director.py directions", "python3 tools/media-production/launch_director.py new-approach", "video-studio productions stage"]
  origin:
    kind: "authored"
---
## Launch approach reference: Editorial Evidence

A calm, designed document world where real product artifacts are presented like evidence in a considered field report.

**Use when:** The viewer trusts the product more because the claim is handled with restraint, clear typography and visible proof.

This is one **catalogued starting approach** in the open approach registry — not a mandated formula, not a closed taxonomy, and not tied to a renderer or design style. Adapt or combine it, or author the approach this brief needs with `launch_director.py new-approach` (adds `templates/video/launch/approaches/<id>.json`). Source record: `templates/video/launch/approaches.json` (approach `editorial-evidence`).

Design style is the other independent axis: default it to the scenario's canonical visual identity via `launch_director.py scenario-style <scenario>`, or seeded design dimensions when absent. The paired base format is `editorial-launch-film`, also a starting contract. Assemble capability choices (research, prose, capture, b-roll, voice, music, edit, review, delivery) from `templates/video/capabilities/` and their `video-*` skills; substitute any trusted route when it fits better.

### Signature move (starting idea)

Each real UI artifact sits like a printed field note; one continuous rule connects proof to proof across the film.

### Direction dials (starting dials)

- **energy:** contemplative
- **density:** airy
- **ground:** paper
- **depth:** shallow-stack
- **camera:** locked-slow-push
- **type:** brand-grotesk-editorial
- **texture:** paper-grain
- **colour:** ink-plus-signal
- **product:** framed-artifact
- **sound:** organic-texture
- **voice:** narrated
- **arc:** day-in-the-life
- **rhetorical_device:** single-object-examined
- **turn:** late
- **climax:** quiet-proof
- **ending:** problem-absent
- **opening_state:** document-on-desk
- **copy_placement:** marginalia
- **human_presence:** voice-only

### Structure (starting rhythm; scale to the film's full runtime)

Approach beats describe a starting proportion, not fixed seconds. Project them to the actual target runtime (`--runtime <seconds>`), or rewrite the beats for the story. A short look study may test a visual direction, but flagship direction candidates must convey the complete story and runtime.

- **hook** (0-5 s): Buys curiosity: one concrete artifact and a single restraint statement establish the subject. Open on a real captured artifact at readable size; one line of copy, generous negative space.
- **proof-one** (5-13 s): Buys belief: the artifact changes state while a sparse annotation explains only what changed. Use a real capture or crop; animate a line/annotation, not the whole page.
- **proof-two** (13-21 s): Buys trust: a second artifact shares the same editorial grammar and advances the story. Vary the artifact scale and crop; keep one continuous ground and rule system.
- **close** (21-26 s): Buys action: the evidence resolves to a small mark and one clear next step. End with a spacious held lockup or product still in use; no end-card footer.

### Shot grammar (strong defaults, not laws)

- Artifacts sit on a paper ground as framed objects with real margins and contact shadows; never on a dark void.
- Marginalia type at 4-7% height sits in deliberate grid columns aligned to artifact edges.
- Use one continuous rule or connector that moves between beats to carry continuity.
- Slow push or held frame only; motion comes from the artifact state change, annotation draw or light shift.
- Keep edges generous: no text in the outer 10% band; avoid dense full-page captures.

### Craft decisions (starting territory)

- **Ground:** Warm paper or brand light surface with deterministic print grain and one signal colour reserved for proof/action.
- **Type:** Brand sans or a deliberate editorial pairing; high hierarchy contrast, quiet body copy, no decorative tracked-caps kickers.
- **Motion:** Slow, eased, few events; annotation draws and one artifact reveal per beat; no constant drifting or decorative particles.
- **Sound:** Organic texture: felt piano/mallets, room tone, soft paper/UI cues; calm narration with silence around the proof.
- **Required assets:** real captured artifacts or current fixture captures, scenario design tokens, approved claims, brand mark
- **Technologies:** `html-film`, `hyperframes`, `remotion`, `ffmpeg`

### Quality signals

These are signals to check against the exact film, not a whole-film score.

- Artifacts are real captures, never reconstructed UI; any fictional data is recorded in provenance.
- No page-chrome labels, corner counters or kicker-over-headline layouts.
- Reading holds are real: no line of copy is on screen for less than its reading time.
- One signal colour with one meaning; paper/ground texture stays deterministic fixed.
- Every beat adds a new piece of evidence; nothing is decoration.
- End on the product or a quiet lockup, not a footer bar.

### Failure modes to avoid

- Scrapbook collage of unrelated screenshots
- Tiny screenshot on a huge flat paper field
- Decorative stamps and pseudo-editorial labels
- Slow pace with no state change

### Using this approach

1. Build a seeded production plan: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>`; read the capability records it selects and override routes with `--set capability=route` when the destination calls for another trusted route.
2. For a flagship, run `python3 tools/media-production/launch_director.py directions --scenario <scenario> --count 3 --seed <seed> --runtime <seconds>` (compare three materially distinct approaches and at least four differing dials); choose one or author/adapt a better approach. Never treat three recolors as three directions, and do not use short excerpts as complete story candidates.
3. Attach the chosen direction record as `artifact.launch_direction` at the Video Studio format stage; the script/previs/assets/edit/master/review gates still apply.
4. Use real product evidence and the capability routes that fit; render with the compositor/renderer best suited to the approach and assets (HTML Film, HyperFrames, Remotion, Blender, Three.js, FFmpeg or another registered adapter/route). Validate a representative frame/storyboard and run the route's relevant layout/audit/floors before the full render; fix defects before declaring a direction complete.
5. Register the exact master in Video Studio and keep operator review truthful and exact-version. Publishing/account actions remain operator-gated.

### Where the evidence lives

- Tejashmakwana/motionmaxxing
- AbubakrChan/product-launch-motion
- Vincentwei1021/video-shotcraft
- templates/video/formats/editorial-launch-film.json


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

<!-- generated from templates/video/launch/approaches.json approach editorial-evidence -->
