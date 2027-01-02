# Domains — Audio Tools

The target links below use PRD `portable-voice-v2` (2026-11-21), not the retired
pre-dictation numbering. They express obligations, not current completion. Shared
consumer adoption, hosted delivery and platform support require the evidence in
[TESTING.md](../internal/TESTING.md); see [INTEGRATIONS.md](INTEGRATIONS.md) for
actual provider wiring. The old embed package is not an adoption surface.

This document is the canonical map of product capabilities, bounded
contexts, and ownership for this scenario. Keep it current whenever a
domain is added, renamed, split, merged, or removed.


Use this document to answer:

- What product capabilities does this scenario expose?
- Which domain owns each concept, table, proto, endpoint, UI feature,
  CLI command, and test surface?
- Which concepts are shared, deferred, or deliberately not domains?

System-level architecture belongs in [`ARCHITECTURE.md`](ARCHITECTURE.md).
Workflow details belong in [`FLOWS.md`](FLOWS.md). Storage details
belong in [`DATA.md`](DATA.md).

## Domain Inventory

| Domain | Purpose | Primary Archetype | Owns Data | Surfaces | Requirements | Source Paths |
|---|---|---|---|---|---|---|
| stt | Speech-to-text (batch + streaming) with three-tier provider routing. | Streaming / chain-routed | Stream config, wakeword phrases, enrolled speaker embeddings, transcription usage rows. | API, CLI, UI | OT-P0-001 through OT-P0-006; OT-P0-008 | `api/internal/stt/`, `api/internal/ai/sttchain/`, `api/handlers/stt/`, `cli/domains/stt/`, `ui/src/audio-integration/hooks/voice/VoiceStreamProvider.tailDrop.test.ts`, `ui/src/audio-integration/turnJournal.test.ts`, `ui/src/features/diagnostics/`, `bas/cases/01-foundation/01-dictation/deterministic-incomplete-coverage.json`, `bas/cases/01-foundation/01-dictation/deterministic-provider-busy.json`, `bas/cases/01-foundation/01-dictation/deterministic-microphone-smoke.json`, `packages/proto/schemas/audio-tools/v1/stt/` |
| tts | Text-to-speech synthesis (batch + streaming) with on-disk cache. | Synthesis / chain-routed | Voice catalog snapshot, TTS config, content-addressable audio cache, playback events. | API, CLI, UI | OT-P1-004; OT-P0-009 | `api/internal/tts/`, `api/internal/ai/ttschain/`, `api/handlers/tts/`, `cli/domains/tts/`, `ui/src/features/diagnostics/`, `packages/proto/schemas/audio-tools/v1/tts/` |
| summarize | Text summarization with normalization preprocessing. | Inference / chain-routed | Per-call usage rows. | API, CLI, UI | OT-P1-004; OT-P0-009 | `api/internal/summarize/`, `api/internal/ai/summarizechain/`, `api/handlers/summarize/`, `cli/domains/summarize/`, `ui/src/features/diagnostics/`, `packages/proto/schemas/audio-tools/v1/summarize/` |
| audio | Audio file processing (transcode/trim/merge/split/fade/volume/normalize/metadata). | Pipeline / shellout | None (operates on multipart payloads). | API, CLI, UI | Supports canonical audio handling and OT-P0-009; no separate transformation expansion target | `api/internal/audio/`, `api/handlers/audio/`, `cli/domains/audio/`, `ui/src/features/diagnostics/`, `packages/proto/schemas/audio-tools/v1/audio/` |
| session | Voice-session pub/sub fan-out for live STT + TTS streams. | Pub/sub / streaming | Ephemeral in-memory session state. | API | OT-P0-001; OT-P0-005; OT-P0-009 | `api/internal/session/`, `api/handlers/session/`, `packages/proto/schemas/audio-tools/v1/session/` |
| settings | Operator configuration: provider defaults, per-capability precedence, BYOK creds (AES-GCM at rest). | CRUD / config | Provider config, BYOK secrets, voice overrides. | API, CLI, UI | OT-P0-004; OT-P0-008; OT-P0-009 | `api/internal/settings/`, `api/internal/store/`, `api/internal/byokstore/`, `api/handlers/settings/`, `cli/domains/settings/`, `ui/src/features/configuration/`, `packages/proto/schemas/audio-tools/v1/settings/` |
| models | Validated model/voice registry and deterministic default selection for STT, TTS, summarize, and speaker. | Read-only declaration / policy | The checked-in model seed; no mutable state. | API, CLI, UI | Supports model provenance and the maturation program; no separate feature expansion target | `api/internal/modelcatalog/`, `api/handlers/models/`, `cli/domains/model/`, `ui/src/features/models/`, `packages/proto/schemas/audio-tools/v1/models/` |
| usage | Per-operation usage history and dashboard rollups; not the customer billing ledger. | Reporting / diagnostic history | Usage rows (provider, op, ms, credits). | API, CLI, UI | OT-P0-007 (integration obligation); OT-P0-010 | `api/internal/store/usage.go`, `api/internal/usagereport/`, `api/handlers/usage/`, `cli/domains/usage/`, `ui/src/features/usage/`, `packages/proto/schemas/audio-tools/v1/usage/` |
| corpus | Record, annotate, play and export saved clips. | Local files | IndexedDB per browser and site | UI | OT-P0-006, OT-P0-009 | `ui/src/features/dictation-studio/clipStore.ts` |
| eval | Compare one local replay or run paired trials. | Measurement and replay | Local run directory and evidence store | UI, CLI | OT-P0-006, OT-P0-010, OT-P1-001 | `api/internal/evidence/`, `scripts/dictation_trials.py`, `ui/src/features/dictation-studio/LocalCorpus.tsx` |
| health | Report runtime readiness and dependency reachability. | Reporting / query | No product data. | API, UI | Supports OT-P0-005 and OT-P0-008; liveness is not qualification | `api/handlers/health/`, `ui/src/features/overview/`, `packages/proto/schemas/audio-tools/v1/health/` |

