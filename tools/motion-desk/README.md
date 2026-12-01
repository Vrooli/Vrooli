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
