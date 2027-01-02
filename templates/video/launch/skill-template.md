---
name: "{{SKILL_ID}}"
description: "{{SKILL_DESCRIPTION}}"
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: [{{SKILL_TAGS}}]
  icon: "{{SKILL_ICON}}"
  status: "active"
  revision: 1
  createdAt: "{{DATE}}"
  updatedAt: "{{DATE}}"
  requires:
    scenarios: [{{REQUIRES_SCENARIOS}}]
    commands: [{{REQUIRES_COMMANDS}}]
  origin:
    kind: "authored"
---
## Launch approach reference: {{APPROACH_NAME}}

{{THESIS}}

**Use when:** {{PROMISE}}

This is one **catalogued starting approach** in the open approach registry — not a mandated formula, not a closed taxonomy, and not tied to a renderer or design style. Adapt or combine it, or author the approach this brief needs with `launch_director.py new-approach` (adds `templates/video/launch/approaches/<id>.json`). Source record: `templates/video/launch/approaches.json` (approach `{{APPROACH_ID}}`).

Design style is the other independent axis: default it to the scenario's canonical visual identity via `launch_director.py scenario-style <scenario>`, or seeded design dimensions when absent. The paired base format is `{{FORMAT_ID}}`, also a starting contract. Assemble capability choices (research, prose, capture, b-roll, voice, music, edit, review, delivery) from `templates/video/capabilities/` and their `video-*` skills; substitute any trusted route when it fits better.

### Signature move (starting idea)

{{SIGNATURE_MOVE}}

### Direction dials (starting dials)

{{DIALS}}

### Structure (starting rhythm; scale to the film's full runtime)

Approach beats describe a starting proportion, not fixed seconds. Project them to the actual target runtime (`--runtime <seconds>`), or rewrite the beats for the story. A short look study may test a visual direction, but flagship direction candidates must convey the complete story and runtime.

{{STRUCTURE}}

### Shot grammar (strong defaults, not laws)

{{SHOT_GRAMMAR}}

### Craft decisions (starting territory)

- **Ground:** {{GROUND}}
- **Type:** {{TYPOGRAPHY}}
- **Motion:** {{MOTION}}
- **Sound:** {{SOUND}}
- **Required assets:** {{REQUIRED_ASSETS}}
- **Technologies:** {{TECHNOLOGIES}}

### Quality signals

These are signals to check against the exact film, not a whole-film score.

{{QUALITY_RULES}}

### Failure modes to avoid

{{FAILURE_MODES}}

### Using this approach

1. Build a seeded production plan: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>`; read the capability records it selects and override routes with `--set capability=route` when the destination calls for another trusted route.
2. For a flagship, run `python3 tools/media-production/launch_director.py directions --scenario <scenario> --count 3 --seed <seed> --runtime <seconds>` (compare three materially distinct approaches and at least four differing dials); choose one or author/adapt a better approach. Never treat three recolors as three directions, and do not use short excerpts as complete story candidates.
3. Attach the chosen direction record as `artifact.launch_direction` at the Video Studio format stage; the script/previs/assets/edit/master/review gates still apply.
4. Use real product evidence and the capability routes that fit; render with the compositor/renderer best suited to the approach and assets (HTML Film, HyperFrames, Remotion, Blender, Three.js, FFmpeg or another registered adapter/route). Validate a representative frame/storyboard and run the route's relevant layout/audit/floors before the full render; fix defects before declaring a direction complete.
5. Register the exact master in Video Studio and keep operator review truthful and exact-version. Publishing/account actions remain operator-gated.

### Where the evidence lives

{{SOURCES}}
