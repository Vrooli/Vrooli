---
name: "video-music"
description: "Choose, generate or reuse music and design sound/effects for the film's actual energy and story, with shared sound brief, genuine auditioning, licences/provenance, editable stems and measured mix."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "capability", "music", "video-production", "video-voice"]
  icon: "clapperboard"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "music-tools", "music-library", "audio-tools"]
    commands: ["music-tools styles help", "music-tools compose --help", "music-tools jobs wait --help", "music-tools takes --help", "music-tools delivery --help", "python3 tools/media-production/film.py ingest-music --help"]
  origin:
    kind: "authored"
---
## Video capability: Music and Sound Design

Choose, generate or reuse music and design sound/effects for the film's actual energy and story, with shared sound brief, genuine auditioning, licences/provenance, editable stems and measured mix.

**Concern:** generate/select music, sound design and effects — Sound carries pace, emotion and emphasis without flattening the direction or masking the spoken/proof moments; every source and edit decision is traceable and replaceable.

Record: `templates/video/capabilities/music.json`. This skill is one small capability in the video production chain. It is not a method mandate: choose the route/source that fits the destination, verify availability and qualification, and substitute another trusted route when the listed one is not the best fit. If a route recurs, add it to the record; a reusable new tool also gets an adapter record under `templates/video/adapters/`.

