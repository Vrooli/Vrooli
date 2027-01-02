# Speaker Verification API Reference

Complete API documentation for the Speaker Verification service, a thin FastAPI
wrapper around SpeechBrain's ECAPA-TDNN speaker-embedding model.

## Model

| Property | Value |
|---|---|
| Backend | `speechbrain` |
| Model | `speechbrain/spkrec-ecapa-voxceleb` |
| Architecture | ECAPA-TDNN (Emphasized Channel Attention, Propagation and Aggregation in TDNN) |
| Embedding dimension | **192** |
| Input sample rate | **16000 Hz** (mono) |
| Reported EER | 0.8% on VoxCeleb1-test (cleaned) |
| Verification | **Max** cosine similarity across all enrollment clips in the profile, vs. a caller-supplied threshold |
| Device | CUDA or CPU according to managed placement. Reported by `/v1/info` (`device`, `torch_version`, `cuda_available`). |

A profile is **one identity holding N labeled enrollment clips**; enroll appends
a clip with its own embedding. Both enroll and verify embed only the **voiced**
span of the clip (Silero VAD by default, automatic fallback to energy VAD when
the model load fails — see `SPEAKER_VAD`) and enforce a minimum voiced duration
(`SPEAKER_MIN_ENROLL_VOICED_SECONDS` / `SPEAKER_MIN_VERIFY_VOICED_SECONDS`).
The worker checks the measured duration before running ECAPA. Short clips
still report their voiced duration. Enrollment returns HTTP 422 and verification
returns `sufficient: false`. Audio exactly at the configured minimum qualifies.
Silero uses a 0.20 speech-probability threshold. A matched threshold sweep on
16 whispered and 10 non-speech clips admitted 14/16 whispered enrollments while
rejecting all 10 controls; 0.25 admitted 13/16, while 0.15 admitted all 16 but
also admitted a 120 Hz hum. The 3-second minimum voiced-duration guard remains
unchanged. This one-reader diagnostic is a narrow enrollment regression check,
not broad VAD qualification. See
[`internal/whisper-vad-threshold-sweep-2026-12-06.md`](internal/whisper-vad-threshold-sweep-2026-12-06.md)
for the retained measurements and reproduction command.
Embeddings are L2-normalized; the verify `score` is the **max** cosine across
the profile's clips, in `[-1, 1]` (in practice `[0, 1]`). A clip is `matched`
when `score >= threshold`.

**v0.4 dropped centroid aggregation.** Spectrally divergent enrollment clips
(whisper + normal, phone + laptop) pulled the centroid toward neutral and
depressed genuine scores. The max-over-clips score is mathematically dominated
by — and therefore strictly better than — the prior hybrid `max(centroid, best_clip)`
mode that it replaces. Profile JSON files written by older servers may still
carry a `centroid` field; it is silently dropped on next save.

At enrollment, each new clip is also scored against the strongest existing clip
in the same profile. A low **self-consistency** score (default threshold `0.5`,
overridable via `SPEAKER_SELF_CONSISTENCY_THRESHOLD`) sets
`self_consistency_warning: true` in the response so the caller can prompt the
user to re-record in matching conditions. The clip is stored either way — the
warning is informational. The first clip in a fresh profile has no
self-consistency to check; its score is reported as `-1.0` and the warning is
`false`.

## Base URL

```
http://localhost:11452
```

The host port is `11452` (in the AI-services `11xxx` range, declared in
`resources/speaker-verification/resource.json`).
The public edge reaches the private worker through a Unix bridge. Scenarios
receive the public URL as `SPEAKER_VERIFICATION_URL`. When GPU admission is
unavailable the edge returns HTTP 503 with `Retry-After` before inference.

## Audio Input

Upload fields accept any common audio container (WebM/Opus, WAV, MP3, FLAC, raw
PCM, ...). The server decodes via `torchaudio`, falling back to `ffmpeg` for
container formats torchaudio cannot read directly, then resamples to 16 kHz mono
before embedding. The audio-tools browser embed sends WebM/Opus, which is
handled by the ffmpeg path.

