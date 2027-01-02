---
name: "video-format-founder-to-camera"
description: "The viewer hears a credible person own one change and can repeat it in a sentence."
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
## Practice focus: Founder to Camera (video-format-founder-to-camera)

The viewer hears a credible person own one change and can repeat it in a sentence. Read the source record at `templates/video/formats/founder-to-camera.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer hears a credible person own one change and can repeat it in a sentence.

### Format contract

| Field | Value |
|---|---|
| Category | `product-launch` |
| Promise | The viewer hears a credible person own one change and can repeat it in a sentence. |
| Runtime | 30-180 (default 75) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **hard-claim-or-news**: Start mid-breath on the hard sentence, the changed price or the access fact; no greeting, logo sting or premise run-up.

- **hook** (0-5 s): The changed fact or belief stated in one hard sentence while the speaker is already on screen.
- **argument** (5-30 s): Why the change matters, with one product insert or a dedicated screen zone proving the claim.
- **proof** (30-60 s): A concrete demo, number or before/after shown full-bleed or punched to 150-250%; never a shrunken 50/50 split.
- **close** (60-75 s): Name, one-line promise and one action; stop.

### Craft decisions

- **Picture:** One frontal, eye-level medium shot in a real room; product inserts are full-bleed or sit in a fixed screen zone beside the presenter. No studio void, no split frame with unreadable UI.
- **Type:** One or two families; two-line name super at 2.5-3.5% frame height; claim cards <=6 words; product UI punched 150-250% when it carries the proof.
- **Motion:** Cut on sentence and argument changes, not on every breath; occasional 4-6% punch-ins; inserts land on the spoken noun; no drifting Ken Burns on a talking head.
- **Sound:** On-camera speech at 2.5-3.2 words/s with real room tone; music silent or below -24 LUFS under speech; no whoosh on every cut.

Design aesthetics to pair or vary: `editorial-brutalism`, `japanese-swiss`, `american-dynamism`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is the speaker mid-sentence or the changed fact, never a logo or fade from black.
- Name the product and the change within 10 seconds unless the brand already has attention.
- Every number or policy claim is backed by supplied evidence; no invented user counts.
- The presenter is the person entitled to announce the news; do not fake a founder or customer.
- Text stays <=6 words per claim card and inside platform safe zones.
- Close in 4-5 words with one destination; no feature-list end card.
- Give one concrete product proof instead of a feature tour.

### Production loop

1. Resolve the one change the founder owns and the evidence for it.
2. Capture a clean frontal take plus the product proof insert at source pixels.
3. Pick the style card and write the hard opening sentence before the rest of the script.
4. Cut on sentences, keep one screen zone for the product, and review phone-width legibility.
5. Export with exact captions, claims and disclosure recorded.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Twenty seconds of premise before the first product shot
- Greeting or logo-first opener
- Shrunk 50/50 presenter-and-UI split
- Putting a policy claim in someone else's mouth

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#founder-to-camera

Technology routes to consider: `browser-automation-studio`, `device-studio`, `ffmpeg`, `audio-tools`, `image-tools`, `hyperframes`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/founder-to-camera.json -->
