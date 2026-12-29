---
name: "video-voice"
description: "Create or select the film's spoken voice, keep it aligned to the approved words and picture, and carry word-level timing into captions, reveals and the editable mix; narration is a deliberate choice, not a default."
license: "CC-BY-4.0"
metadata:
  kind: "skill"
  schemaVersion: 1
  modes: ["practice"]
  tags: ["video", "capability", "voice", "video-production", "video-prose"]
  icon: "clapperboard"
  status: "active"
  revision: 1
  createdAt: "2026-12-16T00:00:00Z"
  updatedAt: "2026-12-16T00:00:00Z"
  requires:
    scenarios: ["prompt-manager", "audio-tools", "prose-studio"]
    commands: ["audio-tools tts --help", "audio-tools audio --help", "python3 tools/media-production/narration.py --help", "python3 tools/media-production/film.py swap-voice-line --help"]
  origin:
    kind: "authored"
---
## Video capability: Voice, Narration and Timing

Create or select the film's spoken voice, keep it aligned to the approved words and picture, and carry word-level timing into captions, reveals and the editable mix; narration is a deliberate choice, not a default.

**Concern:** generate and align voices and narration — If a voice serves the film, it is intelligible, directed, truthful, word-synced to what the viewer sees and editable without touching picture.

Record: `templates/video/capabilities/voice.json`. This skill is one small capability in the video production chain. It is not a method mandate: choose the route/source that fits the destination, verify availability and qualification, and substitute another trusted route when the listed one is not the best fit. If a route recurs, add it to the record; a reusable new tool also gets an adapter record under `templates/video/adapters/`.

Capability configuration is data-driven and seeded where useful: `python3 tools/media-production/video_capabilities.py plan --brief <brief.json> --seed <seed>` produces a production plan, and `--set voice=<route>` overrides a route with a recorded choice.

**Use when:** When the approach/format/brief calls for narration, presenter voice or spoken proof. When selecting a synthetic/local voice or recording a real speaker. When driving shot reveals/actions/captions from word timings or replacing a voice line without re-encoding picture.

### Inputs and outputs

- **Inputs:** approved script/voice lines, voice direction/performance brief, narration-on/off decision and runtime, reference/listening anchors or consent, timeline/shot/proof plan
- **Outputs:** auditioned/selected voice takes with receipts, word-level alignment and caption/action timings, editable dia stem (and music/effects separation), mix with ducking/loudness check, disclosure and provenance

### Choose a route

- **`audio-tools-tts` — Audio Tools speech synthesis** (`owner`: audio-tools)
  - adapter `audio-tools`; skill `audio-tools`; scenarios `audio-tools`
  - Use when: When synthetic narration/presenter voice is appropriate and a governed local/BYOK route is qualified.
  - Strengths: TTS synthesize/stream, canonical voices and format capability matrix; Provider routing/settings, usage, model registry and deterministic defaults; Reproducible runs/receipts alongside STT/audio processing
  - Limits: Provider availability is not quality or qualification; audition actual audio; Do not silently enter a billable/BYOK route or transmit external generated inserts without authorization; Model/voice/format/settings/provenance must be retained; check accent/pronunciation/pace
  - Commands/examples: `audio-tools tts voices --json` | `audio-tools tts formats --json` | `audio-tools tts synthesize --help` | `audio-tools model --help`

- **`recorded-human` — Human presenter or recorded narration** (`owner`: operator/recording production)
  - Use when: When authenticity, performance, consent or a real founder/speaker is part of the promise.
  - Strengths: Natural performance and room tone; Can support founder/manifesto approaches with real presence
  - Limits: Requires a real consented speaker; never invent a customer/founder testimonial; Retain clean takes, room tone, consent/usage and disclosure; external egress/synthetic editing needs authorization
  - Read/source: `scenarios/device-control`

- **`narration-alignment` — Narration alignment and scene audio package** (`owner`: tools/media-production)
  - scenarios `prompt-manager`
  - Use when: After voice lines/takes exist, to align selected lines to script/timeline, derive caption/action cues and assemble an editable mix.
  - Strengths: `narration.py` aligns Audio Tools audition lines/word timings into a production timeline with glossary/external-line handling; `scene_audio.py` renders separate music/game/effects/ambience stems plus master; `film.py` keeps dia/mx/fx swappable with picture copy
  - Limits: Alignment depends on ASR/transcript evidence; verify low-confidence/pronunciation mismatches against actual audio; It does not judge delivery quality or prove listener comprehension
  - Commands/examples: `python3 tools/media-production/narration.py --help` | `python3 tools/media-production/scene_audio.py --help` | `python3 tools/media-production/film.py swap-voice-line --help`
  - Read/source: `tools/media-production/narration.py`, `tools/media-production/scene_audio.py`, `templates/video/craft/audio/voice.json`, `templates/video/craft/audio/mix.json`

