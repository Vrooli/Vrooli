# Local video

Use [Steps](steps.md) to keep an editable sequence. Each video tool in
`GET /api/v1/tools` also has a single-job endpoint under `/api/v1/video/`.
Both accept the same tool settings and use the same job queue, capacity
limits, review and result storage. The local host needs FFmpeg with
`libx264` and FFprobe on PATH. Model tools also need a qualified profile.

## Keep a clip edit with its extracted still

Upload a clip at least one second long with `image-tools steps asset input.mp4`.
Save this example as `cut.json` and replace `input_ref` with the returned
`ref`. The first step keeps 100–900 ms. The second takes the first frame
of that cut. The final step changes the brightness of the still.

```json
{
  "title": "First frame",
  "input_ref": "inputs/steps/REPLACE_WITH_UPLOAD_DIGEST",
  "steps": [
    {"id": "cut", "tool": "video_edit", "params": {"start_ms": 100, "end_ms": 900, "fps": 10}},
    {"id": "frame", "tool": "video_stills", "params": {"timestamps_ms": [0]}},
    {"id": "light", "tool": "adjust", "params": {"brightness": 4}}
  ]
}
```

```sh
image-tools steps create cut.json
image-tools steps render DOCUMENT --revision REVISION
image-tools steps get DOCUMENT --revision REVISION
```

Substitute the document and revision IDs returned by `create`. Read the same
revision to check progress and find each finished step’s job and result.
The cut remains available as a clip even though the final result is a still.

For a second input, use `reference_ref` from another upload or
`reference_step` from an earlier step. The tool determines its role.

| Tool | Second input | Corresponding multipart part |
| --- | --- | --- |
| Join, or analyze with `compare_reference` | Another clip | `next` |
| Edit with `use_overlay_image` | Image to place on the frame | `overlay` |
| Segment with `use_background_image` | Background plate | `background` |
| Face swap or appearance transfer | Reference image | `reference` |

Private multipart staging keys cannot be reused as Steps inputs. Stored
jobs retain their original request fingerprint across restarts. Before
rendering, the worker checks the saved settings, required inputs, consent
and configured profile again. The owner of the job must have access to
each input. Generated frames, edited frames and parallax sequences share
one encoder lifecycle. Audio is aligned to the number of frames actually
written. Required result review runs before publication.

## Submit a single video edit

`video_edit` returns H.264 MP4 with optional stereo AAC. Submit
`params` before the `file` part. Use a stable idempotency key to retry
the same clip and edit after a lost response. A changed request with the same
key returns HTTP 409.

```sh
curl --fail-with-body "$API_BASE/api/v1/video/edit" \
  -H 'Idempotency-Key: example-edit-1' \
  -F 'params={"start_ms":500,"end_ms":2000,"extend_ms":500,"width":1280,"height":720,"fps":30,"denoise":true,"sharpen":true}' \
  -F 'file=@input.mp4'
```

Use the returned `jobId` with the existing job commands.

```sh
image-tools jobs wait "$JOB_ID"
image-tools jobs download "$JOB_ID" --out edited.mp4
```

| Parameter | Behavior |
| --- | --- |
| `start_ms`, `end_ms` | Select the source interval. Defaults to the complete clip. |
| `extend_ms` | Hold the final frame for up to 30 seconds and pad retained audio with silence. |
| `width`, `height` | Fit the image into an even-sized output canvas. Specify both dimensions. |
| `fps` | Convert to a fixed frame rate from 1 through 60. Omit to preserve source timing. |
| `speed` | Retime video and audio from 0.5× through 2×, keeping audio pitch. Requires `fps` for a speed change. |
| `interpolate` | Use motion compensation and scene-cut detection when converting frame rate. Requires `fps`, a 0.5–16 second retimed segment and a canvas up to 720p by area. |
| `reverse` | Play the selected video and retained audio backward. Requires `fps` and buffers up to eight seconds and 96 frames on a canvas up to 720p by area. |
| `stabilize` | Analyze and smooth small camera shifts with libvidstab when available. Other FFmpeg builds use a one-pass deshake filter. The job reports the selected method. |
| `crf` | Adjust H.264 compression from 16 to 35. The default is 20. |
| `denoise`, `sharpen` | Enable temporal denoising or spatial sharpening. |
| `deblur` | Apply regularized deconvolution to reduce mild optical blur. |
| `frame_operations` | Apply up to four image transforms in order, including timed text and image overlays. Requires `fps`. |
| `mute` | Drop the audio track. Otherwise the first audio track is retained. |

