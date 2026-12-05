# Live recording frame-rate behavior

`BAS_RECORDING_DEFAULT_STREAM_FPS` defaults to 30 and supplies the initial
target when a session or stream request omits FPS. The API validates explicit
targets to 1–60; the driver clamps its stream target to the same range. This is
a requested delivery cadence, not a guarantee that every target frame is
produced or delivered.

The driver has two capture strategies:

| Strategy | Target behavior | Owner |
|---|---|---|
| Polling | Adaptive capture loop uses `targetFps`; slow captures can lower its current cadence. | [`polling.ts`](../../playwright-driver/src/frame-streaming/strategies/polling.ts) |
| CDP screencast | Chrome emits screencast frames; the driver schedules delivery against `targetFps` and may skip frames when capture or delivery falls behind. | [`cdp-screencast.ts`](../../playwright-driver/src/frame-streaming/strategies/cdp-screencast.ts) |

CDP's `everyNthFrame: 1` requests each frame Chrome produces. It does not set
the output cadence by itself: the driver applies the target interval before
sending frames. Actual rate can still vary with page activity, capture cost,
backpressure, and system load.

The API reads the default from `config.Recording.DefaultStreamFPS`; the owner
configuration and public variable list are in [ENVIRONMENT.md](../ENVIRONMENT.md).
Driver strategy selection and stream state live in
[`manager.ts`](../../playwright-driver/src/frame-streaming/manager.ts).
