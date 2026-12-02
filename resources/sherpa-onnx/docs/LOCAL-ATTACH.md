# Local attach runbook (Linux amd64)

This runbook runs the source-built sherpa-onnx adapter **outside** Vrooli's
managed lifecycle and attaches Audio Tools to it. It is the supported path
until a signed release artifact is published; `vrooli resource start
sherpa-onnx` still reports `unsupported on linux` by design.

Audio Tools accepts this mode explicitly: when the control plane does not own a
resource, the provider health probe is the serviceability truth and the engine
selection reason identifies the externally managed attachment.

## 1. Fetch the pinned runtime and selected model data

```bash
mkdir -p /tmp/sherpa-root
archive=/tmp/sherpa-onnx-v1.13.2-linux-x64-shared.tar.bz2
curl --fail --silent --show-error --location \
  https://github.com/k2-fsa/sherpa-onnx/releases/download/v1.13.2/sherpa-onnx-v1.13.2-linux-x64-shared.tar.bz2 \
  -o "$archive" &&
printf '%s  %s\n' 1ef6741535f7af4d69e394fd440a807108036d26ed4f542660191019da5c0daa "$archive" |
  sha256sum --check &&
tar -xjf "$archive" -C /tmp/sherpa-root --strip-components=1

vrooli resource acquisition data sherpa-onnx --group streaming-zipformer-en-2023-06-26
```

The 2023 Zipformer is the runtime default. It uses ~310 MB and is packaged
under Apache-2.0 with a CC-BY-4.0 LibriSpeech training corpus. Kroko 2025 is
an on-demand local alternative (68 MB, CC-BY-SA-4.0). The adapter supports
its generic encoder, decoder and joiner filenames. The streaming finalizer
feeds a bounded 1.2 s silent tail to preserve the last decoded words.

The 20M English Zipformer also matches the online recognizer contract. Acquire
it as a separate on-demand group with
`vrooli resource acquisition data sherpa-onnx --group streaming-zipformer-en-20m-2023-02-17`.
The archive SHA-256 is
`9c559283e8498d3fe95913c79ca1cb454bb26281ac2b102b41306c7d752765d9`. Set
`SHERPA_ONNX_STREAMING_MODEL_DIR` to its extracted directory and
`SHERPA_ONNX_STREAMING_MODEL_TYPE=auto` to use it; the adapter automatically
chooses the int8 encoder and joiner and fp32 decoder. In the native smoke test
on `quality_speech.wav`, this checkpoint emitted only `S.` (load 0.82 s,
streaming inference 30 ms for 1.96 s audio). The upstream CLI produced the same
single token on the same fixture. This confirms model load, path selection,
and end-of-stream output for this fixture; it also records a poor lexical
result, with no general quality claim. The 310 MB model remains the default.

## 2. Build the adapter bundle

```bash
cd /path/to/Vrooli/resources/sherpa-onnx
make bundle-native-linux-amd64 ROOT=/tmp/sherpa-root OUT=/tmp/sherpa-bundle
```

The bundle contains `server/sherpa-onnx-server` and the adjacent `lib/` tree.
It is a local qualification artifact, not a signed release.

## 3. Run the streaming-only server

```bash
RESOURCE_LISTEN_ADDR=127.0.0.1:8881 \
RESOURCE_DATA_DIR="$HOME/.local/share/vrooli/resources/sherpa-onnx" \
SHERPA_ONNX_TTS_ENABLED=false \
SHERPA_ONNX_SPEAKER_ENABLED=false \
SHERPA_ONNX_PROVIDER=cpu SHERPA_ONNX_THREADS=2 SHERPA_ONNX_FFMPEG=ffmpeg \
LD_LIBRARY_PATH=/tmp/sherpa-bundle/lib \
/tmp/sherpa-bundle/server/sherpa-onnx-server
```

Confirm readiness:

```bash
curl -s http://127.0.0.1:8881/healthz
# {"status":"ok","tts_model_loaded":false,"encoder_ready":true,"streaming_model_loaded":true,"speaker_model_loaded":false}
```

`/healthz/stt` checks only streaming STT. `/healthz/tts` checks the optional
Kokoro route, including its output encoder. The general `/healthz` is ready when
at least one model-backed capability is loaded.

`/healthz` is the health route. `/ready` exists only when the speaker runtime
is configured.

## 4. Point Audio Tools at it

