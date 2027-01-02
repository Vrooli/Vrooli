---
name: "video-format-ugc-native-ad"
description: "Create a phone-native UGC-style video ad with a strong 1-second hook, one real demonstration, honest synthetic disclosure and readable vertical captions."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "social-ads"]
  icon: "smartphone"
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
## Practice focus: UGC Native Ad (video-format-ugc-native-ad)

Create a phone-native UGC-style video ad with a strong 1-second hook, one real demonstration, honest synthetic disclosure and readable vertical captions. Read the source record at `templates/video/formats/ugc-native-ad.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** A viewer stops because it looks like a real person solving a real problem, not a produced commercial.

### Format contract

| Field | Value |
|---|---|
| Category | `social-ads` |
| Promise | A viewer stops because it looks like a real person solving a real problem, not a produced commercial. |
| Runtime | 10-60 (default 25) s |
| Aspect | 9:16, 4:5 |
| Channels | tiktok, reels, youtube-shorts, meta-ads |
| Evidence grade | `E1` |

### Hook and structure

Open in `1` s using **objection-or-visible-result**: Frame 0 is a face, the result or one bold line; name the problem or POV in <= 10 words by 1 s and show a matching action.

- **hook** (0-3 s): Objection, POV or visible result; text and visual point at the same thing.
- **demo** (3-16 s): Uninterrupted insert where the product or result actually changes; one idea per 2-4 s.
- **proof-hold** (16-22 s): Let the result breathe; do not cover it with text.
- **next-step** (22-25 s): One instruction or end card; optional because title copy may carry the offer.

### Craft decisions

- **Picture:** Handheld/phone-native framing, one original adult presenter locked across cuts (appearance, prop, framing, light), real product capture, natural window light, captions lower-third or centre clear of platform UI; no fake product screens or invented customer proof.
- **Type:** Burned-in captions 3-7 words, 1.5-3 s per card, white sans on soft label or 2-colour ceiling; one keyword highlight colour; keep inside central 80% width, above bottom 15%.
- **Motion:** Jump cuts on action, punch-in on the product, no decorative zooms; 4-8 changes per 10 s; keep the decisive change uninterrupted.
- **Sound:** Direct voice recording or synthetic presenter with natural pauses; room tone and one light bed optional; no clickbait sound-effect spam.

Design aesthetics to pair or vary: `surfaces-materials-finishes-felt`, `botanical`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- Audio is present on every film over 15 s; mix to the destination target (-14 LUFS online default, -1.5 dBTP ceiling) with voice separate from music/SFX stems.
- No manufactured testimonial, fake comments, impersonation or unsupported health/finance claim.
- Identify synthetic presentation and paid relationship clearly; real product proof uses real capture.

### Production loop

1. Choose one viewer, one objection and one visible result supported by evidence.
2. Write 20-25 s script with exact speech, per-beat picture and overlay cues; run prose-studio ai-ugc or hooks.
3. Lock one presenter identity and one product interval; capture real product proof.
4. Cut vertical first, check muted comprehension and paid/synthetic disclosure; export sidecars and manifest.

### Disclosure and rights

Synthetic presenter, generated voice and paid relationship must be clearly disclosed to viewers; never fabricate personal use, customer status or endorsement.

### Failure modes

- Manufactured testimonial or invented comment
- Product screen fake or proof missing
- Captions collide with platform UI
- Hype claim not in evidence

### Where the evidence lives

- library/marketing-creative/lists/05-ad-formats-and-hit-rates.md
- library/marketing-creative/lists/06-top-ads-tiktok-meta.md
- https://dsrx.vercel.app/r/ai-ugc-skill

Technology routes to consider: `hyperframes`, `audio-tools`, `ffmpeg`, `prose-studio`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/ugc-native-ad.json -->
