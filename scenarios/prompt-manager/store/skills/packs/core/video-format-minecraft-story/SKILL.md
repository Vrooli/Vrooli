---
name: "video-format-minecraft-story"
description: "Produce a real-world Minecraft story or fact short with staged actors, observable state change, dense-motion review and directed voice/sound."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "game-world"]
  icon: "blocks"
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
## Practice focus: Minecraft Machinima / World Story (video-format-minecraft-story)

Produce a real-world Minecraft story or fact short with staged actors, observable state change, dense-motion review and directed voice/sound. Read the source record at `templates/video/formats/minecraft-story.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer sees a real in-game change and understands the rule or joke without external explanation.

### Format contract

| Field | Value |
|---|---|
| Category | `game-world` |
| Promise | The viewer sees a real in-game change and understands the rule or joke without external explanation. |
| Runtime | 20-120 (default 60) s |
| Aspect | 9:16, 16:9 |
| Channels | youtube-shorts, tiktok, youtube |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **observable-impossible-or-experiment**: Start on a concrete in-game object/result with a short line or readable label naming the stake.

- **hook** (0-4 s): Show the object/state and the question in one sentence.
- **setup** (4-18 s): Establish actor, hazard/item and geography in one coherent shot.
- **action** (18-45 s): The decisive action happens visibly; use native card/state, no teleport-as-walk.
- **result** (45-58 s): Show the changed state; mark counter or object clearly.
- **button** (58-60 s): Close on reaction or one line; no feature list.

### Craft decisions

- **Picture:** Real Minecraft world or high-fidelity rendered equivalent; control day/light and camera; keep actor, hazard and item in the same establishing shot; use close-ups where the action is small; readable signs/props; avoid empty natural terrain as accidental stage.
- **Type:** Short bold captions with one accent word; world signs/labels readable at phone width; minimal mechanical text; high contrast on bright sky.
- **Motion:** Actual locomotion or designed motion, not teleport spam; camera motivated; match cut on state changes; motion checked at dense intervals, not four stills.
- **Sound:** Directed or synthetic narrator; game-like ambience/music cues on state change; no copyrighted game audio beyond permitted use; mix clearly.

Design aesthetics to pair or vary: `space-age`, `surfaces-materials-finishes-felt`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- Audio is present on every film over 15 s; mix to the destination target (-14 LUFS online default, -1.5 dBTP ceiling) with voice separate from music/SFX stems.
- Dense-motion check: inspect full-speed action and cue-to-frame timing, not a 1 fps sheet alone.
- World state/starting inventory/rule verified before capture; source keys and replay reproducible.

### Production loop

1. Write the observable game event and verify the mechanic in the actual version.
2. Stage the set/actors/props and define starting state; script shots and cues before capture.
3. Capture selected shots with replay/recording; keep exact source, seed and world receipts.
4. Review dense motion and audio sync, caption phone width, and export channel cuts.

### Disclosure and rights

Disclose synthetic narration/renders; use permitted gameplay asset rules; never present staged behavior as live unedited play unless it is.

### Failure modes

- Teleport commands presented as walking
- Weak staging/empty terrain
- Silent clip without story
- Still-frame review masking motion failure

### Where the evidence lives

- library/video-production-craft/lists/14-minecraft-production.md
- library/video-story-and-formats/lists/02-viral-formats-by-lane.md
- https://dsrx.vercel.app/r/viral-app-formats

Technology routes to consider: `minecraft-production`, `minecraft-replay`, `blender`, `audio-tools`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/minecraft-story.json -->
