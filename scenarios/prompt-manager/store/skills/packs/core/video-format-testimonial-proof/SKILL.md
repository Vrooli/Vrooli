---
name: "video-format-testimonial-proof"
description: "Produce a testimonial proof film from real customer evidence with truthful claims, strong cold-open, product-through-output visual grammar and broadcast captions."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "social-ads"]
  icon: "quote"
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
## Practice focus: Testimonial Proof Film (video-format-testimonial-proof)

Produce a testimonial proof film from real customer evidence with truthful claims, strong cold-open, product-through-output visual grammar and broadcast captions. Read the source record at `templates/video/formats/testimonial-proof.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A new buyer trusts the outcome because a real person states it in their own words.

### Format contract

| Field | Value |
|---|---|
| Category | `social-ads` |
| Promise | A new buyer trusts the outcome because a real person states it in their own words. |
| Runtime | 20-120 (default 60) s |
| Aspect | 16:9, 9:16 |
| Channels | landing-page, youtube, linkedin, meta-ads |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **customer-claim**: Cold-open on the strongest verbatim customer line or result, with the speaker already on screen; no intro slate.

- **hook** (0-6 s): Strongest customer line over the person and result.
- **before** (6-18 s): What was broken or slow; concrete stakes.
- **build** (18-42 s): What they built/used with the product; screen or artifact proof.
- **result** (42-54 s): Specific outcome and closing reaction; mark and one action.

### Craft decisions

- **Picture:** Two-camera interview coverage, bright lounge/workshop, shallow depth of field; product shown through the user's output; lower-third name/role only when truthful; no stock spokesperson.
- **Type:** Lower-third chyron + 1-3 word emphasis flip of the remembered claim; end mark; captions broadcast style 42 chars/line and <= 17 cps for accessibility.
- **Motion:** Interviews 3-6 s per shot, screen recordings 6-12 s, cuts on emotion/claim; no decorative transitions.
- **Sound:** Verbatim speech primary, natural room tone; light score under cuts; no music masking the claim; legal line inside frame if regulated.

Design aesthetics to pair or vary: `botanical`, `surfaces-materials-finishes-felt`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- Every quote is verbatim and attributable; never fabricate a customer, logo, rating or result.
- Disclose paid or incentivized endorsements and AI-generated imagery; no real-person likeness without consent.

### Production loop

1. Collect verified quotes, names, roles, permissions and outcome evidence.
2. Select one through-line and three proof artifacts; reject unsupported claims.
3. Cut cold-open, before/build/result with captions and legal lines; test comprehension with sound and picture separately.

### Disclosure and rights

Mark paid/incentivized endorsements; synthetic media disclosed at birth; no fabricated endorsements or real-person likeness.

### Failure modes

- Invented or paraphrased testimonial
- Logo wall replacing proof
- Product feature tour
- Unmarked paid endorsement

### Where the evidence lives

- library/marketing-creative/lists/01-video-style-vocabulary.md#testimonial-proof
- library/video-production-craft/lists/03-safe-zones-and-legibility.md

Technology routes to consider: `browser-automation-studio`, `audio-tools`, `hyperframes`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/testimonial-proof.json -->
