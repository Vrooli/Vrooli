---
name: "video-format-teaser-countdown"
description: "The viewer knows what is coming, when, and the one action to take."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "product-launch"]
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
## Practice focus: Teaser Countdown (video-format-teaser-countdown)

The viewer knows what is coming, when, and the one action to take. Read the source record at `templates/video/formats/teaser-countdown.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer knows what is coming, when, and the one action to take.

### Format contract

| Field | Value |
|---|---|
| Category | `product-launch` |
| Promise | The viewer knows what is coming, when, and the one action to take. |
| Runtime | 10-30 (default 18) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **withheld-reveal-date**: Open on one unexplained material, silhouette or number already moving; do not show the product or say 'coming soon'.

- **tease** (0-7 s): One ownable detail or countdown already in motion with a single line of type.
- **escalate** (7-14 s): A second detail or the date lands; withhold the full reveal.
- **close** (14-18 s): Name, date and one action; stop.

### Craft decisions

- **Picture:** One material, silhouette or object detail on a controlled ground; a bold date or number as the second visual; high contrast, one accent; no feature montage.
- **Type:** One display face; 1-4 word cards; the date/number is the visual peak; no paragraph copy.
- **Motion:** Short rhythmic cuts or one continuous push-in; countdown ticks or frame strips; keep the reveal withheld until the last beat.
- **Sound:** One strong rhythmic bed with a countdown or tick motif; sparse foley; no voice unless the teaser is a spoken announcement.

Design aesthetics to pair or vary: `reference-seeds-nasa-graphics-standards-manual`, `surfaces-materials-finishes-grainy-gradient`, `screen-internet-web-brutalism`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- Do not reveal the whole product or show a feature list; the tease is the contract.
- Date, time and destination are real and supplied; never invent urgency or a deadline.
- Card copy is <=6 words per beat and legible at phone width.
- First frame is a designed detail or number, never black or a bare logo.
- One action only; no competing links or QR stacks.
- No fake countdown or resetting timer.

### Production loop

1. Confirm the real reveal date, destination and one action.
2. Choose one ownable detail that can carry the tease without showing everything.
3. Build the countdown/tease beat map and check the first frame.
4. Score the tick motif, render, and test muted comprehension on a phone.
5. Export with the exact date and destination verified.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Showing the whole product in the first frame
- Invented urgency or fake deadlines
- 'Coming soon' with no reason to care
- Feature list in a 15-second teaser

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#teaser-countdown

Technology routes to consider: `hyperframes`, `remotion`, `threejs`, `ffmpeg`, `audio-tools`, `image-tools`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/teaser-countdown.json -->
