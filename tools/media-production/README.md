# Media production tools

These commands take versioned recipes. They work with any source footage, including the source plates from [Minecraft production](../minecraft-production/README.md). Keep the input recipe and the export receipts with each cut.

## Prepare a narration request

Run `python3 tools/media-production/editorial.py brief.json > narration-request.json`. Submit the result using the [Prose Studio narration guide](../../scenarios/prose-studio/docs/guides/video-narration.md). A brief supplies `id`, `title`, `voice_and_audience`, an ordered `beats` array, and an `ending`. Each beat has `intent`, `story` and `target_words`. A teaching beat can include `learning` with a `claim`, `visual_evidence` and optional `prediction`. Plan the footage so a viewer can see each claimed move or result.

The final beat takes `mode` (`standalone` or `continuation`), `payoff`, `target_words`, and `next_question` for a continuation. If supplied, `engagement` has `kind` (`predict`, `comment`, `follow`, or `none`) and a `prompt` for active kinds. A comment prompt requires the author to confirm `comments_enabled` on the brief. A spoken prediction works independently of platform features. Review the generated draft against the footage and give the viewer a moment to think before the answer.

## Align a dry take and mix its scene

Render the [Audio Tools audition](../../scenarios/audio-tools/docs/guides/narration-auditions.md) in its own directory. Choose a base take and optionally pick another take for a line with the same approved text. The base take sets pauses and the line selections determine the following start times. Alignment uses the local managed Whisper endpoint by default. The aligned directory contains the dry lines, word alignment responses and a `beats.json` timeline.

The aligner checks each selected dry line before sending any audio to Whisper. It refuses digital silence, lines below −50 dBFS RMS in their loudest 50 ms window, and four or more consecutive samples at the same PCM limit in one channel. A refusal names the take and line so you can replace that take. Accepted beats record sample peak, loudest-window RMS, and the longest run at a PCM limit alongside the existing audio hash. These checks cover basic signal defects. The listening review covers intelligibility, delivery, and fit with the picture.

```bash
python3 tools/media-production/narration.py auditions/takes.json measured.wav \
  --line-take reveal=forward.wav --output aligned
python3 tools/media-production/scene_audio.py scene.json scene-mix
```

To select a line from a separate audition, use
`--external-line reveal directed/takes.json audition.wav reveal-b`. The
four arguments identify the timeline line, source receipt, source WAV, and
line in that source. The wording must match. The aligned receipt retains
the direction and hashes the source receipt and take.

For a picture-locked edit, pass `--timeline windows.json`. The file maps
each approved line ID to its `at` and `until` times in seconds, for
example `{"reveal": {"at": 25.4, "until": 27.9}}` for a one-line edit.
Every take must fit its window before alignment starts. Long takes can
be replaced without moving the remaining lines.

Use `--glossary "Langton's ant"` when alignment needs a cue for a proper
name or specialist term. The approved copy supplies caption text.

A scene recipe sets the picture duration, takes aligned beats, and can include a `game`, `music`, `effects`, or `ambience` track. Track files and beats resolve relative to the recipe. Tracks accept `gain_db`, `at` (time in the scene), `in` (source start), `duration`, `fade_in`, and `fade_out`. Times are seconds. Each track needs source provenance. Use `procedural: "wind"` or `"fan"` with an integer `seed` for ambience, or supply a rights-cleared file. The optional procedural `stereo_width` adds a seeded side signal that cancels in a mono fold-down. `movement` controls slow level variation. Both run from zero to one and default to zero for centered, steady ambience.

```json
{
  "schema": "vrooli.media.scene-audio/v1",
  "duration": 12,
  "beats": "aligned/beats.json",
  "tracks": {
    "ambience": {
      "procedural": "wind",
      "seed": 7184,
      "gain_db": -29,
      "stereo_width": 0.6,
      "movement": 0.45,
      "fade_in": 0.4,
      "fade_out": 0.6,
      "provenance": "Original seeded filtered noise"
    }
  }
}
```

The mix directory contains independently editable, picture-length 48 kHz stereo WAVs, a dialogue-ducked and loudness-normalized `mix.wav`, and a `mix.json` receipt with hashes and caption timing. Each output command publishes a complete new directory. Choose a fresh directory to retain previous edits. Change the scene recipe to revise the mix without running speech synthesis or alignment again.

Run `python3 tools/media-production/scene_audio.py --rebuild-master scene-mix/mix.json rebuilt.wav` to reconstruct the master from its original stem files through the same filtering and ducking graph. Use the same FFmpeg build to verify an exact checksum match. The command checks each stem and the reconstructed master before publishing the new file. Their WAV sample rate, channel count, and complete PCM frames must match the scene clock.

