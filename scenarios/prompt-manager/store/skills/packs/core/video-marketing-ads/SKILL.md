---
name: "video-marketing-ads"
description: "Choose or remix a marketing video format from the ad-format and style evidence, connect it to one audience/objective/offer, and produce original on-brand short-form video with honest claims and disclosure."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["marketing", "ads", "video", "ugc", "direct-response", "formats"]
  icon: "megaphone"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "prose-studio", "content-desk", "asset-studio"]
    commands: ["python3 tools/media-production/video_registry.py", "python3 tools/media-production/script_lint.py", "python3 tools/media-production/text_layers.py", "video-studio list", "video-studio outcomes --format ui-launch-film", "PYTHONPATH=scenarios/graphics-studio python3 -m poster_library"]
  origin:
    kind: "authored"
---
## Practice focus: Marketing Video and Ad Formats

Choose or remix a marketing video format from the ad-format and style evidence, connect it to one audience/objective/offer, and produce original on-brand short-form video with honest claims and disclosure.

Read the format record before producing; formats are data in `templates/video/formats/` and generated type skills are `video-format-<id>`. Pick or show one with `python3 tools/media-production/video_registry.py pick|show`.

Video concerns are split into small capability records in `templates/video/capabilities/` with generated skills: `video-approaches`, `video-broll`, `video-capture`, `video-delivery`, `video-edit`, `video-music`, `video-prose`, `video-research`, `video-review`, `video-sourcing`, `video-styles`, `video-voice`. Read the capability skill that owns the concern and choose the route that fits the destination; those skills are decision guides, not method mandates. Override a seeded route with `video_capabilities.py plan --set capability=route` and add a route/adapter/approach/format record when a recurring need is missing.

### Production loop

1. State objective, channel, funnel stage, audience, offer and the one measurable action.
2. Choose an ad format from the complete 113-format library (`templates/video/marketing/ad-formats.json`; import/verify with `ad_formats_import.py`) and a poster archetype (`scenarios/graphics-studio/catalog/poster-archetypes.json`); the library includes measured hit-rate/leaderboard/sample fields where the corpus has them, with policy notes on comparison and before/after formats.
3. Select a format from `templates/video/formats/` (UGC, winning-ad remix, testimonial, before/after, faceless promo) and a hook form; record the mechanism borrowed and what is original.
4. Write hooks and script via Prose Studio situations (`hooks`, `ai-ugc`, `marketing`), keeping one idea per beat and legal/disclosure lines.
5. Produce original assets or capture; cut vertical-first; make channel variants; check paused frames, muted comprehension, disclosure and claims.
6. Keep the ad variant, exact reviews, source and measured performance outcomes as records (`video-studio productions variant-update` / `outcomes`); never quote ungraded platform numbers as truth or claim proof without an exact-version operator review.
7. Compile packaging with `poster_library compose` and confirm poster floors pass; attach the packaging and exact-version outcome to the production.

### Failure modes

- Generic template with no mechanism
- Copying a creator's exact script, likeness, audio or protected character
- Quote ungraded engagement numbers as benchmarks
- Missing paid/AI/affiliate disclosure
- One creative when the format is cheap to test in variants

### Where the evidence lives

- library/marketing-creative/lists/01-video-style-vocabulary.md
- library/marketing-creative/lists/05-ad-formats-and-hit-rates.md
- library/marketing-creative/lists/06-top-ads-tiktok-meta.md
- https://agent.enrichlabs.ai/ads?lv=0039bd3d-2ff4-4741-b1fb-f5ade3800b25
- https://dsrx.vercel.app/
- templates/video/marketing/ad-formats.json
- scenarios/graphics-studio/catalog/poster-archetypes.json
- templates/video/marketing/post-types.json

### Format routing

- `product-launch` — Product Launch and Demo Films (13 formats)
- `social-ads` — Social Ads and Proof (5 formats)
- `explainer` — Explainers and Education (3 formats)
- `story` — Story and Entertainment Films (9 formats)
- `game-world` — Game-World Stories (3 formats)
- `direct-response` — Direct-Response and Faceless Channels (4 formats)
- `code-drawn` — Code-Drawn Style Films (1 formats)
- `longform-education` — Long-Form Education and Documentary (10 formats)

Keep this skill thin: add formats to the registry and executable steps to `tools/media-production/`; do not paste format records here.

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

<!-- generated from templates/video/categories.json (video-marketing-ads) -->
