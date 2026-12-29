---
name: "video-format-in-this-town-roblox"
description: "Create an 'In This Town' style Roblox story short: one absurd rule, escalating logical consequences, native/code staging and a clear reveal."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "game-world"]
  icon: "gamepad"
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
## Practice focus: In This Town Roblox Skit (video-format-in-this-town-roblox)

Create an 'In This Town' style Roblox story short: one absurd rule, escalating logical consequences, native/code staging and a clear reveal. Read the source record at `templates/video/formats/in-this-town-roblox.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** Viewers can read the rule in the opening frame and stay for the escalating absurdity and payoff.

### Format contract

| Field | Value |
|---|---|
| Category | `game-world` |
| Promise | Viewers can read the rule in the opening frame and stay for the escalating absurdity and payoff. |
| Runtime | 25-75 (default 45) s |
| Aspect | 9:16, 16:9 |
| Channels | youtube-shorts, tiktok, reels |
| Evidence grade | `E2` |

### Hook and structure

Open in `2` s using **rule-stated-in-frame**: Frame 0 shows the town rule as a readable sign/overlay and a character already testing it.

- **rule** (0-4 s): State the strange town rule plainly; show the world and a character.
- **consequence-one** (4-16 s): First logical consequence; character reacts.
- **escalation** (16-32 s): Second/third consequence that builds on the rule; faster cuts.
- **reveal** (32-42 s): Contradiction or punchline already visible in the set.
- **button** (42-45 s): One reaction shot or short tag.

### Craft decisions

- **Picture:** Native Roblox Studio world (or code-built 3D equivalent) with readable signs, distinct character blockers/costumes, one clear object/palette per scene; camera holds character action in portrait; set pieces serve the rule.
- **Type:** Bold rule card/text pinned briefly or sign in world; short dialogue captions 3-6 words with speaker colour; keep within vertical safe area.
- **Motion:** Blocking and camera follow the rule; character reactions at beat; 4-6 cuts per 10 s; one establishing geography before faster escalation.
- **Sound:** Synthetic/directed voices distinct per character; sparse music and rule-tied sound cue; final sound beat on reveal; no copyrighted audio.

Design aesthetics to pair or vary: `space-age`, `surfaces-materials-finishes-felt`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- The rule, its consequences and the reveal share one visible logic; no unrelated random gag.
- Character identity, costume and voice stay consistent across shots.

### Production loop

1. Write the rule and the contradiction already visible in the set.
2. Write 4-6 beats with character reactions and exact spoken lines; lock cast and voices.
3. Build/stage shots in Studio or code; capture with timed camera and verify world state.
4. Cut, caption, mix and review comprehension with sound off and picture off.

### Disclosure and rights

Disclose synthetic voices/characters; original scripts only; no real-person or creator likeness/audio without rights.

### Failure modes

- Rule unclear until later
- Consequences unrelated to rule
- Static talking heads
- Copied creator script/audio

### Where the evidence lives

- https://dsrx.vercel.app/r/in-this-town-skill
- library/video-production-craft/lists/15-roblox-production.md
- library/video-story-and-formats/lists/02-viral-formats-by-lane.md

Technology routes to consider: `roblox-production`, `audio-tools`, `hyperframes`, `ffmpeg`, `blender`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/in-this-town-roblox.json -->
