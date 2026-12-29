const e=`# STT Streaming Pipeline

This document is the canonical architecture reference for streaming
speech-to-text inside audio-tools. It explains how audio chunks flow
from browser or consumer Connect bidi requests to a
typed event stream, and how the **technique** that produces those
events is kept independent of the **provider** that performs the
transcription.

Read this first when:

- adding a new STT provider (Local, BYOK, Vrooli/LPBS) and deciding
  whether it streams natively or relies on a server-side strategy,
- adding a new streaming **strategy** (VAD-segmented batch,
  overlap-and-agree, native passthrough),
- adding a new transport surface,
- debugging "why did this session emit only one segment at StreamEnd?"

For the unary \`Transcribe\` path, see
[\`../../reference/api-endpoints.md\`](../../reference/api-endpoints.md)
— this document covers only the streaming path.

### Request-scoped file denoising

Unary file transcription and durable recording jobs accept the opt-in
\`TranscribeRequest.denoise_enabled\` flag. It is off by default and does not
inherit the persisted streaming denoise setting. The request uses the same
canonical ingress denoiser as streaming. Durable recordings are decoded and
denoised into a temporary canonical PCM source before checkpointed ASR; the
worker verifies sample-count preservation and uses that same source for full
recording diarization so transcript timestamps stay on the original timeline.
FFmpeg must be available on the Audio Tools host. Denoising can change speech
or reduce recognition accuracy, so no accuracy improvement is implied.

## Latency expectation

The August 18 investigation recorded approximately 5.3 seconds for a two-second
clip on its selected Linux Whisper medium CPU configuration. Its referenced
2.5-second interactive target is historical context, not the newly adopted
portable-voice-v1 acceptance band. That observation does not establish current
accelerator availability or browser-visible latency. The candidate cohort SLOs
now live in [TESTING.md](../../internal/TESTING.md), and clocks/denominators in
[PERFORMANCE.md](../../internal/PERFORMANCE.md). A model or accelerator change
needs renewed quality and latency evidence before promotion.

## Two Axes, One Pipeline

Streaming STT has two independent axes that the current code partly
fuses together. Keeping them separate is the load-bearing decision.

| Axis | Question it answers | Examples |
|---|---|---|
| Strategy | *How* are audio chunks turned into events? | VAD-bounded segments → batch; overlap-and-agree sliding windows; passthrough to a native streaming engine |
| Provider | *Who* actually performs the transcription, and which tier are they in? | Local Whisper (Local tier); OpenAI Whisper API (BYOK tier); Deepgram (BYOK tier, native streaming); Vrooli/LPBS (Vrooli tier) |

Some providers constrain which strategies they support. The matrix is
populated explicitly (see [§ Strategy × Provider Compatibility](#strategy--provider-compatibility))
rather than discovered at runtime.

The wire shape — \`TranscribeStreamEvent\` in
\`packages/proto/schemas/audio-tools/v1/stt/stt.proto\` — is the same
regardless of which (strategy, provider) pair is in use. Consumers
(UI, CLIs, other scenarios) never learn about strategies; the
abstraction terminates inside audio-tools.

## Current Architecture (as of 2026-11-16)

> **One-shot auto-stop is server-VAD-led.** The browser's mic-button ring and
> the stop trigger consume the same source — \`useServerVadStateStore\` — via
> the pure \`decideAutoStop\` helper in
> \`ui/src/audio-integration/hooks/voice/autoStopDecision.ts\`. The client-side
> RMS VAD now only fires the stop when the server tick is stale (>250 ms) or
> absent. See [\`SEAMS.md#auto-stop-decision\`](../../internal/SEAMS.md#auto-stop-decision).
> Persistent-mode behaviour is unchanged.



Browser dictation sends binary protobuf v2 frames to
\`/ws/stt/transcribe-stream-v2\`. Other compatible consumers use the generated
bidi Connect \`STTService.TranscribeStream\` contract. Both transports share the
same admission, session ledger, and segmenter boundary. Scenario adapters
provide auth and endpoint discovery; the shared browser package owns capture
and replay policy. Provider selection stays on the server.

The CLI can reopen a cold stream up to five times, matching the browser's
retry count. The server must return a Connect deadline error with
\`Audio-Stream-Admission\` set to \`timed-out\` before the first event on each
attempt. A worker that stays cold can use six five-second admission windows.
Reopening preserves the session and token. The CLI waits for explicit
acceptance before sending samples again from sequence zero. Any delivered
event or an unmarked timeout ends automatic recovery.

\`\`\`text
browser capture -> binary WebSocket v2 adapter -> shared STT handler
compatible client -> generated Connect bidi client -> shared STT handler
                                            -> session / segmenter boundary
                                              -> ingress PCM and policy
                                              -> compatible provider + strategy
                                              -> egress policy and interval accounting
                                              -> partials, stable commits, acknowledgements, terminal outcome
\`\`\`

The shipped implementation provides:

- \`sttchain.Provider\` declares provider traits and streaming behavior.
- \`sttchain.Chain.Stream(...)\` negotiates a streaming-capable tier
  and supports an explicit buffered strategy for \`streaming_mode=off\`.
  Production auto/streaming entry points fail closed when no native stream
  is available; they do not silently accumulate an unlimited whole-turn
  buffer. See [\`SEAMS.md\`](../../internal/SEAMS.md#streaming-chain-seams-audio-tools-web-console-restoration-plan).
- \`StrategySelector\` chooses a compatible strategy/provider cell from the
  manifest and operator preference.
- \`whisper-local\` uses managed whisper.cpp for batch strategies.
  Nemotron, Sherpa, and Kyutai use native passthrough.
- Automatic dictation walks the serviceable order declared in the
  [engine manifest](../../../api/internal/sttengine/manifest.json). The
  [model catalog](../../reference/models.md) supplies model identity and
  language support. The managed Nemotron resource selects Vulkan or CPU
  through the control plane. Automatic dictation currently qualifies
  Nemotron on observed Vulkan placement. Requests skip candidates that
  cannot serve their language or strategy. Operators can choose Automatic
  in Stream Configuration or run
  \`audio-tools stt stream-config-set --engine auto\` to clear an explicit
  pin. An explicit engine selection or a retained turn binds the engine
  and model for that request.
- The Connect stream preserves durable segments, acknowledgements, errors, and
  terminal events while allowing disposable partial/status snapshots to be
  coalesced.

Persistent voice mode is a strict native-streaming contract. If the capability
probe cannot confirm the durable streaming path, the shared voice core waits
for the probe when necessary and then refuses to start persistent capture with
a visible unavailable message. It does not silently change the request into a
one-shot or buffered transcription. Buffered recovery remains an explicit,
bounded error-recovery path for an already-started stream; one-shot mode must
be selected explicitly when a caller wants batch transcription.

Existing session and strategy machinery is substantial, but the full product
still needs implementation as well as qualification: explicit route/consent
policy, actual owned delivery and settlement, complete measurement joins and
paced/native consumer evidence. Inspect engine manifest and bootstrap separately;
the presence of a sherpa adapter does not establish selectable published support.
The required duration, corpus, model artifact and device gates remain open where
no compatible current receipt exists.

## Target Architecture

The destination separates strategy from provider, gives the "which
strategy do I use?" decision exactly one home, and serves browser and other
consumers through the generated Connect bidi contract.

\`\`\`
TRANSPORT EDGE  (translate Connect requests ↔ Segmenter events; no logic)
┌─────────────────────────────────────────────────────────┐
│  Connect bidi handler: STT.TranscribeStream             │
└───────────────────────────┬─────────────────────────────┘
                            │
                            │ audio chunks in
                            │ TranscribeStreamEvents out
                            ▼
┌─────────────────────────────────────────────────────────┐
│  Segmenter   (transport-free orchestrator)               │
│  ─────────────────────────────────────────────────────  │
│  in:  audio chunks (channel)                             │
│  out: TranscribeStreamEvent stream                       │
│         { Partial, Segment, WakeWord, Rejection,         │
│           Error, Done }                                  │
│  owns: session lifecycle, observer fanout (session pub/  │
│        sub), barge-in signaling into TTS, cancellation.  │
│                                                          │
│  delegates "what produces events?" to a single           │
│  collaborator:                                           │
└──────────────────────────┬──────────────────────────────┘
                           │
                           ▼
┌─────────────────────────────────────────────────────────┐
│  StrategySelector  ← single explicit decision boundary   │
│  ─────────────────────────────────────────────────────  │
│  Inputs:                                                  │
│    • the negotiated provider tier (BYOK/Vrooli/Local)     │
│    • operator config (strategy_preference, VAD/overlap    │
│      tuning, streaming_mode)                              │
│    • Provider.StreamingCapability() + ProviderTraits      │
│  Output:                                                  │
│    • a concrete StreamingStrategy bound to the provider.  │
│                                                          │
│  Strategy/provider compatibility matrix lives here and    │
│  nowhere else.                                            │
└────┬──────────────────────────┬──────────────────────┬──┘
     │ picks one                │                      │
     ▼                          ▼                      ▼
┌────────────────────┐  ┌────────────────────┐ ┌──────────────────────┐
│ VADSegmentStrategy │  │ OverlapAgreeStrategy│ │ PassthroughStrategy  │
│ ─                  │  │ ─                   │ │ ─                    │
│ Silence-bounded    │  │ Sliding window +    │ │ Forward chunks to a  │
│ chunks → batch     │  │ LocalAgreement →    │ │ native-streaming     │
│ transcribe each    │  │ live Partials,      │ │ provider; translate  │
│ Emits: Segment +   │  │ stable commits as   │ │ vendor events.       │
│   wake_word        │  │ Segments.           │ │ Emits: Partial +     │
│ Needs: Batch       │  │ Emits: Partial +    │ │ Segment              │
│                    │  │ Segment             │ │ Needs: Stream        │
│                    │  │ Needs: Batch        │ │                      │
└────────┬───────────┘  └─────────┬───────────┘ └──────────┬───────────┘
         │ uses                   │ uses                    │ uses
         ▼                        ▼                         ▼
┌─────────────────────────────────────────────────────────────┐
│  Provider chain  (tier ordering: Local → BYOK → Vrooli)      │
│  ─────────────────────────────────────────────────────────  │
│  Each provider declares Capabilities{Batch, Stream} via      │
│  ProviderTraits and continues to implement Transcribe        │
│  (batch) and TranscribeStreaming (stream) per the existing   │
│  sttchain.Provider interface. Strategies that need Batch     │
│  only see providers with Batch=true; strategies that need    │
│  Stream only see providers with Stream=true.                 │
└─────────────────────────────────────────────────────────────┘

Same pipeline serves both transports.
Strategy and provider are independent axes.
\`\`\`

The Segmenter, StrategySelector, and StreamingStrategy interfaces are
registered in [\`SEAMS.md\`](../../internal/SEAMS.md#streaming-chain-seams-audio-tools-web-console-restoration-plan).

### How the matrix narrows in practice

Each tier exposes one or more named providers. Each provider declares
which strategies it can serve. The selector enumerates compatible
pairs in tier precedence order and picks the first whose strategy
matches the operator's preference (or the configured \`auto\` default).

| Provider | Tier | Batch | Native Stream | Suitable Strategies |
|---|---|---|---|---|
| Whisper local managed service (whisper.cpp compatibility edge) | Local | yes | no | VADSegment, OverlapAgree, BufferedFallback |
| OpenAIWhisperAPI | BYOK | yes | no | VADSegment (overlap-and-agree forbidden — see below) |
| Deepgram | BYOK | yes | yes | Passthrough |
| AzureSpeechStreaming | BYOK | (not used) | yes | Passthrough |
| GoogleSpeechStreaming | BYOK | (not used) | yes | Passthrough |
| VrooliLPBS | Vrooli | yes | yes (planned) | Passthrough (when LPBS enables it); VADSegment until then |

### Strategy × Provider Compatibility

The selector enforces this table; pairs marked **forbidden** raise a
selector error rather than silently falling back.

| Strategy ↓ / Provider → | WhisperLocal | Kyutai | SherpaStreaming | OpenAIWhisperAPI | Deepgram | Azure/Google | VrooliLPBS |
|---|---|---|---|---|---|---|---|
| VADSegment | ✅ **default for native Whisper** (silence-bounded segments; one Segment per utterance; the most seamless batch strategy today) | ⛔ forbidden — native streaming | ⛔ forbidden — native streaming | ✅ only choice (API has no streaming) | ⛔ forbidden — native streaming, use Passthrough | ⛔ forbidden | ✅ until LPBS streaming lands |
| OverlapAgree | ✅ opt-in via explicit \`preference=overlap\` (growing-buffer LocalAgreement-N + VAD-anchored triggering; incremental Segment events mid-utterance; bounded prompt context; word-aligned cursor advance). No longer the auto default while its long-form quality is being qualified. | ⛔ forbidden — native streaming | ⛔ forbidden — native streaming | ⛔ forbidden — would burn money on each overlapping API call | ⛔ forbidden | ⛔ forbidden | ⛔ forbidden |
| Passthrough | ⛔ forbidden — provider is batch | ✅ native streaming | ✅ native streaming | ⛔ forbidden — provider is batch | ✅ only choice | ✅ only choice | ✅ when LPBS streaming flag flipped |

The "forbidden" cells are not theoretical; the selector returns a
typed error so misconfiguration shows up at startup or first call,
not as silent quality regressions.

## Decision Boundary: StrategySelector

The selector is the single named home for the question *"given this
session, how do we produce events?"*. It has exactly one entry point:

\`\`\`go
type StrategySelector interface {
    // Select picks a (strategy, provider) pair for a streaming session.
    // Returns a typed error if the requested configuration is
    // incompatible (per the compatibility matrix above), the chain
    // has no eligible tier, or streaming_mode=off.
    Select(ctx context.Context, start StreamStart, cfg StreamConfig) (StreamingStrategy, Provider, error)
}
\`\`\`

Inputs in \`cfg\` are the operator-tunable levers documented in
[\`../../reference/configuration.md\`](../../reference/configuration.md#streaming-stt-control-surface).
The selector NEVER reads provider configuration directly; it consumes
declared \`ProviderTraits\` (capability bits) from the chain. New
providers declare their traits in one place; the selector picks them
up automatically.

This collapses three currently-scattered decisions into one location:

| Today | Target |
|---|---|
| "VAD?" — implicit in \`voice.Service.HandleStreamWS\` | StrategySelector chose VADSegmentStrategy |
| "Batch then return?" — implicit in \`transcribe_stream.go\` accumulator | StrategySelector returned a strategy that consumes the chunk channel live |
| "Which tier?" — \`Chain.Stream\`'s loop | StrategySelector consumes the tier order, but pairs it with strategy choice |

## Strategy Interface

\`\`\`go
// StreamingStrategy turns an audio-chunk channel into a TranscribeStreamEvent
// channel. It is transport-free and provider-agnostic at the type level;
// concrete strategies are constructed by the selector with a specific
// Provider already bound.
type StreamingStrategy interface {
    Run(ctx context.Context, in <-chan AudioChunk, out chan<- StreamEvent) error
}
\`\`\`

Strategy implementations are pure orchestrators of audio framing,
windowing, and provider invocation. They do not own session state,
observer fanout, or transport details — those live in the Segmenter.

| Strategy | What it owns | What it calls into Provider for |
|---|---|---|
| VADSegmentStrategy | Optional per-session Silero speech-likelihood scoring over the chunk stream, with logged energy fallback; silence or bounded continuous-speech segment boundaries; wake-word/speaker-verify stage composition | \`Provider.Transcribe(audio)\` once per bounded segment |
| OverlapAgreeStrategy | Sliding-window scheduling; LocalAgreement prefix commit; partial emission; optional Silero boundary scoring with logged energy fallback | \`Provider.Transcribe(audio)\` per overlapping window (Whisper-local only) |
| PassthroughStrategy | Thin wire translation; backpressure between client and vendor | \`Provider.TranscribeStreaming(start, chunks)\` once per session; forwards events |

## Session lifecycle: idle-based, drain-then-close

### Protocol v2: replay-safe capture coverage

Browser and other generated Connect clients use protocol version 2 for a streaming turn. A
turn has a random \`session_id\` and \`resume_token\`; each captured canonical PCM
chunk has a monotonically increasing \`sequence\`, absolute \`start_sample\` and
\`end_sample\` cursors, and a SHA-256 identity. Each Connect audio request carries those cursors, digest, and PCM bytes as
typed fields. The handler verifies the digest before the server session ledger
accepts the chunk. A stream close or empty final is **not** evidence that
audio was processed.

The server ledger persists received PCM independently of transcript commits.
Decoder acknowledgements can advance the browser's journal even while the
recognizer is still working on a continuous utterance. The server keeps its
copy until terminal processed acknowledgement so that a restarted recognizer
can reconstruct its state from audio. An attested local native turn binds the
engine and model to that ledger when it first accepts PCM. If the recognizer
connection fails, the client can resume on the bound route using retained
audio. A different configured engine cannot take over that turn.

The browser stores the same ordered batched chunks and digests in a bounded turn
journal before releasing a request. Small capture frames are combined into
batches, and IndexedDB uses append records with periodic snapshot compaction rather than
rewriting the entire retained turn for every frame. The server uses the same
append-log-plus-compaction pattern for receive, acknowledgement, commit, and
terminal mutations. Both sides surface reduced durability or quota failure
instead of discarding unacknowledged audio. Replay is at-least-once; the ledger
deduplicates the identical sequence/range/digest and rejects conflicts or gaps.

The browser's complete-turn retry copy is deliberately bounded and exists for
short-turn empty-result or speaker-policy retry UX; it is not the lifetime
storage for a long dictation. If that copy reaches its ceiling during a
healthy long session, streaming continues and a later backend failure recovers
from the journal's still-unacknowledged PCM tail. This preserves audio the
server has not durably consumed without making memory grow with session length.
If the bounded journal quota itself is exhausted while acknowledgements are
unavailable, capture fails visibly with a durability/quota reason rather than
silently dropping words. A committed terminal final also deletes the durable
journal records, preventing completed turns from accumulating in IndexedDB.

For supported same-tab reload recovery, the browser also retains only the
opaque session/resume identity in session storage. It restores that identity
with the IndexedDB journal, resumes the same server ledger, and derives the
next sample cursor from retained coverage. It deletes both identity and journal
only after terminal processed acknowledgement; ordinary telemetry never
contains the audio payload or transcript.

This is deliberately not an exactly-once *transport* promise: a reconnect may
deliver a retained chunk again, but it cannot silently replace it or advance
coverage without the server acknowledgement. Durable transcript segments have a
different, stronger rule: the handler commits a stable \`segmentId\` into the
same ledger before emitting it. On reconnect, the server re-emits those
commits in canonical sample order and the browser delivers each identity to
host UI once. A future provider-recovery generation must replay retained
ranges under a new generation identity while preserving that same segment
idempotency rule.

The retired WebSocket route used a hard 5-minute *absolute* deadline. It could
fire on active speakers mid-utterance and close without draining the tail, so
the last words were silently lost. The Connect stream uses an
**inactivity-based deadline with drain-then-close teardown**:

- **Idle deadline, reset per frame.** Each inbound audio frame arms a
  read deadline of \`SessionIdleTimeoutMs\` (see below). A session ends
  after that many milliseconds without audio. Retained session PCM has its
  own quota. At 16 kHz mono, the default 64 MiB covers about 35 minutes of
  continuous PCM before terminal processing releases it.
- **Every stream end drains before it closes.** Idle-timeout, an explicit
  client end request, and request-context cancel all route through the same
  graceful-end path: the segmenter is signalled to end, the provider
  sends kyutai its end marker, and the reader awaits the flush/\`done\`
  **before** the stream closes. A bounded drain deadline prevents a
  wedged backend from hanging the close forever. Measured kyutai flush
  lag is small (RTF ≈ 0.13), so awaiting it is cheap.
- **Kyutai dials lazily.** The browser Connect stream may be opened before
  recording starts, but the kyutai provider does not dial \`/v1/stream\`
  until the first audio chunk arrives. Zero-audio pre-connects therefore
  never take or wait on the single-session model lock.
- **Backend death is durable.** If kyutai closes before a \`done\` frame,
  the provider emits a durable \`error\` event before terminal \`done\`.
  Kyutai admission reports durable \`queued\`, \`ready\`, \`timed_out\`, or
  \`rejected\` lifecycle status. Clients retain audio locally while queued;
  contention is never represented as a successful empty final.
- **Force-commit during continuous speech (kyutai).** Independently of
  teardown, the kyutai server force-commits a pending segment at the
  next word boundary once it has spanned \`KYUTAI_STT_MAX_SEGMENT_FRAMES\`
  frames, so a long unbroken utterance produces durable segments as the
  user speaks instead of stalling as one volatile partial until the end
  flush. This is a sibling knob to \`KYUTAI_STT_SILENCE_COMMIT_FRAMES\`
  (the pause-triggered commit) — see
  \`resources/kyutai-stt\` resource server in the workspace. The same bounded
  contract is implemented by the native \`resources/sherpa-onnx\` adapter.
- **Non-graceful closes are the drop metric.** A \`nil\` reader error is
  a graceful end (idle-timeout or client \`done\`) whose final flush was
  delivered; a non-graceful close is counted as a potential tail drop
  in the per-session delivery telemetry, so any teardown regression
  surfaces immediately rather than silently swallowing words.

**Knobs.** \`SessionIdleTimeoutMs\` lives on \`stt_stream_config\`
(\`DefaultSessionIdleTimeoutMs = 30000\`, i.e. 30 s; \`<= 0\` resolves to
the default at the handler). The kyutai commit cadence is set by
\`KYUTAI_STT_MAX_SEGMENT_FRAMES\` (default \`48\` ≈ 3.8 s at 12.5 Hz; \`0\`
disables force-commit → legacy pause-or-flush-only) and
\`KYUTAI_STT_SILENCE_COMMIT_FRAMES\` (default \`16\`). The whisper
\`VADSegment\` strategy keeps parity with the same drain-then-close seam. The
\`BufferedFallback\` strategy has a declared \`10 MiB\` whole-turn ceiling,
matching the unary transcription limit; it emits a typed refusal before
acknowledging audio beyond that bound, leaving the session ledger as the
replay owner rather than silently dropping the turn.

### Diagnosing speaker review

For a controlled recording, inspect the API log entries beginning with
\`speaker-verify:\` during the recording. The stream adapter records one
decision per evaluated segment. These entries omit transcript text, profile
IDs and remote error strings. Concurrent turns can interleave.

| Session phase | Interpretation |
|---|---|
| \`warmup\` | Filter mode has less than \`minimum\` seconds of usable speech. Only the session score is warming up. The segment check still applies. |
| \`filter\` | The session has enough evidence to compare its smoothed score to the threshold. |
| \`advisory\` | A scored segment can pass even if it did not match. |
| \`insufficient\` | The verifier found too little voiced audio. The segment does not advance the session clock. |
| \`unavailable\` | No usable verifier result. Check the resource and configured profiles. |

Read \`matched\` for the current segment and \`allowed\` for the session.
A segment with \`matched=false\` and \`allowed=true\` still needs review.
In filter mode a verified nonmatch blocks release even during warm-up
or after a strong previous match. The explicit fallback option covers
missing evidence, including insufficient voiced audio.
\`accrued\` sums only sufficient, evaluated speech. Zero in the warm-up or
smoothing configuration selects the server default. Negative times,
nonfinite values and smoothing outside [0, 1] are rejected on update.

The separator preserves duration. Uploads and stream windows shorter than
the worker's minimum voiced duration skip separation. The original audio
still goes through verification. The worker measures voiced time before
encoding, and reports insufficient evidence without running ECAPA below
the applicable minimum. The exact minimum is eligible. Speaker diagnostics
report unrounded voiced seconds so 0.996 s stays distinguishable from 1 s.

For multiple enrolled profiles, uploads and stream windows can share
one separation. The worker reports \`stream_extraction_batch\` and its
\`extraction_batch_max_total_samples\` budget. Count the whole recording
once for every requested profile, including missing or duplicate IDs.
The current 1,440,000-sample budget fits 22.5 seconds of 16 kHz mono
audio across four profiles. The client also checks its JSON response
limit. Older workers advertising only the streaming feature accept up
to two seconds. Above either limit, the client keeps the original
recording intact and queries profiles individually.

Each candidate still needs a positive check against the same profile
and configured threshold. Profile order, rejected uploads, advisory
comparisons, and review requirements are unchanged. The worker does
not retain separated audio for subsequent requests.

Live separation gets 500 ms per window. The initial metadata lookup
asks an idle CUDA worker to start loading the separator while the first
window fills. Status checks and uploads omit this hint.

On CPU, two misses within a minute without a timely response pause
optional separation on that worker for 30 seconds. Further pairs after
retry double the pause up to two minutes. A timely result, a minute idle
after the pause or a new model revision resets the delay. Only new streams
with fallback enabled skip separation buffering during the pause. They
still verify every final span. A matching span needs review because
the audio was unseparated. A nonmatch remains blocked in filter mode.
Look for \`speaker_extraction_fallback reason=cpu_cooldown\`. Cancellation
and shorter caller deadlines do not count. Uploads, strict streams and
GPU workers keep their usual behavior.

The adapter logs before downstream fallback handling. Trust the final
segment policy for delivery. Missing audio can bypass the adapter, and
failed extraction can degrade even a successful identity match. Browser
review does not imply the verifier was offline.

Keep the detailed transcription reply through each host adapter. The
shared browser provider checks the speaker decision before exposing text.
An omitted policy is normal with filtering off. Once verification is
observed, a missing decision also requires review. A degraded segment
holds subsequent segments and the full revised final for the mounted
review handler. Text-only destinations get a typed failure instead.
A rejected decision cannot go to review. A speaker exclusion event can
still leave a filtered draft for the recorder to flag for approval.

Use \`directTranscript\` at text-only RPC boundaries after the final
transport attempt. A speaker decision must never trigger another upload.
For retained audio, preserve the selected local route and use the detailed
reply so that identity, repetition suppression and speaker policy survive.

## Event-durability contract

**This is the single, authoritative statement of the streaming-audio delivery
rule. Every hop reads it; no other document restates it — they cross-reference
here.** It governs both directions of real-time audio (STT segment/partial
delivery *and* TTS paragraph playback) so the whole pipeline is backpressure-safe
without three ad-hoc buffers.

A streaming session emits two classes of event:

- **Disposable snapshots — \`partial\`, \`vad-state\`, and ordinary \`status\`.**
  Interim hypotheses and live progress snapshots may be **coalesced to the
  latest value or dropped** under consumer backpressure, and they **MUST NEVER
  back-pressure their producer**. Each stream has an independent latest-value
  slot at the browser Connect egress: a VAD tick cannot erase live text, and
  a status update cannot erase the ring state. Losing an intermediate snapshot
  is invisible because the next value supersedes it.
- **Durable — everything else** (\`segment\`, \`segment-rejected\`/speaker
  rejection, \`acknowledgement\`, \`error\`, \`done\`, and the ancillary \`wake_word\`).
  These are **ordered and lossless**: they are delivered in emission order and
  are never dropped, even under sustained backpressure. Because durables are
  low-rate, buffering them losslessly is cheap; a producer must never drop a
  durable to relieve pressure — it drops/coalesces partials instead.

A partial with \`segment_local\` describes the active recognizer segment. The
segment that commits it retires that preview. A coalescer or reconnect replay
must drop any cached preview whose segment has already committed. The next
segment may start with the same words as earlier committed text. Untagged
partials may cover a rolling window that extends beyond the next commit.

**Why this closes the wedge.** The failure this pipeline previously suffered was
a fully-synchronous, tiny-buffer chain across two WebSocket hops: a slow browser
consumer back-pressured every hop until the kyutai decode loop stopped consuming
audio — total loss of everything spoken thereafter, not just a tail. The contract
removes the coupling at its root: partials cannot block a producer, and the relay
always drains the backend socket, so the decode loop is immune to consumer speed
while committed text remains lossless and ordered.

**One rule, one code encoding.** Both Go hops (the kyutai provider adapter and
the Connect handler egress buffer) consume the single predicate
\`sttchain.StreamEvent.Durable()\` / \`IsDroppable()\`
(\`internal/ai/sttchain/interface.go\`) rather than re-deriving the rule inline.
The kyutai resource (\`resources/kyutai-stt\`) applies the same semantics on its
send worker, and the native sherpa adapter follows the same contract. The
web-console client renders \`partial\`
disposably (coalesced) while treating \`segment\`/\`final\` durably.

**TTS twin.** A synthesized spoken reply is N ordered paragraphs; each paragraph
is a **durable ordered unit**. A single-paragraph fault is isolated (surfaced on
that unit) and MUST NOT truncate the paragraphs after it — the same durable-
ordered-delivery rule as an STT segment, applied to playback.

## Product-surface qualification

The browser qualification driver can exercise either Audio Tools Dictation
Studio (the default) or the Swarm Manager Plan surface with
\`--surface swarm-manager\`. The latter opens Quick Capture through the graph
action launcher and drives the shared \`MessageComposer\` microphone, interim
composer text, and terminal microphone state. Swarm Manager owns the composer;
Audio Tools owns the recorder, but both surfaces consume the same browser audio
capture and voice-core contract.

The Swarm Manager selectors are contract-owned in
\`scenarios/swarm-manager/ui/src/consts/selectors.ts\` and are exposed as
\`captures-quick-input-mic\`, \`captures-quick-composer\`, and the launcher action
selector. Qualification evidence records the selected surface so a passing
Audio Tools run is never presented as Swarm Manager evidence.

## Why decouple? — and what it costs

**Benefits.**

- One VAD implementation, used by every batch-only provider, instead
  of N copies inside each provider adapter.
- Operators get a real lever (\`strategy_preference\`) — quality vs.
  CPU vs. latency tradeoffs map to a config value, not a code fork.
- The compatibility matrix is enforced once, in the selector, not
  scattered as conditional branches across providers.
- Adding a provider does not invent a new pipeline; it adds an entry
  to the capability matrix and (if native-streaming) implements
  \`TranscribeStreaming\`.

**Costs.**

- Slightly more interface plumbing than a single hardcoded
  \`voice.Service\`. The payoff is that the Vrooli rule "don't add
  abstractions beyond what the task requires" is satisfied by the
  actual batch and native-streaming adapters already require different
  techniques. PRD OT-P0-004, OT-P0-008 and OT-P1-003 now own portable routing
  and replaceability; the former five-starter-adapter commitment is not the
  current PRD target.
- Strategies have to declare their CPU/latency profile so the selector
  can implement \`auto\` mode coherently. This is one extra metadata
  table, not a real cost.
- Native-streaming strategies bypass most of the strategy abstraction
  — \`PassthroughStrategy\` is mostly a translation shim. That is fine;
  it still gives every native-streaming provider one consistent home.

## Cross-References

- [\`../../concepts/ARCHITECTURE.md\`](../../concepts/ARCHITECTURE.md) — system-level shape
- [\`../../internal/SEAMS.md\`](../../internal/SEAMS.md#streaming-chain-seams-audio-tools-web-console-restoration-plan) — seam registry
- [\`../../internal/DECISIONS.md\`](../../internal/DECISIONS.md) — durable decision record
- [\`../../internal/PROBLEMS.md\`](../../internal/PROBLEMS.md) — current drift the target architecture closes
- [\`../../reference/configuration.md\`](../../reference/configuration.md#streaming-stt-control-surface) — operator-tunable levers
- \`packages/proto/schemas/audio-tools/v1/stt/stt.proto\` — wire shape (\`TranscribeStreamEvent\` oneof)
# Provider tiers and BYOK fallback

Audio-tools prefers an available local STT provider. When local providers are
unavailable, the chain selects a configured BYOK provider (including the
encrypted-store default when a caller supplies no explicit credential);
browser speech is the final client-side fallback. BYOK credentials are managed
through \`audio-tools settings providers\` and are never returned by health or
capability endpoints. A missing credential is reported as an actionable,
optional provider absence rather than as a failure of unrelated capabilities.

The preceding tier-selection description is existing implementation context,
not the full consent contract. Native browser speech may use an external
service and cannot be advertised as local/offline merely because it is exposed
by a browser API. Under OT-P0-004, any fallback must satisfy prior processing
destination and spend policy and show the actual route and capability. A stored
credential or selected browser fallback is not proof that those controls are
qualified.
`;export{e as default};