- **`prose-voice-lines` — Voice-script writing and direction** (`owner`: prose-studio)
  - skill `prose-studio`; scenarios `prose-studio`
  - Use when: Before synthesis/recording, when lines need to be written for the ear and the delivery direction stated.
  - Strengths: Governed prose writing/revision runs and situations; Can give reader/decision/proof/constraints for spoken lines
  - Limits: Scripts still need claim/time/readability checks and cold listening; Do not read visible UI text verbatim
  - Commands/examples: `prose-studio write situations list --json`

**Selection:** mode `all`; these routes are complementary tools/sources, not a single mandatory choice. Pick the ones the shot/brief needs (and substitute any qualified route).

### Working methods (strong defaults, not laws)

- **Choose narration deliberately:** Decide whether a voice serves this approach/format and audience. Music-led, kinetic-type, sizzle and many product-proof films may need no voice at all; a narrated task/demo or founder film needs one. Never add default voiceover to check a box.
- **Write for the ear and direct performance:** Use short spoken clauses, concrete verbs and natural pauses. Do not read on-screen text word for word; say what the picture does not. Before committing, audition/compare level-matched excerpts with the approved reference and record pace, pronunciation, emotion, accent and fit. Keep exact model/voice/settings/take and listening notes; do not choose the first successful job.
- **Render voice first; let word timings drive picture:** Generate/record and select narration before locking reveals, actions and sound. Align word timings to the script (`narration.py`) and drive reveals/captions/accents from actual timings. Leave silence around the decisive proof; let the proof settle. Verify captions/timing against the delivered audio, not just the script text.
- **Mix for intelligibility with swappable stems:** Keep dialogue (`dia`), music (`mx`) and effects (`fx`) separate. Duck music under speech, leave gaps around proof, and correct loudness/true peak by one static gain plus limiter using the craft audio targets. Swap a voice line/music through `film.py` so picture is copied; verify untouched stems retain hashes and the delivered mix re-measures. Do not let music mask dialogue.
- **Disclose synthetic vs real voice:** A synthetic presenter is not a real founder, customer or testimonial. Record whether voice is human or generated, consent/rights, provider/model/price/terms/retention for external inserts, and apply destination disclosure. Do not fabricate a customer quote or impersonate a real person.
- **Critique by listening to the shipped file:** Review the exact delivered audio (or state honestly that it could not be auditioned). Check intelligibility, pronunciation, breathing/pauses, sync to action, ducking, music-vs-voice balance and ending. Compare with the strongest reference/anchor and record findings; if hearing is unavailable, keep the choice provisional.

### Quality signals

- The narration decision fits the approach/brief; no default voiceover is added without reason.
- Voice/audio selection came from auditioned excerpts with recorded observations and provenance.
- Word timings/captions match the delivered audio and drive reveals/actions where intended.
- Dialogue stem is separable; mix meets craft loudness/true-peak target and speech stays intelligible over music.
- Voice origin/consent/disclosure is recorded; no invented testimonial or impersonation.

### Failure modes

- Default voiceover reading a feature list or reading visible UI text aloud.
- Selecting the first TTS success without auditioning pronunciation/pace/emotion.
- Cloud/BYOK synthesis or external generated insert without explicit permission.
- Music drowning speech or ducking missing around decisive lines.
- Captions/reveals out of sync with the actual delivered audio.
- One baked mix where a voice-line change re-encodes picture.
- Presenting a synthetic presenter as a real founder/customer.

### Extend this capability

Add or edit a route/capability JSON record under templates/video/capabilities/, keep the source and limits honest, then run `python3 tools/media-production/video_registry.py validate` and `python3 tools/media-production/video_registry.py sync-skills`. A new tool also needs an adapter record under templates/video/adapters/ when it is a reusable technology.

- Data paths: `templates/video/capabilities/voice.json`
- Validate: `python3 tools/media-production/video_registry.py validate && python3 tools/media-production/video_registry.py sync-skills`

### Related skills

`video-production`, `video-prose`, `video-music`, `video-edit`, `video-review`, `audio-tools`, `prose-studio`

### Sources

- docs/research/video/external-skills-2026-12-16.md
- scenarios/audio-tools/skills/audio-tools/SKILL.md
- tools/media-production/narration.py
- tools/media-production/scene_audio.py
- tools/media-production/film.py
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

<!-- generated from templates/video/capabilities/voice.json -->
