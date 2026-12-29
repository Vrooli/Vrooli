---
name: "video-sourcing"
description: "Find, capture and clear the clips, stills, archive footage, screenshots and evidence a film needs, with provenance, licence notes and a rights decision for every asset, before it reaches the timeline."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "capability", "sourcing", "video-research", "video-broll"]
  icon: "clapperboard"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "search-hub", "asset-studio"]
    commands: ["search-hub query", "video-studio register-location", "python3 tools/media-production/video_capabilities.py plan"]
  origin:
    kind: "authored"
---
## Video capability: Source, Archive and Rights Sourcing

Find, capture and clear the clips, stills, archive footage, screenshots and evidence a film needs, with provenance, licence notes and a rights decision for every asset, before it reaches the timeline.

**Concern:** find and clear the source material — A documentary, commentary or evidence-led film can reuse real material safely and traceably instead of inventing visuals, and rights are decided before editing rather than after publishing.

Record: `templates/video/capabilities/sourcing.json`. This skill is one small capability in the video production chain. It is not a method mandate: choose the route/source that fits the destination, verify availability and qualification, and substitute another trusted route when the listed one is not the best fit. If a route recurs, add it to the record; a reusable new tool also gets an adapter record under `templates/video/adapters/`.

Capability configuration is data-driven and seeded where useful: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>` produces a production plan, and `--set sourcing=<route>` overrides a route with a recorded choice.

**Use when:** When the film depends on footage or stills we did not shoot: archive, news, social clips, screenshots or public-domain material. When a claim needs a captured artefact, such as a post, a message, a document or a dataset snapshot. Before editing, so the timeline only ever contains cleared assets. When a previous film's sourcing was ad hoc and could not be reused for the next one.

### Inputs and outputs

- **Inputs:** claim/topic list, evidence plan (the artefact that proves each claim), rights policy for the destination
- **Outputs:** sourced asset set with provenance, rights/licence decision per asset, gap list of material that could not be sourced

### Choose a route

- **`public-domain-archives` — Public-domain and open archives** (`owner`: research + Asset Studio)
  - Use when: First route for historical, space, science and nature material (government and agency archives, Internet Archive, Wikimedia, NASA/ESA/EONET).
  - Strengths: Clear reuse rights; Deep catalogue; Citable provenance
  - Limits: Quality and format vary; check resolution before planning a shot; Some 'public domain' items carry attribution or third-party rights inside them; Agency terms change; capture the terms text with the asset
  - Commands/examples: `search-hub query "<topic> public domain archive"` | `video-studio register-location <version> --uri file://<path> --rights public-domain`
  - Read/source: `templates/video/channels/everyday-astronaut.json`

- **`licensed-stock` — Licensed stock libraries** (`owner`: operator-owned accounts)
  - Use when: When a clean, modern, high-resolution shot is required and open archives cannot provide it.
  - Strengths: Predictable licence and quality; Model or property releases are often included
  - Limits: Requires an account and licence; may cost money; Licence terms (territory, duration, advertising use) must be recorded; Never assume a preview is licensed

- **`yt-dlp-clip` — Fair-use clip capture (yt-dlp + FFmpeg)** (`owner`: clip-harvest adapter)
  - adapter `clip-harvest`
  - Use when: For commentary, critique, reaction, news and essay films that reference third-party footage.
  - Strengths: Captures the exact referenced moment with a timestamp; Works for public streams, videos and posts; Local and scriptable
  - Limits: 'Downloadable' is not 'cleared'; capture the licence and transform minimally; Keep clips short and add commentary or analysis; The operator confirms rights before public release; never re-upload the whole source
  - Commands/examples: `yt-dlp --download-sections "*00:01:00-00:01:20" -f 'bv*+ba' -o clip.%(ext)s <url>` | `ffmpeg -i clip.mp4 -ss 0 -to 20 -c copy cut.mp4`
  - Read/source: `templates/video/adapters/clip-harvest.json`

- **`social-evidence-capture` — Social-post and screenshot evidence** (`owner`: device-studio + clip-harvest)
  - scenarios `device-studio`
  - Use when: When the film's premise is a specific post, message or announcement, such as a claim made on a social platform.
  - Strengths: Captures the primary artefact and its context; A timestamped screenshot is strong evidence
  - Limits: Posts can be deleted; capture now; Embedding can require the platform's rules; prefer an attributed screenshot; Blur private data and any unnecessary likeness
  - Commands/examples: `video-studio register-location <version> --uri file://<screenshot> --rights reference`