The [vertical editor](../minecraft-production/README.md#direct-a-take-and-add-on-screen-cues) can take `"scene_audio": "scene-mix/mix.json"` in the cut recipe. It uses the mix's aligned caption timing and checks the master hash and its WAV geometry against the picture clock. Both the mixer and editor check that caption cues stay inside their own line, appear in order without overlap, and preserve the approved wording and punctuation across cue splits. The editor accepts portrait plates from either game.

## Export thumbnail variants

Use Python with Pillow, FreeType for labels, and FFmpeg for video plates. Run `python3 tools/media-production/thumbnails.py recipe.json covers`. Pass `--font` for a specific local font. Check FreeType with `python3 -c 'from PIL import features; print(features.check("freetype2"))'`. If your user-installed Pillow lacks FreeType and the system Pillow supports it, prefix the export command with `PYTHONNOUSERSITE=1` to use the system copy.

The recipe has a `variants` array. Each entry has an `id`, `hypothesis`, `profile` and ordered `plates`. Profiles are `youtube-video` (3840 × 2160) and `portrait-cover` (2160 × 3840), with a conservative 2 MB JPEG limit. Each plate has a `source` relative to the recipe and a video `time` in seconds when applicable. Optional normalized coordinates include `crop` in the source, `box` on the canvas, `center` for fit, and a polygon `mask` local to the plate. Color adjustments use `saturation`, `contrast`, and `brightness` multipliers. Optional `labels` supply `text`, normalized `at`, and `size` relative to the short canvas edge. Large labels shrink to fit the horizontal margins up to half their requested size. The exporter records the hypothesis, source recipe, dimensions, byte count and checksum per file.

Use the same title and promise across candidates when testing subject. Inspect each at phone scale first. Check the target account for the available upload workflow before preparing a cover frame for an edit. [YouTube thumbnail guidance](https://support.google.com/youtube/answer/72431) · [YouTube Test & Compare](https://support.google.com/youtube/answer/16391400)

A plate can also supply a source-space `cutout` polygon or `alpha_source`
grayscale mask at the original plate resolution. Use a clean matte for
pixel-art silhouettes or an exported segmentation mask for complex objects.
The compositor fits the visible subject inside `box` and adds a configurable
`rim` and `rim_color` plus shadow. Background plates can set `blur`.
Stack labels with separate positions, sizes and colors for headline hierarchy.
Set an explicit font and inspect both the full-size matte edges and a small
preview. Thumbnail preference is a hypothesis until there is viewer evidence.

## Retain episodes and resume a series

Keep each run's editable recipe and evidence with its research topic. From the
repository root, set `topic` to the research topic directory and `run` to the
episode directory relative to that topic.

```sh
topic=/path/to/research/topic
run=runs/my-episode
python3 tools/media-production/episode.py lock "$topic" "$run/episode.draft.json" > "$topic/$run/episode.json"
python3 tools/media-production/episode.py verify "$topic" "$run/episode.json"
python3 tools/media-production/episode.py handoff "$topic" "$run/episode.json" > "$topic/$run/next-episode-handoff.json"
```

Keep the locked manifest beside the draft so that paths in `files` resolve to
the same assets. Verification checks the master, sources, and ancestry. The
handoff includes only assets marked `carry_forward` and pins the exact parent
manifest. Copy its `continues` field into the child's draft and keep only reused
IDs in `reuse`. The `continues.path` is relative to the topic root.
For each carried-forward rig, voice source, or other exact file, set its child file's `reuses` to the parent asset ID. The verifier checks that these entries cover the declared reuse list and still match the locked parent hashes.

A manifest has `schema: "vrooli.media.episode/v1"`, slug fields `series`,
`episode`, and `format`, `continuity` for story state, and `files` entries
with `id`, `path`, `role`, `provenance`, and optional `carry_forward`.
Keep editable scenes, project JSON, stems, source media, captions, and export
receipts as files. Use one ID per retained dependency. Ownership and usage
terms belong in provenance or in an attached rights receipt. The checker
verifies bytes and handoff relationships. It relies on the production owner
to list all dependencies and replay the documented render command.

For archival stills, `python3 tools/media-production/native_crop.py RESOLVED_CUT SOURCES --picture WIDTH HEIGHT`
compares the retained originals and planned crops at maximum zoom. A shot
receipt records `source`, `oriented_pixels`, `crop_pixels` as x/y/width/height,
and `max_zoom`. Use the visible picture aperture dimensions for a letterboxed
output. This check establishes that the crop has enough native pixels.
Inspect exported frames for focus, compression, framing and placement.

## Score a whole film for a critic who cannot watch it

A critic agent cannot play a film. `film_scorecard.py` measures one exact cut and builds a packet that a critic agent reads instead. The packet holds frames in time order, the timed transcript and the measurements. The critic fills a scored section, and the tool prints the command that records it as a verdict on that exact version.

```sh
python3 tools/media-production/film_scorecard.py build cut.mp4 scorecard \
  --script SCRIPT.md --brief brief.json --reference tier-1.some-short=comparable.mp4
python3 tools/media-production/film_scorecard.py critic-brief scorecard > critic-brief.md
# a fresh critic agent reads only the packet and that brief, and writes scorecard/critic.json
python3 tools/media-production/film_scorecard.py record scorecard --model claude-sonnet-5-5
```

`build` publishes a new folder. Every input except the cut is optional.

**`scorecard.json`** holds the cut's hash and the machine parts. No model judgment goes into them:

- **Format:** duration, resolution, frame rate, aspect and codecs. All come from ffprobe.
- **Loudness:** integrated LUFS and true peak from `ebur128`, and clipping from `astats` peak level and flat factor.
- **Sound bed:** momentary loudness while speaking against real pauses of 0.8 s or more. It shows whether music, ambience or effects carry the pauses, and how far the voice sits above them.
- **Silence and sync:** silence spans from `silencedetect`, and the A/V start offset.
- **Cuts and motion:** shot boundaries from `scdet` scene scores. Each shot gets its motion from the mean frame difference, plus counts of repeated frames (judder) and sudden jumps. Frozen and black stretches come from `freezedetect` and `blackdetect`.
- **Speech:** a transcript with word times from the local Whisper endpoint, through the same `narration.transcribe` route the aligner uses. Words heard with confidence below 0.7 are marked `(?)`: they are uncertain hearing, not evidence of what the voice says. If Whisper does not answer, speech is `unknown` with the reason, and everything else still runs.
- **Script:** given `--script`, the word error rate against the script, plus missing lines and extra passages. A script can be a Markdown table with a `Line` or `Spoken copy` column, Markdown paragraphs, JSON beats, captions or plain text.
- **Captions:** read from `--captions`, the first embedded text track, or a same-name `.srt`, `.vtt` or `.ass` sidecar. The parser counts and skips odd entries instead of failing on them. Such entries include ASS vector drawings, blocks with no timing and image-based tracks. Cue timing is checked against the first spoken word of each cue.

Each finding names the threshold in `PROFILE` that it was measured against.

**`packet/`** is anonymous: it holds no file names or paths. It contains:

- contact sheets of 8 portrait or 12 landscape frames, each labelled with its ID, time and reason;
- motion strips: the 8 most animated one-second stretches without a cut, each shown as four frames 1/3 s apart, so a critic can see an animation, a move or a callout entering;
- `transcript.md`, with cuts and still stretches interleaved;
- `summary.md`, the measurements;
- `brief.md`, holding the audience and purpose when `--brief` gives them;
- a packet of the same form for each `--reference` and `--previous` cut. Each reference is named by its stable reference item ID (`ID=CUT`) in the scorecard, and as `ref-1`, `ref-2` and so on in the packet.

Frames are taken at the first and last moment, just after each cut, at each still stretch, at the midpoint of shots of 6 s or longer, and as each caption enters. A floor of one frame every duration/60 s, and at least every 2 s, guarantees coverage. The set is thinned to `--max-frames` (120), floor frames first, while every gap stays at or below 1.5 floor steps. A 10-minute film gets 60 to 120 frames.

`critic-brief` prints the shared critic brief from `scenarios/research-desk/skills/research-coordination/templates/review-briefs.md` with its placeholders filled. It then adds how the packet supplies evidence, the rubric and the cold-viewer questions. Dimensions and lane tests come from the topic's `VIDEO-QUALITY-BENCHMARK.md`; the same source's score boundary and 10/10 target are included. A blind critic must not be able to read the benchmark's calibration table. The benchmark states that its unified scorecard awaits explicit operator approval, and that numeric scores require held-out calibration for the critic configuration and modality. The consumer preserves those limits; it does not turn evidence gaps into a whole-film judgment.

`record` takes `critic.json` into the scorecard's `critic` section and validates it. The section must have:

- every rubric dimension, scored 1-10 in half points with evidence, or marked not applicable with a reason;
- an overall score;
- defects ordered worst first, each with a timestamp inside the film;
- an answer to every cold-viewer question;
- a win, lose or tie against each reference.

It finds the registered deliverable version whose file is this exact cut with a read-only `deliverable_records.py` scan. It then writes `critic-verdict.json` as a [critic verdict](../deliverable-records/README.md#judges-scales-and-blind-comparisons):

- `judge` is `critic:film-packet-v1.<model>`, one id per critic brief and model;
- `source` is `critic-file`, and `ref` is the filled scorecard;
- the decision is `rate_only`, with the overall score;
- `comparisons` are made against the reference IDs.

It prints the `deliverable_records.py verdict` command and never runs it. If deliverable-records would refuse the record, `record` says why. Change `CRITIC_BRIEF` in the script when the packet notes, answer shape or cold-viewer questions change. Calibration then starts again for the new brief.

## Verify a local short release

Run `python3 tools/media-production/release-check.py /path/to/publish.json`.
The checker uses FFmpeg and FFprobe to decode each platform's H.264/AAC
video and verify a 9:16 display ratio. It checks SRT cue timing against the
corresponding video duration, reads each JPEG cover, and checks that each
in-video cover selection falls before the end of its platform's video.

In the manifest's `platforms` object, each delivery specifies `video` and
`captions` (an SRT path or `burned-in`). Include `cover` or `cover_concept`
for local JPEGs and `select_cover_in_video_at_seconds` for in-video choices.
File paths are relative to the manifest directory. The command prints a
JSON receipt on success and exits nonzero with a diagnostic on failure.
Watch the actual export to check burned-in caption placement and the
selected cover frame.

The release manifest may also include `display_aspect` (`9:16` by default;
for example `16:9` for a landscape explainer), `min_integrated_lufs`,
`max_true_peak_dbtp`, and `review_map`. The audio fields run FFmpeg `ebur128`
and fail cuts outside the declared bounds. `review_map` names four distinct
story timestamps (`hook`, `mechanism`, `proof`, `payoff`), each with a cold
viewer question. This makes a technical export carry a compact review plan;
it does not answer the questions or replace listening and picture review.
These fields were added after exports passed codec/decode checks without
recording whether the story beats were legible or the audio level was usable.

Set `max_picture_hold_seconds` on a delivery when the shot plan calls for continuous motion. The verifier flags near-static holds that reach that duration, including a stalled final shot that persists to the end of the file. Use a limit above intentional still holds. Review intended shot changes and the ending in the picture even when motion passes.

## Reuse verified shots before an audio swap

For a deterministic RGB animation, [shot_cache.py](shot_cache.py) encodes self-contained shots, then joins them into the silent picture accepted by `film.py attach-picture`. The renderer supplies one contiguous RGB24 frame per callback. A cache hit skips the callback entirely. The attachment and sound workflow below stays the same.

```python
from pathlib import Path
import film
from shot_cache import Picture, Shot, render_picture

def draw(shot, frame):
    return camera.rgb_at(frame / 30, **shot.settings)

shots = [
    Shot("opening", 156, {"art": Path("cover.png")}, {"zoom": 1.0}),
    Shot("comparison", 102, {"footage": Path("test.mp4")}, {"zoom": 1.35}),
]
report = render_picture(
    Path(".local-shots"), Path("silent.mp4"), Picture(1920, 1080), shots, draw,
    renderer={"camera": Path("camera.py"), "entry": Path(__file__)},
    environment={"runtime": camera.version, "seed": 36},
)
film.write_json(Path("shot-receipt.json"), report)
```

Put every shared renderer, font and shader file in `renderer`, and files used by only one shot in that shot’s `sources`. Declare every setting, seed and runtime version that can change pixels. Audio and sidecar captions can stay outside those lists. Burned captions belong with the shots they change. Keep the cache on a trusted local filesystem with hard link support. The key covers the declared inputs, absolute frame range, geometry, encoding settings, FFmpeg build and adapter. Changes outside those declarations are invisible to the cache.

Use integer frame rates, even dimensions and shots at least three frames long. The capped x264 encoder uses one worker per picture for reproducible bitrate decisions. Independent pictures can run concurrently. Keep transitions and temporal effects inside a single shot, or declare the neighboring files they depend on. `encoded_frames` counts work done this pass. Each shot reports its decision, object hash and digest of the compressed packets in presentation order in the joined picture. Compare `packet_sha256` across revisions to verify unchanged frames without relying on a container hash. A corrupt entry is rebuilt. A failed encode, invalid timeline or observed input change leaves the previous master intact.

## Film folder, stems and audio swaps (`film.py`)

`film.py` makes the film a folder instead of a baked `final.mp4`. It reads `templates/video/craft/film/` and evaluates `packages/video-floors`:

```bash
python3 tools/media-production/film.py init films/my-film --film-id my-film --title "My Film" --fps 24 --width 1920 --height 1080
python3 tools/media-production/film.py attach-picture films/my-film --file silent_master.mp4
python3 tools/media-production/film.py swap-voice-line films/my-film --file dialogue.wav
python3 tools/media-production/film.py swap-stem films/my-film --role fx --file effects.wav
python3 tools/media-production/film.py swap-music films/my-film --cue intro --file music.wav --loop
python3 tools/media-production/film.py lint films/my-film
python3 tools/media-production/film.py check films/my-film --domains film,audio,text
python3 tools/media-production/film.py otio films/my-film
```

- `attach-picture` copies a **silent** picture master into `50_picture/video/`, sets the timebase/duration from ffprobe, and (with `--strip-audio`) strips audio from a non-silent input by copying the video stream.
- `swap-music` copies the cue untouched into `10_source/music/<cue>/`, conforms a 48 kHz/24-bit full-length stem, rebuilds the mix from all stems, and re-muxes with `-c:v copy`. It refuses a shorter cue unless `--loop` is passed.
- Every swap bumps the film version (`v###`), archives the previous delivery under `60_deliver/_archive/`, asserts untouched stem hashes and the picture master hash did not change, compares the delivery's encoded video stream to the picture master, writes `70_qc/render-record-v###.json`, updates `film.manifest.json`, and reseals `checksums.sha256`.
- `lint` validates the manifest, checks sealed hashes and runs the film (and text, if `30_text/layers.json` exists) floor rules. `check` additionally measures loudness, stem null-sum residual and delivery sync. Planted checks reject illegal names, missing stems, mismatched picture/audio length, variable frame rate and a residual over -60 dBFS.

## Reference channels and production kits (`templates/video/channels`, `templates/video/kits`)

Two data seams raise the whole library's capability without engine changes:

- `templates/video/channels/<id>.json` (`vrooli.video.channel/v1`) decompose a real reference channel — topic selection, narrative, audio, visual grammar, pacing, packaging, signature devices, what must **not** be copied — and route it to our formats/styles/capabilities/adapters. Query with `video_registry.py channels list|show`; `video-channel-<id>` skills are generated from `channel-skill-template.md`.
- `templates/video/kits/<id>.json` (`vrooli.video.production-kit/v1`) name the environment for a class of film: adapters, formats, styles, capabilities, tools, prerequisites, grounding research, evidence and failure modes. Query with `video_registry.py kits list|show`; `video-kit-<id>` skills are generated from `kit-skill-template.md`.

```bash
python3 tools/media-production/video_registry.py channels list
python3 tools/media-production/video_registry.py channels show 3blue1brown
python3 tools/media-production/video_registry.py kits show math-video
```

Add or refresh a record and run `validate` + `sync-skills`; the `video-studio-capability` skill drives the whole research→decompose→record→prove loop.

## Library reference evidence and commissioning (`library_packet.py`)

Every library item (format, style, production kit, capability) can carry reference
evidence: works linked as references, rated through the normal exact-version review so
the rating feeds the quality ledger and the item's proof status. Video Studio exposes
the coverage and the commission brief (`video-studio library coverage|item|attach|prompt`);
`library_packet.py` renders a standalone operator page listing every item, its references
and best rating, and a copyable brief for anything missing one:

```bash
python3 tools/media-production/library_packet.py --out artifacts/video-library-references
```

## The decision tree: composing a fair-use production plan (`studio_plan.py`)

The library is a shelf of parts, not a template. A film is composed by **mixing parts from
more than one source** — the spine (narrative, topic selection, pacing, format, runtime)
from one reference channel or kit, the look (style, palette, typography, motion) from a
*different* one, captions from a caption kit and packaging from a channel. That is what
makes the output ours and fair, and it is now executable rather than implicit:

```bash
python3 tools/media-production/studio_plan.py sources
python3 tools/media-production/studio_plan.py plan --channel kurzgesagt --topic "the end of the universe"
python3 tools/media-production/studio_plan.py plan --kit math-video --visual 3blue1brown --json
python3 tools/media-production/studio_plan.py validate          # every source composes a clean mix
```

The plan reports the provenance of every element and a `clone_risk` (`low`/`elevated`/
`high`), and carries each source's `copy_without` constraints into the handoff. Pin the
parts when you mean to (`--visual`, `--caption`, `--packaging`); otherwise it auto-mixes a
spine and a different look. The `video-studio studio plan|sources|validate` commands are
thin passthroughs to this tool. The handoff feeds `productions create` (brief), then
`storyboard.py new --format <format>` (shots) and `video_capabilities.py plan` (routes).
See the `video-studio-capability` skill's "The mix (the decision tree)".

## Long-form episodes and a citation appendix (`episode_plan.py`)

The short-form storyboard tool caps at 180 s, so long-form educational films are planned
separately. `episode_plan.py` takes a mixed plan (from `studio_plan.py`) and the chosen
format's beat structure and produces a whole episode: beats scaled to the target runtime
(contiguous, summing exactly), a narration word budget and a shot budget per beat, and a
**citation appendix** — one source slot per beat, because a factual film ships with its
cited research for fact-checking.

```bash
python3 tools/media-production/episode_plan.py plan --channel pbs-space-time --topic "why time slows near mass" --out ep.json
python3 tools/media-production/episode_plan.py plan --kit archive-documentary --runtime 1200 --json
python3 tools/media-production/episode_plan.py validate ep.json   # contiguous + in-band + every claim cited
```

`validate` is the fact-check gate: a claim with text but no source fails; the `claims[]`
block is the companion the film ships with. Exposed as
`video-studio studio episode plan|validate`. `episode_plan.validation_errors()` composes and
validates a long-form episode for every source and is part of `video_registry.py validate`.
Fill the beats, then scaffold shots with `storyboard.py new --format <format>`.

## The evidence pipeline: a source-bound claims ledger (`research_dossier.py`)

Educational, news and commentary films must ship with cited research for fact-checking.
`research_dossier.py` is the "video research skill" made executable: it structures what a
film will claim, binds every claim to a source (URL with a retrieval date, or a book
citation), records the sourced assets and their rights, and *gates* the result so an
uncited or unverified claim cannot silently reach a film.

```bash
python3 tools/media-production/research_dossier.py new --topic "why the sky is blue" --out dossier.json
python3 tools/media-production/research_dossier.py from-episode --plan ep.json --out dossier.json
python3 tools/media-production/research_dossier.py validate dossier.json           # uncited/open claims fail
python3 tools/media-production/research_dossier.py to-citations dossier.json --out citations.json
```

An unsettled claim is marked `disputed`/`unverified`; a sourced claim needs a source url or
title (and a `retrieved_at` date when it is a url). `to-citations` writes the companion
`film_assemble.py` ships with the master; `from-episode` scaffolds one claim slot per beat.
Every dossier committed under `templates/video/**/dossier.json` is validated by
`video_registry.py validate`. Exposed as `video-studio studio research new|from-episode|validate|to-citations`.

## Assembling the narrated master (`film_assemble.py`)

The step from plan to film. Given an episode plan and a beat script (one narration line
per beat), `film_assemble.py` synthesises each beat through the local TTS route
(`audio-tools tts`), lays the segments onto one timeline at the plan's beat offsets,
renders the picture with `html_film.py` (audited), muxes picture + narration into an MP4
master, and writes the **citation companion** plus a build receipt (hashes of picture,
narration and master). It refuses to build a film whose script is missing a beat.

```bash
python3 tools/media-production/film_assemble.py scaffold-script --plan ep.json --out script.json
python3 tools/media-production/film_assemble.py check --plan ep.json --script script.json
python3 tools/media-production/film_assemble.py build --plan ep.json --script script.json \
    --composition templates/video/code-film/examples/half-that-never-arrives \
    --out ~/.vrooli/evidence/video-<slug> --title "..." --citations citations.json
```

Exposed as `video-studio studio film build|check|scaffold-script`. The local voice is
`voice.neutral.default` (Kokoro, non-billable); do not switch to a billable/BYOK voice
without operator authorization. By default the build also lays a **deterministic procedural
music bed** (an A-minor i–VI–III–VII pad, `synth_music_bed`) ducked under the narration
(`duck_and_mix`); pass `--music <file>` to use a real track, `--no-music-bed` for dry
dialogue, and `--music-gain-db`/`--duck-db` to tune the mix. The first films produced this
way are *The Half That Never Arrives* and *Every Wave Is a Circle*
(`templates/video/code-film/examples/`, the latter a 6-minute narrated `guided-lesson` on
the Fourier series with an epicycle visualisation and a five-claim cited appendix).

Note on compositing: drive DOM **text** opacity with `style.opacity` (the CSS property); the
`opacity` attribute is SVG-only and silently does nothing on HTML elements. The audit now
flags `opacity_attribute_on_html` so text that never appears cannot ship unnoticed.

## Video capabilities, seeded plans and relocation (`video_capabilities.py`, `launch/`)

Video production concerns are split into data-driven capability records in `templates/video/capabilities/` (research, sourcing, prose, capture, b-roll, voice, music, edit, approaches, review, delivery). `video_capabilities.py` validates the registry, generates the matching `video-*` Prompt Manager skills (also invoked by `video_registry.py sync-skills`), and builds a deterministic, overridable production plan:

```bash
python3 tools/media-production/video_capabilities.py validate
python3 tools/media-production/video_capabilities.py list
python3 tools/media-production/video_capabilities.py show edit
python3 tools/media-production/video_capabilities.py plan --brief brief.json --seed 7 --out plan.json
python3 tools/media-production/video_capabilities.py plan --brief brief.json --seed 7 --set edit=remotion
python3 tools/media-production/video_capabilities.py new-route edit my-renderer --owner my-scenario --when "When it fits"
python3 tools/media-production/video_capabilities.py new-capability sound-design
```

Seeded capabilities choose among their `starter_routes` deterministically; toolbox capabilities list all routes to choose by fit. Every route can be overridden. A plan carries scenario design-style extraction and (for launch work) seeded full-runtime direction cards with story beats. Routes are starting suggestions, not mandates; add a route/adapter/approach/format record when a trusted tool or recurring idea is missing. See `templates/video/capabilities/README.md`.

Reusable launch-specific validators/gates/scripts that lived inside the `launch-video` skill were relocated to `tools/media-production/launch/` (production/product brief/offer eligibility, workflow freeze/verify, quality/export gates, frame flicker, OCR text entrance, QR check, motion library, music-bank lifecycle, b-roll catalog, parallax masks, pipeline coordinator, and their tests). They are tooling outside the thin `launch-video` destination skill.

## Launch approaches + scenario design style (`launch_director.py`)

Launch direction has two independent axes. Design style defaults to the scenario's canonical tokens (`scenarios/<scenario>/ui/src/design-tokens.css` `--color-*`/`--font-*` contract; `.vrooli/styling.json` next; seeded design dimensions only as fallback). Approach is a separate data record in `templates/video/launch/approaches.json` — UI choreography, kinetic type manifesto, editorial evidence, cinematic product hero, task demo voiceover, sizzle montage, founder manifesto.

```bash
python3 tools/media-production/launch_director.py validate
python3 tools/media-production/launch_director.py scenario-style web-console --json
python3 tools/media-production/launch_director.py pick --scenario web-console --seed 7
python3 tools/media-production/launch_director.py directions --scenario web-console --count 3 --seed 7 --out directions.json
```

`directions` returns anchor/contrast/bold records with different approaches and at least four differing direction dials. Attach the chosen record as `artifact.launch_direction` at Video Studio's format stage (the gate requires `ok: true`). Never let a stale Brand Manager record silently override newer scenario design tokens; record drift. `video_registry.py sync-skills` validates the approach registry and generates `video-launch-<approach>` Prompt Manager skills from `templates/video/launch/skill-template.md`.

## Multi-shot storyboards (`storyboard.py`)

A short film is a sequence of beats, not one repeated card. `storyboard.py` is the planning layer between a format record and an HTML film:

```bash
python3 tools/media-production/storyboard.py new --format faceless-promo --title "My Film" --duration 60 --seed 7 --out films/my-film/storyboard.json
python3 tools/media-production/storyboard.py validate films/my-film/storyboard.json --json
python3 tools/media-production/storyboard.py compile films/my-film/storyboard.json --out films/my-film/animatic --json
```

Rules live in `templates/video/craft/story/storyboard-rules.json`: contiguous exact timings, shot min/max duration, minimum shot counts by runtime (8+ shots over 55 s), required hook/cta/secondary role classes, at least 3-4 distinct visual kinds, claim evidence and package/disclosure requirements. `new` scaffolds from the format structure and `video_craft.py plan`; `compile` writes a deterministic animated animatic (`index.html` with `window.__renderAt(t)`), `shots.json`, `captions.json` ready for `text_layers.py`, and `storyboard.md`. Replace scaffold TODOs and record stronger departures in the production snapshot.

## HTML compositions (`html_film.py`)

`html_film.py` renders a local HTML/CSS/JS composition with Chrome DevTools and FFmpeg. The composition exposes `window.__renderAt(seconds)` and changes the DOM synchronously for that time; no CSS transition or wall-clock animation enters the picture.

```bash
python3 tools/media-production/html_film.py storyboard film/src/composition \
  --out film/previs --duration 30 --times 0,2,5,10,20,28
python3 tools/media-production/html_film.py render film/src/composition \
  --out film/render --duration 30 --fps 30 --width 1920 --height 1080 \
  --seed 11 --title "My Film"
```

`render` writes a silent `silent.mp4` plus `receipt.json` (`vrooli.media.html-film-receipt/v1`) pinning the composition tree hashes, Chrome identity, dimensions, frame count and output SHA-256. Pass `--audit` to `render` to audit rendered DOM text geometry at sampled times (`--audit-times` optional) and fail *before encoding* on layout/page-chrome defects, writing `audit.json`; a clean render records the audit summary in its receipt. Mark foreground icons/badges with `data-audit-collide` to also catch graphic/text collisions (`graphic_text_overlap`), with `data-audit-allow-overlap` for intentional overlays such as strike lines. `storyboard` samples frames without encoding. The standalone `audit` command evaluates rendered DOM text geometry at sampled times and fails on off-canvas text, text clipped by an overflow box, text overlap, tiny DOM text and known page-chrome patterns:

```bash
python3 tools/media-production/html_film.py audit film/src/composition \
  --duration 30 --width 1920 --height 1080 --times 0,3,8,15,24 --json
```

Audio is still assembled through `scene_audio.py` / `film.py`, so quoted/changed music or voice does not re-render picture. The starter and contract live in [`templates/video/html-film/`](../../templates/video/html-film/README.md); the adapter record is `templates/video/adapters/html-film.json`.

## Caption and overlay compiler (`text_layers.py`)

```bash
python3 tools/media-production/text_layers.py compile \
  --captions captions.json --overlays overlays.json \
  --kit fast-social --profile shorts --duration 45 --out-dir 30_text
python3 tools/media-production/text_layers.py lint 30_text/layers.json --json
```

It reads the 18 caption families, 22 overlay roles, reveal bank, kits, reading rules and safe-zone profiles from `templates/video/craft/text/`. Output is sidecar `captions.srt`/`.vtt`/`.ass`, `overlays.ass` and a `layers.json` record with bounding boxes, contrast samples and animation eases. The text-floor rules then check line length, reading speed, minimum hold, gaps, safe-zone containment, contrast, caption/overlay clashes, linear eases and caption-family variety. A clean compile must pass its own floor report.

## Script and package lint (`script_lint.py`)

```bash
python3 tools/media-production/script_lint.py lint script.json --json
```

A `vrooli.media.script/v1` record holds `subject`, `runtime_seconds`, `hook`, beats with declared joins (`but`, `therefore`, `so`, `and-then`) and an ending payoff. Optional `package` holds three title candidates, a thumbnail concept and an expectation contract. The tool evaluates the script/package rules in `packages/video-floors` and prints related judgment prompts for a reviewer; judgments are never counted as pass/fail. Missing fields are record failures before any rule runs.

## Marketing registries and poster ownership

- `python3 tools/media-production/ad_formats_import.py extract` rebuilds `templates/video/marketing/ad-formats.json` (all 113 Motion ad formats with measured sample fields) from the durable research list; `verify` checks count, ids and descriptions.
- Poster composition and the durable poster library are owned by **Graphics Studio**: `scenarios/graphics-studio/poster_library/` with data in `scenarios/graphics-studio/catalog/` and storage in `~/.vrooli/data/vrooli/graphics-studio/posters/`. Use `PYTHONPATH=scenarios/graphics-studio python3 -m poster_library ...`; see [`scenarios/graphics-studio/docs/guides/poster-library.md`](../../scenarios/graphics-studio/docs/guides/poster-library.md).
- `video_registry.py validate` still validates the shared video marketing registries, hooks, 113 ad formats and Content Desk video post-type seam; it also validates the Graphics Studio poster archetype/layout registry by calling its model validator.

## Video floors (`packages/video-floors`)

`node packages/video-floors/bin/rules.mjs validate` checks 29 calibrated rules across film, text, audio, script, package and poster domains plus 6 judgment prompts. `evaluate --input candidate.json --domain text --json` returns a per-rule report; use `--domain poster` for poster layout specs. Every rule carries a `broken`/`clean` calibration pair; a detector that stops matching its calibration fails the package test.

## Idea candidates and lane packets (`video_ideation.py`)

```bash
python3 tools/media-production/video_ideation.py packet --lane minecraft --out packet.md
python3 tools/media-production/video_ideation.py hooks --subject chicken --idea "builds a village road"
python3 tools/media-production/video_ideation.py new --id chicken-road --title "Chicken Road" --lane minecraft --format-card mc-machinima-personality-short --out candidate.json
python3 tools/media-production/video_ideation.py validate candidate.json --json
python3 tools/media-production/video_ideation.py table candidates/
```

`packet` loads the lane's format cards from `templates/video/craft/story/lane-formats.json` (35 cards across Minecraft, Roblox, animated facts, history, explainer, storytime, podcast clips and viral formats), the six hook archetypes from `templates/video/marketing/hooks.json`, and the eight story structures from `story/structures.json`. `hooks` emits one unfilled line per archetype with the mechanism, template and prompt. `validate` enforces the seven bricks, known format card/structure/hook, concrete proof rows or an honest `no-lane-proof` reason, six boolean checks, three-title/thumbnail/expectation package, demand stems and 1–5 shortlist fields, and computes `excitement*confidence/effort`. Warnings surface ratio-without-absolute-views, long titles, >3 thumbnail elements, a thumbnail that repeats the title, and missing lane proof. `table` ranks candidate files by score and eligibility.

## Craft reference libraries and shot plans (`video_craft.py`)

`templates/video/craft/reference/` holds project-owned measured priors distilled from public motion/video skill kits (with source/licence provenance in `sources.json`): motion duration/ease/stagger/overshoot/hold priors and physics families, 10 shot cards, 12 join recipes, 3 camera families, real-UI capture/interaction timing, sound palettes/directions and type/layout/page-chrome rules. `video_craft.py` validates that data and compiles a seeded starting shot plan for any registered format:

```bash
python3 tools/media-production/video_craft.py validate
python3 tools/media-production/video_craft.py list shots
python3 tools/media-production/video_craft.py show numeral-carry
python3 tools/media-production/video_craft.py plan --format winning-ad-remix --seed 7 --json
```

The plan is a launchpad: an agent may replace or combine shots, joins and timings and records departures in the production. `video_registry.py validate` also validates the reference data.

## Skill evaluation harness (`skill_eval.py`)

`skill_eval.py` checks the generated Prompt Manager video skill corpus against the authored registries and the launchpad/skill-authoring contract — metadata/frontmatter routing, sidecar/required commands, launchpad ownership and guidance postures, no unresolved placeholders, every referenced repository path and video skill exists, and fixture coverage (every format builds a seeded style card whose skills exist, every format compiles a shot plan, and the capability planner resolves routes to real records):

```bash
python3 tools/media-production/skill_eval.py run
python3 tools/media-production/skill_eval.py expected --json
```

`evaluate_skills` accepts an explicit skills directory/expectation list so tests plant broken skills in a temp copy and prove the harness catches missing ownership, dead paths, missing skill references, bad sidecars and unresolved placeholders.

## Script records (`editorial.py --script-record`)

```bash
python3 tools/media-production/editorial.py brief.json --script-record --out script.json
python3 tools/media-production/script_lint.py lint script.json --json
```

The legacy narration-request mode still works. `--script-record` requires the v4 story contract: `format` (known lane or production format), `runtime_s`/`runtime_seconds` plus `runtime_basis`, `structure` id, `hook {archetype, line}`, 2–8 beats each with a declared join, ending payoff, and a package with three titles, thumbnail concept and expectation. It emits `vrooli.media.script/v1`; `script_lint.py` then evaluates the script/package rules and prints judgment prompts for review.

## Deliver a game kit film for private review

1. Run `python3 scenarios/video-studio/skills/video-studio-library/batch.py --kind kit --id minecraft` or use `roblox`. Read the linked skill, prior sample feedback and target observations. Write the one thing the viewer should be able to explain after watching. Stage the hardest action first.
2. Compare the setup, contact and reaction in the native take with the chosen reference. Watch the rehearsal muted. Then listen to the exchange without picture. For voice timing, measure post-trim placements with `tools/minecraft-production/check_voice_joins.py` before mixing and inspect pauses with `game_rehearsal.py pauses`. Save the editable project, raw IDs, model names, decisions and ownership information in the run manifest.
3. Register one showcase work with `--purpose showcase --tags library:kit:minecraft --format minecraft-story` or `--tags library:kit:roblox --format in-this-town-roblox`. Use `--format roblox-visual-story` for wordless Roblox shorts. Keep real commissions under their own concept. Use `video-studio create-version` for each new clean master with exact duration, dimensions, FPS, H.264/AAC, file URI, rights, owner, manifest and `--models` JSON. Never reuse a version ID. Include only observed model identities.
4. Check the registered version from the repo root. Use the same edit for clean and captioned playback. Supply sound descriptions for a wordless story. Omit the optional screening file for clean playback.

```sh
python3 tools/media-production/kit_delivery.py "$WORK" "$CUT" clean.mp4 feed.jpg en.srt --screening captioned.mp4
```

The default check is read-only. It verifies exact bytes against the registered master, decodes media, checks caption bounds, 16:9 cover shape and compatible durations. The starting review thresholds are 720 pixels on the short side, −24 LUFS minimum, −0.5 dBTP maximum and no four-second freeze. They are local screening defaults. Passing them cannot certify story, acting, pacing or platform acceptance.

5. Repeat with `--attach` to make managed private copies. The adjacent `.delivery.json` records measured audio and the full master hash. Keep it beside the master. Video Studio reads the managed copy for Results and Quality. The cover marks the version for the matching kit. Retry with identical inputs after an interrupted copy. In Video Studio open Library → Kits, switch samples and check full playback, seeking, first and last cues, then Open editor → Layers → Load production captions. The editor uses the clean version. Leave scores and publication to the operator.

To avoid transcribing dimensions and timing by hand, add `--plan --owner "$AGENT" --manifest run.json --models "$MODEL_JSON" --label "$VERSION_LABEL"` to the check command before registration. It prints the measured registration command without executing it. Confirm the ID is unused and the attribution matches the source receipt before running the command.

### Inspect motion before extending a take

Run `python3 tools/media-production/game_rehearsal.py cadence take.mp4` on ten seconds of busy action before recording a full scene. Repeat on the finished export. The script scales frames to 160 pixels wide and counts adjacent pairs with mean absolute luma change of at least 0.5. It lists the five longest gaps of 150 ms or more for visual inspection. A still pose can look like a stall and falling rain can hide one. Check hands, feet and camera pans at those times.

If the recorder delivers 30 frames per second but movement changes only every other frame, slow the scene clock and camera together. For one-third speed, capture three times as long, retime the trimmed picture to one-third of its captured duration and mix audio against the restored timeline. Compare matched action at full speed. Check the soundtrack against the first and last contact beats.

For a high bitrate cut, generate a smaller streaming copy with the original timestamps, frame size and audio. On One Red Umbrella the following settings reduced a 48 MiB master to 20 MiB. Check moving edges, rain and fine print before adopting them for another film.

```sh
ffmpeg -n -i master.mp4 -c:v libx264 -preset fast -crf 24 -maxrate 2200k -bufsize 4400k -c:a copy -movflags +faststart stream.mp4
```

Pass `--screening stream.mp4` to the delivery tool. Test the actual kit and the editor through the UI proxy at normal speed. Seek separately. A local decode or a successful seek can miss stalls in long HTTP responses. When playback stops, record the buffered end time, the last presented frame and whether the server closed the range response early.