The input limit is 128 MiB. Supported containers include MP4/MOV and
Matroska/WebM with H.264, HEVC, AV1, VP8 or VP9 video. One motion stream is
required. A job can select up to the first two minutes of an HD clip. The result
receipt records encoded dimensions, duration, MIME type and audio presence.
Result downloads support byte ranges with filesystem storage.

The denoiser
uses adjacent frames. The sharpener increases local contrast. Deblur uses a fixed Gaussian kernel across the clip and is intended for mild defocus.

## Apply image transforms to a clip

Each entry has an `operation` name and the same `params` as the corresponding
image operation. Timeline edits, scaling and restoration run first. The image
transforms then run on decoded pixels in order before the final MP4 encode.

```sh
image-tools video edit input.mp4 --params '{"start_ms":500,"end_ms":4500,"fps":24,"frame_operations":[{"operation":"crop","params":{"width":640,"height":360,"gravity":"center"}},{"operation":"duotone","params":{"dark":"#152331","light":"#f4e3b4"}},{"operation":"overlay","start_ms":750,"end_ms":3200,"params":{"text":"Field notes","position":"bottom-left"}}]}'
```

| Purpose | Image operations available on video |
| --- | --- |
| Framing | `resize`, `crop`, `rotate`, `flip`, `thumbnail`, `canvas` |
| Color and tone | `adjust`, `filter`, `duotone`, `posterize`, `scrim`, `curve` |
| Print and texture | `halftone`, `dither_ordered`, `dither_diffusion`, `grain`, `line_screen`, `stipple`, `engraving`, `ascii_mosaic` |
| Effects | `aberration`, `pixel_sort`, `displacement`, `canny` |
| Titles and watermarks | `overlay` with text or an attached still and optional timing |

Use `start_ms` and `end_ms` on an overlay to address the final clip's
output timeline. The timestamps are measured from the first frame after trim,
retime and reverse, and include any final-frame hold. A title appears from
the first frame at or after `start_ms` until the first frame at or after
`end_ms`. Omitted bounds mean the beginning or end of the clip. A timed
overlay must cover at least one rendered frame. Overlapping titles follow
the same order as the other frame operations.

Set `use_overlay_image` on an overlay stage to draw one attached PNG, JPEG or
WebP still. The renderer uses the image's native dimensions and transparency.
Set `position` and, optionally, an `opacity` greater than zero through one.
Omitted or zero opacity uses the image's original alpha. Multiple stages can
reuse the same still. The attachment is private, and public deployments review
it separately along with the source and output clips.

```sh
image-tools video edit input.mp4 --overlay mark.png --params '{"fps":24,"frame_operations":[{"operation":"overlay","use_overlay_image":true,"start_ms":500,"end_ms":3500,"params":{"position":"top-right","opacity":0.8}}]}'
```

For REST, send the still in the `overlay` part after `params` and `file`. The
encoded limit is 8 MiB. The image must fit within 1,920 pixels per edge and the
video raster area limit. Artwork extending past the canvas is clipped.

Use fixed tonal settings across the clip to avoid the flicker that
frame-by-frame normalization can introduce. Supply width and height for framing
stages. All stages share the HD pixel limit. Odd final dimensions gain a black
row or column for H.264. H.264 composites transparent pixels onto black.

## Native video weights on a separate volume

An operator-owned native video catalog entry can set `source.local_path` to a
directory on a mounted storage volume. Declare the runtime's component roles
under `runtime.video_artifacts` and each filename, format and SHA-256 under
`source.assets`. Installation validates the files in that directory and records
the directory checksum. An optional `source.checksum` pins the complete
external directory. The runner opens the components at the declared location.
Model removal clears the registration and leaves the external files in place.

## Local video experiment retention

`scripts/record-video-experiment.py` writes new experiments under the
Image Tools cache at `vrooli/image-tools/video-experiments` (or under the
cache root selected by `VROOLI_CACHE_ROOT` / `VROOLI_STORAGE_ROOT`). The owner
retention loop enforces the `video_experiments` declaration in
`.vrooli/service.json`: completed and failed runs are eligible after 30 days,
with an 8 GiB ceiling. Running, unknown, malformed, and `--keep` runs are
protected. Each run retains its receipt, input hashes, logs, and declared
artifact hashes until retention removes the complete run directory.

Use `--keep` while a result is under review, then promote its report, scripts,
receipts, and any required outputs into the owning research topic. For
example, Image Tools model and quality research belongs under
`~/.vrooli/research/topics/image-tools-foundation/`; creator workflow and SEO
research belongs with `ai-video-production-and-funnels`. The optional `--root`
override bypasses Image Tools' owner retention loop and is only for a
separately governed location.

