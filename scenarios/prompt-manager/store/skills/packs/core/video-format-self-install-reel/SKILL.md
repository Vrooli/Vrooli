---
name: "video-format-self-install-reel"
description: "Make a self-install process reel from real photos/clips: result hook, animated step sequence, satisfying motion/sound and honest process/CTA."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "direct-response"]
  icon: "hammer"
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
## Practice focus: Self-Install Process Reel (video-format-self-install-reel)

Make a self-install process reel from real photos/clips: result hook, animated step sequence, satisfying motion/sound and honest process/CTA. Read the source record at `templates/video/formats/self-install-reel.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A viewer sees every step and believes the process is simpler than they feared.

### Format contract

| Field | Value |
|---|---|
| Category | `direct-response` |
| Promise | A viewer sees every step and believes the process is simpler than they feared. |
| Runtime | 15-45 (default 25) s |
| Aspect | 9:16, 4:5 |
| Channels | tiktok, reels, youtube-shorts |
| Evidence grade | `E2` |

### Hook and structure

Open in `2` s using **result-then-rewind**: Show the finished install first, then snap to step 1; overlay 'Watch it install itself' or a concrete outcome.

- **result-hook** (0-3 s): Finished object + one line of outcome.
- **steps** (3-19 s): 3-7 crisp steps; each photo/asset animates into place with a short label; show a tool or measurement where it matters.
- **result-return** (19-23 s): Return to finished state with the key benefit/result.
- **cta** (23-25 s): One quote/booking/follow action.

### Craft decisions

- **Picture:** Real job photos or short clips as source plates, cut out/parallax into a consistent scene; step number and label in one place; same room/object stays spatially coherent across steps; brand palette but not sterile.
- **Type:** Step number + 2-5 word label; big readable on phone; consistent placement; captions for spoken explanation; avoid covering the installed item.
- **Motion:** Each step enters with one motion (slide, drop, snap, reveal); use spring/settle; keep sequence additive so viewer tracks progress; step changes on beat.
- **Sound:** Satisfying tactile clicks/snaps per step; short synth/percussion bed; optional synthetic voice reading steps; keep total <= 45 s.

Design aesthetics to pair or vary: `surfaces-materials-finishes-felt`, `botanical`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- Audio is present on every film over 15 s; mix to the destination target (-14 LUFS online default, -1.5 dBTP ceiling) with voice separate from music/SFX stems.
- Steps match the real process and order; do not invent steps, safety or results.
- Source photos/clips are owned or rights-cleared; cutout edges inspected.

### Production loop

1. Collect real process evidence and verify step order; note safety/tool requirements.
2. Choose the consistent scene and cutout treatment; storyboard 3-7 steps + result return.
3. Animate each step, add minimal labels/sound, test phone legibility and process accuracy.

### Disclosure and rights

Disclose synthetic voice/imagery; show real work and avoid misleading before/after or safety claims.

### Failure modes

- Invented or missing step
- Static slideshow
- Labels covering the work
- Overlong intro before the result

### Where the evidence lives

- https://dsrx.vercel.app/r/self-install-reel-skill

Technology routes to consider: `image-tools`, `hyperframes`, `remotion`, `audio-tools`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/self-install-reel.json -->
