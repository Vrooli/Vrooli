# Operations

`kyutai-stt` is organized as a `managed-service` resource. The control plane
composes a checksum-pinned CPython runtime, governed wheels, and the reviewed
`server/server.py` source, then supervises it directly. Docker is not part of
the supported lifecycle.

## Architecture Boundary

Keep responsibilities split cleanly:

- `resource.json` owns declarative lifecycle, acquisition, model data, port,
  export, and health metadata.
- `server/server.py` owns the stable streaming contract implementation and
  `requirements.lock` owns its governed wheel set.
- `cli/` owns the binary entrypoint, wiring, and delegated command
  registration. Keep `cli/main.go` thin.
- `cli/internal/` owns Kyutai STT-specific Go logic that cannot be expressed
  through the manifest or shared control-plane packages.
  helpers, install) used by the shared control plane.

Do not turn `cli/main.go` into the implementation surface. Keep native lifecycle
decisions in the manifest and shared managed-service control plane.

## Hardware & VRAM

| Property | Value |
|---|---|
| GPU | NVIDIA CUDA required (RTX 40-series / Ada validated target) |
| Default model | `kyutai/stt-1b-en_fr` |
| Weights VRAM (bf16) | ~2–3 GB |
| Resident VRAM (with streaming buffers + CUDA context) | ~3–4 GB |
| Host GPU | RTX 4070 Ti SUPER, 16 GB (≈8 GB already used by other resources) |

The 1B model was chosen specifically because ~3–4 GB resident fits comfortably
in the remaining VRAM budget. The `kyutai/stt-2.6b-en` model (~6–8 GB, English
only, ~2.5 s delay) can be selected by setting `KYUTAI_STT_HF_REPO` but watch
the VRAM headroom against other resident resources.

The resource reserves 4096 MiB host RAM and 2 CPU cores. PyTorch intra-op
threads are capped at 2 (`KYUTAI_STT_CPU_THREADS`) and inter-op threads at 1
(`KYUTAI_STT_INTEROP_THREADS`); both limits are applied before Moshi imports or
model loading. CPU execution remains a fallback, not a production streaming
placement.

CPU execution is possible but **not** real-time and is unsupported for
production streaming; the resource warns and continues if no GPU is present.

## First-run model acquisition

On install/start the control plane acquires four model files from the pinned
Hugging Face commit into the resource-owned `${RESOURCE_DATA_DIR}` root. Each file is verified
by SHA-256 before the service starts. This is multi-GB and can take several
minutes; the service receives explicit local paths, so model loading is offline
after acquisition. The four pinned inputs total 2,363,190,059 bytes. The
service runs with `HF_HUB_OFFLINE=1` so the loader cannot start another
download into a Hugging Face cache. A 2400 MiB budget covers the data root
and checksum sidecars. An overage calls for an inventory of old model copies.
The managed files remain in place across restarts and placement changes.

Start the service from its owning host. A private agent runtime can be
removed with its run, so managed acquisition refuses data under that root.

The models are public; `KYUTAI_STT_HF_TOKEN` is optional and only needed to
avoid anonymous download rate limits.

## Ports & Environment Exports

| Name | Value | Notes |
|---|---|---|
| Host port | `8094` | container `8000`; chosen to avoid the registry (whisper 8090, llamaindex 8091, vrooli-api 8092, blender 8093) |
| `KYUTAI_STT_URL` | `http://localhost:8094` | HTTP base for `/health`, `/v1/info` |
| `KYUTAI_STT_BASE_URL` | `http://localhost:8094` | alias |
| `KYUTAI_STT_WS_URL` | `ws://localhost:8094/v1/stream` | streaming endpoint URL pattern for audio-tools |

### Segmentation / commit-cadence tuning

Kyutai is a *delayed-streams* model at 12.5 Hz. A durable `segment` is committed
on any of three triggers; the two frame-count knobs below are env-configurable
(set in the managed-service environment, not by a container overlay).

| Name | Default | Notes |
|---|---|---|
| `KYUTAI_STT_SILENCE_COMMIT_FRAMES` | `16` (~1.3 s) | A run of this many padding (no-text) frames after words is treated as a speaking pause and commits the pending segment. |
| `KYUTAI_STT_MAX_SEGMENT_FRAMES` | `48` (~3.8 s) | During *continuous* speech (no pause), force-commit the pending segment once it has spanned this many frames, at the next word boundary. Prevents a long unbroken utterance from stalling as a volatile partial until the end flush (silent tail-loss). `0` disables force-commit. |
| `KYUTAI_STT_STREAM_RESET_INTERVAL_FRAMES` | `600` (~48 s) | Reset the Mimi and LMGen streaming state at the next durable word boundary after this many model frames. The bundled checkpoint has finite attention context; this prevents sustained context rotation from degrading long-form transcript quality. `0` disables the guard only for a runtime independently verified to stream indefinitely. |

The end flush (on `{"type":"end"}`) always drains the ~0.5 s delayed-streams
tail and commits the final segment regardless of these knobs; a cold
disconnect with no `end` does **not** flush, so clients must send `end`.

### Backpressure-safety / decoupling tuning

The decode loop is decoupled from socket sends: it enqueues events and keeps
stepping while a background send worker drains them. Per the event-durability
contract, `partial` events are coalesced to the latest value and may be dropped
under pressure; `segment`/`done`/`error` events are ordered and lossless while
they remain within the explicit durable-event budget. If a slow/stalled
consumer exceeds that budget, the resource fails closed before issuing another
processed acknowledgement. Audio Tools therefore retains the unacknowledged
audio tail for replay instead of allowing resource memory to grow without
bound. The knobs below bound teardown, event memory, and the single-session
lock.

