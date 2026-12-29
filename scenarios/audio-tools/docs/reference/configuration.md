# Configuration — Audio Tools

> Plan: `~/.vrooli/plans/audio-tools-greenfield-scenario-web-console-adoption.md`

## Environment variables

| Variable | Default | Effect |
|---|---|---|
| `AUDIO_AI_ENABLE_BYOK` | `true` | Enables the BYOK tier in all three provider chains. |
| `AUDIO_AI_ENABLE_VROOLI` | `false` | Allows the Vrooli/LPBS tier, subject to the stored provider routing setting and each route's admission rules. |
| `AUDIO_AI_ENABLE_LOCAL` | `true` | Enables the Local tier. |
| `AUDIO_WHISPER_URL` | `http://localhost:8090` | Local STT resource. |
| `AUDIO_SPEECH_ACTIVITY_URL` | unset | Optional speech-activity resource base URL. VADSegment and OverlapAgree open one WebSocket session per stream; if it is unset or unavailable, both report and use their energy VAD fallback. |
| `AUDIO_KYUTAI_URL` | `http://localhost:8094` | Local Kyutai streaming STT resource. |
| `AUDIO_KYUTAI_MODEL_ID` | `kyutai/stt-1b-en_fr` | Exact Kyutai model provenance recorded on evaluation and qualification evidence. Set this whenever `KYUTAI_STT_HF_REPO` changes; a new model requires a fresh promotion profile. |
| `AUDIO_SHERPA_URL` | `http://localhost:8881` | Native local TTS, streaming STT, speaker, and separation resource. |
| `AUDIO_RUMBLE_VLLM_URL` | `""` | Optional externally managed vLLM endpoint for explicit Rumble batch STT; no resource starts or downloads are performed. |
| `AUDIO_TTS_BACKEND` | `auto` | Local TTS runtime selection: `auto`, `kokoro`, `kale-onnx` (candidate evaluation), or `sherpa-onnx` (explicit shared Kokoro adapter). |
| `AUDIO_OLLAMA_URL` | `http://localhost:11434` | Local summarize resource. |
| `AUDIO_LPBS_BASE_URL` | `""` | LPBS base URL (Vrooli tier). |
| `VROOLI_HOSTED_SPEECH_POLICY_PATH` | unset | Path to the owner-supplied deployment policy for hosted batch speech. Omitted features stay disabled. |
| `AUDIO_LPBS_APP_BUNDLE_KEY` | `audio-tools` | LPBS app-bundle key for usage attribution. |
| `AUDIO_AVAIL_TTL_BYOK` | `5m` | BYOK availability cache TTL. |
| `AUDIO_AVAIL_TTL_VROOLI` | `30s` | Vrooli availability cache TTL. |
| `AUDIO_SUMMARIZE_DEFAULT_MODEL` | `summarize.audio_tools` | Audio Tools scoped summarize role, resolved by resource-ollama; `resource-ollama policy resolve --role summarize.audio_tools` shows its current model. Empty or known reasoning defaults are coerced to the scoped role at startup. |

The hosted batch policy declares which prepared-result transcription and preset synthesis routes this deployment may use. Unset policy paths leave both routes off. Use the same owner-reviewed policy as LPBS and AI Gateway. Audio Tools uses the declared features and maps the listed canonical voice IDs to the approved provider presets. Its LPBS origin must use HTTPS or loopback HTTP. Explicit hosted requests still require verified consumer identity, Vrooli routing enabled in both the process and stored configuration, and LPBS entitlement and credit admission.

Declares optional resource dependencies (`whisper`, `speech-activity`, `kyutai-stt`, `sherpa-onnx`, `kokoro`, `kale-tts`, `ollama`, `postgres`) so Audio Tools can start without local models. Speech Activity is opt-in and never blocks local STT: VAD strategies log whether the session is using neural scoring or energy fallback. Whisper uses `startup_policy=ignore` and starts on demand through batch STT recovery; Sherpa is preferred for streaming when its attached or managed runtime is serviceable. TTS resources use `startup_policy=ignore` and make bounded, single-flight starts on demand. `auto` uses the declared local TTS order: it tries Kale Nano only as a conditional candidate when the runtime reports a loaded model, then falls through to Kokoro when Kale is unavailable. That conditional route does not promote Kale; it remains a candidate pending real published weights/provenance and joined quality, lifecycle, and footprint evidence. `AUDIO_TTS_BACKEND=kale-onnx` is for controlled candidate evaluation only.

To exercise Sherpa's quantized Kokoro model explicitly, set
`AUDIO_TTS_BACKEND=sherpa-onnx` and point `AUDIO_SHERPA_URL` at an attached
Sherpa server with Kokoro TTS enabled and its model data installed. The
[Sherpa local-attach guide](../../../../resources/sherpa-onnx/docs/LOCAL-ATTACH.md)
documents that setup. Sherpa is not part of automatic fallback while its
managed release and quality gates remain open. This route preserves Kokoro's
canonical voice mapping and uses a separate `sherpa-onnx:kokoro` cache
namespace, so event-cache replay remains isolated from standalone Kokoro
output. The optional LPBS scenario dependency remains flag-off.

Rumble is an explicit, unqualified batch route. Configure an existing vLLM
server that implements the model's OpenAI-compatible audio chat contract, then
select it for one request:

