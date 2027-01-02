---
name: "video-format-meme-native"
description: "The target viewer recognizes the in-joke instantly and shares it because it feels native to their feed."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "social-ads"]
  icon: "video"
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
## Practice focus: Meme-Native Ad (video-format-meme-native)

The target viewer recognizes the in-joke instantly and shares it because it feels native to their feed. Read the source record at `templates/video/formats/meme-native.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The target viewer recognizes the in-joke instantly and shares it because it feels native to their feed.

### Format contract

| Field | Value |
|---|---|
| Category | `social-ads` |
| Promise | The target viewer recognizes the in-joke instantly and shares it because it feels native to their feed. |
| Runtime | 5-25 (default 12) s |
| Aspect | 9:16, 1:1, 16:9 |
| Channels | tiktok, instagram, x, youtube |
| Evidence grade | `E1` |

### Hook and structure

Open in `1` s using **recognizable-template-twist**: Match the recognizable template's first frame immediately; the first second must read as native, not an ad.

- **setup** (0-3 s): The known template's setup is recognizable in one frame or line.
- **twist** (3-8 s): The brand/product twist lands; the joke maps onto the product's real meaning.
- **payoff** (8-12 s): The punchline and product payoff land together; one small destination card.

### Craft decisions

- **Picture:** Faithful to the meme/template grammar; phone-native aspect and pace; product inserted honestly into the template; no studio sheen or corporate overlay.
- **Type:** Template-consistent face and caption style; one punchline line <=8 words; no paragraph copy.
- **Motion:** Fast template-native pacing, holds on the punchline; avoid cinematic slow moves.
- **Sound:** Native audio or template sound if licensed; punchline timed to the edit; no polished jingle.

Design aesthetics to pair or vary: `bitmap-editorial`, `surfaces-materials-finishes-pixel-mosaic`, `screen-internet-web-brutalism`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- The audience must recognize the template in the first second.
- The product maps onto the template's real meaning; reject forced memes.
- Do not use copyrighted characters, footage or music without clearance.
- No misleading claim hidden in the joke; disclosure stays readable.
- Keep it short and shareable; reject a 60-second meme.
- The punchline lands even muted.

### Production loop

1. Confirm the in-group, the specific template and why the product maps to it.
2. Draft three punchlines; pick the one that works muted and in-context.
3. Produce the template-native frames with a clear product insertion.
4. Time audio/punchline, check first second, and export with disclosure.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Forced brand meme with no in-group
- Borrowed copyrighted character or audio
- Long ad wrapped around a weak joke
- Misleading claim inside the joke

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#meme-native

Technology routes to consider: `remotion`, `hyperframes`, `ffmpeg`, `image-tools`, `audio-tools`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/meme-native.json -->