- **`owned-and-generated` — Owned capture and generated media** (`owner`: capture / image-tools / asset-3d / broll capability)
  - scenarios `device-studio`, `graphics-studio`, `image-tools`
  - Use when: Whenever we can shoot, screen-record or generate the shot ourselves; prefer this over a third-party clip when the point can be made directly.
  - Strengths: No third-party rights issue; Full control of resolution and content
  - Limits: May cost more time than a clip; Generated media must be disclosed and never presented as real footage

**Selection:** mode `all`; these routes are complementary tools/sources, not a single mandatory choice. Pick the ones the shot/brief needs (and substitute any qualified route).

### Working methods (strong defaults, not laws)

- **Evidence before visuals:** For each claim, decide the artefact that proves it before choosing any shot. Source the artefact or record the gap; never paper over a missing source with unrelated stock b-roll.
- **A rights decision per asset:** Every sourced asset carries a licence/rights note and a reuse decision (public-domain, licensed, fair-use-with-commentary, reference-only, owned) at register time. Unknown rights means reference-only and cannot ship.
- **Minimal, transformative clips:** Use the shortest span that makes the point, add our own commentary, analysis or critique, and keep the source identifiable. Never re-upload a whole third-party work.
- **Provenance or it did not happen:** Record the source URL or id, capture time, licence text location and a hash. If the source changes or disappears, the provenance is the only truth left.

### Quality signals

- Every on-screen third-party asset has a licence/rights note and a reuse decision.
- Factual claims trace to a captured artefact or a cited source, or are marked as gaps.
- Public-domain and agency items carry their attribution requirements.
- Clips are the shortest span that makes the point and include our commentary.

### Failure modes

- Treating 'downloadable' or 'public on the web' as 'cleared to reuse'.
- Re-uploading a whole source video or a creator's protected work.
- Letting stock b-roll stand in for missing evidence.
- Recording no licence or capture time and losing the ability to defend the use.
- Publishing a screenshot with private data or an unnecessary likeness.

### Extend this capability

Add a route when a new source type recurs (a specific archive, a licence portal, a capture tool). Keep the rights rule and provenance fields honest, then run `python3 tools/media-production/video_registry.py validate` and `sync-skills`. A reusable tool also needs an adapter record.

- Data paths: `templates/video/capabilities/sourcing.json`
- Validate: `python3 tools/media-production/video_registry.py validate && python3 tools/media-production/video_registry.py sync-skills`

### Related skills

`video-research`, `video-broll`, `video-capture`, `video-review`, `video-delivery`

### Sources

- templates/video/adapters/clip-harvest.json
- templates/video/channels/everyday-astronaut.json
- templates/video/capabilities/research.json
- docs/research/video/corpora/video-production-craft/lists/18-render-tooling.md


### Guidance postures (skills are launchpads, not ceilings)

The production should record one posture (`strict`, `adaptive`, default, or `open`) and its guidance block. Hard invariants apply in every posture:
- Every input (footage, music, voice, imagery, fonts) has recorded rights and provenance; never use unlicensed third-party material.
- Every delivered version is an exact immutable file with hash and receipts; operator ratings bind to that version only.
- Technical floors (format, loudness, safe zones, typography, captions, export) remain blocking in every posture.
- Claims must be supported by the brief or supplied evidence; AI-generated material is disclosed as the destination requires.
- No demo, sample, draft, mock, status or placeholder labels appear in audience-facing frames; provenance stays in the manifest.
- Operator review authority and publish decisions are never replaced by agent or self scores.

- **strict** — Strict recipe: Follow the selected skills, format, approach and tool recipes closely, working around friction without changing the route.
- **adaptive** — Adaptive: Use the skills, style card and defaults as the starting route, then adapt or replace a step when evidence shows something materially better.
- **open** — Open / surpass: Treat skills, formats and style cards as reference material and a launchpad; compose the strongest result you can and record the departures and craft decisions.

What this skill owns:
- The destination, audience promise, hard invariants, failure modes and evidence pointers.
- A strong starting route with honest limits and extension instructions, not a closed checklist.
What the agent/production owns:
- The concrete directing choices for this brief: structure, visual grammar, references, cuts, sound and rhythm.
- Replacing or extending a route when evidence shows a materially better path, and recording every departure and stronger alternative.

Record every departure from selected guidance in `guidance.deviations` (`note`, `why`, `owner`) with the stronger alternative and why. `video_capabilities.py plan` and `video-studio quality prompt` resolve the same posture directive.

<!-- generated from templates/video/capabilities/sourcing.json -->
