# Target-Speaker Extraction

Target-speaker extraction estimates **one enrolled speaker's waveform** from a
mixture with overlapping speech. Audio Tools uses `POST /v1/extract` as a
pre-recognition stage and checks the extracted candidate before replacing audio.

## Approach: separation + ECAPA target-selection

ECAPA-TDNN (the verification model) is an *identity* model — it produces an
embedding, it cannot split a mixture. Extraction therefore composes two steps:

1. **Source separation.** A pretrained SpeechBrain **SepFormer** splits the
   mixture into N candidate source waveforms.
2. **Target selection.** Each separated source is embedded with the *existing*
   ECAPA model and compared (cosine similarity) to the enrolled profile
   embedding. The best-matching source is returned as the cleaned audio, and its
   similarity is reported as `X-Speaker-Score`.

The extraction match header comes from this candidate-selection score. The
legacy `verify` form field is reserved, so sending it does not run the
speech-trimmed verification route. Audio Tools verifies the selected waveform
with `/v1/verify`, using the same profile and its configured policy threshold,
before it substitutes the waveform. An advisory request keeps the original
audio when the candidate fails that check and reports degraded extraction.
For an advisory batch upload using the measured ECAPA, Silero, and
SepFormer WSJ0-2Mix composition, Audio Tools can also keep the exact original
PCM when it independently passes verification for the same profile and its
verification score is at least 0.10 higher. The result reports
`speaker_extraction_disposition=original`. That comparison measures speaker
identity confidence. It does not establish that the original is free of other
voices. Strict filtering and streaming keep their existing behavior.

This reuses the embedding model already loaded for verification — no new
identity/conditioning model is required. Alternatives considered: VoiceFilter
and SpeakerBeam (d-vector/embedding-*conditioned* separation). They can be more
accurate for a known target but require a second model and tighter coupling;
separation + ECAPA-select was chosen for v1 because it is additive and reuses
ECAPA. The approach is swappable behind the `/v1/extract` contract.

## Model + sample rate

| Env | Default | Why |
|---|---|---|
| `SPEAKER_EXTRACTION_MODEL` | `speechbrain/sepformer-wsj02mix` | Published 2-speaker SepFormer checkpoint. |
| `SPEAKER_EXTRACTION_SAMPLE_RATE` | `8000` | The 2-speaker SepFormer checkpoints run at 8 kHz; the 16 kHz checkpoints are *enhancement* (single-source denoise), not separation. Audio is resampled 16k→8k for separation and each source 8k→16k for embedding/return. |
| `SPEAKER_EXTRACTION_MATCH_THRESHOLD` | `0.25` | `X-Speaker-Matched` is `score >= threshold`. |

## Compare offline CPU separators

Build one [pinned panel](frame-stability.md#pin-the-recordings) with separate
enrollment, target and outside recordings. Include clean speech and overlap.
For a streaming probe use 24,000 samples at 16 kHz. From the resource directory,
run the following with `panel` pointing to that manifest. The default uses
the local SepFormer snapshot.

```bash
runtime=$(vrooli resource status speaker-verification --json |
    jq -er '.resource | select(.artifact_verification == "verified") | .raw.artifact_path')
export PYTHONNOUSERSITE=1 PYTHONPATH="$runtime/wheels"
hf="$HOME/.local/share/vrooli/resources/speaker-verification/model-cache/hf"
"$runtime/runtime/bin/python" -B test/measure_separation.py "$panel" --hf-home "$hf"
```

For a second run, append `--conv-tasnet /path/to/conv_tasnet_base_libri2mix.pt`.
The [offline tool](../test/measure_separation.py) checks the SHA-256 of the
[TorchAudio weights](https://download.pytorch.org/torchaudio/models/conv_tasnet_base_libri2mix.pt)
before loading them. No model downloads, service calls or saved enrollment
changes occur. Both runs use the checkout's source ranking, duration floor
and verifier. Use the same `--threshold` and `--budget-ms` on both runs.

The JSON records model loading separately. `cold` measures first inference on
the first target. `rows` repeats it and measures all remaining probes. Each
time covers decoding the WAV, separating, selecting and rechecking the chosen
audio. `separated: null` means no source reached the selection cutoff.
`original` independently checks the mixture outside that time.
The default budget is 500 ms. A late match fails. Every target must match
after separation. Outside speech must be rejected on the original and must
never match on the selected audio. Exit 0 passes these checks, 1 reports a
miss and 2 reports an input or execution error. Check exact words, especially
negations, and field writes separately before considering any deployment.

## Remaining evaluation

The endpoint is fully implemented. What still needs a GPU + real two-speaker
audio (the "spike" the plan calls for) is **empirical tuning**:

- Which checkpoint (`sepformer-wsj02mix` vs `sepformer-libri2mix` vs a whamr
  variant) best isolates the target on real, reverberant, far-field audio.
- The right `SPEAKER_EXTRACTION_MATCH_THRESHOLD` (and whether to fall back to
  the original mixture below it).
- GPU vs CPU latency. SepFormer is heavier than ECAPA and CPU placement
  can add seconds per window. Confirm the serving device through `/v1/info`
  before comparing measurements.

## Known limitations (v1)

- **Fixed 2-source separation.** The default checkpoint assumes two speakers;
  3+ overlapping speakers are out of scope for v1.
- **Window buffering.** Audio Tools normally separates 1.5 s windows.
  The separate whole-segment experiment waits for complete speech spans.
- **Speaker-permutation across windows.** Independent per-window separation can
  swap which output index is the target; ECAPA-select per window mitigates this
  (it picks by identity, not index), but boundary artifacts are possible.