| Name | Default | Notes |
|---|---|---|
| `KYUTAI_STT_SEND_DRAIN_TIMEOUT_S` | `5` | Bounded wait for the send worker to flush queued durable events to a slow consumer during teardown before the socket is force-closed. Committed text is flushed within this window; a dead consumer cannot hang teardown past it. |
| `KYUTAI_STT_MAX_DURABLE_EVENTS` | `1024` | Maximum queued `segment`/`done`/`error` events per stream. A stalled consumer beyond this bound fails closed; it never permits unbounded transcript-event memory. |
| `KYUTAI_STT_MAX_DURABLE_BYTES` | `4194304` | Maximum serialized bytes in the durable event queue. On overflow, decoding stops before another processed acknowledgement and Audio Tools retains the unacknowledged audio for replay. |
| `KYUTAI_STT_ADMISSION_MAX_DEPTH` | `8` | Maximum admitted sessions, including the active decoder holder. Excess sessions receive `rejected/admission_full` before sending audio. A queued disconnect releases its position without interrupting the active turn. |
| `KYUTAI_STT_ADMISSION_MAX_WAIT_S` | `30` | Bounded FIFO admission wait. Expired sessions receive `timed_out/admission_timeout`; clients retain audio for explicit recovery. |
| `KYUTAI_STT_START_FRAME_TIMEOUT_S` | `5` | Maximum wait for the required `start` control frame before joining admission. A bare WebSocket is rejected and cannot reserve the decoder. |
| `KYUTAI_STT_LOCK_TIMEOUT_S` | `10` | Bounded wait to acquire the single-session model lock before a new connection inspects the holder. |
| `KYUTAI_STT_ACTIVITY_WEDGE_S` | `5` | If the current holder decoded a frame within this many seconds, it is active and the newcomer receives `{"type":"error","code":"stt_busy",...}` instead of cancelling it. Only holders idle beyond this threshold are reaped as wedged. |
| `KYUTAI_STT_TORCH_COMPILE` | `0` | Enables moshi's experimental lazy `torch.compile` path when set to `1`. It is disabled by default because its first inference can spend many minutes compiling on a local GPU after health is already ready; CUDA graphing remains enabled. Enable only with measured cold and warm throughput evidence. |
| `KYUTAI_STT_WARMUP_FRAMES` | `64` (managed owner) | Silent model-rate frames evaluated before `/ready` so lazy CUDA/Mimi/LM initialization is paid during startup rather than the first user turn. The managed owner uses 64 after a fresh five-turn probe showed a 2.5 s cold first-stream outlier despite a healthy 32-frame-ready resource; the source default remains 32 for portability. Set to `0` only when startup latency is more important than first-partial latency. |
| `KYUTAI_STT_WARMUP_SIGNAL_FRAMES` | `8` | Deterministic low-amplitude non-silent model-rate frames evaluated and discarded before `/ready`, exercising text-producing kernels that silence-only warmup can leave cold. The stream state is reset afterward; no warmup hypothesis is user-visible. Set to `0` only with a measured reason. |
| `KYUTAI_STT_AUDIO_DELAY_SECONDS` | unset (checkpoint `0.5`) | Optional bounded 0–2 second owner override for delayed-stream text emission. Any non-default value must be paired with clean-corpus WER, terminal-tail, and recovery evidence. |

Managed deployments also pin `KYUTAI_STT_MAX_SEGMENT_FRAMES=48` (about 3.8
seconds at the model frame rate). This bounds a continuous-speech segment so
long passthrough turns emit durable transcript segments instead of retaining
only a rolling partial until end-of-stream.

Every stream logs a close summary with reason, frames consumed, segments
emitted, and duration. Reap warnings include holder age and idle time so active
dictation kills are distinguishable from real wedge recovery in logs.

### Throughput qualification

Run the opt-in live regression probe after changing the image, CUDA stack, or
decode configuration:

```bash
KYUTAI_STT_LIVE_PROBE=1 python3 -m pytest tests/test_live_throughput.py
```

It sends 30 seconds of canonical audio as 100 ms WebSocket frames and fails at
90 seconds. It also requires all 300 accepted batches to be acknowledged before
`done`; a terminal frame alone is not enough evidence of complete processing.

## Operator Checklist

- Keep lifecycle, acquisition, model digests, ports, and health checks declared
  in `resource.json`.
- Keep mutable state (HF cache) in canonical resource storage paths; never
  repo-local.
- Pin Python deps in `requirements.lock`; the managed composer installs
  the declared wheels through the control plane's governed dependency path.
- Prefer shared `vrooli resource ...` lifecycle behavior before adding
  resource-local commands.

The Vrooli lifecycle checks use `/ready`, not `/health`: the latter
only proves that the process is alive, while `/ready` proves model admission is
safe.

## Common Operations

```bash
# Install / build / start (first run builds the image + downloads weights)
vrooli resource install kyutai-stt

# Status (text or JSON)
resource-kyutai-stt status
resource-kyutai-stt status --json

# Logs
resource-kyutai-stt logs

# Restart / stop
vrooli scenario restart kyutai-stt   # if consumed as a dependency
resource-kyutai-stt manage stop
```

## Troubleshooting

| Symptom | Likely cause | Action |
|---|---|---|
| `/health` 200 but `model_loaded:false` for minutes | first-run weight download | check `resource-kyutai-stt logs`; wait |
| Service unhealthy, CUDA errors in logs | no NVIDIA driver or device mismatch | confirm `nvidia-smi` and inspect the managed-service log |
| `error: unsupported sample_rate` on stream | client sent non-16k `start` | send `sample_rate:16000`; resample client-side |
| OOM on model load | VRAM budget exhausted by other resources | free VRAM or switch to 1B model / lower concurrency |