Large model acquisitions are not recorder outputs. Install reusable runtime
models through the Image Tools model catalog and its managed model store. For
one-off research acquisitions, keep source revision, license, checksum, and
reacquisition instructions with the owning research record; remove payloads
when the experiment no longer needs a local copy.

## Modeled video timing

Successful modeled jobs record four elapsed times in milliseconds. Read them
with the job's `execution_device` and `capacity_fallback` values.

| Job metadata | Measured interval |
| --- | --- |
| `clip_preparation_ms` | Runner start through media staging and source and reference review. |
| `clip_device_selection_ms` | Device selection on the successful render attempt. |
| `clip_render_ms` | The render worker's wall time, including model loading, decoding and encoding where applicable. |
| `clip_output_review_ms` | Result safety review after releasing the render GPU, through preparation for publishing. |

For GPU occupancy, compare these wall times with host accelerator telemetry.
Native video generation also records `native_worker_elapsed_ms`,
`native_worker_user_cpu_ms`, and `native_worker_system_cpu_ms` for the native
subprocess. CPU time sums across threads and can exceed elapsed time. These
values do not measure GPU activity or identify disk wait on their own; use
host GPU and storage telemetry to investigate the difference.

## Interrupted scratch files

Video rendering names its scratch directory `.video-edit-<attempt-id>-...`.
The same attempt ID appears after `/attempt/` in the disk job receipt's job ID.
An ingest staging file uses `.video-ingest-<ingest-id>-...`, matching its disk
job ID. These names allow an operator to correlate files left by an unplanned
restart with `vrooli capacity disk-list` receipts. Normal completion removes
the scratch before completing the disk lease. Older scratch files do not carry
this identifier. Before cleaning up or reconciling an interrupted receipt,
verify that its producer is stopped and its owned files have been removed;
the filename alone is not proof that work is inactive.

## Planned compute downtime

Image Tools, Agent Manager's annotation scheduler, and Vrooli Memory read
the same maintenance file under the installation's host state directory.
Use `vrooli capacity maintenance set` with RFC3339 `--start` and `--end`
values to publish a window. New local model jobs wait before model
installation or inference admission, and running jobs can finish and release
their leases. Add `--allow-interactive` to keep explicitly interactive Image
Tools jobs eligible for normal capacity admission while deferred work waits.
An installation can use an alternate path by setting
`VROOLI_COMPUTE_MAINTENANCE_FILE` in its worker environments and using the
same path with the CLI.

## Public deployment review

Every generated, mended or joined clip needs a [release decision](permissions.md).
Output review reads the completed clip in bounded batches. A source
review alone cannot authorize release. A refused frame, reviewer error,
incomplete decode or clip above 9,000 frames blocks publication. Shared
installations also require source review. Modeled video and tools with
additional picture inputs keep their required source and reference checks.

For modeled video jobs, admission retains the configured reviewer RAM estimate
after the inference worker exits, releasing the remainder of the model's RAM
claim. The default estimate is 2 GiB, informed by limited bundled-reviewer CPU
measurements; it is not a hard limit or a worst-case guarantee. Set
`IMAGE_TOOLS_VIDEO_REVIEW_RAM_MIB` for the deployed reviewer. Standard video
edit, OCR, and analysis jobs with required review instead include that estimate
plus 1 GiB for video work in their normal combined admission, and retain the
claim for the job. The estimate applies to operator-supplied reviewers too;
configure it for their actual needs.

Uploaded video jobs that require this review have a four-hour execution
deadline, including staging, rendering, and all reviews. This allows more time
for long clips than the ordinary five- or fifteen-minute limits; it is not a
guarantee that every clip or host will finish within the deadline. Jobs remain
cancellable. Text-to-video generation has its own execution deadline.

## Local video face swap

The deployment must set `IMAGE_TOOLS_VIDEO_FACE_PROFILE` to a JSON object with
`model_id`, `minimum_similarity`, and `minimum_margin`. Select a local ONNX
face-swap model from the image model registry and qualify its tracking bounds.
The GPU route uses CUDA when the broker grants capacity. The CPU route remains
available when the GPU is busy or unavailable. The API returns 503 when the
profile is absent.

Set `motion_compensation` to `true` on a qualified face profile to use the
neighboring verified frames to reduce flicker. The filter changes pixels only
where the current face swap changed them. It estimates motion on CPU with one
frame of lookahead and preserves the selected frame rate.