On CPU, detector initialization preserves the host's PyTorch thread limit
up to the two-core service budget. Check `torch_threads` on `/v1/info` after
warmup. This is the intra-op limit, not the number of admitted requests.

On CPU, enrollment and verification share one serial queue while extraction
uses a separate serial queue. Each queue admits up to four requests, including
the active one. Both queues share one speaker encoder and use it one at a
time. On other devices, all three operations share a serial queue with eight
slots. A full queue returns HTTP 503. Verification and extraction read the
current profile when the request reaches the model worker. A client that
disconnects in the queue skips inference. For both extraction endpoints,
the worker also checks for disconnects between SepFormer attention layers
and before encoding each separated source. It keeps the slot until the
active operation returns. Cancellation never returns a partial source.

The managed worker disables HTTP access logs because paths can contain
profile and clip identifiers. Match details stay in the caller's response.
Validation errors identify the field without echoing the rejected input.
Readiness and profile metadata remain available while model work runs. The
reported request duration includes time waiting for inference.

## Endpoints

### Readiness

**GET** `/ready`

Liveness/readiness probe used by the managed-service lifecycle.

```json
{
  "status": "ok",
  "model_loaded": true,
  "profile_store_ok": true,
  "temp_dir_ok": true
}
```

`/ready` returns HTTP 503 during model warmup or when either required storage
directory is unavailable. It returns HTTP 200 once the embedding model and voice
activity detector are loaded and both directories are writable. Queue
saturation does not change readiness.

### Info

**GET** `/v1/info`

Live clients using target separation can send `?prepare_extraction=true` on
their initial metadata request. After the reply, an idle CUDA worker can
start loading the separator while the client captures the first window.
Busy workers skip this hint. CPU workers and ordinary metadata reads leave
the separator unloaded until extraction. The response makes no readiness
promise for separation. Extraction still checks enrollment and retries the
normal load if necessary.

```json
{
  "backend": "speechbrain",
  "model": "speechbrain/spkrec-ecapa-voxceleb",
  "device": "cuda",
  "torch_version": "2.5.1+cu124",
  "cuda_available": true,
  "sample_rate": 16000,
  "version": "0.4.0",
  "embedding_dim": 192,
  "vad": "silero",
  "vad_model": "silero",
  "vad_threshold": 0.2,
  "score_agg": "max",
  "embed_denoise": false,
  "min_enroll_voiced_seconds": 3.0,
  "min_verify_voiced_seconds": 1.0,
  "self_consistency_threshold": 0.5,
  "default_threshold": 0.5,
  "extraction_model": "speechbrain/sepformer-wsj02mix",
  "stream_extraction_batch": true,
  "extraction_batch_max_total_samples": 1440000,
  "extraction_sample_rate": 8000,
  "extraction_match_threshold": 0.25
}
```

### List Profiles

**GET** `/v1/profiles`

```json
{
  "profiles": [
    {
      "id": "alice",
      "display_name": "Alice",
      "created_at": "2026-05-27T12:00:00+00:00",
      "updated_at": "2026-05-27T12:00:00+00:00",
      "model_name": "speechbrain/spkrec-ecapa-voxceleb",
      "embedding_dim": 192,
      "sample_rate": 16000,
      "clip_count": 2,
      "total_voiced_seconds": 7.8,
      "notes": "primary operator"
    }
  ],
  "count": 1
}
```

The raw 192-dim embedding is never returned; only metadata is surfaced.

### Enroll a Profile

**POST** `/v1/profiles` (`multipart/form-data`)

| Field | Type | Notes |
|---|---|---|
| `profile_id` | string | May be empty — the server generates a hex id |
| `display_name` | string | Optional human label |
| `notes` | string | Optional free-form metadata |
| `audio` | file | Enrollment audio clip (any common format) |

Computes the embedding, persists the profile to the profile-store volume, and
returns:

The enroll form also accepts a `label` field (the clip's condition, e.g.
`laptop-normal`). Each call APPENDS one clip. The response carries a
`self_consistency_score` (max cosine vs. existing clips, `-1.0` for the first
clip in a profile), the configured `self_consistency_threshold`, a
`self_consistency_warning` flag (true when the new clip diverges from the rest
of the profile), and the label/id of the best-matching existing clip:

```json
{
  "profile_id": "alice",
  "clip_id": "b763d90799e4465d8b40147176fa3b82",
  "label": "laptop-normal",
  "voiced_seconds": 4.0,
  "audio_seconds": 4.2,
  "clip_count": 2,
  "total_voiced_seconds": 8.0,
  "embedding_dim": 192,
  "sample_rate": 16000,
  "model_name": "speechbrain/spkrec-ecapa-voxceleb",
  "vad_model": "silero",
  "self_consistency_score": 0.78,
  "self_consistency_threshold": 0.5,
  "self_consistency_warning": false,
  "self_consistency_best_clip_id": "a1b2c3...",
  "self_consistency_best_clip_label": "laptop-whisper",
  "created_at": "2026-05-27T12:00:00+00:00"
}
```

A clip with less than `SPEAKER_MIN_ENROLL_VOICED_SECONDS` of voiced audio is
rejected with `422 {"error":"insufficient voiced audio","voiced_seconds":…}`.
Appending to an existing `profile_id` preserves the original `created_at`; a
clip whose `model_name` mismatches the profile's is rejected with `409`.

### Profile detail / clips

**GET** `/v1/profiles/{profile_id}` returns the profile metadata plus a `clips`
array (`clip_id`, `label`, `voiced_seconds`, `audio_seconds`,
`self_consistency_score`, `vad_model`, `created_at`, `embedding_dim`).
**GET** `/v1/profiles/{profile_id}/clips` returns just
`{profile_id, clips, count}`.

### Verify

**POST** `/v1/verify` (`multipart/form-data`)

| Field | Type | Notes |
|---|---|---|
| `profile_id` | string | Must reference an enrolled profile (404 if missing) |
| `threshold` | finite float string | Score threshold; `matched = score >= threshold` (default `0.5`) |
| `audio` | file | Clip to verify |

```json
{
  "profile_id": "alice",
  "matched": true,
  "score": 0.71,
  "threshold": 0.5,
  "sufficient": true,
  "voiced_seconds": 2.1,
  "audio_seconds": 2.5,
  "duration_ms": 134.2,
  "backend": "speechbrain",
  "model": "speechbrain/spkrec-ecapa-voxceleb",
  "score_agg": "max",
  "vad_model": "silero",
  "n_clips": 4,
  "best_clip_label": "laptop-normal",
  "best_clip_id": "b763d90799e4465d8b40147176fa3b82",
  "best_clip_score": 0.71
}
```

`score` and `best_clip_score` are identical — both are the max cosine across
the profile's clips. `best_clip_id` / `best_clip_label` identify which
enrollment clip won. `n_clips` counts enrollment clips with embeddings.
An empty profile cannot match, even at a threshold of zero.
`vad_model` is the detector that produced the voiced span (`silero`
when the model is loaded, `energy` when it fell back).

When the clip carries too little voiced audio, the response is still `200` but
`sufficient` is `false`, `score` is `0.0`, and `matched` is `false` — do not
treat the zero as a real low match.

### Verify against multiple profiles

**POST** `/v1/verify-batch` (`multipart/form-data`)

| Field | Type | Notes |
|---|---|---|
| `profile_ids` | JSON array encoded as a form string | 2–32 ordered string IDs, such as `["alice","bob","alice"]` |
| `threshold` | finite float string | Shared threshold for all profiles (default `0.5`) |
| `audio` | file | One clip shared by all comparisons |

The response is HTTP 200 with a `results` array of the same length and order
as `profile_ids`. Each entry contains the same fields as `/v1/verify`, or
`null` for an unknown profile or blank ID. Duplicate IDs retain their original
positions and receive the same result. Surrounding whitespace is ignored.
Nonblank IDs are limited to 250 UTF-8 bytes and cannot contain path separators
or NUL. Malformed arrays, invalid IDs or thresholds, empty audio, and decode
errors return HTTP 400. A full inference queue returns HTTP 503.

