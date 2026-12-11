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

`critic-brief` prints the shared critic brief from `scenarios/research-desk/skills/research-coordination/templates/review-briefs.md` with its placeholders filled. It then adds how the packet stands in for playback, the rubric and the cold-viewer questions. The rubric is the dimensions, score anchors and lanes, read at print time from the topic's `VIDEO-QUALITY-BENCHMARK.md`. Pass `--packet` and `--answer` when the critic works on a copy of the packet in its own folder. A blind critic must not be able to read the benchmark's calibration table.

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
