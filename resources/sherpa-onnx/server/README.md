# sherpa-onnx native audio server prototype

This directory contains the resource-local HTTP adapter required to keep
sherpa-onnx cgo out of scenarios and the control plane. It is deliberately
tagged `sherpa_onnx`; the same implementation is selected for cgo builds on
Linux, macOS, and Windows, while non-cgo builds fail closed.

The native engine is built against the official sherpa-onnx C API. A Linux
qualification build uses the extracted upstream runtime like this:

```bash
CGO_CFLAGS="-I$SHERPA_ROOT/include" \
CGO_LDFLAGS="-L$SHERPA_ROOT/lib" \
GOWORK=off go test -tags sherpa_onnx ./...
```

To produce the deployable tree on a matching native host, use the resource
bundle target instead of copying the executable by hand:

```bash
ROOT=/path/to/extracted/sherpa-onnx-v1.13.2-linux-x64-shared \
OUT=/tmp/sherpa-bundle-linux-amd64 \
make -C .. bundle-native-linux-amd64
```

The resulting `server/sherpa-onnx-server` uses the adjacent `lib/` tree via a
relative loader path. The release boundary must checksum and sign that whole
tree, including every shared runtime library.

The qualification inputs were immutable release assets: sherpa-onnx
`v1.13.2` Linux x64 shared runtime SHA-256
`1ef6741535f7af4d69e394fd440a807108036d26ed4f542660191019da5c0daa`, and
Kokoro v1.0 int8 model archive SHA-256
`75654a84864be26f345f020f4070c2c019e96dd1b7f9bf6e2ffd59efac6aa5a3`.
The same release also publishes full macOS arm64 and Windows x64 shared
runtimes (respectively
`50c5c04d93113602432a13454d6bf8e5d2624206b985fbd0dd4698454ae6c509` and
`55f31de3977e8d80178cbcf1a70c673ce46c64e7ee5725a3ff30e6df2e26e126`), but
this checkout has not yet produced or signed the corresponding Vrooli server
artifacts.

The server exposes the existing `/v1/audio/voices` and
`/v1/audio/speech` routes and preserves the legacy Kokoro v1.0 voice IDs. It
encodes the native 24 kHz float PCM as WAV directly and uses the configured
`SHERPA_ONNX_FFMPEG` executable for MP3, Opus, and FLAC. `ffmpeg` is therefore
a required host tool for the full response-format contract; the resource
fails closed for compressed output when it is unavailable. Signed per-platform
server artifacts are still required before this native resource can be
promoted on additional targets.

## Speaker verification

`POST /v1/verify` verifies one enrolled profile. `POST /v1/verify-batch`
accepts one multipart `audio` upload, the optional unary `threshold`, and
`profile_ids` as an ordered JSON array of 2 to 32 strings. The batch decodes
and trims the audio once and computes one embedding when the audio contains
enough voiced speech. The same embedding is scored against each compatible
profile.

The response's `results` array matches the order and length of `profile_ids`,
including duplicates. Each non-null entry has the unary verification fields.
Blank, unsafe, and missing IDs produce null. A profile read failure or model
mismatch also produces null and an entry in the optional `errors` object
keyed by zero-based position. Each entry supplies the unary HTTP `status`,
`error`, and optional `code`. The request accepts up to 32 MiB of audio and
bounds decoded audio at the equivalent length of canonical 16 kHz PCM.

On CPU, the source-separation model and the speaker encoder can run at the
same time. Verification and extracted-stem scoring share a serial encoder.
Accelerators serialize the model operations on the shared device.
Readiness and model metadata remain available while a model runs.

## Streaming STT

