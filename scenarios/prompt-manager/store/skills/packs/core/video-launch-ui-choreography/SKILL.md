---
name: "video-launch-ui-choreography"
description: "Launch approach skill: UI Choreography. The real interface is the actor: one workflow on a continuous stage, shown through a committed camera, a legible cursor and kinetic type. Use with launch-video and the scenario design-token extractor."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "launch", "approach", "ui-choreography"]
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
## Launch approach reference: UI Choreography

The real interface is the actor: one workflow on a continuous stage, shown through a committed camera, a legible cursor and kinetic type.

**Use when:** A stranger can name what the product does and why it matters after one muted pass, and believes the UI really did it.

This is one **catalogued starting approach** in the open approach registry — not a mandated formula, not a closed taxonomy, and not tied to a renderer or design style. Adapt or combine it, or author the approach this brief needs with `launch_director.py new-approach` (adds `templates/video/launch/approaches/<id>.json`). Source record: `templates/video/launch/approaches.json` (approach `ui-choreography`).

Design style is the other independent axis: default it to the scenario's canonical visual identity via `launch_director.py scenario-style <scenario>`, or seeded design dimensions when absent. The paired base format is `ui-launch-film`, also a starting contract. Assemble capability choices (research, prose, capture, b-roll, voice, music, edit, review, delivery) from `templates/video/capabilities/` and their `video-*` skills; substitute any trusted route when it fits better.

### Signature move (starting idea)

One real UI fragment is the continuous stage; the camera pushes through a lime state change that becomes the next beat's ground.

### Direction dials (starting dials)

- **energy:** kinetic
- **density:** single-focus
- **ground:** product-surface
- **depth:** 3d-parallax
- **camera:** continuous-glide
- **type:** brand-grotesk
- **texture:** fine-grain
- **colour:** brand-palette
- **product:** literal-capture
- **sound:** sound-design-led
- **voice:** optional-narrator
- **arc:** single-workflow
- **rhetorical_device:** pure-demonstration
- **turn:** mid-proof
- **climax:** state-change
- **ending:** product-in-use
- **opening_state:** mid-action
- **copy_placement:** centred-statements
- **human_presence:** cursor-only

### Structure (starting rhythm; scale to the film's full runtime)

Approach beats describe a starting proportion, not fixed seconds. Project them to the actual target runtime (`--runtime <seconds>`), or rewrite the beats for the story. A short look study may test a visual direction, but flagship direction candidates must convey the complete story and runtime.

- **hook** (0-4 s): Buys attention: the viewer sees a real result already moving and a claim they can parse on mute. Open on the changed UI state or a typed prompt already completing; one readable statement, no page chrome.
- **proof** (4-12 s): Buys trust: the viewer watches one workflow change state because of a visible action. Magnify one UI object to >=0.04H text and >=0.55W; park cursor, press, show target answering one frame later.
- **proof-two** (12-20 s): Buys depth: a second capability appears as the same object changing state, not a menu tour. Keep one ground and one camera family; vary shot distance and focus, not the visual language.
- **close** (20-24 s): Buys the next action: the result resolves into a small wordmark and one destination. End on the product still in use or a short lockup; final hold 0.6-1.4 s, never a footer bar.

### Shot grammar (strong defaults, not laws)

- Crop to one readable UI object at a time (prompt, message, diff, result); never hold a full editor window at capture size.
- Two-node camera rig: outer node owns dolly scale, inner node owns 3D turn. Everything the camera moves lives inside the rig.
- Cursor is a 44x54 white-fill/dark-stroke stage prop with a real shadow; parks before pressing and presses for 2-3 frames.
- Show no browser/OS chrome or fake laptop shell; the UI plane floats as a designed object with brand identity.
- Each beat starts already moving and resolves for a readable hold before the cut.

### Craft decisions (starting territory)

- **Ground:** Brand surface with one physical light source, subtle grain and a screen-fixed dot grid; never a flat swatch behind a tiny card.
- **Type:** Brand type only. Statements centred in the optical band at 7-11% frame height with a written emphasis budget; UI text stays inside the real capture.
- **Motion:** Decelerating arrivals (most travel in 4-8 frames then a long tail), hard cuts mid-motion, one visible spring at most; no CSS transitions or wall-clock animation.
- **Sound:** Measured UI ticks tied to real actions, one quiet bed, silence before the decisive state change; no whoosh on every cut.
- **Required assets:** real product capture or current fixture capture, scenario design tokens, brand mark asset, approved claims
- **Technologies:** `html-film`, `hyperframes`, `remotion`, `browser-automation-studio`, `ffmpeg`

### Quality signals

These are signals to check against the exact film, not a whole-film score.

- Frame 0 is not black or a bare logo; the claim or result is legible by 1.0 s.
- No page chrome: no corner labels, tracked-caps kickers, counters, progress bars or footer bars.
- One hero per frame; two equal panels never share a claim frame.
- UI proof text is >=0.04H and the fragment fills >=0.55W or is deliberately cropped by the frame edge.
- Every cut lands on motion; every shot resolves; end hold is 0.6-1.4 s.
- No unapproved copy, invented metrics or decorative mock interface.

### Failure modes to avoid

- Static screenshot panned like a slideshow
- Tiny UI card on a dark void
- Cursor too small to see on a saturated button
- Full-window capture with unreadable chrome

### Using this approach

1. Build a seeded production plan: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>`; read the capability records it selects and override routes with `--set capability=route` when the destination calls for another trusted route.
2. For a flagship, run `python3 tools/media-production/launch_director.py directions --scenario <scenario> --count 3 --seed <seed> --runtime <seconds>` (compare three materially distinct approaches and at least four differing dials); choose one or author/adapt a better approach. Never treat three recolors as three directions, and do not use short excerpts as complete story candidates.
3. Attach the chosen direction record as `artifact.launch_direction` at the Video Studio format stage; the script/previs/assets/edit/master/review gates still apply.
4. Use real product evidence and the capability routes that fit; render with the compositor/renderer best suited to the approach and assets (HTML Film, HyperFrames, Remotion, Blender, Three.js, FFmpeg or another registered adapter/route). Validate a representative frame/storyboard and run the route's relevant layout/audit/floors before the full render; fix defects before declaring a direction complete.
5. Register the exact master in Video Studio and keep operator review truthful and exact-version. Publishing/account actions remain operator-gated.

### Where the evidence lives

- AbubakrChan/product-launch-motion
- pritamux/ui-perspective-shots
- Tejashmakwana/motionmaxxing
- templates/video/formats/ui-launch-film.json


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

<!-- generated from templates/video/launch/approaches.json approach ui-choreography -->