Send the parameters, target clip, and reference image in that order. The caller
must affirm consent for the reference and people depicted in the target clip.

```sh
curl --fail-with-body "$API_BASE/api/v1/video/face-swap" \
  -H 'Idempotency-Key: face-clip-1' \
  -F 'params={"fps":24,"consent_affirmed":true,"source_face":0,"target_face":0}' \
  -F 'file=@target.mp4' \
  -F 'reference=@reference.png'
```

Face indexes are zero-based and ordered by face size on the reference image and
the clip's first processed frame. The selected target is matched to its initial
identity across the clip. Profiles can also set `minimum_pose_similarity` and
`minimum_iou` to cover a single subject's continuous head turn. An alternate
pose must first pass the original identity check. A qualified profile can
enable `landmark_tracking` to center YuNet input, compare ArcFace vectors from
both orientations of the aligned crop, and use the projected landmark extent
for the position check. Qualify the pose bounds for the selected mode and
model. Missing or ambiguous matches fail the entire job with the frame and
the failed check.
The output uses the requested constant frame rate and retains the source audio.
Both clips and the reference pass the configured safety review before any MP4
is published. The job uses the same wait, cancel and download commands as video
editing.

Frame-streaming model jobs and edits with image operations encode their video
first, then mux audio to the duration calculated from the actual output frame
count and rate. This avoids ending audio at an earlier packet boundary. The
mux copies video without re-encoding it and uses a temporary video file in the
job's reserved scratch space. Audio is encoded as AAC, so it is not a
byte-for-byte copy.

## Command line

The edit and face-swap commands stream local files to the API and return a durable job ID. Use
`--json` for the machine-readable receipt and `--operation-id` to reuse a key
when retrying the same request.

```sh
image-tools video edit input.mp4 --params '{"start_ms":500,"extend_ms":1000,"deblur":true}'
image-tools video face-swap target.mp4 --reference reference.png --consent-affirmed --fps 24
image-tools jobs wait "$JOB_ID"
image-tools jobs download "$JOB_ID" --out result.mp4
```

## Joining two clips

`POST /api/v1/video/join` accepts the multipart parts `params`, `file`,
and `next` in that order. Include the `Idempotency-Key` header. Both
sources use the video upload limits. The combined duration is at most
120 seconds. Specify even output dimensions and a frame rate from
1 through 60. Each clip is fitted inside the square-pixel canvas
with letterboxing. Each segment is rounded to the nearest output
frame, with a minimum of one frame. When either clip has audio,
the output contains AAC stereo with silence where audio is absent
or shorter than its segment. The durable job reviews both sources
and the joined clip under the installed safety policy.

```bash
image-tools video join first.mp4 --next second.webm --params '{"width":1280,"height":720,"fps":24}'
```

## Analyze a local clip

`POST /api/v1/video/analyze` returns a JSON report with the source dimensions,
duration, video and audio codecs, average frame rate, and frame count when
available. Submit one to twelve increasing `timestamps_ms`. The report applies
the image quality assessment to the first displayed frame at or after each
requested position. It includes sharpness, brightness, contrast, exposure and
the perceptual hash used by image duplicate detection. The distance between
successive sampled hashes measures structural change on that interval. Small
distances can also occur during deliberate holds or slow motion.
The sharpness measurement is Laplacian variance and can rise with added grain.

```sh
image-tools video analyze input.mp4 --params '{"timestamps_ms":[0,1000,2000]}'
image-tools jobs wait "$JOB_ID"
image-tools jobs download "$JOB_ID" --out report.json
```

Set `all_frames` to `true` in place of `timestamps_ms` to summarize up to 9,000
frames in display order. The report contains only metadata and aggregate numbers.
It records mean sharpness, brightness and contrast, counts of soft and
poorly exposed frames, and the largest adjacent changes in brightness and
structure. Measurements use an analysis canvas capped at 384 pixels on the
long edge. Compare clips at the same analysis dimensions. Cuts, camera motion,
and changes in light can also raise adjacent change scores.

```sh
image-tools video analyze input.mp4 --params '{"all_frames":true}'
```

