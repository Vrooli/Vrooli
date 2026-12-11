# Speech Activity API

The API is loopback-only and carries no transcript or identity data.

## Health and model identity

`GET /healthz` returns process status. `GET /ready` returns ready only after
the ONNX Runtime session has loaded the checksum-pinned model and a supported
Uvicorn WebSocket backend is available. It reports model and WebSocket readiness
separately so REST availability cannot mask a broken stream endpoint.
`GET /v1/info` returns the model identity, protocol version, CPU provider, 16 kHz mono s16le
input contract, 512-sample frame size, 32 ms frame duration, and limits.

## Streaming WebSocket

Connect to `/v1/stream`. One WebSocket is one VAD session; recurrent state is
never shared between connections.

1. Send a text JSON start message:

   ```json
   {"type":"start","protocol_version":1,"sample_rate":16000,"format":"pcm_s16le"}
   ```

2. The server responds with `ready`, an opaque session ID, model identity,
   `frame_samples: 512`, `frame_ms: 32`, `max_frames_per_message: 8`, and the
   idle/session limits.
3. Send binary messages of 4-byte unsigned big-endian message sequence,
   starting at zero, followed by 1–8192 bytes of canonical little-endian
   signed PCM16. Audio bytes must be even. Partial model frames are retained
   only within this session; each message is capped at eight frames of audio.
4. The server returns one `scores` JSON message for each accepted binary
   message, carrying its sequence, the processed sample range, pending sample
   count and a score array. Each score has an absolute `start_sample`,
   `end_sample` and probability in `[0,1]`. A message with no complete model
   frame returns an empty score array and reports its pending samples.
5. Send `{"type":"reset"}` to discard a partial frame and zero recurrent
   state/context while preserving the stream's absolute sample cursor and next
   message sequence. The server acknowledges discarded samples and reset
   position.
6. Send `{"type":"close"}` to finish. Complete frames are scored; an
   incomplete trailing frame is discarded and its sample count is reported.
   The connection is closed after the acknowledgement.

The server rejects wrong protocol/sample rate/format, duplicate or out-of-order
sequence numbers, malformed control messages, odd PCM byte counts, oversized
messages and non-finite model outputs. These close only the affected session.
An abrupt disconnect, caller cancellation, 30 seconds without input, or the
20-minute session ceiling closes the session and releases its state. The service
admits at most eight simultaneous sessions. A session owns at most one input
message and eight complete frames at a time; the ONNX session is configured for
one intra-op and one inter-op CPU thread.

The returned score is neural speech likelihood, not a binary VAD decision.
Threshold, hysteresis, hangover, segmentation, transcript behavior and speaker
identity are outside this resource contract.