## Domain Details

### stt

- Purpose: convert spoken audio to text through configured policy-permitted tiers (speech currently prefers Local → BYOK → Vrooli; the LPBS/Vrooli client is composed but hosted delivery remains unavailable until the shared gateway ships); support batch unary + bidi streaming with segmenter-strategy decoupling (VAD, overlap-agree, passthrough).
- Primary archetype: streaming / chain-routed.
- Secondary traits: Connect bidi browser transport, wakeword admin, speaker enrollment + verification.
- Owns: segmenter, strategy selector, streaming strategies, STT chain providers, STT admin (stream config / wakeword / speaker) handlers.
- Does not own: BYOK credential persistence (settings), usage ledger (usage), generic audio file ops (audio).
- API: `api/handlers/stt/` (Connect-RPC, including bidi `TranscribeStream`).
- CLI: `cli/domains/stt/` (verb `audio-tools stt …`; renamed from `voice` on 2026-05-17 — see [`../internal/DECISIONS.md`](../internal/DECISIONS.md)).
- UI: `ui/src/features/diagnostics/` (try-it row), `ui/src/features/configuration/` (admin forms).
- Storage: `stt_stream_config`, `wakeword_templates`, `speaker_profiles` tables; see [`DATA.md`](DATA.md).
- Requirements: OT-P0-001 through OT-P0-006; OT-P0-008.
- Tests: chain unit, selector table-driven, segmenter parity (HTTP/2 httptest), strategy tests; per-table store tests; pipeline test coverage.
- Related docs: [`../internal/SEAMS.md`](../internal/SEAMS.md) (Segmenter, StrategySelector, StreamingStrategy seams).

### tts

- Purpose: synthesize audio from text via the same three-tier chain; cache results by content hash; emit playback events for analytics.
- Primary archetype: synthesis / chain-routed.
- Owns: voice catalog snapshot + verification gate, TTS config doc, audio cache, normalizer (text → speech-ready text), the sherpa-onnx local synth client, and the summarize-adjacent voice surface.
- Does not own: text summarization (summarize), provider credentials (settings).
- API: `api/handlers/tts/`.
- CLI: `cli/domains/tts/`.
- UI: `ui/src/features/diagnostics/` (synthesize try-it), `ui/src/features/voices/` (browse), `ui/src/features/configuration/`.
- Storage: `tts_config_doc`, `tts_cache/`, `playback_events`.
- Requirements: OT-P1-004; OT-P0-009.
- Tests: cache, chunker, config, service, summarization-service (shared upstream), summarizer, normalizer, voice catalog — all per-file tests.

### summarize

- Purpose: convert long text to short text via the chain, with a normalization preprocessing step.
- Primary archetype: inference / chain-routed.
- Owns: summarization service, summarize config, normalizer (text→text), and the `internal/ai/summarizechain/` providers.
- Does not own: TTS voice synthesis (tts), settings persistence (settings).
- API: `api/handlers/summarize/`.
- CLI: `cli/domains/summarize/`.
- UI: `ui/src/features/diagnostics/`.
- Storage: usage rows only.
- Requirements: OT-P1-004; OT-P0-009.
- Tests: summarization service, summarizer, summarize config, normalizer — see `internal/summarize/`.

### audio