For a matched comparison, align the two clips before submission. The
decoder pairs frames in display order without timestamp resampling.
Both clips must have known, equal average frame rates, the same decoded frame
count and analysis geometry, and matching FFprobe best-effort frame presentation
times within one millisecond after each clip's first frame. This checks
variable-rate schedules without resampling, but does not check audio
synchronization or prove semantic alignment. The timestamp check probes every
frame in both clips before pixel
comparison, adding decoding work.
The report adds whole-clip mean and worst-frame RGB error, mean squared RGB
error, RGB PSNR, the fraction of pixels with a channel difference greater
than 25, and the mean and worst transition in adjacent-frame luma change.
The worst transition is a spatial mean on the analysis canvas, with the
zero-based index of its later frame; the index is omitted for a single frame.
The report also records the worst local transition as a mean over the most
affected cell in an 8×8 analysis-canvas grid, including its frame index and
cell rectangle. This can reveal localized changes diluted by a whole-frame
mean; defects smaller than a cell can still be diluted, and intended motion
or edits can raise either score.
PSNR is
calculated from all channels and frames on the capped analysis canvas. When
the decoded frames are identical, squared error is zero and the infinite PSNR
is omitted from JSON. The report contains aggregate numbers only.
A larger value can reflect a desired edit as well as an artifact. Evaluate
it alongside a known reference and the intended change.

```bash
image-tools video analyze edited.mp4 --next reference.mp4 --params '{"all_frames":true,"compare_reference":true}'
```

## Read on-screen text

`POST /api/v1/video/ocr` accepts a `params` JSON part with one to twelve
increasing `timestamps_ms`, followed by the video `file` part. Include the
`Idempotency-Key` header. The job holds one lease for the selected image OCR
model across the clip. Each entry reports the recognized text and language
when available. Backends that return word or region boxes also include
confidence and `bounds` in x, y, width, height order in the displayed frame.
Set `max_detector_side` between 640 and 3072 to limit the PaddleOCR detector
pyramid when the visible text is large enough. PaddleOCR batches the sampled
frames in a single worker. Detector caps up to 1280 can use CUDA with a
4 GiB lease on a compatible device. If capacity is unavailable or GPU memory
allocation fails, the job uses the admitted CPU budget. Tesseract reads each
frame at its original size.

```sh
image-tools video ocr input.mp4 --params '{"timestamps_ms":[0,1000,2000]}'
image-tools jobs wait "$JOB_ID"
image-tools jobs download "$JOB_ID" --out text.json
```

## Extract stills and contact sheets

`POST /api/v1/video/stills` accepts the same multipart fields and idempotency
header as edits. Each timestamp selects the first displayed frame at or after
the requested position. Submit one timestamp for a still or up to twelve
increasing timestamps for a contact sheet. The tiles preserve aspect ratio
inside a black canvas. The default tile is 480×270 and the default layout uses
up to three columns.

```sh
image-tools video stills input.mp4 --params '{"timestamps_ms":[0,1000,2000],"columns":3}'
image-tools jobs wait "$JOB_ID"
image-tools jobs download "$JOB_ID" --out stills.png
```

## Export a looping animation

Use `POST /api/v1/video/export-animation` or the CLI to turn a short video
segment into a GIF or animated PNG. GIF uses a palette computed from the
selected frames. Animated PNG keeps full RGB color. Both outputs are silent
and loop indefinitely. Select 250 ms to eight seconds and at most 96 frames.
The default canvas is 480×270 at 12 fps and preserves the source aspect ratio.

```sh
image-tools video export-animation input.mp4 --params '{"format":"gif","start_ms":500,"end_ms":2500}'
image-tools jobs wait "$JOB_ID"
image-tools jobs download "$JOB_ID" --out loop.gif
```

## Generate motion after a clip

Native models can declare their pinned runtime component roles. A two-stage
Wan model includes `high_noise_diffusion` alongside its main denoiser, text
encoder and video VAE. Its `video_sampling` profile supplies guidance,
flow shift and the high-noise step count. The optional
`high_noise_guidance_scale` selects a different guidance value for that expert;
when omitted, it uses `guidance_scale` explicitly. Install and execution both
check for the model's required runtime flags.

A `video_memory` profile can stream the denoiser from disk and keep the
text encoder in host RAM with `text_encoder_source: host`. The graph VRAM
budget sits below the job's brokered device allocation.

The `video_continue` capability conditions Wan VACE on the final nine frames
and appends 16 generated frames. The output follows the requested constant frame
rate from 8 to 24 fps, retains the source motion and audio, and pads audio
during the new segment. At 8 fps the generated segment adds two seconds.

The input can be up to 30 seconds with edges between 128 and 832 pixels. The
model conditions on an aspect-preserving working canvas with a 480-pixel
maximum edge and needs at least 128 pixels on each scaled edge. The deployment
must set `IMAGE_TOOLS_VIDEO_CONTINUATION_PROFILE` to a JSON object containing a
qualified `model_id`, for example `wan21-vace-13b`. This VACE profile needs an
admitted CUDA device. Source and result pass full clip review, and the caller
must affirm consent for everyone depicted.

