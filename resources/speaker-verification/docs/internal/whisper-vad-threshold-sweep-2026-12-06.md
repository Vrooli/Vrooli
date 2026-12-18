# Whispered enrollment VAD threshold sweep (2026-12-06)

## Finding

The enrollment VAD's default probability threshold was 0.25. On the retained
Hey Lemon whispered subset, it passed 13 of 16 clips through the existing
3-second voiced-audio guard. A six-point sweep found that 0.20 passed 14 of 16
while rejecting all 10 matched non-speech controls. Thresholds 0.10 and 0.15
passed all 16 whispered clips but also passed the 120 Hz hum control. The
default is therefore 0.20: it makes a measured enrollment improvement without
admitting any tested non-speech control. The minimum voiced duration remains
3 seconds.

| Silero threshold | Whisper enrollments admitted | Non-speech controls admitted |
|---:|---:|---:|
| 0.10 | 16 / 16 | 1 / 10 (120 Hz hum) |
| 0.15 | 16 / 16 | 1 / 10 (120 Hz hum) |
| **0.20 (selected)** | **14 / 16** | **0 / 10** |
| 0.25 (previous) | 13 / 16 | 0 / 10 |
| 0.30 | 12 / 16 | 0 / 10 |
| 0.35 | 11 / 16 | 0 / 10 |

At 0.20, the two whispered clips still below the enrollment floor are
`043-slack-whisper.wav` (2.416 voiced seconds) and
`108-claude-code-whisper.wav` (2.576 seconds). This change does not solve all
whispered enrollment failures and does not change speech-to-text recognition.
It is a single-reader diagnostic with only 10 non-speech controls, not broad
VAD or speaker-verification qualification.

## Measurement method and provenance

The sweep used the exact `SileroVAD.trim` implementation in
`server/vad.py`, the resource artifact's Python, Torch, torchaudio, and Silero
package, and the production WAV downmix/resample behavior from `server.py`. It
loaded one Silero model and evaluated each clip at each threshold. An
enrollment was counted as admitted only when returned voiced duration was at
least the configured 3-second minimum; the sweep itself created no profiles
and computed no speaker embeddings.

- Whisper data: Hey Lemon Computing, `streaming-dictation-asr`, revision
  `1aa347ee84acd5f8c83e8d0e23532c2e170062b6`, CC BY 4.0; 16 whispered WAVs.
- Whisper import manifest SHA-256:
  `9c6ee36b38080d75280f5bc4292d0dc453a7080b9c2c69f6b4c85ae4deacde5b`.
- Non-speech manifest SHA-256:
  `11678e69e9cc03287e6c43a5a7b5fc063a7ed008fe19fee3ae7834fcdb276434`.
- Candidate runtime: two owner-built isolated candidates had identical digest
  `425d1c502e156a42be47dc9ee0651186fd18028620a0c3a1b769544588065567` and
  identical input hashes. The canonical runtime/wheel locks were preserved.
  The acquired artifact declares the existing Apache-2.0 application license
  and retains upstream CPython PSF-2.0, SpeechBrain, PyTorch, and dependency
  licenses from the resource manifest.
- Served runtime after lifecycle install/restart: version
  `2026.12.06-silero-vad-020`, digest
  `425d1c502e156a42be47dc9ee0651186fd18028620a0c3a1b769544588065567`,
  `/v1/info` `vad_threshold: 0.2`, `min_enroll_voiced_seconds: 3.0`, Silero
  5.1.2, Torch 2.8.0+cu126, torchaudio 2.8.0+cu126. Resource status reported
  `healthy`, `serving: true`, `artifact_verification: verified`, CUDA mode,
  and running version equal to declared/staged version.
- Endpoint smoke: posted `075-notion-whisper.wav` (SHA-256
  `b2a9ce8340e810ecca527752a817f0b095c33ae75415088a6f17f9a806e4368a`) to
  `/v1/profiles`; it was enrolled with 4.504 voiced seconds and HTTP 200.
  Posting the retained 120 Hz hum control (SHA-256
  `ea99cc048b64610dad907e013e591abaf12f9d388ff78599b79dff77a39fe437`)
  returned HTTP 422, `insufficient voiced audio`, 0 voiced seconds. The
  temporary smoke profile was then deleted with HTTP 200.
- The report JSON (clip ids, digests, per-clip voiced durations, and aggregate
  counts) is retained at
  `/home/matthalloran8/.vrooli/plan-artifacts/audio-tools-portable-voice-development/data/hey-lemon-nonspeech-diagnostic/vad-silero-threshold-sweep-20261206.json`
  with SHA-256 `221a71a32e61b02d11acc3d99283cd824c33d9686901e6ce51a29b9e54288172`.
- The exact post-install resource status, `/v1/info`, endpoint smoke responses,
  and both candidate receipts are retained at
  `/home/matthalloran8/.vrooli/plan-artifacts/audio-tools-portable-voice-development/data/hey-lemon-nonspeech-diagnostic/vad-silero-runtime-and-enrollment-20261206.json`
  with SHA-256 `067fe36c5a0f008ab913bd5911b3b33b2894a426797ee2be538186c72014dd68`.
- Prior artifact for recovery: version `2026.12.05-silero-vad-025-info`, digest
  `23f4c111bf1feb25fed158e351c84efa18123477f97abc9404830030f1ea3377`. Restore
  that version and digest in both artifact pin fields in `resource.json`, then
  run `vrooli resource install speaker-verification` and
  `vrooli resource restart speaker-verification`; the verified prior artifact
  remains cached locally.

Re-run with the resource artifact runtime and the retained source files:

```bash
ARTIFACT_ROOT="$HOME/.vrooli/artifacts/speaker-verification/2026.12.06-silero-vad-020/speaker-verification_linux_amd64"
DATA_ROOT="$HOME/.vrooli/plan-artifacts/audio-tools-portable-voice-development/data"
PYTHONDONTWRITEBYTECODE=1 PYTHONPATH="$ARTIFACT_ROOT/wheels" \
  "$ARTIFACT_ROOT/runtime/bin/python" \
  resources/speaker-verification/test/measure_vad_threshold_sweep.py \
  --whisper-dir "$DATA_ROOT/hey-lemon-streaming-dictation-asr/data/en-dictation-whisper" \
  --source-manifest "$DATA_ROOT/hey-lemon-streaming-dictation-asr/audio-tools-import/audio-tools-stress-import-manifest.json" \
  --nonspeech-manifest "$DATA_ROOT/hey-lemon-nonspeech-diagnostic/manifest.json"
```

The measured improvement is limited to VAD-based speaker-profile enrollment.
It does not change transcription accuracy, noise separation, or diarization.
