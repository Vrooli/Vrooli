# Browser audio capture client

`@vrooli/audio-capture-browser` owns the browser-side audio protocol client,
signal processing, and capture lifecycle state machines used by scenario UIs.
`audio-tools` is the steward: its STT WebSocket handler defines the ATV2 wire
contract that this package implements, and the package's conformance tests run
against that contract.

Presentation belongs to `react-component-library` and reaches consumers through
copy-adoption. Transport adapters and scenario-specific API/proto mapping remain
inside each consuming scenario. The browser client cannot live under
`scenarios/audio-tools/clients/` because TypeScript scenario UIs are intentionally
isolated from one another; the governed `file:` package boundary is the supported
cross-scenario adoption mechanism.

Run the package's tests with `pnpm test` or through the control plane:

```bash
vrooli package test audio-capture-browser
```

The package is a standalone pnpm workspace. Its lockfile and test dependencies
are package-owned; install dependency changes through
`scenario-dependency-analyzer deps install` and keep scenario consumers on the
governed `file:` adoption boundary.

## Replay wake commands offline

Run [the command comparison](test/wakeReplay.test.ts) from the repository
root with a local reference plan. Use a new output path for each run.
Omit `WAKE_REPLAY_OUT` to print the summary alone.

```bash
WAKE_REPLAY_PLAN=/absolute/path/to/plan.json WAKE_REPLAY_OUT=/absolute/path/to/results.json \
  pnpm --dir packages/audio-capture-browser exec vitest run --dir test wakeReplay
```

The plan is a JSON array of profiles. Give each a `cohort`, an `id`, an
`enroll` array of audio digests and an `examples` array. Each example has
an `id`, an `audio` digest, a boolean `command` and four reference `cuts`.
Store mono 16 kHz signed little-endian PCM16 as `<sha256>.s16le` beside
the plan, using the lowercase SHA-256 of the file bytes. Include commands
and negative controls for every profile. Keep recordings outside Git.

The listener receives 70 ms frames with 840 ms of initial silence plus
offsets of 0, 17, 35 and 52 ms in that order. Each cut counts samples
from the start of the clip to the handoff. Use `null` for a miss and
for every negative control. A lost match, changed start or false activation
fails the comparison. Inspect the recorded start and the SHA-256 of the
forwarded Float32 samples before reusing a transcript. A passing comparison
can still contain misses. It checks regressions, without measuring the
accuracy of the following speech recognizer. No device or service is needed.

## Journal acceptance before transport

AUTH option A source contract (2026-10-05): each original PCM interval is eligible for wire transmission only after its selected journal mode accepts it. Persistent IndexedDB acceptance means transaction completion, not provisional request success, physical fsync or guaranteed browser retention. Explicit bounded memory/reduced mode also accepts before transport and reports reduced durability. If persistent storage fails, the existing reduced-mode compatibility path seeds only committed chunks and accepts the failed interval once in bounded memory before sending. Failed memory acceptance ends capture visibly; no successful frame/done follows it.

Committed cursors advance after acceptance. Appends, processed acknowledgements and discard serialize under the journal owner. Fresh sockets, reconnect replay, stop/done and bounded HTTP recovery obey the same acceptance frontier. Disposal/restart generations fence stale transport and acknowledgement callbacks. Prepared audio plus retained journal data remains within the existing16MiB capture budget; a burst exceeding it stops visibly rather than silently dropping or sending early. The separately bounded whole-turn retry copy retains its existing ceiling.

Default100ms batching and optional20ms first frame preserve exact sample quality/cursors. Disposable delay/abort/pressure fixtures and the accelerated60-minute corpus establish ordering and bounds, not browser p95 latency, physical devices or live-provider readiness. Runtime installation and measured latency/caller qualification remain separate gates. No requirement status is changed solely by this source repair.

## Internal lifecycle ownership

`UnaryWhisperProvider` owns MediaRecorder capture, microphone release before
submission, and retained retry audio for Audio Tools, Web Console, and Swarm
Manager. Each host supplies its existing unary transport. Web Console can
also pass claimed wake-word PCM into the same provider, which submits the
bounded turn as WAV. Audio Tools keeps its legacy pre-warmed mic path.

`useVoiceCore` delegates its input-level meter to the internal
`voice/levelMonitor` controller. The controller owns its animation-frame loop,
filter/analyser nodes, generation fence for asynchronous shared `AudioContext`
resume, and teardown. It reuses the shared context and disconnects only nodes
it created; it never closes the app-owned context. VAD, capture state updates,
and provider shutdown remain hook-owned and are supplied to the controller as
live refs/callbacks. This is an internal seam and does not change the package
exports or consumer contract.

## Provider-neutral duplex session client

`GPTLiveSessionClient` composes `DuplexAudio` with the Audio Tools authenticated
JSON WebSocket contract at `/api/v1/duplex/sessions`. It sends the session-open
request and waits for the server's `type: "ready"` acknowledgment, which is
written only after admission and provider startup succeed. Captured audio is
gated until that acknowledgment. The client bounds message sizes and queued
audio, maps transcript/audio/VAD events, stops queued playback on barge-in, and
releases media and socket resources on timeout, rejection, or close.

The client's JSON test harness validates wire sequencing and failure cleanup;
it does not qualify a hosted provider, consent authority, funded settlement,
real browser hardware, or device behavior. The production GPT-Live route remains
unmounted until its catalog and owner evidence gates pass. Consent and budget
fields are requests to the server: they do not authorize remote processing by
themselves.
