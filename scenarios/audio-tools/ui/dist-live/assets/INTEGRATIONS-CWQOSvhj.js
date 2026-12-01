const e=`# Integrations — Audio Tools


This is the dependency inventory for the current source and its degradation
boundaries. Desired portable routing lives in
[ARCHITECTURE.md](ARCHITECTURE.md#development-target-portable-streaming-voice);
commercial acceptance lives in [MONETIZATION.md](../business/MONETIZATION.md).
A declared dependency or adapter is not evidence of live availability.

## Dependency Inventory

| Dependency | Role | Source of truth |
| --- | --- | --- |
| Embedded SQLite and optional usage storage | Domain persistence | [DATA.md](DATA.md), API bootstrap and repositories |
| Vrooli control plane | Lifecycle, resource discovery, and host operations | [Service manifest](../../.vrooli/service.json) |
| Local resources and external providers | Capability-specific inference | Provider bootstrap, registries, and resource adapters below |
| Landing Page Business Suite (LPBS) | Intended owned-service integration; shared subscription/wallet fixture owner | LPBS clients and pilot evidence contract |
| Shared browser capture and consumer adapters | Capture, streaming, and host integration | [Shared package](../../../../packages/audio-capture-browser), consuming scenario adapters |

## Vrooli Resources

The service manifest declares these resources optional. This permits degraded
startup; it does not mean every capability works with zero resources and no key.

| Resource | Declared use | Unavailable behavior |
| --- | --- | --- |
| \`whisper\` | Local batch STT | Report unavailable or use a supported route allowed by policy. |
| \`kyutai-stt\` | Local streaming STT | Do not advertise a ready streaming engine from declaration alone. |
| \`sherpa-onnx\` | Native TTS, streaming STT, speaker operations, and separation | Qualify each operation and host separately; adapter presence is not platform support. |
| \`kokoro\` | Local TTS tier | Inspect the resolved adapter; a manifest entry does not establish a separate active engine. |
| \`ollama\` | Local summarization | Return unavailable when no permitted alternate provider exists. |
| \`openrouter\` | Cloud summarization via configured model role and credentials | Surface missing credentials, model configuration, or provider availability. |
| \`postgres\` | Optional usage history backend | Inspect selected storage configuration; SQLite remains the default. |

For engine mappings, inspect
[\`BuildChains\`](../../api/internal/bootstrap/providers.go) and
[engine metadata](../../api/internal/sttengine/manifest.json).
Manifest, adapter, readiness, and real qualification are distinct facts.

## Scenario Dependencies

LPBS is optional. Local and BYOK providers serve supported requests without it.
Default startup leaves hosted speech unavailable. Audio Tools, LPBS, and AI
Gateway can read the same non-secret, version 1 declaration from
\`VROOLI_HOSTED_SPEECH_POLICY_PATH\`. It declares \`transcription\`,
\`preset_synthesis\`, or both. Each declared route includes its provider, model,
receipt service origin, versioned meter, units per credit, cost ceiling in
microdollars, work timeout and delivery window in seconds. Preset synthesis
also maps canonical Audio Tools voice IDs to receipt-service presets.

Audio Tools still requires its Vrooli tier to be enabled and a qualified LPBS
origin over HTTPS or loopback HTTP. A hosted request requires a verified user,
an operation ID and an explicit processing destination. LPBS checks
entitlement and owns settlement. AI Gateway pins the declared receipt service
and requires its measured result before LPBS prepares delivery. Hosted
summarization remains unavailable.

Gateway uses the \`vrooli/ai-gateway\` Credential Authority fields
\`hosted-stt-receipt-token\` and \`hosted-tts-receipt-token\` for the declared
features and resolves the current field before each supplier request. The
shared declaration carries no credentials. Gateway sends
canonical media requests and the operation ID to the fixed receipt service
operations \`/v1/hosted-speech/transcribe\` and \`/v1/hosted-speech/synthesize\`.
The service returns the declared provider and model, its receipt ID, measured
units, cost in microdollars, and the transcript or WAV. Gateway bounds the
response before LPBS prepares delivery. LPBS signs the reservation's cost
ceiling. Gateway sends the lower of that ceiling and its own route limit in
\`X-Vrooli-Max-Cost-Micros\`. The receipt service must enforce the ceiling
before billable work, and any measured receipt above it is refused. Hosted
LPBS and Gateway versions must agree on the signed ceiling before activation.
[Policy declaration](../../../../packages/api-core/lpbsbatch/deployment.go)

Applications can explicitly cancel an unacknowledged hosted operation with
\`HostedSpeechService.CancelBatch\`. Send its original operation ID, the speech
feature, and the current verified LPBS session. LPBS owns the release. A
network disconnect leaves the operation eligible for an exact retry with the
same ID within its delivery window. Cancellation after acknowledgement
returns a conflict.
Before a reservation exists, LPBS records cancellation for the authenticated
account, actor, app, feature, and funding mode. For ten minutes, a later
submission with that scope and operation ID receives a terminal refusal before
admission. The early cancellation creates no wallet hold.

Audio Tools Diagnostics defaults to Standard synthesis. With a verified LPBS
session, \`HostedSpeechService.GetOptions\` lists the configured hosted presets
available for selection. LPBS checks entitlement and funding when synthesis is
requested. Choosing Vrooli-hosted processing sends an explicit request. The
panel keeps the operation ID, text, and preset in memory so Retry can resend the
same request after an uncertain response. Cancel hosted synthesis requests
release. Navigating away stops the browser wait. An acknowledged WAV remains
playable if delivery completes before cancellation.

The Diagnostics File tab also defaults to Standard. A declared hosted
transcription route adds a Vrooli-hosted choice for short files. Audio Tools
decodes the upload to mono PCM16 at 16 kHz and rejects files over 30 seconds
before dispatch. Speaker policy still applies. Standard handles long staged
recordings. The hosted choice sends the original file and operation ID on retry
until the operation is resolved or the panel closes. Cancel hosted
transcription uses that same ID, and leaving the panel stops the local wait.
Live microphone modes use their existing routes.

[Hosted speech declaration](../../api/internal/bootstrap/hosted_speech.go) ·
[Provider bootstrap](../../api/internal/bootstrap/providers.go) ·
[LPBS clients](../../api/integrations/lpbs/clients)

## Third-Party Services

The BYOK registry includes STT (OpenAI Whisper, Deepgram), TTS (OpenAI,
ElevenLabs), and summarization (OpenRouter) adapters. Inspect
[the BYOK source](../../api/internal/byok) for current protocol and credential
behavior rather than maintaining another endpoint/header table here.

Streaming support is provider-specific. Batch transcription is not native
streaming, even when its final text is returned over a streaming transport.
Never record secret values in diagnostics or evidence. See
[configuration](../reference/configuration.md) for operator-facing settings.

## Consumer Integration

Web Console and Swarm Manager have Audio Tools integration source. Neither
adapter presence nor an Audio Tools-only test qualifies the consumer's complete
voice path. Retain per-consumer capture, rendered-partial, final-tail, provider,
and recovery evidence.

- [Web Console adapter](../../../web-console/api/integrations/audiotools/)
- [Swarm Manager adapter](../../../swarm-manager/api/integrations/audiotools/)
- [Shared capture package](../../../../packages/audio-capture-browser/)
- [Qualification limitations](../internal/PROBLEMS.md)

Additional consumers must use the shared contract and their own host adapters;
do not infer their adoption from a proposed dependency list.

## Failure Modes

| Failure | Required interpretation | Evidence owner |
| --- | --- | --- |
| Resource absent or engine not qualified | Capability unavailable or explicitly degraded, not healthy from process liveness. | Engine/provider diagnostics |
| BYOK key rejected or protocol disconnected | Preserve the selected route and actionable reason; evaluate its permitted recovery. | Provider boundary tests |
| LPBS unavailable or hosted client unimplemented | Hosted inference unavailable, not automatic successful subscription fallback. | Integration clients and routing tests |
| Simulated wallet/provider succeeds | Fixture/control-flow evidence only. | LPBS fixtures and fake-provider assertions |
| Consumer stream fails after Audio Tools smoke passes | Consumer qualification remains open. | Paced consumer and device runs |

The [pilot test contract](../internal/TESTING.md#development-pilot-evidence-contract)
owns the local/BYOK/subscription/credits matrix, fixture isolation, negative
controls, and real-versus-simulated evidence rules.

## Cross-References

- [ARCHITECTURE.md](ARCHITECTURE.md) — system boundaries
- [DATA.md](DATA.md) — storage ownership
- [Configuration](../reference/configuration.md) — environment and manifest settings
- [Monetization](../business/MONETIZATION.md) — commercial target and missing decisions
- [Deployment](../operations/DEPLOYMENT.md) — deployment readiness
`;export{e as default};
