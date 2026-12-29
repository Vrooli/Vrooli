---
name: "video-format-faceless-promo"
description: "Build a faceless YouTube/TikTok promo or affiliate short for a niche: useful payoff, consistent channel kit, honest offer bridge and discovery-to-product loop."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "direct-response"]
  icon: "megaphone"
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
## Practice focus: Faceless Channel Promo / Affiliate Short (video-format-faceless-promo)

Build a faceless YouTube/TikTok promo or affiliate short for a niche: useful payoff, consistent channel kit, honest offer bridge and discovery-to-product loop. Read the source record at `templates/video/formats/faceless-promo.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A viewer in a niche gets one useful outcome and a next action that matches the content.

### Format contract

| Field | Value |
|---|---|
| Category | `direct-response` |
| Promise | A viewer in a niche gets one useful outcome and a next action that matches the content. |
| Runtime | 15-60 (default 30) s |
| Aspect | 9:16, 16:9 |
| Channels | youtube-shorts, tiktok, reels, youtube |
| Evidence grade | `A` |

### Hook and structure

Open in `2` s using **niche-pain-or-result**: Open with one specific pain/result for a named niche; no generic motivation or channel branding.

- **hook** (0-3 s): Name the audience and benefit/conflict in <= 12 words; visual proves it.
- **useful-payoff** (3-18 s): Teach one usable step/check/example; no withheld tease.
- **bridge** (18-25 s): Explain the gap the offer/product closes; optional tool or template demo.
- **next-step** (25-30 s): One destination/action; disclose affiliate/sponsor and AI where required.

### Craft decisions

- **Picture:** Faceless: screens, documents, diagrams, hands or generated/captured b-roll; one consistent palette/type system per channel; screen inserts large enough to read; no stock-photo collage; keep a series visual signature.
- **Type:** One strong headline per beat; captions 4-8 words; numbers/metrics large; channel-consistent font and accent; safe zones checked; avoid text over busy footage.
- **Motion:** Brisk but readable; a visible change every 2-4 s; motion comes from screen action, highlight reveals or diagram build; repeated visual signature for series.
- **Sound:** Consistent narrator or synthetic voice per channel; light bed; no stolen audio; one clear sound cue for the payoff; 2.5-3.2 words/s depending lane.

Design aesthetics to pair or vary: `japanese-swiss`, `reference-seeds-y2k-sony-ads`, `surfaces-materials-finishes-thermal-gradient`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- Audio is present on every film over 15 s; mix to the destination target (-14 LUFS online default, -1.5 dBTP ceiling) with voice separate from music/SFX stems.
- Record a style card (format, aesthetic ids, typography, motion, palette, seed), exact source/prompt/provenance, and export hashes.
- Every offer claim and affiliate relationship is accurate and disclosed; no fabricated income or results.
- One useful payoff is delivered inside the film; it is not a pure teaser.

### Production loop

1. Pick one niche, audience need, offer and one measurable next action.
2. Choose a repeatable channel kit (format, voice, palette, type, intro/outro signature).
3. Script one useful payoff + bridge; verify offer claims, disclosure and destination link.
4. Produce asset-light visuals (screens/diagrams/hands), cut vertical-first, check muted comprehension and export variants.

### Disclosure and rights

Disclose affiliate/paid relationships, synthetic voice/imagery and any AI-generated content per platform rules; never fabricate results or endorsements.

### Failure modes

- Generic hype with no niche
- Withheld payoff / clickbait mismatch
- Fake income or result
- No disclosure of affiliate/AI

### Where the evidence lives

- https://x.com/tryahdd/status/2130053187436519435
- library/video-story-and-formats/lists/02-viral-formats-by-lane.md
- library/marketing-creative/lists/05-ad-formats-and-hit-rates.md

Technology routes to consider: `prose-studio`, `hyperframes`, `image-tools`, `audio-tools`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/faceless-promo.json -->
