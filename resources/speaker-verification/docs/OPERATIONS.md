# Operations

`speaker-verification` is organized as a native `managed-service` resource. The
control plane composes a checksum-pinned CPython runtime, a hash-locked CPU or
CUDA wheel set, and the FastAPI server around SpeechBrain's ECAPA-TDNN model.

## Architecture Boundary

Keep responsibilities split cleanly:

- `resource.json` owns declarative lifecycle, acquisition, port, export, storage,
  and health metadata.
- `server/` owns the Python HTTP server and VAD source. The two lock files at the
  resource root own the CPU and CUDA wheel closures.
- `cli/` owns the binary entrypoint, wiring, and delegated command registration.
- `cli/internal/` owns Speaker Verification-specific Go logic that cannot be expressed through the manifest or shared control-plane packages.

Do not turn `cli/main.go` into the implementation surface. Keep native lifecycle
decisions in the manifest and shared managed-service control plane.

## Server Contract (load-bearing)

The HTTP contract in `server/server.py` is consumed byte-for-byte by the
audio-tools Go client
(`scenarios/audio-tools/api/internal/stt/pipeline/speaker_client.go`). Endpoint
paths, multipart field names (`profile_id`, `display_name`, `notes`,
`threshold`, `verify`, and the `audio` file field), and response JSON keys MUST
NOT drift. See [docs/API.md](API.md) and [docs/internal/SEAMS.md](internal/SEAMS.md).

## GPU vs CPU

The Linux amd64 artifact includes the CUDA wheel lock. Its managed backend
selects `SPEAKER_VERIFICATION_DEVICE=cuda` for a GPU launch. A fresh launch can
fall back to CPU if admission is refused. CPU placement sets
`SPEAKER_VERIFICATION_DEVICE=cpu` and `CUDA_VISIBLE_DEVICES=-1` so neither
the encoder nor the heavier separation model can discover an accelerator.
Inspect the serving device at `/v1/info` and the reservation with
`vrooli capacity list --owner speaker-verification --active`.

The [managed edge](../../../packages/capacity/activityedge/README.md) owns
the host endpoint. It checks admission before enrollment, verification or
extraction. Only a verified CPU placement may work without a GPU reservation.

The pinned CPU SepFormer model discards attention maps. The worker asks
PyTorch to omit those outputs and checks for caller disconnects between
layers. Other model names, revisions and GPU workers retain their normal
attention settings. When changing the model or runtime, compare the selected
audio, speaker decisions and transcription on identical recordings. Start
each recognizer comparison in a fresh process with the same input order.
Measure short streaming windows and complete uploads separately. Faster
uploads do not establish that a stream meets its 500 ms budget.

## Operator Checklist

- Keep ports, storage, native acquisition, and health checks declared in `resource.json`.
- Keep enrolled profiles in the declared, sensitive `profiles` directory.
- The first start downloads the ECAPA-TDNN weights during warmup. SpeechBrain saves model trees under `model-cache-native`, and model files can link to Hugging Face blobs under `model-cache/hf`. The owner inventory protects both trees pending version-pinned acquisition and an owner-fenced cleanup path.
- Keep both wheel locks hash-pinned and update them through the dependency governance workflow.
- Prefer shared `vrooli resource ...` lifecycle behavior before adding resource-local commands.

## Live Validation

Native acquisition and model download require network access:

```bash
vrooli resource install speaker-verification
resource-speaker-verification status
cd cli && RESOURCE_LIVE_TEST=1 go test ./... -run TestSpeakerVerificationLive
```

## Native worker regression tests

Run `make test-native` here with a verified local Linux runtime. It imports
the checkout against the installed wheels on CPU, uses scratch profile and
cache directories, and fails on skipped tests. This covers model revisions,
voice detection, cancellation, privacy and profile handling. Keep bytecode writes disabled
(`-B`) for any interpreter probe. Writing caches inside the pinned tree
changes its launch digest.

Run the [offline frame stability sweep](frame-stability.md) to check whether
shifting digital silence changes speaker decisions on pinned recordings.
