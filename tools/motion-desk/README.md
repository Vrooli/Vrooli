# Motion Desk procedural animation

The episode JSON is the editable scene. It specifies the ordered scene IDs,
renderer types, headings, narration phrases, timing holds and motion keyframes.
`visuals.py` holds the responsive layouts, geometry and color system.
`render.py` assembles audio and ties the picture and captions to the same
sample-derived timeline.

On Linux, use Python 3.12 with Pillow 10.2 or later, NumPy 1.26 or later,
FreeType, DejaVu fonts, and FFmpeg with libx264 and native AAC. The Ubuntu
system Python on the production host provided these via `python3 -s`.
Keep each output directory new to preserve earlier revisions.

```bash
# If narration needs changing, regenerate phrases with the local Audio Tools provider.
python3 synthesize.py coin.json voice/phrases

# Render both cuts from the retained narration takes.
bash render-leased.sh coin.json voice/phrases output
python3 -s verify.py coin.json output evidence
```

Use `--format portrait` or `--format landscape` for a single layout.
`--clean` exports picture without burned captions and still writes timed SRT
and WebVTT. `--storyboard` renders PNGs from the same scene definitions and
needs no audio reads. `render-leased.sh` wraps the CPU render in a Vrooli
disk reservation. On another local system, call `python3 render.py …`
directly.

Each scene's motion is a list of `[normalized_time, value]` pairs. The first
time is 0, the last is 1, and intervening times increase strictly. Values fall
within 0–1 and interpolate with ease-in and ease-out between keyframes.
For `orbit` and `radius`, the value is the fraction of a full orbit.
For `lengths` it controls line reveal, and for `queue` it controls token
arrival. The optional `tail` sets the post-speech hold in seconds.
Edit `phrases` at natural pauses. The renderer uses each phrase's measured
audio extent for its subtitle cue.

## Target text profiles

An optional profile set applies target-specific, editable typography and scene
placement. A profile can set the normalized heading `box`, local `font`,
short-edge-relative `size`, `color`, and `motion` (`spring` or `none`), plus
spring `entrance` duration and offset. `safe_rect` places the scene panel,
`caption_center` positions burned captions, and `chrome` can hide metadata or
the progress line when those controls have no qualified placement. These
values are measured against the local profile mask; they do not imply measured
platform safe zones.

```bash
python3 -s render.py EPISODE.json VOICE_DIR NEW_OUTPUT \
  --format portrait --storyboard \
  --text-profiles PROFILE_SET.json --profile tiktok-organic
python3 -s text_profiles.py PROFILE_SET.json EPISODE.json
```

The selected profile must match the requested aspect. Storyboards use the
existing 720×1280/1280×720 renderer raster. `preview_targets.py` can then
produce a 1080×1920/1920×1080 review image with a clearly labeled fixture mask.
For each sampled beat in the target crop, you can declare `focus` (face, hand,
equation, changed product state) and `overlays` (caption or callout). Both use
lists of `{"id":"speaker","rect":[0.2,0.3,0.4,0.5]}` in normalized left, top,
right, bottom coordinates. The existing heading check also respects focus.
The command reports subject and overlay collisions with platform controls,
plus overlays covering subjects. Use a separate scene for each crop and time.
Bounds are supplied by the producer. Unsampled motion and device UI remain
unverified. See AV10 work/focus-samples.json for two measured export examples.

Episode data and retained voice takes are enough to reconstruct the pilot.
The follow-up teaser uses the same renderer, voice, caption and verification
paths with a different scene component and episode file.

## Source-linked long form

`render_longform.py` accepts an authored landscape sequence. Each scene
specifies an ID, a scene kind, its source beat, and spoken phrases. Attach
an authored source anchor and exact claim to the corresponding outline
beat. Choose staging that makes the claim visible, then inspect the actual
frames around the moment of explanation. The renderer provides computed
prime-power curves, schematic waves, vector geometry, staged equation
rows and a moving comparison of the upper and lower sides of a bound.

```bash
bash render-leased.sh --long-form FILM.json TAKES_DIR NEW_RENDER_DIR
python3 -s package_longform.py FILM.json NEW_RENDER_DIR FILM.mp4
python3 -s -m unittest discover -s . -q
```

The long-form renderer measures the narration take boundaries, then
estimates the cue divisions inside each take. Packaging attaches selectable
English captions and named chapters. For a visual check before synthesis,
use `render_longform.py FILM.json TAKES_DIR NEW_STORYBOARD_DIR --storyboard`.

The kinetic renderer stages camera-projected geometry, a safeguarded
ruler comparison, sourced plot stages, a Blender plate, and an original
cue-based stereo score. Set `visual_engine` to `kinetic` in the film plan.
Keep still plates in the episode folder. Render the sealed prop example
with `blender -b --factory-startup -t 5 --python build_sealed_prop.py -- ART_DIR`.

For a directed narration retake, `select_takes.py RECIPE OUT ORIGINAL RETAKES`
selects WAVs by scene ID and exact text and writes a new take receipt. The
long-form renderer checks that receipt against the current film plan.