- Purpose: best-effort ffmpeg/ffprobe-backed audio transformations exposed as a multipart endpoint.
- Primary archetype: pipeline / shellout.
- Owns: `Ops` shellout layer, ffprobe parser, multipart route handler.
- Does not own: transcription (stt), synthesis (tts).
- API: `api/handlers/audio/` (multipart route is the documented REST exception).
- CLI: `cli/domains/audio/`.
- UI: `ui/src/features/diagnostics/`.
- Storage: none.
- Requirements: Supports canonical audio handling and OT-P0-009; no separate transformation expansion target.
- Tests: per-op tests with a `Runner` seam substituting `exec.Cmd`.

### session

- Purpose: own the per-voice-session lifecycle and fan out STT/TTS events to multiple observers (UI + diagnostics + downstream subscribers).
- Primary archetype: pub/sub / streaming.
- Owns: `session.Session` and Connect-RPC session observers.
- API: `api/handlers/session/` (Connect-RPC). The retired browser WebSocket bridge was removed when dictation moved to `STTService.TranscribeStream`.
- UI: consumed by diagnostics and any embed component subscribing.
- Storage: ephemeral in-memory only.
- Requirements: OT-P0-001; OT-P0-005; OT-P0-009.

### settings

- Purpose: operator-facing configuration: provider defaults, per-capability tier order (speech Local → BYOK → Vrooli; summarization BYOK → Vrooli → Local), BYOK credentials encrypted at rest, voice overrides.
- Primary archetype: CRUD / config.
- Owns: provider config doc, BYOK store + AES-GCM encryptor + fingerprint, voice overrides, settings schema registration, settings handlers, chain `Reconfigure` plumbing.
- API: `api/handlers/settings/`.
- CLI: `cli/domains/settings/`.
- UI: `ui/src/features/configuration/`.
- Storage: `provider_config`, `byok_credentials`, `voice_overrides`.
- Requirements: OT-P0-004; OT-P0-008; OT-P0-009.
- Tests: per-table store tests; `byokstore.Encryptor` round-trip + tamper tests; handler tests.

### models

- Purpose: one validated source of model/voice facts (runtime, licence, readiness, hardware, benchmarks) and one deterministic policy for choosing a default per capability and language.
- Primary archetype: read-only declaration / policy. The seed is embedded; the service never installs, starts, or probes anything.
- Owns: `api/internal/modelcatalog/` (seed, validation, selection, docs renderer), `ModelRegistryService` (`ListModels`, `ResolveModel`), the CLI `model` group, and the UI Models page.
- Does not own: live provider health (`health_status`), resource lifecycle (`provider_lifecycle`), STT stream-engine selection (`sttengine`), or the concrete Ollama role policy (`resources/ollama/model-policy.json`). A drift test keeps the registry mirroring that policy.
- API: `api/handlers/models/`.
- CLI: `cli/domains/model/`.
- UI: `ui/src/features/models/`.
- Storage: none.
- Tests: seed validation (licence/readiness/engine-id rules), deterministic selection and commercial fail-closed behavior, generated-doc drift, cross-catalog conformance, and Connect transport wiring.

### usage

- Purpose: retain non-blocking operation history where handlers enqueue it and serve dashboard rollups. Dropped or absent history is not proof of no usage; shared billing owns settlement.
- Primary archetype: reporting / diagnostic history.
- Owns: `usagereport.Recorder` interface + async recorder, `internal/store/usage.go`, usage handlers, dashboard.
- API: `api/handlers/usage/`.
- CLI: `cli/domains/usage/`.
- UI: `ui/src/features/usage/`.
- Storage: `usage_rows`; shared customer settlement remains outside this domain.
- Requirements: OT-P0-007 (integration obligation); OT-P0-010.

### corpus

The browser owns deliberate saves, playback, reference edits, tags, confirmed
deletion and explicit export. `ui/src/features/dictation-studio/clipStore.ts`
stores canonical WAVs and annotations together in the Studio file store.
Exported case keys are opaque and each file has a digest.

### eval

The Lab presents the automatic route decision and compares a manually selected
local replay with its saved reference. `scripts/audio_tools_improve.py`
imports saved examples for local diagnostic trials. The evidence store
owns paired scoring and route qualification. See the
[corpus and evaluation workflow](../reference/eval-harness.md).

### health

- Purpose: expose API/database readiness for boot checks and the overview card.
- Primary archetype: reporting / query.
- API: `api/handlers/health/`.
- CLI: built-in `status` command via cli-core.
- UI: `ui/src/features/overview/`.
- Storage: none.
- Requirements: Supports OT-P0-005 and OT-P0-008; liveness is not qualification.

## Naming Pitfalls

