# Speech Activity

Optional local speech activity scoring for canonical 16 kHz mono PCM16 streams.
The resource uses the CPU Silero ONNX model and returns a probability for each
32 ms frame. It does not transcribe audio, identify speakers, denoise audio, or
separate voices.

## State

This resource contract validates and composes on Linux amd64. Audio Tools
`VADSegment` and `OverlapAgree` can use its per-session score stream when
`AUDIO_SPEECH_ACTIVITY_URL` is configured. If the endpoint is unset or fails,
the strategies log that they are using their energy-based fallback.
The model source is Silero VAD v6.2.3, pinned to commit
`5cd7945676eb32225748052e2e6a0580e4686a08`. Its SHA-256 is
`1a153a22f4509e292a94e67d6f9b85e8deb25b4988682b7e174c65279d8788e3`; the
upstream maintainer confirmed MIT for this exact ONNX file in
[Discussion #817](https://github.com/snakers4/silero-vad/discussions/817).
The repository LICENSE and maintainer answer are retained in
[`docs/UPSTREAM.md`](docs/UPSTREAM.md).

## API

- `GET /healthz` reports process liveness.
- `GET /ready` reports whether the pinned CPU ONNX model and a supported Uvicorn WebSocket backend are available. Missing WebSocket support is a readiness failure even when REST serves requests. The managed launch explicitly selects the pinned `wsproto` backend.
- `GET /v1/info` reports protocol, model revision/checksum/license, input
  format, frame size, CPU provider and bounded connection/message limits.
- `WS /v1/stream` provides one isolated session per connection. Send a start
  JSON message, then bounded binary PCM messages. Each binary message has an
  unsigned 32-bit big-endian sequence followed by little-endian signed 16-bit
  PCM. The resource returns the same sequence with one score per complete
  512-sample frame and absolute sample offsets. A reset control message clears
  the Silero recurrent state and incomplete frame tail; a close message flushes
  complete frames, reports discarded trailing samples and closes the session.
  Disconnect, cancellation and idle timeout release all session state.

Frames are accumulated and evaluated in bounded batches of at most eight
(256 ms). The inference state and 64-sample model context are private to one
connection. No audio is persisted. The request contract is detailed in
[`docs/API.md`](docs/API.md).

## Managed runtime inputs

The managed artifact is composed from the checksum-pinned CPython 3.12.14
Linux x86_64 standalone runtime, the local adapter, and an immutable wheel
catalog selected for CPython 3.12 with `manylinux2014_x86_64` and
`manylinux_2_27_x86_64` compatibility. The catalog has 23 exact PyPI wheel
URLs. Its checked-in lock pins each selected digest; the manifest also pins
each compressed size and executor-enforced expanded-byte and entry ceilings.
Current catalog totals are 43,943,120 compressed bytes, 146,475,241 expanded
bytes and 3,539 archive entries. The optional scorer uses `wsproto==1.3.2`, a
24,405-byte universal wheel with a 100 KiB expansion ceiling; it uses the
resource's existing `h11==0.16.0` dependency. The catalog and the lock must be regenerated
and reviewed together whenever dependency versions or hashes change. Managed
acquisition reads only these URLs; it does not resolve through a package
index. Other operating systems and architectures remain explicitly
unsupported.

The `module_only` policy installs importable wheel modules and metadata into
the private site directory. It omits wheel command scripts and the pinned
SymPy `isympy.1` manual only; other `.data` installation sections fail closed.
Archive limits still include every entry and byte, including omitted files.
The adapter is a bounded, symlink-free regular-file copy from the resource
root.

The composed artifact and its complete tree digest are verified by the normal
managed-resource lifecycle before launch. Capacity planning uses the enforced
per-input limits and keeps the existing artifact gateway allowlist and
fail-closed rules in place for declarative-only or unbounded steps.

## Intended use after lifecycle admission

```sh
vrooli resource install speech-activity
vrooli resource start speech-activity
vrooli resource status speech-activity
```

The resource is optional and exports `SPEECH_ACTIVITY_URL`. Stop it when the
consumer does not need scoring. Its availability is not evidence that the
model improves transcription in a particular environment; qualify held-out
speech spans and transcript outcomes in the consuming scenario. Neural VAD
detects speech likelihood; it does not remove noise, isolate a target voice,
transcribe audio, or identify speakers.

The first dependency-lock admission reserved 800 MiB of staging space; the
resource declares 1 GiB for cold installation. The steady serving footprint is
expected to be far smaller (the model is under 2 MiB and the CPU runtime is
loaded once), but must be measured during owner-managed installation before
making a qualified footprint claim.