`scenarios/audio-tools/.vrooli/service.json` sets
`AUDIO_SHERPA_URL=http://localhost:8881`. If the scenario is already using this
endpoint, refresh provider health and check the engine table:

```bash
audio-tools health show --refresh
audio-tools stt engines --json
```

Expected: `sherpa-streaming` is `available` and selected with reason
`attached (provider health confirmed, lifecycle external)`. If a previous
operator pin selected Kyutai, clear it once:

```bash
audio-tools stt stream-config-set --engine sherpa-streaming
```

Stream a file:

```bash
audio-tools stt transcribe-stream --file /path/to/16k-or-any.wav
```

### Select the measured INT8 composition

The same Zipformer acquisition group contains the INT8 weights. For an
isolated attachment using the composition-aware adapter, set the three
overrides on the resource process. Keep the model directory, tokenizer, and
punctuation assets from the acquired group.

```bash
model_dir="$HOME/.local/share/vrooli/resources/sherpa-onnx/models/asr/sherpa-onnx-streaming-zipformer-en-2023-06-26"
export SHERPA_ONNX_STREAMING_ENCODER="$model_dir/encoder-epoch-99-avg-1-chunk-16-left-128.int8.onnx"
export SHERPA_ONNX_STREAMING_DECODER="$model_dir/decoder-epoch-99-avg-1-chunk-16-left-128.int8.onnx"
export SHERPA_ONNX_STREAMING_JOINER="$model_dir/joiner-epoch-99-avg-1-chunk-16-left-128.int8.onnx"
```

Set `AUDIO_SHERPA_MODEL_ID=sherpa-zipformer-en-2023-06-26-int8` on the
Audio Tools process. The catalog supplies the expected digest. The resource
hashes encoder, decoder, joiner, tokens, and punctuation files by role at
startup. Audio Tools verifies the digest at `/healthz/stt` and again on every
resource WebSocket before sending PCM. An unmatched or unreported digest
leaves this candidate unavailable. INT8 has an explicit candidate record and
requires signed acquisition and supported device receipts for promotion.

## 5. Optional: Kokoro TTS, speaker verification, Kroko, and Kale

- **Kokoro TTS**: the optional `kokoro-multi-lang-v1-0` group currently has a pinned download checksum that differs from the publisher's asset. Fresh acquisition is pending verification of the replacement archive and installed tree. An existing compatible installation can run with `SHERPA_ONNX_TTS_ENABLED=true`. The default English frontend expects `model.int8.onnx`, `voices.bin`, `tokens.txt`, `lexicon-us-en.txt`, and the `espeak-ng-data` directory under `models/kokoro/kokoro-int8-multi-lang-v1_0`. Audio Tools' normal Kale/Kokoro selection uses separate local provider resources.
- **Speaker verification**: acquire `vrooli resource acquisition data sherpa-onnx --group speaker-verification`, then run with the profile directory configured. The resource default loads this small active capability; the streaming-only attach command above disables it to keep that temporary test path minimal.

- **Kroko**: add `--group streaming-zipformer-kroko` to a data acquisition and
  point `SHERPA_ONNX_STREAMING_MODEL_DIR` at the extracted directory. The
  adapter detects its generic `encoder.onnx`, `decoder.onnx`, and `joiner.onnx`
  files automatically; explicit `SHERPA_ONNX_STREAMING_*` file paths still
  override discovery when needed. An explicit local Audio Tools binding uses
  `AUDIO_SHERPA_MODEL_ID=sherpa-zipformer-en-kroko-2025-08-06`. Its catalog
  digest covers the encoder, decoder, joiner, tokens and shared punctuation
  model. Audio Tools verifies the digest before forwarding PCM. The local
  accuracy screen found fewer word errors and slower first partials than the
  FP32 default. Commercial distribution remains subject to license review,
  and the default model stays FP32.
- **Kale TTS**: the adapter serves Kokoro-format ONNX models through
  `SHERPA_ONNX_MODEL_DIR`. When Kale publishes an export with the same front
  end, point this variable at the Kale model directory. Until then, Kale stays
  a candidate in the model registry with no shipped artifact.

## Why attach-only

The resource manifest deliberately claims no platform support until a signed
adapter artifact exists. Attach-only lets an operator qualify the adapter on
their own host without pretending the release boundary is complete. The
provider health probe is still required, so a dead server cannot remain
selectable.
