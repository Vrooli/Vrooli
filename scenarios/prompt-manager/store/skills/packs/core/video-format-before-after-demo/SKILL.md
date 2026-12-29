---
name: "video-format-before-after-demo"
description: "Create a before/after comparison ad or proof clip with matched conditions, a single legible transformation and honest visual evidence."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "format", "social-ads"]
  icon: "split"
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
## Practice focus: Before / After Transformation (video-format-before-after-demo)

Create a before/after comparison ad or proof clip with matched conditions, a single legible transformation and honest visual evidence. Read the source record at `templates/video/formats/before-after-demo.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer immediately sees the change and can point to the evidence.

### Format contract

| Field | Value |
|---|---|
| Category | `social-ads` |
| Promise | The viewer immediately sees the change and can point to the evidence. |
| Runtime | 8-45 (default 15) s |
| Aspect | 1:1, 4:5, 9:16, 16:9 |
| Channels | meta-ads, tiktok, landing-page, x |
| Evidence grade | `E1` |

### Hook and structure

Open in `1` s using **visible-before-after**: Show both states or the result in frame 0 with one short label (WITHOUT/WITH, BEFORE/AFTER, NOOB/PRO).

- **contrast** (0-3 s): Both states visible; one label names the difference.
- **transformation** (3-9 s): The change happens once, clearly, with matched framing or one morph.
- **proof** (9-13 s): Hold on the result and the one measurable or observable difference.
- **cta** (13-15 s): One action, link or offer; no list of features.

### Craft decisions

- **Picture:** Matched camera/framing/light for both states; same object under comparable conditions; split screen or single morph; no chart for a comparison the eye can judge.
- **Type:** Two short labels maximum; 1-3 words each; high contrast against both halves; optional metric numeral at 2-3x label size.
- **Motion:** One decisive transform; circular wipe, cross-warp morph or beat-freeze cut; do not add both a split and a morph.
- **Sound:** Let the transformation land on a beat or designed silence; optional short voice; avoid noisy transitions.

Design aesthetics to pair or vary: `botanical`, `surfaces-materials-finishes-thermal-gradient`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- First frame is never black or a bare logo; show a face, the result, or one legible claim by 1.0 s.
- One idea per beat; every claim is traceable to supplied evidence or marked as a hypothesis.
- Text set for phone width: headline <= 6 words, body labels >= 2.6% of the short side, safe inside platform masks.
- Use at least three distinct entry/motion devices over a 30 s film; never animate every layer with the same fade.
- Vary caption/overlay family by section (hook lockup, calm explanation, proof callout); keep words translatable as sidecar data.
- Never bake demo, sample, draft, mock, status or production labels into an audience frame; keep provenance in the manifest.
- Both states are captured under comparable conditions and the result is real, not an illustration.
- No ungraded percentage or claim that the footage does not demonstrate.

### Production loop

1. Capture true before and after under matched framing, light and processing conditions.
2. Choose split or single morph; add only two labels and one criterion.
3. Check the change is understandable muted at phone width and the metric is supported.

### Disclosure and rights

Label simulated or generated demonstrations; never present a synthetic result as customer evidence.

### Failure modes

- Mismatched conditions
- Too many labels
- Chart for a visible comparison
- Fake or simulated result presented as capture

### Where the evidence lives

- library/marketing-creative/lists/01-video-style-vocabulary.md#before-after
- library/marketing-creative/lists/06-top-ads-tiktok-meta.md

Technology routes to consider: `hyperframes`, `browser-automation-studio`, `image-tools`, `ffmpeg`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/before-after-demo.json -->