The same adapter exposes `/v1/stream` as a bounded WebSocket endpoint. Clients
send a text `start` control message, canonical mono 16 kHz signed-16 PCM binary
frames, then a text `end` message. The server returns `ready`, `partial`,
`segment`, `processed`, and `done` frames using the stable Vrooli stream
contract. The Zipformer model is English-only and is configured through
`SHERPA_ONNX_STREAMING_MODEL_DIR`; its checksum-pinned data artifact is declared
in the parent resource manifest. Final segments pass through the separately
declared sherpa punctuation model, which restores punctuation and casing.
The runtime admits at most four concurrent streaming sessions by default;
`SHERPA_ONNX_STREAMING_MAX_SESSIONS` can set a value from 1 to 64. Excess
connections receive a WebSocket error before a decoder session is allocated.
The receive window holds eight outstanding PCM messages and an `end` message.
When the connection drops or the sender overruns that window, the decoder
stops between native decode calls and releases the session slot. An explicit
`end` on an open connection drains the submitted audio and sends the final
segment before `done`.
Separate CPU streams use the shared recognizer concurrently, while operations
on each individual stream remain ordered. The shared punctuation model stays
serialized, and non-CPU execution providers remain serialized until their
concurrency behavior is qualified. This boundary follows the pinned
[v1.13.2 multi-stream C API](https://github.com/k2-fsa/sherpa-onnx/blob/v1.13.2/sherpa-onnx/c-api/c-api.h)
and the upstream [maintainer concurrency guidance](https://github.com/k2-fsa/sherpa-onnx/discussions/980#discussioncomment-9709085).
The optional
`TestNativeStreamingParallelStreamsSmoke` compares two paced streams against
the direct-feed transcript path and is opt-in with the same model, fixture, and
expected-suffix environment variables as the other native smoke tests.

When running the optional native model smoke tests, set
`SHERPA_ONNX_STREAMING_MODEL_DIR`, `SHERPA_ONNX_STREAMING_TEST_WAV`, and
`SHERPA_ONNX_STREAMING_EXPECT_FINAL_SUFFIX`. The last value must contain the
expected final words of the fixture; the model and WebSocket smoke tests both
assert it, so a transcript that recognizes the start but drops its tail cannot
pass qualification. For the Kroko 2025 JFK fixture, the suffix is
`your country.`. The native implementation feeds a bounded silence tail before
marking input finished (default 1200 ms, configurable with
`SHERPA_ONNX_STREAMING_FINISH_TAIL_MS`) to allow the online decoder to emit
words whose acoustic evidence arrived at end-of-input. Set
`SHERPA_ONNX_STREAMING_PACE_MS=100` to deliver each 3200-byte PCM packet on a
100 ms cadence and report first-text wall time alongside the captured-audio
boundary. Leave it unset for the faster-than-realtime smoke. This is native
adapter timing evidence; it does not replace browser product-path latency or
corpus qualification.

## Offline batch STT

Set `SHERPA_ONNX_OFFLINE_MODEL_DIR` to the verified installed model subtree.
Set `SHERPA_ONNX_OFFLINE_MODEL_KIND` to `nemo_ctc` for a
`model.int8.onnx` graph or `transducer` for the three
`encoder.int8.onnx`, `decoder.int8.onnx`, and `joiner.int8.onnx` graphs.
Both layouts require `tokens.txt`. Set `SHERPA_ONNX_OFFLINE_FEATURE_DIM` to
the export's feature dimension, either 80 or 128. The current profile uses
greedy CPU decoding with four backend threads.

For a pinned launch, set `SHERPA_ONNX_OFFLINE_COMPOSITION_SHA256` to the
expected composition. A mismatch prevents the offline recognizer from loading.
Set `SHERPA_ONNX_TTS_ENABLED`, `SHERPA_ONNX_STREAMING_ENABLED`, and
`SHERPA_ONNX_SPEAKER_ENABLED` to `false` for an offline-only process.

`GET /healthz/offline-stt` reports the loaded composition digest.
`POST /v1/audio/transcriptions` accepts `application/octet-stream` containing
up to 15 seconds of 16 kHz mono signed 16-bit little-endian PCM. The response
contains `text` and `composition_sha256`. Audio Tools sends
`X-Sherpa-Composition-SHA256` and verifies the returned digest. The server
returns HTTP 412 for a mismatched request digest, HTTP 503 while a request
holds the decode slot, and HTTP 408 when a PCM upload exceeds the 30-second
read deadline. A native decode that has started holds its slot until the
native call returns.

Run the CTC and TDT synthetic checks with the matching native library:

```bash
make test-native ROOT=/path/to/extracted/sherpa-onnx
```

The tests load dependency-free fixtures from `testdata/`. Regenerate them with
`python3 testdata/generate_offline_asr.py`. Production model qualification
requires a separate run against the exact model and runtime package.
