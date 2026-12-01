# Audition narration delivery

From the repository root run:

```bash
python3 scenarios/audio-tools/scripts/audition-narration.py recipe.json takes
```

The script uses the Audio Tools CLI and FFmpeg. Supply ordered `lines` (a JSON object mapping line IDs to exact spoken copy) and a `variants` array. Each variant has an `id`, canonical `voice`, and `hypothesis`. Optional `delivery` entries keyed by line ID specify `speed` and `pause_ms`. Optional `adapter_voice` selects a stock backend voice for that call using `tier:provider=voice`, independently of saved settings. An `expect` object can require the actual `provider_id`, `model_id`, or `voice_used`. Set these when a comparison depends on who actually synthesized the audio.

The result is a mono WAV per variant at 24 kHz and a `takes.json` receipt with line timing and provider traces. Synthesis is reused for identical inputs within a batch. The pause is added after the provider's audio for each line, including any tail already emitted by the provider. Keep the words fixed when testing delivery, compare at matched listening levels, and choose the take against the picture.

This workflow controls voice choice, line pace and silence. The preset recipe rejects unsupported delivery fields. Use the native-direction trial for natural-language emotion and prosody requests. Qualify that support with the same text in multiple requested deliveries and blind review of intelligibility, character consistency, and audible adherence before using it in production.

Use the [shared production workflow](../../../../tools/media-production/README.md#align-a-dry-take-and-mix-its-scene) to select individual lines from the audition, align captions, and render a scene with separate dialogue and background stems.

To audition a single backend voice:

```bash
audio-tools tts synthesize --text 'Which way will she turn?' \
  --adapter-voice local:kale-tts=owen --format wav --out take.wav --json --json-metadata-only
```

## Local native-direction trial

`scripts/audition-qwen-direction.py` is an experimental checkpoint qualification runner.
In an isolated environment with `qwen-tts==0.1.1`, pass a locally staged
Qwen3-TTS 1.7B CustomVoice checkpoint directory, a JSON recipe, and an output
directory. The recipe supplies optional `seed` and ordered `lines` with
`id`, `text`, and `direction`. Set a default recipe `speaker`, or set
`speaker` per line to audition several characters with one checkpoint load.
Set the same per-line `seed` when comparing two directions for identical text
and speaker. The aligner retains native direction and seed on selected lines.
For a specialist term, a line can also supply `pronunciations` as an object
mapping exact terms in its approved `text` to the spelling sent to synthesis,
such as `{"Langton's ant": "Lang-tun's ant"}`. The receipt records both forms
and the shared aligner uses the approved wording for captions. A term absent
from the approved line causes the audition to fail before model loading.
The checkpoint receives
direction separately from transcript text. The runner emits individual PCM
takes and a shared receipt with the speaker, timing, and audio hash for each
line. Compare direction variants at fixed text
and speaker. Use CPU BF16 where supported, or `--device cuda:0` when enough
GPU memory is available. Run with `PYTHONNOUSERSITE=1` when user-site
PyTorch extensions are incompatible with the environment.

This is a model trial seam. The shipping scenario provider chain continues
to use its catalog-backed routes. Promotion requires qualification across
speakers, instructions, latency, memory, and intelligibility.
