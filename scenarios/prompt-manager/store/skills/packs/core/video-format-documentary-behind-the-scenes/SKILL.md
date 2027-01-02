---
name: "video-format-documentary-behind-the-scenes"
description: "The viewer believes the work is real because they watched it happen."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "story"]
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
## Practice focus: Documentary Behind the Scenes (video-format-documentary-behind-the-scenes)

The viewer believes the work is real because they watched it happen. Read the source record at `templates/video/formats/documentary-behind-the-scenes.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer believes the work is real because they watched it happen.

### Format contract

| Field | Value |
|---|---|
| Category | `story` |
| Promise | The viewer believes the work is real because they watched it happen. |
| Runtime | 45-180 (default 90) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **real-moment-in-progress**: Open on real work already happening with natural sound; no title card or interview setup first.

- **open** (0-10 s): A real process moment in progress, with hands, tools, place and natural sound.
- **work** (10-45 s): The real work and its constraint: a decision, a failure, a fix; product as the place it happens.
- **payoff** (45-75 s): The visible result and the person's reaction or explanation.
- **close** (75-90 s): One-line context/name and destination; no marketing slogans over the process.

### Craft decisions

- **Picture:** Observational handheld or locked documentary framing, natural light, real workspace; product appears as the actual tool used; cutaways show genuine process, not stock.
- **Type:** Minimal lower-thirds at 2.5-3.5% frame height; captions 2.2-2.8%; no giant marketing cards over the work.
- **Motion:** Let actions finish; cut on process beats; 2-4 shots per 10 s; no hyperactive zooms or decorative transitions.
- **Sound:** Natural sound and real speech are primary; music quiet or absent under dialogue; do not drown process foley.

Design aesthetics to pair or vary: `soft-focus-bare`, `magazine-cover`, `historic-movements-bauhaus-1919-1933`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- Footage and people are real, consented and rights-cleared; disclose synthetic stand-ins.
- Show an actual process and result, not a staged feature demo pretending to be documentary.
- Product claims stay within what the captured work proves.
- Sound records real speech and process foley; no wall-to-wall stock music.
- No fabricated interviews, testimonials or outcomes.
- Keep captions inside safe zones and off faces.

### Production loop

1. Find one real process with a visible constraint, decision and payoff.
2. Get consent and capture natural sound plus multiple angles of the work.
3. Log the process beats and choose the honest story spine.
4. Cut on actions, keep real sound primary, and verify every claim against the footage.
5. Export with consent, provenance and disclosure.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Staged fake documentary
- Uncredited process footage
- Marketing slogan over real work
- Feature tour disguised as behind the scenes

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#documentary-behind-the-scenes

Technology routes to consider: `browser-automation-studio`, `device-studio`, `ffmpeg`, `audio-tools`, `image-tools`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/documentary-behind-the-scenes.json -->