```sh
image-tools video continue input.mp4 --params '{"prompt":"The orange paper boat drifts rightward in the same fixed shot.","fps":8,"seed":8221,"consent_affirmed":true}'
```

## Animate an image

The deployment selects an `image_to_video` model via
`IMAGE_TOOLS_IMAGE_TO_VIDEO_PROFILE`. With the CUDA VACE model, the result contains 25 silent frames at
the selected rate from 8 to 24 fps. Frame one comes from the uploaded still.
The remaining frames follow the prompt. The output fits within 480 pixels on
the longest edge, with each edge aligned to 16 pixels.

Supply a PNG, JPEG or WebP still up to 8 MiB. Affirm consent for everyone
depicted. The input still and entire result pass safety review.

The experimental `wan22-ti2v-5b-q8` profile also supports still animation
through the native GPU runtime. Select it explicitly with
`IMAGE_TOOLS_IMAGE_TO_VIDEO_PROFILE='{"model_id":"wan22-ti2v-5b-q8"}'`
and include `width`, `height`, `frames`, and `steps` in the parameters. For
example, an exploratory run used 832×480, 81 frames, 50 steps and 24 fps.
These settings can take many minutes and are not a quality guarantee. The
model profile controls admission and limits; frame scratch space is reserved
as an estimate rather than a filesystem quota. VACE profiles reject the native
settings instead of ignoring them. This model remains experimental and is not
an automatically selected default.

```sh
image-tools video animate boat.png --params '{"prompt":"The orange paper boat drifts rightward, with ripples behind it.","fps":8,"seed":8221,"consent_affirmed":true}'
```

## Model-based deblur candidate

Set `IMAGE_TOOLS_VIDEO_DEBLUR_PROFILE` to a JSON object such as
`{"model_id":"nafnet"}` to enable `POST /api/v1/video/deblur`. Send a
multipart `params` part containing `{"fps":8}` followed by the video `file`
part, with an `Idempotency-Key` header. The configured ONNX model must be
allowed by the model rights and local admission policies. The current ONNX
deblur operation is CPU-only until its GPU path is qualified; the presence of
a CUDA device alone does not qualify it.

The request accepts 1–24 fps, up to 96 processed frames, and a canvas no larger
than 1280 pixels on an edge or 720p by area. Audio is retained. This candidate
applies the image model independently to each frame, so motion flicker and
visual quality need evaluation; it is not a temporal deblur model or a qualified
default. Public deployments review the source and result under the configured
safety policy. Model-based deblur jobs have a four-hour execution limit on all
deployment tiers; slower machines can still exceed it.

## Track a cutout or mask

Set `IMAGE_TOOLS_VIDEO_SEGMENT_PROFILE` to a JSON object with a qualified SAM2
model such as `sam-2.1-tiny`. Place one to eight points on the first frame in
normalized coordinates. Omit `negative` to select foreground or set it to
`true` to exclude a region. The local SAM2 worker propagates that selection
through the clip. CPU remains available when a compatible GPU or lease is
unavailable.

Mask mode produces a silent black-and-white MP4. Cutout mode uses a solid
color or an uploaded background. Recolor mode applies an RGB hex `color` to the tracked region
while preserving the original texture. Set `tone` to `match_midtone` to bring
a dark garment closer to a light reference color. The default
`preserve_shadows` keeps deeper shadows and highlights.

Cutout and recolor retain source audio. All modes accept up to 96 frames at
the selected rate and a canvas up to 720p by area. The decoder enforces the
frame limit even when container metadata understates the duration.

```sh
image-tools video segment boat.mp4 --params '{"fps":8,"mode":"cutout","background":"#07111c","points":[{"x":0.32,"y":0.60},{"x":0.495,"y":0.69,"negative":true}]}'
```

To replace the background, set `use_background_image` with `mode: cutout`
when using an attached PNG, JPEG, or WebP still. The frame keeps its original
canvas. The plate fills that canvas with a center crop and transparent parts
of the plate appear black. The cutout uses the tracker confidence to soften
the contour. Public deployments review the plate along with the source and
result clips. The source audio stays with the composite.

```sh
image-tools video segment take.mp4 --background studio.jpg --params '{"fps":12,"mode":"cutout","use_background_image":true,"points":[{"x":0.50,"y":0.45},{"x":0.08,"y":0.20,"negative":true}]}'
```

