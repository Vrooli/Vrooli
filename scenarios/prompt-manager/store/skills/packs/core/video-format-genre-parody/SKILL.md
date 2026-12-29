---
name: "video-format-genre-parody"
description: "The viewer recognizes the genre immediately and enjoys the product-sized twist."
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
## Practice focus: Genre Parody (video-format-genre-parody)

The viewer recognizes the genre immediately and enjoys the product-sized twist. Read the source record at `templates/video/formats/genre-parody.json` before producing; this skill carries judgment and points at that data. Add or change formats in `templates/video/formats/` and regenerate with `python3 tools/media-production/video_registry.py sync-skills`.

**Use when:** The viewer recognizes the genre immediately and enjoys the product-sized twist.

### Format contract

| Field | Value |
|---|---|
| Category | `story` |
| Promise | The viewer recognizes the genre immediately and enjoys the product-sized twist. |
| Runtime | 15-60 (default 35) s |
| Aspect | 16:9, 9:16, 1:1 |
| Channels | landing-page, youtube, x, linkedin |
| Evidence grade | `E1` |

### Hook and structure

Open in `2` s using **genre-premise-in-two-shots**: Signal the borrowed genre in the first two shots and land its first beat before explaining the product.

- **premise** (0-8 s): Two visual genre signals and one line establish the parody premise.
- **escalation** (8-25 s): The genre story escalates with 2-4 beats; product enters as prop or twist.
- **payoff** (25-32 s): The genre payoff lands together with the product's honest utility.
- **close** (32-35 s): Genre-styled name card and one destination.

### Craft decisions

- **Picture:** Commit to the genre's grammar (trailer cards, infomercial lower-thirds, game HUD, late-night set); product is real inside the genre world; do not mix unrelated parody genres.
- **Type:** Genre-appropriate display face; title/intertitle cards 4-8% frame height, 1-5 words; obey the genre's own typography rules.
- **Motion:** Use the genre's editing grammar (trailer hit cuts, infomercial wipes, HUD state changes); each parody beat must land clearly.
- **Sound:** Genre-appropriate music, stingers and Foley; voice may be in-character; do not reuse copyrighted franchise themes without clearance.

Design aesthetics to pair or vary: `futurisms-80s-synthwave-vhs`, `reference-seeds-vhs-tape-covers`, `american-dynamism`. Pair with `video-production` for the shared production loop and `creative-pairs` when testing two finished alternatives.

### Quality gates

- The audience must recognize the genre in the first 2 seconds.
- The product twist must be honest; no fake results hidden by the joke.
- Do not copy protected characters, franchise marks, music or exact scenes.
- Commit to one genre grammar; reject mixing three parodies.
- Cards are <=5 words and readable at phone width.
- Land the product payoff, not only a parody sketch.

### Production loop

1. Choose a genre the audience knows and confirm clearance for its tropes/assets.
2. Write the genre beats and the honest product twist before designing titles.
3. Stage or capture the product as a real prop inside the genre world.
4. Edit with genre grammar, music and acted voice; review the twist muted.
5. Export with rights, disclosure and a truthful claims record.

### Disclosure and rights

If any footage, voice or imagery is AI-generated, disclose at birth and apply the destination platform label.

### Failure modes

- Genre signal arrives after 5 seconds
- Copying exact franchise scenes or music
- Joke buries an unsupported claim
- Mixing genres with no payoff

### Where the evidence lives

- docs/research/video/corpora/marketing-creative/lists/01-video-style-vocabulary.md#genre-parody

Technology routes to consider: `remotion`, `hyperframes`, `ffmpeg`, `audio-tools`, `image-tools`, `browser-automation-studio`. Keep the format-specific skill thin: put reusable execution steps in tools or programs, and add a new format record plus skill when the format repeats rather than expanding this file.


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

<!-- generated from templates/video/formats/genre-parody.json -->