```sh
audio-tools stt transcribe --file recording.wav --model rumble-2-flash
```

The route is unavailable unless `/health` succeeds and `/v1/models` reports
the declared runtime model. Leaving `--model` empty keeps the Whisper path.
Audio Tools does not install vLLM or load Rumble weights; memory, latency, and
recognition quality remain unmeasured.

How this scenario is configured — env vars consumed by the binaries,
the `.vrooli/service.json` manifest, and the per-user CLI config file.

The lifecycle (`vrooli scenario start`, `make start`) sets every
required variable automatically. You only need this reference when
running a binary by hand or when a scenario adds a new variable.

## Environment variables

### Required at runtime (set by the lifecycle)

| Variable | Range / format | Purpose |
|---|---|---|
| `API_PORT` | `15000-19999` | Port for the Go API server |
| `UI_PORT` | `20000-24999` | Port for the production UI server (`ui/server.js`) |

If the scenario adds WebSocket channels on the existing API or UI server, do
not add another `ports` entry. Declare an additional port only when the
scenario starts a separate listener process.

The canonical bands all sit below 32768 so Linux never hands out the
ports as outbound source ports. See the project-level
[port-allocation reference](../../../../docs/reference/port-allocation.md)
for the full policy.

### Optional overrides

| Variable | Default | Purpose |
|---|---|---|
| _(none)_ | — | The SQLite file location is **not** configurable through the environment. It is resolved from the scenario's own identity by `api-core/storage`, so no inherited variable can point one scenario at another's database. To relocate storage for a test run, set `VROOLI_STORAGE_ROOT`, which redirects the whole class tree and stays scenario-agnostic. |
| `API_TOKEN` | unset | Shared bearer token for CLI ↔ API auth (only enforce in production deployments). |
| `UI_BASE_URL` | (resolved by `@vrooli/api-base`) | External UI URL when the scenario is iframe-embedded. |

The browser UI does not read `API_PORT` directly. It resolves API calls through
the UI origin, and `ui/server.js` proxies `/api/*` plus the scenario's Connect
RPC namespace to the API process using the lifecycle-provided `API_PORT`.

### Scenario-prefixed CLI variables

`cli-core` derives a standard set of env vars from the scenario name.
For `audio-tools` the prefix is the scenario id upper-cased with
hyphens replaced by underscores (so `my-scenario` → `MY_SCENARIO`).
The following are recognised, in precedence order (first-found wins);
substitute your scenario's prefix for `<PREFIX>`:

| Purpose | Variables |
|---|---|
| API base URL | `<PREFIX>_API_BASE`, `<PREFIX>_API_URL`, `VROOLI_API_BASE` |
| API port | `<PREFIX>_API_PORT` |
| API token | `<PREFIX>_API_TOKEN`, `VROOLI_API_TOKEN` |
| Config dir | `<PREFIX>_CONFIG_DIR`, `VROOLI_CLI_CONFIG_DIR` |
| HTTP timeout | `<PREFIX>_HTTP_TIMEOUT`, `VROOLI_HTTP_TIMEOUT` |

> **Do not** set the un-prefixed `API_PORT` for a CLI invocation —
> when CLIs run inside web-console terminals it leaks across scenarios.
> Use the scenario-prefixed form or the `--api-base` flag.

## Service manifest (`.vrooli/service.json`)

Single source of truth for everything the lifecycle needs to know.

| Section | Owns |
|---|---|
| `service` | name, display name, description, version, category, maintainers, repository URL |
| `ports` | port-name → env-var + range mapping (lifecycle allocates from these) |
| `cli` | command name, install scripts (per OS), invoke shape, freshness inputs |
| `lifecycle.health` | `/health` endpoint, startup grace period, periodic checks |
| `lifecycle.setup` | build steps + idempotency conditions (binary present, UI bundle fresh) |
| `lifecycle.develop` | how to start the running scenario |
| `lifecycle.stop` | how to shut down cleanly |
| `environment` | static env vars set for every lifecycle step |
| `dependencies.resources` | shared local resources (postgres, redis, qdrant, …) |

The template ships with `dependencies.resources: {}` — SQLite is
in-process, so no resource is required. Scenarios add resources here
when they need shared infrastructure.

## Deterministic streaming-fault values

When—and only when—the target has a live server-owned routed-isolation lease
(both database and file roots) and the request carries `X-Vrooli-Test-Mode: 1`,
a qualification client may set `X-Audio-Tools-STT-Fault` to exactly one bounded
fault value:

| Value | Effect |
|---|---|
| `provider_busy` | Emits the typed `stt_busy` terminal error before provider work begins. |
| `close_after_chunk:N` | Closes the socket after forwarding chunk `N` to the pipeline. |
| `close_after_commit:N` | Closes after durable commit `N`, before final/done. The committed segment and replayable audio remain in the v2 session ledger. |
| `pause_reads_after_chunk:N:MS` | Pauses server reads after accepted chunk `N` for `MS`; both are 1–10000. |
| `delay_processed_ack_ms:MS` | Delays the terminal `processed_acknowledgement` by `MS` (1–10000). |
| `suppress_processed_ack` | Withholds processed coverage, retains the replay tail, and emits `incomplete_coverage` plus a failed terminal `done`; it must never be interpreted as success. |

These are explicit test seams for fault qualification, not operator controls or
customer-facing API options. They are metadata-only in logs and never include
audio or transcript payloads.