For REST, place `background` after `params` and `file` in the multipart
request. It shares the 8 MiB and raster limits with video overlay attachments.

## Encode a prepared scene

The parallax operation renders a lossless PNG sequence from prepared depth
plates and two camera poses. Submit its ZIP to the video assembler for an H.264
MP4 at the original frame rate. Every PNG is checked against the ordered
manifest and its SHA-256 checksum as it streams to the encoder.

```sh
image-tools video assemble movement.zip --operation-id movement-mp4-v1
image-tools jobs wait "$JOB_ID"
image-tools jobs download "$JOB_ID" --out movement.mp4
```

The REST route is `POST /api/v1/video/assemble`. Send the `params` multipart
field as `{}`, followed by the ZIP in `file`, with an `Idempotency-Key`
header. The resulting clip is silent and preserves sequence order and timing.
Public deployments review the full sequence and resulting clip.

## Hair and upper-clothing appearance

Set `IMAGE_TOOLS_VIDEO_APPEARANCE_PROFILE` to a JSON object with the qualified
SegFormer registry `model_id` and `minimum_iou` in (0, 1]. The setting controls
how much successive detected region boxes must overlap. Use a continuous shot
with one clearly visible person. The optional `appearance_method` setting can
choose `texture` or `color`. Color transfer preserves original texture and
shading while using the reference's color.

```sh
image-tools video appearance target.mp4 --reference reference.png   --parts hair,upper-clothes --consent-affirmed --fps 24
```

The REST route is `POST /api/v1/video/appearance`. Send `params`, `file`, and
`reference` parts in that order. The JSON parameters are `fps`,
`consent_affirmed`, and `parts` (an array containing `hair`, `upper-clothes`,
or both). The route uses the same model rights, consent audit, clip review and
download lifecycle as face swap. Both methods work within the detected
silhouette and preserve small gaps identified by the parser. Fine hair and
folded collars can leave visible edges.

### Reference-guided shape and clothing

The optional VACE profile adds a temporal generator to the SegFormer parser.
Set `IMAGE_TOOLS_VIDEO_APPEARANCE_PROFILE` to
`{"model_id":"segformer-b2-clothes","minimum_iou":0.3,"appearance_method":"vace","appearance_generator_id":"wan21-vace-13b"}`.

```sh
image-tools video appearance target.mp4 --reference reference.png --parts hair,upper-clothes --consent-affirmed --fps 8 --prompt 'Short side-parted auburn hair and an ivory ribbed knit sweater'
```

This profile accepts up to 25 processed frames. It runs the text encoder and
semantic parser on CPU and generates within the tracked masks on an admitted
CUDA device. The parser reads the original frame and projects its labels onto
the generator raster. The masks can extend into nearby detected background to
allow silhouette changes. They exclude other detected labels, including faces.
Its opt-in model snapshot is about 19 GB. Temporary VRAM contention
waits for a lease. Use the color or texture profile for longer clips or CPU
execution. The generative path applies strict clip review before publishing.

## Local Wan text-to-video generation

Set `IMAGE_TOOLS_VIDEO_GENERATION_PROFILE` to
`{"model_id":"wan21-t2v-13b-q8"}` for the 480p profile. The Q4 model uses a
smaller diffusion checkpoint and has a measured CPU preview route. Both use
checksum-pinned model assets. Install the selected model through
`image-tools models install` or allow the job to acquire it under the configured
storage policy.

The host needs FFmpeg and FFprobe. CPU previews use `sd` with video support.
GPU execution uses `sd-gpu`. Linux uses Vulkan with `vulkaninfo` for device binding.
Windows uses CUDA. The broker grants the physical device used for diffusion and
tiled decoding. Text encoding uses CPU.

```sh
image-tools video generate --params '{"prompt":"an orange paper boat drifts across a quiet blue pond","width":832,"height":480,"frames":49,"fps":16,"steps":30,"seed":9051}'
```

The API accepts the same JSON at `POST /api/v1/video/generate` with an
`Idempotency-Key` header. Dimensions must be multiples of 16 between the
128-pixel minimum edge and the 832×480 or 480×832 maximum canvas. The default
Wan envelope accepts 5 through 49 frames in increments of four, 4 through 30
fps and 1 through 30 steps. A model may declare a smaller or larger bounded
`video_limits` profile; extended profiles require a GPU-only model.

When video generation is configured, a request may include `model_id` to
select another registered generation model. The selected model is retained in
the durable job and remains subject to its enabled status, rights, hardware,
installation, admission, and output-review checks. Omitting it uses the
configured profile.