The resource reads profiles when the request begins inference and computes the
voiced embedding once. All non-null results share `sufficient`, `voiced_seconds`
and `audio_seconds`. Clients should discard a batch that disagrees about the
same audio. When every ID is missing or blank, it returns only nulls
without decoding or embedding audio. Each non-null entry's `duration_ms`
measures elapsed request work, including the shared inference.

### Shared separation for streams and uploads

When `/v1/info` advertises `stream_extraction_batch`, send a multipart POST to
`/v1/extract-batch` with `profile_ids` in the verification batch format and one
`audio` file. Older workers that advertise only this flag accept up to two
seconds. For longer recordings, check `extraction_batch_max_total_samples`.
Multiply the sample count after decoding to mono 16 kHz by the number of
requested IDs, including duplicate, blank and missing IDs. The current limit
of 1,440,000 permits 45 seconds for two profiles or 30 seconds for three.
The worker returns HTTP 400 before separation if the product exceeds the
limit. Use individual `/v1/extract` requests for longer recordings.

The worker separates the recording once and embeds each source once. The
ordered `results` array contains `null` for unavailable profiles. If all are
unavailable the worker skips decoding and inference. Every other entry
contains `profile_id`, `matched` and `audio`. Duplicate IDs share a decision.
Audio is base64-encoded mono 16 kHz signed 16-bit little-endian PCM for
matches and an empty string for nonmatches. Each candidate still requires
verification against the requested profile and policy threshold. The worker
retains no source audio or source embeddings across requests.

### Extract (Target-Speaker Extraction)

**POST** `/v1/extract` (`multipart/form-data`)

| Field | Type | Notes |
|---|---|---|
| `profile_id` | string | Enrolled profile to isolate against (required) |
| `verify` | `"true"`/`"false"` | Reserved; the body IS the cleaned audio |
| `audio` | file | The mixture to isolate the enrolled speaker from |

Target-speaker **extraction** isolates the enrolled speaker's voice from a
mixture (a second person, background speech). It is **source separation**
(SepFormer splits the mixture into candidate voices) **+ ECAPA target-selection**
(the separated source whose embedding best matches the enrolled profile is
returned). See [`extraction.md`](extraction.md) for the model choice and tuning.

**Response** — the cleaned audio as raw bytes, not JSON:

```
HTTP/1.1 200 OK
Content-Type: application/octet-stream
X-Speaker-Score: 0.842137          # cosine similarity of the selected source
X-Speaker-Matched: true            # score >= SPEAKER_EXTRACTION_MATCH_THRESHOLD
X-Duration-Ms: 1832.4
X-Audio-Seconds: 2.500

<16 kHz mono signed-16 little-endian PCM bytes>
```

`404` if the profile is unknown; `400` on empty/undecodable audio.

The separation model, its sample rate, and the match threshold are tunable via
the `SPEAKER_EXTRACTION_MODEL`, `SPEAKER_EXTRACTION_SAMPLE_RATE`, and
`SPEAKER_EXTRACTION_MATCH_THRESHOLD` environment variables.

### Delete a Clip

**DELETE** `/v1/profiles/{profile_id}/clips/{clip_id}`

Removes one clip from the profile. Deleting the last clip deletes the
(now-empty) profile. Returns
`200 {profile_id, clip_id, deleted_profile, clip_count, total_voiced_seconds}`,
or `404` when the profile or clip is unknown.

### Delete a Profile

**DELETE** `/v1/profiles/{profile_id}`

Returns `200 {}` on success, or `404 {"error": "profile not found"}` when the
profile does not exist.

## Persistence

- Profiles are stored one JSON file per `profile_id` under the
  `speaker_verification_profiles` volume (`/data/profiles` in-container).
- The HuggingFace model cache is mounted at `/data/model-cache` via the
  `speaker_verification_models` volume so weights are downloaded once.