Capability configuration is data-driven and seeded where useful: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>` produces a production plan, and `--set music=<route>` overrides a route with a recorded choice.

**Use when:** After the approach/direction and prose/runtime are clear enough to write a sound brief. When generating fresh music, reusing an approved track, or designing SFX/ambience for cuts/actions. When a music change requires preserving picture or comparing delivered audio against a reference.

### Inputs and outputs

- **Inputs:** sound brief (pace/energy/rhythm/bass/reference/exclusions), runtime/cut map/action cues, operator listening feedback/anchors, licensing constraints/usage/budget, picture master/film folder (for assembly)
- **Outputs:** selected track(s) with source/receipt/license/provenance, audition notes and comparison evidence, stems (`mx`/`fx`) and editable mix, cue/beat map bound to exact source, measured loudness/true-peak and delivered-file review

### Choose a route

- **`music-tools-generated` — Music Tools generated takes** (`owner`: music-tools)
  - adapter `audio-tools`; skill `music-tools`; scenarios `music-tools`
  - Use when: For fresh original instrumental scores or songs when reuse is not requested and a qualified local model fits the sound brief.
  - Strengths: Durable styles → compile → compose batch → jobs → takes → reserve/delivery flow; Model registry/style compile and generation receipts; local qualified models including Stable Audio 3 and song variants; Can queue multiple seeds/takes for audition and retain provenance
  - Limits: Model capabilities/licensing differ (lyrics support, permissive vs restricted, BPM/key control); inspect models/styles first; Authored BPM/key intent is not a measured musical outcome; no lyrics unless model supports them; Do not install models/start/stop shared services or enter paid routes without authority; audition actual audio
  - Commands/examples: `music-tools models list --json` | `music-tools styles list --json` | `music-tools styles compile --help` | `music-tools compose --style <style> --takes <n> --seed <seed>` | `music-tools jobs wait <job-id>` | `music-tools takes list --job <job-id>` | `music-tools takes receipt <take-id> --out <receipt.json>` | `music-tools takes audio <take-id> --out <source.wav>` | `music-tools delivery arrange --help`
  - Read/source: `scenarios/music-tools/skills/music-tools/SKILL.md`, `scenarios/prompt-manager/store/skills/packs/core/music-generation/SKILL.md`

- **`music-library-reuse` — Music Library approved track reuse** (`owner`: music-library)
  - scenarios `music-library`
  - Use when: When an existing approved exact-hash track fits the brief and reuse is allowed.
  - Strengths: Listener-approved/library metadata, tags, exact hashes and accepted-use history; Reserve/draft/accept lifecycle and project/revision association
  - Limits: Exact-hash reservation/approval comes from the owner CLI; a private render/lint never proves acceptance; Refresh catalog before reserve/accept; a trimmed/loop/remaster is a derived hash needing its own provenance; Approved prior feedback is an anchor, not a guarantee for a changed direction
  - Commands/examples: `music-library catalog list --tag <tag> --approval liked --unused true`
  - Read/source: `scenarios/music-library`, `tools/media-production/launch/music_bank.py`, `tools/media-production/launch/music_bank_lifecycle.py`

- **`audio-tools-processing` — Audio Tools processing and effects** (`owner`: audio-tools)
  - adapter `audio-tools`; skill `audio-tools`; scenarios `audio-tools`
  - Use when: For transcoding, trim/merge/split/fade/volume/normalize, audio metadata and bounded sound processing.
  - Strengths: Deterministic audio operations over local files; Shared file processing/CLI receipts
  - Limits: Not a composer; original oscillator/noise music is not a substitute for a requested produced soundtrack; Measure the actual output; avoid double normalization/guessing targets
  - Commands/examples: `audio-tools audio --help` | `audio-tools audio normalize --help`

- **`scene-audio-stems` — Scene audio recipe and stem assembly** (`owner`: tools/media-production)
  - Use when: For mixing aligned narration, music, game/effects/ambience into editable stems/master and swappable film audio.
  - Strengths: Recipe-driven scene audio with required stems and target loudness; `scene_audio.py` renders PCM stems + master; `film.py` swaps stems/music with picture stream copy keeps hashes; Ambience/small SFX presets and sample-exact arrange via music-tools delivery
  - Limits: Requires declared recipe/inputs and correct roles/durations; Small authored SFX are separate from 'produced soundtrack'; stems sum/measured two-pass loudnorm depends on inputs; Audio glue cannot fix a bad performance or mismatched cue
  - Commands/examples: `python3 tools/media-production/scene_audio.py --help` | `python3 tools/media-production/film.py ingest-music --help` | `python3 tools/media-production/film.py swap-stem --help`
  - Read/source: `tools/media-production/scene_audio.py`, `templates/video/craft/audio/mix.json`, `templates/video/craft/audio/targets.json`

- **`licensed-existing` — Licensed existing or silent timing rough** (`owner`: operator-retained/external licensed source)
  - Use when: When an operator-preferred licensed track exists or when timing cannot wait for a generated score.
  - Strengths: Fast if rights/usage and fit are already clear; Can be an explicit anchor/fallback or temporary timing rough
  - Limits: Needs license/rights receipt and exact source hash; provenance doesn't prove musical fit or unrelated stock rights; A silent timing rough must be disclosed and cannot masquerade as a finished score
  - Read/source: `docs/concepts/AUTHORIZATION.md`

**Selection:** mode `all`; these routes are complementary tools/sources, not a single mandatory choice. Pick the ones the shot/brief needs (and substitute any qualified route).

### Working methods (strong defaults, not laws)

- **Write the sound brief before choosing:** Before selecting a generator/track, record required pace/energy, rhythm/bass character, reference excerpt with source hash/times, opening/build allowance and exclusions. Preserve the operator's actual listening feedback and prior anchors; do not carry an older genre forward after direction changes. Variety may come from timbre/rhythm/phrase/arrangement/take, not a genre swap that weakens the requested energy.
- **Reuse vs fresh scores:** Reuse provenance-complete approved audio when the brief allows; fresh-score requests require distinct original captions/styles per product and fresh candidates. Two seeds of the same preset are alternatives, not distinct product directions. Start with two takes for a teaser or three for flagship and expand only when audition findings justify cost. Retain every candidate and record chosen/rejected reason.
- **Audition excerpts and judge fit:** Compare short level-matched excerpts—including the operator-preferred anchor—before committing the full cut. Check whether the opening reaches the useful rhythmic phrase promptly and matches intended energy. Keep authored BPM, measured pulse/onsets and perceived energy distinct observations; a high authored BPM may still feel sparse. If hearing is unavailable, keep the choice provisional and do not claim it beat the reference.
- **Edit to music without serving a beat grid:** Name the few accents that align to visible actions; do not sonify every tween. Readability outranks beat grid. Use silence to direct attention. Bind an exact cue/beat map from the retained track or editor-reviewed map; never claim a detected beat is musically correct. Compare picture-only, sound-only and joined film.
- **Stems, mix, and measured delivery:** Keep `mx` and `fx` separate from `dia`. Use the craft mix/target data for ducking, limiter, loudness/true-peak; correct with one static gain plus limiter and measure the delivered file. Keep source bytes untouched (ingest-music), archive swaps, and verify the exported join and loudness rather than trusting a normalize step.
- **Provenance, licensing, and owner lifecycle:** Record exact source/receipt SHA-256, generation style/caption/model/variant/seed/params, rights/terms, duration/format measurements and uses. Reserve/commit through Music Library's owner commands for approved tracks; never infer acceptance from a render or lint. Never install models, stop services or enter paid routes from a film skill; route persistent needs to the owner.

### Quality signals

- Sound brief exists with energy/pace/reference/exclusions and is reflected in the chosen track.
- Selection evidence includes level-matched audition notes, source/receipt/license and chosen/rejected reasons.
- Delivered mix passes craft loudness/true-peak target and has separate editable stems.
- Cue/beat accents align to visible proof/actions without masking speech or readability.
- No unsupported lyric assumption, unauditioned first job, or unlicensed/external content without rights/authority.

### Failure modes

- Generic corporate/uplifting bed unrelated to the film's direction.
- Switching genre/personality to create variety, weakening the requested energy.
- Choosing the first successful generation without auditioning.
- Looping a short source by default or claiming authored BPM as measured tempo.
- Requesting lyrics from a model that cannot produce intelligible vocals.
- Music louder than speech/designed cues or masking proof.
- Using an internal/unresolved asset as if it were rights-cleared.
- Ignoring operator listening feedback or pretending unavailable hearing is a review.

### Extend this capability

Add or edit a route/capability JSON record under templates/video/capabilities/, keep the source and limits honest, then run `python3 tools/media-production/video_registry.py validate` and `python3 tools/media-production/video_registry.py sync-skills`. A new tool also needs an adapter record under templates/video/adapters/ when it is a reusable technology.

- Data paths: `templates/video/capabilities/music.json`
- Validate: `python3 tools/media-production/video_registry.py validate && python3 tools/media-production/video_registry.py sync-skills`

### Related skills

`video-production`, `video-voice`, `video-edit`, `video-review`, `music-generation`, `audio-tools`, `music-tools`

### Sources

- docs/research/video/external-skills-2026-12-16.md
- scenarios/prompt-manager/store/skills/packs/core/music-generation/SKILL.md
- scenarios/music-tools/skills/music-tools/SKILL.md
- tools/media-production/scene_audio.py
- templates/video/craft/audio/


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

<!-- generated from templates/video/capabilities/music.json -->
