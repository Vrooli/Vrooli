const e=`# Testing — Audio Tools

Select focused phases under the [repository test protocol](../../../../docs/TESTING.md)
and use the server-owned runner:

\`\`\`bash
vrooli scenario test audio-tools --phases unit
\`\`\`

Wait once with the command returned by the runner. Do not poll or start API
binaries directly.

## API tests

Place domain behavior tests beside the owning package under \`api/internal/\`.
Place transport tests beside \`api/handlers/<domain>/\`. Use generated proto
types and real SQLite test handles where persistence behavior matters. Keep
handlers thin and test business rules below the transport boundary.

### Shared test infrastructure

Audio fixtures belong under \`api/internal/stt/segmenter/testaudio\`. Use the
named duration fixtures (\`SpeechTonePauseTone3s\`, \`Silence1s\`) or the
sample-rate-aware builders there instead of repeating PCM byte arithmetic in a
test. Provider tests should use the shared fakes in
\`api/internal/ai/sttchain/mocks\`; builders return fresh instances so call
counts and scripted results cannot leak between tests.

Browser audio tests use the shared \`ui/src/audio-integration/test-support\`
fixtures for \`MediaStream\` shapes. Browser APIs, clocks, transport clients and
server endpoints must be injected or mocked at their boundary; tests must not
wait on scheduler timing to establish a transport state. Prefer a readiness
channel or an explicit seam over \`time.Sleep\`.

Run focused checks during development:

\`\`\`bash
cd api && GOWORK=off go test ./internal/ai/sttchain
\`\`\`

### Lab/qualification tests

Lab packages (\`internal/experiment\`, \`internal/eval\`, \`internal/soak\`, and the
\`handlers/{experiment,eval,soak,validation}\` transports) compile only into the
API built with \`-tags audio_lab\`. The product API dependency graph excludes
them. Their contract — no transitive import from serving code, explicit
composition crossings, and no lab packages in the product build — is documented
and enforced by \`api/internal/lab\`. Run their tests with:

\`\`\`bash
make -C scenarios/audio-tools lab-test
\`\`\`

\`lab-test\` includes the dependency-graph checks and lab per-package coverage
floors. The normal Test Genie unit phase owns the product coverage floors.

The evaluation package exposes \`ScoreTimestampDrift\` for a supplied, versioned
timed reference and provider word intervals. Its result reports exact
lexical-match coverage and start/end error distributions; it intentionally does
not assign zero drift to insertions, deletions, or substitutions. \`eval.Replay\`
now retains bounded, provider-reported hypothesis intervals in
\`ClipResult.HypothesisWordTimestamps\` when a segment carries them. The Whisper
VAD segmenter retains timings only for newly committed words after pre-roll
overlap removal, anchored at the absolute segment sample; it marks truncation
above 20,000 words per clip and never persists audio bytes. Native streaming
providers may omit word timings.
The scorer also enforces the same 20,000-word-per-side ceiling before token
normalization or its identical-stream fast path, so callers cannot bypass the
bounded-memory contract with a very large identity comparison.

No checked-in, human-reviewed timed reference currently exists for the
61-minute dictation fixture, so \`TimestampDrift\` remains unset and this scorer
is not evidence about any model. Do not compare provider timings to themselves,
or infer qualification from synthetic unit fixtures or the presence of a report
field.

\`go test ./internal/eval -run '^$' -bench 'BenchmarkScoreTimestampDrift_(61MinuteWordCount|20000WordIdentity)$' -benchmem -benchtime=1x\`
exercises the 10,000-word fixture and the full 20,000-word admitted identity
case. Identical lexical streams use a linear-time path; other streams retain
the canonical minimum-edit traceback, with a 512M-cell ceiling (about 128 MiB
of packed traceback, enough for a full 20,000-by-20,000 matrix). On the
recorded Linux/amd64 host the 10k and 20k identity cases took 2.72 ms and
6.18 ms, using 2.34 MB and 4.57 MB respectively. The mismatch worst case
remains quadratic in time and memory. These are synthetic alignment checks,
not speech-model measurements.

## CLI tests

Place command tests under \`cli/domains/<domain>/\`. Every runtime command must
be declared in \`cli/manifest.json\` or listed in \`exceptions\` with a valid
special-case reason. Run:

\`\`\`bash
cd cli && GOWORK=off go test ./domains/stt
\`\`\`

## UI tests

Place feature tests beside the component or hook. Use generated clients and
assert user-visible behavior, including failure and accessibility paths. Run:

\`\`\`bash
cd ui && pnpm test:coverage
\`\`\`

## Declaration and registry gates

Generated surfaces are gated, not trusted:

\`\`\`bash
make catalog-check
make catalog-gen
make operations-gen
make models-doc
make endpoints
\`\`\`

Run these commands from \`scenarios/audio-tools\`. The catalog gate checks
provider, operation, model, and cross-catalog declarations. The generators
render provider Go/TypeScript surfaces, operation UI specs, model reference
documentation, and endpoint declarations, respectively.

Each generator has a drift test that regenerates in memory and compares
byte-for-byte. A hand-edited generated file fails the suite. The
cross-catalog conformance test (\`api/internal/catalogconformance\`) also proves
that provider, engine, and model references resolve in both directions, that
the STT engine manifest and the provider catalogue agree, and that the
summarize records mirror \`resources/ollama/model-policy.json\`.

## Coverage thresholds

The enforced floors live in \`api/coverage_policy_test.go\`; \`.vrooli/testing.json\`
configures the harness, not a second numeric list. A floor is a measured
regression baseline: add behavior-focused tests before raising it, and lower it
only with a comment naming what regressed. An unlisted package is unenforced,
not exempt by design.

\`\`\`bash
cd api && go test -run TestCoverageFloors -v .
\`\`\`

## Streaming checks

After changes to STT selection or stream events, run diagnostics and a smoke
transcription. The stream must produce partial output and a final segment.

\`\`\`bash
audio-tools diagnostics run
audio-tools stt transcribe-stream --file "<smoke-fixture>"
\`\`\`

The [paced browser runner](../../scripts/browser-paced-dictation.mjs) can
keep a turn open until a captured sample target. Use the fixture's sample
timeline to place the interruption and stop before the fake microphone loops.

\`\`\`bash
node scripts/browser-paced-dictation.mjs --attempts 1 \\
  --url http://127.0.0.1:23345/dictation-studio \\
  --fixture "$fixture_wav" --expected-text-file "$reference_text" \\
  --capture-at-least-ms 62743 --interrupt-at-capture-ms 30000 \\
  --offline-after-partial-ms 1200
\`\`\`

The strict exit gate includes lexical equality. The receipt also records
transport completion, route continuity, observed samples and sequences,
latency, and the normalized final digest. An incorrect final still contributes
its measured transport and timing evidence.

### Testing wake phrases in Pan

Open **Wake Word** at \`/admin/wake-word\`. Choose **Test saved phrase** or
record three to five samples and choose **Test these samples** before saving.
Say the phrase and pause. In dictation, wait for recording to start before
speaking the command. When Pan hears a phrase without a match, it keeps
listening and offers a retry or manual recording.

Choose **Test similar words** and say something the listener should ignore.
If that starts Pan, try a more distinctive phrase. Silence leaves the test
inconclusive. A rejected sound is evidence for that attempt only.

Both tests run Pan's command listener on the device for up to eight seconds.
They release the microphone on a result, timeout, cancellation or departure
without claiming the command stream. Saving an enrollment separately sends
its encoded recordings to Audio Tools.

The standalone threshold controls whole-word matching. Pan keeps stricter
limits before handing off a command. A passing test confirms detection on
that attempt. It cannot verify identity, transcription or insertion.

For a [repeatable offline comparison](../../../../packages/audio-capture-browser/README.md#replay-wake-commands-offline),
include separately recorded similar phrases as well as commands spoken in
one breath. Use the actual gap in samples when reporting timing. Punctuation
in a synthesis prompt cannot establish that a pause occurred.

For browser automation, intercept the wake configuration with synthetic
recordings in a disposable profile. Use \`selectors.wakeWord.test\` and
observe \`data-state\` on \`selectors.wakeWord.testStatus\`. Cover a match,
a similar-sounding control, stop during startup, timeout and track loss.
Check that tracks end and that no transcription or write request occurs.

From the repository root, run the listener and setup checks with

\`\`\`bash
pnpm --dir packages/audio-capture-browser exec vitest run src/voice/wakeword src/voice/wakeWordTemplateLoader.test.ts
pnpm --dir scenarios/audio-tools/ui exec vitest run src/features/admin/WakeWordPage.test.tsx src/features/admin/adminEnrollmentRecorder.test.ts src/services/wakeWord.test.ts
\`\`\`

The optional \`WAKE_WORD_FIXTURE_ROOT\` points to three directories named
\`enroll\`, \`same\` and \`different\` with mono PCM16 WAVs at 16 kHz. This
fixture checks isolated phrases. For command detection, replay the passive
listener on continuous input. Report intended detections, false activations
per listening hour, missing or clipped commands and microphone release.

### Pan Notes delivery

Use a disposable Chrome profile on the local Pan Home route. Choose the
expected action before capturing. For example, exercise the review flow with
a synthetic clip that the configured speaker policy sends for review.

\`\`\`bash
node scripts/browser-paced-dictation.mjs --consumer pan --attempts 30 \\
  --url http://127.0.0.1:23345/ --provider whisper-stt \\
  --fixture "$fixture_wav" --capture-at-least-ms 1500 \\
  --delivery review --expected-text 'No.'
\`\`\`

\`review\` requires untouched Notes until the test approves an exact draft.
\`direct\` requires automatic insertion. Both require one exact value change
and successful Undo. Include punctuation and casing in the reference. A
reference file is read verbatim. \`rejected\` takes no reference and requires
a speaker rejection notice, an empty field, no pending draft and zero writes.
Pan reports rejection through \`data-speaker-policy\`. Older builds use the
English rejection notice. For a targeted replay, require a known
\`--expect-speaker-cause\` on the visible notice. Supported causes for
review and rejection are \`insufficient_speech\`, \`speaker_mismatch\` and
\`verification_unavailable\`. Review also supports \`separation_unavailable\`
when verification succeeded and isolation failed. A missing or different
cause fails that attempt before approval. The runner records the outcome
and discards its own fixture before starting the next turn.

For a correction, pin both sides of the preview. Use the original words as
delivered by the streaming recognizer. A separate file decode may wrap lines
differently. The runner reads both references verbatim.

\`\`\`bash
node scripts/browser-paced-dictation.mjs --consumer pan --attempts 1 \\
  --url http://127.0.0.1:23345/ --provider whisper-stt \\
  --fixture "$fixture_wav" --capture-at-least-ms "$capture_ms" \\
  --delivery edit --original-text-file "$original" --expected-text-file "$edited"
\`\`\`

\`edit\` approves only a matching original and replacement with zero prior
writes. It requires one approved write, exact restoration of the spoken
words and an empty field after undo. Receipts contain reference hashes and
match results. Keep reference files private. To compare saved recognizer
output on the same editor cases, use [Pan writing replay](../../ui/scripts/replay-writing.md).

For background controls, use \`--delivery empty\` without
expected text. This checks the English no-transcript notice, no pending
review, no alert and zero writes. A speaker rejection is a separate outcome.
A confirmed unvoiced turn may finish without a provider or model identity
only in this mode, and it still needs complete sample and sequence coverage.
Use the English UI. Each attempt begins with empty Notes.
The WAV plays once per capture. Run only against a local test instance
with appropriate speech settings.

The delivery run checks final local provider identity and sample coverage.
It does not require partial hypotheses or test stream continuity. Report
stop to review, approval to insertion and stop to automatic insertion
separately. These are browser observations, with polling for review.
Approval is scripted. A review pass cannot count as automatic insertion.
For journal cleanup or interruption checks use the streaming probe above.

For the complete scenario contract, see \`.vrooli/testing.json\`,
[\`SEAMS.md\`](SEAMS.md), and [\`../concepts/ARCHITECTURE.md\`](../concepts/ARCHITECTURE.md).

## Development pilot evidence contract

This is the target validation design for the first
[development mandate](../../../../docs/agent-system/SCENARIO_DEVELOPMENT.md), not
a report of passing tests. Reuse the existing corpus, diagnostics, conformance,
browser capture, experiments, and device evidence before building new instruments.
Keep the dated limitations in \`PROBLEMS.md\`; do not replace them with green target prose.

| Dimension | Required evidence |
| --- | --- |
| Local | Deterministic adapter/control-flow fixtures plus real-engine streaming, quality, and performance runs. |
| BYOK | Simulated provider protocol, partial revisions, invalid/revoked key, disconnect, rate limit, and honest batch-only behavior. Separately label authorized live-provider smoke. |
| Subscription | LPBS-owned routed fixtures for active/expired entitlement, unavailable inference, and session/usage linkage. Simulated inference is not hosted-service qualification. |
| Credits | Sufficient/insufficient/exhausted balance, concurrent usage, cancellation, settlement retry, and duplicate-delivery cases against the reviewed billing policy. |
| Capture lifecycle | Permission denial, silence, paced speech, stop/final drain, cancellation, reconnect, slow consumer, duplicate events, reload, and recovery. |
| Device/runtime | Declared browser/host, CPU/accelerator, missing-resource, device-change, low-memory, and throttled profiles. Simulation is not native device certification. |
| Consumer portability | Exercise Audio Tools and a separate consumer through the same shared voice contract. |

Use Landing Page Business Suite's fixture owner for subscription/wallet state and
a separate provider boundary for simulated inference. Propagate routed test identity
explicitly. A test process alone does not activate simulation. Verify that fixtures,
test credentials, and seeded balances cannot affect production paths.

Measure these boundaries separately: button action, permission completion, capture
readiness, session readiness, first voiced sample, first partial displayed, final
commit, and stop completion. Derive click-to-ready, speech-to-visible-partial,
final-tail latency, and committed-audio-position lag. A timestamp since the latest
capture callback cannot establish that committed audio is caught up.

Retain distributions, sample counts, failures/timeouts, cold/warm cohorts, corpus,
source/build and engine identity, and host profile. Do not silently exclude failed
attempts from performance or reliability denominators.

Use fast deterministic checks for iteration, paced browser runs for visible behavior,
and real-duration/device runs for claims requiring them. A virtual-time soak is not
an hour of real capture. Assert minimum input duration, sample/event counts, early
EOF, final-tail retention, and requested duration for each relevant branch.

Include negative controls: truncated audio, failed provider children, stale evidence,
duplicate settlement, and a success-shaped wrapper with an unavailable required row.
The instrument must reject those claims before its green result supports acceptance.
Numeric SLOs, corpus floors, platform commitments, and paid-test budgets remain
review decisions. The concrete candidates below make that review actionable;
they do not describe achieved results.

### Pilot decision sheet and safe first slice

The [machine-readable local pilot proposal](local-dictation-proposal.json) can
be inspected through Swarm's non-launching \`transitions preview-development\`
command. It is a review input, not an accepted target or a backlog item. Token
and wall-time limits deliberately remain zero until proposed and approved by
the operator; zero is a missing-budget finding, not unlimited authority. The
first slice targets evidence instrumentation and local partial/final integrity,
not the complete commercial/device vision.

Preparation check on 2026-09-08: the usage/improve skill set validated; the
read-only \`audio-tools.setpoint-read\` program completed
(\`prog_f5b694d3-69da-4635-b437-afddf48fc404\`). It returned two available engines,
one native-streaming engine, and nine unknown outcome rows. All 15 evidence-board
unit tests passed. This proves discovery and conservative collection behavior,
not browser latency, recognition quality, billing correctness, or fresh-agent
continuation. No development agent was launched for this check.

The operator adopted the candidate values below on 2026-09-13; the approved
bands and scope are in the [outcome evidence inventory](#outcome-evidence-inventory).
Adoption makes them targets, not passing results. Every row still needs evidence.

### Current access inventory (2026-09-09)

This inventory describes what the current workspace can inspect or exercise; it
is not a qualification receipt and does not authorize a launch.

| Required input | Current access | Qualification consequence |
| --- | --- | --- |
| Audio source and held-out corpus | Existing checked-in synthetic/test fixtures and the declared corpus recipe; no newly supplied licensed or consented speech inventory | Transport and fixture behavior can be tested; recognition floors remain unknown |
| Local engines | Existing Audio Tools discovery and deterministic provider fakes; real-engine host/profile receipt is not attached to this packet | Engine availability is observable; stable-provider and duration claims remain unearned |
| Native devices | No nominated physical D1–D6 device, browser version, operator or access receipt | Device rows remain unavailable |
| BYOK provider | Protocol fixtures and configuration boundaries are present; no live key is supplied | Simulated route refusal can be tested; live delivery remains unavailable |
| Owned hosted provider | LPBS-owned routed fixture seam is the intended owner path; no production account or paid allowance is supplied | Entitlement/inference/settlement fixtures must remain separate from hosted qualification |
| Acceptance resolvers | The historical lab simulation covered five policy fixtures. The product board cannot join those artifacts. | Full-target acceptance cannot be submitted as complete |
| Agent authority | Controlled owner stubs and fallback capability fixtures are available; no human-issued development grant is attached | Q2 continuation can be exercised; Q3 real-agent evidence remains pending |

The next access decisions belong to the operator and the named owners: corpus
permission, device nominations, provider credentials, commercial policy,
resolver registration and positive aggregate limits. Missing access stays an
explicit unknown and is never filled by a local simulation.

| Decision | Proposed review starting point | Evidence needed before adoption |
| --- | --- | --- |
| Interactive latency | Warm press-to-first-accepted-speech p95 ≤ 500 ms; speech-to-visible-partial p95 ≤ 1 s; stop-to-final-tail p95 ≤ 1 s. Report cold readiness separately. | Paced browser traces with permissions already granted, at least 30 attempts per declared route/profile, including failures; readiness ends at the first voiced sample accepted by the capture/transcription path, not button handling or a readiness banner; separately measure first permission flow. |
| Transcript quality | English pilot: micro-averaged WER ≤ 10% for clean speech, ≤ 20% for the noisy cohort; report every accent/vocabulary subgroup separately. These candidate floors are not measured baselines. | Human-reviewed references, corpus contract below, and real-engine runs; product review must accept the language scope and per-cohort floors. |
| Reliability and soak | Zero silently lost or duplicated committed intervals in the test cohort; every interrupted interval processed, retained, or explicitly recoverable. Repeated microphone use must pass at least five consecutive warm press/speak/transcribe/stop cycles in one page and browser context, with no refresh, app restart, or manual recovery. Three real 60-minute runs per claimed local engine/profile, with final-tail assertions. | Existing OT-P0-001 still governs all intervals. For repeated-session evidence, retain every cycle's start/stop, first-accepted-speech, transcription, final-drain, error, and recovery result; one failed cycle fails the sequence. This sample establishes tested behavior, not a fleet reliability percentage. Recognition mistakes and transport loss are separate metrics. |
| Device promise | Qualify profiles D1–D6 below in stages; D1 is the first implementation cohort, not an existing certificate. | Native host receipts for supported claims; emulation only supports simulated claims. |
| Route fallback | Keep the selected local/BYOK/owned route explicit; propose no automatic switch to a billable route without prior user policy. | Provider-unavailable and revoked-key tests prove the configured fallback and visible reason. |
| Settlement | Review the single [proposed billing policy](../business/MONETIZATION.md#proposed-voice-billing-policy-v1); do not create a private Audio Tools ledger. | LPBS routed wallet/session fixtures and duplicate/concurrent settlement assertions against the adopted policy revision. |
| Test spending | No paid-provider or subscription purchase in the initial slice; request a capped allowance for later live tests. | Aggregate accounting across retries and child runs; simulated balances cannot stand in for paid qualification. |

The safe first runtime slice measures and repairs local session discovery, then
proves paced partial rendering and final drain through the shared consumer contract.
Use local deterministic fixtures first; retain observed performance even before a
numeric floor is approved. Add LPBS-routed entitlement/wallet state and a fake provider
boundary next. This proves routing/control flow, not implemented hosted inference.
Only then request live-provider budgets and qualify the reviewed device/quality
matrix. Missing product decisions do not block these authorized instruments, but
they do block claims that the complete voice target has been accepted.

For the active portable-voice mandate, “external access unavailable” must be
interpreted against the grant, not against the full product vision. The grant
authorizes an open-licensed \`voice-pilot-en-v1\` corpus, the local D1 host, a
constrained D2 cell, and simulated BYOK/owned route and settlement fixtures.
Agents must build the corpus/qualification harness and emit honest owner-backed
receipts for those lanes. Private recordings, physical D3-D6 devices, live
provider keys, and paid-provider allowance are not required for this mandate and
must remain excluded rather than stopping local implementation. They can block
only a later live qualification grant.

### Published targets and pending decisions

The user-requested \`portable-voice-v1\` PRD regeneration on 2026-09-09 publishes
the full product scope. It does not turn proposed numbers or commercial terms
into approved bands. The former V1–V4 labels are historical proposal keys;
use the stable OT/ATD links below for current work.

| Concern | Published target | Required obligations |
| --- | --- | --- |
| No-loss sessions and existing engine/policy trust | OT-P0-001 through OT-P0-003 | Existing ATD-P0-001 through ATD-P0-007; preserve their evidence and identifiers |
| Explicit local/BYOK/owned routing (former V1) | OT-P0-004 | ATD-P0-008 |
| Genuine partials, final drain and readiness (former V2) | OT-P0-005 | ATD-P0-009 and ATD-P0-010 |
| Recognition quality | OT-P0-006 | ATD-P0-011 |
| Owned delivery and settlement (former V3) | OT-P0-007 | ATD-P0-012 and ATD-P0-013 |
| Compatible hosts and supported-device evidence | OT-P0-008 | ATD-P0-014 and ATD-P0-015 |
| Private bounded lifecycle | OT-P0-009 | ATD-P0-016 |
| Isolated simulations and honest completion | OT-P0-010 | ATD-P0-017 through ATD-P0-019 |
| Evidence UX, mobile recovery, maintainable adapters (former V4), other voice operations | OT-P1-001 through OT-P1-004 | ATD-P1-001 through ATD-P1-004 |
| Additional native-device expansion | OT-P2-001 | ATD-P2-001; baseline advertised support is already P0 |

The operator adopted the decision sheet on 2026-09-13; see the inventory below.
Still open, and to be proposed by the mandate's agent for review rather than
fixed silently: bounded cold-start/admission timeouts, maximum supported
session/retention limits, concurrency per profile, and the billing
sub-parameters listed in MONETIZATION.md. Cold model download/provisioning and
human permission time need separate measurements; neither is silently folded
into a warm-start percentile. An agent cannot invent a completed numerical or
commercial acceptance contract beyond what the inventory states.

### Outcome evidence inventory

Inventory revision \`portable-voice-v2\` follows the current PRD. The original
numeric bands were approved on 2026-09-13. Row IDs are the
\`audio-tools.setpoint-read\` row IDs. A row is in
band only when it reads from a current owner-backed receipt that matches this
revision, method, cohort, build, device, policy, and corpus identity.

#### Owner-backed board receipt join

The product [measurement program](#measurement-program-and-acceptance-boundaries)
has no current binding for full acceptance receipts. The historical lab
experiment service and its composite joins are outside the product path.
Do not use the lab's simulated policy checks as proof for product rows.

For an acceptance join, require a primary owner artifact reference, a build,
the \`portable-voice-v2\` target and \`audio-tools-acceptance-v2\` method,
\`voice-pilot-en-v1\` cohort and corpus revision, \`policy-v1\`, and a matching
provider cell (engine, model, strategy and device profile). Require
\`provider_cell.device_profile\` to equal the receipt's \`device_profile\`.
Each row must cite its original observation time, execution lane, target
ID and source. A pass requires \`in_band: true\`,
\`negative_controls_passed: true\` and \`simulated_as_native: false\`. Reject
future observations and those older than 24 hours.
A composite keeps the original observation times, lanes and references.
Rebuilding a composite cannot renew evidence.

A green row requires a complete current tuple and every matching source in
band. Retain a failure even when another attempt passed. Missing, stale, malformed or mixed-scope
evidence cannot establish a pass. Simulations cannot qualify native claims.
Keep the two excluded rows visible. Whole-product acceptance requires every
required row in one current identity tuple and the evidence audit below.

**Grant scope.** Required evidence is local and simulated: real local engines on
this Linux host as device profile D1, plus D2 as a 2-vCPU/4-GiB constrained
container, and deterministic capability/route simulations for D1–D6. BYOK and
owned/credit routes are proven with LPBS routed fixtures and independent fake
providers. There are no live keys, paid providers, purchases, real money, or
physical D3–D6 devices in this grant. Label simulations explicitly; they cannot
qualify native device or live-provider claims. Additional native D3–D6 and live
BYOK/owned delivery remain unqualified and outside this grant. The recognition
corpus may be built from openly licensed public corpora (for example
LibriSpeech, CC BY 4.0, or Mozilla Common Voice, CC0), with each license
recorded; no private recordings.

| Row | Outcome | Band | Validity |
| --- | --- | --- | --- |
| \`dictation-trust\` | OT-P0-001 | Zero silently lost or duplicated committed intervals across the deterministic transport lane and the interrupted-capture scenario. Three real 60-minute sessions per qualified local engine on D1, each with its known ending phrase fully committed. Every interrupted interval is processed, retained or explicitly recoverable. | Declared fault schedule; failed attempts retained |
| \`provider-parity\` | OT-P0-002 | Each engine offered as stable independently meets the \`dictation-trust\`, \`speaker-policy\`, \`interactive-latency\` and \`corpus-quality\` bands on D1. An engine that does not is visibly not offered as stable. | Per-engine receipts; model revision pinned |
| \`speaker-policy\` | OT-P0-003 | Requested verification or extraction exposes an applied or degraded state per segment on batch and native-streaming paths. Required policy fails closed. The verify error rate is operator-visible. | Negative controls: resource down, verify error |
| \`explicit-routing\` | OT-P0-004 | The route-refusal and route-fallback scenarios pass for local, simulated BYOK and owned fixture routes. There is no automatic switch to a billable route without a prior user policy, and the actual route is shown. | Simulated routes labelled simulated |
| \`interactive-latency\` | OT-P0-005 | Warm click-to-ready p95 ≤ 500 ms. Speech-to-visible-partial p95 ≤ 1 s. Stop-to-final-tail p95 ≤ 1 s. Cold readiness is reported separately. Batch-only routes are identified as batch-only. | ≥ 30 paced attempts per route/profile cohort, failures included, in Audio Tools and Web Console on D1 and D2 |
| \`corpus-quality\` | OT-P0-006 | Micro-averaged WER ≤ 10% clean and ≤ 20% noisy (20 dB and 10 dB SNR) on held-out \`voice-pilot-en-v1\`, which meets the corpus recipe below. Every subgroup is reported; a missing subgroup is unqualified. | Licenses recorded; dev and held-out disjoint; normalization revision pinned |
| \`owned-settlement\` | OT-P0-007 | Every "required proof" cell of the adopted billing policy v1 passes on LPBS routed fixtures with an independent fake provider. Local and BYOK incur zero Vrooli debit. | Simulation only; open sub-parameters flagged for review |
| \`host-portability\` | OT-P0-008 | D1 (CPU-only and accelerator cells) and D2 each select a compatible path or return an explicit unavailable state. Every claimed route and device has a matching receipt, and D3–D6 are listed as not claimed. | Pinned OS, browser, CPU, memory, accelerator, engine and model |
| \`private-lifecycle\` | OT-P0-009 | Each item has a test with a negative control: authorized access, bounded recoverable retention and deletion, metadata-only diagnostics, and explicit consent before a destination change. | Current build |
| \`acceptance-integrity\` | OT-P0-010 | The instrument-integrity scenario passes: early EOF, a failed child, a stale receipt, an omitted target and simulated-as-native evidence are all rejected. Every required row reads from an owner-backed receipt. | Program fixtures plus a live read |
| \`desktop-dictation-parity\` | OT-P0-011 | On each supported desktop cohort, Audio Tools, Web Console, and Swarm Manager match the reviewed 2026-11-20 Wispr Flow feature/task matrix and achieve at least equal task completion, including accessible insertion, onboarding, permissions, offline use, and recovery. | Versioned competitor/task matrix; matched scripts, corpus, profile, and denominators; a separate product-path receipt per consumer; failed tasks retained |
| \`provider-evidence\` | OT-P1-001 | Dictation Studio persists provider-neutral metrics and promotion verdicts per provider, engine, strategy, policy, fault and replay cell. | Persisted experiment reports |
| \`mobile-recovery\` | OT-P1-002 | In a mobile-viewport browser cohort, a user inspects coverage, recovers retained audio and exports metadata-only diagnostics without developer tools. | Emulated device labelled emulated; native mobile excluded |
| \`adapter-maintainability\` | OT-P1-003 | Capability and host adapters are versioned and covered by shared conformance tests. No consumer duplicates capture, recovery, routing or billing rules. | Conformance suite result |
| \`shared-voice-capabilities\` | OT-P1-004 | Excluded as expansion. Existing TTS and summarization behavior must not regress. | Regression tests only |
| \`efficient-model-selection\` | OT-P1-005 | Local route resolution uses declared language, rights, held-out quality, host capacity, cost, and fallback; Sherpa streaming Zipformer, eligible Kale Nano, Qwen3:1.7b, and consented cloning candidates retain their declared readiness. | Catalog and declaration checks; per-capability model-resolution receipts on D1/D2; matching quality/capacity evidence; candidate or experimental status is not qualification |
| \`advanced-voice-workflows\` | OT-P1-006 | Each offered workflow—synthesis, voice customization, consented cloning, conversion, speaker separation, wake word, and duplex—has a reusable contract and measured quality, latency, and recovery. | Separate workflow/route receipts and negative controls; cloning consent and privacy evidence; duplex consent and durable spend/accounting evidence; unsupported or unmeasured workflows remain unavailable |
| \`standalone-offer-upgrade\` | OT-P1-007 | The Audio Tools entry journey presents the approved $10/month standalone offer with correct entitlement, payment recovery, cancellation, and clear upgrade to the full bundle. | LPBS-owned routed test account and checkout/entitlement/upgrade receipts; production balances and purchases excluded; each lifecycle failure retained |
| \`offline-install-lifecycle\` | OT-P1-008 | On every supported desktop install profile, offline model provisioning and failed install, update, upgrade, or model provisioning recover cleanly. | Installer/release-owner receipts with pinned platform and signed artifact identity; network-disabled provisioning plus interrupted/rollback/retry scenarios; unsupported platforms remain explicit |
| \`device-qualification\` | OT-P2-001 | Excluded. | — |

Evidence audit: no band edited, no sensor edited to move a row, every required row
read from the program as often as its protocol requires, and excluded rows
reported as excluded.

### Full mandate and completion contract

The full development objective is to bring the approved portable voice targets
into band, using \`audio-tools-improve\` to select successive repairs from evidence.
Swarm retains one approved development item, its target/artifact revision,
change/effect boundary, allowance, interruption history and acceptance decision.
Do not submit every ordinary repair as a separate approval or call completion
when only the Linux local slice passes.

The approval packet must identify:

1. Required OT/ATD outcomes and the device/route/language matrix. For the first
   STT engagement include all P0 outcomes plus the evidence/recovery and
   maintainable-adapter work needed to achieve them. Preserve existing TTS and
   summarization behavior. If OT-P1-004 expansion or P2 additional devices are
   deferred, name that explicitly; do not describe STT completion as every voice
   capability being qualified.
2. Approved SLO, corpus, measurement-method and commercial-policy revisions.
   Separate deterministic simulated BYOK/owned correctness from authorized live
   delivery and native hardware. A simulation-only grant cannot earn live claims.
3. Exact permitted shared owners: Audio Tools, shared capture and proto contracts,
   named consumer adapters, relevant resource/control-plane code, and shared
   hosted-delivery/monetization boundaries where needed. Do not copy an excluded
   owner's implementation into Audio Tools to evade the grant.
4. Positive agent token/time allowances, delegated accounting, permitted inference
   and financial effects, cancellation/reconciliation policy and escalation
   triggers. These docs supply none of those grants.
5. Owner-backed evidence resolvers and explicit acceptance policy, including
   behavior on stale/unknown evidence, budget exhaustion and interrupted runs.

The historical \`local-dictation-proposal.json\` is deliberately narrower and
currently has zero budgets, prose effects/evidence sources and shared-owner
exclusions. It is not a launch-ready full mandate under Swarm's typed review
contract. Author a reviewed full-scope packet only after resolver IDs, authority
and budgets exist; do not invent IDs to make preview pass.

Execution sequence: qualify the measuring instruments; measure and repair local
readiness/streaming through shared consumers; qualify all simulated route and
billing controls; complete owned delivery through its owner; run permitted live
and native cohorts; refactor against those behavioral regressions and rerun the
affected matrix. Refactoring can occur earlier when a broken seam blocks reliable
tests. Reuse previous valid receipts; this order does not require repeating work.

#### Inspect a local run

Run these commands from the checkout with the product API running. Each
writer creates a new private file and refuses to replace an existing one.
The inspection reads the running build from \`/health\`. No lab service or
shared settings changes are needed for these commands.

\`\`\`bash
evidence=$(mktemp -d)
audio-tools validation run-simulated --evidence-path "$evidence/policy.json" --json
audio-tools validation run-acceptance-join --receipt-path "$evidence/policy.json" --json
audio-tools validation run-host-portability --evidence-path "$evidence/hosts.json" --json
audio-tools validation run-acceptance-join --receipt-path "$evidence/hosts.json" --json
\`\`\`

The host probe uses the cached digest-pinned CPU image and staged model
files. Set \`SHERPA_ONNX_ROOT\` to the unpacked runtime from the
[Sherpa runbook](../../../../resources/sherpa-onnx/docs/LOCAL-ATTACH.md).
The runbook's streaming group provides both Zipformer and punctuation.
The D2 test builds the native test binary locally, then runs it with
two CPUs, 4 GiB of memory, read-only mounts and networking disabled.
The archive can hold separate memory measurements alongside the incomplete
host result. Isolated inference cannot prove a browser path or accelerator.

The archive uses the protobuf JSON shape of
\`ListQualificationEvidenceResponse\` and is limited to 8 MiB on read.
A successful inspection means the file was evaluated. It returns
\`inspection_only: true\`, \`passed: false\` and \`acceptance_complete: false\`
even for a file claiming all rows. Inspect \`observations\`, \`excluded\` and
\`missing_rows\`. Keep earlier failures. The five simulated policy rows
cannot qualify native behavior or substitute for the owner paths above.
Without file flags these commands require the historical lab API.

Swarm/Agent Manager own launch dispatch, native-goal versus governed fallback,
continuation, interruption recovery and budgets. Their qualification is a
precondition for autonomous execution, not another Audio Tools feature. Tech Tree
Designer remains deferred. Canonical documentation edits explicitly requested by
the operator do not require its draft-bundle workflow.

Whole-mandate completion requires every required cell to be accepted with matching
current provenance. Unknown or unavailable required cells block completion,
including targets not emitted by the current measurement program. An agent run
ending, a plan marked complete, a passing structural validator or a fresh health
response is not that decision. New targets, broader authority or additional spend
require an amendment; successive repairs inside the same grant do not.

### Acceptance scenarios to implement

These are Gherkin-style validation designs, not executed evidence. Bind each to
the owning tagged test or real qualification receipt as implementation lands.

- **Route refusal:** Given a local-only policy and an unavailable local engine,
  when recording is requested, then the app shows an actionable unavailable state
  and neither remote inference nor a Vrooli debit occurs.
- **Visible streaming:** Given paced speech and a streaming-capable route, when
  revisions arrive before stop, then the rendered interim text updates, committed
  identities remain stable, and stop drains the known final phrase inside the
  approved band. A final-only adapter cannot pass this case.
- **Interrupted capture:** Given acknowledged and unacknowledged intervals, when
  transport, device or process interruption occurs, then recovery replays only
  needed ranges and every interval has explicit coverage without duplicate commit.
- **Owned service:** Given routed subscription/credit fixtures and separate fake
  inference, when partial delivery, exhaustion, cancel and settlement retry occur,
  then the visible result and the shared ledger match the adopted policy exactly.
- **Isolation:** Given absent, expired or wrong-account fixture identity, when a
  test attempts hosted admission, then it cannot reach production funds or keys
  and cannot receive a success-shaped simulated entitlement.
- **Instrument integrity:** Given an early EOF, failed STT child, stale receipt or
  omitted required target, when the wrapper reports success, then acceptance
  rejects it even if a different child ran for an hour.
- **Consumer portability:** Given the same route and fault recipe, when Audio Tools
  and another claimed adopter capture the turn, then both use the shared contract
  and expose equivalent coverage, interim/final semantics and recovery outcomes.

### Corpus commitment for the pilot

Use the existing corpus and experiment services; do not build a second runner or
store speech in skill/program outputs. The proposed release corpus is
\`voice-pilot-en-v1\`. Create its realized manifest only from licensed or consented
recordings and human-reviewed reference text. No suitable dataset or permission
is assumed by this design.

| Lane | Composition and purpose | What it cannot establish |
| --- | --- | --- |
| Deterministic transport | Existing \`api/internal/stt/segmenter/testaudio\` duration fixtures and provider fakes; add silence, truncated PCM, duplicate/out-of-order events, rate limit and cancellation controls | Recognition quality, realistic accent coverage, elapsed one-hour reliability |
| Recognition | Candidate minimum: 60 distinct utterances, ≥ 3,000 reference words, ≥ 6 consenting speakers; include US, UK and at least one additional English accent group, each with ≥ 2 speakers and ≥ 500 words. Include numbers, punctuation requests and technical vocabulary | Other languages or populations absent from the cohort; repeated clips are not new speakers or words |
| Noise | Pair each clean recording with versioned 20 dB and 10 dB SNR augmentations; retain clean/noisy identities and subgroup metrics separately | Natural noise or microphone diversity not represented by augmentation |
| Interactive browser | Replay paced audio through the actual shared capture seam, rendering partials in Audio Tools and Web Console; ≥ 30 attempts per route/profile and cold/warm cohort | Native microphone/device claims when browser media is injected |
| Long form | Seeded composition into three 60-minute realtime sessions per claimed local engine/profile, plus distinct ending phrases and declared fault schedules | An accelerated replay or last-N-seconds latency approximation is not a realtime soak |

Pin manifest version, source/consent reference, content hashes, sample rate,
duration, reference-normalization revision, speaker pseudonym, cohort tags, split,
and realized corpus IDs. Keep development and held-out qualification recordings
disjoint. Record every missing subgroup as an unqualified scope, not an excluded
denominator. Follow the existing report normalization policy; WER can exceed 1
and must not be clamped. Inspect insertions/deletions/substitutions alongside WER.

Each clip's transcript needs an audit through the lab CorpusService
\`ReviewReference\` or \`ReviewReferenceGroup\` operation to support a quality
receipt. The reviewer signs in as an independent human with
\`audio-tools:write\`, compares the transcript with the recording, corrects
discrepancies, and submits the expected current reference digest and the
protocol used. The corpus owner records the authenticated reviewer identity in
hashed form and binds it to the exact audio, corrected transcript, and corpus
provenance. The review is the reviewer's accountable assertion about that
listening session.

The owner gate applies the recipe to distinct clean source prompts: at least
60 clean prompts and 3,000 clean reference words, with at least 20 prompts in
each accent group and condition, two distinct speakers and 500 clean reference
words in each accent group, and exactly one paired 20 dB and one paired 10 dB
variant for every clean source. The transcript-free \`corpus-quality-subgroups-v3\`
receipt requires at least 3,000 words in each aggregate condition metric and
500 words in each accent/condition metric. Missing or duplicate pairs, small
accent cohorts, and older receipt schemas cannot qualify.

The experiment recipe also supports diagnostic \`input_gain_db\` conditions and
an opt-in gain-after-noise crossing capped at 16 noise/SNR/gain combinations.
That crossing scales speech and generated ambient noise together, preserving
SNR; it does not simulate microphone self-noise, microphone frequency response,
or whispered articulation. These exploratory rows do not replace the owner
gate's paired corpus cohorts or qualify acceptance.

### Candidate stress-condition sources

The release gate above does not cover the operator's difficult conditions.
Keep the following as separate, explicitly reported cohorts; they must not be
collapsed into the synthetic-SNR lane or counted toward its minimums. This is
source selection, not qualification evidence. The small Hey Lemon fan/whisper
subset is imported as \`hey-lemon-dictation-stress-v1\` for diagnostics, and a
separate CHiME-3 public-background mixture revision is imported for stress
screens; neither contributes to qualification or to \`voice-pilot-en-v1\`.
Audio Tools uses the Hey Lemon source-reviewed references, which total 1,051
fan-on and 1,267 whispered words; this differs slightly from the raw TSV's
1,039 and 1,264 scripted-word counts. Stress-source audio has not received
Audio Tools owner review.

| Condition | Candidate source and intended use | Limit and intake rule |
| --- | --- | --- |
| Multiple speakers and overlap | AMI Meeting Corpus: English meetings with manual per-speaker transcripts and synchronized headset, lapel, and microphone-array audio. The University of Edinburgh's [official download page](https://groups.inf.ed.ac.uk/ami/download/) currently publishes the signals and transcripts under CC BY 4.0. | Use the official AMI page as authority: an older [OpenSLR mirror](https://www.openslr.org/16/) still advertises a noncommercial license. AMI word timings are forced-aligned, not human-reviewed timing ground truth. Its meetings do not represent running or public street noise. |
| Distant, reverberant, noisy capture | VOiCES: LibriSpeech prompts played in furnished rooms with background noise and multiple microphones; [SRI describes the release](https://www.sri.com/press/story/voices-sri-and-iqt-labs-collaborate-on-advancing-speech-research-for-far-field-application/) as CC BY 4.0, including commercial use. | Playback-based speech is useful for channel/noise comparisons but does not represent spontaneous or overlapping conversation. Inspect and pin the exact subset, source terms, and component licenses before intake. |
| Repeatable public-place noise | CHiME-3 continuous bus, cafe, pedestrian-area, and street-junction background recordings, released under CC BY 4.0 by the [challenge's noise page](https://www.chimechallenge.org/datasets/chime3noise). | Four one-channel noise files have been mixed with the reviewed Hey Lemon whispers at 10/20 dB SNR in a separate diagnostic revision. This exposed severe \`afftdn\` harm but does not establish foreground competing-speech or live public-place performance. Use only as a separately licensed noise component mixed with independently licensed, reviewed speech. The full CHiME-3 speech corpus has separate [LDC terms](https://catalog.ldc.upenn.edu/LDC2017S24) and is not covered by the background-audio license. See the V2 results in [PROGRESS.md](PROGRESS.md). |
| Fan noise and whispered speech | The English sets in [Hey Lemon's Streaming Dictation ASR dataset](https://huggingface.co/datasets/hey-lemon/streaming-dictation-asr) are released under CC BY 4.0. The fan-on set has 17 clips/8.7 min; the whispered set has 16 clips/11.1 min. | Useful as a small diagnostic source, not a quality qualification cohort: one speaker, different messages per condition, and no running, competing speech, or poor-microphone coverage. Preserve the dataset revision and attribution. Imported source review does not create an Audio Tools owner review receipt; qualification still requires the CorpusService's authenticated review flow. |
| Running and body/microphone motion | No commercially usable, reviewed English benchmark was established for speech recorded while running with movement/body noise at the microphone. | Treat this as uncovered. A future capture protocol must record movement condition, microphone placement, device, and consent; ordinary far-field or head-motion audio does not establish running performance. |
| Poor microphone | VOiCES can probe distance, reverberation, and device/channel variation. | It does not establish microphone self-noise, clipping, frequency response, wind handling, or body-contact vibration. Those need separately measured, pinned capture conditions and reviewed references. |

AMI and VOiCES are candidates for separate held-out, transcript-reviewed ASR
cohorts. Speaker attribution also requires human-reviewed speaker labels at the
word/turn level, including overlapping intervals, and a declared scoring policy
before AMI can qualify diarization; the current lab score definition is in
[speaker-diarization-evaluation.md](../reference/speaker-diarization-evaluation.md).
Keep source audio and review artifacts under
the corpus storage policy; record exact source revision, license URL, hashes,
subset, conversion, transcript review, and cohort labels. Until those gates are
implemented and populated, report these conditions as unqualified.

\`corpus import --reference-review-file\` retains reviewer, protocol and
RFC3339 \`reviewed_at\` as diagnostic metadata. Imported annotations, automated
alignment and legacy rows without an owner-bound review stay ineligible for
quality receipts. Submit a fresh audit when the audio, reference or bound
corpus provenance changes.

The server-owned quality experiment budget permits up to two hours for one
explicit provider cell. Paired held-out noise cohorts can require more wall time
than the 60-minute recognition-duration rung; this budget does not authorize
multi-cell matrices or change any acceptance band.
Test tail loss with known ending phrases and interval coverage, not WER alone.

Changing references, normalization, corpus composition, or metric computation
creates a new version and invalidates cross-version acceptance comparisons.
Retain the old evidence; do not silently rewrite it. Store sensitive recordings
only under the corpus owner's storage/retention policy. General work records use
hashes and metadata, not speech or transcript payloads.

### Device qualification profiles

These are proposed coverage commitments, not a list of supported deployments.
Pin actual OS/browser versions, architecture, CPU, memory, accelerator, engine and
model revision in each receipt; \`latest browser\` is not a reproducible identity.
\`audio-tools validation device-matrix\` (or \`--json\`) reads the canonical
declaration and its reviewed receipts from \`api/internal/modelpromotion/register\`.
For separate diagnostic observations, pass \`--receipt-path\` explicitly. A
custom \`--matrix-path\` uses an explicit receipt file when supplied. The receipt
file uses schema version 1 and a \`receipts\` array keyed by exact \`cell_id\`.
The checked-in declaration uses \`qualification_boundary: product_path_receipts\`;
an \`inventory_only\` declaration is never allowed to accept a passing receipt.
Each receipt declares \`outcome\` (\`passed\`, \`unavailable\`, or \`failed\`). A pass
requires observation time, exact OS version and architecture, CPU and memory,
accelerator identity, browser name and version, named device/host, declared
provider and model plus their versions, a passing product path, and artifact
reference plus SHA-256. Constrained profiles must report the declared resource
limits exactly. Unknown/duplicate cells, unknown receipt fields, mismatched
platform/provider/model, and incomplete passing receipts are rejected. An
unavailable result requires a concrete reason and remains
unqualified; a missing receipt remains \`not_run\`. \`matrix_complete\` is true only
when every declared cell has a valid passing receipt. Receipts are accountable
operator evidence; the command checks structure and identity consistency but
cannot independently observe a human/device session. Kale Nano remains
conditional on its runtime being available.

The compiled product reads the reviewed register embedded from the fixed
\`api/internal/modelpromotion/register/device-qualification-receipts.json\` path. \`promotion_evidence.platform.ref\`
identifies the exact \`profile-id/target-id\` cell. In addition to the report fields,
a promotion receipt requires \`execution_mode: physical_device\`, \`engine_id\`,
\`runtime\`, \`runtime_model_id\`, \`runtime_sha256\`, \`model_artifact\` (resource and
name), and \`model_artifact_sha256\`. Supply \`runtime_composition_sha256\` when
the model declares a pinned composition. Admission checks the request's
OS, architecture, acceleration and declared resource envelope. The browser and
its version belong to the reviewed cell. The model registry request carries no
browser identity. Device observations enter the promotion register through owner
review. Experiment evidence and CLI-supplied files have no role in this gate.

Model-memory observations from \`audio-tools validation run-host-portability\`
are recorded in the lab for diagnostics. D1 measures Whisper Small on CPU. D2
measures the INT8 Zipformer composition, including its punctuation model.
Both report cgroup v2 \`memory.peak\` and exact model and runtime digests. D2
also reports the composition digest from the loaded native engine.

A model-memory promotion claim refers to a review slot in
\`api/internal/modelpromotion/register/model-memory-promotion-reviews.json\`. The release owner must
independently establish the runner and artifact provenance before recording
\`release_ref\`, the original \`receipt_id\`, the exact stored \`machine_json\` string and its \`machine_sha256\`,
\`artifact_ref\`, \`observed_at\` and a \`review_ref\`. The CLI reports the digest
and persisted receipt identity for review. Product resolution uses this
reviewed register and matches the model declaration, runtime composition,
and selected CPU OS and architecture. Merely posting valid evidence to
the lab does not qualify the promotion facet.

For memory, corpus and latency evidence, the catalog's reference names a release
review slot. Define the slots before measuring the cohort so the tested source
identity includes the catalog declaration. Release review records the original
lab receipt ID separately in \`model-experiment-promotion-reviews.json\` in the
same directory. The API embeds all four registers. The lifecycle excludes the
three result registers from the measured source identity. Editing an embedded
register still makes the compiled artifact stale and requires a new build.

| Profile | Native cohort to nominate | Required distinction |
| --- | --- | --- |
| D1 | Linux amd64, Chromium, CPU-only and accelerator as separate cells; accelerator may be explicitly unavailable when no device is assigned | First local implementation cohort; Whisper and Kyutai qualify independently |
| D2 | Linux amd64 Chromium, 2-vCPU/4-GiB constrained test environment, CPU-only | Real resource limits recorded; browser CPU throttling alone is not this profile |
| D3 | macOS arm64, Safari and Chromium | Do not infer local-engine artifact support from browser compatibility |
| D4 | Windows amd64, Chromium | Qualify native capture and compatible local engine artifacts independently |
| D5 | iOS Safari and installed PWA on a named physical device | Foreground/background transitions, audio interruption, permission, reload and retained-audio recovery |
| D6 | Android Chrome on a named physical device | Device switch, Bluetooth interruption, memory pressure and foreground recovery |

The setpoint host-portability join has a fixed required-cell inventory for this
grant: D1 Linux/amd64 Chromium CPU, D1 Linux/amd64 Chromium accelerator, and D2
Linux/amd64 Chromium at 2 CPU cores and 4 GiB. Each receipt must enumerate all
three cells and pin OS/browser versions, host identity, engine/model revision,
and artifact references. Each cell also needs a passing product-path artifact
with the same artifact reference as its hardware/browser observation.
\`available\` requires a passed inference and a named compatible path;
\`unavailable\` is a valid portability outcome only with a concrete reason and a
visible fallback in the product path. Missing cells, versions, provenance, or
fallback proof keep \`host-portability\` failed/unknown. D3–D6 remain excluded
from this matrix until their named native devices and operators provide receipts.

All profiles exercise simulated route control flow where the browser is available.
Local inference is claimed only where that engine has a supported artifact and a
passing native receipt. Unsupported local inference must yield a visible reason
and explicit alternative; it must not silently spend credits. Live BYOK/owned
qualification is a separate grant. D3–D6 remain unqualified until devices and
their operators are nominated. Device Control emulation can unblock control-flow work, not
substitute for these native receipts.

### Measurement program and acceptance boundaries

Run \`program-runtime library run audio-tools.setpoint-read\` without inputs.
The v5 board reads the product API's automatic dictation selector, engine
inventory and provider health. Compare \`signals.route_evidence\` with
\`audio-tools stt route-evidence --json\` for the same host, condition and
rule digest. The selector reads the evidence store without recording a
fallback or invoking inference. A degraded fallback has no eligible routes.
A failed or inconsistent read leaves the entire route observation unknown.

Each read refreshes independent measurements under \`signals.software_checks\`.

- \`model_registry\` exercises the live catalog for OT-P1-005. It compares the
  ready, commercial \`en-US\` listing against declared language, readiness and
  usage rights. It requests each generic default in that scope and checks the
  returned identity, eligibility and declarations. A mismatch fails the
  program with \`model_policy_mismatch\`. A missing or oversized inventory
  (over 128 entries) or a missing control leaves the check unavailable.
  No inference, purchase, device probe or license review occurs.
- \`artifacts\` reports the lifecycle owner's freshness checks by build target.
  \`artifact_stale_inputs\` names recognized Go compiler, invocation or
  embedded-source keys. Other inputs are reported as \`other\` to avoid
  publishing paths. An empty map means no stale targets and null means
  the inventory could not be validated.
  Use \`vrooli scenario freshness audio-tools --explain\` to locate a changed
  input. \`running_build\` gives the managed product build identity at the time
  of the status read. Keep these observations separate. A current local
  artifact alone cannot show which build handled a request. Check test
  provenance independently with \`test-genie runs freshness audio-tools\`.

All 20 targets remain visible under \`portable-voice-v2\`, including two
excluded rows. Software checks and route selection cannot satisfy any whole
row. Acceptance remains unknown pending [owner evidence](#owner-backed-board-receipt-join).

Run local branch regressions with \`python3 -m unittest discover -s
scenarios/audio-tools/test -p 'test_setpoint_read.py'\` from the repository root.
Run governed fixtures and role declarations with
\`vrooli scenario test audio-tools --phases programs,skill-set\`.
Those checks validate the instruments, not streaming or commercial readiness.

## Cross-references

- [Flows](../concepts/FLOWS.md) — capture, transcription, and recovery behavior.
- [API](../reference/api-endpoints.md) — transport and generated-client contract.
- [Problems](PROBLEMS.md) — dated failures and evidence limitations.
- [Seams](SEAMS.md) — injectable boundaries and the registry checked by tests.
`;export{e as default};
