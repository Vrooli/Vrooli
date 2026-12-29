# Operations

## Streaming transcription CPU tuning

The managed `ggml-small` server uses 12 inference threads on the current
32-thread desktop host. This is the measured baseline setting for the
interactive audio-tools cell (thread count is unchanged across model sizes).
If the host has materially fewer CPUs, qualify a separate setting rather than
assuming this value.

The shipped default is deliberately `small` (488 MB of weights, ~1 GB capacity
claim). Larger and smaller tiers are declared as on-demand data groups, so a
fresh install acquires only the default:

```bash
# accuracy tier (1.6 GB)
vrooli resource acquisition data whisper --group turbo-model
# optional managed accuracy candidate (1.5 GB)
vrooli resource acquisition data whisper --group medium-model
# constrained hosts
vrooli resource acquisition data whisper --group base-model
vrooli resource acquisition data whisper --group tiny-model
# offline Q5_1 research candidates
vrooli resource acquisition data whisper --group small-q5-1-model
vrooli resource acquisition data whisper --group base-q5-1-model
```

The Q5_1 groups supply checksum-pinned weights for offline qualification.
The managed worker reads its declared runtime model when it starts.

Measured 2026-11-19 on one Linux/Vulkan host (RTX 4070 Ti SUPER) with the
canonical `the quick brown fox jumps` clip: all four tiers transcribe the clip
exactly, and warm wall time is 0.16 s (tiny), 0.18 s (base), 0.31 s (small),
and 0.30 s (turbo) for 1.95 s of audio. That is a smoke receipt on one clean
clip, not a dictation-quality or device matrix. `whisper recommend-model`
returns `small` by default and `--quality` opts into the largest model that
fits.

`whisper` is organized as a checksum-verified `managed-service` resource.

## Managed worker model selection

The private worker reads the effective operator setting
`/resources/whisper/capacity/tunables/whisper_model` at start and restart.
The supported values are `small-model` (default) and `medium-model`. Medium
requires the installed on-demand group above. The recommendation pin does
not change the worker. A changed selection requires a restart. A regular
start refuses to relabel an existing worker.

Both launch and GPU admission use the selected artifact digest. Medium starts
with an estimated 2,487 MiB GPU budget including 1 GiB of workspace. The
broker keeps measurements separate by model. The CPU rung still uses zero
GPU bytes and may have substantially higher latency. For rollback, restore
`small-model` and restart. Use the worker's selected data and generation to
verify the switch. The preference alone cannot prove what is running.

## On-demand model retention

Medium and Turbo have separate owner-fenced retention entries under the shared
`models/` directory. Small remains the eager default and is not eligible for
this cleanup. Preview or pin a tier by its entry name:

```bash
vrooli resource acquisition model-cache-artifacts whisper --entry medium-model-cache
vrooli resource acquisition model-cache-artifacts whisper --entry turbo-model-cache
vrooli resource acquisition model-cache-artifacts whisper --entry medium-model-cache --pin true
```

The preview is eligible only after 30 days since a confirmed stopped/installed
resource lifetime. A running Whisper service, a pinned tier, unknown usage
history, or any undeclared file in `models/` blocks cleanup. Apply only the
exact preview after review with `--apply-preview <file>`; applying never stops
Whisper. Reacquire a removed tier with `vrooli resource acquisition data whisper
--group medium-model` or `--group turbo-model`.

## Architecture Boundary

Keep responsibilities split cleanly:

- `resource.json` owns declarative lifecycle, native acquisition, port, export, and health metadata.
- `cli/` owns the binary entrypoint, wiring, and delegated command registration.
- `cli/internal/` owns Whisper-specific Go logic that cannot be expressed through the manifest or shared control-plane packages.

Do not turn `cli/main.go` into the implementation surface. The shared
[`activityedge` package](../../../packages/capacity/activityedge/README.md) owns
request compatibility and admission. The managed-service acquisition contract
owns the model and server.

## Operator Checklist

- Keep native server arguments, ports, and health checks declared in `resource.json`.
- Keep mutable uploads, models, and cache state in canonical resource storage paths.
- Prefer shared `vrooli resource ...` lifecycle behavior before adding resource-local commands.

## Native macOS Candidate Build

Upstream whisper.cpp v1.9.2 does not provide the native `whisper-server`
executable needed by this resource on macOS. A candidate can be built on a
matching Apple arm64 host from a source tree pinned to the v1.9.2 tag:

```bash
make -C resources/whisper build-native-macos-arm64 \
  WHISPER_CPP_ROOT=/path/to/whisper.cpp-v1.9.2
```

The recipe checks for Darwin/arm64 before invoking CMake, builds the upstream
`whisper-server` target in Release mode, and writes
`resources/whisper/dist/whisper-server_macos_arm64`. It deliberately does not
cross-compile, fetch dependencies, sign the executable, or update
`resource.json`. The candidate is not a supported acquisition artifact until
it has a reproducible release checksum, native-secure-store signing, and a
macOS arm64 managed-service smoke run.

## Capacity residency and wake ownership

The CPU rung starts the managed server with `--no-gpu` and keeps the model
resident in host memory. A fresh `vrooli resource start whisper --no-reclaim`
uses this rung if the broker refuses the preferred VRAM placement. Set
`VROOLI_GPU=off` on the start invocation to select CPU directly. The resource
status reports the resulting CPU placement alongside the Vulkan preference.
The Linux edge reserves the full Vulkan budget before forwarding work. The
broker can reduce that budget to measured residency plus a safety margin after
the last request. A new request must reacquire any difference. HTTP 503 with
`Retry-After` means the edge could not verify placement or admit work.

Both `/asr` and `/inference` count as transcription demand. Language detection
on a running worker shares the same GPU check. The public edge rejects native
in-place model replacement. Select model tiers through the managed lifecycle.

The activity edge now owns a private Unix control socket beside its runtime-home
companion record. The managed-service restart path drains accepted work through
that socket, waits for the sequenced idle report, and keeps the edge alive while
the server is replaced. If a matched `/asr` request finds its private Unix
bridge absent, the edge requests `vrooli resource start whisper --no-reclaim` before
forwarding the body; the start still passes through capacity admission, health
checks, and observed placement. Health and language-detection probes do not
wake the model.

For a verified selected model on the scoped Linux activity network, the edge
publishes the serving worker generation and selected model and runtime SHA-256
digests on successful inference. It releases the response only after checking
that the same verified worker owns the private listener. A worker replacement
during inference returns HTTP 503. Direct paths and older launches continue to
serve without these assertions.
The complete resource status checks the same owner record before reporting a
managed selected model as serving. Pending publication, a missing or mismatched
owner, and an unavailable enrolled private inference socket produce an
unavailable verdict with the owner diagnostic. The native health endpoint
remains available to the startup check while the owner is being published.

The `unloaded` capacity rung drains matched work, writes a durable model-bound
transition, stops the managed model server while retaining the edge, and
requires the managed process to be absent plus a fresh owner-attributed zero
VRAM sample before completing and releasing that exact claim. It can report
zero freed VRAM when the model was already on CPU; unload verification still
does not claim memory that was not measured as released. Failed or uncertain
work leaves the edge drained and the transition fenced. A later explicit start
replays or refreshes the transition before capacity admission, then resumes the
edge only after the restarted service passes health and placement checks. The
Unix control socket cleanup accepts only a stale socket belonging to the
recorded dead companion; live sockets, symlinks, regular files, and uncertain
listeners remain untouched.
