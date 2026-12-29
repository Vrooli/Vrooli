---
name: "video-format-ui-launch-film"
description: "Make a UI-led product launch film: one real workflow, state changes as the argument, restrained type, motion and sound that exceed generic screen tours."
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
## Practice focus: UI Launch Film (video-format-ui-launch-film)

Make a UI-led product launch film: one real workflow, state changes as the argument, restrained type, motion and sound that exceed generic screen tours. Read the source record at `templates/video/formats/ui-launch-film.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A stranger can name what the product does and why it matters after one muted pass.

### Format contract

| Field | Value |
|---|---|
| Category | `product-launch` |
| Promise | A stranger can name what the product does and why it matters after one muted pass. |
| Runtime | 30-90 (default 60) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, linkedin, product-hunt |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **result-or-typed-prompt**: Open on a concrete typed prompt, a changed result, or the finished state already moving; never on a feature list or menu.

- **hook** (0-5 s): A readable prompt, claim card or finished result already in motion.
- **proof-one** (5-22 s): One task from input to visible result; one frame-breaking state change every 2-3 seconds.
- **proof-two** (22-40 s): A second capability shown as one moving object, not a tour of menus.
- **contrast** (40-50 s): Name the before state and the changed result; keep the product on screen.
- **close** (50-60 s): 2-4 word payoff, mark, URL or one action. No feature dump.

### Craft decisions

- **Picture:** Real product UI cropped to the working panel (about 65-80% width), oversized cursor/click cues, generous ground windows around panels; a distinct ground colour per act; one accent halo or ribbon; no fake laptop shell around a tiny screen.
- **Type:** One geometric or neo-grotesque family; claim cards 2-4 words at 6-9% frame height with one accent word; UI text stays 1.5-3% as texture unless punched in 150-300% for a proof.
- **Motion:** Morph/ribbon/punch-in transitions, spring-stack and cursor-follow; 3-6 state changes per 10 s; ease both ends; no linear slides; type enters word-by-word or by weight wave, not one uniform fade.
- **Sound:** Music-led with typing ticks and soft clicks; optional short narration at <= 2.5 words/s. Duck bed 12-18 dB under voice with 800 ms fades. No generic whoosh on every cut.

Design aesthetics to pair or vary: `japanese-swiss`, `surfaces-materials-finishes-thermal-gradient`, `reference-seeds-y2k-sony-ads`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- The decisive proof is a real UI state change, not a highlight box or cursor wiggle.
- End card lasts 1-4 s with <= 6 words and one destination.

### Production loop

1. Resolve offer, audience, approved claims and one decisive workflow.
2. Capture the real product at source pixels in a presentation instance; reject loading, empty and placeholder states.
3. Pick a format record and design aesthetics; write the style card and SPEC with numbers.
4. Build a 6-12 shot EDL where every shot changes state; score music and type entries against beat markers.
5. Render, check mute comprehension and phone-width legibility, repair and record exact hashes.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Feature list over screen recordings
- Whole editor screenshot held static
- Laptop mock-up around tiny UI
- Logo-first opener or dark-void glow default

### Where the evidence lives

- library/marketing-creative/lists/01-video-style-vocabulary.md#ui-choreography
- library/design-intelligence/lists/19-video-craft.md

Technology routes to consider: `hyperframes`, `remotion`, `browser-automation-studio`, `ffmpeg`, `device-studio`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/ui-launch-film.json -->
