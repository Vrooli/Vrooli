---
name: "video-launch-kinetic-type-manifesto"
description: "Launch approach skill: Kinetic Type Manifesto. The claim is an argument built out of type and one designed world; real product proof arrives as hard-cut evidence, not as the wallpaper. Use with launch-video and the scenario design-token extractor."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "launch", "approach", "kinetic-type-manifesto"]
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
## Launch approach reference: Kinetic Type Manifesto

The claim is an argument built out of type and one designed world; real product proof arrives as hard-cut evidence, not as the wallpaper.

**Use when:** The viewer repeats the film's core sentence and remembers one visual transformation that belongs to the brand's verb.

This is one **catalogued starting approach** in the open approach registry — not a mandated formula, not a closed taxonomy, and not tied to a renderer or design style. Adapt or combine it, or author the approach this brief needs with `launch_director.py new-approach` (adds `templates/video/launch/approaches/<id>.json`). Source record: `templates/video/launch/approaches.json` (approach `kinetic-type-manifesto`).

Design style is the other independent axis: default it to the scenario's canonical visual identity via `launch_director.py scenario-style <scenario>`, or seeded design dimensions when absent. The paired base format is `kinetic-type-film`, also a starting contract. Assemble capability choices (research, prose, capture, b-roll, voice, music, edit, review, delivery) from `templates/video/capabilities/` and their `video-*` skills; substitute any trusted route when it fits better.

### Signature move (starting idea)

The claim's key verb reshapes into the product's real control, so the next proof cut lands on the object the word became.

### Direction dials (starting dials)

- **energy:** driving
- **density:** layered
- **ground:** flat-graphic
- **depth:** flat-2d
- **camera:** locked-cuts
- **type:** expressive-display
- **texture:** print-grain
- **colour:** duotone-brand
- **product:** abstracted-insert
- **sound:** music-led
- **voice:** none
- **arc:** question-open
- **rhetorical_device:** contradiction
- **turn:** early
- **climax:** type-morph
- **ending:** mid-motion
- **opening_state:** full-subtract
- **copy_placement:** split-phrase
- **human_presence:** none

### Structure (starting rhythm; scale to the film's full runtime)

Approach beats describe a starting proportion, not fixed seconds. Project them to the actual target runtime (`--runtime <seconds>`), or rewrite the beats for the story. A short look study may test a visual direction, but flagship direction candidates must convey the complete story and runtime.

- **hook** (0-3 s): Buys a belief: one sentence lands word-by-word as a claim the viewer wants resolved. Whole words arrive 2-5 frames apart, no typewriter headline; spend scale once.
- **turn** (3-6 s): Buys the turn: a key word changes identity or opens a gap for the product object. Per-glyph swap or split-phrase opening; hard cut on motion.
- **proof** (6-14 s): Buys evidence: hard-cut real UI fragments prove the claim is operable. Crop one readable product state per proof; no card-on-void; carry one edge or shape across the cut.
- **close** (14-17 s): Buys the next action: the sentence resolves to a compact wordmark and one destination. End loud or mid-motion; no web-footer end card.

### Shot grammar (strong defaults, not laws)

- One focal word or phrase per beat, placed by role: centred statement at y 0.50-0.54, split phrases at x 0.10/0.72.
- Words arrive whole from 0.03-0.24H offsets with blur clearing in 4-8 frames; no letter-by-letter headline typing.
- Use one carried shape, letterform or colour block to hand off across cuts.
- Real product proof is a magnified fragment with identity, not a generic white card.
- Vary at least four dials from any UI-choreography direction: this approach may share brand colours but not layout, ground or pacing.

### Craft decisions (starting territory)

- **Ground:** One graphic world built from the brand's ink, one accent and a deterministic texture/tile field; flat only where the brand is flat.
- **Type:** Brand display face at 7-16% frame height; tight display tracking; at most one accent word per beat; wordmark only at the close.
- **Motion:** Word-level timing on speech/beat rhythm, hard cuts mid-motion, one signature morph, no uniform fade or bounce on every object.
- **Sound:** Music-led with designed accents on the type morph and hard cuts; no narration unless the brief calls for it.
- **Required assets:** scenario design tokens, real product proof fragments, brand mark, licensed or original music
- **Technologies:** `html-film`, `hyperframes`, `remotion`, `ffmpeg`

### Quality signals

These are signals to check against the exact film, not a whole-film score.

- Words arrive whole, not as a default fade; headlines are never typed with a caret.
- One emphasis word or colour event per beat; no glow, gradient text or default bounce.
- Product proof is real, magnified and readable; no invented UI or stats.
- No corner labels, chapter counters, progress bars or kicker-above-headline decks.
- Hard cuts land on motion and every transition carries something from the previous frame.
- Muted comprehension works: the type alone tells the claim, the proof alone supports it.

### Failure modes to avoid

- Giant cropped word with no product proof
- Three centred title cards in a row
- Every word entering with the same fade and slide
- Type world that could belong to any brand

### Using this approach

1. Build a seeded production plan: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>`; read the capability records it selects and override routes with `--set capability=route` when the destination calls for another trusted route.
2. For a flagship, run `python3 tools/media-production/launch_director.py directions --scenario <scenario> --count 3 --seed <seed> --runtime <seconds>` (compare three materially distinct approaches and at least four differing dials); choose one or author/adapt a better approach. Never treat three recolors as three directions, and do not use short excerpts as complete story candidates.
3. Attach the chosen direction record as `artifact.launch_direction` at the Video Studio format stage; the script/previs/assets/edit/master/review gates still apply.
4. Use real product evidence and the capability routes that fit; render with the compositor/renderer best suited to the approach and assets (HTML Film, HyperFrames, Remotion, Blender, Three.js, FFmpeg or another registered adapter/route). Validate a representative frame/storyboard and run the route's relevant layout/audit/floors before the full render; fix defects before declaring a direction complete.
5. Register the exact master in Video Studio and keep operator review truthful and exact-version. Publishing/account actions remain operator-gated.

### Where the evidence lives

- Tejashmakwana/motionmaxxing
- bangtutorial/bang-motion
- AbubakrChan/product-launch-motion
- templates/video/formats/kinetic-type-film.json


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

<!-- generated from templates/video/launch/approaches.json approach kinetic-type-manifesto -->
