---
name: "video-format-live-action-story"
description: "The viewer feels the human problem and recognizes the product as the turn of the story."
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
## Practice focus: Live-Action Story (video-format-live-action-story)

The viewer feels the human problem and recognizes the product as the turn of the story. Read the source record at `templates/video/formats/live-action-story.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer feels the human problem and recognizes the product as the turn of the story.

### Format contract

| Field | Value |
|---|---|
| Category | `story` |
| Promise | The viewer feels the human problem and recognizes the product as the turn of the story. |
| Runtime | 25-90 (default 45) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **human-tension-before-product**: Open on the person and the tension in one concrete action; do not open on the product or a logo.

- **tension** (0-10 s): A person in a real situation with a concrete problem or desire, product absent.
- **turn** (10-22 s): The product enters as the answer or one beat; the action changes state visibly.
- **result** (22-36 s): The human consequence of the result, shown through face, hand or action.
- **close** (36-45 s): One-line slogan or name, held 2-4 s; no feature list.

### Craft decisions

- **Picture:** Staged real scenes with motivated light and practical colour; product in hand or as a real prop; shallow depth of field; no fake UI mockups or generic AI montage look.
- **Type:** Almost no added type; one end slogan of 2-6 words; dialogue/captions at 2.2-2.8% frame height; no HUD labels.
- **Motion:** Camera follows the actor's action; cut on action and reaction; 3-6 shots per 10 s; hold the turn long enough to read; avoid slow-motion cliché.
- **Sound:** Dialogue and real room sound carry the scene; music enters at the turn; no wall-to-wall voiceover explaining the joke or feeling.

Design aesthetics to pair or vary: `magazine-cover`, `torn-paper-portrait`, `soft-focus-screened`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- The human problem gets meaningful screen time before the product enters.
- Every person is real, consented or clearly disclosed synthetic talent; no fake testimonial.
- The product's turn is visible and honest; no miracle result unsupported by evidence.
- No feature list or bullet takeaway; one slogan at most.
- Text captions stay inside safe zones and never cover a face or the decisive action.
- Disclose AI-generated footage/voices at birth and on the platform.

### Production loop

1. Write the one human tension and the turn; keep the script visual and short.
2. Cast or generate consented talent and lock the scene, wardrobe and light.
3. Shoot/stage the tension, turn and result with clear actions and reactions.
4. Sound-design the turn, add one slogan, and review muted.
5. Export with talent/disclosure and a truthful claims record.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Opening on the product
- A product feature list as the punchline
- Unsupported miracle result
- Fabricated customer story

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#live-action-story

Technology routes to consider: `image-tools`, `audio-tools`, `ffmpeg`, `remotion`, `browser-automation-studio`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/live-action-story.json -->
