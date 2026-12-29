---
name: "video-launch-task-demo-voiceover"
description: "Launch approach skill: Task Demo with Voiceover. One real task is demonstrated end-to-end at readable scale with a calm narrator and callouts that only mark state changes. Use with launch-video and the scenario design-token extractor."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "launch", "approach", "task-demo-voiceover"]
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
## Launch approach reference: Task Demo with Voiceover

One real task is demonstrated end-to-end at readable scale with a calm narrator and callouts that only mark state changes.

**Use when:** The viewer can repeat the task themselves and knows exactly what the product changes.

This is one **catalogued starting approach** in the open approach registry — not a mandated formula, not a closed taxonomy, and not tied to a renderer or design style. Adapt or combine it, or author the approach this brief needs with `launch_director.py new-approach` (adds `templates/video/launch/approaches/<id>.json`). Source record: `templates/video/launch/approaches.json` (approach `task-demo-voiceover`).

Design style is the other independent axis: default it to the scenario's canonical visual identity via `launch_director.py scenario-style <scenario>`, or seeded design dimensions when absent. The paired base format is `screen-demo-voiceover`, also a starting contract. Assemble capability choices (research, prose, capture, b-roll, voice, music, edit, review, delivery) from `templates/video/capabilities/` and their `video-*` skills; substitute any trusted route when it fits better.

### Signature move (starting idea)

No cut until the task completes; every overlay points only at the state that just changed.

### Direction dials (starting dials)

- **energy:** measured
- **density:** task-focused
- **ground:** screen-world
- **depth:** flat-2d
- **camera:** locked-holds
- **type:** brand-grotesk
- **texture:** clean
- **colour:** brand-palette
- **product:** literal-capture
- **sound:** narrator-forward
- **voice:** narrated
- **arc:** single-task
- **rhetorical_device:** pure-demonstration
- **turn:** payoff-late
- **climax:** result-reveal
- **ending:** next-action
- **opening_state:** screen-ready
- **copy_placement:** overlay-callouts
- **human_presence:** presenter-cursor

### Structure (starting rhythm; scale to the film's full runtime)

Approach beats describe a starting proportion, not fixed seconds. Project them to the actual target runtime (`--runtime <seconds>`), or rewrite the beats for the story. A short look study may test a visual direction, but flagship direction candidates must convey the complete story and runtime.

- **hook** (0-3 s): Buys relevance: the viewer sees the task's start state and hears one concrete outcome. Name the task and the user in one line over the real start state.
- **steps** (3-13 s): Buys competence: each visible action causes the next state with one callout. Keep cursor/action and state change readable; never cut mid-step; voice leads with pauses.
- **payoff** (13-18 s): Buys proof: let the result breathe on screen without covering it. Hold the completed state; callout names the concrete result only.
- **next** (18-21 s): Buys action: one destination or next step, short and clear. One next action; no feature list or generic end-card footer.

### Shot grammar (strong defaults, not laws)

- Frame the real task at a readable crop; UI text in the action area is >=0.04H or magnified.
- Cursor/action and resulting state change stay in the same shot; cut only on completed steps or the payoff.
- Callouts sit near the changed state and exit before the next action.
- No fake browser chrome around the product; use a designed surface or direct full-bleed capture.
- One task per film; keep navigation chrome minimal or cropped out.

### Craft decisions (starting territory)

- **Ground:** Brand surface or direct product capture with a controlled frame; generous margins around the action.
- **Type:** Brand sans; one clear headline per act, callouts 2.6-4% height, captions readable, no page chrome.
- **Motion:** Mostly locked holds with UI motion carrying the story; subtle push-in only to reveal a result; cuts on completed state changes.
- **Sound:** Narrator-forward with clear pauses; light bed and action-tied UI cues; no busy sound effects.
- **Required assets:** real task capture or current fixture capture, approved script and claims, scenario design tokens, narrator audio
- **Technologies:** `browser-automation-studio`, `device-studio`, `html-film`, `audio-tools`, `ffmpeg`

### Quality signals

These are signals to check against the exact film, not a whole-film score.

- The task completes on screen; no cut before the result.
- Every overlay is tied to a visible state change and never covers the result.
- Narration wording matches approved copy; captions and sidecar timing match.
- Readable UI and captions at phone width; no tiny full-window tour.
- No page chrome or template deck layout.
- End on the completed result or one next action.

### Failure modes to avoid

- Speed-run montage with no readable state
- Callouts floating over unrelated UI
- Narrator describing features not visible
- Too much chrome, unreadable text

### Using this approach

1. Build a seeded production plan: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>`; read the capability records it selects and override routes with `--set capability=route` when the destination calls for another trusted route.
2. For a flagship, run `python3 tools/media-production/launch_director.py directions --scenario <scenario> --count 3 --seed <seed> --runtime <seconds>` (compare three materially distinct approaches and at least four differing dials); choose one or author/adapt a better approach. Never treat three recolors as three directions, and do not use short excerpts as complete story candidates.
3. Attach the chosen direction record as `artifact.launch_direction` at the Video Studio format stage; the script/previs/assets/edit/master/review gates still apply.
4. Use real product evidence and the capability routes that fit; render with the compositor/renderer best suited to the approach and assets (HTML Film, HyperFrames, Remotion, Blender, Three.js, FFmpeg or another registered adapter/route). Validate a representative frame/storyboard and run the route's relevant layout/audit/floors before the full render; fix defects before declaring a direction complete.
5. Register the exact master in Video Studio and keep operator review truthful and exact-version. Publishing/account actions remain operator-gated.

### Where the evidence lives

- Video Shotcraft
- AbubakrChan/product-launch-motion
- templates/video/formats/screen-demo-voiceover.json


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

<!-- generated from templates/video/launch/approaches.json approach task-demo-voiceover -->