- **`ui/src/features/voices/` is part of `tts`, not `stt`.** It is the
  TTS voice-catalog browser. The CLI verb for STT is `audio-tools stt …`
  (renamed from `voice` on 2026-05-17 — see
  [`../internal/DECISIONS.md`](../internal/DECISIONS.md)). The
  `voice` flag on `audio-tools tts synthesize` and the proto field
  `Voice` likewise refer to the TTS voice catalog.
- **`cli/domains/stt` ≠ `internal/stt`** but they cover the same domain.
  The CLI is generated against the proto Connect client; primitives
  (segmenter/strategy/selector) live in `api/internal/stt/`. Provider
  routing lives one level up in `api/internal/ai/sttchain/`.

## Shared Concepts

| Concept | Meaning | Owner |
|---|---|---|
| Domain | Product capability boundary that should be easy to find, test, and delete. | `DOMAINS.md` defines the map; code owns implementation. |
| Surface | API, UI, CLI, WS, or embed layer exposing the same product capability. | `ARCHITECTURE.md`. |
| Seam | Test-substitutable boundary wired once in production. | `../internal/SEAMS.md`. |
| Tier | One of BYOK / Vrooli (LPBS) / Local in the per-capability provider chain. | `internal/ai/chains/`. |
| Requirement | Implementation-facing measurement tied back to the PRD. | `requirements/`. |

## Deferred Domains

| Candidate Domain | Why Deferred | Revisit Trigger |
|---|---|---|
| adoption | Out-of-process integration health for scenarios consuming the shared browser capture package. | OT-P0-004 and OT-P0-008; qualify each claimed consumer. |
| twilio-transport | Twilio media-stream WS bridge. | Historical backlog reference `execute/audio-tools-twilio-media-stream-transport`; not part of the current PRD device target or an approved expansion. |

## Non-Domains

These are important but should not become product domains:

- `api/internal/server/` — HTTP composition substrate.
- `api/internal/modulekit/` — shared module descriptor type defs.
- `api/internal/modules/` — thin static registry consumed by `main.go` and `cmd/gen-endpoints`.
- `api/internal/database/` — cross-cutting database infrastructure.
- `api/internal/store/` — shared SQLite persistence substrate used by settings and usage.
- `api/internal/httpx/`, `api/internal/httpc/` — HTTP request/response helpers.
- `api/internal/clock/` — clock seam.
- `api/internal/logx/` — shared logging substrate.
- `api/internal/envx/` — shared environment configuration substrate.
- `api/internal/middleware/` — request-pipeline middleware.
- `api/internal/protomap/` — shared proto-to-domain mapping helpers.
- `api/internal/evidence/` — measurements, qualification and route history.
- `api/internal/testutil/` — cross-domain test harnesses.
- `api/internal/ai/chains/` — generic per-capability chain primitives shared by stt/tts/summarize.
- `api/internal/ai/` — provider-neutral chain and adapter substrate; capability-specific chains remain owned by their product domains.
- `api/internal/byok/` — credential and provider-adapter substrate shared by chain-routed capabilities.
- `api/internal/byokstore/` — encrypted BYOK secret-store substrate.
- `api/internal/audioformat/` — shared audio normalization helpers.
- `api/internal/blobbytes/` — shared byte-oriented blob-store adapter.
- `api/internal/text/` — shared text normalization helpers.
- `api/internal/sttbackend/` — engine-agnostic STT backend seam.
- `api/internal/sttcapacity/` — engine-agnostic STT capacity seam.
- `api/internal/sttengine/` — engine-agnostic STT engine seam.
- `api/internal/diagnostics/` — cross-capability diagnostics substrate.
- `api/internal/health_status/` — cross-capability health-status substrate.
- `api/internal/provider_lifecycle/` — provider lifecycle substrate.
- `api/internal/bootstrap/` — composition root; it owns wiring only and must not own product policy.
- `api/internal/capabilities/` — capability-flag derivation.
- `api/integrations/lpbs/` — LPBS-tier client adapters + usage reporter (cross-scenario integration, not a product domain).
- `ui/src/components/` — shared presentation primitives.
- `ui/src/test-utils/` — cross-feature testing support.

If one of these starts using product vocabulary, split the product
piece into an owning domain instead of growing infrastructure.

## Cross-References

- [`ARCHITECTURE.md`](ARCHITECTURE.md) — system shape and extension rules
- [`FLOWS.md`](FLOWS.md) — workflows and state transitions
- [`DATA.md`](DATA.md) — data ownership and storage
- [`INTEGRATIONS.md`](INTEGRATIONS.md) — dependency contracts
- [`../internal/SEAMS.md`](../internal/SEAMS.md) — boundary registry
- [`../internal/TESTING.md`](../internal/TESTING.md) — test strategy