## Schema bootstrap

Schema is owned per-domain. `api/internal/<dom>/schema.sql` declares
each domain's tables and is embedded into the binary via `go:embed`
from `api/internal/<dom>/schema.go::Schema()`. Cross-cutting
infrastructure (postgres extensions, custom types, cross-domain views)
lives in `api/internal/database/system.sql` — empty by default in
SQLite scenarios.

The shared registry at `api/internal/modules/registry.go::AllSchemas()`
collects them in order (system first, then domains alphabetical), and
`apidb.EnsureSchemas(ctx, db, modules.AllSchemas()...)` from
`api-core/database` applies them at startup. The path is idempotent —
all DDL uses `CREATE TABLE IF NOT EXISTS` / `ALTER TABLE … ADD COLUMN
IF NOT EXISTS`, so re-runs on every boot are no-ops.

Adding a column lands in the same diff as the Go struct field, the
repository scan, and the proto wire shape — single location, single
edit. Drops/renames in production data need the brownfield
versioned-migration helpers (`Migrate` / `MigrationProvider` in
`api-core/database`, deferred until the first scenario hits the pain).

See [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md#domain-owned-schema)
for the design rationale and [`../internal/SEAMS.md`](../internal/SEAMS.md)
for the per-seam table including `notes.Schema` and
`database.SystemSchema`.

## CLI config file

The scenario CLI persists per-user configuration to a JSON file.
Resolution order (first match wins):

1. `${<PREFIX>_CONFIG_DIR}/config.json` (the scenario-prefixed env var; see "Scenario-prefixed CLI variables" above)
2. `${XDG_CONFIG_HOME}/vrooli/audio-tools/config.json`
3. `~/.vrooli/config/audio-tools/config.json`
4. `~/.config/vrooli/audio-tools/config.json`

File shape:

```json
{
  "api_base": "http://localhost:15001/api/v1",
  "token": "optional-auth-token"
}
```

Set values via the CLI rather than editing the file directly:

```bash
audio-tools configure api_base http://localhost:15001/api/v1
audio-tools configure token "<token>"
```

## API-base resolution precedence

When the CLI calls the API, the base URL is resolved in this order
(first match wins):

1. `--api-base <url>` flag
2. Scenario-prefixed env vars (above)
3. CLI config file (`api_base` field)
4. Vrooli lifecycle port detection (`vrooli scenario port audio-tools API_PORT`)
5. Compile-time default (only set if explicitly configured in `app.go`)

If none of these resolve, the command exits with an actionable error
("API not available — try `--auto-start` or `vrooli scenario start
audio-tools`").

## Streaming STT control surface

The streaming STT pipeline ([`../domains/stt/streaming-pipeline.md`](../domains/stt/streaming-pipeline.md))
exposes the operator-tunable levers below (strategy levers plus
the egress-gate levers in the next subsection). They are read once per
streaming session by `StrategySelector` and apply to the Connect bidi stream.
The defaults match the pre-extraction
web-console behavior — operators only adjust them to trade latency,
CPU, or quality.

| Lever | Type | Default | Range | Audience | Trade-off |
|---|---|---|---|---|---|
| `stt.engine_id` | string (manifest id) | empty (live policy) | from `ListEngines` | operator | Active STT engine. Empty means the live policy ranks `low_footprint` → `native_streaming` → `accelerated` and picks the best serviceable engine; this makes Sherpa Zipformer the preferred native streamer when healthy. An explicit id pins one. `whisper-local` = native whisper.cpp batch (VAD/overlap/buffered). `kyutai` = native Kyutai streaming (Passthrough only). `sherpa-streaming` = native sherpa-onnx Zipformer streaming with punctuation/casing, low-footprint and attach-only until a signed adapter ships. Only the Local tier honors it; BYOK/Vrooli stream natively. Read valid ids from `ListEngines`/`audio-tools stt engines` — never hardcode. Switching consults `GetEngineSwitchImpact` (shared-resource awareness). |
| `stt.streaming_mode` | enum: `auto`, `off` | `auto` | — | operator | `off` forces a single batch `Transcribe` at `StreamEnd` — cheapest, no partials. `auto` selects the best (strategy, provider) pair for the negotiated tier and fails closed if no streaming-capable provider is usable; it never silently buffers an unlimited turn. |
| `stt.strategy_preference` | enum: `auto`, `vad`, `overlap` | `auto` | — | operator | `vad` = silence-bounded segments; one Segment per utterance, lower CPU. `overlap` = growing-buffer LocalAgreement-N with VAD-anchored triggering, word-aligned cursor advance, and bounded agreement window; incremental Segments mid-utterance. Ignored for native-streaming providers (Deepgram, Azure, Google, future LPBS). `auto` picks per-provider defaults: **Local Whisper → `vad`** (the seamless one-segment-per-utterance default), native-stream providers → `passthrough`. Pick `overlap` explicitly if you want mid-utterance incremental commits; it is no longer the auto default while its low-latency UX is being honed (2026-05-29). See PROBLEMS.md "OverlapAgree commit gap" for the algorithm history. |
| `stt.vad_silence_ms` | integer | `1200` | `200–3000` | operator | Silence window that closes a VAD segment. Lower = snappier but may chop natural pauses; higher = preserves long sentences, increases end-of-segment latency. Only meaningful when `VADSegmentStrategy` is active. |
| `stt.vad_preview_interval_ms` | integer | `250` | `0` or `>=200` | operator | Minimum new audio between live VAD previews. The default 250 ms lets a startup extraction window reach the preview lane immediately while retaining bounded, single-flight provider load; `0` disables live previews. |
| `stt.overlap_window_ms` | integer | `2000` | `1000–5000` | operator | Sliding window size for `OverlapAgreeStrategy`. Bigger = better agreement, more CPU per partial. Only meaningful for Local Whisper + `overlap`. |
| `stt.overlap_commit_runs` | integer | `2` | `2–4` | operator | How many consecutive sliding-window runs must agree on a prefix before it commits from `Partial` → `Segment`. Higher = more stable text, longer commit latency. |
| `experiment.overlap_max_window_ms` | integer | `10000` | per-run experiment override | agent/operator | Hermetic eval/experiment-only ceiling for overlap-agree's uncommitted tail before force-commit. Lower = bounds worst-case tail latency and repeated Whisper work earlier; too low can force-commit less-agreed text. It is snapshotted in the experiment recipe and does not mutate live `stt_stream_config`. |
| `experiment.augmentation.snr_db` | repeated number | `12` when augmentation is enabled without an explicit grid | per-run experiment override | agent/operator | SNR grid for generated-noise and competing-voice overlays. Lower values make the interferer louder relative to the target. Stored in the experiment recipe; no live STT or speaker config row is mutated. |
| `experiment.speaker.target_profile_id` | string | empty | per-run experiment override | agent/operator | Enrolled speaker profile used as the target identity for experiment-only extraction and verification. Required when a speaker condition enables either stage. |
| `experiment.speaker.extraction_enabled` | bool | `false` | per-run experiment override | agent/operator | Binds target-speaker extraction into the eval `Segmenter` for this experiment only. Does not mutate `speaker.extraction_enabled`. |
| `experiment.speaker.verification_enabled` | bool | `false` | per-run experiment override | agent/operator | Binds egress speaker verification into the eval `Segmenter` for this experiment only. Does not mutate `speaker.enabled` or `speaker.mode`. |
| `experiment.speaker.ablation_enabled` | bool | `false` | per-run experiment override | agent/operator | Evaluates extraction/verification off/on combinations over the same realized input so reports can show recovery/dropped-word deltas. Phase 6 exposes these as condition-suffixed strategy rows; Phase 7 adds first-class attribution. |
| `stt.session_idle_timeout_ms` | integer | `30000` | `> 0` (`<= 0` → default) | operator | Ends a streaming session after this many ms of **inactivity** (no inbound audio); the deadline resets on every audio frame. Replaces the old hard 5-minute *absolute* WebSocket cap that fired on active speakers and dropped the tail. Every close path (idle-timeout, client `done`, cancel) drains and flushes the in-flight tail **before** the socket closes (drain-then-close), so no teardown loses audio. Lower = frees the backend sooner after the user stops; higher = tolerates longer silences mid-session. Applies to both transports and both strategies. |
| `stt.overlap_max_stall_rejects` | integer | `0` | `0–10` (`0`=disabled) | operator | OverlapAgree **stall-fallback**. On hard audio / jittery word timestamps, LocalAgreement can keep producing hypotheses that diverge from the committed prefix; the divergence-reject path then commits nothing and the uncommitted tail grows toward the 10s `max_window_ms` net. The quality-first default is `0`: the bounded max-window path retains audio and retries with backoff instead of best-guessing divergent text. Operators may set 1–10 for snappier but lower-confidence recovery. It never silently discards audio: failed or empty provider results retain the pending window and emit an error. Only meaningful for Local Whisper + `overlap`. |

Overlap-agree compares candidate prefixes by lowercasing each whitespace token
and stripping Unicode punctuation/symbols for comparison only. The emitted
segment text remains the first agreeing hypothesis verbatim, so punctuation
normalization cannot rewrite committed user-visible text. Token-boundary
changes remain strict: `D.C.` and `DC` agree, but `well-known` and
`well known` do not become the same token sequence.

Lever rules (per [architecture-lenses]):

- All levers have safe defaults that produce working behavior.
- Levers are monotonic where applicable — increasing a value moves
  the system in one consistent direction (more CPU, more latency, more
  stable text, …).
- The selector refuses incompatible combinations via the matrix in
  [`../domains/stt/streaming-pipeline.md`](../domains/stt/streaming-pipeline.md#strategy--provider-compatibility);
  forbidden pairs raise a typed error at session start rather than
  degrading silently.
- Setting these levers does NOT pick a provider — speech provider tier
  precedence remains Local → BYOK → Vrooli/LPBS; summarization retains its
  BYOK → Vrooli → Local order defined in
  the PRD.

### Egress gate (post-recognition quality)

Every user-facing STT transcript passes through the shared
**post-recognition egress policy** (`internal/stt/quality/`) before it
leaves audio-tools. Streaming still runs the underlying `egress.Gate`
per segment; unary Connect `Transcribe`, buffered fallback output, and
diagnostics readiness previews apply the same policy to the final chain result. A
stage may `Drop` (suppress entirely, excluded from final text), `Reject`
(suppress text, emit a speaker-rejection event on streaming paths), or
`Emit`.

| Lever | Type | Default | Range | Audience | Trade-off |
|---|---|---|---|---|---|
| `stt.hallucination_filter_enabled` | bool | `true` | — | operator | Text-domain stage: drops segments whose text matches Whisper's known silence-hallucination phrases ("thank you for watching", "please subscribe", …). Off = raw text passes through (debugging). |
| `stt.vad_filter_enabled` | bool | `true` | — | operator | Requests the faster-whisper silence filter on final batch calls. Short growing previews bypass it. The managed whisper.cpp adapter drops this option and reports `X-Vrooli-Whisper-Vad-Filter: unsupported`. A response log of `vad_filter_status=unconfirmed` means there is no evidence the backend honored the request. Native VAD requires separate model configuration. Streaming segmentation and post-recognition checks remain independent. |
| `stt.no_speech_threshold` | double | `0.6` | `(0, 1]` | operator | Signal-domain stage: a segment drops when its mean `no_speech_prob` **exceeds** this **and** `avg_logprob` is below `logprob_threshold`. Higher = more permissive (fewer drops). |
| `stt.logprob_threshold` | double | `-1.0` | `[-10, 0)` | operator | Paired with `no_speech_threshold`. A segment must clear **both** conditions to be dropped, so a confidently-decoded segment containing a pause is kept. Lower (more negative) = more permissive. |

Stage applicability is capability-derived, not engine-name-branched:
the signal-domain stage only fires for engines whose manifest declares
`provides.confidenceSignals` (Whisper does; a native-streaming engine
that reports none has the stage skipped gracefully). The engine
manifest is the source of truth for which stages a given engine runs;
these levers remain the operator tunables those stages read.

Unary `TranscribeResponse` includes `filtered`, `filter_reason`, and
`policy_details`. When `filtered=true`, `text` is intentionally empty
because the configured egress policy suppressed a known silence
hallucination, low-confidence silence/noise, or equivalent non-user-facing
output. Diagnostics reports the same decision as readiness metadata:
`diagnostic_scope=asr_readiness` still means the provider accepted and
processed audio; `transcript_filtered=true` means the smoke transcript
was not displayed because the quality policy filtered it.

Saved recording jobs can opt into anonymous multi-speaker diarization through
the File Try checkbox or `audio-tools stt recording-submit --diarize-speakers`.
For a one-shot file, use `audio-tools stt transcribe --diarize-speakers`.
When available, results include source-timed speaker turns and word-level
`speaker_id` values such as `speaker_1`; IDs are scoped to one recording and do
not identify enrolled people. Overlapping turns remain separate, while words
without a clear timing match remain unlabeled. If the local diarization service
is unavailable, the lexical transcript is still returned and
`policy_details.speaker_diarization=unavailable` reports the degraded result.
`policy_details.speaker_diarization=available` confirms that speaker turns were
returned; `partial` means invalid turns outside the source duration were
withheld and small final-frame overrun was clamped. The separate
`recording_speaker_attribution` detail reports
`available` when every timed word has a speaker, `partial` when only some do,
`turns_only` when no word-level attribution could be produced, and `unavailable`
when no trustworthy turns remain or diarization failed. A turns-only result
still includes the lexical transcript and speaker time ranges, but it does not
associate transcript words with those speakers.
Requesting diarization bypasses enrolled-speaker filtering so all voices in the
recording remain eligible for transcription. Recording jobs use checkpointed
local transcription so speaker turns can be joined to word timestamps. For a
single-speaker file, the CLI also offers
`audio-tools stt transcribe --skip-speaker-verification` when the source is
not expected to match an enrolled profile.
This capability has been integration-tested on a public meeting excerpt, but
has not been qualified for running, whispering, poor microphones, or natural
public-space noise. Timed WebVTT downloads include voice tags only when the
result reports diarization as available.

### Diagnostics STT quality smoke

Diagnostics run two STT layers. **Readiness** (above) proves the provider
chain accepts audio. **Quality smoke** additionally grades two tiny bundled
fixtures through the *same* egress policy, so a diagnostics run can validate
the shared STT quality policy without a full Dictation Studio experiment.

| Fixture | Kind | Intent | Pass rule |
|---|---|---|---|
| `no_speech_silence` | `no_speech` | Silence must stay silent | Post-policy transcript is empty. A surviving transcript = hallucination leak → **fail** |
| `clean_speech` | `speech` | A known clip transcribes roughly right | Normalized WER ≤ `0.34` (lenient) → pass; over → **warn** |

The clean-speech WER threshold (`cleanSpeechWERThreshold`, default `0.34`) is
deliberately lenient: diagnostics grade a live model on a ~2 s clip, so the
goal is catching gross breakage (empty/garbage output), not accuracy
benchmarking. Corpus-grade grading stays in the eval harness.

The STT step emits these quality fields in `details` (visible via
`audio-tools diagnostics run --json`):

- `quality_assessed` — `true` when the smoke layer ran, else `false`.
- `quality_status` — aggregate `pass` \| `warn` \| `fail`.
- `quality_hallucination_detected` — any no-speech leak or filtered known phrase.
- `quality_fixtures` — JSON array; per fixture: `fixture_id`, `expected_kind`,
  `status`, `wer`, `wer_threshold`, `transcript_filtered`, `filter_reason`,
  `hallucination_detected`, raw/filtered lengths, and a **bounded, safe**
  `preview` (always empty for no-speech, so filtered hallucination text is
  never shown as successful output).

A quality **fail** flips the STT step (`error_code=quality_smoke_failed`) so a
green suite cannot hide a regression; readiness stays reported as reachable.
A quality **warn** keeps the step green. When quality warns or fails, run a
Dictation Studio experiment for corpus-grade analysis.

### Speaker isolation ("only my voice") — audio-domain stage

Configure enrolled voices separately from StreamConfig with `SpeakerConfig`
and the Audio Tools speaker commands. The local `speaker-verification`
resource owns enrollment and verification. For an enabled recording with
bound profiles, Audio Tools can start the declared local verifier on a
connection failure. It retries the metadata probe once. A status check,
a custom endpoint, or `STT_AUTO_ENSURE=false` leaves the worker alone.
Recovery never replays a recording to start the worker.

A profile is one
identity holding **N labeled enrollment clips** (different devices / speaking
styles); the resource trims each clip to its voiced span before embedding (Silero
VAD by default, automatic fallback to energy VAD when the model load fails) and
verifies via **max-cosine across all clips in the profile** (the v0.4 scoring
model — centroid aggregation was dropped because spectrally divergent enrollment
clips pulled the mean toward neutral and depressed genuine scores). In filter mode the same identity check applies
to uploads and streaming segments. A verified nonmatch is rejected even
during warm-up and after a strong previous match. After warm-up the
smoothed session score must also pass. Missing audio, too little voice or
an unavailable verifier can reach review only with explicit fallback.

| Lever | Type | Default | Audience | Trade-off |
|---|---|---|---|---|
| `speaker.enabled` | bool | `false` | operator | Master switch. Off omits the audio-domain stage entirely (zero overhead). |
| `speaker.mode` | enum: `off`, `filter`, `advisory` | `filter` (when enabled) | operator | `filter` rejects non-matching segments; `advisory` scores only (never blocks); `off` skips the stage. |
| `speaker.threshold` | double | `0.5` | operator | Match threshold for segment verification and the smoothed session score. Higher = stricter (more false rejections); lower = more permissive (other voices leak through). **Calibrate against real voices — see below.** |
| `speaker.profile_ids` | string[] | `[]` | operator | Enrolled profiles to match against. At least one required when enabled. |
| `speaker.reject_behavior` | enum: `drop`, `show-muted` | `drop` | operator | What the consumer does with a rejected segment. |
| `speaker.fallback_without_verification` | bool | `false` | operator | In filter mode, allow degraded drafts when identity cannot be established. Leave off to require a positive match for every segment. |
| `speaker.min_decision_seconds` | double | `3.0` | operator | Voiced seconds required before applying the smoothed session threshold. `0` uses the default. |
| `speaker.score_smoothing` | double | `0.4` | operator | EMA alpha `(0,1]` on per-segment scores so the session decision stops swinging mid-utterance. `0` uses the default. |

**Canonical default threshold = 0.5** across all layers (engine manifest,
`DefaultSpeakerConfig`, the persisted-config default, and the resource
`/v1/verify` form). This is a *starting* value: the right cutoff depends on the
ECAPA embedding distribution for your enrolled voices and room. **Calibrate it
live** — enroll 3–5 real clips (normal + whisper + a second device), then drive a
real-mic session and a second person; confirm the genuine session score lands in
a confident band above the cutoff and the impostor clearly below, and adjust
`speaker.threshold`. Record the chosen number here when set.

Resource-side embedding knobs (env vars on the `sherpa-onnx` resource,
not per-session levers): `SPEAKER_VAD` (`silero`|`energy`|`none`, default
`silero` — falls back to `energy` automatically when the Silero weights are not
loadable), `SPEAKER_MIN_ENROLL_VOICED_SECONDS` (`3.0`),
`SPEAKER_MIN_VERIFY_VOICED_SECONDS` (`1.0`), `SPEAKER_SELF_CONSISTENCY_THRESHOLD`
(`0.5`, see below), and `SPEAKER_EMBED_DENOISE` (default off — spectral denoise
before embedding; off because it can distort timbre and hurt ECAPA, and VAD trim
already removes the dominant silence diluter). `SPEAKER_SCORE_AGG` is no longer
read — scoring is unconditionally max-over-clips.

**Self-consistency at enrollment.** Every enrolled clip is scored against the
strongest existing clip in the profile (max cosine). When that score is below
`SPEAKER_SELF_CONSISTENCY_THRESHOLD`, the enroll response sets
`self_consistency_warning: true` and the resource surfaces
`self_consistency_score` and the matched existing clip. The new clip is **stored
either way** — the warning is informational. The intent: tell the operator a
clip recorded in substantially different conditions (a different mic, heavy
background noise, a different room) may not help recognition; re-record in
conditions that resemble verification time. The first clip in a fresh profile
has no self-consistency to check; its score is reported as `-1.0` and the
warning is `false`. The verify response surfaces `best_clip_id`,
`best_clip_label`, `best_clip_score`, `n_clips`, and `vad_model` so an operator
can see *which* enrollment matched and under *which* VAD.

The engine manifest's `speakerIsolation.active` field selects the verification
method that controls which words can leave the server. Extraction changes
the audio sent to recognition.

### Target-speaker extraction

Extraction attempts to isolate an enrolled speaker's audio before recognition.
The resource separates source candidates and scores their embeddings against
the enrolled profile. The SpeechBrain resource provides a SepFormer
two-speaker separator and ECAPA embeddings. The `sherpa-onnx` adapter's
Spleeter model separates vocals from accompaniment. Audio Tools treats it
as unavailable for isolating one voice from other speakers.

| Lever | Type | Default | Audience | Trade-off |
|---|---|---|---|---|
| `speaker.extraction_enabled` | bool | `false` | operator | Requires `speaker.enabled=true`, a bound profile and a speaker separator. Default Whisper streaming uses 1.5 s PCM windows to allow 500 ms of pauses above the usual one second of voiced audio. |

```bash
# Enable (after enrolling + binding a profile, as above):
audio-tools stt speaker-config --extraction-enabled true
```

Extraction runs on the batch and Whisper PCM ingress paths. If the resource
fails, reports no match, or returns a different PCM window length, extraction
keeps the original audio. Batch responses report `speaker_extraction_applied`
and the degradation reason. The independent verification stage still decides
whether the configured policy permits recognition and text output.

In advisory mode, batch and streaming extraction can retain the original
audio if separation weakens the enrolled voice. With SpeechBrain SepFormer
WSJ02Mix, ECAPA VoxCeleb and Silero, Audio Tools verifies the separated
candidate first. If it matches and differs from the input, one additional
check compares the original against the same profile. Both must match and
the original must score at least 0.10 higher to win. This can preserve words
but can also retain background voices. Filter mode skips this comparison.
Streaming still verifies the final segment independently.

Default Whisper streaming allows 500 ms per separation window. A timeout
skips further separation for the turn. The server also skips a window
shorter than the resource's minimum voiced duration. Failed extraction
preserves the original audio and marks affected speech as degraded.
With speaker verification active, previews have no verified audio span
and stay hidden. The CLI withholds degraded text.

The experimental [`--segment-separation` option](cli-commands.md) moves
separation after voice activity detection for one new `whisper-local` VAD
stream. The server checks that filtering and extraction are enabled and
that the worker has clips for every configured profile. It confirms the
option before the CLI sends audio. Each completed span gets up to six
seconds for separation. A timeout skips further separation on this turn.
The recognizer and verifier use the same span. This can recover longer
utterances when short windows time out on CPU, at a cost of several seconds
per span. It leaves the saved configuration and Pan's default unchanged.

**Default posture: OFF.** Verification ships disabled (`speaker.enabled=false`,
effectively `mode=off`) so the gate adds zero overhead until an operator opts
in. Turning it on is a single CLI call once a profile is enrolled:

```bash
# Enroll your voice, then confirm it:
audio-tools stt speaker-status

# Bind the profile and switch on filter mode:
audio-tools stt speaker-config --enabled true --mode filter --profiles "<profile-id>" --threshold 0.35

# Advisory mode scores without blocking while you tune the threshold:
audio-tools stt speaker-config --mode advisory
```

> **Prerequisite — enrollment fidelity.** Reliable matching depends on the
> enrollment audio being preprocessed the same way the verify path is. The
> enroll handler normalizes uploaded audio to canonical PCM (16 kHz mono
> s16le) and WAV-wraps it before embedding — identical to the per-segment
> verify path — so the enrollment and verification embeddings are comparable.
> After enrolling, re-confirm the threshold (`0.35` default) against your own
> voice in `advisory` mode before committing to `filter`.

> **Missing audio.** When verification is active and a segment lacks
> usable audio, strict filtering rejects the segment. Advisory mode or
> an explicit fallback policy can allow a degraded draft for review.

### Streaming noise suppression

`audio-tools stt stream-config --denoise true` enables FFmpeg `afftdn` before
recognition for Whisper's VAD and overlap strategies. It defaults off and
requires local FFmpeg. When FFmpeg is unavailable, the stream uses its original
audio. Batch transcription and native-streaming passthrough do not use this
stage. The operator-facing switch controls enablement. The internal graph uses
a −70 dB noise floor and FFmpeg's other defaults. This floor was selected in a
matched VCTK development-corpus screen to preserve attenuated speech; it is not
held-out or microphone qualification. Its 25 ms analysis delay is compensated
in output sample positions and the tail is drained at normal EOF.

This spectral filter can attenuate or alter speech as well as background sound.
Improved transcription depends on the source and noise conditions.
On the separate CC BY 4.0 Hey Lemon whispered-speech and CHiME-3 public-noise
diagnostics, the filter sharply worsened word error rate in every tested
environment and SNR. Leave it disabled for whispered or quiet audio unless a
matched comparison on the intended source improves recognition; see
[PROGRESS.md](../internal/PROGRESS.md) for source revisions and results.

### Browser microphone processing

Live and one-shot browser microphone capture request echo cancellation, noise
suppression, and automatic gain control. These are best-effort browser
constraints: unsupported browsers may ignore them, and actual processing varies
by device. They do not alter uploaded recordings or locally processed corpus
audio.

### Audio format: per-session declaration, not a lever

The inbound **codec is per-session client-declared, not an operator
lever**. Clients SHOULD declare it (WS `?format=` query param / Connect
`StreamStart.input_format`); when omitted, the `internal/audioformat`
substrate sniffs the first chunk's magic bytes. Declaring `pcm_s16le`
takes an ffmpeg-free fast-path. The canonical internal STT representation
(16-bit LE PCM, mono, 16 kHz) is **fixed, not tunable** — VAD RMS and
Whisper both depend on it. ffmpeg low-latency decode flags
(`-flush_packets 1`, decode-only, `-loglevel error`) are fixed-internal,
not levers, for predictable latency and a minimal untrusted-input surface.

Run `audio-tools stt formats` to see the known codec identifiers, the local
Whisper batch formats, FFmpeg availability, and the canonical PCM target.
Without FFmpeg, the local Whisper batch adapter accepts PCM, WAV, MP3, and
FLAC. WebM, Ogg, Opus, and AAC/M4A require FFmpeg. A codec listed for batch
still needs a ready provider and any enabled preprocessing. Run
`audio-tools tts formats` to see the supported synthesis output containers.

### Whisper concurrency

Local STT calls to the Whisper resource are bounded by a semaphore
(`DefaultWhisperConcurrency = 5`, matching the resource cap in
`resources/whisper/docs/API.md`). Over-limit callers **block (queue with
backpressure), never error**; a cancelled session releases its slot. This
is the true multi-session ceiling, upstream of the format layer — raising
it means scaling the Whisper resource, not just the bound.

## Summarize model policy

The local summarize provider uses Ollama. Audio Tools selects the
application-scoped `summarize.audio_tools` role and delegates concrete
model choice to `resources/ollama/model-policy.json`. The generic
`summarize.default` role remains available to other consumers.
`resource-ollama policy resolve --role summarize.audio_tools` shows the
Audio Tools model and fallback. Audio Tools keeps role-vs-model validation in
`api/internal/summarize/model_policy.go` and surfaces role/model inventory
through `SummarizeService.ListSummarizeModels`.

In a one-host 300-word evaluation, the 4B model retained 22/22 facts and the
1.7B model 14/22. The compact route is intended for ordinary speech summaries;
these results do not establish general fact-faithfulness. `/api/tags` reports installed models,
and Audio Tools does not pull missing models automatically. Reasoning-tuned
models are not promoted as the default because they are slower and can spend
output budget on internal reasoning. Empty or unsafe stored selectors coerce
to the Audio Tools scoped role at startup; explicit runtime model updates remain
available for controlled evaluation.

## STT streaming pipeline levers

The local Whisper provider hands every VAD-bounded audio segment to Whisper as
its own batch. Silence remains the preferred boundary, but uninterrupted
speech is force-cut at a bounded 15-second segment window so request cost and
retained PCM stay flat for long turns. Each cut carries the configured
pre-roll and uses bounded text-overlap deduplication. The operator-controlled
knobs trade boundary-word accuracy against perceived latency:

| Knob | Default | Bounds | Effect |
|---|---|---|---|
| `segmentSilenceMs` | `2500` | `800`–`3000` | Trailing silence before a segment closes. Longer = fewer cuts inside words. |
| `overlapBytes` | `8192` | `0`–`16384` | PCM16 carry-over (16 kHz mono) prefixed to the next segment. Higher = more cross-cut context, slightly more Whisper work. |
| `flushIntervalMs` | `500` | `100`–`5000` | Min interval between partial transcripts. |
| `minDeltaBytes` | `4096` | `512`–`32768` | Min audio delta before a partial transcript fires. |

### Profiles

Curated presets for `segmentSilenceMs` + `overlapBytes`. Selecting a profile
overlays only those two fields — raw knob edits afterwards stay in force.

| Profile | `segmentSilenceMs` | `overlapBytes` | When to pick |
|---|---|---|---|
| `latency` | 1200 | 2048 | Short utterances, demo flow, low-noise mic. |
| `balanced` | 2500 | 8192 | **Default.** Matches `DefaultConfig()`. |
| `accuracy` | 3000 | 16384 | Long dictation, noisy room, names/jargon-heavy speech. |

Higher values monotonically trade more end-of-utterance latency for fewer
mis-transcribed boundary words. Preset definitions live in
`api/internal/stt/pipeline/profile.go`; apply via `pipeline.ApplyProfile`.

The architecturally correct fix for boundary accuracy is
`OverlapAgreeStrategy` (built in `internal/stt/strategy/overlap_agree.go` but
not wired into the WS transport yet — tracked separately).

## Test/CI configuration

| File | Owns |
|---|---|
| `.vrooli/testing.json` | Test categories — lint, unit, business checks (endpoints, CLI commands), Lighthouse, bundle size |
| `.vrooli/lighthouse.json` | Lighthouse pages, thresholds, Chrome flags |
| `.vrooli/endpoints.json` | API endpoint manifest (path, method, status codes, request/response shapes, CLI mapping) |
| `.github/workflows/test.yml` | CI gate — UI lint + test, Go vet + race + coverage, E2E binary smoke |

These files are read by tooling (`vrooli scenario test`, `test-genie`,
the doc viewer) — keep them in sync with the code they describe.

## Cross-references

- [`QUICKSTART.md`](../QUICKSTART.md) — boot the scenario in 5 minutes
- [`api-endpoints.md`](api-endpoints.md) — endpoint reference
- [`cli-commands.md`](cli-commands.md) — CLI command reference
- [`../guides/troubleshooting.md`](../guides/troubleshooting.md) — fixes for env/port/lifecycle issues
- [`../concepts/ARCHITECTURE.md`](../concepts/ARCHITECTURE.md) — why these surfaces exist
