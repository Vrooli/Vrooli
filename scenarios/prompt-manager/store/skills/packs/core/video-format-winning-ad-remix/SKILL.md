---
name: "video-format-winning-ad-remix"
description: "Audit a reference ad's mechanism inside a data-driven ad format, then produce an original, rights-clean remix for our product and objective."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "social-ads"]
  icon: "sparkles"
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
## Practice focus: Winning Ad Remix (video-format-winning-ad-remix)

Audit a reference ad's mechanism inside a data-driven ad format, then produce an original, rights-clean remix for our product and objective. Read the source record at `templates/video/formats/winning-ad-remix.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A platform-native ad built on a proven format and offer structure, not a generic template.

### Format contract

| Field | Value |
|---|---|
| Category | `social-ads` |
| Promise | A platform-native ad built on a proven format and offer structure, not a generic template. |
| Runtime | 8-45 (default 20) s |
| Aspect | 9:16, 4:5, 1:1 |
| Channels | meta-ads, tiktok, reels, youtube-shorts |
| Evidence grade | `E1` |

### Hook and structure

Open in `1` s using **borrowed-format-or-offer-first**: Use the format's native stopping device: POV caption, reply-to-comment card, warning line, confession/list promise, before/after split, header band or offer-first.

- **format-hook** (0-3 s): Reproduce the mechanism only: text device, framing and opening action; change the brand surface.
- **mechanism** (3-12 s): The ad's persuasion mechanism (demo, comparison, problem-agitation, testimonial) with our evidence.
- **proof-or-offer** (12-18 s): One concrete proof, price, or outcome allowed by approved claims.
- **cta** (18-20 s): One verb or one button-shaped end card; 1-2 s hold.

### Craft decisions

- **Picture:** Match the format's native editing grammar (creator-to-camera, hands-only demo, unboxing reaction, whiteboard numbers, screen+presenter, game three-shapes, short drama cliffhanger) while replacing all people, footage, logos and scripts with original or rights-cleared assets.
- **Type:** Use the observed caption family as a preset: labelled box, colour pill, keyword highlight, word-by-word caps or fixed label; keep within the central safe area; one typography voice per ad.
- **Motion:** Follow observed cut cadence for the chosen format; every beat answers 'what changed'; no default all-layer fade.
- **Sound:** Voice-first when the format has a spoken hook; trend sound only if rights-cleared; keep mix per destination; record source/licence of every borrowed element.

Design aesthetics to pair or vary: `reference-seeds-y2k-sony-ads`, `botanical`, `surfaces-materials-finishes-thermal-gradient`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- Audio is present on every film over 15 s; mix to the destination target (-14 LUFS online default, -1.5 dBTP ceiling) with voice separate from music/SFX stems.
- Record a style card (format, aesthetic ids, typography, motion, palette, seed), exact source/prompt/provenance, and export hashes.
- Never copy a creator's exact script, audio, likeness or protected characters; lift the mechanism and change the surface.
- Quote ad performance only with its platform, date, objective and grade; ranks are not conversion rates.

### Production loop

1. State objective, funnel stage, audience, channel, offer and permitted claims.
2. Select an ad format and hook form from the registry; record the observed reference mechanism and what is different.
3. Write 3 hook variants using one mechanism each; pick with a measurable test.
4. Produce original assets, assemble, check captions/disclosure/safe zones and export channel variants.

### Disclosure and rights

Disclose AI generation and paid relationships; mark legal lines inside frame when regulated claims appear.

### Failure modes

- Copying a winner's surface or exact script
- Quoting an ungraded performance number
- Generic template with no mechanism
- Missing legal/disclosure line in regulated categories

### Where the evidence lives

- library/marketing-creative/lists/05-ad-formats-and-hit-rates.md
- library/marketing-creative/lists/06-top-ads-tiktok-meta.md
- https://agent.enrichlabs.ai/ads?lv=0039bd3d-2ff4-4741-b1fb-f5ade3800b25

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

<!-- generated from templates/video/formats/winning-ad-remix.json -->