The opt-in `wan22-ti2v-5b-q8` profile accepts up to 81 frames and 50 steps,
and declares 14 GiB VRAM and 20 GiB model RAM. One 832×480, 81-frame research
run produced visible motion, but quality and fit have not been qualified across
prompts or platforms. The conversion and companion license lineage remain
unverified in the catalog; the shared rights policy decides whether the
current deployment may use it. It is not a default. The job reserves an
additional 16 MiB per requested frame for native intermediate files; this is
an admission estimate, not a hard disk quota on the native process.

For CPU-capable profiles, up to 384×384 and 33 frames, a job can run on CPU when GPU capacity is
unavailable. Larger requests require a compatible GPU and wait when capacity
is temporarily unavailable. Every output frame passes review before the
job publishes a silent H.264 MP4.

## LTX text-to-video with audio

The local LTX 2.3 Distilled 22B profile renders synchronized audio and video
on the Linux Vulkan runtime. Select it with
`IMAGE_TOOLS_VIDEO_GENERATION_PROFILE='{"model_id":"ltx23-distilled-22b-q4"}'`.
The model uses a pinned 24 GiB weight bundle with the Gemma 3 text encoder.
The existing GPU capacity broker admits 11 GiB of device memory, and the
runner uses CPU-backed layer streaming. Requests wait for an available
device when the broker reports capacity pressure.

Use dimensions divisible by 32 within 640×384 or 384×640, 24 fps, eight steps
and 9 to 49 frames in increments of eight. Use a positive prompt. The model
registry evaluates the LTX Community License and records the Gemma terms.

```sh
image-tools video generate --params '{"prompt":"Steady side-on shot of a cyclist passing a brick wall from left to right","width":640,"height":384,"frames":49,"fps":24,"steps":8,"seed":56103}'
```

## Temporary media and capacity

Video jobs stage temporary media in private, attempt-named directories under the output reservation root. Normal completion removes the directory before settling its disk receipt. On Linux hosts where both machine and boot IDs are available, new jobs mark their scratch before staging media and, before the next video job reserves space, remove marked video scratch from a previous boot on the same machine. Current-boot, unmarked, malformed and other-machine directories are retained. Same-boot crashes and legacy scratch require separate inspection. This recovery does not settle disk receipts and does not run until another video job starts. On platforms without those IDs, only normal-exit cleanup is automatic.

When a modeled video sidecar receives a GPU lease, the granted byte budget travels with its device-bound execution context. Sidecars that use the shared Diffusers placement helper use this budget as a planning ceiling in addition to observed free VRAM. The native streamed video runtime independently validates its graph budget against its declared lease. Neither mechanism proves actual peak allocations stay within estimates. GPU validation and per-operation CPU fallback must be qualified on the target runtime.

For CPU-capable face/appearance and segmentation profiles, a GPU allocation error after admission can trigger one CPU retry. The worker and encoder must have stopped, partial output and frame scratch cleanup must be verified, and the GPU lease must be released before retrying under the existing CPU/RAM admission. Source review and consent are not repeated. GPU-required generation and VACE profiles do not take this fallback. The job reports `modeled_cpu_retry=gpu_out_of_memory`. Live accelerator fault-injection remains necessary to qualify this path on a given platform.

## Record a local research run

For local research runs, `scripts/record-video-experiment.py` writes a receipt
and separate process logs in a new private directory below a chosen persistent
root. It hashes declared inputs before launch and after execution, records an
unfinished run, and hashes declared artifacts after a successful exit. Here is a local run with an explicit output path.

```sh
python3 scripts/record-video-experiment.py --root "$EXPERIMENT_ROOT" --input /path/to/input.mp4 \
  --artifact result.mp4 -- ffmpeg -i /path/to/input.mp4 result.mp4
```

Choose a mounted, persistent root with enough reserved space. The recorder
rejects the system temporary directory but cannot prove that another mount is
persistent. It records command arguments, so do not put secrets in them. It
does not reserve compute or disk, decode output, review content, or resume a
sampler checkpoint. Use the normal capacity and safety controls and perform
the quality checks appropriate to the experiment.

`python3 scripts/record-video-experiment.py --inspect /path/to/receipt.json`
classifies a receipt without modifying it. New receipts include the recorder's
boot and process identity on supported Linux hosts. A previous-boot receipt is
reported as interrupted. A recorder no longer observed on the current boot
does not prove its child process stopped. Older receipts and platforms without
a reliable identity are reported as unknown.
