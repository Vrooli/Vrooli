---
name: "video-launch-cinematic-product-hero"
description: "Launch approach skill: Cinematic Product Hero. A single product or material object is staged under real light and camera physics; the core verb is performed physically before the interface proves it. Use with launch-video and the scenario design-token extractor."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "launch", "approach", "cinematic-product-hero"]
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
## Launch approach reference: Cinematic Product Hero

A single product or material object is staged under real light and camera physics; the core verb is performed physically before the interface proves it.

**Use when:** The viewer feels the product is a designed object of quality and understands the one mechanism by watching it act.

This is one **catalogued starting approach** in the open approach registry — not a mandated formula, not a closed taxonomy, and not tied to a renderer or design style. Adapt or combine it, or author the approach this brief needs with `launch_director.py new-approach` (adds `templates/video/launch/approaches/<id>.json`). Source record: `templates/video/launch/approaches.json` (approach `cinematic-product-hero`).

Design style is the other independent axis: default it to the scenario's canonical visual identity via `launch_director.py scenario-style <scenario>`, or seeded design dimensions when absent. The paired base format is `product-3d-render`, also a starting contract. Assemble capability choices (research, prose, capture, b-roll, voice, music, edit, review, delivery) from `templates/video/capabilities/` and their `video-*` skills; substitute any trusted route when it fits better.

### Signature move (starting idea)

A physical material object performs the product's core verb; the brand accent arrives only at the moment the mechanism resolves.

### Direction dials (starting dials)

- **energy:** building
- **density:** hero-only
- **ground:** material-stage
- **depth:** deep-3d
- **camera:** orbit-macro
- **type:** minimal-mono-meta
- **texture:** cinematic-grain
- **colour:** monochrome-plus-signal
- **product:** hero-object
- **sound:** cinematic-pulse
- **voice:** narrated
- **arc:** problem-solve
- **rhetorical_device:** single-object-examined
- **turn:** mid
- **climax:** light-reveal
- **ending:** brand-mark
- **opening_state:** close-macro
- **copy_placement:** single-caption
- **human_presence:** none

### Structure (starting rhythm; scale to the film's full runtime)

Approach beats describe a starting proportion, not fixed seconds. Project them to the actual target runtime (`--runtime <seconds>`), or rewrite the beats for the story. A short look study may test a visual direction, but flagship direction candidates must convey the complete story and runtime.

- **hook** (0-5 s): Buys intrigue: a close macro of a real object/motion establishes material and stakes. Start on a physical close-up or real product hardware motion; one short line names the subject.
- **mechanism** (5-13 s): Buys understanding: the object performs the core verb under a motivated camera move. Use Blender/Three.js/asset-3d or real captured hardware; one camera move per shot, physically lit.
- **proof** (13-20 s): Buys credibility: hard cut to the real interface proving the same verb happens in software. Carry the object's silhouette or accent into the UI proof; keep UI readable.
- **close** (20-25 s): Buys resolution: brand mark and one destination after the mechanism resolves. Land on a small mark with a living light/shadow hold; no web-footer card.

### Shot grammar (strong defaults, not laws)

- Use real 3D/material assets or hardware capture; declare generated surfaces and never fake product claims with generic stock objects.
- Macro to medium framing with shallow depth of field; one motivated orbit/dolly/push per shot.
- Light has a visible source, direction and falloff; no flat void behind a small object.
- Hard cut from physical object to real UI proof, carrying shape/colour/pose.
- Readable type is a single caption per beat, not a slide deck.

### Craft decisions (starting territory)

- **Ground:** A physical or physically rendered stage: material surface, studio light, contact shadow, grain; never an arbitrary gradient blob.
- **Type:** Sparse brand type or one deliberate role-driven secondary face; captions small, centred or aligned to light, no chrome.
- **Motion:** Camera orbit/dolly/push with real optical feel, object acting under physics, one key light reveal; cuts on motion.
- **Sound:** Low cinematic pulse, tactile material foley and one payoff hit; narration optional and short.
- **Required assets:** 3D/modeled or captured product object, lighting/staging plan, real UI proof, scenario design tokens
- **Technologies:** `blender`, `threejs`, `asset-3d`, `image-tools`, `html-film`, `ffmpeg`

### Quality signals

These are signals to check against the exact film, not a whole-film score.

- The physical object must perform the product's core verb, not sit as an arbitrary trophy.
- Never imply invented hardware capability; label generated/illustrative surfaces in provenance.
- One hero per frame, physically lit with depth and contact shadow.
- Hard cut to real product proof; no fake UI or reconstructed interface.
- No page chrome, counters, progress bars or deck layouts.
- End hold is short and designed; no generic logo+tagline+button footer.

### Failure modes to avoid

- Generic glowing orb unrelated to the product
- 3D object on empty void with no proof
- Camera spin with no meaning
- Stock object standing in for real hardware

### Using this approach

1. Build a seeded production plan: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>`; read the capability records it selects and override routes with `--set capability=route` when the destination calls for another trusted route.
2. For a flagship, run `python3 tools/media-production/launch_director.py directions --scenario <scenario> --count 3 --seed <seed> --runtime <seconds>` (compare three materially distinct approaches and at least four differing dials); choose one or author/adapt a better approach. Never treat three recolors as three directions, and do not use short excerpts as complete story candidates.
3. Attach the chosen direction record as `artifact.launch_direction` at the Video Studio format stage; the script/previs/assets/edit/master/review gates still apply.
4. Use real product evidence and the capability routes that fit; render with the compositor/renderer best suited to the approach and assets (HTML Film, HyperFrames, Remotion, Blender, Three.js, FFmpeg or another registered adapter/route). Validate a representative frame/storyboard and run the route's relevant layout/audit/floors before the full render; fix defects before declaring a direction complete.
5. Register the exact master in Video Studio and keep operator review truthful and exact-version. Publishing/account actions remain operator-gated.

### Where the evidence lives

- Vincentwei1021/video-shotcraft
- Phantom-Con-Artist/unparalleled-motion-design
- Tejashmakwana/motionmaxxing
- templates/video/formats/product-3d-render.json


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

<!-- generated from templates/video/launch/approaches.json approach cinematic-product-hero -->
