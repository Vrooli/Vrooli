---
name: "video-launch-founder-manifesto"
description: "Launch approach skill: Founder Manifesto. A real human names the belief and friction, then the film cuts to the product proving it before returning to the face. Use with launch-video and the scenario design-token extractor."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "launch", "approach", "founder-manifesto"]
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
## Launch approach reference: Founder Manifesto

A real human names the belief and friction, then the film cuts to the product proving it before returning to the face.

**Use when:** The viewer trusts the person and the product because a specific belief is demonstrated rather than performed.

This is one **catalogued starting approach** in the open approach registry — not a mandated formula, not a closed taxonomy, and not tied to a renderer or design style. Adapt or combine it, or author the approach this brief needs with `launch_director.py new-approach` (adds `templates/video/launch/approaches/<id>.json`). Source record: `templates/video/launch/approaches.json` (approach `founder-manifesto`).

Design style is the other independent axis: default it to the scenario's canonical visual identity via `launch_director.py scenario-style <scenario>`, or seeded design dimensions when absent. The paired base format is `founder-to-camera`, also a starting contract. Assemble capability choices (research, prose, capture, b-roll, voice, music, edit, review, delivery) from `templates/video/capabilities/` and their `video-*` skills; substitute any trusted route when it fits better.

### Signature move (starting idea)

The presenter names a belief, then the film cuts mid-sentence to the product proving it before returning to the face.

### Direction dials (starting dials)

- **energy:** conversational
- **density:** sparse
- **ground:** real-room-or-field
- **depth:** shallow
- **camera:** locked-eyeline
- **type:** documentary-subtitle
- **texture:** natural-grain
- **colour:** warm-neutral-plus-signal
- **product:** proof-inserts
- **sound:** room-tone-voice
- **voice:** narrated
- **arc:** origin-build-log
- **rhetorical_device:** testimony
- **turn:** late
- **climax:** demonstrated-result
- **ending:** direct-address
- **opening_state:** face-already-talking
- **copy_placement:** lower-third-then-inserts
- **human_presence:** presenter-face

### Structure (starting rhythm; scale to the film's full runtime)

Approach beats describe a starting proportion, not fixed seconds. Project them to the actual target runtime (`--runtime <seconds>`), or rewrite the beats for the story. A short look study may test a visual direction, but flagship direction candidates must convey the complete story and runtime.

- **hook** (0-5 s): Buys trust: a real person names a specific belief/problem in their own voice. Open on the speaker already mid-thought in a real environment; subtitles readable, no logo slate.
- **proof** (5-13 s): Buys credibility: the film cuts from the speaker to a real product proof of the claim. Carry the spoken word across the cut into a visible action/result.
- **proof-two** (13-19 s): Buys depth: return to the speaker for a short turn, then a second proof. Keep speech and image tightly word-synced; cut on the noun/verb.
- **close** (19-24 s): Buys action: direct address plus one destination or action. End on the person or product in use, not a logo card.

### Shot grammar (strong defaults, not laws)

- Real eyeline, natural framing and honest room light; no uncanny synthetic face presented as a real founder.
- Cut on the spoken word from face to product proof; carry the object or gesture across the cut.
- Subtitles/captions carry full comprehension muted; no decorative lower-third labels.
- Proof inserts are real captures, magnified and readable; not stock footage.
- One speaker/one place/one promise; avoid montage overload.

### Craft decisions (starting territory)

- **Ground:** Real environment or honest material surface; no invented stage if the speaker is not real.
- **Type:** Documentary captions/subtitles clear at phone width; one restrained title or end action; no tracked-caps chrome.
- **Motion:** Natural speaker motion, hard cuts on spoken word to proof inserts, minimal decorative movement.
- **Sound:** Real voice and room tone primary; light score only where it supports pacing; no fake applause or hype.
- **Required assets:** real consented speaker or clearly disclosed synthetic persona, approved script/claims, real product proof capture, scenario design tokens
- **Technologies:** `browser-automation-studio`, `device-studio`, `audio-tools`, `html-film`, `ffmpeg`

### Quality signals

These are signals to check against the exact film, not a whole-film score.

- Any synthetic presenter is disclosed; never fabricate a customer or founder testimonial.
- Word-synced cut from face to product proof; captions accurate.
- One belief/claim is proven on screen; no feature list.
- No page chrome, counters or generic lower-third labels.
- Phone-width readability and muted comprehension are checked.
- End on a person/product action, not a logo+tagline+button footer.

### Failure modes to avoid

- Generic talking head with no proof
- Synthetic face presented as a real customer
- Script reading features, not a belief
- Cut to unrelated b-roll

### Using this approach

1. Build a seeded production plan: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>`; read the capability records it selects and override routes with `--set capability=route` when the destination calls for another trusted route.
2. For a flagship, run `python3 tools/media-production/launch_director.py directions --scenario <scenario> --count 3 --seed <seed> --runtime <seconds>` (compare three materially distinct approaches and at least four differing dials); choose one or author/adapt a better approach. Never treat three recolors as three directions, and do not use short excerpts as complete story candidates.
3. Attach the chosen direction record as `artifact.launch_direction` at the Video Studio format stage; the script/previs/assets/edit/master/review gates still apply.
4. Use real product evidence and the capability routes that fit; render with the compositor/renderer best suited to the approach and assets (HTML Film, HyperFrames, Remotion, Blender, Three.js, FFmpeg or another registered adapter/route). Validate a representative frame/storyboard and run the route's relevant layout/audit/floors before the full render; fix defects before declaring a direction complete.
5. Register the exact master in Video Studio and keep operator review truthful and exact-version. Publishing/account actions remain operator-gated.

### Where the evidence lives

- AbubakrChan/product-launch-motion
- templates/video/formats/founder-to-camera.json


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

<!-- generated from templates/video/launch/approaches.json approach founder-manifesto -->
